package userData

// The restore of the metadata must not leave anything behind that was not there
// before: resolving the folder used to create it, so a revert of a data path
// without a metadata folder materialised an empty `Games\<game>\metadata` in the
// user's data path as the effect of restoring. The tests here pin the two halves
// of the contract over a real tree under t.TempDir(): the restore creates nothing
// when the folder is absent, and it still finds and restores a `.bak` that is
// there (the way Profiles finds the .bak of a profile).

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	commonUserData "github.com/luskaner/ageServer/launcher-common/userData"
)

// metadataFixture is the metadata folder of an age2 data path under t.TempDir(),
// with the three variants the restore tells apart. The game is age2 because its
// metadata folder ("metadata") is spelled plainly, so the .bak/.lan siblings the
// fixture writes are the ones the implementation derives.
type metadataFixture struct {
	t      *testing.T
	base   string
	p      *commonUserData.Path
	active string
}

func newMetadataFixture(t *testing.T) metadataFixture {
	t.Helper()
	base := t.TempDir()
	p := commonUserData.NewPath(base, "age2")
	if p == nil {
		t.Fatalf("NewPath refused the absolute base %q", base)
	}
	active := p.MetadataFolder()
	if active == "" {
		t.Fatal("MetadataFolder is empty for age2")
	}
	if _, err := os.Stat(filepath.Dir(active)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the fixture must start without a metadata hierarchy, stat %q = %v", filepath.Dir(active), err)
	}
	return metadataFixture{t: t, base: base, p: p, active: active}
}

func (f metadataFixture) writeDir(path string, file string, content string) {
	f.t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, file), []byte(content), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

// assertAbsent fails when the given variant of the metadata folder exists: a
// restore that creates the folder (or that leaves a consumed .bak behind) is
// exactly what these tests are about.
func (f metadataFixture) assertAbsent(variant string) {
	f.t.Helper()
	if _, err := os.Stat(variant); !errors.Is(err, fs.ErrNotExist) {
		f.t.Fatalf("%s exists after the restore (stat = %v); a restore must create nothing", variant, err)
	}
}

// assertNothingCreated fails when anything at all was created in the data path,
// including the Games level above the metadata folder.
func (f metadataFixture) assertNothingCreated() {
	f.t.Helper()
	entries, err := os.ReadDir(f.base)
	if err != nil {
		f.t.Fatal(err)
	}
	if len(entries) != 0 {
		f.t.Fatalf("the data path is not empty after the restore: %v", entries)
	}
}

// A data path with no metadata folder at all: the restore resolves the folder,
// changes nothing and reports the successful no-op (not a failure, and not a
// restore), and the tree is exactly as empty as it was.
func TestMetadataForRestoreCreatesNothingWhenTheFolderIsMissing(t *testing.T) {
	f := newMetadataFixture(t)

	data := MetadataForRestore(f.p)
	if data.Path != f.active {
		t.Fatalf("MetadataForRestore path = %q, want %q", data.Path, f.active)
	}
	if got := data.Restore(); got != ResultNothingToDo {
		t.Fatalf("Restore over a missing metadata folder = %v, want ResultNothingToDo", got)
	}
	f.assertNothingCreated()
	f.assertAbsent(f.active)
	f.assertAbsent(f.active + ".bak")
	f.assertAbsent(f.active + ".lan")

	// The backup side keeps creating it: it is the step that has to have the
	// original to move to .bak.
	backupData := Metadata(f.p)
	if backupData.Path != f.active {
		t.Fatalf("Metadata path = %q, want %q", backupData.Path, f.active)
	}
	if _, err := os.Stat(f.active); err != nil {
		t.Fatalf("the backup resolution must create the metadata folder: %v", err)
	}
}

// A data path whose metadata folder was already moved to .bak (an interrupted
// backup, a failed rollback): the restore has to find the .bak, promote it to the
// active path and give the content back, without the folder being created first.
func TestMetadataForRestoreFindsTheBackupWithoutCreatingTheFolder(t *testing.T) {
	f := newMetadataFixture(t)
	f.writeDir(f.active+".bak", "data.xml", "<metadata/>")
	// The hierarchy of the .bak exists (the fixture wrote it); the active folder
	// does not, and the restore must not be what creates it.
	if _, err := os.Stat(f.active); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the fixture must start without the active metadata folder, stat = %v", err)
	}
	before := snapshotTree(t, f.base)

	data := MetadataForRestore(f.p)
	if data.Path != f.active {
		t.Fatalf("MetadataForRestore path = %q, want %q", data.Path, f.active)
	}
	// Resolving the restore must not have touched the tree at all.
	afterResolve := snapshotTree(t, f.base)
	if !reflect.DeepEqual(before, afterResolve) {
		t.Fatalf("resolving the restore changed the tree: before = %v, after = %v", before, afterResolve)
	}
	if got := data.Restore(); got != ResultDone {
		t.Fatalf("Restore with only the .bak present = %v, want ResultDone (the .bak is the only copy there is)", got)
	}
	content, err := os.ReadFile(filepath.Join(f.active, "data.xml"))
	if err != nil {
		t.Fatalf("read the restored metadata: %v", err)
	}
	if string(content) != "<metadata/>" {
		t.Fatalf("restored content = %q, want %q", content, "<metadata/>")
	}
	// The promotion consumes the .bak: if it stayed, a later restore would move
	// stale data over the restored one.
	f.assertAbsent(f.active + ".bak")
}

// The pre-existing behaviour of the restore stays: an active folder plus a .bak
// is a normal restore (the active copy is isolated in .lan and the .bak comes
// back), and the second run is a no-op. Neither of them creates anything.
func TestMetadataForRestoreIsStillIdempotentAndNeverCreates(t *testing.T) {
	f := newMetadataFixture(t)
	f.writeDir(f.active, "data.xml", "active")
	f.writeDir(f.active+".bak", "data.xml", "backup")

	data := MetadataForRestore(f.p)
	if got := data.Restore(); got != ResultDone {
		t.Fatalf("first restore = %v, want ResultDone", got)
	}
	if content, err := os.ReadFile(filepath.Join(f.active, "data.xml")); err != nil || string(content) != "backup" {
		t.Fatalf("the restored content = %q, %v; want %q", content, err, "backup")
	}
	if content, err := os.ReadFile(filepath.Join(f.active+".lan", "data.xml")); err != nil || string(content) != "active" {
		t.Fatalf("the isolated content = %q, %v; want %q", content, err, "active")
	}

	if got := MetadataForRestore(f.p).Restore(); got != ResultNothingToDo {
		t.Fatalf("second restore = %v, want ResultNothingToDo (the work is already done)", got)
	}
	if content, err := os.ReadFile(filepath.Join(f.active, "data.xml")); err != nil || string(content) != "backup" {
		t.Fatalf("the second restore changed the active content: %q, %v", content, err)
	}
}

// A nil path is the invalid data path NewPath refuses: nothing to resolve, and
// nothing created anywhere.
func TestMetadataForRestoreNilPathCreatesNothing(t *testing.T) {
	cwd := t.TempDir()
	t.Chdir(cwd)

	if data := MetadataForRestore(nil); data.Path != "" {
		t.Fatalf("MetadataForRestore(nil) = %q, want the empty Data", data.Path)
	}
	if got := MetadataForRestore(nil).Restore(); got.Success() {
		t.Fatal("a restore with no path must fail closed, not succeed")
	}
	entries, err := os.ReadDir(cwd)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("the restore with a nil path wrote into the working directory: %v", entries)
	}
}
