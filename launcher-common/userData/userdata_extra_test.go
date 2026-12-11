package userData

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/luskaner/ageServer/common/game"
)

func TestProfilesWithLanSuffix(t *testing.T) {
	dir := t.TempDir()
	profileDir := filepath.Join(dir, "Games", "Age of Empires 2 DE")
	if err := os.MkdirAll(profileDir, 0755); err != nil {
		t.Fatal(err)
	}
	// Create active and server variants for same numeric ID
	if err := os.Mkdir(filepath.Join(profileDir, "12345678"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(profileDir, "87654321.lan"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(profileDir, "11111111.bak"), 0755); err != nil {
		t.Fatal(err)
	}
	// Non-numeric with suffix should still be skipped
	if err := os.Mkdir(filepath.Join(profileDir, "notanumber.lan"), 0755); err != nil {
		t.Fatal(err)
	}
	p := NewPath(dir, game.AoE2)
	err, profiles := p.Profiles()
	if err != nil {
		t.Fatalf("Profiles: %v", err)
	}
	if profiles.Cardinality() != 3 {
		t.Errorf("expected 3 profiles (active + .lan + .bak), got %d: %v", profiles.Cardinality(), profiles.ToSlice())
	}
	// Verify types
	for _, d := range profiles.ToSlice() {
		switch d.Path() {
		case filepath.Join(profileDir, "12345678"):
			if d.Type() != TypeActive {
				t.Errorf("12345678 type %d want Active", d.Type())
			}
		case filepath.Join(profileDir, "87654321.lan"):
			if d.Type() != TypeServer {
				t.Errorf("87654321.lan type %d want Server", d.Type())
			}
		case filepath.Join(profileDir, "11111111.bak"):
			if d.Type() != TypeBackup {
				t.Errorf("11111111.bak type %d want Backup", d.Type())
			}
		}
	}
}

func TestSuffixDeterministic(t *testing.T) {
	if suffix(TypeServer) != ".lan" {
		t.Errorf("suffix Server = %q want .lan", suffix(TypeServer))
	}
	if suffix(TypeBackup) != ".bak" {
		t.Errorf("suffix Backup = %q want .bak", suffix(TypeBackup))
	}
	if suffix(TypeActive) != "" {
		t.Error("active suffix should be empty")
	}
	if suffix(999) != "" {
		t.Error("unknown type suffix should be empty")
	}
}

func TestTransformPathWithSuffixStripping(t *testing.T) {
	// active -> server
	ok, p := TransformPath("base/path.lan", TypeServer, TypeActive)
	if !ok || p != "base/path" {
		t.Errorf("server->active %v %q want base/path", ok, p)
	}
	ok, p = TransformPath("base/path", TypeActive, TypeBackup)
	if !ok || p != "base/path.bak" {
		t.Errorf("active->backup %v %q", ok, p)
	}
	ok, p = TransformPath("base/path.bak", TypeBackup, TypeServer)
	if !ok || p != "base/path.lan" {
		t.Errorf("backup->server %v %q", ok, p)
	}
	// mismatched src should fail
	if ok, _ := TransformPath("base/path", TypeServer, TypeBackup); ok {
		t.Error("should fail when src type mismatch")
	}
}

// T1: Metadatas is a read. It used to MkdirAll the metadata folder (and its
// whole parent chain) as a side effect of a read whenever the folder did not
// exist yet, which is how a "Games\<game>" folder appeared inside the
// directory of the binaries. CONTRACT FIXED HERE: reading must not create
// anything; the returned set only reflects what already exists on disk.
func TestMetadatasMissingMetadataFolderCreatesNothing(t *testing.T) {
	snapshot := func(t *testing.T, root string) []string {
		t.Helper()
		var found []string
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			found = append(found, path)
			return nil
		})
		if err != nil {
			t.Fatalf("walk: %v", err)
		}
		return found
	}

	for _, tc := range []struct {
		name       string
		mkdirBase  bool
		gameId     string
		subFolders []string
	}{
		{"metadata folder missing, base exists", true, game.AoE2, []string{"Games", "Age of Empires 2 DE"}},
		{"whole base missing", false, game.AoE2, []string{"Games", "Age of Empires 2 DE"}},
		{"AoE4 network folder missing", true, game.AoE4, []string{"My Games", "Age of Empires IV"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if tc.mkdirBase {
				if err := os.MkdirAll(filepath.Join(dir, filepath.Join(tc.subFolders...)), 0755); err != nil {
					t.Fatal(err)
				}
			}
			before := snapshot(t, dir)

			p := NewPath(dir, tc.gameId)
			err, metadatas := p.Metadatas()
			if err != nil {
				t.Fatalf("Metadatas: %v", err)
			}
			if metadatas.Cardinality() != 0 {
				t.Errorf("metadatas = %v, want an empty set when nothing exists", metadatas.ToSlice())
			}

			after := snapshot(t, dir)
			if !slices.Equal(before, after) {
				t.Errorf("Metadatas changed the disk:\nbefore: %v\nafter:  %v", before, after)
			}
		})
	}
}

// T1: the same rule applies when the metadata folder exists: the set only
// contains the variants that are actually there, and reading must not create
// the missing variants.
func TestMetadatasOnlyReturnsExistingVariants(t *testing.T) {
	dir := t.TempDir()
	basePath := filepath.Join(dir, "Games", "Age of Empires 2 DE")
	metaDir := filepath.Join(basePath, "metadata")
	if err := os.MkdirAll(metaDir, 0755); err != nil {
		t.Fatal(err)
	}
	// Only the active variant exists; .lan and .bak must not be created.
	before := metaDir
	p := NewPath(dir, game.AoE2)
	err, metadatas := p.Metadatas()
	if err != nil {
		t.Fatalf("Metadatas: %v", err)
	}
	if metadatas.Cardinality() != 1 {
		t.Errorf("metadatas = %v, want only the existing active metadata", metadatas.ToSlice())
	}
	for _, d := range metadatas.ToSlice() {
		if d.Path() != before || d.Type() != TypeActive {
			t.Errorf("unexpected metadata %q (type %d)", d.Path(), d.Type())
		}
	}
	if _, err := os.Stat(metaDir + serverSuffix); err == nil {
		t.Errorf("%s must not be created by a read", metaDir+serverSuffix)
	}
	if _, err := os.Stat(metaDir + backupSuffix); err == nil {
		t.Errorf("%s must not be created by a read", metaDir+backupSuffix)
	}
}
