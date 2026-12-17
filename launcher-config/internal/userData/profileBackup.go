package userData

import (
	"errors"
	"io/fs"
	"os"

	commonLogger "github.com/luskaner/ageServer/common/logger"
	commonUi "github.com/luskaner/ageServer/launcher-common/ui"
	commonUserData "github.com/luskaner/ageServer/launcher-common/userData"
)

var profiles []Data

// statFn is the stat of the enumeration, behind a seam: the "cannot be inspected"
// case (no permissions, an I/O error) has to be testable on a system that cannot
// produce it on demand, and it is the case that must NOT be read as absence.
var statFn = os.Stat

// profileEnumeration is the outcome of looking for the profiles that hold data.
//
// It is not a Result because "there is no data folder at all" and "the folder is
// there and holds no profile" are both ResultNothingToDo for the caller of a
// backup/restore, yet only the first one proves there is nothing hidden behind the
// answer: a stranded .bak with no active folder looks like the second, so it must
// not be read as "nothing to do and nothing to hide". The fold into Result happens
// once, in runProfiles.
type profileEnumeration int

const (
	// profilesEnumerated: profiles holds what there is to switch.
	profilesEnumerated profileEnumeration = iota
	// profilesAbsent: the folder the profiles live in is provably not there, so
	// there is nothing to switch and nothing that could be hidden.
	profilesAbsent
	// profilesUnreadable: it could not be inspected at all, or it is not a folder.
	// Either may be hiding a .bak that still holds the original data, so it is a
	// failure.
	profilesUnreadable
)

// profileActivePath maps one entry of commonUserData.Profiles to the active path
// of the profile it belongs to, and reports whether the entry is the data of a
// profile at all.
//
// The .lan sibling is deliberately not a profile: it is the copy of the previous
// active data, and it is restored (or promoted back to the active path) by the
// entry of the profile it belongs to. Its presence on its own says nothing about
// data that has to come back.
func profileActivePath(entryType int, path string) (activePath string, ok bool) {
	switch entryType {
	case commonUserData.TypeActive:
		return path, true
	case commonUserData.TypeBackup:
		ok, activePath = commonUserData.TransformPath(path, commonUserData.TypeBackup, commonUserData.TypeActive)
		return activePath, ok
	}
	return "", false
}

// enumerationFolder is the folder the failed enumeration tried to read, taken
// from the error itself, and reports whether the error names one.
//
// It matters because os.ReadDir answers "it is not there" with the same
// fs.ErrNotExist a missing folder has when the name is a FILE on Windows: the
// open of a non-directory fails with ERROR_PATH_NOT_FOUND there, so the error
// alone cannot tell "the game was never played" from "something that is not a
// folder is sitting where the profiles go". The folder named in the error is what
// the stat below disambiguates.
func enumerationFolder(err error) (string, bool) {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) && pathErr.Path != "" {
		return pathErr.Path, true
	}
	return "", false
}

// logEnumerationFailure reports why the profiles could not be enumerated. Without
// it the run only said "Failed to restore profiles" and hid the reason (a data
// path without permissions, an I/O error), which is the one thing the user has to
// fix.
func logEnumerationFailure(err error) {
	commonLogger.Println(commonUi.Fail("Failed to enumerate the profiles"))
	commonLogger.Println(commonUi.Detail("%s", err))
}

// classifyEnumerationError reads a failed enumeration, which is the whole
// difference between "this game has no data here" and "this game's data may be
// hidden":
//
//   - the folder is provably not there (the stat of it says fs.ErrNotExist): the
//     game was never played on this machine, so there is nothing to switch and
//     nothing that could be hiding — profilesAbsent;
//   - it is there but is not a directory: a pathological state that may be hiding
//     the data — profilesUnreadable;
//   - it is a directory and could not be read (permissions, I/O), or it cannot be
//     stat-ed at all: profilesUnreadable, the conservative answer of a folder that
//     cannot be ruled out.
func classifyEnumerationError(err error) profileEnumeration {
	folder, ok := enumerationFolder(err)
	if !ok {
		logEnumerationFailure(err)
		return profilesUnreadable
	}
	info, statErr := statFn(folder)
	if statErr != nil {
		if errors.Is(statErr, fs.ErrNotExist) {
			commonLogger.Println(commonUi.Detail("The data folder %s does not exist: there is nothing to switch", folder))
			return profilesAbsent
		}
		logEnumerationFailure(err)
		return profilesUnreadable
	}
	if info == nil || !info.IsDir() {
		commonLogger.Println(commonUi.Fail("The data folder %s is not a directory: its profiles cannot be enumerated", folder))
		return profilesUnreadable
	}
	// A readable directory whose enumeration still failed: the reason is on its
	// entries, never their absence.
	logEnumerationFailure(err)
	return profilesUnreadable
}

// setProfileData enumerates the profiles that hold data.
//
// A profile is enumerated through its active folder AND through its .bak: an
// interrupted backup, or a rollback that did not complete, leaves the only copy
// of the data in <id>.bak with no active folder at all. Reading only the active
// entries made that state invisible, so the restore found zero profiles, reported
// success and the revert deleted the journal record while the saves stayed
// stranded in the .bak.
//
// A failed enumeration is not a failure on its own: it is classified (see
// classifyEnumerationError), because the absence of the folder is the normal state
// of a game that was never played on this machine and has to be the successful
// no-op a repeated run needs. Failing it made the revert of such a machine exit
// non-zero (ErrProfilesRestore) and keep its journal entry forever, on every
// machine without that game's data folder, which is most of them.
func setProfileData(path *commonUserData.Path) profileEnumeration {
	profiles = make([]Data, 0)
	if path == nil {
		// The invalid data path commonUserData.NewPath refuses: nothing is known
		// about the folder, so nothing can be concluded from it.
		return profilesUnreadable
	}
	err, commonProfiles := path.Profiles()
	if err != nil {
		return classifyEnumerationError(err)
	}
	if folder := path.FixedProfileFolder(); folder != "" {
		// On first launch Backup creates an empty original for Restore to
		// put back after the game writes its first LAN profile.
		profiles = append(profiles, Data{Path: folder})
		return profilesEnumerated
	}
	seen := make(map[string]struct{})
	for entry := range commonProfiles.Iter() {
		activePath, ok := profileActivePath(entry.Type(), entry.Path())
		if !ok {
			continue
		}
		if _, duplicate := seen[activePath]; duplicate {
			continue
		}
		seen[activePath] = struct{}{}
		profiles = append(profiles, Data{activePath})
	}
	return profilesEnumerated
}

// runProfiles applies op to every enumerated profile and folds the results.
//
// There is no per-element compensation: a profile that was processed stays
// processed, so stopOnFailed only decides whether the remaining profiles are
// attempted (fail-fast) or not. Any failure makes the whole run a failure (a
// half done backup is not a backup, and it is what the caller has to record);
// a provably absent data folder is the successful no-op that hid nothing;
// otherwise the run is ResultDone when at least one profile was switched and
// ResultNothingToDo when there was nothing to switch.
func runProfiles(path *commonUserData.Path, op func(data Data) Result, stopOnFailed bool) Result {
	switch setProfileData(path) {
	case profilesUnreadable:
		return ResultFailed
	case profilesAbsent:
		return ResultNothingToDo
	}
	result := ResultNothingToDo
	for i := range profiles {
		switch op(profiles[i]) {
		case ResultFailed:
			if stopOnFailed {
				return ResultFailed
			}
			result = ResultFailed
		case ResultDone:
			if result != ResultFailed {
				result = ResultDone
			}
		}
	}
	return result
}

// runProfileMethod applies mainMethod to every profile and reports whether all of
// them succeeded: the boolean view of runProfiles, kept because the fold above is
// easier to test through it.
func runProfileMethod(path *commonUserData.Path, mainMethod func(data Data) bool, stopOnFailed bool) bool {
	return runProfiles(path, func(data Data) Result {
		if mainMethod(data) {
			return ResultDone
		}
		return ResultFailed
	}, stopOnFailed).Success()
}

// backupProfile is the boolean view of Data.Backup, which is what runProfileMethod
// folds.
func backupProfile(data Data) bool {
	return data.Backup().Success()
}

// restoreProfile is the boolean view of Data.Restore, which is what
// runProfileMethod folds.
func restoreProfile(data Data) bool {
	return data.Restore().Success()
}

// BackupProfiles backs up every profile, fail-fast: it stops at the first
// profile it cannot back up and keeps the ones already backed up. A failure is
// reported as ResultFailed, because the partial state it leaves behind is what
// the caller has to keep a record of.
func BackupProfiles(path *commonUserData.Path) Result {
	return runProfiles(path, func(data Data) Result {
		return data.Backup()
	}, true)
}

// RestoreProfiles restores every profile and reports whether all of them could
// be restored. reverseFailed is kept in the signature for internal
// compatibility and is ignored: Restore always continues past a failed element
// and keeps no compensation, so one profile held open by another process does
// not leave the rest isolated.
//
// The three answers are distinct on purpose: ResultFailed when a profile could
// not be restored, ResultDone when at least one profile really came back (which
// includes the ones the enumeration now sees through their .bak alone) and
// ResultNothingToDo when there was no profile to restore. A caller must not
// report the last one as a restore.
func RestoreProfiles(path *commonUserData.Path, reverseFailed bool) Result {
	_ = reverseFailed
	return runProfiles(path, func(data Data) Result {
		return data.Restore()
	}, false)
}
