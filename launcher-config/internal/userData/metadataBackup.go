package userData

import (
	commonUserData "github.com/luskaner/ageServer/launcher-common/userData"
)

// Metadata resolves the active metadata folder of path for a BACKUP, creating it
// when it is missing.
//
// The folder is created here, and only here, when it is missing: reading the
// metadata (commonUserData.Metadatas) does not create anything, because a read
// that materialises directories is how a "Games\<game>" folder appeared wherever
// the data path pointed. The backup is the step that needs the original to move
// it to .bak, so the creation is its own explicit action, and it is bounded by
// ensurePathExists: a folder whose hierarchy has no existing parent is not
// created, because there is nothing to anchor it to.
//
// path is expected to be absolute (commonUserData.NewPath returns nil for
// anything else); nil yields the empty Data, which the callers read as nothing
// to back up.
func Metadata(path *commonUserData.Path) Data {
	data := Data{}
	if path == nil {
		return data
	}
	folder := path.MetadataFolder()
	if folder == "" || !ensurePathExists(folder) {
		return data
	}
	err, metadatas := path.Metadatas()
	if err != nil {
		return data
	}
	for metadata := range metadatas.Iter() {
		if metadata.Type() == commonUserData.TypeActive {
			data.Path = metadata.Path()
			break
		}
	}
	return data
}

// MetadataForRestore resolves the metadata folder of path for a RESTORE without
// creating anything.
//
// The restore is the reason this variant exists: resolving the folder through
// Metadata created it when it was missing, so a revert of a data path that never
// had a metadata folder left an empty Games\<game>\metadata behind as the effect
// of restoring. A restore that creates what it is supposed to give back is not a
// restore, and the folder it left was indistinguishable from real data.
//
// The name of the folder is enough to restore: the .bak, the .lan and the active
// path are the three siblings Data resolves from it (see paths()), so a .bak left
// by an interrupted backup is found and promoted exactly as Profiles finds the
// .bak of a profile. Which of the three exist is read from disk with a stat, so a
// folder that is not there answers "nothing to restore" instead of being made.
//
// path is expected to be absolute; nil yields the empty Data, which reads as
// nothing to restore (and fails closed, see Result).
func MetadataForRestore(path *commonUserData.Path) Data {
	data := Data{}
	if path == nil {
		return data
	}
	data.Path = path.MetadataFolder()
	return data
}
