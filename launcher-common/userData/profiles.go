package userData

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	mapset "github.com/deckarep/golang-set/v3"
	"github.com/luskaner/ageServer/common/game"
)

// FixedProfileFolder returns the single directory to isolate, or an empty
// string for games whose profiles must be discovered individually.
func (u *Path) FixedProfileFolder() string {
	if u.GameId() == game.DoW {
		// DoW scans every subfolder for name.dat, including backups.
		return filepath.Join(u.path, "Profiles")
	}
	return ""
}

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
	if folder := u.FixedProfileFolder(); folder != "" {
		// Let the filesystem resolve casing for each of the three paths.
		for _, t := range []int{TypeActive, TypeBackup, TypeServer} {
			path := folder + suffix(t)
			info, err := os.Lstat(path)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return err, profiles
			}
			if !info.IsDir() {
				return fmt.Errorf("expected a profile directory at %q", path), profiles
			}
			profiles.Add(Data{t, path})
		}
		return nil, profiles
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
			if u.gameId != game.AoE1 {
				if _, localErr := strconv.ParseUint(nameForParse, 10, 64); localErr != nil {
					continue
				}
			}
			profiles.Add(Data{t, filepath.Join(baseDir, entry.Name())})
		}
	}
	return
}
