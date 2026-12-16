// Package game finds the installed games.
//
// Detection is a best effort on the machine the assistant runs on: Steam's
// libraries through the ageServer module the launcher itself uses, and a manual
// folder whose marker executable names the game. A folder under WindowsApps is
// reported as the Xbox install it is, because the README configures the Steam
// version only.
package game

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	agegame "github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/common/game/steam"
)

// AppIDs is the Steam application id of every supported game, the same table
// the emulator's ColdClientLoader.ini needs.
var AppIDs = map[string]string{
	agegame.AoE1: "1017900",
	agegame.AoE2: "813780",
	agegame.AoE3: "933110",
	agegame.AoE4: "1466860",
	agegame.AoM:  "1934680",
	agegame.DoW:  "3556750",
}

// ExeMarkers is the executable that identifies a manual folder.
var ExeMarkers = map[string]string{
	agegame.AoE1: "AoEDE_s.exe",
	agegame.AoE2: "AoE2DE_s.exe",
	agegame.AoE3: "AoE3DE_s.exe",
	agegame.AoE4: "RelicCardinal.exe",
	agegame.AoM:  "AoMRT_s.exe",
	agegame.DoW:  "W40k.exe",
}

// Source says where a detected installation came from.
type Source string

const (
	SourceSteam  Source = "steam"
	SourceFolder Source = "folder"
	// SourceStore is an installation registered by the Microsoft Store.
	SourceStore Source = "msstore"
)

// Found is one installation the window can offer.
type Found struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Path  string `json:"path"`
	AppID string `json:"appId"`
	// Exe is the marker executable inside Path.
	Exe string `json:"exe"`
	// Source is where the path came from.
	Source Source `json:"source"`
	// WindowsApps marks a Microsoft Store install, which the README does not
	// configure.
	WindowsApps bool `json:"windowsApps"`
}

// GameExe is the marker executable's name for a game.
func GameExe(gameID string) string {
	return ExeMarkers[gameID]
}

// AppID is the Steam application id for a game.
func AppID(gameID string) string {
	return AppIDs[gameID]
}

// ExePath is the marker executable inside an installation folder.
func ExePath(folder string, gameID string) string {
	marker := GameExe(gameID)
	if marker == "" {
		return ""
	}
	return filepath.Join(folder, marker)
}

// DetectAll scans the Steam libraries and, on Windows, the Microsoft Store
// registrations for every supported game.
//
// The scan is read-only and each game is looked up independently: one game
// missing does not stop the others, and a machine without Steam simply returns
// nothing.
func DetectAll() []Found {
	found := make([]Found, 0, len(agegame.Catalog)*2)
	for _, info := range agegame.Catalog {
		detected, ok := steam.NewGame(info.ID)
		if ok {
			folder := detected.Path()
			if folder != "" {
				found = append(found, describe(info, folder, SourceSteam))
			}
		}
		found = append(found, storeInstalls(info.ID)...)
	}
	return dedupeInstalls(found)
}

// DetectGameInstalls lists every installation of one game the assistant can
// see: Steam first, then the Microsoft Store. A game can be installed twice,
// and the wizard shows both paths instead of picking one silently.
func DetectGameInstalls(gameID string) []Found {
	info, ok := agegame.InfoFor(gameID)
	if !ok {
		return nil
	}
	found := make([]Found, 0, 2)
	if detected, ok := steam.NewGame(gameID); ok {
		if folder := detected.Path(); folder != "" {
			found = append(found, describe(info, folder, SourceSteam))
		}
	}
	found = append(found, storeInstalls(gameID)...)
	return dedupeInstalls(found)
}

// dedupeInstalls keeps one entry per folder, with the first source winning.
func dedupeInstalls(found []Found) []Found {
	seen := make(map[string]bool, len(found))
	unique := make([]Found, 0, len(found))
	for _, entry := range found {
		key := strings.ToLower(filepath.Clean(entry.Path))
		if seen[key] {
			continue
		}
		seen[key] = true
		unique = append(unique, entry)
	}
	return unique
}

// Detect asks Steam for one game.
func Detect(gameID string) (Found, bool) {
	info, ok := agegame.InfoFor(gameID)
	if !ok {
		return Found{}, false
	}
	detected, ok := steam.NewGame(gameID)
	if !ok {
		return Found{}, false
	}
	folder := detected.Path()
	if folder == "" {
		return Found{}, false
	}
	return describe(info, folder, SourceSteam), true
}

// Identify names the game a manual folder holds.
func Identify(folder string) (string, bool) {
	for _, info := range agegame.Catalog {
		if exists(filepath.Join(folder, GameExe(info.ID))) {
			return info.ID, true
		}
	}
	return "", false
}

// ValidateFolder checks that a folder holds the selected game.
func ValidateFolder(folder string, gameID string) error {
	info, ok := agegame.InfoFor(gameID)
	if !ok {
		return fmt.Errorf("unsupported game %q", gameID)
	}
	if folder == "" {
		return fmt.Errorf("choose the folder where %s is installed", info.Name)
	}
	stat, err := os.Stat(folder)
	if err != nil {
		return fmt.Errorf("%s does not exist", folder)
	}
	if !stat.IsDir() {
		return fmt.Errorf("%s is not a folder", folder)
	}
	if !exists(ExePath(folder, gameID)) {
		return fmt.Errorf("%s does not contain %s", folder, GameExe(gameID))
	}
	return nil
}

// ManualFound builds the candidate of a manually chosen folder.
func ManualFound(folder string, gameID string) Found {
	info, _ := agegame.InfoFor(gameID)
	return describe(info, filepath.Clean(folder), SourceFolder)
}

func describe(info agegame.Info, folder string, source Source) Found {
	absolute, err := filepath.Abs(folder)
	if err == nil {
		folder = absolute
	}
	return Found{
		ID:          info.ID,
		Name:        info.Name,
		Path:        folder,
		AppID:       AppID(info.ID),
		Exe:         ExePath(folder, info.ID),
		Source:      source,
		WindowsApps: IsWindowsApps(folder),
	}
}

// IsWindowsApps reports a Microsoft Store install path.
func IsWindowsApps(folder string) bool {
	for _, part := range strings.FieldsFunc(folder, func(r rune) bool { return r == '\\' || r == '/' }) {
		if strings.EqualFold(part, "WindowsApps") {
			return true
		}
	}
	return false
}

// exists is case-insensitive on Windows and exact elsewhere, which is how the
// filesystem itself behaves.
func exists(path string) bool {
	if path == "" {
		return false
	}
	if _, err := os.Stat(path); err == nil {
		return true
	}
	if runtime.GOOS != "windows" {
		return false
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		return false
	}
	want := strings.ToLower(filepath.Base(path))
	for _, entry := range entries {
		if strings.ToLower(entry.Name()) == want {
			return true
		}
	}
	return false
}
