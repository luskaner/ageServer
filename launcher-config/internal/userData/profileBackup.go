package userData

import (
	commonUserData "github.com/luskaner/ageServer/launcher-common/userData"
)

var profiles []Data

func setProfileData(path *commonUserData.Path) bool {
	profiles = make([]Data, 0)
	err, commonProfiles := path.Profiles()
	if err != nil {
		return false
	}
	for entry := range commonProfiles.Iter() {
		if entry.Type() == commonUserData.TypeActive {
			profiles = append(profiles, Data{entry.Path()})
		}
	}
	return true
}

// runProfileMethod applies mainMethod to every profile and reports whether all
// of them succeeded. There is no per-element compensation: a profile that was
// processed stays processed, so stopOnFailed only decides whether the remaining
// profiles are attempted (fail-fast) or not.
func runProfileMethod(path *commonUserData.Path, mainMethod func(data Data) bool, stopOnFailed bool) bool {
	if !setProfileData(path) {
		return false
	}
	ok := true
	for i := range profiles {
		if mainMethod(profiles[i]) {
			continue
		}
		ok = false
		if stopOnFailed {
			break
		}
	}
	return ok
}

func backupProfile(data Data) bool {
	return data.Backup()
}

func restoreProfile(data Data) bool {
	return data.Restore()
}

// BackupProfiles backs up every profile, fail-fast: it stops at the first
// profile it cannot back up and keeps the ones already backed up.
func BackupProfiles(path *commonUserData.Path) bool {
	return runProfileMethod(path, backupProfile, true)
}

// RestoreProfiles restores every profile and reports whether all of them could
// be restored. reverseFailed is kept in the signature for internal
// compatibility and is ignored: Restore always continues past a failed element
// and keeps no compensation, so one profile held open by another process does
// not leave the rest isolated.
func RestoreProfiles(path *commonUserData.Path, reverseFailed bool) bool {
	_ = reverseFailed
	return runProfileMethod(path, restoreProfile, false)
}
