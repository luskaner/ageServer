package cmd

import (
	"crypto/x509"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"testing"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/common/executor/exec"
	launcherCommon "github.com/luskaner/ageServer/launcher-common"
	"github.com/luskaner/ageServer/launcher-common/journal"
	commonUserData "github.com/luskaner/ageServer/launcher-common/userData"
	"github.com/luskaner/ageServer/launcher-config/internal"
	"github.com/luskaner/ageServer/launcher-config/internal/userData"
)

// tempJournalPaths remembers the journal path of the test that is running. It is
// needed because t.TempDir() hands out a NEW directory on each of its calls, so
// without remembering it the journal a run wrote (through
// saveCmdDeps/useTempJournal) and the one a test opens to inspect it would be two
// different files. The entry is dropped when the test ends, so a second run of
// the same test (go test -count=N) starts from an empty journal again.
var tempJournalPaths sync.Map

// openTempJournal opens a journal inside t.TempDir(). Every call within the
// same test shares the directory, so it is the same file the run under test
// wrote. No test of this package may ever touch the real user journal.
func openTempJournal(t *testing.T) *journal.Journal {
	t.Helper()
	path, ok := tempJournalPaths.Load(t.Name())
	if !ok {
		path = filepath.Join(t.TempDir(), "config-journal.json")
		tempJournalPaths.Store(t.Name(), path)
		t.Cleanup(func() { tempJournalPaths.Delete(t.Name()) })
	}
	j, err := journal.OpenAt(path.(string))
	if err != nil {
		t.Fatalf("journal.OpenAt: %v", err)
	}
	return j
}

// useTempJournal points journalOpenFn at a journal inside t.TempDir().
func useTempJournal(t *testing.T) *journal.Journal {
	t.Helper()
	j := openTempJournal(t)
	journalOpenFn = func() (*journal.Journal, error) { return j, nil }
	return j
}

// assertNoJournalEntries fails when the journal holds any entry at all.
func assertNoJournalEntries(t *testing.T) {
	t.Helper()
	entries, err := openTempJournal(t).Undoable("")
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("journal entries = %v, want none", entries)
	}
}

// successfulSetupDeps prepares every dependency of runSetUp so that all of its
// steps succeed. Each test then overrides the single dependency it wants to
// fail. The journal is a real one inside t.TempDir().
func successfulSetupDeps(t *testing.T) {
	t.Helper()
	resetCmdState(t)
	saveCmdDeps(t)
	supportedGamesContainsFn = func(string) bool { return true }
	statFn = func(string) (os.FileInfo, error) { return mockFileInfo{isDir: true}, nil }
	initializeFn = func(string) error { return nil }
	isAdminFn = func() bool { return true }
	connectAgentFn = func() error { return errors.New("not connected") }
	runSetUpAdminFn = func(string, string, net.IP, bool, []byte, bool, bool, bool) (error, int) {
		return nil, common.ErrSuccess
	}
	stopAgentIfNeededFn = func() bool { return true }
	bytesToCertFn = func([]byte) *x509.Certificate { return dummyCert }
	addUserCertsFn = func([]*x509.Certificate) error { return nil }
	metadataBackupFn = func(*commonUserData.Path) userData.Result { return userData.ResultDone }
	backupProfilesFn = func(*commonUserData.Path) userData.Result { return userData.ResultDone }
	newCACertFn = func(string, string) caCertifier { return &mockCACert{} }
	addHostsFn = func(net.IP, string, string, string, bool, func() *exec.Result) (bool, error) {
		return true, nil
	}
	writeAsPemFn = func([]byte, *os.File) error { return nil }
	useTempJournal(t)
}

// forbidCompensation spies on every entry point the old undoSetUp used: after
// the refactor none of them may be reached by a setup run.
func forbidCompensation(t *testing.T) {
	t.Helper()
	removeUserCertsFn = func() ([]*x509.Certificate, error) {
		t.Error("runSetUp compensated: removeUserCertsFn was called")
		return nil, nil
	}
	metadataRestoreFn = func(*commonUserData.Path) userData.Result {
		t.Error("runSetUp compensated: metadataRestoreFn was called")
		return userData.ResultDone
	}
	restoreProfilesFn = func(*commonUserData.Path, bool) userData.Result {
		t.Error("runSetUp compensated: restoreProfilesFn was called")
		return userData.ResultDone
	}
	// The certFile step may clean up its own half-written file through this
	// seam, so tests that exercise it must replace this spy.
	removeFileFn = func(string) error {
		t.Error("runSetUp compensated: removeFileFn was called")
		return nil
	}
	newCACertFn = func(string, string) caCertifier {
		return &failRestoreCACert{t: t}
	}
}

// failRestoreCACert is a caCertifier whose Restore fails the test: a restore is
// only legitimate inside the gameCACert step (its internal atomicity), never as
// a global compensation.
type failRestoreCACert struct{ t *testing.T }

func (c *failRestoreCACert) Backup() error { return nil }
func (c *failRestoreCACert) Restore() (error, []*x509.Certificate) {
	c.t.Error("runSetUp compensated: game certificate restore was called")
	return nil, nil
}
func (c *failRestoreCACert) Append(_ []*x509.Certificate) error { return nil }

// countingCACert records how many times each of its methods ran.
type countingCACert struct {
	backupErr    error
	appendErr    error
	backupCalls  int
	appendCalls  int
	restoreCalls int
}

func (m *countingCACert) Backup() error                         { m.backupCalls++; return m.backupErr }
func (m *countingCACert) Restore() (error, []*x509.Certificate) { m.restoreCalls++; return nil, nil }
func (m *countingCACert) Append(_ []*x509.Certificate) error    { m.appendCalls++; return m.appendErr }

// entryShapes reduces journal entries to what a test may compare across two
// different runs: kind, state and params (the timestamps differ by definition).
func entryShapes(entries []journal.Entry) []string {
	shapes := make([]string, 0, len(entries))
	for _, entry := range entries {
		shapes = append(shapes, fmt.Sprintf("%s/%s/%v", entry.Kind, entry.State, entry.Params))
	}
	slices.Sort(shapes)
	return shapes
}

// ---------------------------------------------------------------------------
// Journal semantics of the setup steps
// ---------------------------------------------------------------------------

// Each step records its entry as pending BEFORE running and promotes it to
// applied afterwards, so the recorded journal operations of a two-step run are
// exactly append(pending), markApplied, append(pending), markApplied.
func TestRunSetUpJournalSequencePendingThenApplied(t *testing.T) {
	successfulSetupDeps(t)
	var ops []string
	journalAppendFn = func(j *journal.Journal, entry journal.Entry) error {
		ops = append(ops, "append:"+string(entry.Kind)+":"+string(entry.State))
		return j.Append(entry)
	}
	journalMarkAppliedFn = func(j *journal.Journal, key string) error {
		ops = append(ops, "mark:"+key)
		return j.MarkApplied(key)
	}
	if _, exitCode := runSetUp([]string{"--game", "age2", "--metadata", "--profiles", "--dataPath", "data"}); exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0", exitCode)
	}
	metadataEntry := journal.Entry{Kind: journal.KindMetadata, GameId: "age2", Params: map[string]string{"dataPath": "data"}}
	profilesEntry := journal.Entry{Kind: journal.KindProfiles, GameId: "age2", Params: map[string]string{"dataPath": "data"}}
	want := []string{
		"append:metadata:pending",
		"mark:" + metadataEntry.Key(),
		"append:profiles:pending",
		"mark:" + profilesEntry.Key(),
	}
	if !slices.Equal(ops, want) {
		t.Fatalf("journal operations = %v, want %v", ops, want)
	}
	entries, err := openTempJournal(t).Undoable("age2")
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	for _, entry := range entries {
		if entry.State != journal.StateApplied {
			t.Errorf("entry %s = %s, want applied", entry.Key(), entry.State)
		}
	}
}

// A failing step stops the whole setup with its own error code; the steps
// before it stay applied in the journal and nothing is compensated.
func TestRunSetUpStepFailureKeepsEarlierStepsApplied(t *testing.T) {
	successfulSetupDeps(t)
	forbidCompensation(t)
	var removedKinds []journal.Kind
	journalRemoveFn = func(j *journal.Journal, gameId string, kinds ...journal.Kind) error {
		removedKinds = append(removedKinds, kinds...)
		return j.Remove(gameId, kinds...)
	}
	backupProfilesFn = func(*commonUserData.Path) userData.Result { return userData.ResultFailed }
	_, exitCode := runSetUp([]string{"--game", "age2", "--metadata", "--profiles", "--dataPath", "data"})
	if exitCode != internal.ErrProfilesBackup {
		t.Fatalf("exitCode = %d, want ErrProfilesBackup %d", exitCode, internal.ErrProfilesBackup)
	}
	entries, err := openTempJournal(t).Undoable("age2")
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	// The failed backup conserves its pending entry: a backup that failed half
	// way may have already moved profiles, so the run must not look clean.
	if len(entries) != 2 {
		t.Fatalf("journal after the failed run = %v, want the conserved profiles entry and the applied metadata entry", entries)
	}
	if !slices.ContainsFunc(entries, func(e journal.Entry) bool { return e.Kind == journal.KindProfiles && e.State == journal.StatePending }) {
		t.Errorf("the pending profiles entry must be conserved: %v", entries)
	}
	if !slices.ContainsFunc(entries, func(e journal.Entry) bool { return e.Kind == journal.KindMetadata && e.State == journal.StateApplied }) {
		t.Errorf("the applied metadata entry must be untouched: %v", entries)
	}
	if slices.Contains(removedKinds, journal.KindMetadata) {
		t.Error("the entry of a successful step must never be removed")
	}
}

// The hosts-custom step has no internal atomicity guarantee (the write may be
// half applied and the state of an eventual elevated run is unknown), so a
// failing one conserves its pending entry for the next revert.
func TestRunSetUpHostsFailureKeepsPendingEntry(t *testing.T) {
	successfulSetupDeps(t)
	forbidCompensation(t)
	addHostsFn = func(net.IP, string, string, string, bool, func() *exec.Result) (bool, error) {
		return false, errors.New("hosts fail")
	}
	_, exitCode := runSetUp([]string{"--game", "age2", "--ip", "127.0.0.2", "--hostFilePath", "hosts.txt"})
	if exitCode != internal.ErrHostsAdd {
		t.Fatalf("exitCode = %d, want ErrHostsAdd %d", exitCode, internal.ErrHostsAdd)
	}
	entries, err := openTempJournal(t).Undoable("age2")
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	// Only the custom hosts file record is conserved (the hosts kind is never
	// recorded for a custom-file mapping): the mapping itself lives in the
	// file, which the revert deletes as a whole.
	if len(entries) != 1 || entries[0].Kind != journal.KindHostFile {
		t.Fatalf("journal after the failed hosts step = %v, want the conserved hostFile entry", entries)
	}
	for _, entry := range entries {
		if entry.State != journal.StatePending {
			t.Errorf("%s entry state = %s, want pending", entry.Kind, entry.State)
		}
	}
}

// When the Append of the hosts-custom step fails (the step records ONE entry
// now: the custom hosts file), the step does not run at all. Nothing is
// registered in the journal: no ghost entry is left behind for the revert to
// clean up.
func TestRunSetUpHostFileAppendFailureSkipsHostsStep(t *testing.T) {
	successfulSetupDeps(t)
	forbidCompensation(t)
	addHostsFn = func(net.IP, string, string, string, bool, func() *exec.Result) (bool, error) {
		t.Error("the hosts-custom step must not run when its journal record cannot be written")
		return true, nil
	}
	journalAppendFn = func(j *journal.Journal, entry journal.Entry) error {
		if entry.Kind == journal.KindHostFile {
			return errors.New("disk full")
		}
		return j.Append(entry)
	}
	_, exitCode := runSetUp([]string{"--game", "age2", "--ip", "127.0.0.2", "--hostFilePath", "hosts.txt"})
	if exitCode != internal.ErrHostsAdd {
		t.Fatalf("exitCode = %d, want ErrHostsAdd %d", exitCode, internal.ErrHostsAdd)
	}
	assertNoJournalEntries(t)
}

// failAppendRestoreCACert fails both its Append and its Restore and counts the
// restores, to exercise the conservation path of the gameCACert step's
// internal restore (restoreGameStore).
type failAppendRestoreCACert struct {
	restoreCalls int
}

func (m *failAppendRestoreCACert) Backup() error { return nil }
func (m *failAppendRestoreCACert) Restore() (error, []*x509.Certificate) {
	m.restoreCalls++
	return errors.New("restore fail"), nil
}
func (m *failAppendRestoreCACert) Append(_ []*x509.Certificate) error {
	return errors.New("append fail")
}

// The gameCACert step restores the backup it took when its append fails; when
// that internal restore fails too, the game's store may be half changed, so
// the KindGameCACert entry is CONSERVED (pending) for the revert.
func TestRunSetUpGameCertRestoreFailureConservesEntry(t *testing.T) {
	successfulSetupDeps(t)
	gameCert := &failAppendRestoreCACert{}
	newCACertFn = func(string, string) caCertifier { return gameCert }
	_, exitCode := runSetUp([]string{"--game", "age2", "--caStoreCert", "dGVzdA==", "--gamePath", "/tmp"})
	if exitCode != internal.ErrGameCertAdd {
		t.Fatalf("exitCode = %d, want ErrGameCertAdd %d", exitCode, internal.ErrGameCertAdd)
	}
	if gameCert.restoreCalls == 0 {
		t.Error("the gameCACert step must attempt the internal restore of the backup when its append fails")
	}
	entries, err := openTempJournal(t).Undoable("age2")
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	if len(entries) != 1 || entries[0].Kind != journal.KindGameCACert || entries[0].State != journal.StatePending {
		t.Fatalf("journal after the failed internal restore = %v, want the pending gameCACert entry conserved", entries)
	}
}

// An admin failure the mapping cannot interpret (any code other than
// success / localCertAdd / localCertAddParse / ipMapAdd) is recorded
// conservatively: every kind the run asked for stays recorded.
func TestRunSetUpAdminFailureRecordsConservativeEntries(t *testing.T) {
	successfulSetupDeps(t)
	forbidCompensation(t)
	runSetUpAdminFn = func(string, string, net.IP, bool, []byte, bool, bool, bool) (error, int) {
		return nil, adminErrIpMapRemove
	}
	_, exitCode := runSetUp([]string{"--game", "age2", "--ip", "127.0.0.2"})
	if exitCode != internal.ErrAdminSetup {
		t.Fatalf("exitCode = %d, want ErrAdminSetup %d", exitCode, internal.ErrAdminSetup)
	}
	entries, err := openTempJournal(t).Undoable("age2")
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	if len(entries) != 1 || entries[0].Kind != journal.KindHosts {
		t.Fatalf("journal after the failed admin step = %v, want one hosts entry", entries)
	}
}

// A step whose journal append fails must not run (nothing is applied without a
// record) and the run ends with that step's own error code.
func TestRunSetUpAppendFailureSkipsStep(t *testing.T) {
	successfulSetupDeps(t)
	forbidCompensation(t)
	backupProfilesFn = func(*commonUserData.Path) userData.Result {
		t.Error("a step whose journal append failed must not run")
		return userData.ResultDone
	}
	metadataRan := false
	metadataBackupFn = func(*commonUserData.Path) userData.Result { metadataRan = true; return userData.ResultDone }
	journalAppendFn = func(j *journal.Journal, entry journal.Entry) error {
		if entry.Kind == journal.KindProfiles {
			return errors.New("disk full")
		}
		return j.Append(entry)
	}
	_, exitCode := runSetUp([]string{"--game", "age2", "--metadata", "--profiles", "--dataPath", "data"})
	if exitCode != internal.ErrProfilesBackup {
		t.Fatalf("exitCode = %d, want ErrProfilesBackup %d", exitCode, internal.ErrProfilesBackup)
	}
	if !metadataRan {
		t.Error("the steps before the failing append must still run")
	}
	entries, err := openTempJournal(t).Undoable("age2")
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	if len(entries) != 1 || entries[0].Kind != journal.KindMetadata {
		t.Fatalf("journal after the failed append = %v, want only the metadata entry", entries)
	}
}

// With the journal unusable nothing runs at all: the first step reports its
// own error code and nothing is compensated.
func TestRunSetUpAppendAlwaysFailingRunsNoStep(t *testing.T) {
	successfulSetupDeps(t)
	forbidCompensation(t)
	metadataBackupFn = func(*commonUserData.Path) userData.Result {
		t.Error("a step whose journal append failed must not run")
		return userData.ResultDone
	}
	journalAppendFn = func(*journal.Journal, journal.Entry) error {
		return errors.New("disk full")
	}
	_, exitCode := runSetUp([]string{"--game", "age2", "--metadata", "--dataPath", "data"})
	if exitCode != internal.ErrMetadataBackup {
		t.Fatalf("exitCode = %d, want ErrMetadataBackup %d", exitCode, internal.ErrMetadataBackup)
	}
	assertNoJournalEntries(t)
}

// A journal that cannot be opened at all must not run any step: nothing is
// applied without a record, and the run ends with the code of the FIRST
// requested step.
func TestRunSetUpJournalOpenFailureRunsNoStep(t *testing.T) {
	successfulSetupDeps(t)
	forbidCompensation(t)
	journalOpenFn = func() (*journal.Journal, error) { return nil, errors.New("cannot open") }
	metadataBackupFn = func(*commonUserData.Path) userData.Result {
		t.Error("a step whose journal cannot be opened must not run")
		return userData.ResultDone
	}
	backupProfilesFn = func(*commonUserData.Path) userData.Result {
		t.Error("a step whose journal cannot be opened must not run")
		return userData.ResultDone
	}
	_, exitCode := runSetUp([]string{"--game", "age2", "--metadata", "--profiles", "--dataPath", "data"})
	if exitCode != internal.ErrMetadataBackup {
		t.Fatalf("exitCode = %d, want the first requested step's code ErrMetadataBackup %d", exitCode, internal.ErrMetadataBackup)
	}
	assertNoJournalEntries(t)
}

// A failed MarkApplied does not abort the run: the step counted as applied
// (its change was made), the entry stays pending — which the revert treats as
// applied — and the run continues with the next step.
func TestRunSetUpMarkAppliedFailureDoesNotAbort(t *testing.T) {
	successfulSetupDeps(t)
	forbidCompensation(t)
	metadataEntry := journal.Entry{Kind: journal.KindMetadata, GameId: "age2", Params: map[string]string{"dataPath": "data"}}
	journalMarkAppliedFn = func(j *journal.Journal, key string) error {
		if key == metadataEntry.Key() {
			return errors.New("disk full")
		}
		return j.MarkApplied(key)
	}
	profilesRan := false
	backupProfilesFn = func(*commonUserData.Path) userData.Result { profilesRan = true; return userData.ResultDone }
	_, exitCode := runSetUp([]string{"--game", "age2", "--metadata", "--profiles", "--dataPath", "data"})
	if exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0: a failed mark must not abort the run", exitCode)
	}
	if !profilesRan {
		t.Error("the run must continue with the next step after a failed mark")
	}
	entries, err := openTempJournal(t).Undoable("age2")
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("journal = %v, want the metadata and profiles entries", entries)
	}
	for _, entry := range entries {
		wantState := journal.StateApplied
		if entry.Kind == journal.KindMetadata {
			wantState = journal.StatePending
		}
		if entry.State != wantState {
			t.Errorf("%s entry state = %s, want %s", entry.Kind, entry.State, wantState)
		}
	}
}

// A signal seen before a step stops the run with common.ErrSignal before that
// step runs and without recording it: pending and applied entries of the steps
// that did run already describe the state of the machine.
func TestRunSetUpSignalBeforeStepSkipsRemainingSteps(t *testing.T) {
	successfulSetupDeps(t)
	forbidCompensation(t)
	ch := make(chan os.Signal, 1)
	ch <- os.Interrupt
	newSignalChanFn = func() chan os.Signal { return ch }
	metadataRan := false
	metadataBackupFn = func(*commonUserData.Path) userData.Result { metadataRan = true; return userData.ResultDone }
	_, exitCode := runSetUp([]string{"--game", "age2", "--metadata", "--dataPath", "data"})
	if exitCode != common.ErrSignal {
		t.Fatalf("exitCode = %d, want ErrSignal %d", exitCode, common.ErrSignal)
	}
	if metadataRan {
		t.Error("a step reached after the signal must not run")
	}
	assertNoJournalEntries(t)
}

// Running the same setup twice with the same values must not duplicate journal
// entries: the second run's pending append and mark land on the same key.
func TestRunSetUpSecondRunDoesNotDuplicateJournalEntries(t *testing.T) {
	successfulSetupDeps(t)
	args := []string{"--game", "age2", "--metadata", "--profiles", "--dataPath", "data"}
	for i := range 2 {
		if _, exitCode := runSetUp(args); exitCode != common.ErrSuccess {
			t.Fatalf("run %d exitCode = %d, want 0", i, exitCode)
		}
	}
	entries, err := openTempJournal(t).Undoable("age2")
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("two identical runs left %d entries: %v", len(entries), entries)
	}
	seen := map[string]bool{}
	for _, entry := range entries {
		key := entry.Key()
		if seen[key] {
			t.Errorf("duplicated journal entry %s", key)
		}
		seen[key] = true
		if entry.State != journal.StateApplied {
			t.Errorf("entry %s = %s, want applied", key, entry.State)
		}
	}
}

// The params of every journaled step are part of the contract the revert relies
// on to rebuild its flags, so they are pinned here exactly.
func TestRunSetUpJournalParamsAndGameId(t *testing.T) {
	successfulSetupDeps(t)
	dir := t.TempDir()
	gamePath := filepath.Join(dir, "game")
	hostsPath := filepath.Join(dir, "hosts.txt")
	certPath := filepath.Join(dir, "cert.pem")
	apiCertPath := filepath.Join(dir, "api-cert.pem")
	sigKeyPath := filepath.Join(dir, "sigkey.der")
	args := []string{
		"--game", "age2",
		"--metadata", "--dataPath", dir,
		"--profiles",
		"--caStoreCert", "dGVzdA==", "--gamePath", gamePath,
		"--ip", "127.0.0.2", "--hostFilePath", hostsPath,
		"--certFilePath", certPath,
		"--apiCertFilePath", apiCertPath,
		"--localCert", "dGVzdA==",
		"--sigKeyFilePath", sigKeyPath, "--sigKeyData", "dGVzdA==",
	}
	if _, exitCode := runSetUp(args); exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0", exitCode)
	}
	entries, err := openTempJournal(t).Undoable("age2")
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	// The run used a custom hosts file, so the mapping is recorded through the
	// hostFile entry alone (the hosts kind would claim a system hosts change
	// this run never made), so exactly these seven entries are expected.
	want := map[journal.Kind]map[string]string{
		journal.KindMetadata:    {"dataPath": dir},
		journal.KindProfiles:    {"dataPath": dir},
		journal.KindGameCACert:  {"gamePath": gamePath},
		journal.KindHostFile:    {"path": hostsPath},
		journal.KindCertFile:    {"path": certPath},
		journal.KindApiCertFile: {"path": apiCertPath},
		journal.KindSigKeyFile:  {"path": sigKeyPath},
	}
	if len(entries) != len(want) {
		t.Fatalf("journal holds %d entries, want %d: %v", len(entries), len(want), entries)
	}
	for _, entry := range entries {
		wantParams, ok := want[entry.Kind]
		if !ok {
			t.Errorf("unexpected journal entry %v", entry)
			continue
		}
		delete(want, entry.Kind)
		if entry.GameId != "age2" {
			t.Errorf("entry %s: game id %q, want age2", entry.Key(), entry.GameId)
		}
		if entry.State != journal.StateApplied {
			t.Errorf("entry %s: state %s, want applied", entry.Key(), entry.State)
		}
		if !maps.Equal(entry.Params, wantParams) {
			t.Errorf("entry %s: params %v, want %v", entry.Key(), entry.Params, wantParams)
		}
	}
	for kind := range want {
		t.Errorf("missing journal entry of kind %s", kind)
	}
}

// A run that only carries local certificate data goes through the admin step
// and must record exactly the localCert entry (success) with empty params.
func TestRunSetUpLocalCertOnlyRecordsLocalCertEntry(t *testing.T) {
	successfulSetupDeps(t)
	if _, exitCode := runSetUp([]string{"--game", "age2", "--localCert", "dGVzdA=="}); exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0", exitCode)
	}
	entries, err := openTempJournal(t).Undoable("age2")
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	if len(entries) != 1 || entries[0].Kind != journal.KindLocalCert {
		t.Fatalf("journal = %v, want exactly one localCert entry", entries)
	}
	if entry := entries[0]; entry.State != journal.StateApplied || len(entry.Params) != 0 {
		t.Errorf("localCert entry = %+v, want applied with empty params", entry)
	}
}

// The user certificate step records its own entry with empty params.
func TestRunSetUpUserCertRecordsUserCertEntry(t *testing.T) {
	if runtime.GOOS == "linux" {
		t.Skip("the user certificate store is not used on Linux")
	}
	successfulSetupDeps(t)
	if _, exitCode := runSetUp([]string{"--game", "age2", "--userCert", "dGVzdA=="}); exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0", exitCode)
	}
	entries, err := openTempJournal(t).Undoable("age2")
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	if len(entries) != 1 || entries[0].Kind != journal.KindUserCert {
		t.Fatalf("journal = %v, want exactly one userCert entry", entries)
	}
	if entry := entries[0]; entry.State != journal.StateApplied || len(entry.Params) != 0 {
		t.Errorf("userCert entry = %+v, want applied with empty params", entry)
	}
}

// ---------------------------------------------------------------------------
// Admin result -> journal entries mapping
// ---------------------------------------------------------------------------

// The mapping from the raw admin exit code to the journal entries is a pure
// function of the code and of what was requested: success records everything
// asked for, a local certificate failure records nothing, an IP mapping failure
// keeps only the certificate, and any other code is recorded conservatively.
func TestAdminResultToKindsTable(t *testing.T) {
	both := []journal.Kind{journal.KindHosts, journal.KindLocalCert}
	tests := []struct {
		name      string
		code      int
		hosts     bool
		localCert bool
		want      []journal.Kind
	}{
		{"success both", common.ErrSuccess, true, true, both},
		{"success hosts only", common.ErrSuccess, true, false, []journal.Kind{journal.KindHosts}},
		{"success localCert only", common.ErrSuccess, false, true, []journal.Kind{journal.KindLocalCert}},
		{"success none", common.ErrSuccess, false, false, nil},
		{"localCertAdd means nothing was applied", adminErrLocalCertAdd, true, true, nil},
		{"localCertAddParse means nothing was applied", adminErrLocalCertAddParse, true, true, nil},
		{"ipMapAdd keeps only the certificate", adminErrIpMapAdd, true, true, []journal.Kind{journal.KindLocalCert}},
		{"ipMapAdd without a certificate requested", adminErrIpMapAdd, true, false, nil},
		{"ipMapAdd without hosts requested", adminErrIpMapAdd, false, true, []journal.Kind{journal.KindLocalCert}},
		{"ipMapAdd with nothing requested", adminErrIpMapAdd, false, false, nil},
		{"unknown code is conservative (both)", adminErrIpMapRemove, true, true, both},
		{"unknown code is conservative (hosts)", adminErrFlushCache, true, false, []journal.Kind{journal.KindHosts}},
		{"unknown code is conservative (localCert)", adminErrFlushCacheCerts, false, true, []journal.Kind{journal.KindLocalCert}},
		{"arbitrary code is conservative", 987654, true, true, both},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := adminResultToKinds(test.code, test.hosts, test.localCert)
			if !slices.Equal(got, test.want) {
				t.Fatalf("adminResultToKinds(%d, %v, %v) = %v, want %v", test.code, test.hosts, test.localCert, got, test.want)
			}
		})
	}
}

// The raw admin exit code is the same whether it came through the config-admin
// agent IPC or through config-admin directly, so both paths must produce the
// same journal entries.
func TestAdminResultToKindsSameForAgentAndDirect(t *testing.T) {
	run := func(t *testing.T, viaAgent bool) []journal.Entry {
		t.Helper()
		successfulSetupDeps(t)
		if viaAgent {
			connectAgentFn = func() error { return nil }
		} else {
			connectAgentFn = func() error { return errors.New("not connected") }
		}
		runSetUpAdminFn = func(string, string, net.IP, bool, []byte, bool, bool, bool) (error, int) {
			// The hosts failed to map; the certificate made it.
			return nil, adminErrIpMapAdd
		}
		if _, exitCode := runSetUp([]string{"--game", "age2", "--ip", "127.0.0.2", "--localCert", "dGVzdA=="}); exitCode != internal.ErrAdminSetup {
			t.Fatalf("exitCode = %d, want ErrAdminSetup %d", exitCode, internal.ErrAdminSetup)
		}
		entries, err := openTempJournal(t).Undoable("age2")
		if err != nil {
			t.Fatalf("journal: %v", err)
		}
		return entries
	}
	var viaAgent, direct []journal.Entry
	t.Run("agent", func(t *testing.T) { viaAgent = run(t, true) })
	t.Run("direct", func(t *testing.T) { direct = run(t, false) })
	for name, entries := range map[string][]journal.Entry{"agent": viaAgent, "direct": direct} {
		if len(entries) != 1 || entries[0].Kind != journal.KindLocalCert {
			t.Fatalf("%s path: journal = %v, want exactly the localCert entry (the hosts failed, the certificate did not)", name, entries)
		}
	}
	if !slices.Equal(entryShapes(viaAgent), entryShapes(direct)) {
		t.Fatalf("agent and direct paths disagree: %v vs %v", viaAgent, direct)
	}
}

// The internal mirror of the admin error codes must stay a mechanical copy of
// launcher-config-admin/internal/errors.go: same names, same order and the same
// base (iota + launcherCommon.ErrLast), or the mapping above silently decodes
// the wrong codes.
func TestAdminMirrorConstantsMatchAdminOrder(t *testing.T) {
	base := int(launcherCommon.ErrLast)
	want := []int{
		base,     // adminErrLocalCertRemove
		base + 1, // adminErrIpMapRemove
		base + 2, // adminErrIpMapRemoveRevert
		base + 3, // adminErrLocalCertAdd
		base + 4, // adminErrLocalCertAddParse
		base + 5, // adminErrIpMapAdd
		base + 6, // adminErrIpMapAddRevert
		base + 7, // adminErrFlushCache
		base + 8, // adminErrFlushCacheDNS
		base + 9, // adminErrFlushCacheCerts
	}
	got := []int{
		adminErrLocalCertRemove,
		adminErrIpMapRemove,
		adminErrIpMapRemoveRevert,
		adminErrLocalCertAdd,
		adminErrLocalCertAddParse,
		adminErrIpMapAdd,
		adminErrIpMapAddRevert,
		adminErrFlushCache,
		adminErrFlushCacheDNS,
		adminErrFlushCacheCerts,
	}
	if !slices.Equal(got, want) {
		t.Fatalf("the adminErr* mirror block drifted from launcher-config-admin/internal/errors.go: %v", got)
	}
}

// ---------------------------------------------------------------------------
// T3: a backup that stops half way conserves its journal entry
// ---------------------------------------------------------------------------
//
// The profiles and metadata backups are NOT internally atomic (they are fail
// fast: what they already moved stays moved), so a failing backup leaves the
// machine half changed and its pending journal entry must be conserved for the
// revert. Only ResultFailed conserves; ResultNothingToDo is not a failure: the
// run goes on and its entry is marked applied, because undoing a no-op is safe
// and there is nothing half changed to describe.

// Criterion (T3.1): a profiles backup that reports ResultFailed conserves the
// pending KindProfiles entry. The seam simulates the partial failure (a profile
// already moved to <id>.bak before the failure), which from cmd's side is
// indistinguishable from any other ResultFailed: cmd conserves the entry either
// way, the conservative direction.
func TestRunSetUpProfilesBackupFailureKeepsPendingEntry(t *testing.T) {
	successfulSetupDeps(t)
	forbidCompensation(t)
	dataDir := t.TempDir()
	dataPath := filepath.Join(dataDir, "data")
	backupProfilesFn = func(*commonUserData.Path) userData.Result {
		// Simulate the half moved profile a fail-fast backup leaves behind.
		if writeErr := os.WriteFile(filepath.Join(dataDir, "player1.bak"), []byte("half moved"), 0o600); writeErr != nil {
			t.Fatalf("seeding the half moved profile: %v", writeErr)
		}
		return userData.ResultFailed
	}
	_, exitCode := runSetUp([]string{"--game", "age2", "--profiles", "--dataPath", dataPath})
	if exitCode != internal.ErrProfilesBackup {
		t.Fatalf("exitCode = %d, want ErrProfilesBackup %d", exitCode, internal.ErrProfilesBackup)
	}
	entries, err := openTempJournal(t).Undoable("age2")
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	// TODAY: the entry is dropped (setUp.go:146-167), so the half moved profile
	// is stranded with no record and the revert never asks for it again.
	if len(entries) != 1 || entries[0].Kind != journal.KindProfiles || entries[0].State != journal.StatePending {
		t.Fatalf("journal after the failed backup = %v, want the pending profiles entry CONSERVED", entries)
	}
}

// Criterion (T3.1, contrary case): ResultNothingToDo is not a failure. The run
// succeeds (a backup with nothing to do is the steady state of a repeated
// setup, not a half changed machine) and its entry is marked applied: undoing
// that no-op through the revert is safe, so there is no reason to keep it
// pending.
func TestRunSetUpProfilesBackupNothingToDoIsNotAFailure(t *testing.T) {
	successfulSetupDeps(t)
	forbidCompensation(t)
	dataPath := filepath.Join(t.TempDir(), "data")
	backupProfilesFn = func(*commonUserData.Path) userData.Result { return userData.ResultNothingToDo }
	_, exitCode := runSetUp([]string{"--game", "age2", "--profiles", "--dataPath", dataPath})
	if exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0: NothingToDo is not a failure", exitCode)
	}
	entries, err := openTempJournal(t).Undoable("age2")
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	if len(entries) != 1 || entries[0].Kind != journal.KindProfiles || entries[0].State != journal.StateApplied {
		t.Fatalf("journal = %v, want the profiles entry marked applied", entries)
	}
}

// Criterion (T3.2): the same conservation for the metadata backup: a
// ResultFailed backup keeps its pending KindMetadata entry.
func TestRunSetUpMetadataBackupFailureKeepsPendingEntry(t *testing.T) {
	successfulSetupDeps(t)
	forbidCompensation(t)
	dataPath := filepath.Join(t.TempDir(), "data")
	metadataBackupFn = func(*commonUserData.Path) userData.Result { return userData.ResultFailed }
	_, exitCode := runSetUp([]string{"--game", "age2", "--metadata", "--dataPath", dataPath})
	if exitCode != internal.ErrMetadataBackup {
		t.Fatalf("exitCode = %d, want ErrMetadataBackup %d", exitCode, internal.ErrMetadataBackup)
	}
	entries, err := openTempJournal(t).Undoable("age2")
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	if len(entries) != 1 || entries[0].Kind != journal.KindMetadata || entries[0].State != journal.StatePending {
		t.Fatalf("journal after the failed backup = %v, want the pending metadata entry CONSERVED", entries)
	}
}

// Criterion (T3.2, contrary case): a metadata backup reporting
// ResultNothingToDo is not a failure either: the run succeeds and the entry is
// marked applied, like the profiles one.
func TestRunSetUpMetadataBackupNothingToDoIsNotAFailure(t *testing.T) {
	successfulSetupDeps(t)
	forbidCompensation(t)
	dataPath := filepath.Join(t.TempDir(), "data")
	metadataBackupFn = func(*commonUserData.Path) userData.Result { return userData.ResultNothingToDo }
	_, exitCode := runSetUp([]string{"--game", "age2", "--metadata", "--dataPath", dataPath})
	if exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0: NothingToDo is not a failure", exitCode)
	}
	entries, err := openTempJournal(t).Undoable("age2")
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	if len(entries) != 1 || entries[0].Kind != journal.KindMetadata || entries[0].State != journal.StateApplied {
		t.Fatalf("journal = %v, want the metadata entry marked applied", entries)
	}
}

// ---------------------------------------------------------------------------
// T3 (setup side): the setup must reject its own working directory as data path
// ---------------------------------------------------------------------------
//
// The real binaries chdir to the directory of their own executables
// (common.ChdirToExe), so a data path equal to the working directory is the
// directory the executables run from: the isolated user data would be created
// next to the binaries ("bin\Games\..."). The revert already rejects it with
// internal.ErrInvalidDataPath; the setup must reject it the same way, BEFORE
// any step runs and without touching the journal.

// dirTreeSnapshot lists every path under root, relative to root and sorted, so
// a test can compare the tree of the data path before and after a run.
func dirTreeSnapshot(t *testing.T, root string) []string {
	t.Helper()
	var paths []string
	walkErr := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		paths = append(paths, rel)
		return nil
	})
	if walkErr != nil {
		t.Fatalf("walking %s: %v", root, walkErr)
	}
	slices.Sort(paths)
	return paths
}

// Criterion (setup guard): `--dataPath` equal to the directory the process runs
// from (the equivalent of the executables' own directory, because the binaries
// chdir to it) is rejected with internal.ErrInvalidDataPath BEFORE any step
// runs: no backup step is called, the journal is left without entries and the
// data path tree is untouched (no "Games" directory, no .bak files).
func TestRunSetUpDataPathAtWorkingDirectoryRejected(t *testing.T) {
	successfulSetupDeps(t)
	forbidCompensation(t)
	dir := t.TempDir()
	t.Chdir(dir)
	statFn = os.Stat
	before := dirTreeSnapshot(t, dir)
	metadataCalled := false
	metadataBackupFn = func(*commonUserData.Path) userData.Result {
		metadataCalled = true
		t.Error("the setup must reject its own working directory as data path before any step runs")
		return userData.ResultFailed
	}
	backupProfilesFn = func(*commonUserData.Path) userData.Result {
		t.Error("the setup must reject its own working directory as data path before any step runs")
		return userData.ResultFailed
	}
	_, exitCode := runSetUp([]string{"--game", "age2", "--metadata", "--dataPath", dir})
	if exitCode != internal.ErrInvalidDataPath {
		t.Fatalf("exitCode = %d, want ErrInvalidDataPath %d", exitCode, internal.ErrInvalidDataPath)
	}
	if metadataCalled {
		t.Error("no step may run with an invalid data path")
	}
	assertNoJournalEntries(t)
	after := dirTreeSnapshot(t, dir)
	if !slices.Equal(before, after) {
		t.Fatalf("the rejected run must not touch the data path: before=%v after=%v", before, after)
	}
}

// Regression: an empty --dataPath is already rejected by the setup with
// internal.ErrInvalidDataPath before any step runs (the stat of the empty path
// fails), and nothing is recorded in the journal.
func TestRunSetUpEmptyDataPathRejected(t *testing.T) {
	successfulSetupDeps(t)
	statFn = os.Stat
	metadataBackupFn = func(*commonUserData.Path) userData.Result {
		t.Error("no step may run with an empty data path")
		return userData.ResultFailed
	}
	_, exitCode := runSetUp([]string{"--game", "age2", "--metadata", "--dataPath", ""})
	if exitCode != internal.ErrInvalidDataPath {
		t.Fatalf("exitCode = %d, want ErrInvalidDataPath %d", exitCode, internal.ErrInvalidDataPath)
	}
	assertNoJournalEntries(t)
}

// Control case: an absolute data path that is NOT the working directory passes
// the validation, the metadata step runs and its entry is recorded as applied.
func TestRunSetUpValidDataPathRunsStep(t *testing.T) {
	successfulSetupDeps(t)
	statFn = os.Stat
	dir := t.TempDir()
	metadataCalled := false
	metadataBackupFn = func(*commonUserData.Path) userData.Result {
		metadataCalled = true
		return userData.ResultDone
	}
	_, exitCode := runSetUp([]string{"--game", "age2", "--metadata", "--dataPath", dir})
	if exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0: a valid absolute data path must not fail the validation", exitCode)
	}
	if !metadataCalled {
		t.Error("the metadata step must run with a valid data path")
	}
	entries, err := openTempJournal(t).Undoable("age2")
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	if len(entries) != 1 || entries[0].Kind != journal.KindMetadata || entries[0].State != journal.StateApplied {
		t.Fatalf("journal = %v, want the metadata entry applied", entries)
	}
}

// ---------------------------------------------------------------------------
// Tarea A: the custom hosts file records NO hosts entry
// ---------------------------------------------------------------------------

// A mapping written into the CUSTOM hosts file (--hostFilePath) must not record
// the KindHosts entry: that entry describes a change applied to the SYSTEM
// hosts file, which this run never touched. Recording it makes the revert
// conserve it forever (nothing ever removes it) and leaves the launcher
// announcing a revert on every start.
func TestRunSetUpCustomHostsFileRecordsNoHostsEntry(t *testing.T) {
	successfulSetupDeps(t)
	hostFilePath := filepath.Join(t.TempDir(), "hosts.txt")
	if _, exitCode := runSetUp([]string{"--game", "age2", "--ip", "127.0.0.2", "--hostFilePath", hostFilePath}); exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0", exitCode)
	}
	entries, err := openTempJournal(t).Undoable("age2")
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("journal holds %d entries, want exactly the hostFile entry: %v", len(entries), entries)
	}
	entry := entries[0]
	if entry.Kind != journal.KindHostFile {
		t.Fatalf("the run recorded %s, want only the hostFile entry", entry.Kind)
	}
	if entry.Params[journal.ParamPath] != hostFilePath {
		t.Errorf("hostFile entry params = %v, want path %s", entry.Params, hostFilePath)
	}
}

// Control case: a run WITHOUT --hostFilePath maps the SYSTEM hosts file and its
// entry must keep being recorded (and reverted) as before.
func TestRunSetUpSystemHostsRecordsHostsEntry(t *testing.T) {
	successfulSetupDeps(t)
	if _, exitCode := runSetUp([]string{"--game", "age2", "--ip", "127.0.0.2"}); exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0", exitCode)
	}
	entries, err := openTempJournal(t).Undoable("age2")
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	found := false
	for _, entry := range entries {
		if entry.Kind == journal.KindHosts {
			found = true
		}
	}
	if !found {
		t.Fatalf("journal = %v, want a hosts entry recorded by the admin step", entries)
	}
}
