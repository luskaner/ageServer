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
	// Mode is the welcome page's answer: "simple" or "advanced".
	Mode    string `json:"mode"`
	GameID  string `json:"gameId"`
	GameDir string `json:"gameDir"`
	// GameSource is how the folder was chosen: auto, steam, steam_official,
	// msstore, steam_wine, steam_crossover or folder.
	GameSource string `json:"gameSource"`
	EmuDir     string `json:"emuDir"`
	// LauncherRoot is the last launcher installation used.
	LauncherRoot string `json:"launcherRoot"`
	// The optional battle-server-manager step: whether it is configured, the
	// manager installation and the game's BattleServer.exe.
	BattleServerEnabled bool   `json:"battleServerEnabled"`
	BattleServerDir     string `json:"battleServerDir"`
	BattleServerExe     string `json:"battleServerExe"`
	// CacheRoot overrides the default cache folder.
	CacheRoot string         `json:"cacheRoot"`
	User      usercfg.Values `json:"user"`
	// DLCs is the last DLC selection, by id. DLCsSaved records that the user
	// finished that step, so the rail does not show it pending after a restart.
	DLCs      []string `json:"dlcs"`
	DLCsSaved bool     `json:"dlcsSaved"`
	UnlockAll bool     `json:"unlockAll"`
	// DLCMode is how the DLC page was filled: "manual" or "steam".
	DLCMode string `json:"dlcMode"`
	// SteamID is the account Steam's sign-in identified, remembered so the
	// next run does not ask again. It is not a credential: the session lives in
	// the embedded Steam window, and the DLCs are read from Steam's owned apps.
	SteamID string `json:"steamId"`
	// OptionalDLLs are the optional DLLs the user ticked.
	OptionalDLLs []string `json:"optionalDlls"`
	// Isolation is the answer to the userData question.
	Isolate       bool   `json:"isolate"`
	IsolationAuto bool   `json:"isolationAuto"`
	IsolationBase string `json:"isolationBase"`
	// CertificateMode remembers whether the emulator or the system handles
	// certificates and hosts. It is empty on an older settings file, which
	// defaults to the emulator for a Goldberg installation.
	CertificateMode string `json:"certificateMode"`
	// OverrideHostsCerts and SigKey record the arguments the user confirmed.
	OverrideHostsCerts bool `json:"overrideHostsCerts"`
	SigKey             bool `json:"sigKey"`
	// StartLauncher is the summary's answer: open the launcher when the
	// assistant closes. StartLauncherSet distinguishes "not chosen yet", which
	// defaults to true, from an explicit no.
	StartLauncher    bool `json:"startLauncher"`
	StartLauncherSet bool `json:"startLauncherSet"`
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
