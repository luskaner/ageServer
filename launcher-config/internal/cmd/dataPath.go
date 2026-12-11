package cmd

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	commonLogger "github.com/luskaner/ageServer/common/logger"
	commonUi "github.com/luskaner/ageServer/launcher-common/ui"
)

// sameFileFn is os.SameFile behind a seam, because a test cannot always build
// the real thing: telling two names of the same folder apart needs a junction, a
// subst drive or an 8.3 short name on Windows, and creating one is a privilege
// the test runner may not have. The seam is what lets a test pin the behaviour
// when the environment cannot produce the alias.
var sameFileFn = os.SameFile

// textuallySameFolder compares two folder names after cleaning them, and ignores
// the case on Windows, where the file system does.
//
// It is the fast path of sameFolder and, on its own, the answer whenever the
// folders cannot be inspected.
func textuallySameFolder(a string, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

// statSameFolder reports whether two folder names that are spelled differently
// are the same folder on disk.
//
// A textual comparison is not enough: a junction (mklink /J), a `subst` drive
// and the 8.3 short name of a folder are three more names for the binaries' own
// directory, and comparing strings sees four different folders. Two names that
// stat to the same file are the same folder, which is what os.SameFile answers.
//
// A stat that fails proves nothing about being a different folder, so the
// comparison falls back to the textual answer the caller already had.
func statSameFolder(a string, b string) bool {
	infoA, errA := statFn(a)
	if errA != nil || infoA == nil {
		return false
	}
	infoB, errB := statFn(b)
	if errB != nil || infoB == nil {
		return false
	}
	return sameFileFn(infoA, infoB)
}

// sameFolder compares two folder names: textually first, and — when the names do
// not match — by asking the file system whether they are the same folder.
func sameFolder(a string, b string) bool {
	return textuallySameFolder(a, b) || statSameFolder(a, b)
}

// dataPathNamesTheBinaries reports whether dataPath is the folder the process
// runs from: the directory of its own executable (the binaries chdir there with
// common.ChdirToExe, so it is usually also the working directory) or the working
// directory itself.
//
// It is the check both runs of the launcher share, because the setup and the
// revert have to agree on what a data path is: a data path pointing there makes
// the isolated user data a Games folder next to the executables, which is
// neither the game's data nor a folder the user asked for.
//
// The comparison goes through sameFolder, so an alias of those folders (a
// junction, a subst drive, a short name) is the same folder and is rejected too.
func dataPathNamesTheBinaries(dataPath string) bool {
	if exePath, err := os.Executable(); err == nil && sameFolder(dataPath, filepath.Dir(exePath)) {
		return true
	}
	if workingDir, err := os.Getwd(); err == nil && sameFolder(dataPath, workingDir) {
		return true
	}
	return false
}

// rejectDataPathAtTheBinaries reports the data path that points at the folder the
// process runs from, and answers whether it was rejected.
//
// The message is one place on purpose: the setup and the revert reject the same
// path for the same reason, and the user has to read the same explanation from
// either of them. What changes is the consequence (the setup starts nothing, the
// revert keeps its journal entries), which is the caller's decision.
func rejectDataPathAtTheBinaries(dataPath string) bool {
	if !dataPathNamesTheBinaries(dataPath) {
		return false
	}
	commonLogger.Println(commonUi.Fail("The data path %s is the directory the executables run from", dataPath))
	commonLogger.Println(commonUi.Detail("Point --dataPath at the game user data folder, never at the binaries: the isolated data must not be created next to them."))
	return true
}
