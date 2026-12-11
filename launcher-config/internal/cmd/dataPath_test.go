package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

// theBinariesFolder is the folder the test binary runs from: what the guard has
// to reject however it is spelled.
func theBinariesFolder(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Skipf("cannot name the executable of the test binary: %v", err)
	}
	return filepath.Dir(exe)
}

// The two folders the guard is about, spelled plainly: the directory of the
// executable and the working directory. This is the behaviour the guard already
// had, pinned so the os.SameFile addition cannot lose it.
func TestDataPathNamesTheBinariesRejectsTheExeDirectoryAndTheWorkingDirectory(t *testing.T) {
	saveCmdDeps(t)
	binaries := theBinariesFolder(t)

	if !dataPathNamesTheBinaries(binaries) {
		t.Fatalf("the directory of the executable %q was accepted as a data path", binaries)
	}

	workingDir, err := os.Getwd()
	if err != nil {
		t.Skipf("cannot name the working directory: %v", err)
	}
	if !dataPathNamesTheBinaries(workingDir) {
		t.Fatalf("the working directory %q was accepted as a data path", workingDir)
	}

	// A different folder is a data path, which is the whole point of the guard:
	// it must not reject everything.
	if dataPathNamesTheBinaries(t.TempDir()) {
		t.Fatal("an unrelated temporary folder was rejected as a data path")
	}
}

// The textual comparison stays the fast path: it answers even when nothing can
// be stat-ed, so a folder that is not there yet is still compared.
func TestDataPathNamesTheBinariesFallsBackToTheTextualComparison(t *testing.T) {
	saveCmdDeps(t)
	binaries := theBinariesFolder(t)
	statFn = func(string) (os.FileInfo, error) { return nil, os.ErrNotExist }

	if !dataPathNamesTheBinaries(binaries) {
		t.Fatalf("the directory of the executable %q was accepted because it could not be stat-ed", binaries)
	}
	// Windows only differs in the case, and the fallback keeps ignoring it.
	if workingDir, err := os.Getwd(); err == nil && !dataPathNamesTheBinaries(workingDir) {
		t.Fatalf("the working directory %q was accepted because it could not be stat-ed", workingDir)
	}
	unrelated := t.TempDir()
	if dataPathNamesTheBinaries(unrelated) {
		t.Fatalf("an unrelated folder %q was rejected although its stat failed", unrelated)
	}
}

// DECIDED AND PINNED HERE: a path that points at the binaries through an alias is
// the binaries folder too. Junctions (mklink /J), `subst` drives and the 8.3
// short name of a folder all name the same place under another name, and a
// textual comparison cannot see it, so the guard asks the file system.
//
// LIMITE DEL ENTORNO: creating the alias is not something a test can always do.
// On Windows os.Symlink needs the symlink privilege (or developer mode) and
// mklink /J needs a shell, so the real-alias half runs only where the alias could
// be created and says so in the log otherwise. The answer of the file system is
// pinned in both environments through the sameFileFn seam, which is the same
// comparison os.SameFile performs on the two stats.
func TestDataPathNamesTheBinariesRejectsAnAliasOfTheFolder(t *testing.T) {
	saveCmdDeps(t)
	binaries := theBinariesFolder(t)
	workingDir, err := os.Getwd()
	if err != nil {
		t.Skipf("cannot name the working directory: %v", err)
	}
	directory := binaries
	if directory == workingDir {
		// Either one is enough: an alias must be rejected against both.
		directory = workingDir
	}

	alias := filepath.Join(t.TempDir(), "same-folder-alias")
	if linkErr := os.Symlink(directory, alias); linkErr != nil {
		t.Logf("no real alias in this environment (%v): the sameFileFn seam covers the SameFile answer", linkErr)
	} else {
		if textuallySameFolder(alias, directory) {
			t.Fatalf("the fixture proves nothing: %q and %q are textually equal", alias, directory)
		}
		if !dataPathNamesTheBinaries(alias) {
			t.Fatalf("an alias of %q (%s) was accepted as a data path", directory, alias)
		}
	}

	// The seam: two names that stat to the same file are the same folder, which
	// is what a junction, a subst drive and a short name look like to os.SameFile.
	info, statErr := os.Stat(directory)
	if statErr != nil {
		t.Fatalf("stat %q: %v", directory, statErr)
	}
	statFn = func(string) (os.FileInfo, error) { return info, nil }
	sameFileFn = func(a os.FileInfo, b os.FileInfo) bool { return a == info && b == info }

	other := filepath.Join(t.TempDir(), "not", "the", "binaries")
	if textuallySameFolder(other, binaries) || textuallySameFolder(other, workingDir) {
		t.Fatalf("the fixture proves nothing: %q is textually one of the guarded folders", other)
	}
	if !dataPathNamesTheBinaries(other) {
		t.Fatalf("a path that stats to the same folder as %q (%s) was accepted as a data path", directory, other)
	}

	// And the other side of the seam: two names that stat to different files are
	// different folders, and the textual answer stands (they are different here).
	sameFileFn = func(a os.FileInfo, b os.FileInfo) bool { return false }
	if dataPathNamesTheBinaries(other) {
		t.Fatalf("a path that stats to a different folder (%s) was rejected as the binaries folder", other)
	}
}
