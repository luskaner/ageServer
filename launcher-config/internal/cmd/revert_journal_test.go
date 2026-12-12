package cmd

import (
	"bytes"
	"crypto/x509"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/luskaner/ageServer/common"
	commonLogger "github.com/luskaner/ageServer/common/logger"
	launcherCommonCmd "github.com/luskaner/ageServer/launcher-common/cmd/config"
	"github.com/luskaner/ageServer/launcher-common/journal"
	commonUserData "github.com/luskaner/ageServer/launcher-common/userData"
	"github.com/luskaner/ageServer/launcher-config/internal"
	"github.com/luskaner/ageServer/launcher-config/internal/userData"
)

// This file mirrors setUp_journal_test.go for the revert: runRevert executes
// every step its flags ask for (continue on error), removes the journal entries
// of the steps that succeeded and conserves the entries of the steps that
// failed, so the next revert retries them idempotently. There is no
// compensation: undoRevert and its helpers must stay gone.

// successfulRevertDeps prepares every dependency of runRevert so that all of its
// steps succeed. Each test then overrides the single dependency it wants to
// fail. The journal is a real one inside t.TempDir(). removeFileFn is left at
// its production value (os.Remove): the file steps really delete (or miss) the
// files they are given, and only the tests that exercise a failed deletion
// stub it with an error.
func successfulRevertDeps(t *testing.T) {
	t.Helper()
	resetCmdState(t)
	saveCmdDeps(t)
	supportedGamesContainsFn = func(string) bool { return true }
	statFn = func(string) (os.FileInfo, error) { return mockFileInfo{isDir: true}, nil }
	initializeFn = func(string) error { return nil }
	isAdminFn = func() bool { return true }
	connectAgentFn = func() error { return errors.New("not connected") }
	runRevertAdminFn = func(string, bool, bool, bool) (error, int) { return nil, common.ErrSuccess }
	stopAgentIfNeededFn = func() bool { return true }
	removeUserCertsFn = func() ([]*x509.Certificate, error) { return []*x509.Certificate{dummyCert}, nil }
	metadataRestoreFn = func(*commonUserData.Path) userData.Result { return userData.ResultDone }
	restoreProfilesFn = func(*commonUserData.Path, bool) userData.Result { return userData.ResultDone }
	newCACertFn = func(string, string) caCertifier { return &mockCACert{} }
	useTempJournal(t)
}

// forbidRevertCompensation spies on every entry point the old undoRevert used
// to re-apply a reverted change: after the refactor none of them may be reached
// by a revert run.
func forbidRevertCompensation(t *testing.T) {
	t.Helper()
	addUserCertsFn = func([]*x509.Certificate) error {
		t.Error("runRevert compensated: addUserCertsFn was called")
		return nil
	}
	metadataBackupFn = func(*commonUserData.Path) userData.Result {
		t.Error("runRevert compensated: metadataBackupFn was called")
		return userData.ResultDone
	}
	backupProfilesFn = func(*commonUserData.Path) userData.Result {
		t.Error("runRevert compensated: backupProfilesFn was called")
		return userData.ResultDone
	}
	// The gameCACert step legitimately calls Restore on the caCertifier; only
	// Append (re-adding what the revert just removed) is compensation.
	newCACertFn = func(string, string) caCertifier { return &forbidReAppendCACert{t: t} }
}

// forbidReAppendCACert is a caCertifier whose Restore is the harmless no-op the
// gameCACert step needs and whose Append fails the test: a revert must never
// re-add a certificate it just removed.
type forbidReAppendCACert struct{ t *testing.T }

func (c *forbidReAppendCACert) Backup() error                         { return nil }
func (c *forbidReAppendCACert) Restore() (error, []*x509.Certificate) { return nil, nil }
func (c *forbidReAppendCACert) Append(_ []*x509.Certificate) error {
	c.t.Error("runRevert compensated: the game's certificate was re-added (Append was called)")
	return nil
}

// seedJournal records one applied entry per kind for gameId, as a setup would
// have left them.
func seedJournal(t *testing.T, gameId string, kinds ...journal.Kind) {
	t.Helper()
	j := openTempJournal(t)
	for _, kind := range kinds {
		entry := journal.Entry{Kind: kind, GameId: gameId, State: journal.StateApplied}
		if err := j.Append(entry); err != nil {
			t.Fatalf("seeding the journal with %s: %v", kind, err)
		}
	}
}

// journalKindCounts reduces the journal of gameId to a kind -> entry count map.
func journalKindCounts(t *testing.T, gameId string) map[journal.Kind]int {
	t.Helper()
	entries, err := openTempJournal(t).Undoable(gameId)
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	counts := make(map[journal.Kind]int)
	for _, entry := range entries {
		counts[entry.Kind]++
	}
	return counts
}

// assertJournalKinds asserts the journal of gameId holds exactly one entry of
// each of the given kinds (and nothing else).
func assertJournalKinds(t *testing.T, gameId string, want ...journal.Kind) {
	t.Helper()
	counts := journalKindCounts(t, gameId)
	if len(counts) != len(want) {
		t.Fatalf("journal of %s holds %v, want exactly the kinds %v", gameId, counts, want)
	}
	for _, kind := range want {
		if counts[kind] != 1 {
			t.Fatalf("journal of %s holds %v, want exactly one entry of kind %s", gameId, counts, kind)
		}
	}
}

// ---------------------------------------------------------------------------
// Continue on error, journal conservation
// ---------------------------------------------------------------------------

// Criterion (a): the 2nd of 4 steps fails, so the run still executes steps 1, 3
// and 4; the exit code is the one of the failing step; and the journal keeps
// ONLY the kinds of the failing step and of the steps that failed after it.
func TestRunRevertContinuesAfterStepFailure(t *testing.T) {
	successfulRevertDeps(t)
	forbidRevertCompensation(t)
	dir := t.TempDir()
	certPath := filepath.Join(dir, "cert.pem")
	seedJournal(t, "age2",
		journal.KindMetadata, journal.KindProfiles, journal.KindGameCACert, journal.KindCertFile)
	restoreProfilesFn = func(*commonUserData.Path, bool) userData.Result { return userData.ResultFailed }
	newCACertFn = func(string, string) caCertifier { return &mockCACert{restoreErr: errors.New("restore fail")} }
	var removed []journal.Kind
	journalRemoveFn = func(j *journal.Journal, gameId string, kinds ...journal.Kind) error {
		removed = append(removed, kinds...)
		return j.Remove(gameId, kinds...)
	}
	_, exitCode := runRevert([]string{
		"--game", "age2",
		"--metadata", "--profiles", "--dataPath", filepath.Join(dir, "data"),
		"--caStoreCert", "--gamePath", filepath.Join(dir, "game"),
		"--certFilePath", certPath,
	})
	if exitCode != internal.ErrProfilesRestore {
		t.Fatalf("exitCode = %d, want the first failure ErrProfilesRestore %d", exitCode, internal.ErrProfilesRestore)
	}
	// Steps 1 (metadata) and 4 (cert file) succeeded: their entries were
	// removed. Step 3 (gameCACert) failed after the failing step, so its entry
	// is conserved as well.
	for _, kind := range []journal.Kind{journal.KindMetadata, journal.KindCertFile} {
		if !slices.Contains(removed, kind) {
			t.Errorf("the successful %s step must remove its journal entry", kind)
		}
	}
	if slices.Contains(removed, journal.KindProfiles) {
		t.Error("the failed profiles step must not remove its journal entry")
	}
	if slices.Contains(removed, journal.KindGameCACert) {
		t.Error("the failed gameCACert step must not remove its journal entry")
	}
	assertJournalKinds(t, "age2", journal.KindProfiles, journal.KindGameCACert)
}

// Criterion (b): a revert that succeeds completely leaves the journal of the
// game empty, and only the journal of that game.
func TestRunRevertFullSuccessClearsJournal(t *testing.T) {
	successfulRevertDeps(t)
	forbidRevertCompensation(t)
	seedJournal(t, "age2",
		journal.KindHosts, journal.KindLocalCert, journal.KindMetadata, journal.KindProfiles, journal.KindGameCACert)
	seedJournal(t, "age3", journal.KindHosts)
	dir := t.TempDir()
	_, exitCode := runRevert([]string{
		"--game", "age2", "--all",
		"--dataPath", filepath.Join(dir, "data"),
		"--gamePath", filepath.Join(dir, "game"),
	})
	if exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0", exitCode)
	}
	assertJournalKinds(t, "age2")
	assertJournalKinds(t, "age3", journal.KindHosts)
}

// Criterion (c): a subset of the flags (only --ip) removes only the entries of
// the kinds that flag undoes.
func TestRunRevertSubsetOnlyRemovesRequestedKinds(t *testing.T) {
	successfulRevertDeps(t)
	seedJournal(t, "age2", journal.KindHosts, journal.KindMetadata, journal.KindProfiles)
	_, exitCode := runRevert([]string{"--game", "age2", "--ip"})
	if exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0", exitCode)
	}
	assertJournalKinds(t, "age2", journal.KindMetadata, journal.KindProfiles)
}

// Criterion (d): --all with a failing step is an honest failure: the exit code
// is the one of the failing step (no longer forced to success) and the entries
// of the failed step stay for the next attempt. The steps after the failed one
// still run and clear their own entries.
func TestRunRevertAllWithFailureKeepsFailedEntries(t *testing.T) {
	successfulRevertDeps(t)
	forbidRevertCompensation(t)
	seedJournal(t, "age2",
		journal.KindHosts, journal.KindLocalCert, journal.KindMetadata, journal.KindProfiles, journal.KindGameCACert)
	newCACertFn = func(string, string) caCertifier { return &mockCACert{restoreErr: errors.New("restore fail")} }
	dir := t.TempDir()
	_, exitCode := runRevert([]string{
		"--game", "age2", "--all",
		"--dataPath", filepath.Join(dir, "data"),
		"--gamePath", filepath.Join(dir, "game"),
	})
	if exitCode == common.ErrSuccess {
		t.Fatal("--all with a failed step must not report success")
	}
	if exitCode != internal.ErrGameCertRestore {
		t.Fatalf("exitCode = %d, want ErrGameCertRestore %d", exitCode, internal.ErrGameCertRestore)
	}
	assertJournalKinds(t, "age2", journal.KindGameCACert)
}

// Criterion (f): a second invocation with the journal already clean (and
// therefore nothing left to undo) succeeds.
func TestRunRevertSecondRunOnCleanJournalSucceeds(t *testing.T) {
	successfulRevertDeps(t)
	seedJournal(t, "age2", journal.KindHosts)
	args := []string{"--game", "age2", "--ip"}
	for i := range 2 {
		if _, exitCode := runRevert(args); exitCode != common.ErrSuccess {
			t.Fatalf("run %d exitCode = %d, want 0", i, exitCode)
		}
	}
	assertJournalKinds(t, "age2")
}

// The failure of the journal.Remove of a successful step must not turn the step
// (or the run) into a failure: the entry stays and the next revert retries it,
// which is a safe idempotent no-op.
func TestRunRevertJournalRemoveFailureKeepsStepSuccessful(t *testing.T) {
	successfulRevertDeps(t)
	seedJournal(t, "age2", journal.KindMetadata)
	journalRemoveFn = func(*journal.Journal, string, ...journal.Kind) error {
		return errors.New("disk full")
	}
	// The data path is anchored: an empty or relative one is the configuration
	// error contentDataPath reports, which would mask the journal.Remove
	// failure this test is about.
	_, exitCode := runRevert([]string{"--game", "age2", "--metadata", "--dataPath", filepath.Join(t.TempDir(), "data")})
	if exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0: a failed journal.Remove must not fail the step", exitCode)
	}
	assertJournalKinds(t, "age2", journal.KindMetadata)
}

// ---------------------------------------------------------------------------
// Individual steps
// ---------------------------------------------------------------------------

// The user certificate step removes its own kind on success.
func TestRunRevertUserCertStepRemovesUserCertEntry(t *testing.T) {
	if runtime.GOOS == "linux" {
		t.Skip("the user certificate store is not used on Linux")
	}
	successfulRevertDeps(t)
	seedJournal(t, "age2", journal.KindUserCert)
	_, exitCode := runRevert([]string{"--game", "age2", "--userCert"})
	if exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0", exitCode)
	}
	assertJournalKinds(t, "age2")
}

// A failing userCert step conserves its entry for the next revert.
func TestRunRevertUserCertFailureConservesEntry(t *testing.T) {
	if runtime.GOOS == "linux" {
		t.Skip("the user certificate store is not used on Linux")
	}
	successfulRevertDeps(t)
	forbidRevertCompensation(t)
	seedJournal(t, "age2", journal.KindUserCert)
	removeUserCertsFn = func() ([]*x509.Certificate, error) { return nil, errors.New("remove fail") }
	_, exitCode := runRevert([]string{"--game", "age2", "--userCert"})
	if exitCode != internal.ErrUserCertRemove {
		t.Fatalf("exitCode = %d, want ErrUserCertRemove %d", exitCode, internal.ErrUserCertRemove)
	}
	assertJournalKinds(t, "age2", journal.KindUserCert)
}

// The admin step on success removes the kinds it was asked to undo.
func TestRunRevertAdminSuccessRemovesRequestedKinds(t *testing.T) {
	successfulRevertDeps(t)
	seedJournal(t, "age2", journal.KindHosts, journal.KindLocalCert)
	var removed []journal.Kind
	journalRemoveFn = func(j *journal.Journal, gameId string, kinds ...journal.Kind) error {
		removed = append(removed, kinds...)
		return j.Remove(gameId, kinds...)
	}
	_, exitCode := runRevert([]string{"--game", "age2", "--ip", "--localCert"})
	if exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0", exitCode)
	}
	if !slices.Contains(removed, journal.KindHosts) || !slices.Contains(removed, journal.KindLocalCert) {
		t.Fatalf("the successful admin step removed %v, want the requested kinds hosts and localCert", removed)
	}
	assertJournalKinds(t, "age2")
}

// The admin step on failure conserves the kinds it was asked to undo (the
// elevated run may have applied any subset of them) and reports
// ErrAdminRevert. The file removal steps after it still run.
func TestRunRevertAdminFailureConservesRequestedKinds(t *testing.T) {
	successfulRevertDeps(t)
	forbidRevertCompensation(t)
	seedJournal(t, "age2", journal.KindHosts, journal.KindLocalCert, journal.KindSigKeyFile)
	sigKeyPath := filepath.Join(t.TempDir(), "sigkey.der")
	if err := os.WriteFile(sigKeyPath, []byte("key"), 0600); err != nil {
		t.Fatal(err)
	}
	runRevertAdminFn = func(string, bool, bool, bool) (error, int) { return nil, adminErrIpMapRemove }
	_, exitCode := runRevert([]string{"--game", "age2", "--ip", "--localCert", "--sigKeyFilePath", sigKeyPath})
	if exitCode != internal.ErrAdminRevert {
		t.Fatalf("exitCode = %d, want ErrAdminRevert %d", exitCode, internal.ErrAdminRevert)
	}
	if _, err := os.Stat(sigKeyPath); !os.IsNotExist(err) {
		t.Fatalf("signing key file survived a revert that ran past a failed admin step: %v", err)
	}
	assertJournalKinds(t, "age2", journal.KindHosts, journal.KindLocalCert)
}

// With revertValues.DataPath missing (statFn fails) there is nothing isolated
// under it: the metadata and profiles steps are successful no-ops (so their
// journal entries are removed) instead of aborting the whole revert.
func TestRunRevertMissingDataPathIsNoOpSuccess(t *testing.T) {
	successfulRevertDeps(t)
	seedJournal(t, "age2", journal.KindMetadata, journal.KindProfiles)
	statFn = func(string) (os.FileInfo, error) { return nil, os.ErrNotExist }
	_, exitCode := runRevert([]string{"--game", "age2", "--metadata", "--profiles", "--dataPath", "missing"})
	if exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0: a missing data path is a no-op, not an error", exitCode)
	}
	assertJournalKinds(t, "age2")
}

// A data path that exists but is not a directory is still reported as
// ErrInvalidDataPath by the metadata/profiles steps (conservative: it is a
// configuration error, not an already-reverted state).
func TestRunRevertNonDirectoryDataPathFails(t *testing.T) {
	successfulRevertDeps(t)
	seedJournal(t, "age2", journal.KindMetadata)
	statFn = func(string) (os.FileInfo, error) { return mockFileInfo{isDir: false}, nil }
	_, exitCode := runRevert([]string{"--game", "age2", "--metadata", "--dataPath", "file"})
	if exitCode != internal.ErrInvalidDataPath {
		t.Fatalf("exitCode = %d, want ErrInvalidDataPath %d", exitCode, internal.ErrInvalidDataPath)
	}
	assertJournalKinds(t, "age2", journal.KindMetadata)
}

// Criterion (g): deleting a file that does not exist is a successful no-op and
// its journal entries are removed.
func TestRunRevertRemovingMissingFilesIsSuccess(t *testing.T) {
	successfulRevertDeps(t)
	removeFileFn = os.Remove
	dir := t.TempDir()
	seedJournal(t, "age2",
		journal.KindHostFile, journal.KindCertFile, journal.KindApiCertFile, journal.KindSigKeyFile)
	_, exitCode := runRevert([]string{
		"--game", "age2",
		"--hostFilePath", filepath.Join(dir, "hosts.txt"),
		"--certFilePath", filepath.Join(dir, "cert.pem"),
		"--apiCertFilePath", filepath.Join(dir, "api-cert.pem"),
		"--sigKeyFilePath", filepath.Join(dir, "sigkey.der"),
	})
	if exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0: removing a missing file is a no-op", exitCode)
	}
	assertJournalKinds(t, "age2")
}

// A file deletion failing for a reason other than "does not exist" is reported
// with internal.ErrFileRemove and its journal entry is conserved.
func TestRunRevertFileRemoveFailureReportsErrFileRemove(t *testing.T) {
	successfulRevertDeps(t)
	seedJournal(t, "age2", journal.KindCertFile)
	removeFileFn = func(string) error { return errors.New("permission denied") }
	_, exitCode := runRevert([]string{"--game", "age2", "--certFilePath", "cert.pem"})
	if exitCode != internal.ErrFileRemove {
		t.Fatalf("exitCode = %d, want ErrFileRemove %d", exitCode, internal.ErrFileRemove)
	}
	assertJournalKinds(t, "age2", journal.KindCertFile)
}

// ErrFileRemove must be appended at the END of the iota block of
// internal/errors.go: existing codes keep their values (the GUI's exit-text
// table and the admin mirrors depend on the numbering).
func TestErrFileRemoveIsLastOfTheIotaBlock(t *testing.T) {
	if internal.ErrFileRemove != internal.ErrSigKeyFileAdd+1 {
		t.Fatalf("ErrFileRemove = %d, want ErrSigKeyFileAdd+1 = %d (appended at the end of the iota block without renumbering)", internal.ErrFileRemove, internal.ErrSigKeyFileAdd+1)
	}
}

// A termination signal stops the run at the next step boundary with
// common.ErrSignal: no step runs, nothing is compensated and the journal is
// left as it was (its entries describe the machine).
func TestRunRevertSignalStopsAtStepBoundary(t *testing.T) {
	successfulRevertDeps(t)
	forbidRevertCompensation(t)
	ch := make(chan os.Signal, 1)
	ch <- os.Interrupt
	newSignalChanFn = func() chan os.Signal { return ch }
	metadataRan := false
	metadataRestoreFn = func(*commonUserData.Path) userData.Result { metadataRan = true; return userData.ResultDone }
	seedJournal(t, "age2", journal.KindMetadata, journal.KindProfiles)
	_, exitCode := runRevert([]string{"--game", "age2", "--metadata", "--profiles", "--dataPath", "data"})
	if exitCode != common.ErrSignal {
		t.Fatalf("exitCode = %d, want ErrSignal %d", exitCode, common.ErrSignal)
	}
	if metadataRan {
		t.Error("a step reached after the signal must not run")
	}
	assertJournalKinds(t, "age2", journal.KindMetadata, journal.KindProfiles)
}

// ---------------------------------------------------------------------------
// flags -> kinds table
// ---------------------------------------------------------------------------

// The mapping from the revert flags to the journal kinds they undo is a pure
// function. The order of the returned kinds is the order of the revert steps:
// userCert, metadata, profiles, gameCACert, hosts, localCert, hostFile,
// certFile, apiCertFile, sigKeyFile. The string flags only contribute their
// kind when the path is not empty; RemoveAll is NOT expanded here (runRevert
// expands it into the other flags before consulting the table).
func TestRevertFlagsToKindsTable(t *testing.T) {
	all := []journal.Kind{
		journal.KindUserCert,
		journal.KindMetadata,
		journal.KindProfiles,
		journal.KindGameCACert,
		journal.KindHosts,
		journal.KindLocalCert,
		journal.KindHostFile,
		journal.KindCertFile,
		journal.KindApiCertFile,
		journal.KindSigKeyFile,
	}
	tests := []struct {
		name  string
		flags func(values *launcherCommonCmd.RevertValues)
		want  []journal.Kind
	}{
		{"no flags", func(*launcherCommonCmd.RevertValues) {}, nil},
		{"IPs", func(v *launcherCommonCmd.RevertValues) { v.IPs = true }, []journal.Kind{journal.KindHosts}},
		{"Certs", func(v *launcherCommonCmd.RevertValues) { v.Certs = true }, []journal.Kind{journal.KindLocalCert}},
		{"RemoveUserCert", func(v *launcherCommonCmd.RevertValues) { v.RemoveUserCert = true }, []journal.Kind{journal.KindUserCert}},
		{"Metadata", func(v *launcherCommonCmd.RevertValues) { v.Metadata = true }, []journal.Kind{journal.KindMetadata}},
		{"Profiles", func(v *launcherCommonCmd.RevertValues) { v.Profiles = true }, []journal.Kind{journal.KindProfiles}},
		{"RestoreCAStoreCert", func(v *launcherCommonCmd.RevertValues) { v.RestoreCAStoreCert = true }, []journal.Kind{journal.KindGameCACert}},
		{"HostFilePath", func(v *launcherCommonCmd.RevertValues) { v.HostFilePath = "hosts.txt" }, []journal.Kind{journal.KindHostFile}},
		{"CertFilePath", func(v *launcherCommonCmd.RevertValues) { v.CertFilePath = "cert.pem" }, []journal.Kind{journal.KindCertFile}},
		{"ApiCertFilePath", func(v *launcherCommonCmd.RevertValues) { v.ApiCertFilePath = "api.pem" }, []journal.Kind{journal.KindApiCertFile}},
		{"SigKeyFilePath", func(v *launcherCommonCmd.RevertValues) { v.SigKeyFilePath = "key.der" }, []journal.Kind{journal.KindSigKeyFile}},
		{"empty paths contribute nothing", func(v *launcherCommonCmd.RevertValues) {
			v.HostFilePath = ""
			v.CertFilePath = ""
			v.ApiCertFilePath = ""
			v.SigKeyFilePath = ""
		}, nil},
		{"all flags", func(v *launcherCommonCmd.RevertValues) {
			v.IPs = true
			v.Certs = true
			v.RemoveUserCert = true
			v.Metadata = true
			v.Profiles = true
			v.RestoreCAStoreCert = true
			v.HostFilePath = "hosts.txt"
			v.CertFilePath = "cert.pem"
			v.ApiCertFilePath = "api.pem"
			v.SigKeyFilePath = "key.der"
		}, all},
		{"RemoveAll is not expanded by the table", func(v *launcherCommonCmd.RevertValues) { v.RemoveAll = true }, nil},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			values, _ := launcherCommonCmd.RevertFlagSet()
			test.flags(values)
			got := revertFlagsToKinds(values)
			if !slices.Equal(got, test.want) {
				t.Fatalf("revertFlagsToKinds() = %v, want %v", got, test.want)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// T3: an unusable data path conserves the entries; a restore that did nothing
// does not claim it restored
// ---------------------------------------------------------------------------

// captureRevertLog points the common logger at a buffer the test can inspect.
// The real user output is never touched.
func captureRevertLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	commonLogger.Initialize(&buf)
	t.Cleanup(func() { commonLogger.Initialize(nil) })
	return &buf
}

// Criterion (T3.3, empty path): `--dataPath ""` is a configuration error, NOT
// an already reverted state: the run reports internal.ErrInvalidDataPath and
// the metadata and profiles entries stay in the journal. TODAY the empty path
// is treated as a missing one (stat fails with ErrNotExist), so the steps are
// successful no-ops, the entries are removed and the revert reports success.
func TestRunRevertEmptyDataPathFailsAndKeepsEntries(t *testing.T) {
	successfulRevertDeps(t)
	forbidRevertCompensation(t)
	seedJournal(t, "age2", journal.KindMetadata, journal.KindProfiles)
	statFn = func(string) (os.FileInfo, error) { return nil, os.ErrNotExist }
	_, exitCode := runRevert([]string{"--game", "age2", "--metadata", "--profiles", "--dataPath", ""})
	if exitCode != internal.ErrInvalidDataPath {
		t.Fatalf("exitCode = %d, want ErrInvalidDataPath %d", exitCode, internal.ErrInvalidDataPath)
	}
	assertJournalKinds(t, "age2", journal.KindMetadata, journal.KindProfiles)
}

// Criterion (T3.3, relative path): a relative data path names no folder (the
// binaries resolve user data against the directory of their own executables),
// so it is the same configuration error: internal.ErrInvalidDataPath and the
// entries conserved. TODAY the steps run with a nil path, the seams report
// success and the entries are removed.
func TestRunRevertRelativeDataPathFailsAndKeepsEntries(t *testing.T) {
	successfulRevertDeps(t)
	forbidRevertCompensation(t)
	seedJournal(t, "age2", journal.KindMetadata, journal.KindProfiles)
	_, exitCode := runRevert([]string{"--game", "age2", "--metadata", "--profiles", "--dataPath", "relative-data"})
	if exitCode != internal.ErrInvalidDataPath {
		t.Fatalf("exitCode = %d, want ErrInvalidDataPath %d", exitCode, internal.ErrInvalidDataPath)
	}
	assertJournalKinds(t, "age2", journal.KindMetadata, journal.KindProfiles)
}

// Regression (T3.4): an ABSOLUTE data path that does not exist is a successful
// no-op (nothing is isolated under it) and its entries are removed. This
// already works: pinned so the empty/relative fix above does not turn a
// provably empty path into an error.
func TestRunRevertMissingAbsoluteDataPathIsNoOpAndClearsEntries(t *testing.T) {
	successfulRevertDeps(t)
	forbidRevertCompensation(t)
	seedJournal(t, "age2", journal.KindMetadata, journal.KindProfiles)
	statFn = os.Stat
	dir := t.TempDir()
	_, exitCode := runRevert([]string{"--game", "age2", "--metadata", "--profiles", "--dataPath", filepath.Join(dir, "missing")})
	if exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0: a missing absolute data path is a no-op", exitCode)
	}
	assertJournalKinds(t, "age2")
}

// Criterion (T3.5): a data path equal to the directory the process runs from
// (for the real binaries, the directory of their own executables after
// common.ChdirToExe) is a configuration error: the isolated user data would be
// created next to the binaries. The run reports
// internal.ErrInvalidDataPath and the entries are conserved. TODAY the path is
// accepted, the restore succeeds and the entries are removed.
func TestRunRevertDataPathAtExecutableDirectoryFailsAndKeepsEntries(t *testing.T) {
	successfulRevertDeps(t)
	forbidRevertCompensation(t)
	seedJournal(t, "age2", journal.KindMetadata, journal.KindProfiles)
	exePath, exeErr := os.Executable()
	if exeErr != nil {
		t.Fatalf("os.Executable: %v", exeErr)
	}
	exeDir := filepath.Dir(exePath)
	t.Chdir(exeDir)
	_, exitCode := runRevert([]string{"--game", "age2", "--metadata", "--profiles", "--dataPath", exeDir})
	if exitCode != internal.ErrInvalidDataPath {
		t.Fatalf("exitCode = %d, want ErrInvalidDataPath %d", exitCode, internal.ErrInvalidDataPath)
	}
	assertJournalKinds(t, "age2", journal.KindMetadata, journal.KindProfiles)
}

// Criterion (T3.6): a profiles restore reporting ResultNothingToDo under an
// existing data path is not a failure, but it is NOT a completed restore
// either. The decided contract:
//   - the run succeeds (nothing went wrong, so no error is reported);
//   - it does NOT print "Successfully restored profiles" (nothing was
//     restored);
//   - the KindProfiles entry is CONSERVED: NothingToDo is what the stranded
//     .bak saves look like today (the active directory is gone and the restore
//     sees zero profiles), so removing the record would strand them forever;
//     the deletion of the entry only happens when the run itself proved there
//     was nothing under the data path (the no-op of a missing data path).
func TestRunRevertProfilesNothingToDoKeepsEntryAndDoesNotClaimRestored(t *testing.T) {
	successfulRevertDeps(t)
	forbidRevertCompensation(t)
	seedJournal(t, "age2", journal.KindProfiles)
	logBuffer := captureRevertLog(t)
	var gotReverseFailed bool
	restoreProfilesFn = func(_ *commonUserData.Path, reverseFailed bool) userData.Result {
		gotReverseFailed = reverseFailed
		return userData.ResultNothingToDo
	}
	dataPath := filepath.Join(t.TempDir(), "data")
	_, exitCode := runRevert([]string{"--game", "age2", "--profiles", "--dataPath", dataPath})
	if exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0: NothingToDo is not a failure", exitCode)
	}
	if !gotReverseFailed {
		t.Fatal("the restore seam must receive the reverseFailed hint (true without --all)")
	}
	if strings.Contains(logBuffer.String(), "Successfully restored profiles") {
		t.Error("a restore that restored nothing must not report \"Successfully restored profiles\"")
	}
	assertJournalKinds(t, "age2", journal.KindProfiles)
}

// A journal written before the custom hosts file recorded ONLY the file (or by
// a setup that recorded the hosts kind for it) must not keep a ghost hosts
// entry: the revert clears it instead of leaving the launcher announcing a
// revert it can never finish on every start. The hostFile entry goes with it:
// the file the mapping lived in is deleted too.
func TestRunRevertCustomHostsFileClearsInheritedHostsEntry(t *testing.T) {
	successfulRevertDeps(t)
	// The gate branch this run takes (a custom hosts file means no elevation is
	// needed) consults the system hosts file to decide whether the inherited
	// hosts entry has anything to undo. The default of
	// systemHostsUndoableWithoutElevationFn reads the REAL hosts file of the
	// machine (launcherCommon.UndoableWithoutElevation -> SystemHostsHoldsGameDomains
	// -> hosts.Path), so the test would only pass on a machine whose age2
	// domains are commented out. The seam is pinned here: the outcome is
	// deterministic on every machine, never a property of the machine it runs
	// on. saveCmdDeps also restores this var, so the test restores it
	// itself.
	orig := systemHostsUndoableWithoutElevationFn
	t.Cleanup(func() { systemHostsUndoableWithoutElevationFn = orig })
	// "nothing to undo": the hosts record is dropped (same outcome the real
	// check produced on the machine this test was written on).
	systemHostsUndoableWithoutElevationFn = func(values *launcherCommonCmd.RevertValues, kinds []journal.Kind) (undoable []journal.Kind, kept []journal.Kind) {
		return []journal.Kind{journal.KindHosts}, nil
	}
	seedJournal(t, "age2", journal.KindHosts, journal.KindHostFile)
	_, exitCode := runRevert([]string{"--game", "age2", "--ip", "--hostFilePath", filepath.Join(t.TempDir(), "hosts.txt")})
	if exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0", exitCode)
	}
	entries, err := openTempJournal(t).Undoable("")
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("journal after the revert holds %v, want it empty (the hosts ghost entry must not survive)", entries)
	}
}

// The conservative sibling of the test above: the same revert on a machine
// where the game's domains ARE still mapped in the system hosts file. The
// pinned seam answers "the domains ARE there" (nothing is undoable), so the
// hosts record must NOT be dropped: a lost entry is a change nobody ever
// undoes. With both tests the outcome holds on any machine, whatever its real
// hosts file contains.
func TestRunRevertCustomHostsFileKeepsTheInheritedHostsEntryWhenTheDomainsAreMapped(t *testing.T) {
	successfulRevertDeps(t)
	// Same reason as in TestRunRevertCustomHostsFileClearsInheritedHostsEntry:
	// the seam is pinned so the machine's real hosts file is never read.
	orig := systemHostsUndoableWithoutElevationFn
	t.Cleanup(func() { systemHostsUndoableWithoutElevationFn = orig })
	// "the domains are mapped": the hosts record is kept (the conservative
	// answer of launcherCommon.UndoableWithoutElevation for a real mapping).
	systemHostsUndoableWithoutElevationFn = func(values *launcherCommonCmd.RevertValues, kinds []journal.Kind) (undoable []journal.Kind, kept []journal.Kind) {
		return nil, []journal.Kind{journal.KindHosts}
	}
	seedJournal(t, "age2", journal.KindHosts, journal.KindHostFile)
	_, exitCode := runRevert([]string{"--game", "age2", "--ip", "--hostFilePath", filepath.Join(t.TempDir(), "hosts.txt")})
	if exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0: keeping a provably mapped record is not a failure", exitCode)
	}
	assertJournalKinds(t, "age2", journal.KindHosts)
}
