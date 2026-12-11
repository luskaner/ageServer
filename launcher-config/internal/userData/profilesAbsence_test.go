package userData

// The enumeration of the profiles answers three states, and the difference
// between them is what a machine where the game was never played depends on: a
// data path that is valid but has no folder for the game is the NORMAL state of
// most machines, so a backup/restore there has nothing to do and creates nothing.
// Failing it made the revert exit non-zero (ErrProfilesRestore) and keep its
// journal entry forever. Everything else — the folder is there but is a file, or
// it cannot be inspected — may be hiding the data and stays a failure.
//
// Everything here runs on real trees under t.TempDir(), through the exported
// BackupProfiles/RestoreProfiles (the enumeration included). Nothing touches state
// outside it.

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	commonUserData "github.com/luskaner/ageServer/launcher-common/userData"
)

// absentGameFixture is a data path that is a valid, existing, absolute directory
// with no folder for the game under it: the case of a game the user never played.
func absentGameFixture(t *testing.T) (base string, p *commonUserData.Path, gameFolder string) {
	t.Helper()
	base = t.TempDir()
	p = commonUserData.NewPath(base, "age2")
	if p == nil {
		t.Fatalf("NewPath refused the absolute base %q", base)
	}
	gameFolder = p.String()
	if _, err := os.Stat(gameFolder); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the fixture must start without the game folder, stat %q = %v", gameFolder, err)
	}
	return base, p, gameFolder
}

// Criterio: el directorio del juego NO existe -> ResultNothingToDo, y nada se crea.
func TestProfilesWithoutTheGameFolderIsANoOpThatCreatesNothing(t *testing.T) {
	base, p, gameFolder := absentGameFixture(t)
	before := snapshotTree(t, base)

	if got := RestoreProfiles(p, false); got != ResultNothingToDo {
		t.Fatalf("RestoreProfiles without the game folder = %v, want ResultNothingToDo", got)
	}
	if got := RestoreProfiles(p, true); got != ResultNothingToDo {
		t.Fatalf("RestoreProfiles(reverseFailed=true) without the game folder = %v, want ResultNothingToDo", got)
	}
	if got := BackupProfiles(p); got != ResultNothingToDo {
		t.Fatalf("BackupProfiles without the game folder = %v, want ResultNothingToDo", got)
	}
	// The success view the old callers use agrees: a no-op is a success.
	if !runProfileMethod(p, backupProfile, true) {
		t.Fatal("runProfileMethod must read the absence as a success")
	}

	after := snapshotTree(t, base)
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("the operations created something in the data path: before = %v, after = %v", before, after)
	}
	if _, err := os.Stat(gameFolder); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the game folder %q was created by a backup/restore: %v", gameFolder, err)
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("the data path is not empty: %v", entries)
	}
}

// Criterio: el directorio existe pero NO es un directorio -> ResultFailed, porque
// lo que ocupe su sitio puede estar escondiendo los datos.
func TestProfilesWithTheGameFolderAsAFileFails(t *testing.T) {
	base, p, gameFolder := absentGameFixture(t)
	if err := os.MkdirAll(filepath.Dir(gameFolder), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gameFolder, []byte("not a folder"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := snapshotTree(t, base)

	if got := RestoreProfiles(p, false); got != ResultFailed {
		t.Fatalf("RestoreProfiles with a file where the game folder goes = %v, want ResultFailed", got)
	}
	if got := BackupProfiles(p); got != ResultFailed {
		t.Fatalf("BackupProfiles with a file where the game folder goes = %v, want ResultFailed", got)
	}
	// A failure is not an excuse to write: the blocker and its content stay as they
	// were, and nothing is moved into a .bak next to it.
	after := snapshotTree(t, base)
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("a failed enumeration changed the tree: before = %v, after = %v", before, after)
	}
}

// Criterio: cualquier otro error (permisos, I/O) -> ResultFailed. Las permisos no
// se pueden provocar en todas las plataformas (y en Windows no existen de la misma
// forma), asi que el error se inyecta por el seam del stat y se prueba tambien el
// caso real cuando el sistema lo permite.
func TestProfilesWithAnUnreadableGameFolderFails(t *testing.T) {
	t.Run("error de E/S inyectado", func(t *testing.T) {
		_, p, _ := absentGameFixture(t)
		orig := statFn
		defer func() { statFn = orig }()
		ioErr := errors.New("the disk returned an I/O error")
		statFn = func(string) (os.FileInfo, error) { return nil, ioErr }

		if got := RestoreProfiles(p, false); got != ResultFailed {
			t.Fatalf("RestoreProfiles with an unreadable folder = %v, want ResultFailed", got)
		}
		if got := BackupProfiles(p); got != ResultFailed {
			t.Fatalf("BackupProfiles with an unreadable folder = %v, want ResultFailed", got)
		}
	})

	t.Run("carpeta del juego sin permisos", func(t *testing.T) {
		if os.Getuid() == 0 {
			t.Skip("root ignores directory permissions")
		}
		_, p, gameFolder := absentGameFixture(t)
		if err := os.MkdirAll(gameFolder, 0o755); err != nil {
			t.Fatal(err)
		}
		// The folder is there and is a directory, but its entries cannot be read.
		if err := os.Chmod(gameFolder, 0o000); err != nil {
			t.Skipf("this file system does not support restrictive modes: %v", err)
		}
		t.Cleanup(func() { _ = os.Chmod(gameFolder, 0o755) })
		var err error
		if _, err = os.ReadDir(gameFolder); !errors.Is(err, os.ErrPermission) {
			t.Skipf("the environment still allows reading the folder (%v): the seam covers this case", err)
		}

		if got := RestoreProfiles(p, false); got != ResultFailed {
			t.Fatalf("RestoreProfiles without permissions on the game folder = %v, want ResultFailed", got)
		}
		if got := BackupProfiles(p); got != ResultFailed {
			t.Fatalf("BackupProfiles without permissions on the game folder = %v, want ResultFailed", got)
		}
	})
}

// The three states are also pinned at the enumeration level, which is where the
// distinction lives: it is the one thing the Result cannot say by itself.
func TestSetProfileDataDistinguishesAbsenceFromAnUnreadableFolder(t *testing.T) {
	t.Run("ausencia probada", func(t *testing.T) {
		_, p, _ := absentGameFixture(t)
		if got := setProfileData(p); got != profilesAbsent {
			t.Fatalf("setProfileData without the game folder = %v, want profilesAbsent", got)
		}
		if len(profiles) != 0 {
			t.Fatalf("profiles = %v, want none", profiles)
		}
	})

	t.Run("no es un directorio", func(t *testing.T) {
		_, p, gameFolder := absentGameFixture(t)
		if err := os.MkdirAll(filepath.Dir(gameFolder), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(gameFolder, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if got := setProfileData(p); got != profilesUnreadable {
			t.Fatalf("setProfileData with a file as the game folder = %v, want profilesUnreadable", got)
		}
	})

	t.Run("ruta invalida", func(t *testing.T) {
		if got := setProfileData(nil); got != profilesUnreadable {
			t.Fatalf("setProfileData(nil) = %v, want profilesUnreadable", got)
		}
	})

	t.Run("carpeta del juego con perfiles", func(t *testing.T) {
		// The control case: with a real game folder the enumeration goes on, so the
		// absence answer above cannot be the answer to everything.
		f := newProfilesFixture(t)
		f.writeProfile(contractProfile, activeDataMarker)
		if got := setProfileData(f.p); got != profilesEnumerated {
			t.Fatalf("setProfileData with a profile = %v, want profilesEnumerated", got)
		}
		if len(profiles) != 1 || profiles[0].Path != f.activePath(contractProfile) {
			t.Fatalf("profiles = %v, want the one active profile %q", profiles, f.activePath(contractProfile))
		}
	})
}
