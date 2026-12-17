package userData

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	mapset "github.com/deckarep/golang-set/v3"
	"github.com/luskaner/ageServer/common/game"
)

func (u *Path) profileFolder() string {
	var p string
	switch u.GameId() {
	case game.AoE1, game.AoE4:
		p = "Users"
	}
	return p
}

// Profiles reports the profile folders that exist under the data path.
//
// It is a read, and a nil *Path (see NewPath) is answered with ErrInvalidPath
// instead of being dereferenced.
func (u *Path) Profiles() (err error, profiles mapset.Set[Data]) {
	profiles = mapset.NewThreadUnsafeSet[Data]()
	if u == nil {
		return ErrInvalidPath, profiles
	}
	var entries []os.DirEntry
	baseDir := filepath.Join(u.path, u.profileFolder())
	entries, err = os.ReadDir(baseDir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() {
			t, ext := typ(entry.Name())
			nameForParse := entry.Name()
			if t != TypeActive {
				nameForParse = strings.TrimSuffix(nameForParse, ext)
			}
			if u.gameId == game.DoW {
				// DoW DE scans every subdirectory inside Profiles\ for name.dat, so
				// isolating individual ProfileN folders as ProfileN.bak still gets
				// loaded by the game. Isolate the Profiles directory itself instead.
				if nameForParse != "Profiles" {
					continue
				}
			} else if u.gameId != game.AoE1 {
				if _, localErr := strconv.ParseUint(nameForParse, 10, 64); localErr != nil {
					continue
				}
			}
			profiles.Add(Data{t, filepath.Join(baseDir, entry.Name())})
		}
	}
	return
}
