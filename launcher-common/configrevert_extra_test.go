package launcher_common

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/luskaner/ageServer/common/executor/exec"
	"github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/launcher-common/journal"
)

func tempRevertStore(t *testing.T) {
	t.Helper()
	orig := RevertConfigStore
	tmp := NewArgsStore(filepath.Join(t.TempDir(), "revert.txt"))
	RevertConfigStore = tmp
	t.Cleanup(func() { RevertConfigStore = orig })
}

// tempJournalPath returns the path of a not-yet-created journal in a temporary
// directory. Tests never touch the user's real journal path: they hand the
// journalOpen seam a journal from here.
func tempJournalPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "journal.json")
}

// journalOpenAt returns a deps.journalOpen that opens the journal at path.
func journalOpenAt(path string) func() (*journal.Journal, error) {
	return func() (*journal.Journal, error) { return journal.OpenAt(path) }
}

// appendJournalEntries stores entries in the journal at path.
func appendJournalEntries(t *testing.T, path string, entries ...journal.Entry) {
	t.Helper()
	j, err := journal.OpenAt(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if err = j.Append(entry); err != nil {
			t.Fatal(err)
		}
	}
}

// journalUndoableEntries returns the undoable entries of the journal at path.
func journalUndoableEntries(t *testing.T, path string) []journal.Entry {
	t.Helper()
	j, err := journal.OpenAt(path)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := j.Undoable("")
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

// journalEntryCount returns how many undoable entries the journal at path holds.
func journalEntryCount(t *testing.T, path string) int {
	t.Helper()
	return len(journalUndoableEntries(t, path))
}

// testReverter builds a Reverter with safe defaults: admin granted, no agent
// running and an empty journal in a temporary directory. Tests override the deps
// they care about.
func testReverter(t *testing.T, d deps) *Reverter {
	t.Helper()
	if d.journalOpen == nil {
		d.journalOpen = journalOpenAt(tempJournalPath(t))
	}
	if d.isAdmin == nil {
		d.isAdmin = func() bool { return true }
	}
	if d.agentRunning == nil {
		d.agentRunning = func(bool) bool { return false }
	}
	return newReverter(d)
}

// recordingRun returns a runRevertFn stub that records every call and answers
// with the result resultFor computes from the flags. A nil resultFor answers
// success for every call.
func recordingRun(resultFor func(flags []string) *exec.Result) (runFn func(flags []string, bin bool, out io.Writer, fn func(*exec.Options)) *exec.Result, callsFn func() [][]string) {
	var calls [][]string
	runFn = func(flags []string, bin bool, out io.Writer, fn func(*exec.Options)) *exec.Result {
		calls = append(calls, flags)
		if resultFor == nil {
			return &exec.Result{}
		}
		return resultFor(flags)
	}
	callsFn = func() [][]string { return calls }
	return runFn, callsFn
}

// gameFlagValue returns the --game value of a run ("" when the flags carry
// none).
func gameFlagValue(flags []string) string {
	for _, flag := range flags {
		if rest, ok := strings.CutPrefix(flag, "--game="); ok {
			return rest
		}
	}
	return ""
}

// legacyFlags returns the flags a pre-journal RunSetUp would have stored for
// game age2 (the store keeps whole flag words).
func legacyFlags(t *testing.T) []string {
	t.Helper()
	opts := NewConfigRevertFlagOptions()
	opts.IPs = true
	opts.HostFilePath = "/tmp/hosts"
	opts.GameId = "age2"
	return opts.Flags()
}

func storeLegacyFlags(t *testing.T, flags ...string) {
	t.Helper()
	if err := RevertConfigStore.Store(flags); err != nil {
		t.Fatal(err)
	}
}

func storeFlags(t *testing.T) []string {
	t.Helper()
	err, stored := RevertConfigStore.Load()
	if err != nil {
		t.Fatal(err)
	}
	return stored
}

// TestConfigRevert_EmptyJournalAndStoreRunsNothing: with no journal entries and
// no legacy store there is nothing to revert, so nothing runs.
func TestConfigRevert_EmptyJournalAndStoreRunsNothing(t *testing.T) {
	tempRevertStore(t)
	called := false
	mock := func(flags []string, bin bool, out io.Writer, fn func(*exec.Options)) *exec.Result {
		called = true
		return &exec.Result{}
	}
	r := testReverter(t, deps{})
	ok := r.ConfigRevert("age2", "", false, nil, nil, mock)
	if !ok {
		t.Error("ConfigRevert with empty journal and empty store should return success true")
	}
	if called {
		t.Error("runRevert should not be called when there is nothing to revert")
	}
}

// TestConfigRevert_LegacySuccessDeletesStore: a legacy store whose flags are the
// only state is reverted with them and then deleted.
func TestConfigRevert_LegacySuccessDeletesStore(t *testing.T) {
	tempRevertStore(t)
	storeLegacyFlags(t, legacyFlags(t)...)

	var calls [][]string
	mock := func(f []string, bin bool, out io.Writer, fn func(*exec.Options)) *exec.Result {
		calls = append(calls, f)
		return &exec.Result{}
	}
	r := testReverter(t, deps{})
	ok := r.ConfigRevert("age2", "", false, nil, nil, mock)
	if !ok {
		t.Error("expected success true when mock succeeds")
	}
	if len(calls) != 1 {
		t.Fatalf("expected exactly one legacy revert, got %d: %v", len(calls), calls)
	}
	for _, want := range []string{"--ip", "--hostFilePath=/tmp/hosts", "--game=age2"} {
		if !slices.Contains(calls[0], want) {
			t.Errorf("legacy revert should use the stored flags, missing %q in %v", want, calls[0])
		}
	}
	if stored := storeFlags(t); len(stored) != 0 {
		t.Fatalf("store should be deleted after success, still has %v", stored)
	}
}

// TestConfigRevert_LegacyFailureKeepsStore: a legacy revert that fails keeps its
// flags so the next run retries them.
func TestConfigRevert_LegacyFailureKeepsStore(t *testing.T) {
	tempRevertStore(t)
	storeLegacyFlags(t, legacyFlags(t)...)

	mock := func(f []string, bin bool, out io.Writer, fn func(*exec.Options)) *exec.Result {
		return &exec.Result{Err: os.ErrPermission, ExitCode: 1}
	}
	r := testReverter(t, deps{})
	ok := r.ConfigRevert("age2", "", false, nil, nil, mock)
	if ok {
		t.Error("expected success false when revert fails")
	}
	if stored := storeFlags(t); len(stored) == 0 {
		t.Error("store should be kept after failure")
	}
}

// TestConfigRevert_CorruptJournalFallsBackToAllGames: a journal that cannot be
// read falls back to reverting everything once per supported game, like the
// illegible store always did.
func TestConfigRevert_CorruptJournalFallsBackToAllGames(t *testing.T) {
	tempRevertStore(t)
	corruptPath := filepath.Join(t.TempDir(), "journal.json")
	if err := os.WriteFile(corruptPath, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}

	var calls [][]string
	mock := func(f []string, bin bool, out io.Writer, fn func(*exec.Options)) *exec.Result {
		calls = append(calls, f)
		return &exec.Result{}
	}
	r := testReverter(t, deps{journalOpen: journalOpenAt(corruptPath)})
	ok := r.ConfigRevert("", "/tmp/logs", false, nil, nil, mock)
	if !ok {
		t.Error("expected success")
	}
	wantCalls := len(game.SupportedGames.ToSlice())
	if len(calls) != wantCalls {
		t.Fatalf("expected %d calls for all games fallback, got %d: %v", wantCalls, len(calls), calls)
	}
	revertedGames := make([]string, 0, len(calls))
	for _, f := range calls {
		if !slices.Contains(f, "--all") {
			t.Errorf("fallback flags should contain --all, got %v", f)
		}
		revertedGames = append(revertedGames, gameFlagValue(f))
	}
	slices.Sort(revertedGames)
	wantGames := game.SupportedGames.ToSlice()
	slices.Sort(wantGames)
	if !slices.Equal(revertedGames, wantGames) {
		t.Errorf("fallback should revert every supported game once, got %v", revertedGames)
	}
}

// TestConfigRevert_StoreThatDoesNotParseFallsBackToAllGames: a legacy store that
// loads but cannot be parsed keeps today's fallback, one --all per supported
// game, and does not touch the journal.
func TestConfigRevert_StoreThatDoesNotParseFallsBackToAllGames(t *testing.T) {
	tempRevertStore(t)
	storeLegacyFlags(t, "--invalid-flag-xyz")
	path := tempJournalPath(t)
	appendJournalEntries(t, path,
		journal.Entry{Kind: journal.KindHosts, GameId: "age2", State: journal.StateApplied},
	)

	var calls [][]string
	mock := func(f []string, bin bool, out io.Writer, fn func(*exec.Options)) *exec.Result {
		calls = append(calls, f)
		return &exec.Result{}
	}
	r := testReverter(t, deps{journalOpen: journalOpenAt(path)})
	ok := r.ConfigRevert("", "/tmp/logs", false, nil, nil, mock)
	if !ok {
		t.Error("expected success")
	}
	wantCalls := len(game.SupportedGames.ToSlice())
	if len(calls) != wantCalls {
		t.Fatalf("expected %d calls for the unparsable store fallback, got %d: %v", wantCalls, len(calls), calls)
	}
	for _, f := range calls {
		if !slices.Contains(f, "--all") {
			t.Errorf("fallback flags should contain --all, got %v", f)
		}
	}
	if entries := journalEntryCount(t, path); entries != 1 {
		t.Errorf("the fallback must not touch the journal, entries = %d, want 1", entries)
	}
}

// TestConfigRevert_LegacyRunsAlongsideTheJournalGames: with journal entries and
// a legacy store at the same time, the legacy reversa runs IN ADDITION to the
// per-game ones, and its success deletes the store.
func TestConfigRevert_LegacyRunsAlongsideTheJournalGames(t *testing.T) {
	tempRevertStore(t)
	storeLegacyFlags(t, legacyFlags(t)...)
	path := tempJournalPath(t)
	appendJournalEntries(t, path,
		journal.Entry{Kind: journal.KindMetadata, GameId: "age3", Params: map[string]string{"dataPath": "/tmp/data"}, State: journal.StateApplied},
	)

	run, callsFn := recordingRun(nil)
	r := testReverter(t, deps{journalOpen: journalOpenAt(path)})
	ok := r.ConfigRevert("", "", false, nil, nil, run)
	if !ok {
		t.Error("expected success when both the legacy store and the journal revert")
	}
	calls := callsFn()
	if len(calls) != 2 {
		t.Fatalf("expected one legacy revert plus one journal revert, got %d: %v", len(calls), calls)
	}
	legacyRan, journalRan := false, false
	for _, f := range calls {
		if slices.Contains(f, "--ip") && slices.Contains(f, "--hostFilePath=/tmp/hosts") {
			legacyRan = true
		}
		if slices.Contains(f, "--metadata") && slices.Contains(f, "--dataPath=/tmp/data") {
			journalRan = true
		}
	}
	if !legacyRan {
		t.Errorf("the legacy reversa did not run with its stored flags: %v", calls)
	}
	if !journalRan {
		t.Errorf("the journal-derived reversa did not run: %v", calls)
	}
	if stored := storeFlags(t); len(stored) != 0 {
		t.Errorf("the legacy store should be deleted after its reversa succeeds, still has %v", stored)
	}
	if entries := journalEntryCount(t, path); entries != 0 {
		t.Errorf("the reverted journal entries should be gone, %d remain", entries)
	}
}

// TestConfigRevert_LegacySuccessDoesNotDependOnTheJournalGames: a legacy store
// that reverts is deleted even when a journal game fails, which then makes the
// whole call fail.
func TestConfigRevert_LegacySuccessDoesNotDependOnTheJournalGames(t *testing.T) {
	tempRevertStore(t)
	storeLegacyFlags(t, legacyFlags(t)...)
	path := tempJournalPath(t)
	appendJournalEntries(t, path,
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
		t.Error("expected failure while a journal game failed")
	}
	if len(callsFn()) != 2 {
		t.Fatalf("expected one legacy revert plus one journal revert, got %d: %v", len(callsFn()), callsFn())
	}
	if stored := storeFlags(t); len(stored) != 0 {
		t.Errorf("a successful legacy reversa deletes the store regardless of the journal, still has %v", stored)
	}
	if entries := journalEntryCount(t, path); entries != 1 {
		t.Errorf("the failed game keeps its entries, %d remain", entries)
	}
}

// TestConfigRevert_HeadlessRequiresAdminSkips: a legacy store whose reversa
// needs elevation is skipped when headless and its flags are kept.
func TestConfigRevert_HeadlessRequiresAdminSkips(t *testing.T) {
	tempRevertStore(t)
	opts := NewConfigRevertFlagOptions()
	opts.Certs = true // no CertFilePath => requires admin
	flags := opts.Flags()
	if err := RevertConfigStore.Store(flags); err != nil {
		t.Fatal(err)
	}

	called := false
	mock := func(f []string, bin bool, out io.Writer, fn func(*exec.Options)) *exec.Result {
		called = true
		return &exec.Result{}
	}
	r := testReverter(t, deps{isAdmin: func() bool { return false }, agentRunning: func(bool) bool { return false }})
	ok := r.ConfigRevert("age2", "", true, nil, nil, mock)
	if ok {
		t.Error("headless with admin required should return false (skipped)")
	}
	if called {
		t.Error("mock should not be called when headless requires admin")
	}
	if stored := storeFlags(t); len(stored) == 0 {
		t.Error("store should be kept when headless skip")
	}
}

// TestConfigRevert_OptionsFnForwarded: the revert options reach the run.
func TestConfigRevert_OptionsFnForwarded(t *testing.T) {
	tempRevertStore(t)
	storeLegacyFlags(t, legacyFlags(t)...)

	seen := false
	mock := func(f []string, bin bool, out io.Writer, fn func(*exec.Options)) *exec.Result {
		if fn != nil {
			o := exec.Options{File: "dummy"}
			fn(&o)
			if o.File == "mutated" {
				seen = true
			}
		}
		return &exec.Result{}
	}
	optionsFn := func(o *exec.Options) { o.File = "mutated" }
	r := testReverter(t, deps{})
	ok := r.ConfigRevert("age2", "", false, nil, optionsFn, mock)
	if !ok {
		t.Error("expected success")
	}
	if !seen {
		t.Error("optionsFn was not forwarded to runRevert")
	}
}

func TestRevertRequiresAdminElevation_ParseError(t *testing.T) {
	r := newReverter(deps{isAdmin: func() bool { return false }, agentRunning: func(bool) bool { return false }})
	if !r.RevertRequiresAdminElevation([]string{"--invalid-flag-xyz"}, false) {
		t.Error("expected true on parse error")
	}
}

func TestRequiresAdminElevation_Combos(t *testing.T) {
	t.Parallel()
	tests := []struct {
		isAdmin bool
		agent   bool
		want    bool
	}{
		{true, false, false},
		{false, true, false},
		{false, false, true},
		{true, true, false},
	}
	for _, tc := range tests {
		r := newReverter(deps{isAdmin: func() bool { return tc.isAdmin }, agentRunning: func(bin bool) bool { return tc.agent }})
		got := r.RequiresAdminElevation(false)
		if got != tc.want {
			t.Errorf("isAdmin=%v agent=%v got %v want %v", tc.isAdmin, tc.agent, got, tc.want)
		}
	}
}

func TestRunRevert_BuildsCorrectArgs(t *testing.T) {
	var captured exec.Options
	r := newReverter(deps{exec: func(o exec.Options) *exec.Result {
		captured = o
		return &exec.Result{}
	}})

	flags := []string{"--ip", "--hostFilePath=/tmp/h"}
	result := r.RunRevert(flags, false, nil, nil)
	if result == nil {
		t.Fatal("result nil")
	}
	if captured.File == "" {
		t.Error("File should be set")
	}
	if len(captured.Args) == 0 || captured.Args[0] != ConfigRevertCmd {
		t.Errorf("Args should start with %q, got %v", ConfigRevertCmd, captured.Args)
	}
	if !slices.Contains(captured.Args, "--ip") {
		t.Errorf("expected --ip in args, got %v", captured.Args)
	}
}

func TestRunRevert_OptionsFnMutates(t *testing.T) {
	r := newReverter(deps{exec: func(o exec.Options) *exec.Result {
		if o.File != "mutated" {
			t.Errorf("optionsFn mutation not applied, File=%q", o.File)
		}
		return &exec.Result{}
	}})
	r.RunRevert([]string{"--ip"}, false, nil, func(o *exec.Options) {
		o.File = "mutated"
	})
}
