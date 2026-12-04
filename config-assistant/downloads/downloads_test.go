package downloads

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func releaseFixture() Release {
	return Release{
		Tag: "v1.2.3.4",
		Assets: []Asset{
			{Name: "ageServerLauncherCompanion_full_release_v1.2.3.4.zip", URL: "https://example.test/full.zip"},
			{Name: "ageServerLauncherCompanion_checksums_release_v1.2.3.4.txt", URL: "https://example.test/checksums.txt"},
			{Name: "ageServerLauncherCompanion_checksums_release_v1.2.3.4.txt.sig", URL: "https://example.test/checksums.txt.sig"},
			{Name: "ageServerLauncherCompanion_full_release_v1.2.3.4.zip.sig", URL: "https://example.test/full.zip.sig"},
		},
	}
}

func TestSelectFullRelease(t *testing.T) {
	selection, err := SelectFullRelease(releaseFixture())
	if err != nil {
		t.Fatal(err)
	}
	if selection.Version != "v1.2.3.4" {
		t.Fatalf("version %q", selection.Version)
	}
	if selection.Zip.Name != "ageServerLauncherCompanion_full_release_v1.2.3.4.zip" {
		t.Fatalf("zip %q", selection.Zip.Name)
	}
	if selection.Signature.Name == "" || selection.Checksums.Name == "" {
		t.Fatalf("selection %+v", selection)
	}
}

func TestSelectFullReleaseNeedsTheSignature(t *testing.T) {
	release := releaseFixture()
	release.Assets = release.Assets[:2]
	if _, err := SelectFullRelease(release); err == nil {
		t.Fatal("a checksum file without a signature must not be accepted")
	}
}

func TestSelectEmulatorRanksVS22First(t *testing.T) {
	release := Release{Tag: "release-2026", Assets: []Asset{
		{Name: "emu-win-release.7z"},
		{Name: "emu-win-release-vs22.7z"},
		{Name: "emu-win-release-vs26.7z"},
	}}
	asset, err := SelectEmulator(release)
	if err != nil {
		t.Fatal(err)
	}
	if asset.Name != "emu-win-release-vs22.7z" {
		t.Fatalf("chose %q", asset.Name)
	}
	release.Assets = []Asset{release.Assets[0], release.Assets[2]}
	asset, err = SelectEmulator(release)
	if err != nil || asset.Name != "emu-win-release-vs26.7z" {
		t.Fatalf("fallback: %q %v", asset.Name, err)
	}
	release.Assets = release.Assets[:1]
	asset, err = SelectEmulator(release)
	if err != nil || asset.Name != "emu-win-release.7z" {
		t.Fatalf("generic: %q %v", asset.Name, err)
	}
	release.Assets = nil
	if _, err := SelectEmulator(release); err == nil {
		t.Fatal("no emulator asset must fail")
	}
}

func TestAssetSHA256(t *testing.T) {
	asset := Asset{Digest: "sha256:ABCDEF"}
	if asset.SHA256() != "abcdef" {
		t.Fatalf("%q", asset.SHA256())
	}
	if (Asset{Digest: "md5:abcd"}).SHA256() != "" {
		t.Fatal("a non-sha256 digest is ignored")
	}
	if (Asset{}).SHA256() != "" {
		t.Fatal("an empty digest is ignored")
	}
}

func TestClientRetriesServerErrors(t *testing.T) {
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts < 3 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(Release{Tag: "v9"})
	}))
	defer server.Close()
	client := NewClient()
	client.BaseURL = server.URL
	client.sleep = func(time.Duration) {}
	release, err := client.Latest(context.Background(), "owner/repo")
	if err != nil {
		t.Fatal(err)
	}
	if release.Tag != "v9" || attempts != 3 {
		t.Fatalf("tag %q after %d attempts", release.Tag, attempts)
	}
}

func TestClientHonoursRetryAfter(t *testing.T) {
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts == 1 {
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_ = json.NewEncoder(w).Encode(Release{Tag: "v9"})
	}))
	defer server.Close()
	client := NewClient()
	client.BaseURL = server.URL
	var waits []time.Duration
	client.sleep = func(wait time.Duration) { waits = append(waits, wait) }
	if _, err := client.Latest(context.Background(), "owner/repo"); err != nil {
		t.Fatal(err)
	}
	if len(waits) != 1 || waits[0] != 7*time.Second {
		t.Fatalf("waits %v", waits)
	}
}

func TestClientReportsTheApiMessage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]string{"message": "Not Found"})
	}))
	defer server.Close()
	client := NewClient()
	client.BaseURL = server.URL
	_, err := client.Latest(context.Background(), "owner/repo")
	if err == nil || !contains(err.Error(), "Not Found") {
		t.Fatalf("error %v", err)
	}
}

func TestDownloadWritesTheFile(t *testing.T) {
	payload := []byte("archive bytes")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer server.Close()
	dir := t.TempDir()
	target := filepath.Join(dir, "file.zip")
	var last int64
	client := NewClient()
	if err := client.Download(context.Background(), server.URL, target, func(done int64, total int64) {
		last = done
	}); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != string(payload) {
		t.Fatalf("content %q", content)
	}
	if last != int64(len(payload)) {
		t.Fatalf("progress %d", last)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("a temporary file was left behind: %v", entries)
	}
}

func TestManifestRoundTrip(t *testing.T) {
	cache := Cache{Root: t.TempDir()}
	if err := cache.Ensure(); err != nil {
		t.Fatal(err)
	}
	if _, ok := cache.ReadManifest(FullReleaseManifest); ok {
		t.Fatal("an empty cache has no manifest")
	}
	manifest := Manifest{Repo: CompanionRepo, Tag: "v1", Version: "v1", FetchedAt: time.Now(), Extracted: "/tmp/x"}
	if err := cache.WriteManifest(FullReleaseManifest, manifest); err != nil {
		t.Fatal(err)
	}
	loaded, ok := cache.ReadManifest(FullReleaseManifest)
	if !ok || loaded.Tag != "v1" {
		t.Fatalf("loaded %+v, %v", loaded, ok)
	}
}

func contains(haystack string, needle string) bool {
	return len(haystack) >= len(needle) && (stringIndex(haystack, needle) >= 0)
}

func stringIndex(haystack string, needle string) int {
	for index := 0; index+len(needle) <= len(haystack); index++ {
		if haystack[index:index+len(needle)] == needle {
			return index
		}
	}
	return -1
}
