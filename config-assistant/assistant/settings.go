package assistant

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/luskaner/ageServer/config-assistant/usercfg"
)

// Settings is what the assistant remembers between runs.
//
// It is stored in os.UserConfigDir, not next to the executable: the cache holds
// downloads, which may be deleted at any time, and an installation under
// Program Files is read-only.
type Settings struct {
	TargetOS string `json:"targetOs"`
	GameID   string `json:"gameId"`
	GameDir  string `json:"gameDir"`
	EmuDir   string `json:"emuDir"`
	// LauncherRoot is the last launcher installation used.
	LauncherRoot string `json:"launcherRoot"`
	// CacheRoot overrides the default cache folder.
	CacheRoot string         `json:"cacheRoot"`
	User      usercfg.Values `json:"user"`
	// DLCs is the last DLC selection, by id. DLCsSaved records that the user
	// finished that step, so the rail does not show it pending after a restart.
	DLCs      []string `json:"dlcs"`
	DLCsSaved bool     `json:"dlcsSaved"`
	UnlockAll bool     `json:"unlockAll"`
	// OptionalDLLs are the optional DLLs the user ticked.
	OptionalDLLs []string `json:"optionalDlls"`
	// Isolation is the answer to the userData question.
	Isolate       bool   `json:"isolate"`
	IsolationAuto bool   `json:"isolationAuto"`
	IsolationBase string `json:"isolationBase"`
	// OverrideHostsCerts and SigKey record the arguments the user confirmed.
	OverrideHostsCerts bool `json:"overrideHostsCerts"`
	SigKey             bool `json:"sigKey"`
	// LauncherSkipped remembers that the user chose to finish without the
	// launcher's configuration.
	LauncherSkipped bool `json:"launcherSkipped"`
}

// settingsPath is `<user config>/config-assistant/settings.json`.
func settingsPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("locate the user configuration folder: %w", err)
	}
	return filepath.Join(dir, "config-assistant", "settings.json"), nil
}

// loadSettings reads the settings. The second result says whether a settings
// file was read: an absent file means the defaults, which is not the same as a
// file that records "isolation off".
func loadSettings() (Settings, bool) {
	settings := Settings{}
	path, err := settingsPath()
	if err != nil {
		return settings, false
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return settings, false
	}
	if err := json.Unmarshal(content, &settings); err != nil {
		return Settings{}, false
	}
	return settings, true
}

// save writes the settings atomically.
func (s Settings) save() error {
	path, err := settingsPath()
	if err != nil {
		return err
	}
	content, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	content = append(content, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(path), err)
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".settings*.tmp")
	if err != nil {
		return err
	}
	name := temp.Name()
	if _, err := temp.Write(content); err != nil {
		_ = temp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := temp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}
