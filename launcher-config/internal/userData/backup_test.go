package userData

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	commonLogger "github.com/luskaner/ageServer/common/logger"
	commonUserData "github.com/luskaner/ageServer/launcher-common/userData"
)

const (
	dataFileName       = "save.txt"
	activeDataMarker   = "active-data"
	backupDataMarker   = "bak-data"
	isolatedDataMarker = "lan-data"
)

// dirExpect describes the expected state of one of the three switchPaths paths
// (active, .bak, .lan).
type dirExpect struct {
	exists  bool
	content string // empty means: exists and must be an empty directory
}

func dirWithData(content string) dirExpect {
	return dirExpect{exists: true, content: content}
}

var dirEmpty = dirExpect{exists: true}

var dirNone = dirExpect{}

func writeDataDir(t *testing.T, path string, content string) {
	t.Helper()
	if err := os.MkdirAll(path, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, dataFileName), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func assertDataDir(t *testing.T, name string, path string, expect dirExpect) {
	t.Helper()
	_, err := os.Stat(path)
	if !expect.exists {
		if !os.IsNotExist(err) {
			t.Fatalf("%s: %s must not exist, stat err = %v", name, path, err)
		}
		return
	}
	if err != nil {
		t.Fatalf("%s: %s must exist: %v", name, path, err)
	}
	if expect.content == "" {
		entries, err := os.ReadDir(path)
		if err != nil {
			t.Fatalf("%s: read %s: %v", name, path, err)
		}
		if len(entries) != 0 {
			t.Fatalf("%s: %s must be empty, has %d entries", name, path, len(entries))
		}
		return
	}
	data, err := os.ReadFile(filepath.Join(path, dataFileName))
	if err != nil {
		t.Fatalf("%s: read %s: %v", name, filepath.Join(path, dataFileName), err)
	}
	if string(data) != expect.content {
		t.Fatalf("%s: %s content = %q, want %q", name, path, data, expect.content)
	}
}

func switchState(active, bak, lan dirExpect) [3]dirExpect {
	return [3]dirExpect{active, bak, lan}
}

const (
	iActive = 0
	iBak    = 1
	iLan    = 2
)

type switchTableCase struct {
	name    string
	initial [3]dirExpect
	// want is the Result the contract fixes for the combination.
	want  Result
	final [3]dirExpect
}

// runSwitchTable drives the state table over (exists active, exists .bak,
// exists .lan). It only uses the exported Backup/Restore API, so it stays
// valid regardless of the internal switchPaths parameter order.
func runSwitchTable(t *testing.T, cases []switchTableCase, op func(Data) Result, opName string) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			base := t.TempDir()
			active := filepath.Join(base, "profile")
			d := Data{Path: active}
			paths := [3]string{active, d.originalPath(), d.isolatedPath()}
			if paths[iBak] == "" || paths[iLan] == "" {
				t.Fatal("TransformPath must produce .bak and .lan siblings for an active path")
			}
			for i, state := range tc.initial {
				if state.exists {
					writeDataDir(t, paths[i], state.content)
				}
			}
			if got := op(d); got != tc.want {
				t.Fatalf("%s returned %v, want %v", opName, got, tc.want)
			}
			for i, state := range tc.final {
				assertDataDir(t, paths[i], paths[i], state)
			}
		})
	}
}

// Backup = "the active path moves to .bak and .lan (or a freshly created empty
// one) becomes the active path". Table over (exists active, exists .bak,
// exists .lan) — the eight combinations. Every state with a .bak refuses:
// renaming the active path over an existing .bak would destroy the only copy
// there is, whoever put it there.
func TestBackupStateTable(t *testing.T) {
	runSwitchTable(t, []switchTableCase{
		{
			name:    "existing .bak refuses: active, .bak and nothing else",
			initial: switchState(dirWithData(activeDataMarker), dirWithData(backupDataMarker), dirNone),
			want:    ResultFailed,
			final:   switchState(dirWithData(activeDataMarker), dirWithData(backupDataMarker), dirNone),
		},
		{
			name:    "existing .bak refuses: no active, .bak only",
			initial: switchState(dirNone, dirWithData(backupDataMarker), dirNone),
			want:    ResultFailed,
			final:   switchState(dirNone, dirWithData(backupDataMarker), dirNone),
		},
		{
			name:    "existing .bak refuses: active, .bak and .lan",
			initial: switchState(dirWithData(activeDataMarker), dirWithData(backupDataMarker), dirWithData(isolatedDataMarker)),
			want:    ResultFailed,
			final:   switchState(dirWithData(activeDataMarker), dirWithData(backupDataMarker), dirWithData(isolatedDataMarker)),
		},
		{
			name:    "existing .bak refuses: .bak and .lan, no active",
			initial: switchState(dirNone, dirWithData(backupDataMarker), dirWithData(isolatedDataMarker)),
			want:    ResultFailed,
			final:   switchState(dirNone, dirWithData(backupDataMarker), dirWithData(isolatedDataMarker)),
		},
		{
			name:    "plain backup: active to .bak, fresh empty active",
			initial: switchState(dirWithData(activeDataMarker), dirNone, dirNone),
			want:    ResultDone,
			final:   switchState(dirEmpty, dirWithData(activeDataMarker), dirNone),
		},
		{
			name:    "existing .lan is promoted to active",
			initial: switchState(dirWithData(activeDataMarker), dirNone, dirWithData(isolatedDataMarker)),
			want:    ResultDone,
			final:   switchState(dirWithData(isolatedDataMarker), dirWithData(activeDataMarker), dirNone),
		},
		{
			name:    "nothing anywhere creates the empty hierarchy",
			initial: switchState(dirNone, dirNone, dirNone),
			want:    ResultDone,
			final:   switchState(dirEmpty, dirEmpty, dirNone),
		},
		{
			name:    "only .lan: hierarchy created, .lan promoted to active",
			initial: switchState(dirNone, dirNone, dirWithData(isolatedDataMarker)),
			want:    ResultDone,
			final:   switchState(dirWithData(isolatedDataMarker), dirEmpty, dirNone),
		},
	}, func(d Data) Result { return d.Backup() }, "Backup")
}

// Restore = "the active path moves to .lan and .bak becomes the active path".
// Table over (exists active, exists .bak, exists .lan).
func TestRestoreStateTable(t *testing.T) {
	runSwitchTable(t, []switchTableCase{
		{
			name:    "already restored with active and .lan is a no-op success",
			initial: switchState(dirWithData(activeDataMarker), dirNone, dirWithData(isolatedDataMarker)),
			want:    ResultNothingToDo,
			final:   switchState(dirWithData(activeDataMarker), dirNone, dirWithData(isolatedDataMarker)),
		},
		{
			name:    "already restored with all three is a no-op success",
			initial: switchState(dirWithData(activeDataMarker), dirWithData(backupDataMarker), dirWithData(isolatedDataMarker)),
			want:    ResultNothingToDo,
			final:   switchState(dirWithData(activeDataMarker), dirWithData(backupDataMarker), dirWithData(isolatedDataMarker)),
		},
		{
			name:    "completes an interrupted restore: .bak moves to active, .lan preserved",
			initial: switchState(dirNone, dirWithData(backupDataMarker), dirWithData(isolatedDataMarker)),
			want:    ResultDone,
			final:   switchState(dirWithData(backupDataMarker), dirNone, dirWithData(isolatedDataMarker)),
		},
		{
			name:    ".lan only is a no-op success",
			initial: switchState(dirNone, dirNone, dirWithData(isolatedDataMarker)),
			want:    ResultNothingToDo,
			final:   switchState(dirNone, dirNone, dirWithData(isolatedDataMarker)),
		},
		{
			name:    "no .lan and no .bak touches nothing (no apparent data loss)",
			initial: switchState(dirWithData(activeDataMarker), dirNone, dirNone),
			want:    ResultNothingToDo,
			// The real data must stay in the active path: no move to .lan, no
			// empty active directory created out of thin air.
			final: switchState(dirWithData(activeDataMarker), dirNone, dirNone),
		},
		{
			name:    "nothing anywhere is a no-op success",
			initial: switchState(dirNone, dirNone, dirNone),
			want:    ResultNothingToDo,
			final:   switchState(dirNone, dirNone, dirNone),
		},
		{
			name:    "normal restore: active to .lan, .bak to active",
			initial: switchState(dirWithData(activeDataMarker), dirWithData(backupDataMarker), dirNone),
			want:    ResultDone,
			final:   switchState(dirWithData(backupDataMarker), dirNone, dirWithData(activeDataMarker)),
		},
		{
			name:    "only .bak is restored directly (no .lan side effects)",
			initial: switchState(dirNone, dirWithData(backupDataMarker), dirNone),
			want:    ResultDone,
			final:   switchState(dirWithData(backupDataMarker), dirNone, dirNone),
		},
	}, func(d Data) Result { return d.Restore() }, "Restore")
}

// Backup with an existing .bak must return false AND log one reason line
// naming the .bak path (today it fails silently). It must never rename over
// an existing .bak, which would destroy the original data.
func TestBackupOverExistingBakLogsReason(t *testing.T) {
	for _, withActive := range []bool{true, false} {
		base := t.TempDir()
		active := filepath.Join(base, "profile")
		d := Data{Path: active}
		bakPath := d.originalPath()
		if withActive {
			writeDataDir(t, active, activeDataMarker)
		}
		writeDataDir(t, bakPath, backupDataMarker)

		var buf bytes.Buffer
		commonLogger.Initialize(&buf)
		got := d.Backup()
		commonLogger.Initialize(os.Stdout)
		if got.Success() {
			t.Fatal("Backup must fail when the .bak already exists")
		}
		if got != ResultFailed {
			t.Fatalf("Backup over an existing .bak = %v, want ResultFailed", got)
		}
		out := buf.String()
		if !strings.Contains(out, bakPath) || !strings.Contains(out, "exist") {
			t.Fatalf("Backup must log a reason line naming the .bak path and that it exists, got %q", out)
		}
		// The existing .bak must never be renamed over.
		assertDataDir(t, bakPath, bakPath, dirWithData(backupDataMarker))
		if withActive {
			assertDataDir(t, active, active, dirWithData(activeDataMarker))
		} else if _, err := os.Stat(active); !os.IsNotExist(err) {
			t.Fatalf("active must not be created when refusing: %v", err)
		}
	}
}

// Exercises the full switchPaths cycle through the exported API: Backup moves
// active -> .bak leaving .lan in place; Restore moves it back.
func TestBackupRestoreCycle(t *testing.T) {
	base := t.TempDir()
	active := filepath.Join(base, "profile")

	d := Data{Path: active}
	if err := os.MkdirAll(active, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(active, "save.txt"), []byte("data"), 0644); err != nil {
		t.Fatal(err)
	}

	if got := d.Backup(); !got.Success() {
		t.Fatalf("Backup failed: %v", got)
	}
	// Original data must live in the .bak directory...
	bakData, err := os.ReadFile(filepath.Join(base, "profile.bak", "save.txt"))
	if err != nil || string(bakData) != "data" {
		t.Fatalf(".bak content = %q err = %v", bakData, err)
	}
	// ...and the active path must be a fresh EMPTY directory for the game.
	entries, err := os.ReadDir(active)
	if err != nil || len(entries) != 0 {
		t.Fatalf("active dir after Backup = %v (%d entries), want empty", entries, len(entries))
	}

	if got := d.Restore(); !got.Success() {
		t.Fatalf("Restore failed: %v", got)
	}
	restored, err := os.ReadFile(filepath.Join(active, "save.txt"))
	if err != nil || string(restored) != "data" {
		t.Fatalf("restored content = %q err = %v", restored, err)
	}
	if _, err = os.Stat(filepath.Join(base, "profile.bak")); !os.IsNotExist(err) {
		t.Fatal(".bak must be consumed by Restore")
	}
}

func TestBackupWhenOriginalMissingCreatesHierarchy(t *testing.T) {
	base := t.TempDir()
	// Deep hierarchy whose parents do not exist yet.
	active := filepath.Join(base, "Games", "My Games", "Age of Empires 2 DE")
	d := Data{Path: active}

	if got := d.Backup(); !got.Success() {
		t.Fatalf("Backup failed: %v", got)
	}
	// The whole hierarchy must exist with a fresh active dir, and the
	// original data preserved in the .bak sibling.
	if _, err := os.Stat(active); err != nil {
		t.Fatalf("active dir missing: %v", err)
	}
	if _, err := os.Stat(active + ".bak"); err != nil {
		t.Fatalf(".bak sibling missing: %v", err)
	}
	_ = commonUserData.TypeActive
}

// A rename that cannot happen must say why. Before this, switchPaths printed
// "Renaming/Moving" and then returned false with no further line, so a profile
// folder held open by another process (Explorer sitting on it, the indexer, the
// antivirus) looked like a hang and the log never named the path at fault.
func TestLogSwitchFailureNamesPathAndReason(t *testing.T) {
	var buf bytes.Buffer
	commonLogger.Initialize(&buf)
	defer commonLogger.Initialize(os.Stdout)

	logSwitchFailure("rename", `C:\p\1`, fs.ErrPermission)

	out := buf.String()
	if !strings.Contains(out, `C:\p\1`) {
		t.Fatalf("output does not name the path: %q", out)
	}
	if !strings.Contains(out, fs.ErrPermission.Error()) {
		t.Fatalf("output does not carry the reason: %q", out)
	}
}

// renameWithRetry must surface the error once the attempts are exhausted, so the
// caller can log it instead of swallowing it.
func TestRenameWithRetryReturnsError(t *testing.T) {
	base := t.TempDir()
	if err := renameWithRetry(filepath.Join(base, "missing"), filepath.Join(base, "target")); err == nil {
		t.Fatal("expected an error renaming a missing path")
	}
}

// And it must still rename when the first attempt is enough.
func TestRenameWithRetrySucceeds(t *testing.T) {
	base := t.TempDir()
	from := filepath.Join(base, "from")
	if err := os.MkdirAll(from, 0755); err != nil {
		t.Fatal(err)
	}
	to := filepath.Join(base, "to")
	if err := renameWithRetry(from, to); err != nil {
		t.Fatalf("renameWithRetry: %v", err)
	}
	if _, err := os.Stat(to); err != nil {
		t.Fatalf("target missing: %v", err)
	}
}

// Backup is fail-fast: when the 3rd of 4 elements fails, the two already
// processed elements stay backed up (no per-element compensation anymore) and
// the 4th element is never touched.
func TestBackupProfilesFailFastPreservesAlreadyBackedUp(t *testing.T) {
	base := t.TempDir()
	p := commonUserData.NewPath(base, "age2")
	baseDir := p.String()
	if err := os.MkdirAll(baseDir, 0755); err != nil {
		t.Fatal(err)
	}
	names := []string{"1", "2", "3", "4"}
	for _, name := range names {
		dir := filepath.Join(baseDir, name)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, dataFileName), []byte(name), 0644); err != nil {
			t.Fatal(err)
		}
	}
	calls := 0
	main := func(data Data) bool {
		calls++
		if calls == 3 {
			return false
		}
		return backupProfile(data)
	}
	if runProfileMethod(p, main, true) {
		t.Fatal("expected runProfileMethod to return false when an element fails")
	}
	if calls != 3 {
		t.Fatalf("Backup must stop at the first failure: expected 3 calls, got %d", calls)
	}
	backedUp := 0
	for _, name := range names {
		active := filepath.Join(baseDir, name)
		if _, err := os.Stat(active + ".bak"); err == nil {
			backedUp++
			// The .bak keeps the original data and the active path is empty.
			data, err := os.ReadFile(filepath.Join(active+".bak", dataFileName))
			if err != nil || string(data) != name {
				t.Fatalf("profile %s: .bak content = %q err = %v", name, data, err)
			}
			if entries, err := os.ReadDir(active); err != nil || len(entries) != 0 {
				t.Fatalf("profile %s: active must be empty after backup: %v", name, err)
			}
		} else {
			// Not reached by Backup: data must be intact in the active path.
			data, err := os.ReadFile(filepath.Join(active, dataFileName))
			if err != nil || string(data) != name {
				t.Fatalf("profile %s: active data lost: %q err = %v", name, data, err)
			}
		}
	}
	// Exactly the 2 elements processed before the failing one stay backed up;
	// the failing element and the never-reached one stay intact.
	if backedUp != 2 {
		t.Fatalf("expected exactly 2 profiles to stay backed up, got %d", backedUp)
	}
}

// Restore always continues past a failed element: with the 2nd of 4 failing,
// elements 1, 3 and 4 are still attempted and the result is false. There is no
// per-element compensation, so the failed element keeps its .bak.
func TestRestoreProfilesContinuesPastFailedElement(t *testing.T) {
	base := t.TempDir()
	p := commonUserData.NewPath(base, "age2")
	baseDir := p.String()
	if err := os.MkdirAll(baseDir, 0755); err != nil {
		t.Fatal(err)
	}
	names := []string{"1", "2", "3", "4"}
	for _, name := range names {
		dir := filepath.Join(baseDir, name)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, dataFileName), []byte(name), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if got := BackupProfiles(p); !got.Success() {
		t.Fatalf("initial BackupProfiles failed: %v", got)
	}
	calls := 0
	main := func(data Data) bool {
		calls++
		if calls == 2 {
			return false
		}
		return restoreProfile(data)
	}
	if runProfileMethod(p, main, false) {
		t.Fatal("expected runProfileMethod to return false when an element fails")
	}
	if calls != 4 {
		t.Fatalf("Restore must attempt every element: expected 4 calls, got %d", calls)
	}
	restored := 0
	for _, name := range names {
		active := filepath.Join(baseDir, name)
		if data, err := os.ReadFile(filepath.Join(active, dataFileName)); err == nil && string(data) == name {
			restored++
			if _, err := os.Stat(active + ".bak"); !os.IsNotExist(err) {
				t.Fatalf("profile %s: .bak must be consumed by Restore", name)
			}
		} else {
			// The failed element: still backed up, active empty.
			bakData, err := os.ReadFile(filepath.Join(active+".bak", dataFileName))
			if err != nil || string(bakData) != name {
				t.Fatalf("profile %s: .bak content = %q err = %v", name, bakData, err)
			}
			if entries, err := os.ReadDir(active); err != nil || len(entries) != 0 {
				t.Fatalf("profile %s: active must stay empty for the failed element", name)
			}
		}
	}
	if restored != 3 {
		t.Fatalf("expected 3 restored profiles (element 2 failed), got %d", restored)
	}
}

// reverseFailed is kept in the RestoreProfiles signature for internal
// compatibility but ignored: Restore always continues past a failed element.
// Both flag values must restore everything when nothing fails.
func TestRestoreProfilesIgnoresReverseFailed(t *testing.T) {
	for _, reverseFailed := range []bool{false, true} {
		base := t.TempDir()
		p := commonUserData.NewPath(base, "age2")
		baseDir := p.String()
		if err := os.MkdirAll(baseDir, 0755); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"1", "2", "3"} {
			dir := filepath.Join(baseDir, name)
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, dataFileName), []byte(name), 0644); err != nil {
				t.Fatal(err)
			}
		}
		if !BackupProfiles(p).Success() {
			t.Fatalf("reverseFailed=%v: initial BackupProfiles failed", reverseFailed)
		}
		if got := RestoreProfiles(p, reverseFailed); !got.Success() {
			t.Fatalf("reverseFailed=%v: RestoreProfiles failed", reverseFailed)
		}
		for _, name := range []string{"1", "2", "3"} {
			active := filepath.Join(baseDir, name)
			if data, err := os.ReadFile(filepath.Join(active, dataFileName)); err != nil || string(data) != name {
				t.Fatalf("reverseFailed=%v: profile %s not restored: %q err = %v", reverseFailed, name, data, err)
			}
			if _, err := os.Stat(active + ".bak"); !os.IsNotExist(err) {
				t.Fatalf("reverseFailed=%v: profile %s: .bak must be consumed", reverseFailed, name)
			}
		}
	}
}
