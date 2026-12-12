package launcher_common

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/luskaner/ageServer/common"
	commonLogger "github.com/luskaner/ageServer/common/logger"
	"github.com/luskaner/ageServer/launcher-common/cmd/config"
	"github.com/luskaner/ageServer/launcher-common/journal"
)

// Tests of Tarea F: the hosts noise of a revert.
//
// The real evidence: a journal WITHOUT any hosts entry (only hostFile) that is
// reverted with --ip and --hostFilePath makes the binary announce
// "Removing the hosts record: it has nothing to undo, ..." even though there is
// no hosts record to remove. The text comes from UndoableWithoutElevation
// (hostsRevert.go), which receives the kinds the CALLER derives from the flags
// (not the kinds the journal holds) and which writes to the logger from a
// function that should only decide.
//
// In launcher-common the flag-to-kinds caller is launcher-config's revert
// command (outside this module), so the kinds a --ip/--hostFilePath run asks
// about are pinned here by calling UndoableWithoutElevation with them directly.
// The journal-side outcome of the whole revert (success, empty journal, no
// noise) is pinned end to end through ConfigRevert, whose own decision keeps
// today's behavior for this case.

// captureCommonLogger replaces the destination of the package logger with a
// buffer for the duration of the test, so a test can read everything a call
// writes (the logger is a process-wide singleton: these tests stay sequential).
func captureCommonLogger(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	commonLogger.Initialize(&buf)
	t.Cleanup(func() { commonLogger.Initialize(nil) })
	return &buf
}

// tempSystemHostsFile points the system hosts check at a temporary file with
// the given content ("" models a hosts file without any of the game's domains)
// and restores the real one afterwards.
func tempSystemHostsFile(t *testing.T, content string) string {
	t.Helper()
	orig := systemHostsPathFn
	path := filepath.Join(t.TempDir(), "hosts")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	systemHostsPathFn = func() string { return path }
	t.Cleanup(func() { systemHostsPathFn = orig })
	return path
}

// realCliRevertValues builds the values the real invocation
// "config.exe revert --game age2 --ip --hostFilePath <path>" produces, the
// invocation of the evidence.
func realCliRevertValues(t *testing.T, hostFilePath string) *config.RevertValues {
	t.Helper()
	values, flags := config.RevertFlagSet()
	if err := flags.Parse([]string{"--game", "age2", "--ip", "--hostFilePath", hostFilePath}); err != nil {
		t.Fatal(err)
	}
	return values
}

// hostsWithoutDomains are the domains the check looks for; a hosts file built
// from any of them holds a mapping of age2.
func hostsWithoutDomains(t *testing.T) string {
	t.Helper()
	domains := common.AllHosts("age2", false)
	if len(domains) == 0 || domains[0] == "" {
		t.Fatal("no known domains for age2, the test cannot build a real hosts file")
	}
	return domains[0]
}

// TestUndoableWithoutElevation_HostsRecordMissingFromJournalIsNotAnnounced:
// a journal without any hosts entry (only the custom hosts file, as in the
// evidence) that is reverted with --ip and --hostFilePath must not announce
// the removal of a hosts record: there is none. The function only decides, so
// the call must not touch the journal either.
//
// The kinds the caller passes are the ones the real invocation derives from
// its flags; whether those kinds are intersected with the journal lives in the
// caller (launcher-config's revert command, outside this module).
func TestUndoableWithoutElevation_HostsRecordMissingFromJournalIsNotAnnounced(t *testing.T) {
	tempRevertStore(t)
	path := tempJournalPath(t)
	appendJournalEntries(t, path,
		journal.Entry{Kind: journal.KindHostFile, GameId: "age2", Params: map[string]string{"path": "/tmp/hosts.txt"}, State: journal.StateApplied},
	)
	tempSystemHostsFile(t, "")
	values := realCliRevertValues(t, "/tmp/hosts.txt")
	out := captureCommonLogger(t)

	before := journalEntryCount(t, path)
	UndoableWithoutElevation(values, []journal.Kind{journal.KindHosts})

	if out.Len() != 0 {
		t.Errorf("a journal without a hosts entry must not be announced as removed or kept, wrote %q", out.String())
	}
	if got := strings.Contains(out.String(), "Removing the") || strings.Contains(out.String(), "it has nothing to undo"); got {
		t.Errorf("the noise of the evidence must not be printed, got %q", out.String())
	}
	if after := journalEntryCount(t, path); after != before {
		t.Errorf("a function that only decides must not mutate the journal, before %d entries, after %d", before, after)
	}
}

// TestConfigRevert_JournalWithoutHostsEntryRevertsQuietly: the end to end
// outcome of the evidence's journal through ConfigRevert: the run carries the
// custom hosts file (and no --ip, which no entry of this journal asks for), it
// succeeds, the journal is left empty and nothing announces a hosts removal.
func TestConfigRevert_JournalWithoutHostsEntryRevertsQuietly(t *testing.T) {
	tempRevertStore(t)
	path := tempJournalPath(t)
	appendJournalEntries(t, path,
		journal.Entry{Kind: journal.KindHostFile, GameId: "age2", Params: map[string]string{"path": "/tmp/hosts.txt"}, State: journal.StateApplied},
	)

	out := captureCommonLogger(t)
	run, callsFn := recordingRun(nil)
	r := testReverter(t, deps{journalOpen: journalOpenAt(path)})
	if !r.ConfigRevert("age2", "", false, nil, nil, run) {
		t.Error("the revert of a custom hosts file run is a success")
	}
	calls := callsFn()
	if len(calls) != 1 {
		t.Fatalf("expected one revert run for game age2, got %d: %v", len(calls), calls)
	}
	if slices.Contains(calls[0], "--ip") {
		t.Errorf("the journal records no hosts change, --ip must not run, got %v", calls[0])
	}
	if !slices.Contains(calls[0], "--hostFilePath=/tmp/hosts.txt") {
		t.Errorf("the run must delete the custom hosts file, got %v", calls[0])
	}
	if entries := journalEntryCount(t, path); entries != 0 {
		t.Errorf("the journal must be empty after the revert, %d remain", entries)
	}
	if got := strings.Contains(out.String(), "Removing the") || strings.Contains(out.String(), "it has nothing to undo"); got {
		t.Errorf("nothing may announce a hosts removal, got %q", out.String())
	}
}

// TestConfigRevert_HostsRecordWithoutSystemHostsDomainsIsDropped: a journal
// WITH an inherited hosts entry whose mapping is provably not in the system
// hosts file is dropped, and the drop is announced by the caller that knows the
// journal (undoneKinds, reached end to end through ConfigRevert): exactly one
// line, naming the kind hosts and the game age2, and the record disappears from
// the journal once the run succeeds.
func TestConfigRevert_HostsRecordWithoutSystemHostsDomainsIsDropped(t *testing.T) {
	path := tempJournalPath(t)
	appendJournalEntries(t, path,
		journal.Entry{Kind: journal.KindHosts, GameId: "age2", State: journal.StateApplied},
		// The same inherited run carried its own custom hosts file, which is
		// what makes the hosts kind a decision of the non elevated revert.
		journal.Entry{Kind: journal.KindHostFile, GameId: "age2", Params: map[string]string{journal.ParamPath: "/tmp/hosts.txt"}, State: journal.StateApplied},
	)
	tempSystemHostsFile(t, "")

	out := captureCommonLogger(t)
	run, _ := recordingRun(nil)
	r := testReverter(t, deps{journalOpen: journalOpenAt(path)})
	if !r.ConfigRevert("age2", "", false, nil, nil, run) {
		t.Error("the revert of a record with nothing to undo is a success")
	}
	if got := strings.Count(out.String(), "Removing the hosts record"); got != 1 {
		t.Errorf("the drop of the hosts record must be announced exactly once, announced %d times, log: %q", got, out.String())
	}
	if !strings.Contains(out.String(), "age2") {
		t.Errorf("the drop must be announced naming the game age2, got %q", out.String())
	}
	if entries := journalEntryCount(t, path); entries != 0 {
		t.Errorf("a dropped hosts record must not stay in the journal, %d entries remain", entries)
	}
}

// TestUndoableWithoutElevation_HostsRecordWithSystemHostsDomainsIsKeptQuietly:
// a journal WITH an inherited hosts entry whose mapping is still in the system
// hosts file is NOT dropped and nothing may claim it was removed.
func TestUndoableWithoutElevation_HostsRecordWithSystemHostsDomainsIsKeptQuietly(t *testing.T) {
	path := tempJournalPath(t)
	appendJournalEntries(t, path,
		journal.Entry{Kind: journal.KindHosts, GameId: "age2", State: journal.StateApplied},
	)
	tempSystemHostsFile(t, "127.0.0.1\t"+hostsWithoutDomains(t)+"\n")
	values := realCliRevertValues(t, "/tmp/hosts.txt")
	out := captureCommonLogger(t)

	undoable, kept := UndoableWithoutElevation(values, []journal.Kind{journal.KindHosts, journal.KindLocalCert})
	if slices.Contains(undoable, journal.KindHosts) {
		t.Errorf("a real mapping is not undoable, undoable = %v", undoable)
	}
	if !slices.Contains(kept, journal.KindHosts) {
		t.Errorf("the hosts record must be kept, kept = %v", kept)
	}
	if strings.Contains(out.String(), "Removing the") {
		t.Errorf("nothing may be announced as removed, got %q", out.String())
	}
}

// TestUndoableWithoutElevation_HostsKindDecisionWritesNothing pins the contract
// of a function that only decides: calling it directly must not write anything
// to the logger. (If Tarea F removes the function or changes its signature this
// test stops compiling: the contract it pinned has changed and the test must be
// rewritten against the replacement, not deleted.)
func TestUndoableWithoutElevation_HostsKindDecisionWritesNothing(t *testing.T) {
	tempSystemHostsFile(t, "")
	values := realCliRevertValues(t, "/tmp/hosts.txt")
	out := captureCommonLogger(t)

	_, _ = UndoableWithoutElevation(values, []journal.Kind{journal.KindHosts, journal.KindLocalCert})
	if out.Len() != 0 {
		t.Errorf("a function that only decides must not write to the logger, wrote %q", out.String())
	}
}
