package userData

import (
	"errors"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/luskaner/ageServer/common/game"
)

const backupSuffix = ".bak"
const serverSuffix = ".lan"

const prefix = "Games"
const aoe4Prefix = "My " + prefix

const (
	TypeActive = iota
	TypeServer
	TypeBackup
)

var suffixToType = map[string]int{
	backupSuffix: TypeBackup,
	serverSuffix: TypeServer,
}

type Data struct {
	typ  int
	path string
}

func (d *Data) Type() int {
	return d.typ
}

func (d *Data) Path() string {
	return d.path
}

type Path struct {
	path   string
	gameId string
}

// ErrInvalidPath is what a Path that NewPath could not build answers with: the
// base it was given was not anchored (see NewPath), so there is no data folder
// to name. NewPath returns a nil *Path in that case and every method is safe to
// call on it, so the failure surfaces as this error (or as an empty path) at the
// caller instead of as a panic.
var ErrInvalidPath = errors.New("invalid user data path")

// String is the folder the game's data lives in.
//
// It is safe on a nil *Path, which is what NewPath returns for an invalid base:
// such a path has no folder and the caller gets "" to report the base itself.
// Callers that must not continue with an empty path check the error of the
// method they were about to call, or the nil, instead of this string.
func (u *Path) String() string {
	if u == nil {
		return ""
	}
	return u.path
}

// GameId is the game the path belongs to, and the empty string for a nil *Path.
func (u *Path) GameId() string {
	if u == nil {
		return ""
	}
	return u.gameId
}

// NewPath builds the folder the game's data lives in under base.
//
// base must be anchored: absolute, or — on Windows — rooted at a volume ("\tmp"
// is the root of the current drive). What is refused is a base whose meaning
// depends on the working directory, which is the empty one and every relative
// one. The binaries chdir to the directory of their own executables
// (common.ChdirToExe), so joining those resolved against it, and that is how
// "Games\<game>" ended up next to the binaries. A base that is not anchored
// yields no path at all, so nil is returned and the caller has to treat it as
// the invalid data path it is (see ErrInvalidPath).
func NewPath(path string, gameId string) *Path {
	if !isAnchored(path) {
		return nil
	}
	return &Path{FolderUnder(path, gameId), gameId}
}

// FolderUnder is base joined with the `Games`/`My Games` level and the game's
// own folder, the composition NewPath performs once base is known to be usable.
//
// It is exported for the callers that only name a folder: a preview of
// `%USERPROFILE%` or of a Wine profile is not a path this process can read, but
// it is still the folder to show, and composing it validates nothing. Anything
// that is going to read or write the folder has to go through NewPath.
func FolderUnder(base string, gameId string) string {
	if gameId == game.DoW {
		// DoW DE stores data under %APPDATA%\Relic Entertainment\Dawn of War rather than Games\.
		return filepath.Join(base, "AppData", "Roaming", "Relic Entertainment", "Dawn of War")
	}
	// An unknown game has no folder of its own: only the `Games`/`My Games`
	// level is added, which is what this composition has always answered.
	var folder string
	prefixToUse := prefix
	switch gameId {
	case game.AoE1:
		folder = `Age of Empires DE`
	case game.AoE2:
		folder = `Age of Empires 2 DE`
	case game.AoE3:
		folder = `Age of Empires 3 DE`
	case game.AoE4:
		folder = `Age of Empires IV`
		prefixToUse = aoe4Prefix
	case game.AoM:
		folder = `Age of Mythology Retold`
	}
	return filepath.Join(base, prefixToUse, folder)
}

// isAnchored reports whether path names a place without asking the working
// directory where it starts: it is absolute, or on Windows rooted at the current
// drive.
//
// The Windows case is not a detail: a configuration written on Windows (and the
// tests of every module) spells a folder without a volume, as "/tmp" or "\tmp",
// and that names the root of a drive, not a folder of the working directory.
// filepath.IsLocal is not the predicate here because it also refuses "..\\x",
// which is a relative path like any other.
func isAnchored(path string) bool {
	if path == "" {
		return false
	}
	if filepath.IsAbs(path) {
		return true
	}
	if runtime.GOOS != "windows" {
		return false
	}
	rest := path[len(filepath.VolumeName(path)):]
	return strings.HasPrefix(rest, `\`) || strings.HasPrefix(rest, `/`)
}

func typ(path string) (typ int, ext string) {
	ext = filepath.Ext(path)
	var ok bool
	if typ, ok = suffixToType[ext]; !ok {
		typ = TypeActive
	}
	return
}

func suffix(typ int) string {
	switch typ {
	case TypeServer:
		return serverSuffix
	case TypeBackup:
		return backupSuffix
	default:
		return ""
	}
}

func TransformPath(path string, srcType int, dstType int) (ok bool, transformedPath string) {
	t, ext := typ(path)
	if t != srcType {
		ok = false
		return
	}
	if t == dstType {
		ok = true
		transformedPath = path
		return
	}
	ok = true
	transformedPath = strings.TrimSuffix(path, ext) + suffix(dstType)
	return
}
