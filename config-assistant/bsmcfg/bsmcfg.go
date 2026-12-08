// Package bsmcfg locates a battle-server-manager installation and edits the
// game's config.<game>.toml, the document the manager reads to find the
// BattleServer.exe it starts.
//
// The manager chdirs to its own executable and reads `resources/` and `.`, so
// the document lives next to the manager, not next to the launcher. The
// launcher finds the manager in `battle-server-manager/` beside itself (or in
// its parent), which is the layout the full archive ships.
package bsmcfg

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/luskaner/ageServer/common/bsManagerConfig"
	agegame "github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/common/tomledit"

	"github.com/luskaner/ageServer/config-assistant/fsutil"
)

// ManagerName is the manager's executable name on this platform.
func ManagerName() string {
	if runtime.GOOS == "windows" {
		return "battle-server-manager.exe"
	}
	return "battle-server-manager"
}

// ManagerExe is the manager's executable inside its folder.
func ManagerExe(dir string) string {
	return filepath.Join(dir, ManagerName())
}

// Candidates lists the folders the launcher looks in for the manager, in the
// same order as executables.FindPath: a `battle-server-manager/` beside the
// launcher, the launcher's parent, and a `battle-server-manager/` there.
func Candidates(launcherRoot string) []string {
	root := filepath.Clean(strings.TrimSpace(launcherRoot))
	if root == "" || root == "." {
		return nil
	}
	parent := filepath.Dir(root)
	return []string{
		filepath.Join(root, "battle-server-manager"),
		parent,
		filepath.Join(parent, "battle-server-manager"),
	}
}

// Find returns the first candidate that holds the manager, or "".
func Find(launcherRoot string) string {
	for _, candidate := range Candidates(launcherRoot) {
		if ValidateManager(candidate) == nil {
			return candidate
		}
	}
	return ""
}

// ConfigPath is the document the manager reads for a game.
func ConfigPath(managerDir string, gameID string) string {
	if strings.TrimSpace(managerDir) == "" {
		return ""
	}
	return filepath.Join(managerDir, "resources", "config."+gameID+".toml")
}

// ValidateManager reports why a folder is not a manager installation.
func ValidateManager(dir string) error {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return errors.New("choose the battle-server-manager folder")
	}
	info, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("%s does not exist", dir)
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a folder", dir)
	}
	exe := ManagerExe(dir)
	info, err = os.Stat(exe)
	if err != nil {
		return fmt.Errorf("%s does not contain %s", dir, ManagerName())
	}
	if info.IsDir() {
		return fmt.Errorf("%s is a folder, not the manager", exe)
	}
	return nil
}

// ValidateExecutable reports why a path is not a usable BattleServer.exe.
// "auto" is the manager's own resolution (Steam and Xbox; AoM and AoE IV use
// the AoE II: DE battle server), so it is always a valid value.
func ValidateExecutable(path string) error {
	path = strings.TrimSpace(path)
	if path == bsManagerConfig.Auto {
		return nil
	}
	if path == "" {
		return errors.New("choose the game's BattleServer.exe or use 'auto'")
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("%s does not exist", path)
	}
	if info.IsDir() {
		return fmt.Errorf("%s is a folder, not the executable", path)
	}
	return nil
}

// Result is what the edit did.
type Result struct {
	Path string `json:"path"`
	// Backup is the timestamped copy of a document that existed.
	Backup string `json:"backup"`
	// Created reports a document built from the template.
	Created bool `json:"created"`
}

// ApplyOptions is one edit of a game's manager document.
type ApplyOptions struct {
	ManagerDir string
	GameID     string
	// Exe is written to [Executable] Path: a path or "auto".
	Exe string
	// Stamp is the backup timestamp; empty means now.
	Stamp string
}

// Apply writes the BattleServer.exe path into the manager's per-game document,
// preserving its comments and every key it did not change.
func Apply(options ApplyOptions) (Result, error) {
	if _, ok := agegame.InfoFor(options.GameID); !ok {
		return Result{}, fmt.Errorf("unsupported game %q", options.GameID)
	}
	if err := ValidateManager(options.ManagerDir); err != nil {
		return Result{}, err
	}
	if err := ValidateExecutable(options.Exe); err != nil {
		return Result{}, err
	}
	path := ConfigPath(options.ManagerDir, options.GameID)
	content, existed, err := documentContent(options.ManagerDir, path)
	if err != nil {
		return Result{}, err
	}
	document, err := tomledit.Parse(content)
	if err != nil {
		return Result{}, fmt.Errorf("parse %s: %w", path, err)
	}
	if err := document.Ensure("Executable", "Path", quote(options.Exe)); err != nil {
		return Result{}, fmt.Errorf("write Executable.Path: %w", err)
	}
	stamp := options.Stamp
	if stamp == "" {
		stamp = fsutil.Timestamp(time.Now())
	}
	result := Result{Path: path, Created: !existed}
	if existed {
		result.Backup, err = fsutil.Backup(path, stamp)
		if err != nil {
			return result, err
		}
	}
	if err := fsutil.WriteFileAtomic(path, document.Bytes(), 0o644); err != nil {
		return result, err
	}
	return result, nil
}

// documentContent reads the document or seeds it from the manager's template.
func documentContent(managerDir string, path string) ([]byte, bool, error) {
	content, err := os.ReadFile(path)
	if err == nil {
		return content, true, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, false, fmt.Errorf("read %s: %w", path, err)
	}
	template := filepath.Join(managerDir, "resources", "config.game.toml")
	if content, err := os.ReadFile(template); err == nil {
		return content, false, nil
	}
	return []byte(minimalDocument), false, nil
}

// minimalDocument is the fallback when the manager ships no template. The
// manager fills every other value from its own defaults.
const minimalDocument = `# Per-game battle-server-manager configuration.

[Executable]
Path = 'auto'
`

// quote writes the value as a TOML literal string, which keeps a Windows path
// readable, and falls back to a basic string when the value cannot be literal.
func quote(value string) string {
	if !strings.ContainsAny(value, "'\r\n") {
		return "'" + value + "'"
	}
	return strconv.Quote(value)
}
