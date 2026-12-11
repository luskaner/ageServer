package userData

import (
	"maps"
	"os"
	"path/filepath"

	mapset "github.com/deckarep/golang-set/v3"
	"github.com/luskaner/ageServer/common/game"
)

// MetadataFolder is the folder Metadatas scans: the data path joined with the
// folder the game keeps its metadata in, which for a game that has none is the
// data path itself. It is empty for a nil *Path.
//
// It is exported because Metadatas does not create anything: a caller that has
// to have the folder, as the setup that is about to isolate it does, asks for
// the name and creates it there, where the creation is a step of its own
// instead of a side effect of a read.
func (u *Path) MetadataFolder() string {
	if u == nil {
		return ""
	}
	var p string
	switch u.GameId() {
	case game.AoE2:
		p = "metadata"
	case game.AoE3:
		p = filepath.Join("Common", "RLink")
	case game.AoE4:
		p = "network"
	case game.AoM:
		p = filepath.Join("temp", "RLink")
	}
	return filepath.Join(u.path, p)
}

// Metadatas reports the variants of the metadata folder that exist, and nothing
// else.
//
// It is a read: it never creates the folder nor the hierarchy above it. It used
// to MkdirAll them, which materialised "Games\<game>" wherever the data path
// pointed — including the directory of the binaries, where a bogus data path
// ended up — as a side effect of looking. A folder that is not there is simply
// not in the set.
func (u *Path) Metadatas() (err error, metadatas mapset.Set[Data]) {
	metadatas = mapset.NewThreadUnsafeSet[Data]()
	if u == nil {
		return ErrInvalidPath, metadatas
	}
	p := u.MetadataFolder()
	if p == "" {
		return nil, metadatas
	}
	allSuffixes := maps.Clone(suffixToType)
	allSuffixes[""] = TypeActive
	for _, t := range allSuffixes {
		if ok, transformedPath := TransformPath(p, TypeActive, t); ok {
			if f, localErr := os.Stat(transformedPath); localErr == nil && f.IsDir() {
				metadatas.Add(Data{t, transformedPath})
			}
		}
	}
	return nil, metadatas
}
