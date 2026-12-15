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
	if candidate := filepath.Join(path, "warnings.log"); isRegularFile(candidate) {
		paths = append(paths, candidate)
	}
	return
}

func isRegularFile(p string) bool {
	f, err := os.Stat(p)
	return err == nil && !f.IsDir()
}
