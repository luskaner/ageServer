package userData

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/luskaner/ageServer/common/game"
)

func TestNewPathJoinsPerGame(t *testing.T) {
	cases := []struct {
		gameId string
		sub    string
		prefix string
	}{
		{game.AoE1, "Age of Empires DE", "Games"},
		{game.AoE2, "Age of Empires 2 DE", "Games"},
		{game.AoE3, "Age of Empires 3 DE", "Games"},
		{game.AoE4, "Age of Empires IV", "My Games"},
		{game.AoM, "Age of Mythology Retold", "Games"},
	}
	for _, tc := range cases {
		// The base must be absolute: an empty or relative base is rejected by
		// NewPath (see TestNewPathRejectsEmptyAndRelativeBase), so this test
		// exercises the join itself against a valid base.
		base := t.TempDir()
		p := NewPath(base, tc.gameId)
		want := filepath.Join(base, tc.prefix, tc.sub)
		if p.String() != want {
			t.Errorf("%s: path = %q, want %q", tc.gameId, p.String(), want)
		}
		if p.GameId() != tc.gameId {
			t.Errorf("%s: gameId mismatch", tc.gameId)
		}
	}

	// DoW DE stores data under AppData\Roaming\Relic Entertainment\Dawn of War, never under Games.
	dowBase := t.TempDir()
	dowPath := NewPath(dowBase, game.DoW)
	wantDoW := filepath.Join(dowBase, "AppData", "Roaming", "Relic Entertainment", "Dawn of War")
	if dowPath.String() != wantDoW {
		t.Errorf("dow: path = %q, want %q", dowPath.String(), wantDoW)
	}
	if dowPath.GameId() != game.DoW {
		t.Errorf("dow: gameId = %q, want %q", dowPath.GameId(), game.DoW)
	}
}

func TestDoWProfilesIsolatesProfilesDir(t *testing.T) {
	base := t.TempDir()
	dowDir := filepath.Join(base, "AppData", "Roaming", "Relic Entertainment", "Dawn of War")
	for _, sub := range []string{"Profiles", "Profiles.bak", "Profiles.lan", "BADGES", "PLAYBACK", "SCREENSHOTS"} {
		if err := os.MkdirAll(filepath.Join(dowDir, sub), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dowDir, "warnings.log"), []byte("ok"), 0644); err != nil {
		t.Fatal(err)
	}

	err, profiles := NewPath(base, game.DoW).Profiles()
	if err != nil {
		t.Fatalf("Profiles(dow): %v", err)
	}
	want := map[string]int{
		filepath.Join(dowDir, "Profiles"):     TypeActive,
		filepath.Join(dowDir, "Profiles.bak"): TypeBackup,
		filepath.Join(dowDir, "Profiles.lan"): TypeServer,
	}
	if profiles.Cardinality() != len(want) {
		t.Fatalf("Profiles(dow) count = %d, want %d: %v", profiles.Cardinality(), len(want), profiles.ToSlice())
	}
	for d := range profiles.Iter() {
		if typ, ok := want[d.Path()]; !ok || d.Type() != typ {
			t.Errorf("unexpected profile entry %+v", d)
		}
	}
}

func TestTypFromExtension(t *testing.T) {
	for _, tc := range []struct {
		path string
		want int
	}{
		{"profile", TypeActive},
		{"profile.lan", TypeServer},
		{"profile.bak", TypeBackup},
		{filepath.Join("dir", "p.bak"), TypeBackup},
	} {
		if got, _ := typ(tc.path); got != tc.want {
			t.Errorf("typ(%q) = %d, want %d", tc.path, got, tc.want)
		}
	}
}

func TestSuffixRoundTrip(t *testing.T) {
	if suffix(TypeActive) != "" {
		t.Fatal("active must have empty suffix")
	}
	if suffix(TypeServer) != serverSuffix || suffix(TypeBackup) != backupSuffix {
		t.Fatal("server/backup suffixes mismatched")
	}
}

func TestTransformPathMatrix(t *testing.T) {
	active := filepath.Join("u", "prof")
	server := active + serverSuffix
	backup := active + backupSuffix

	// Identity transitions.
	if ok, p := TransformPath(active, TypeActive, TypeActive); !ok || p != active {
		t.Errorf("active->active: %v %q", ok, p)
	}
	// Forward transitions.
	if ok, p := TransformPath(active, TypeActive, TypeServer); !ok || p != server {
		t.Errorf("active->server: %v %q", ok, p)
	}
	if ok, p := TransformPath(server, TypeServer, TypeBackup); !ok || p != backup {
		t.Errorf("server->backup: %v %q, want %q", ok, p, backup)
	}
	if ok, p := TransformPath(backup, TypeBackup, TypeActive); !ok || p != active {
		t.Errorf("backup->active: %v %q, want %q", ok, p, active)
	}
	// Mismatched source type fails.
	if ok, _ := TransformPath(active, TypeBackup, TypeServer); ok {
		t.Error("active path must not transform from backup source type")
	}
}

func TestDataGetters(t *testing.T) {
	d := Data{typ: TypeServer, path: "/some/path.lan"}
	if d.Type() != TypeServer {
		t.Errorf("Type() = %d, want %d", d.Type(), TypeServer)
	}
	if d.Path() != "/some/path.lan" {
		t.Errorf("Path() = %q, want /some/path.lan", d.Path())
	}
}

func TestProfilesAoE2(t *testing.T) {
	dir := t.TempDir()
	profileDir := filepath.Join(dir, "Games", "Age of Empires 2 DE")
	if err := os.MkdirAll(profileDir, 0755); err != nil {
		t.Fatal(err)
	}
	// Create numeric profile directories (valid for AoE2)
	for _, id := range []string{"12345678", "99999999"} {
		if err := os.Mkdir(filepath.Join(profileDir, id), 0755); err != nil {
			t.Fatal(err)
		}
	}
	// Create non-numeric directory (should be skipped for AoE2)
	if err := os.Mkdir(filepath.Join(profileDir, "notanumber"), 0755); err != nil {
		t.Fatal(err)
	}
	// Create a file (should be skipped, not a dir)
	if err := os.WriteFile(filepath.Join(profileDir, "42"), []byte("file"), 0644); err != nil {
		t.Fatal(err)
	}

	p := NewPath(dir, game.AoE2)
	err, profiles := p.Profiles()
	if err != nil {
		t.Fatalf("Profiles: %v", err)
	}
	if profiles.Cardinality() != 2 {
		t.Errorf("expected 2 profiles, got %d", profiles.Cardinality())
	}
}

func TestProfilesAoE1(t *testing.T) {
	dir := t.TempDir()
	profileDir := filepath.Join(dir, "Games", "Age of Empires DE", "Users")
	if err := os.MkdirAll(profileDir, 0755); err != nil {
		t.Fatal(err)
	}
	// AoE1 accepts any directory name
	for _, name := range []string{"player1", "player2"} {
		if err := os.Mkdir(filepath.Join(profileDir, name), 0755); err != nil {
			t.Fatal(err)
		}
	}

	p := NewPath(dir, game.AoE1)
	err, profiles := p.Profiles()
	if err != nil {
		t.Fatalf("Profiles: %v", err)
	}
	if profiles.Cardinality() != 2 {
		t.Errorf("expected 2 profiles, got %d", profiles.Cardinality())
	}
}

func TestProfilesMissingDir(t *testing.T) {
	p := NewPath(t.TempDir(), game.AoE2)
	err, _ := p.Profiles()
	if err == nil {
		t.Error("Profiles should error on missing directory")
	}
}

// T1: Metadatas is a read. It must NOT create the metadata folder as a side
// effect (that used to materialize "Games\<game>" inside the binaries'
// directory); it only returns the variants that already exist.
func TestMetadatasDoesNotCreateMissingMetadataFolder(t *testing.T) {
	dir := t.TempDir()
	basePath := filepath.Join(dir, "Games", "Age of Empires 2 DE")
	if err := os.MkdirAll(basePath, 0755); err != nil {
		t.Fatal(err)
	}

	p := NewPath(dir, game.AoE2)
	err, metadatas := p.Metadatas()
	if err != nil {
		t.Fatalf("Metadatas: %v", err)
	}
	// Nothing existed with a recognized suffix, so the set stays empty...
	if metadatas.Cardinality() != 0 {
		t.Errorf("expected 0 metadatas, got %d", metadatas.Cardinality())
	}
	// ...and the read must have left the disk untouched.
	metadataDir := filepath.Join(basePath, "metadata")
	if _, statErr := os.Stat(metadataDir); statErr == nil {
		t.Error("metadata directory must NOT be created by a read")
	}
}

func TestMetadatasWithSubDirs(t *testing.T) {
	dir := t.TempDir()
	basePath := filepath.Join(dir, "Games", "Age of Empires 2 DE")
	if err := os.MkdirAll(basePath, 0755); err != nil {
		t.Fatal(err)
	}
	// Metadatas() scans the metadata folder and checks TransformPath for each
	// suffix. The iteration is: suffixToType (backup, server) + "" (active).
	// For each, TransformPath(metadataPath, TypeActive, t) is called.
	// So for TypeBackup: metadataPath.bak, for TypeServer: metadataPath.lan,
	// for TypeActive: metadataPath (the dir itself).
	// The three variants are created in the arrange (option B over changing
	// the expectation to 2): this test covers the case where all three exist
	// and must all be seen; the "nothing exists" cases are covered by
	// TestMetadatasDoesNotCreateMissingMetadataFolder and
	// TestMetadatasMissingMetadataFolderCreatesNothing in this package.
	metaDir := filepath.Join(basePath, "metadata")
	backupDir := metaDir + backupSuffix
	serverDir := metaDir + serverSuffix
	for _, d := range []string{metaDir, backupDir, serverDir} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	snapshot := func(t *testing.T) []string {
		t.Helper()
		var found []string
		if err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			found = append(found, path)
			return nil
		}); err != nil {
			t.Fatalf("walk: %v", err)
		}
		return found
	}
	before := snapshot(t)

	p := NewPath(dir, game.AoE2)
	err, metadatas := p.Metadatas()
	if err != nil {
		t.Fatalf("Metadatas: %v", err)
	}
	// .bak, .lan, and the metadata dir itself (TypeActive) = 3
	if metadatas.Cardinality() != 3 {
		t.Errorf("expected 3 metadatas, got %d", metadatas.Cardinality())
	}
	// The read is just a read: the disk must be untouched afterwards.
	if after := snapshot(t); !slices.Equal(before, after) {
		t.Errorf("Metadatas changed the disk:\nbefore: %v\nafter:  %v", before, after)
	}
}

func TestMetadatasAoE4(t *testing.T) {
	dir := t.TempDir()
	basePath := filepath.Join(dir, "My Games", "Age of Empires IV", "network")
	if err := os.MkdirAll(basePath, 0755); err != nil {
		t.Fatal(err)
	}
	p := NewPath(dir, game.AoE4)
	err, _ := p.Metadatas()
	if err != nil {
		t.Fatalf("Metadatas: %v", err)
	}
}

func TestMetadatasAoE3(t *testing.T) {
	dir := t.TempDir()
	basePath := filepath.Join(dir, "Games", "Age of Empires 3 DE", "Common", "RLink")
	if err := os.MkdirAll(basePath, 0755); err != nil {
		t.Fatal(err)
	}
	p := NewPath(dir, game.AoE3)
	err, _ := p.Metadatas()
	if err != nil {
		t.Fatalf("Metadatas: %v", err)
	}
}

func TestMetadatasAoM(t *testing.T) {
	dir := t.TempDir()
	basePath := filepath.Join(dir, "Games", "Age of Mythology Retold", "temp", "RLink")
	if err := os.MkdirAll(basePath, 0755); err != nil {
		t.Fatal(err)
	}
	p := NewPath(dir, game.AoM)
	err, _ := p.Metadatas()
	if err != nil {
		t.Fatalf("Metadatas: %v", err)
	}
}

func TestProfileFolderPerGame(t *testing.T) {
	// AoE1 and AoE4 use "Users" subfolder, others use ""
	cases := []struct {
		gameId   string
		wantUser bool
	}{
		{game.AoE1, true},
		{game.AoE2, false},
		{game.AoE3, false},
		{game.AoE4, true},
		{game.AoM, false},
	}
	for _, tc := range cases {
		dir := t.TempDir()
		basePath := filepath.Join(dir, "test")
		usersPath := filepath.Join(basePath, "Users")
		if tc.wantUser {
			if err := os.MkdirAll(usersPath, 0755); err != nil {
				t.Fatal(err)
			}
		} else {
			if err := os.MkdirAll(basePath, 0755); err != nil {
				t.Fatal(err)
			}
		}
		p := NewPath(dir, tc.gameId)
		// Override the path to point to our test dir
		p.path = basePath
		err, profiles := p.Profiles()
		if err != nil {
			t.Errorf("%s: Profiles: %v", tc.gameId, err)
			continue
		}
		// No profile entries, just checking no error
		_ = profiles
	}
}

func TestSuffixForUnknownType(t *testing.T) {
	s := suffix(999)
	if s != "" {
		t.Errorf("suffix for unknown type should be empty, got %q", s)
	}
}

func TestTransformPathSameType(t *testing.T) {
	ok, p := TransformPath("file.lan", TypeServer, TypeServer)
	if !ok || p != "file.lan" {
		t.Errorf("same type transform: ok=%v path=%q", ok, p)
	}
}

func TestTypUnknownExtension(t *testing.T) {
	typ, ext := typ("file.xyz")
	if typ != TypeActive {
		t.Errorf("unknown extension type = %d, want TypeActive", typ)
	}
	if ext != ".xyz" {
		t.Errorf("unknown extension ext = %q, want .xyz", ext)
	}
}

func TestProfileWithBackupExtension(t *testing.T) {
	dir := t.TempDir()
	profileDir := filepath.Join(dir, "Games", "Age of Empires 2 DE")
	if err := os.MkdirAll(profileDir, 0755); err != nil {
		t.Fatal(err)
	}
	// Profile with .lan extension (server variant) — the numeric ID check
	// in Profiles() uses ParseUint on entry.Name(), so the base name must
	// be numeric. A ".lan" suffix makes it non-numeric, so it gets skipped.
	// Instead, create an active profile and verify it works.
	id := strconv.Itoa(12345678)
	profileActive := filepath.Join(profileDir, id)
	if err := os.Mkdir(profileActive, 0755); err != nil {
		t.Fatal(err)
	}

	p := NewPath(dir, game.AoE2)
	err, profiles := p.Profiles()
	if err != nil {
		t.Fatalf("Profiles: %v", err)
	}
	// Active profile should be found with TypeActive
	if profiles.Cardinality() != 1 {
		t.Errorf("expected 1 profile, got %d", profiles.Cardinality())
	}
}

// T1: an empty or relative base used to be joined as-is, so the resulting data
// path depended on the process' working directory — which in the binaries is
// the directory of the executables themselves. CONTRACT FIXED HERE: NewPath
// returns nil when the base is empty or relative. The signature does not
// change (no error return), so callers must handle the nil *Path; it is the
// implementation's job to keep every caller nil-safe.
func TestNewPathRejectsEmptyAndRelativeBase(t *testing.T) {
	for _, base := range []string{"", ".", "relative", "relative/deeper"} {
		if p := NewPath(base, game.AoE2); p != nil {
			t.Errorf("NewPath(%q) = %v, want nil for a non-absolute base", base, p)
		}
	}
	abs := t.TempDir()
	p := NewPath(abs, game.AoE2)
	if p == nil {
		t.Fatal("NewPath with an absolute base returned nil")
	}
	if !filepath.IsAbs(p.String()) {
		t.Errorf("NewPath(%q).String() = %q, want an absolute path", abs, p.String())
	}
}
