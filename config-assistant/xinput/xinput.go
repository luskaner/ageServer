// Package xinput provides the XInput 1.4 DLL that Windows 7 lacks.
//
// The gbe_fork VS2022 emulator imports XINPUT1_4.dll, and the DLL only exists
// from Windows 8 on. Windows 7 ships xinput1_3.dll instead; both export
// XInputGetState and XInputSetState at the same ordinals, and the emulator
// imports them by ordinal. Copying the system xinput1_3.dll as xinput1_4.dll
// next to the game executable is the usual fix, and what this package does.
//
// The DLL has to sit next to the executable and not in the emulator folder:
// the loader injects steamclient64.dll into the game process, and Windows
// resolves its imports through the game executable's folder.
package xinput

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/luskaner/ageServer/config-assistant/fsutil"
	"github.com/luskaner/ageServer/config-assistant/targetos"
)

const (
	// Name is the DLL the emulator imports.
	Name = "xinput1_4.dll"
	// Source is the Windows 7 DLL the copy comes from.
	Source = "xinput1_3.dll"
)

// Needed reports whether the host is Windows 7, the only Windows without
// xinput1_4.dll. A Windows target prepared from another system cannot be
// helped here: the DLL has to come from the target machine.
func Needed(target targetos.OS) bool {
	return target == targetos.Windows && needed()
}

// Install writes Name next to the game executable when it is needed. It
// returns the path written, or "" when nothing had to be done.
func Install(dir string, target targetos.OS) (string, error) {
	if !Needed(target) {
		return "", nil
	}
	source, err := sourcePath()
	if err != nil {
		return "", err
	}
	return installFrom(source, dir)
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
