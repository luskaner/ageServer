package userData

// T2: el restore de perfiles restaura de verdad o falla, y nunca pierde el
// registro. Estos tests fijan el contrato `Result` (ResultFailed /
// ResultNothingToDo / ResultDone, con Success()) que la implementación va a
// introducir. Hasta que exista, este paquete NO compila: es el rojo esperado.
//
// Todo pasa por la vía real: BackupProfiles/RestoreProfiles/Metadata sobre
// directorios reales creados bajo t.TempDir() a través de
// commonUserData.NewPath (la enumeración de perfiles incluida), nunca solo
// Data{Path: ...} construido a mano. Nada toca estado real fuera de
// t.TempDir().

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	commonLogger "github.com/luskaner/ageServer/common/logger"
	commonUserData "github.com/luskaner/ageServer/launcher-common/userData"
)

// contractProfile is the single profile every fixture of this file uses. The
// game is age1 because its profile folder ("Users") accepts any folder name.
const contractProfile = "1"

// ---------------------------------------------------------------------------
// Contract shape
// ---------------------------------------------------------------------------

// resultShape pins, at compile time, the signature of the contract: the type,
// its three values, Success, and the four functions the implementation must
// expose. It is never called; it exists so the tests cannot silently drift
// from the agreed API.
func resultShape(d Data, p *commonUserData.Path) (Result, Result, Result, Result, Data, bool) {
	return d.Backup(), d.Restore(), BackupProfiles(p), RestoreProfiles(p, false), Metadata(p), ResultDone.Success()
}

var _ = resultShape

func TestResultSuccessContract(t *testing.T) {
	if !ResultDone.Success() {
		t.Fatal("ResultDone must be a success")
	}
	if !ResultNothingToDo.Success() {
		t.Fatal("ResultNothingToDo is a successful no-op and must be a success")
	}
	if ResultFailed.Success() {
		t.Fatal("ResultFailed must not be a success")
	}
}

// The iota order is part of the contract: ResultFailed is the zero value, so a
// forgotten initialisation fails closed.
func TestResultContractOrdering(t *testing.T) {
	if ResultFailed != Result(0) || ResultNothingToDo != Result(1) || ResultDone != Result(2) {
		t.Fatalf("Result values are part of the contract: ResultFailed=0, ResultNothingToDo=1, ResultDone=2, got %d %d %d",
			ResultFailed, ResultNothingToDo, ResultDone)
	}
}

// ---------------------------------------------------------------------------
// Fixtures
// ---------------------------------------------------------------------------

type profilesFixture struct {
	t        *testing.T
	base     string
	p        *commonUserData.Path
	usersDir string
}

func newProfilesFixture(t *testing.T) profilesFixture {
	t.Helper()
	base := t.TempDir()
	p := commonUserData.NewPath(base, "age1")
	if p == nil {
		t.Fatalf("NewPath refused the absolute base %q", base)
	}
	usersDir := filepath.Join(p.String(), "Users")
	if err := os.MkdirAll(usersDir, 0755); err != nil {
		t.Fatal(err)
	}
	return profilesFixture{t: t, base: base, p: p, usersDir: usersDir}
}

func (f profilesFixture) activePath(name string) string {
	return filepath.Join(f.usersDir, name)
}

func (f profilesFixture) bakPath(name string) string {
	return f.activePath(name) + ".bak"
}

func (f profilesFixture) lanPath(name string) string {
	return f.activePath(name) + ".lan"
}

func (f profilesFixture) writeProfile(name string, content string) {
	f.t.Helper()
	writeDataDir(f.t, f.activePath(name), content)
}

func (f profilesFixture) writeBak(name string, content string) {
	f.t.Helper()
	writeDataDir(f.t, f.bakPath(name), content)
}

func (f profilesFixture) writeLan(name string, content string) {
	f.t.Helper()
	writeDataDir(f.t, f.lanPath(name), content)
}

// snapshotTree maps every path under root, relative to it, to "dir" or to the
// file content. It is what the no-change assertions compare.
func snapshotTree(t *testing.T, root string) map[string]string {
	t.Helper()
	snap := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		if d.IsDir() {
			snap[rel] = "dir"
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		snap[rel] = string(data)
		return nil
	})
	if err != nil {
		t.Fatalf("snapshot %s: %v", root, err)
	}
	return snap
}

// captureLogs redirects the package logger into a buffer for the duration of
// the test and answers a reader of what was logged.
func captureLogs(t *testing.T) func() string {
	t.Helper()
	var buf bytes.Buffer
	commonLogger.Initialize(&buf)
	t.Cleanup(func() { commonLogger.Initialize(os.Stdout) })
	return buf.String
}

// ---------------------------------------------------------------------------
// 1) The eight (active, .bak, .lan) combinations, through the REAL profile
//    enumeration (BackupProfiles/RestoreProfiles over real directories).
// ---------------------------------------------------------------------------

// A profile exists through its active folder or through its .bak alone: the
// enumeration must not need the active folder to see a profile, which is what
// made the (F,T,*) restore rows unreachable (an interrupted backup, a failed
// rollback). The .lan sibling is not a profile of its own.
//
// The expected Results, per (active, .bak, .lan):
//
//	Restore: (T,T,T) NothingToDo | (T,T,F) Done      | (T,F,T) NothingToDo |
//	         (T,F,F) NothingToDo| (F,T,T) Done       | (F,T,F) Done       |
//	         (F,F,T) NothingToDo| (F,F,F) NothingToDo
//	Backup:  (T,T,T) Failed     | (T,T,F) Failed     | (T,F,T) Done       |
//	         (T,F,F) Done      | (F,T,T) Failed     | (F,T,F) Failed     |
//	         (F,F,T) NothingToDo (no profile to back up) |
//	         (F,F,F) NothingToDo (no profile at all)
//
// The Backup refusals of every state with a .bak are what keeps the original
// data safe: the active path is never renamed over an existing .bak. At the
// Data level (see TestBackupStateTable in backup_test.go) the (F,*,*) rows
// still run and still refuse; at the profile level there is no profile to back
// up without an active or a .bak folder, so they are no-ops.
func TestRestoreProfilesStateTable(t *testing.T) {
	type row struct {
		name             string
		active, bak, lan bool
		want             Result
		finalActive      dirExpect
		finalBak         dirExpect
		finalLan         dirExpect
	}
	cases := []row{
		{
			name:   "(T,T,T) already restored, nothing to do",
			active: true, bak: true, lan: true,
			want:        ResultNothingToDo,
			finalActive: dirWithData(activeDataMarker), finalBak: dirWithData(backupDataMarker), finalLan: dirWithData(isolatedDataMarker),
		},
		{
			name:   "(T,T,F) normal restore: active to .lan, .bak to active",
			active: true, bak: true,
			want:        ResultDone,
			finalActive: dirWithData(backupDataMarker), finalBak: dirNone, finalLan: dirWithData(activeDataMarker),
		},
		{
			name:   "(T,F,T) already restored, nothing to do",
			active: true, lan: true,
			want:        ResultNothingToDo,
			finalActive: dirWithData(activeDataMarker), finalBak: dirNone, finalLan: dirWithData(isolatedDataMarker),
		},
		{
			name:        "(T,F,F) nothing was backed up, nothing to do",
			active:      true,
			want:        ResultNothingToDo,
			finalActive: dirWithData(activeDataMarker), finalBak: dirNone, finalLan: dirNone,
		},
		{
			name: "(F,T,T) finishes an interrupted restore: .bak to active, .lan kept",
			bak:  true, lan: true,
			want:        ResultDone,
			finalActive: dirWithData(backupDataMarker), finalBak: dirNone, finalLan: dirWithData(isolatedDataMarker),
		},
		{
			name:        "(F,T,F) restores from the .bak alone and promotes it to active",
			bak:         true,
			want:        ResultDone,
			finalActive: dirWithData(backupDataMarker), finalBak: dirNone, finalLan: dirNone,
		},
		{
			name:        "(F,F,T) only the isolated copy: nothing to restore",
			lan:         true,
			want:        ResultNothingToDo,
			finalActive: dirNone, finalBak: dirNone, finalLan: dirWithData(isolatedDataMarker),
		},
		{
			name:        "(F,F,F) nothing anywhere: nothing to restore",
			want:        ResultNothingToDo,
			finalActive: dirNone, finalBak: dirNone, finalLan: dirNone,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newProfilesFixture(t)
			if tc.active {
				f.writeProfile(contractProfile, activeDataMarker)
			}
			if tc.bak {
				f.writeBak(contractProfile, backupDataMarker)
			}
			if tc.lan {
				f.writeLan(contractProfile, isolatedDataMarker)
			}
			if got := RestoreProfiles(f.p, false); got != tc.want {
				t.Fatalf("RestoreProfiles(active=%t, .bak=%t, .lan=%t) = %v, want %v",
					tc.active, tc.bak, tc.lan, got, tc.want)
			}
			assertDataDir(t, "active", f.activePath(contractProfile), tc.finalActive)
			assertDataDir(t, ".bak", f.bakPath(contractProfile), tc.finalBak)
			assertDataDir(t, ".lan", f.lanPath(contractProfile), tc.finalLan)
		})
	}
}

func TestBackupProfilesStateTable(t *testing.T) {
	type row struct {
		name             string
		active, bak, lan bool
		want             Result
		finalActive      dirExpect
		finalBak         dirExpect
		finalLan         dirExpect
	}
	cases := []row{
		{
			name:   "(T,T,T) refuses: the .bak already holds a backup",
			active: true, bak: true, lan: true,
			want:        ResultFailed,
			finalActive: dirWithData(activeDataMarker), finalBak: dirWithData(backupDataMarker), finalLan: dirWithData(isolatedDataMarker),
		},
		{
			name:   "(T,T,F) refuses: the .bak already holds a backup",
			active: true, bak: true,
			want:        ResultFailed,
			finalActive: dirWithData(activeDataMarker), finalBak: dirWithData(backupDataMarker), finalLan: dirNone,
		},
		{
			name:   "(T,F,T) backs up: .lan is promoted to active",
			active: true, lan: true,
			want:        ResultDone,
			finalActive: dirWithData(isolatedDataMarker), finalBak: dirWithData(activeDataMarker), finalLan: dirNone,
		},
		{
			name:        "(T,F,F) backs up: fresh empty active",
			active:      true,
			want:        ResultDone,
			finalActive: dirEmpty, finalBak: dirWithData(activeDataMarker), finalLan: dirNone,
		},
		{
			name: "(F,T,T) refuses: the .bak already holds a backup",
			bak:  true, lan: true,
			want:        ResultFailed,
			finalActive: dirNone, finalBak: dirWithData(backupDataMarker), finalLan: dirWithData(isolatedDataMarker),
		},
		{
			name:        "(F,T,F) refuses: the .bak already holds a backup",
			bak:         true,
			want:        ResultFailed,
			finalActive: dirNone, finalBak: dirWithData(backupDataMarker), finalLan: dirNone,
		},
		{
			name:        "(F,F,T) no profile to back up: no-op",
			lan:         true,
			want:        ResultNothingToDo,
			finalActive: dirNone, finalBak: dirNone, finalLan: dirWithData(isolatedDataMarker),
		},
		{
			name:        "(F,F,F) no profile at all: no-op",
			want:        ResultNothingToDo,
			finalActive: dirNone, finalBak: dirNone, finalLan: dirNone,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newProfilesFixture(t)
			if tc.active {
				f.writeProfile(contractProfile, activeDataMarker)
			}
			if tc.bak {
				f.writeBak(contractProfile, backupDataMarker)
			}
			if tc.lan {
				f.writeLan(contractProfile, isolatedDataMarker)
			}
			if got := BackupProfiles(f.p); got != tc.want {
				t.Fatalf("BackupProfiles(active=%t, .bak=%t, .lan=%t) = %v, want %v",
					tc.active, tc.bak, tc.lan, got, tc.want)
			}
			assertDataDir(t, "active", f.activePath(contractProfile), tc.finalActive)
			assertDataDir(t, ".bak", f.bakPath(contractProfile), tc.finalBak)
			assertDataDir(t, ".lan", f.lanPath(contractProfile), tc.finalLan)
		})
	}
}

// ---------------------------------------------------------------------------
// 2) The missing-active restore really moves the .bak content to the active
//    path: a file with content, not just the directory.
// ---------------------------------------------------------------------------

func TestRestoreProfilesPromotesBackupContentToActive(t *testing.T) {
	f := newProfilesFixture(t)
	// No active folder (crash in the middle of a backup, failed rollback): the
	// .bak is the only copy there is.
	f.writeBak(contractProfile, backupDataMarker)

	if got := RestoreProfiles(f.p, false); got != ResultDone {
		t.Fatalf("RestoreProfiles without an active folder and with a .bak = %v, want ResultDone", got)
	}
	data, err := os.ReadFile(filepath.Join(f.activePath(contractProfile), dataFileName))
	if err != nil {
		t.Fatalf("read the restored file: %v", err)
	}
	if string(data) != backupDataMarker {
		t.Fatalf("restored content = %q, want %q", data, backupDataMarker)
	}
	// The .bak is consumed by the promotion: if it stayed, a later restore
	// would move stale data over the restored one.
	assertDataDir(t, ".bak", f.bakPath(contractProfile), dirNone)
}

// ---------------------------------------------------------------------------
// 3) Idempotence: a second restore is a no-op that changes nothing.
// ---------------------------------------------------------------------------

func TestRestoreProfilesIsIdempotent(t *testing.T) {
	f := newProfilesFixture(t)
	f.writeProfile(contractProfile, activeDataMarker)
	f.writeBak(contractProfile, backupDataMarker)

	if got := RestoreProfiles(f.p, false); got != ResultDone {
		t.Fatalf("first RestoreProfiles = %v, want ResultDone", got)
	}
	afterFirst := snapshotTree(t, f.base)

	if got := RestoreProfiles(f.p, false); got != ResultNothingToDo {
		t.Fatalf("second RestoreProfiles = %v, want ResultNothingToDo (the work is already done)", got)
	}
	afterSecond := snapshotTree(t, f.base)
	if !reflect.DeepEqual(afterFirst, afterSecond) {
		t.Fatalf("the second restore changed the tree: before = %v, after = %v", afterFirst, afterSecond)
	}
}

// ---------------------------------------------------------------------------
// 4) Nothing to restore: a successful no-op that creates nothing.
// ---------------------------------------------------------------------------

func TestRestoreProfilesWithoutAnythingIsANoOp(t *testing.T) {
	f := newProfilesFixture(t)
	if got := RestoreProfiles(f.p, false); got != ResultNothingToDo {
		t.Fatalf("RestoreProfiles over an empty profile folder = %v, want ResultNothingToDo", got)
	}
	entries, err := os.ReadDir(f.usersDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("a no-op restore must not create anything, the profile folder now holds %d entries", len(entries))
	}
}

// ---------------------------------------------------------------------------
// 5) A restore that cannot complete: ResultFailed, and the state is not
//    reported as good.
// ---------------------------------------------------------------------------

// The .bak directory is made unmovable the way another process makes it in
// production (the indexer, the antivirus, Explorer sitting on the folder):
// on Windows a directory with an open handle without FILE_SHARE_DELETE cannot
// be renamed; on Unix a parent directory without the write bit refuses every
// rename inside it. Both mechanisms are deterministic.
func TestRestoreProfilesReportsFailureWhenItCannotComplete(t *testing.T) {
	f := newProfilesFixture(t)
	f.writeProfile(contractProfile, activeDataMarker)
	f.writeBak(contractProfile, backupDataMarker)

	var release func()
	switch runtime.GOOS {
	case "windows":
		handle, err := os.Open(f.bakPath(contractProfile))
		if err != nil {
			t.Fatal(err)
		}
		release = func() { _ = handle.Close() }
	default:
		if os.Getuid() == 0 {
			t.Skip("root ignores directory permissions")
		}
		if err := os.Chmod(f.usersDir, 0500); err != nil {
			t.Fatal(err)
		}
		release = func() { _ = os.Chmod(f.usersDir, 0755) }
	}
	defer release()

	if got := RestoreProfiles(f.p, false); got != ResultFailed {
		t.Fatalf("RestoreProfiles with an unmovable .bak = %v, want ResultFailed", got)
	}
	// The state is not reported as good: the .bak still holds the only copy it
	// had, the original active data is not lost (never moved, or the failed
	// rename rolled back) and nothing got stranded in .lan.
	assertDataDir(t, ".bak", f.bakPath(contractProfile), dirWithData(backupDataMarker))
	assertDataDir(t, "active", f.activePath(contractProfile), dirWithData(activeDataMarker))
	assertDataDir(t, ".lan", f.lanPath(contractProfile), dirNone)
}

// ---------------------------------------------------------------------------
// 6) BackupProfiles with a profile that fails: the partial state is what
//    there is (fail-fast, no per-profile rollback), and the result says so, so
//    the caller conserves the pending journal entry instead of dropping it.
// ---------------------------------------------------------------------------

func TestBackupProfilesKeepsPartialStateAndFails(t *testing.T) {
	f := newProfilesFixture(t)
	f.writeProfile("1", "profile-1")
	f.writeProfile("2", "profile-2")
	// A pre-existing .bak makes the backup of profile 2 refuse (renaming the
	// active path over it would destroy the only copy there is).
	f.writeBak("2", "stale")

	if got := BackupProfiles(f.p); got != ResultFailed {
		t.Fatalf("BackupProfiles with a profile that cannot be backed up = %v, want ResultFailed", got)
	}
	// THE PARTIAL STATE IS WHAT THERE IS: the profile that was already backed
	// up stays backed up, the refused one stays untouched. Nothing here asks
	// for a rollback; the CALLER (setUp) must keep the pending journal entry
	// (journal.KindProfiles + journal.ParamDataPath) on this failure, because
	// the machine may be half changed. The next run finds the already backed up
	// profile in this very state and the revert undoes it from the .bak.
	//
	// The mapset iteration order is not deterministic, so the already-backed-up
	// profile is asserted order-independently: its data is at exactly one of
	// the two places, never in both and never in neither.
	_, activeErr := os.Stat(filepath.Join(f.activePath("1"), dataFileName))
	_, bakErr := os.Stat(filepath.Join(f.bakPath("1"), dataFileName))
	if (activeErr == nil) == (bakErr == nil) {
		t.Fatalf("profile 1: its data must be at exactly one of the active path or the .bak (active has data = %v, backup has data = %v)",
			activeErr == nil, bakErr == nil)
	}
	if activeErr == nil {
		// Profile 1 was not reached: the active data is intact.
		data, err := os.ReadFile(filepath.Join(f.activePath("1"), dataFileName))
		if err != nil || string(data) != "profile-1" {
			t.Fatalf("profile 1: active data lost: %q err = %v", data, err)
		}
	} else {
		// Profile 1 was backed up before the failure: the .bak holds the data
		// and the active path is the fresh empty one.
		data, err := os.ReadFile(filepath.Join(f.bakPath("1"), dataFileName))
		if err != nil || string(data) != "profile-1" {
			t.Fatalf("profile 1: .bak content = %q err = %v", data, err)
		}
		if entries, err := os.ReadDir(f.activePath("1")); err != nil || len(entries) != 0 {
			t.Fatalf("profile 1: the active path must be empty after its backup: %v", err)
		}
	}
	// Profile 2 refused: its active data is intact and the pre-existing .bak
	// was never renamed over.
	assertDataDir(t, "2 active", f.activePath("2"), dirWithData("profile-2"))
	assertDataDir(t, "2 .bak", f.bakPath("2"), dirWithData("stale"))
}

// ---------------------------------------------------------------------------
// 7) The pre-existing .bak: orphan vs pending session.
// ---------------------------------------------------------------------------

// DECIDED AND PINNED HERE (the orphan half): a pre-existing .bak that does not
// belong to the pending session makes BackupProfiles fail (ResultFailed), and
// the failure line must (a) name the .bak path and (b) say how to recover:
// remove the .bak manually (after checking it) or run the revert. The exact
// wording is free; the test accepts any message that names the path and one of
// "delete", "remove" or "revert".
//
// CRITERIO NO VERIFICABLE EN ESTE PAQUETE (the pending-session half): "un .bak
// preexistente que es de la sesion pendiente (journal) permite reejecutar el
// setup" needs to read the journal (journal.KindProfiles + journal.ParamDataPath
// + journal.StatePending), which lives one package up in internal/cmd (see
// dropPendingEntry there). The contract of this package has no seam for it (no
// function takes or returns journal information), so it cannot be pinned from
// launcher-config/internal/userData; it belongs to the cmd tests.
func TestBackupProfilesOrphanBakNamesBackupAndRecovery(t *testing.T) {
	f := newProfilesFixture(t)
	f.writeProfile(contractProfile, activeDataMarker)
	f.writeBak(contractProfile, backupDataMarker)

	logs := captureLogs(t)
	if got := BackupProfiles(f.p); got != ResultFailed {
		t.Fatalf("BackupProfiles with a pre-existing .bak = %v, want ResultFailed", got)
	}
	out := logs()
	if !strings.Contains(out, f.bakPath(contractProfile)) {
		t.Fatalf("the refusal must name the .bak path %s, got %q", f.bakPath(contractProfile), out)
	}
	lower := strings.ToLower(out)
	for _, hint := range []string{"delete", "remove", "revert"} {
		if strings.Contains(lower, hint) {
			return
		}
	}
	t.Fatalf("the refusal must say how to recover (remove the .bak manually, or run the revert), got %q", out)
}

// ---------------------------------------------------------------------------
// 8) Nothing writes outside t.TempDir().
// ---------------------------------------------------------------------------

// Every fixture of this file builds its paths under t.TempDir() through
// commonUserData.NewPath, so the happy paths cannot escape. The realistic
// escape is the working directory: the binaries chdir to their own folder, and
// a base the package cannot anchor (nil *Path, a relative base, an empty Data
// path) must fail without materialising anything there.
func TestOperationsNeverWriteOutsideTheGivenPath(t *testing.T) {
	cwd := t.TempDir()
	t.Chdir(cwd)
	before := snapshotTree(t, cwd)

	if commonUserData.NewPath("relative", "age1") != nil {
		t.Fatal("NewPath must refuse a relative base")
	}
	if r := BackupProfiles(nil); r.Success() {
		t.Fatal("BackupProfiles on a nil path must fail")
	}
	if r := RestoreProfiles(nil, false); r.Success() {
		t.Fatal("RestoreProfiles on a nil path must fail")
	}
	if d := Metadata(nil); d.Path != "" {
		t.Fatalf("Metadata on a nil path = %q, want the empty Data", d.Path)
	}
	degenerate := Data{Path: ""}
	if r := degenerate.Backup(); r.Success() {
		t.Fatal("Backup of an empty path must fail")
	}
	if r := degenerate.Restore(); r.Success() {
		t.Fatal("Restore of an empty path must fail")
	}

	after := snapshotTree(t, cwd)
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("the operations wrote outside the given path, into the working directory: before = %v, after = %v", before, after)
	}
}
