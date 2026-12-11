package cmd

import (
	"path/filepath"
	"testing"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/launcher-common/journal"
	commonUserData "github.com/luskaner/ageServer/launcher-common/userData"
	"github.com/luskaner/ageServer/launcher-config/internal"
	"github.com/luskaner/ageServer/launcher-config/internal/userData"
)

// Regression: the package-level state was never reset between invocations, so a
// failed or partial run leaked its state into the next one and the old
// undoSetUp/undoRevert would revert things the new run never did. The journal
// is the only durable state now, so the observable version of the same
// regression is: an early exit leaves no journal entries behind, and a failed
// run does not change what the next run does.
func TestRunSetUpEarlyExitLeavesNoJournalEntries(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)

	_, _ = runSetUp([]string{"--this-flag-does-not-exist"})

	entries, err := openTempJournal(t).Undoable("")
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("journal entries after an early exit: %v", entries)
	}
}

// A run that failed must not change the outcome of the next one: with the same
// values the second run succeeds and records exactly one entry.
func TestRunSetUpFailedRunDoesNotLeakIntoNextRun(t *testing.T) {
	resetCmdState(t)
	successfulSetupDeps(t)

	metadataBackupFn = func(*commonUserData.Path) userData.Result { return userData.ResultFailed }
	if _, exitCode := runSetUp([]string{"--game", "age2", "--metadata", "--dataPath", "data"}); exitCode != internal.ErrMetadataBackup {
		t.Fatalf("first run exitCode = %d, want ErrMetadataBackup %d", exitCode, internal.ErrMetadataBackup)
	}

	metadataBackupFn = func(*commonUserData.Path) userData.Result { return userData.ResultDone }
	if _, exitCode := runSetUp([]string{"--game", "age2", "--metadata", "--dataPath", "data"}); exitCode != common.ErrSuccess {
		t.Fatalf("second run exitCode = %d, want 0", exitCode)
	}

	entries, err := openTempJournal(t).Undoable("age2")
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	if len(entries) != 1 || entries[0].Kind != journal.KindMetadata || entries[0].State != journal.StateApplied {
		t.Fatalf("journal after the second run = %v, want one applied metadata entry", entries)
	}
}

// Regression: an early exit of a revert (bad flag, missing game) must leave no
// journal entries behind, and no state of the failed run may leak into the
// next one. The journal is the only durable state of a revert, so the
// observable version of the old state reset is journal-shaped.
func TestRunRevertEarlyExitLeavesNoJournalEntries(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)

	_, _ = runRevert([]string{"--this-flag-does-not-exist"})

	assertNoJournalEntries(t)
}

// A revert that failed must not change the outcome of the next one: with the
// same flags the second run succeeds and clears the entries the failed run
// conserved.
func TestRunRevertFailedRunDoesNotLeakIntoNextRun(t *testing.T) {
	successfulRevertDeps(t)

	seedJournal(t, "age2", journal.KindMetadata)
	// The data path has to be anchored: an empty or relative one is the
	// configuration error contentDataPath now reports (see
	// revert_journal_test.go), so it would mask the step failure this test is
	// about.
	dataPath := filepath.Join(t.TempDir(), "data")
	metadataRestoreFn = func(*commonUserData.Path) userData.Result { return userData.ResultFailed }
	if _, exitCode := runRevert([]string{"--game", "age2", "--metadata", "--dataPath", dataPath}); exitCode != internal.ErrMetadataRestore {
		t.Fatalf("first run exitCode = %d, want ErrMetadataRestore %d", exitCode, internal.ErrMetadataRestore)
	}

	metadataRestoreFn = func(*commonUserData.Path) userData.Result { return userData.ResultDone }
	if _, exitCode := runRevert([]string{"--game", "age2", "--metadata", "--dataPath", dataPath}); exitCode != common.ErrSuccess {
		t.Fatalf("second run exitCode = %d, want 0", exitCode)
	}

	assertJournalKinds(t, "age2")
}
