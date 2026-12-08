package assistant

import (
	"os"
	"path/filepath"
)

// ArchiveRoot is the full archive folder that contains this assistant: the
// folder its executable is in when the assistant sits at the archive root, and
// the parent when it ships in its own folder (config-assistant/) beside the
// launcher, the server and the battle-server-manager.
//
// The simple setup uses it for the emulator folder, the downloads and the
// extractions, so the whole configuration stays inside the archive instead of
// a system temporary folder.
func ArchiveRoot() string {
	executable, err := os.Executable()
	if err != nil {
		return ""
	}
	dir := filepath.Dir(executable)
	parent := filepath.Dir(dir)
	for _, name := range []string{"launcher", "server", "battle-server-manager"} {
		if stat, err := os.Stat(filepath.Join(parent, name)); err == nil && stat.IsDir() {
			return parent
		}
	}
	return dir
}
