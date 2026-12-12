package launcher_common

import (
	"errors"
	"io"
	"os"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/luskaner/ageServer/common/executor/exec"
	"github.com/luskaner/ageServer/launcher-common/journal"
)

// TestConfigRevert_JournalEntriesRunOnceAndAreRemoved: entries of one game are
// reverted with the flags derived from them and removed on success.
func TestConfigRevert_JournalEntriesRunOnceAndAreRemoved(t *testing.T) {
	tempRevertStore(t)
	path := tempJournalPath(t)
	appendJournalEntries(t, path,
		journal.Entry{Kind: journal.KindHosts, GameId: "age2", State: journal.StateApplied},
		journal.Entry{Kind: journal.KindMetadata, GameId: "age2", Params: map[string]string{"dataPath": "/tmp/data"}, State: journal.StateApplied},
	)

	run, callsFn := recordingRun(nil)
	r := testReverter(t, deps{journalOpen: journalOpenAt(path)})
	ok := r.ConfigRevert("", "", false, nil, nil, run)
	if !ok {
		t.Error("expected success when every game reverts")
	}
	calls := callsFn()
	if len(calls) != 1 {
		t.Fatalf("expected exactly one revert run for game age2, got %d: %v", len(calls), calls)
	}
	for _, want := range []string{"--ip", "--metadata", "--dataPath=/tmp/data", "--game=age2"} {
		if !slices.Contains(calls[0], want) {
			t.Errorf("derived flags should contain %q, got %v", want, calls[0])
		}
	}
	if entries := journalEntryCount(t, path); entries != 0 {
		t.Errorf("the entries of the reverted game should be removed, %d remain", entries)
	}
	if stored := storeFlags(t); len(stored) != 0 {
		t.Errorf("an empty legacy store must stay empty, has %v", stored)
	}
}

// TestConfigRevert_OnlyTheFailedGameKeepsItsEntries: games are reverted one by
// one; a failed game conserves its entries and fails the whole call, a
// successful one still loses its.
func TestConfigRevert_OnlyTheFailedGameKeepsItsEntries(t *testing.T) {
	tempRevertStore(t)
	path := tempJournalPath(t)
	appendJournalEntries(t, path,
		journal.Entry{Kind: journal.KindHosts, GameId: "age2", State: journal.StateApplied},
		journal.Entry{Kind: journal.KindHosts, GameId: "age3", State: journal.StateApplied},
	)

	run, callsFn := recordingRun(func(flags []string) *exec.Result {
		if gameFlagValue(flags) == "age2" {
			return &exec.Result{}
		}
		return &exec.Result{Err: os.ErrPermission, ExitCode: 1}
	})
	r := testReverter(t, deps{journalOpen: journalOpenAt(path)})
	ok := r.ConfigRevert("", "", false, nil, nil, run)
	if ok {
		t.Error("expected failure while game age3 fails to revert")
	}
	if calls := callsFn(); len(calls) != 2 {
		t.Fatalf("expected one revert per game with entries, got %d: %v", len(calls), calls)
	}
	entries := journalUndoableEntries(t, path)
	if len(entries) != 1 || entries[0].GameId != "age3" {
		t.Errorf("game age2 entries should be gone and age3 kept, got %v", entries)
	}
}

// TestConfigRevert_ElevationIsCheckedPerGame: with headless and no rights, a
// game whose entries only name custom files does not need elevation and still
// reverts, while a game with system hosts mappings is skipped and conserved.
func TestConfigRevert_ElevationIsCheckedPerGame(t *testing.T) {
	tempRevertStore(t)
	path := tempJournalPath(t)
	appendJournalEntries(t, path,
		journal.Entry{Kind: journal.KindHostFile, GameId: "age2", Params: map[string]string{"path": "/tmp/hosts"}, State: journal.StateApplied},
		journal.Entry{Kind: journal.KindHosts, GameId: "age3", State: journal.StateApplied},
	)

	run, callsFn := recordingRun(nil)
	r := testReverter(t, deps{journalOpen: journalOpenAt(path), isAdmin: func() bool { return false }, agentRunning: func(bool) bool { return false }})
	ok := r.ConfigRevert("", "", true, nil, nil, run)
	if ok {
		t.Error("the game that needs elevation was skipped, so the call cannot succeed")
	}
	calls := callsFn()
	if len(calls) != 1 {
		t.Fatalf("only the game that needs no elevation should run, got %d: %v", len(calls), calls)
	}
	for _, want := range []string{"--game=age2", "--hostFilePath=/tmp/hosts"} {
		if !slices.Contains(calls[0], want) {
			t.Errorf("expected %q in the run of the game without elevation, got %v", want, calls[0])
		}
	}
	entries := journalUndoableEntries(t, path)
	if len(entries) != 1 || entries[0].GameId != "age3" {
		t.Errorf("the skipped game conserves its entries, got %v", entries)
	}
}

// TestConfigRevert_HeadlessSkipsTheGameAndKeepsItsEntries: headless with no
// admin rights skips the game that needs elevation and conserves its entries.
func TestConfigRevert_HeadlessSkipsTheGameAndKeepsItsEntries(t *testing.T) {
	tempRevertStore(t)
	path := tempJournalPath(t)
	appendJournalEntries(t, path,
		journal.Entry{Kind: journal.KindLocalCert, GameId: "age2", State: journal.StateApplied},
	)

	called := false
	run := func(flags []string, bin bool, out io.Writer, fn func(*exec.Options)) *exec.Result {
		called = true
		return &exec.Result{}
	}
	r := testReverter(t, deps{journalOpen: journalOpenAt(path), isAdmin: func() bool { return false }, agentRunning: func(bool) bool { return false }})
	ok := r.ConfigRevert("age2", "", true, nil, nil, run)
	if ok {
		t.Error("headless with elevation required should return false (skipped)")
	}
	if called {
		t.Error("the run must not be called when the game is skipped")
	}
	if entries := journalEntryCount(t, path); entries != 1 {
		t.Errorf("the skipped game conserves its entries, %d remain", entries)
	}
}

// TestConfigRevert_NonEmptyGameIdOnlyRevertsThatGame: with a game id, only the
// entries of that game are grouped and reverted.
func TestConfigRevert_NonEmptyGameIdOnlyRevertsThatGame(t *testing.T) {
	tempRevertStore(t)
	path := tempJournalPath(t)
	appendJournalEntries(t, path,
		journal.Entry{Kind: journal.KindHosts, GameId: "age2", State: journal.StateApplied},
		journal.Entry{Kind: journal.KindHosts, GameId: "age3", State: journal.StateApplied},
	)

	run, callsFn := recordingRun(nil)
	r := testReverter(t, deps{journalOpen: journalOpenAt(path)})
	ok := r.ConfigRevert("age2", "", false, nil, nil, run)
	if !ok {
		t.Error("expected success for the requested game")
	}
	calls := callsFn()
	if len(calls) != 1 {
		t.Fatalf("expected one revert for the requested game, got %d: %v", len(calls), calls)
	}
	if gameFlagValue(calls[0]) != "age2" {
		t.Errorf("expected the revert of age2, got %v", calls[0])
	}
	if entries := journalEntryCount(t, path); entries != 1 {
		t.Errorf("the other game's entries must be conserved, %d remain", entries)
	}
}

// TestConfigRevert_SameKindWithSeveralPathsStillCleansUp: leftovers of older
// sessions can hold several entries of one kind with different paths; the run
// gets one flag value (the last one wins, the semantics of today) and a
// successful run removes every entry of the kind.
func TestConfigRevert_SameKindWithSeveralPathsStillCleansUp(t *testing.T) {
	tempRevertStore(t)
	path := tempJournalPath(t)
	appendJournalEntries(t, path,
		journal.Entry{Kind: journal.KindCertFile, GameId: "age2", Params: map[string]string{"path": "/tmp/one.pem"}, State: journal.StateApplied},
		journal.Entry{Kind: journal.KindCertFile, GameId: "age2", Params: map[string]string{"path": "/tmp/two.pem"}, State: journal.StateApplied},
	)

	run, callsFn := recordingRun(nil)
	r := testReverter(t, deps{journalOpen: journalOpenAt(path)})
	ok := r.ConfigRevert("", "", false, nil, nil, run)
	if !ok {
		t.Error("expected success")
	}
	if calls := callsFn(); len(calls) != 1 {
		t.Fatalf("expected one revert for the game, got %d: %v", len(calls), calls)
	}
	if entries := journalEntryCount(t, path); entries != 0 {
		t.Errorf("a successful run removes every entry of the kind, %d remain", entries)
	}
}

// TestConfigRevert_JournalKindsDeriveTheRevertFlags pins the inverse table of
// the Tarea 6: each journal kind maps to the revert flag that undoes it, and the
// params of the entry become the flag values.
func TestConfigRevert_JournalKindsDeriveTheRevertFlags(t *testing.T) {
	tests := []struct {
		name      string
		entry     journal.Entry
		wantFlags []string
	}{
		{
			name:      "hosts",
			entry:     journal.Entry{Kind: journal.KindHosts, GameId: "age2"},
			wantFlags: []string{"--ip"},
		},
		{
			name:      "localCert",
			entry:     journal.Entry{Kind: journal.KindLocalCert, GameId: "age2"},
			wantFlags: []string{"--localCert"},
		},
		{
			name:      "userCert",
			entry:     journal.Entry{Kind: journal.KindUserCert, GameId: "age2"},
			wantFlags: []string{"--userCert"},
		},
		{
			name:      "metadata",
			entry:     journal.Entry{Kind: journal.KindMetadata, GameId: "age2", Params: map[string]string{"dataPath": "/tmp/data"}},
			wantFlags: []string{"--metadata", "--dataPath=/tmp/data"},
		},
		{
			name:      "profiles",
			entry:     journal.Entry{Kind: journal.KindProfiles, GameId: "age2", Params: map[string]string{"dataPath": "/tmp/data"}},
			wantFlags: []string{"--profiles", "--dataPath=/tmp/data"},
		},
		{
			name:      "gameCACert",
			entry:     journal.Entry{Kind: journal.KindGameCACert, GameId: "age2", Params: map[string]string{"gamePath": "/tmp/game"}},
			wantFlags: []string{"--caStoreCert", "--gamePath=/tmp/game"},
		},
		{
			name:      "hostFile",
			entry:     journal.Entry{Kind: journal.KindHostFile, GameId: "age2", Params: map[string]string{"path": "/tmp/hosts"}},
			wantFlags: []string{"--hostFilePath=/tmp/hosts"},
		},
		{
			name:      "certFile",
			entry:     journal.Entry{Kind: journal.KindCertFile, GameId: "age2", Params: map[string]string{"path": "/tmp/cert.pem"}},
			wantFlags: []string{"--certFilePath=/tmp/cert.pem"},
		},
		{
			name:      "apiCertFile",
			entry:     journal.Entry{Kind: journal.KindApiCertFile, GameId: "age2", Params: map[string]string{"path": "/tmp/api.pem"}},
			wantFlags: []string{"--apiCertFilePath=/tmp/api.pem"},
		},
		{
			name:      "sigKeyFile",
			entry:     journal.Entry{Kind: journal.KindSigKeyFile, GameId: "age2", Params: map[string]string{"path": "/tmp/sig.der"}},
			wantFlags: []string{"--sigKeyFilePath=/tmp/sig.der"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tempRevertStore(t)
			path := tempJournalPath(t)
			appendJournalEntries(t, path, tt.entry)

			run, callsFn := recordingRun(nil)
			r := testReverter(t, deps{journalOpen: journalOpenAt(path)})
			ok := r.ConfigRevert("", "", false, nil, nil, run)
			if !ok {
				t.Fatal("expected success")
			}
			calls := callsFn()
			if len(calls) != 1 {
				t.Fatalf("expected one revert run, got %d: %v", len(calls), calls)
			}
			if gameFlagValue(calls[0]) != "age2" {
				t.Errorf("the run must always carry --game=<id>, got %v", calls[0])
			}
			for _, want := range tt.wantFlags {
				if runtime.GOOS == "linux" && want == "--userCert" {
					// The userCert flag does not exist on Linux, so the
					// derivation must not emit it there.
					if slices.Contains(calls[0], want) {
						t.Errorf("Linux must not emit --userCert, got %v", calls[0])
					}
					continue
				}
				if !slices.Contains(calls[0], want) {
					t.Errorf("derived flags should contain %q, got %v", want, calls[0])
				}
			}
			if entries := journalEntryCount(t, path); entries != 0 {
				t.Errorf("a successful run removes the entry, %d remain", entries)
			}
		})
	}
}

// TestConfigRevert_UsesTheInjectedJournalSeams: the journal is reached only
// through the deps seams, so a test can fake it without touching any file.
func TestConfigRevert_UsesTheInjectedJournalSeams(t *testing.T) {
	tempRevertStore(t)
	opened := 0
	removed := false
	var removedGame string
	var removedKinds []journal.Kind

	r := newReverter(deps{
		journalOpen: func() (*journal.Journal, error) {
			opened++
			return journal.OpenAt(tempJournalPath(t))
		},
		journalUndoable: func(j *journal.Journal, gameId string) ([]journal.Entry, error) {
			return []journal.Entry{{Kind: journal.KindHosts, GameId: "age2", State: journal.StateApplied, UpdatedAt: time.Now()}}, nil
		},
		journalRemove: func(j *journal.Journal, gameId string, kinds ...journal.Kind) error {
			removed = true
			removedGame = gameId
			removedKinds = append(removedKinds, kinds...)
			return nil
		},
	})
	called := 0
	run := func(flags []string, bin bool, out io.Writer, fn func(*exec.Options)) *exec.Result {
		called++
		return &exec.Result{}
	}
	ok := r.ConfigRevert("", "", false, nil, nil, run)
	if !ok {
		t.Error("expected success")
	}
	if called != 1 {
		t.Errorf("expected one revert run, got %d", called)
	}
	if opened == 0 {
		t.Error("ConfigRevert must open the journal through the injected seam")
	}
	if !removed {
		t.Error("ConfigRevert must remove the reverted entries through the injected seam")
	}
	if removedGame != "age2" {
		t.Errorf("Remove should be called for game age2, got %q", removedGame)
	}
	if !slices.Contains(removedKinds, journal.KindHosts) {
		t.Errorf("Remove should be called with the kinds of the game's entries, got %v", removedKinds)
	}
}

// TestConfigRevert_EntriesAsConfigExeWritesThemKeepTheirValues pins the param
// keys against the only writer of the journal, config.exe
// (launcher-config/internal/cmd/setUp.go, Tarea 5). The entries below are built
// exactly like setUp.go writes them, and the keys it uses are:
//
//	metadata, profiles                              -> "dataPath"
//	gameCACert                                      -> "gamePath"
//	hostFile, certFile, apiCertFile, sigKeyFile     -> "path"
//
// A future key drift between setUp.go and the inverse table must break here,
// not silently drop the flag that undoes a change.
func TestConfigRevert_EntriesAsConfigExeWritesThemKeepTheirValues(t *testing.T) {
	tempRevertStore(t)
	// The entries below (hosts + custom hostFile) make undoneKinds consult
	// UndoableWithoutElevation, whose default reads the REAL system hosts file
	// of the machine (SystemHostsHoldsGameDomains -> hosts.Path). The check is
	// pointed at an empty temporary file (no domains of any game), the outcome
	// the test already assumes: the hosts record is dropped as "nothing to
	// undo", deterministically on any machine. Restored by t.Cleanup.
	tempSystemHostsFile(t, "")
	path := tempJournalPath(t)
	// Literal copies of the step entries of setUp.go (which fill GameId and
	// State themselves before appending).
	appendJournalEntries(t, path,
		journal.Entry{Kind: journal.KindHosts, GameId: "age2", State: journal.StatePending},
		journal.Entry{Kind: journal.KindMetadata, GameId: "age2", Params: map[string]string{"dataPath": "/tmp/data"}, State: journal.StatePending},
		journal.Entry{Kind: journal.KindProfiles, GameId: "age2", Params: map[string]string{"dataPath": "/tmp/data"}, State: journal.StatePending},
		journal.Entry{Kind: journal.KindGameCACert, GameId: "age2", Params: map[string]string{"gamePath": "/tmp/game"}, State: journal.StatePending},
		journal.Entry{Kind: journal.KindHostFile, GameId: "age2", Params: map[string]string{"path": "/tmp/hosts"}, State: journal.StatePending},
		journal.Entry{Kind: journal.KindCertFile, GameId: "age2", Params: map[string]string{"path": "/tmp/cert.pem"}, State: journal.StatePending},
		journal.Entry{Kind: journal.KindApiCertFile, GameId: "age2", Params: map[string]string{"path": "/tmp/api.pem"}, State: journal.StatePending},
		journal.Entry{Kind: journal.KindSigKeyFile, GameId: "age2", Params: map[string]string{"path": "/tmp/sig.der"}, State: journal.StatePending},
	)

	run, callsFn := recordingRun(nil)
	r := testReverter(t, deps{journalOpen: journalOpenAt(path)})
	ok := r.ConfigRevert("", "", false, nil, nil, run)
	if !ok {
		t.Fatal("expected success")
	}
	calls := callsFn()
	if len(calls) != 1 {
		t.Fatalf("expected one revert run for game age2, got %d: %v", len(calls), calls)
	}
	for _, want := range []string{
		"--ip",
		"--metadata", "--dataPath=/tmp/data",
		"--profiles",
		"--caStoreCert", "--gamePath=/tmp/game",
		"--hostFilePath=/tmp/hosts",
		"--certFilePath=/tmp/cert.pem",
		"--apiCertFilePath=/tmp/api.pem",
		"--sigKeyFilePath=/tmp/sig.der",
		"--game=age2",
	} {
		if !slices.Contains(calls[0], want) {
			t.Errorf("the flags derived from config.exe's entries should contain %q, got %v", want, calls[0])
		}
	}
	// The revert undoes every recorded change, including the inherited hosts
	// entry (the elevated admin gate passes here): the custom hosts file run
	// leaves nothing behind, so the journal is empty.
	entries := journalUndoableEntries(t, path)
	if len(entries) != 0 {
		t.Errorf("nothing should survive the revert of the custom hosts file run, got %v", entries)
	}
}

// TestConfigRevert_FileEntryWithoutPathKeepsItsEntry: a file kind whose "path"
// param cannot be derived (an empty value) is NOT deleted from the journal even
// when the run succeeds, because the revert was never asked to delete a file and
// dropping the record would leave an untracked file behind.
func TestConfigRevert_FileEntryWithoutPathKeepsItsEntry(t *testing.T) {
	tempRevertStore(t)
	path := tempJournalPath(t)
	appendJournalEntries(t, path,
		journal.Entry{Kind: journal.KindCertFile, GameId: "age2", State: journal.StateApplied},
	)

	run, callsFn := recordingRun(nil)
	r := testReverter(t, deps{journalOpen: journalOpenAt(path)})
	ok := r.ConfigRevert("", "", false, nil, nil, run)
	if !ok {
		t.Error("a file entry without a path must not turn the revert into a failure")
	}
	if calls := callsFn(); len(calls) != 1 {
		t.Fatalf("expected one revert run, got %d: %v", len(calls), calls)
	}
	if entries := journalEntryCount(t, path); entries != 1 {
		t.Errorf("the file entry without a path stays recorded, %d remain", entries)
	}
}

// TestConfigRevert_RemoveFailureKeepsSuccess: a journal that cannot forget an
// undone change only logs; the change IS undone and the next revert retries an
// idempotent no-op, so the result stays a success.
func TestConfigRevert_RemoveFailureKeepsSuccess(t *testing.T) {
	tempRevertStore(t)
	path := tempJournalPath(t)
	appendJournalEntries(t, path,
		journal.Entry{Kind: journal.KindHosts, GameId: "age2", State: journal.StateApplied},
	)

	removeErr := errors.New("disk on fire")
	removeAttempts := 0
	r := newReverter(deps{
		journalOpen: journalOpenAt(path),
		journalUndoable: func(j *journal.Journal, gameId string) ([]journal.Entry, error) {
			return journalUndoableEntries(t, path), nil
		},
		journalRemove: func(j *journal.Journal, gameId string, kinds ...journal.Kind) error {
			removeAttempts++
			return removeErr
		},
	})
	run, callsFn := recordingRun(nil)
	ok := r.ConfigRevert("", "", false, nil, nil, run)
	if !ok {
		t.Error("a failed journal removal must not fail an already undone revert")
	}
	if calls := callsFn(); len(calls) != 1 {
		t.Fatalf("expected one revert run, got %d: %v", len(calls), calls)
	}
	if removeAttempts == 0 {
		t.Error("the removal must be attempted after the successful run")
	}
	if entries := journalEntryCount(t, path); entries != 1 {
		t.Errorf("the entry stays so the next revert retries it, %d remain", entries)
	}
}

// TestConfigRevert_HeadlessLocalCertElevationIsPerGame: the elevation gate of a
// local certificate also reads the game's own entries. A game whose certificate
// file was custom does not need elevation and still reverts; the game whose
// certificate lives in the machine's store does, and is skipped.
func TestConfigRevert_HeadlessLocalCertElevationIsPerGame(t *testing.T) {
	tempRevertStore(t)
	path := tempJournalPath(t)
	appendJournalEntries(t, path,
		journal.Entry{Kind: journal.KindLocalCert, GameId: "age2", State: journal.StateApplied},
		journal.Entry{Kind: journal.KindCertFile, GameId: "age2", Params: map[string]string{"path": "/tmp/cert.pem"}, State: journal.StateApplied},
		journal.Entry{Kind: journal.KindLocalCert, GameId: "age3", State: journal.StateApplied},
	)

	run, callsFn := recordingRun(nil)
	r := testReverter(t, deps{journalOpen: journalOpenAt(path), isAdmin: func() bool { return false }, agentRunning: func(bool) bool { return false }})
	ok := r.ConfigRevert("", "", true, nil, nil, run)
	if ok {
		t.Error("the game that needs elevation was skipped, so the call cannot succeed")
	}
	calls := callsFn()
	if len(calls) != 1 {
		t.Fatalf("only the game without elevation should run, got %d: %v", len(calls), calls)
	}
	if gameFlagValue(calls[0]) != "age2" {
		t.Errorf("expected the revert of age2, got %v", calls[0])
	}
	for _, want := range []string{"--localCert", "--certFilePath=/tmp/cert.pem"} {
		if !slices.Contains(calls[0], want) {
			t.Errorf("expected %q in the run of age2, got %v", want, calls[0])
		}
	}
	// age3 was skipped, so it keeps its entry. age2 ran and its custom
	// certificate file is gone, but its localCert record stays: with a custom
	// certificate file the mirrored admin step of the revert conserves it.
	entries := journalUndoableEntries(t, path)
	var gotKinds = map[string][]journal.Kind{}
	for _, entry := range entries {
		gotKinds[entry.GameId] = append(gotKinds[entry.GameId], entry.Kind)
	}
	if got := gotKinds["age3"]; len(got) != 1 || got[0] != journal.KindLocalCert {
		t.Errorf("the skipped game conserves its entries, got %v", gotKinds)
	}
	if got := gotKinds["age2"]; len(got) != 1 || got[0] != journal.KindLocalCert {
		t.Errorf("a custom certificate file keeps the localCert record of age2, got %v", gotKinds)
	}
}

// A custom hosts file run must not leave the journal dirty: after the revert
// of what such a run records there is nothing left to undo, so the launcher
// stops announcing a revert on every start. The ghost hosts entry an older
// journal carries goes away with it.
func TestConfigRevert_CustomHostsFileSetupLeavesNothingBehind(t *testing.T) {
	tempRevertStore(t)
	// Same reach as in TestConfigRevert_EntriesAsConfigExeWritesThemKeepTheirValues:
	// hosts + custom hostFile make undoneKinds consult UndoableWithoutElevation,
	// which reads the machine's REAL hosts file by default. An empty temporary
	// file (no domains) is the outcome the test assumes: the inherited hosts
	// record is dropped. Restored by t.Cleanup.
	tempSystemHostsFile(t, "")
	path := tempJournalPath(t)
	appendJournalEntries(t, path,
		journal.Entry{Kind: journal.KindHosts, GameId: "age2", State: journal.StateApplied},
		journal.Entry{Kind: journal.KindHostFile, GameId: "age2", Params: map[string]string{"path": "/tmp/hosts"}, State: journal.StateApplied},
	)

	run, _ := recordingRun(nil)
	r := testReverter(t, deps{journalOpen: journalOpenAt(path)})
	r.ConfigRevert("", "", false, nil, nil, run)

	if entries := journalUndoableEntries(t, path); len(entries) != 0 {
		t.Errorf("the journal must be empty after the revert of a custom hosts file run, got %v", entries)
	}
}

// The conservation of a real mapping is not dropped either: an inherited hosts
// entry a run cannot undo stays recorded, so nothing claims the machine is
// clean while it is not.
func TestConfigRevert_InheritedHostsEntryIsNotLostWhenTheRunCannotUndoIt(t *testing.T) {
	tempRevertStore(t)
	path := tempJournalPath(t)
	appendJournalEntries(t, path,
		journal.Entry{Kind: journal.KindHosts, GameId: "age2", State: journal.StateApplied},
	)

	// A revert whose run fails (here: the elevated removal never happened)
	// must keep the entry for the next attempt.
	run, callsFn := recordingRun(func([]string) *exec.Result {
		return &exec.Result{Err: errors.New("elevation refused"), ExitCode: 1}
	})
	r := testReverter(t, deps{journalOpen: journalOpenAt(path)})
	ok := r.ConfigRevert("", "", false, nil, nil, run)
	if ok {
		t.Error("a failed hosts removal must not report the revert as done")
	}
	if calls := len(callsFn()); calls != 1 {
		t.Errorf("expected one revert run, got %d", calls)
	}
	if entries := journalUndoableEntries(t, path); len(entries) != 1 || entries[0].Kind != journal.KindHosts {
		t.Errorf("the hosts entry must be conserved, got %v", entries)
	}
}
