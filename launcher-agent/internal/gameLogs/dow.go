package gameLogs

import (
	"os"
	"path/filepath"
)

type GameDoW struct{}

// Paths returns Dawn of War - Definitive Edition log files.
// CopyGameLogs passes userData.NewPath(basePath, game.DoW), which points to
// <userProfile>/AppData/Roaming/Relic Entertainment/Dawn of War on Windows as
// well as inside Proton, Wine, and CrossOver prefixes.
func (g GameDoW) Paths(path string) (paths []string) {
	candidate := filepath.Join(path, "warnings.log")
	if f, err := os.Stat(candidate); err == nil && !f.IsDir() {
		paths = append(paths, candidate)
	}
	return
}
