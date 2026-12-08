package downloads

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/luskaner/ageServer/config-assistant/archive"
	"github.com/luskaner/ageServer/config-assistant/templates"
	"github.com/luskaner/ageServer/config-assistant/verify"
)

// Manifest names.
const (
	FullReleaseManifest = "full_release"
	EmulatorManifest    = "emulator"
)

// Phase names the download steps a page shows.
const (
	PhaseRelease  = "release"
	PhaseEmulator = "emulator"
	PhaseVerify   = "verify"
	PhaseExtract  = "extract"
)

// ProgressFunc reports a phase's byte progress.
type ProgressFunc func(phase string, done int64, total int64)

// Fetcher downloads, verifies and extracts both archives.
type Fetcher struct {
	Client   *Client
	Cache    Cache
	Progress ProgressFunc
}

// NewFetcher builds a fetcher for a cache root.
func NewFetcher(cacheRoot string) *Fetcher {
	return &Fetcher{Client: NewClient(), Cache: Cache{Root: cacheRoot}}
}

// FullReleaseResult is the verified full archive.
type FullReleaseResult struct {
	Version string `json:"version"`
	Tag     string `json:"tag"`
	// ZipPath is the cached archive.
	ZipPath string `json:"zipPath"`
	// Dir is the extraction folder with the renamed DLLs.
	Dir string `json:"dir"`
	// Offline reports that the network was not reachable and the cache was
	// used after verifying it again.
	Offline bool `json:"offline"`
	// Warnings are the notes the step shows.
	Warnings []string `json:"warnings"`
}

// EmulatorResult is the verified emulator archive.
type EmulatorResult struct {
	Tag string `json:"tag"`
	// Path is the cached archive.
	Path string `json:"path"`
	// Dir is the extraction folder.
	Dir string `json:"dir"`
	// SourceDir is release/steamclient_experimental inside Dir.
	SourceDir string `json:"sourceDir"`
	// SHA256 is the archive's hash, recorded even when the API published none.
	SHA256 string `json:"sha256"`
	// DigestVerified reports whether the API's digest matched. The emulator is
	// not signed, which the step says.
	DigestVerified bool     `json:"digestVerified"`
	Offline        bool     `json:"offline"`
	Warnings       []string `json:"warnings"`
}

// FullRelease fetches the latest signed full archive, or the verified cached
// one when there is no network.
func (f *Fetcher) FullRelease(ctx context.Context, force bool) (FullReleaseResult, error) {
	if err := f.Cache.Ensure(); err != nil {
		return FullReleaseResult{}, err
	}
	release, err := f.Client.Latest(ctx, CompanionRepo)
	if err != nil {
		if fetched, ok := f.cachedFullRelease(); ok && !force {
			fetched.Warnings = append(fetched.Warnings, "No network: the cached release was verified again, but it was not compared with the latest one.")
			return fetched, nil
		}
		return FullReleaseResult{}, fmt.Errorf("find the latest release: %w", err)
	}
	selection, err := SelectFullRelease(release)
	if err != nil {
		return FullReleaseResult{}, err
	}
	if !force {
		if cached, ok := f.reusableFullRelease(selection); ok {
			appendTemplateWarning(&cached, release.PublishedAt)
			return cached, nil
		}
	}
	result := FullReleaseResult{Version: selection.Version, Tag: selection.Tag}
	var downloads []struct {
		asset Asset
		path  string
	}
	for _, asset := range []Asset{selection.Checksums, selection.Signature, selection.Zip} {
		target := filepath.Join(f.Cache.DownloadsDir(), asset.Name)
		downloads = append(downloads, struct {
			asset Asset
			path  string
		}{asset, target})
	}
	for _, entry := range downloads {
		if err := f.Client.Download(ctx, entry.asset.URL, entry.path, f.progress(PhaseRelease)); err != nil {
			return FullReleaseResult{}, err
		}
	}
	zipPath := filepath.Join(f.Cache.DownloadsDir(), selection.Zip.Name)
	checksumsPath := filepath.Join(f.Cache.DownloadsDir(), selection.Checksums.Name)
	signaturePath := filepath.Join(f.Cache.DownloadsDir(), selection.Signature.Name)
	if err := f.verifyFullRelease(zipPath, checksumsPath, signaturePath); err != nil {
		// A file that fails verification is removed: keeping it would make the
		// next run trust it.
		_ = Remove(zipPath)
		return FullReleaseResult{}, err
	}
	appendTemplateWarning(&result, release.PublishedAt)
	if err := f.verifyTag(ctx, selection.Tag, &result); err != nil {
		return FullReleaseResult{}, err
	}
	dir := f.Cache.FullReleaseDir(selection.Version)
	if err := f.extractZip(ctx, zipPath, dir); err != nil {
		return FullReleaseResult{}, err
	}
	manifest := Manifest{
		Repo:      CompanionRepo,
		Tag:       selection.Tag,
		Version:   selection.Version,
		FetchedAt: f.Client.now(),
		Extracted: dir,
		Source:    "github",
	}
	for _, entry := range downloads {
		hash, err := verify.SHA256File(entry.path)
		if err != nil {
			return FullReleaseResult{}, err
		}
		stat, _ := os.Stat(entry.path)
		size := int64(0)
		if stat != nil {
			size = stat.Size()
		}
		manifest.Assets = append(manifest.Assets, ManifestAsset{Name: entry.asset.Name, Path: entry.path, SHA256: hash, Size: size})
	}
	if err := f.Cache.WriteManifest(FullReleaseManifest, manifest); err != nil {
		return FullReleaseResult{}, err
	}
	result.ZipPath = zipPath
	result.Dir = dir
	return result, nil
}

// appendTemplateWarning says when a release is newer than the embedded
// settings: the README may have gained content these templates do not carry.
func appendTemplateWarning(result *FullReleaseResult, publishedAt string) {
	if templates.NewerThanSealed(publishedAt) {
		result.Warnings = append(result.Warnings, fmt.Sprintf(
			"The full release was published after the templates were sealed (%s): the release may document settings this version does not write yet.",
			templates.SealedVersion))
	}
}

// verifyTag checks the commit the release tag points at, as the README's first
// verification step asks. It is advisory: the signature and the hashes are what
// make the download trustworthy.
func (f *Fetcher) verifyTag(ctx context.Context, tag string, result *FullReleaseResult) error {
	verified, reason, err := f.Client.VerifiedCommit(ctx, CompanionRepo, tag)
	switch {
	case err != nil:
		result.Warnings = append(result.Warnings, fmt.Sprintf("The release tag's commit signature could not be checked: %v", err))
	case !verified:
		result.Warnings = append(result.Warnings, fmt.Sprintf("The release tag's commit is not shown as verified by GitHub (%s).", reason))
	}
	return nil
}

// reusableFullRelease returns a cached release when it is the same one, still
// verifies and is already extracted.
func (f *Fetcher) reusableFullRelease(selection FullRelease) (FullReleaseResult, bool) {
	manifest, ok := f.Cache.ReadManifest(FullReleaseManifest)
	if !ok || manifest.Tag != selection.Tag || manifest.Version != selection.Version {
		return FullReleaseResult{}, false
	}
	zipEntry, ok := manifest.AssetNamed(selection.Zip.Name)
	if !ok || stale(zipEntry) {
		return FullReleaseResult{}, false
	}
	checksumsEntry, ok := manifest.AssetNamed(selection.Checksums.Name)
	if !ok {
		return FullReleaseResult{}, false
	}
	signatureEntry, ok := manifest.AssetNamed(selection.Signature.Name)
	if !ok {
		return FullReleaseResult{}, false
	}
	if err := f.verifyFullRelease(zipEntry.Path, checksumsEntry.Path, signatureEntry.Path); err != nil {
		return FullReleaseResult{}, false
	}
	if manifest.Extracted == "" {
		return FullReleaseResult{}, false
	}
	if stat, err := os.Stat(manifest.Extracted); err != nil || !stat.IsDir() {
		return FullReleaseResult{}, false
	}
	return FullReleaseResult{Version: selection.Version, Tag: selection.Tag, ZipPath: zipEntry.Path, Dir: manifest.Extracted}, true
}

// cachedFullRelease returns the last verified release without the network.
func (f *Fetcher) cachedFullRelease() (FullReleaseResult, bool) {
	manifest, ok := f.Cache.ReadManifest(FullReleaseManifest)
	if !ok || manifest.Version == "" {
		return FullReleaseResult{}, false
	}
	var zipEntry, checksumsEntry, signatureEntry ManifestAsset
	for _, asset := range manifest.Assets {
		switch {
		case strings.HasSuffix(strings.ToLower(asset.Name), ".zip"):
			zipEntry = asset
		case strings.HasSuffix(asset.Name, ".txt.sig"):
			signatureEntry = asset
		case strings.HasSuffix(asset.Name, ".txt"):
			checksumsEntry = asset
		}
	}
	if zipEntry.Path == "" || checksumsEntry.Path == "" || signatureEntry.Path == "" {
		return FullReleaseResult{}, false
	}
	if err := f.verifyFullRelease(zipEntry.Path, checksumsEntry.Path, signatureEntry.Path); err != nil {
		return FullReleaseResult{}, false
	}
	if manifest.Extracted == "" {
		return FullReleaseResult{}, false
	}
	return FullReleaseResult{Version: manifest.Version, Tag: manifest.Tag, ZipPath: zipEntry.Path, Dir: manifest.Extracted, Offline: true}, true
}

// verifyFullRelease applies the README's two checks in its order.
func (f *Fetcher) verifyFullRelease(zipPath string, checksumsPath string, signaturePath string) error {
	checksums, err := os.ReadFile(checksumsPath)
	if err != nil {
		return fmt.Errorf("read the checksums: %w", err)
	}
	signature, err := os.ReadFile(signaturePath)
	if err != nil {
		return fmt.Errorf("read the checksum signature: %w", err)
	}
	if f.Progress != nil {
		f.Progress(PhaseVerify, 0, 0)
	}
	if err := verify.VerifyDetachedSignature(checksums, signature); err != nil {
		return err
	}
	hashes, err := verify.ParseChecksums(checksums)
	if err != nil {
		return err
	}
	return verify.CheckFile(zipPath, hashes)
}

// Emulator fetches the latest emulator build, or the verified cached one.
func (f *Fetcher) Emulator(ctx context.Context, force bool) (EmulatorResult, error) {
	if err := f.Cache.Ensure(); err != nil {
		return EmulatorResult{}, err
	}
	release, err := f.Client.Latest(ctx, EmulatorRepo)
	if err != nil {
		if cached, ok := f.cachedEmulator(); ok && !force {
			cached.Warnings = append(cached.Warnings, "No network: the cached emulator was used, but it was not compared with the latest release.")
			return cached, nil
		}
		return EmulatorResult{}, fmt.Errorf("find the latest emulator release: %w", err)
	}
	asset, err := SelectEmulator(release)
	if err != nil {
		return EmulatorResult{}, err
	}
	target := filepath.Join(f.Cache.DownloadsDir(), asset.Name)
	manifest, hasManifest := f.Cache.ReadManifest(EmulatorManifest)
	if !force && hasManifest && manifest.Tag == release.Tag && fileExists(target) {
		if cached := f.finishEmulator(ctx, release.Tag, target, asset, manifest); cached != nil {
			return *cached, nil
		}
	}
	if err := f.Client.Download(ctx, asset.URL, target, f.progress(PhaseEmulator)); err != nil {
		return EmulatorResult{}, err
	}
	sum, err := verify.SHA256File(target)
	if err != nil {
		return EmulatorResult{}, err
	}
	result := EmulatorResult{Tag: release.Tag, Path: target, SHA256: sum}
	warnings, err := emulatorIntegrity(asset, sum, &result)
	if err != nil {
		_ = Remove(target)
		return EmulatorResult{}, err
	}
	dir := f.Cache.EmulatorDir(release.Tag)
	if err := f.extract7z(ctx, target, dir); err != nil {
		return EmulatorResult{}, err
	}
	source, err := EmulatorSourceDir(dir)
	if err != nil {
		return EmulatorResult{}, err
	}
	newManifest := Manifest{
		Repo:      EmulatorRepo,
		Tag:       release.Tag,
		FetchedAt: f.Client.now(),
		Extracted: dir,
		Source:    "github",
		Assets: []ManifestAsset{{
			Name:   asset.Name,
			Path:   target,
			SHA256: sum,
			Size:   fileSize(target),
		}},
	}
	if err := f.Cache.WriteManifest(EmulatorManifest, newManifest); err != nil {
		return EmulatorResult{}, err
	}
	result.Dir = dir
	result.SourceDir = source
	result.Warnings = warnings
	return result, nil
}

// finishEmulator re-verifies a cached emulator and returns nil when it has to
// be downloaded again.
func (f *Fetcher) finishEmulator(ctx context.Context, tag string, target string, asset Asset, manifest Manifest) *EmulatorResult {
	entry, ok := manifest.AssetNamed(path.Base(target))
	if !ok || stale(entry) {
		return nil
	}
	sum, err := verify.SHA256File(target)
	if err != nil || strings.ToLower(sum) != strings.ToLower(entry.SHA256) {
		return nil
	}
	if dir := manifest.Extracted; dir != "" {
		if source, err := EmulatorSourceDir(dir); err == nil {
			result := EmulatorResult{Tag: tag, Path: target, Dir: dir, SourceDir: source, SHA256: sum}
			warnings, err := emulatorIntegrity(asset, sum, &result)
			if err != nil {
				return nil
			}
			result.Warnings = warnings
			return &result
		}
	}
	dir := f.Cache.EmulatorDir(tag)
	if err := f.extract7z(ctx, target, dir); err != nil {
		return nil
	}
	source, err := EmulatorSourceDir(dir)
	if err != nil {
		return nil
	}
	result := EmulatorResult{Tag: tag, Path: target, Dir: dir, SourceDir: source, SHA256: sum}
	warnings, err := emulatorIntegrity(asset, sum, &result)
	if err != nil {
		return nil
	}
	result.Warnings = warnings
	return &result
}

// emulatorIntegrity compares the API's digest and says what it means. A
// mismatch is an error, not a warning: the archive was transferred wrong or
// replaced.
func emulatorIntegrity(asset Asset, sum string, result *EmulatorResult) ([]string, error) {
	published := asset.SHA256()
	switch {
	case published == "":
		return []string{fmt.Sprintf("The emulator is not signed and its release publishes no digest; the assistant recorded SHA-256 %s and will warn if it changes.", sum)}, nil
	case strings.EqualFold(published, sum):
		result.DigestVerified = true
		return nil, nil
	default:
		return nil, fmt.Errorf("the emulator does not match the digest published by its release (got %s, expected %s)", sum, published)
	}
}

// cachedEmulator returns the last verified emulator without the network.
func (f *Fetcher) cachedEmulator() (EmulatorResult, bool) {
	manifest, ok := f.Cache.ReadManifest(EmulatorManifest)
	if !ok || len(manifest.Assets) == 0 {
		return EmulatorResult{}, false
	}
	entry := manifest.Assets[0]
	if stale(entry) {
		return EmulatorResult{}, false
	}
	sum, err := verify.SHA256File(entry.Path)
	if err != nil || !strings.EqualFold(sum, entry.SHA256) {
		return EmulatorResult{}, false
	}
	source, err := EmulatorSourceDir(manifest.Extracted)
	if err != nil {
		return EmulatorResult{}, false
	}
	return EmulatorResult{Tag: manifest.Tag, Path: entry.Path, Dir: manifest.Extracted, SourceDir: source, SHA256: sum, Offline: true}, true
}

// extractZip extracts to a temporary folder and renames it into place, so an
// interrupted extraction is never taken for a complete one.
func (f *Fetcher) extractZip(ctx context.Context, zipPath string, dir string) error {
	if stat, err := os.Stat(dir); err == nil && stat.IsDir() {
		return nil
	}
	if f.Progress != nil {
		f.Progress(PhaseExtract, 0, 0)
	}
	temp := dir + ".tmp"
	if err := os.RemoveAll(temp); err != nil {
		return err
	}
	if err := archive.ExtractZip(zipPath, temp); err != nil {
		_ = os.RemoveAll(temp)
		return err
	}
	if err := ctx.Err(); err != nil {
		_ = os.RemoveAll(temp)
		return err
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	return os.Rename(temp, dir)
}

// extract7z is extractZip for the emulator archive. An existing directory is
// not trusted: Defender may have removed the loader after an earlier
// extraction, so the archive is extracted again and replaces it.
func (f *Fetcher) extract7z(ctx context.Context, archivePath string, dir string) error {
	if f.Progress != nil {
		f.Progress(PhaseExtract, 0, 0)
	}
	temp := dir + ".tmp"
	if err := os.RemoveAll(temp); err != nil {
		return err
	}
	if err := archive.Extract7z(archivePath, temp); err != nil {
		_ = os.RemoveAll(temp)
		return err
	}
	if err := ctx.Err(); err != nil {
		_ = os.RemoveAll(temp)
		return err
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	return os.Rename(temp, dir)
}

// EmulatorSourceDir finds release/steamclient_experimental inside an extracted
// emulator.
func EmulatorSourceDir(dir string) (string, error) {
	var found string
	err := filepath.WalkDir(dir, func(current string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && strings.EqualFold(entry.Name(), "steamclient_experimental") {
			found = current
			return filepath.SkipAll
		}
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("look for the emulator files in %s: %w", dir, err)
	}
	if found == "" {
		return "", errors.New("the emulator archive has no release/steamclient_experimental folder")
	}
	for _, name := range []string{"steamclient.dll", "steamclient64.dll", "ColdClientLoader.ini", "steamclient_loader_x64.exe"} {
		if !fileExists(filepath.Join(found, name)) {
			return "", fmt.Errorf("the emulator folder %s does not contain %s", found, name)
		}
	}
	return found, nil
}

func fileExists(path string) bool {
	stat, err := os.Stat(path)
	return err == nil && !stat.IsDir()
}

func fileSize(path string) int64 {
	stat, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return stat.Size()
}

func (f *Fetcher) progress(phase string) func(done int64, total int64) {
	if f.Progress == nil {
		return nil
	}
	return func(done int64, total int64) { f.Progress(phase, done, total) }
}
