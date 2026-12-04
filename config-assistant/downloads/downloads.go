// Package downloads talks to the GitHub releases API and keeps what it fetched
// in a cache that can be verified again without a network.
//
// The assistant downloads two things: this repository's full release, which is
// signed, and gbe_fork's emulator, which is not. The first is verified in the
// order the README documents - the detached OpenPGP signature of the checksum
// file, then the SHA-256 of the archive - and the second with the digest the
// API publishes when it has one.
package downloads

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	// CompanionRepo is this repository, whose full release carries the DLLs.
	CompanionRepo = "luskaner/ageServerLauncherCompanion"
	// EmulatorRepo is the maintained Goldberg fork.
	EmulatorRepo = "Detanup01/gbe_fork"
	// APIVersion is the GitHub REST version used.
	APIVersion = "2022-11-28"
)

// Asset is one downloadable file of a release.
type Asset struct {
	Name        string `json:"name"`
	URL         string `json:"browser_download_url"`
	Size        int64  `json:"size"`
	Digest      string `json:"digest"`
	ContentType string `json:"content_type"`
}

// SHA256 returns the digest the API publishes, when it is a SHA-256 one.
func (a Asset) SHA256() string {
	value := strings.TrimSpace(a.Digest)
	if value == "" {
		return ""
	}
	algorithm, hash, found := strings.Cut(value, ":")
	if !found || !strings.EqualFold(strings.TrimSpace(algorithm), "sha256") {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(hash))
}

// Release is one GitHub release.
type Release struct {
	Tag         string  `json:"tag_name"`
	Name        string  `json:"name"`
	PublishedAt string  `json:"published_at"`
	Assets      []Asset `json:"assets"`
	Draft       bool    `json:"draft"`
	Prerelease  bool    `json:"prerelease"`
}

// AssetNamed finds an asset by its exact name.
func (r Release) AssetNamed(name string) (Asset, bool) {
	for _, asset := range r.Assets {
		if strings.EqualFold(asset.Name, name) {
			return asset, true
		}
	}
	return Asset{}, false
}

// Client is a GitHub API client with the retry rules the API asks for.
type Client struct {
	HTTP *http.Client
	// Token is an optional GITHUB_TOKEN: without one the API allows 60 requests
	// per hour per address.
	Token   string
	BaseURL string
	// sleep is a test seam.
	sleep func(time.Duration)
	// now is a test seam.
	now func() time.Time
	// maxAttempts bounds the retries of one request.
	maxAttempts int
}

// NewClient builds a client with the token from the environment.
func NewClient() *Client {
	return &Client{
		// A release asset can be tens of megabytes. Ten minutes keeps a slow
		// connection from failing while still bounding a hung request.
		HTTP:        &http.Client{Timeout: 10 * time.Minute},
		Token:       strings.TrimSpace(os.Getenv("GITHUB_TOKEN")),
		BaseURL:     "https://api.github.com",
		sleep:       time.Sleep,
		now:         time.Now,
		maxAttempts: 4,
	}
}

// APIError is a non-success answer, with the parts a page can show.
type APIError struct {
	Status     int
	RetryAfter time.Duration
	Message    string
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("GitHub answered %d: %s", e.Status, e.Message)
	}
	return fmt.Sprintf("GitHub answered %d", e.Status)
}

// Latest returns the latest release of a repository.
func (c *Client) Latest(ctx context.Context, repo string) (Release, error) {
	var release Release
	err := c.get(ctx, fmt.Sprintf("%s/repos/%s/releases/latest", c.BaseURL, repo), &release)
	if err != nil {
		return Release{}, err
	}
	return release, nil
}

// ByTag returns one release by tag.
func (c *Client) ByTag(ctx context.Context, repo string, tag string) (Release, error) {
	var release Release
	err := c.get(ctx, fmt.Sprintf("%s/repos/%s/releases/tags/%s", c.BaseURL, repo, tag), &release)
	if err != nil {
		return Release{}, err
	}
	return release, nil
}

// VerifiedCommit reports whether GitHub shows the commit a tag points at as
// signed by a verified key. It is the README's first verification step, and it
// is advisory: the checksum signature is what actually authenticates the
// download.
func (c *Client) VerifiedCommit(ctx context.Context, repo string, ref string) (bool, string, error) {
	var payload struct {
		SHA    string `json:"sha"`
		Commit struct {
			Verification struct {
				Verified bool   `json:"verified"`
				Reason   string `json:"reason"`
			} `json:"verification"`
		} `json:"commit"`
	}
	endpoint := fmt.Sprintf("%s/repos/%s/commits/%s", c.BaseURL, repo, url.PathEscape(ref))
	if err := c.get(ctx, endpoint, &payload); err != nil {
		return false, "", err
	}
	return payload.Commit.Verification.Verified, payload.Commit.Verification.Reason, nil
}

// get performs a JSON GET with the API's retry rules.
func (c *Client) get(ctx context.Context, url string, target any) error {
	attempts := c.maxAttempts
	if attempts < 1 {
		attempts = 1
	}
	var last error
	for attempt := 1; attempt <= attempts; attempt++ {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return err
		}
		request.Header.Set("Accept", "application/vnd.github+json")
		request.Header.Set("X-GitHub-Api-Version", APIVersion)
		request.Header.Set("User-Agent", "ageServerLauncherCompanion-config-assistant")
		if c.Token != "" {
			request.Header.Set("Authorization", "Bearer "+c.Token)
		}
		response, err := c.HTTP.Do(request)
		if err != nil {
			last = err
			if attempt < attempts && !errors.Is(err, context.Canceled) {
				c.sleep(backoff(attempt))
				continue
			}
			return err
		}
		body, readErr := io.ReadAll(io.LimitReader(response.Body, 8<<20))
		_ = response.Body.Close()
		if readErr != nil {
			last = readErr
			continue
		}
		if response.StatusCode >= 200 && response.StatusCode < 300 {
			if err := json.Unmarshal(body, target); err != nil {
				return fmt.Errorf("decode the GitHub answer of %s: %w", url, err)
			}
			return nil
		}
		apiErr := &APIError{Status: response.StatusCode, Message: messageOf(body)}
		if response.StatusCode == http.StatusTooManyRequests || response.StatusCode == http.StatusForbidden {
			apiErr.RetryAfter = retryAfter(response, c.now())
		}
		last = apiErr
		if attempt >= attempts || !retryable(response.StatusCode) {
			break
		}
		wait := apiErr.RetryAfter
		if wait <= 0 {
			wait = backoff(attempt)
		}
		c.sleep(wait)
	}
	return last
}

func retryable(status int) bool {
	return status == http.StatusTooManyRequests || status >= 500
}

func backoff(attempt int) time.Duration {
	wait := time.Duration(1<<uint(attempt-1)) * time.Second
	if wait > 30*time.Second {
		wait = 30 * time.Second
	}
	return wait
}

// retryAfter reads the two headers GitHub uses to say when to come back.
func retryAfter(response *http.Response, now time.Time) time.Duration {
	if value := response.Header.Get("Retry-After"); value != "" {
		if seconds, err := time.ParseDuration(value + "s"); err == nil {
			return seconds
		}
	}
	if value := response.Header.Get("X-RateLimit-Reset"); value != "" {
		var epoch int64
		if _, err := fmt.Sscan(value, &epoch); err == nil {
			reset := time.Unix(epoch, 0)
			if wait := reset.Sub(now); wait > 0 {
				return wait
			}
		}
	}
	return 0
}

func messageOf(body []byte) string {
	var payload struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &payload); err == nil && payload.Message != "" {
		return payload.Message
	}
	text := strings.TrimSpace(string(body))
	if len(text) > 200 {
		text = text[:200]
	}
	return text
}

// FullRelease is the signed set of assets of one release.
type FullRelease struct {
	Version   string `json:"version"`
	Tag       string `json:"tag"`
	Zip       Asset  `json:"zip"`
	Checksums Asset  `json:"checksums"`
	Signature Asset  `json:"signature"`
}

var fullReleaseName = regexp.MustCompile(`^ageServerLauncherCompanion_full_release_(v?\d+\.\d+\.\d+\.\d+)\.zip$`)

// SelectFullRelease finds the zip, the checksum file and the signature that
// belong together by version.
func SelectFullRelease(release Release) (FullRelease, error) {
	for _, asset := range release.Assets {
		match := fullReleaseName.FindStringSubmatch(asset.Name)
		if match == nil {
			continue
		}
		version := match[1]
		checksumsName := fmt.Sprintf("ageServerLauncherCompanion_checksums_release_%s.txt", version)
		checksums, ok := release.AssetNamed(checksumsName)
		if !ok {
			return FullRelease{}, fmt.Errorf("release %s has %s but no %s", release.Tag, asset.Name, checksumsName)
		}
		signature, ok := release.AssetNamed(checksumsName + ".sig")
		if !ok {
			return FullRelease{}, fmt.Errorf("release %s has %s but no signature for it", release.Tag, checksumsName)
		}
		return FullRelease{Version: version, Tag: release.Tag, Zip: asset, Checksums: checksums, Signature: signature}, nil
	}
	return FullRelease{}, fmt.Errorf("release %s has no ageServerLauncherCompanion_full_release_vX.Y.Z.W.zip asset", release.Tag)
}

var emulatorName = regexp.MustCompile(`(?i)^emu-win-release(?:[-_.].*)?\.7z$`)

// SelectEmulator finds the emulator asset, preferring the VS2022 build.
//
// The naming changed once already (the generic name was replaced by -vs22 and
// -vs26 variants), so the asset is resolved by pattern and ranked instead of
// demanding one exact name. The VS2022 build is the one that runs on Windows 7:
// the VS2026 build targets Windows 10 and later, and both import
// XINPUT1_4.dll, which Windows 7 does not ship.
func SelectEmulator(release Release) (Asset, error) {
	var vs26, vs22, generic []Asset
	for _, asset := range release.Assets {
		if !emulatorName.MatchString(asset.Name) {
			continue
		}
		lower := strings.ToLower(asset.Name)
		switch {
		case strings.Contains(lower, "vs22"):
			vs22 = append(vs22, asset)
		case strings.Contains(lower, "vs26"):
			vs26 = append(vs26, asset)
		default:
			generic = append(generic, asset)
		}
	}
	for _, list := range [][]Asset{vs22, vs26, generic} {
		if len(list) > 0 {
			return list[0], nil
		}
	}
	return Asset{}, fmt.Errorf("release %s publishes no emu-win-release*.7z asset", release.Tag)
}

// Download copies an asset into dest, through a temporary file.
func (c *Client) Download(ctx context.Context, url string, dest string, progress func(done int64, total int64)) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(dest), err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	request.Header.Set("User-Agent", "ageServerLauncherCompanion-config-assistant")
	if c.Token != "" && strings.Contains(url, "github.com") {
		request.Header.Set("Authorization", "Bearer "+c.Token)
	}
	response, err := c.HTTP.Do(request)
	if err != nil {
		return fmt.Errorf("download %s: %w", path.Base(url), err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: the server answered %d", path.Base(url), response.StatusCode)
	}
	total := response.ContentLength
	if total <= 0 {
		total = 0
	}
	temp, err := os.CreateTemp(filepath.Dir(dest), "."+filepath.Base(dest)+".part*")
	if err != nil {
		return fmt.Errorf("create temporary for %s: %w", dest, err)
	}
	name := temp.Name()
	cleanup := func() { _ = os.Remove(name) }
	writer := io.Writer(temp)
	if progress != nil {
		writer = &progressWriter{writer: temp, total: total, progress: progress}
	}
	written, err := io.Copy(writer, response.Body)
	if err != nil {
		_ = temp.Close()
		cleanup()
		return fmt.Errorf("download %s: %w", path.Base(url), err)
	}
	if total > 0 && written != total {
		_ = temp.Close()
		cleanup()
		return fmt.Errorf("download %s: received %d of %d bytes", path.Base(url), written, total)
	}
	if err := temp.Close(); err != nil {
		cleanup()
		return fmt.Errorf("close %s: %w", dest, err)
	}
	if err := os.Rename(name, dest); err != nil {
		cleanup()
		return fmt.Errorf("save %s: %w", dest, err)
	}
	return nil
}

// progressWriter reports a download's progress without failing it when the
// window is gone.
type progressWriter struct {
	writer   io.Writer
	done     int64
	total    int64
	progress func(done int64, total int64)
}

func (p *progressWriter) Write(data []byte) (int, error) {
	written, err := p.writer.Write(data)
	p.done += int64(written)
	if p.progress != nil {
		p.progress(p.done, p.total)
	}
	return written, err
}
