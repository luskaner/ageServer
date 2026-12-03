package downloads

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Cache is the on-disk store of downloaded and extracted releases.
//
// It lives under os.UserCacheDir, not next to the executable: an installation
// under Program Files or a macOS bundle is read-only. The settings that may be
// changed live in os.UserConfigDir instead.
type Cache struct {
	Root string
}

// DefaultCacheRoot is `<user cache>/ageServerLauncherCompanion`.
func DefaultCacheRoot() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("locate the user cache folder: %w", err)
	}
	return filepath.Join(base, "ageServerLauncherCompanion"), nil
}

// Ensure creates the cache layout.
func (c Cache) Ensure() error {
	for _, dir := range []string{c.DownloadsDir(), filepath.Join(c.Root, "full_release"), filepath.Join(c.Root, "emulator"), filepath.Join(c.Root, "manifests"), filepath.Join(c.Root, "logs")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create %s: %w", dir, err)
		}
	}
	return nil
}

// DownloadsDir holds the downloaded files.
func (c Cache) DownloadsDir() string { return filepath.Join(c.Root, "downloads") }

// FullReleaseDir is where a version is extracted.
func (c Cache) FullReleaseDir(version string) string {
	return filepath.Join(c.Root, "full_release", version)
}

// EmulatorDir is where an emulator release is extracted.
func (c Cache) EmulatorDir(tag string) string {
	return filepath.Join(c.Root, "emulator", tag)
}

// ManifestPath is the manifest of one artifact set.
func (c Cache) ManifestPath(name string) string {
	return filepath.Join(c.Root, "manifests", name+".json")
}

// Manifest records what was downloaded so a later run can verify it offline.
type Manifest struct {
	Repo      string          `json:"repo"`
	Tag       string          `json:"tag"`
	Version   string          `json:"version,omitempty"`
	FetchedAt time.Time       `json:"fetchedAt"`
	Assets    []ManifestAsset `json:"assets"`
	// Extracted is the folder name the archive was extracted into.
	Extracted string `json:"extracted,omitempty"`
	Source    string `json:"source"`
}

// ManifestAsset is one file of the manifest.
type ManifestAsset struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// AssetNamed finds an entry by name.
func (m Manifest) AssetNamed(name string) (ManifestAsset, bool) {
	for _, asset := range m.Assets {
		if asset.Name == name {
			return asset, true
		}
	}
	return ManifestAsset{}, false
}

// ReadManifest loads a manifest. A missing one is not an error: it only means
// there is nothing cached to fall back to.
func (c Cache) ReadManifest(name string) (Manifest, bool) {
	content, err := os.ReadFile(c.ManifestPath(name))
	if err != nil {
		return Manifest{}, false
	}
	var manifest Manifest
	if err := json.Unmarshal(content, &manifest); err != nil {
		return Manifest{}, false
	}
	return manifest, true
}

// WriteManifest saves a manifest atomically.
func (c Cache) WriteManifest(name string, manifest Manifest) error {
	content, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	content = append(content, '\n')
	path := c.ManifestPath(name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp*")
	if err != nil {
		return err
	}
	nameTemp := temp.Name()
	if _, err := temp.Write(content); err != nil {
		_ = temp.Close()
		_ = os.Remove(nameTemp)
		return err
	}
	if err := temp.Close(); err != nil {
		_ = os.Remove(nameTemp)
		return err
	}
	if err := os.Rename(nameTemp, path); err != nil {
		_ = os.Remove(nameTemp)
		return err
	}
	return nil
}

// Remove deletes a cached file, ignoring one that is not there.
func Remove(path string) error {
	err := os.Remove(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// stale reports a cached file whose size does not match the manifest.
func stale(asset ManifestAsset) bool {
	stat, err := os.Stat(asset.Path)
	if err != nil {
		return true
	}
	return asset.Size > 0 && stat.Size() != asset.Size
}
