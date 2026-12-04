// Package xinput provides the XInput 1.4 DLL that Windows 7 lacks.
//
// The gbe_fork VS2022 emulator imports XINPUT1_4.dll, which Microsoft only
// ships as a system component from Windows 8 on. Windows 7 has XInput 1.3
// (xinput1_3.dll) instead. The companion repository builds a small forwarder
// under the XInput 1.4 name that forwards its exports to xinput1_3.dll, and
// publishes it in the signed full release. This package copies that forwarder
// from the already verified full release; no system file is renamed.
//
// The DLL has to sit next to the executable and not in the emulator folder:
// the loader injects steamclient64.dll into the game process, and Windows
// resolves its imports through the game executable's folder.
package xinput

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/luskaner/ageServer/config-assistant/fsutil"
	"github.com/luskaner/ageServer/config-assistant/targetos"
)

// Name is the DLL the emulator imports and the forwarder is published as.
const Name = "xinput1_4.dll"

// Needed reports whether the host is Windows 7, the only Windows without
// xinput1_4.dll. A Windows target prepared from another system cannot be
// helped here: only the target machine knows whether it needs the forwarder.
func Needed(target targetos.OS) bool {
	return target == targetos.Windows && needed()
}

// Install writes Name next to the game executable when it is needed. The
// forwarder comes from the extracted full release, which the caller already
// verified. It returns the path written, or "" when nothing had to be done.
func Install(fullReleaseDir string, gameDir string, target targetos.OS) (string, error) {
	if !Needed(target) {
		return "", nil
	}
	source, err := sourcePath(fullReleaseDir)
	if err != nil {
		return "", err
	}
	return installFrom(source, gameDir)
}

// sourcePath finds the forwarder in the full release. Recent releases ship it
// as xinput1_4.dll; an older one may have added the usual version suffix, so
// the base name is matched too.
func sourcePath(dir string) (string, error) {
	exact := filepath.Join(dir, Name)
	if stat, err := os.Stat(exact); err == nil && !stat.IsDir() {
		return exact, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", fmt.Errorf("look for %s in the full release: %w", Name, err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		base := strings.ToLower(entry.Name())
		if strings.HasSuffix(base, ".dll") && strings.Contains(base, "xinput1_4") {
			return filepath.Join(dir, entry.Name()), nil
		}
	}
	return "", fmt.Errorf("the full release does not contain %s; download a newer companion release", Name)
}

// installFrom copies source into dir, keeping a file that is already there:
// a game or a mod that brought its own xinput1_4.dll is left alone.
func installFrom(source string, dir string) (string, error) {
	target := filepath.Join(dir, Name)
	if stat, err := os.Stat(target); err == nil && !stat.IsDir() {
		return "", nil
	}
	if err := fsutil.CopyFileAtomic(source, target); err != nil {
		return "", fmt.Errorf("provide %s for Windows 7: %w", Name, err)
	}
	return target, nil
}
