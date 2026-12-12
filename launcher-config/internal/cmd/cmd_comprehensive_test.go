package cmd

import (
	"bytes"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/common/executor/exec"
	launcherCommon "github.com/luskaner/ageServer/launcher-common"
	"github.com/luskaner/ageServer/launcher-common/journal"
	commonUserData "github.com/luskaner/ageServer/launcher-common/userData"
	"github.com/luskaner/ageServer/launcher-config/internal"
	"github.com/luskaner/ageServer/launcher-config/internal/userData"
)

// mockCACert implements caCertifier for tests.
type mockCACert struct {
	backupErr    error
	restoreErr   error
	restoreCerts []*x509.Certificate
	appendErr    error
}

func (m *mockCACert) Backup() error                         { return m.backupErr }
func (m *mockCACert) Restore() (error, []*x509.Certificate) { return m.restoreErr, m.restoreCerts }
func (m *mockCACert) Append(_ []*x509.Certificate) error    { return m.appendErr }

type mockFileInfo struct{ isDir bool }

func (m mockFileInfo) Name() string       { return "mock" }
func (m mockFileInfo) Size() int64        { return 0 }
func (m mockFileInfo) Mode() os.FileMode  { return 0755 }
func (m mockFileInfo) ModTime() time.Time { return time.Time{} }
func (m mockFileInfo) IsDir() bool        { return m.isDir }
func (m mockFileInfo) Sys() any           { return nil }

// saveCmdDeps saves all DI vars and restores on cleanup. It also points the
// journal at a per-test journal inside t.TempDir() by default: no test of this
// package may ever touch the real user journal (os.UserConfigDir). Tests that
// need to inspect that journal use openTempJournal (same directory, same file).
func saveCmdDeps(t *testing.T) {
	t.Helper()
	oldIsAdmin := isAdminFn
	oldConnect := connectAgentFn
	oldConnectRetries := connectAgentRetriesFn
	oldRunSetUp := runSetUpAdminFn
	oldRunRevert := runRevertAdminFn
	oldRunFlush := runFlushCacheAdminFn
	oldStartAgent := startAgentFn
	oldStopAgent := stopAgentIfNeededFn
	oldAgentRunning := configAdminAgentRunningFn
	oldRemoveCerts := removeUserCertsFn
	oldAddCerts := addUserCertsFn
	oldNewCACert := newCACertFn
	oldInitialize := initializeFn
	oldMetadata := metadataFn
	oldMetadataBackup := metadataBackupFn
	oldMetadataRestore := metadataRestoreFn
	oldBackupProfiles := backupProfilesFn
	oldRestoreProfiles := restoreProfilesFn
	oldAddHosts := addHostsFn
	oldAddApiHosts := addApiHostsFn
	oldAddRootHosts := addRootHostsFn
	oldBytesToCert := bytesToCertFn
	oldWriteAsPem := writeAsPemFn
	oldCreateFile := createFileFn
	oldRemoveFile := removeFileFn
	oldStat := statFn
	oldSupported := supportedGamesContainsFn
	oldJournalOpen := journalOpenFn
	oldJournalAppend := journalAppendFn
	oldJournalMarkApplied := journalMarkAppliedFn
	oldJournalRemove := journalRemoveFn
	oldNewSignalChan := newSignalChanFn
	// The revert's elevation-gate branch consults the system hosts file through
	// this seam (launcherCommon.UndoableWithoutElevation reads it): leaving the
	// production default would make a test read the REAL hosts file of the
	// machine, so it is saved and restored like every other dependency.
	oldSystemHostsUndoable := systemHostsUndoableWithoutElevationFn
	t.Cleanup(func() {
		isAdminFn = oldIsAdmin
		connectAgentFn = oldConnect
		connectAgentRetriesFn = oldConnectRetries
		runSetUpAdminFn = oldRunSetUp
		runRevertAdminFn = oldRunRevert
		runFlushCacheAdminFn = oldRunFlush
		startAgentFn = oldStartAgent
		stopAgentIfNeededFn = oldStopAgent
		configAdminAgentRunningFn = oldAgentRunning
		removeUserCertsFn = oldRemoveCerts
		addUserCertsFn = oldAddCerts
		newCACertFn = oldNewCACert
		initializeFn = oldInitialize
		metadataFn = oldMetadata
		metadataBackupFn = oldMetadataBackup
		metadataRestoreFn = oldMetadataRestore
		backupProfilesFn = oldBackupProfiles
		restoreProfilesFn = oldRestoreProfiles
		addHostsFn = oldAddHosts
		addApiHostsFn = oldAddApiHosts
		addRootHostsFn = oldAddRootHosts
		bytesToCertFn = oldBytesToCert
		writeAsPemFn = oldWriteAsPem
		createFileFn = oldCreateFile
		removeFileFn = oldRemoveFile
		statFn = oldStat
		supportedGamesContainsFn = oldSupported
		journalOpenFn = oldJournalOpen
		journalAppendFn = oldJournalAppend
		journalMarkAppliedFn = oldJournalMarkApplied
		journalRemoveFn = oldJournalRemove
		newSignalChanFn = oldNewSignalChan
		systemHostsUndoableWithoutElevationFn = oldSystemHostsUndoable
	})
	journalOpenFn = func() (*journal.Journal, error) { return openTempJournal(t), nil }
	// No test may reach the real config-admin-agent: the default here is "no
	// agent running" (the real check enumerates the machine's processes) and a
	// stubbed stop (the real one would stop a REAL running agent). Tests that
	// need an agent present override these two.
	configAdminAgentRunningFn = func() bool { return false }
	stopAgentIfNeededFn = func() bool { return true }
}

func failureResult() *exec.Result {
	return &exec.Result{Err: errors.New("exec failed"), ExitCode: 1}
}
func startAgentSuccessResult() *exec.Result {
	return &exec.Result{ExitCode: common.ErrSuccess, Pid: 1234}
}

var dummyCert = &x509.Certificate{Raw: []byte("dummy")}

// ---------------------------------------------------------------------------
// flushCache tests
// ---------------------------------------------------------------------------

func TestRunFlushCacheAdminSuccess(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	isAdminFn = func() bool { return true }
	runFlushCacheAdminFn = func(string, bool, bool) (error, int) { return nil, common.ErrSuccess }
	initializeFn = func(string) error { return nil }

	_, exitCode := runFlushCache([]string{"--flushIpCache"})
	if exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want %d", exitCode, common.ErrSuccess)
	}
}

func TestRunFlushCacheAdminFailure(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	isAdminFn = func() bool { return true }
	runFlushCacheAdminFn = func(string, bool, bool) (error, int) { return errors.New("admin failed"), 1 }
	initializeFn = func(string) error { return nil }

	_, exitCode := runFlushCache([]string{"--flushIpCache"})
	if exitCode != internal.ErrAdminSetup {
		t.Fatalf("exitCode = %d, want ErrAdminSetup %d", exitCode, internal.ErrAdminSetup)
	}
}

func TestRunFlushCacheAgentAlreadyStarted(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	isAdminFn = func() bool { return false }
	connectAgentFn = func() error { return nil } // already connected => agentStarted true
	initializeFn = func(string) error { return nil }

	_, exitCode := runFlushCache([]string{"--flushIpCache"})
	if exitCode != internal.ErrAgentAlreadyStarted {
		t.Fatalf("exitCode = %d, want ErrAgentAlreadyStarted %d", exitCode, internal.ErrAgentAlreadyStarted)
	}
}

func TestRunFlushCacheAgentStartFailure(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	isAdminFn = func() bool { return false }
	connectAgentFn = func() error { return errors.New("not connected") }
	startAgentFn = func(bool, bool) *exec.Result { return failureResult() }
	initializeFn = func(string) error { return nil }

	_, exitCode := runFlushCache([]string{"--flushIpCache"})
	if exitCode != internal.ErrStartAgent {
		t.Fatalf("exitCode = %d, want ErrStartAgent %d", exitCode, internal.ErrStartAgent)
	}
}

func TestRunFlushCacheAgentStartFailureNilResult(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	isAdminFn = func() bool { return false }
	connectAgentFn = func() error { return errors.New("not connected") }
	startAgentFn = func(bool, bool) *exec.Result { return &exec.Result{Err: errors.New("nil"), ExitCode: 1} }
	initializeFn = func(string) error { return nil }

	_, exitCode := runFlushCache([]string{"--flushIpCache"})
	if exitCode != internal.ErrStartAgent {
		t.Fatalf("exitCode = %d, want ErrStartAgent", exitCode)
	}
}

func TestRunFlushCacheAgentConnectVerifyFailure(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	isAdminFn = func() bool { return false }
	connectAgentFn = func() error { return errors.New("not connected") }
	startAgentFn = func(bool, bool) *exec.Result { return startAgentSuccessResult() }
	connectAgentRetriesFn = func() bool { return false }
	stopAgentIfNeededFn = func() bool { return true }
	initializeFn = func(string) error { return nil }

	_, exitCode := runFlushCache([]string{"--flushIpCache"})
	if exitCode != internal.ErrStartAgentVerify {
		t.Fatalf("exitCode = %d, want ErrStartAgentVerify %d", exitCode, internal.ErrStartAgentVerify)
	}
}

func TestRunFlushCacheAgentSuccess(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	isAdminFn = func() bool { return false }
	connectAgentFn = func() error { return errors.New("not connected") }
	startAgentFn = func(bool, bool) *exec.Result { return startAgentSuccessResult() }
	connectAgentRetriesFn = func() bool { return true }
	initializeFn = func(string) error { return nil }

	_, exitCode := runFlushCache([]string{"--flushIpCache", "--flushCertsCache"})
	if exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0", exitCode)
	}
}

func TestRunFlushCacheBothFlagsAdmin(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	isAdminFn = func() bool { return true }
	called := false
	runFlushCacheAdminFn = func(logRoot string, ips, certs bool) (error, int) {
		called = true
		if !ips || !certs {
			t.Error("expected both ips and certs true")
		}
		return nil, common.ErrSuccess
	}
	initializeFn = func(string) error { return nil }
	_, exitCode := runFlushCache([]string{"--flushIpCache", "--flushCertsCache"})
	if !called {
		t.Fatal("runFlushCacheAdminFn not called")
	}
	if exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0", exitCode)
	}
}

// ---------------------------------------------------------------------------
// stopAgent tests
// ---------------------------------------------------------------------------

func TestRunStopAgentCallsStop(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	called := false
	stopAgentIfNeededFn = func() bool { called = true; return true }
	_, exitCode := runStopAgent([]string{})
	if !called {
		t.Fatal("stopAgentIfNeededFn not called")
	}
	if exitCode != 0 {
		t.Fatalf("exitCode = %d, want 0", exitCode)
	}
}

// ---------------------------------------------------------------------------
// revert tests - flag parsing and early returns
// ---------------------------------------------------------------------------

func TestRunRevertAoE1DisablesMetadataAndCA(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	// AoE1 should force Metadata=false and RestoreCAStoreCert=false.
	// We trigger the full flow but mock everything to success, then check flags.
	supportedGamesContainsFn = func(string) bool { return true }
	statFn = func(string) (os.FileInfo, error) { return mockFileInfo{isDir: true}, nil }
	removeUserCertsFn = func() ([]*x509.Certificate, error) { return []*x509.Certificate{dummyCert}, nil }
	metadataRestoreFn = func(*commonUserData.Path) userData.Result {
		t.Error("metadata restore should not be attempted for AoE1")
		return userData.ResultDone
	}
	restoreProfilesFn = func(*commonUserData.Path, bool) userData.Result { return userData.ResultDone }
	newCACertFn = func(string, string) caCertifier {
		t.Error("the game's certificate store should not be restored for AoE1")
		return &mockCACert{}
	}
	initializeFn = func(string) error { return nil }
	// No admin elevation needed when no IPs/Certs
	_, exitCode := runRevert([]string{"--game", "age1", "--metadata"})
	if exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0", exitCode)
	}
	// Metadata is disabled for AoE1, so the flag is ignored and nothing runs.
	assertNoJournalEntries(t)
}

func TestRunRevertAoE4DisablesCA(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	supportedGamesContainsFn = func(string) bool { return true }
	statFn = func(string) (os.FileInfo, error) { return mockFileInfo{isDir: true}, nil }
	removeUserCertsFn = func() ([]*x509.Certificate, error) { return []*x509.Certificate{dummyCert}, nil }
	metadataRestoreFn = func(*commonUserData.Path) userData.Result { return userData.ResultDone }
	restoreProfilesFn = func(*commonUserData.Path, bool) userData.Result { return userData.ResultDone }
	newCACertFn = func(string, string) caCertifier {
		t.Error("the game's certificate store should not be restored for AoE4")
		return &mockCACert{}
	}
	initializeFn = func(string) error { return nil }
	// Age4 with --caStoreCert should have it disabled, so no gamePath needed.
	_, exitCode := runRevert([]string{"--game", "age4", "--caStoreCert", "--gamePath", ""})
	// Should not require gamePath because flag disabled
	if exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0, revert should skip CA for age4", exitCode)
	}
	assertNoJournalEntries(t)
}

func TestRunRevertInvalidGame(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	supportedGamesContainsFn = func(string) bool { return false }
	metadataRestoreFn = func(*commonUserData.Path) userData.Result {
		t.Error("metadata restore should not be attempted for an unsupported game")
		return userData.ResultDone
	}
	initializeFn = func(string) error { return nil }
	seedJournal(t, "age2", journal.KindMetadata)
	_, exitCode := runRevert([]string{"--game", "age2", "--metadata"})
	if exitCode != launcherCommon.ErrInvalidGame {
		t.Fatalf("exitCode = %d, want ErrInvalidGame %d", exitCode, launcherCommon.ErrInvalidGame)
	}
	// The failed metadata step conserves its entry for the next revert.
	assertJournalKinds(t, "age2", journal.KindMetadata)
}

// A data path that stats as a non-directory is a configuration error the
// metadata/profiles steps report as ErrInvalidDataPath. A data path that does
// not exist at all is instead a successful no-op (see
// TestRunRevertMissingDataPathIsNoOpSuccess in revert_journal_test.go).
func TestRunRevertNonDirectoryDataPath(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	supportedGamesContainsFn = func(string) bool { return true }
	statFn = func(string) (os.FileInfo, error) { return mockFileInfo{isDir: false}, nil }
	metadataRestoreFn = func(*commonUserData.Path) userData.Result {
		t.Error("metadata restore should not be attempted under a non-directory data path")
		return userData.ResultDone
	}
	initializeFn = func(string) error { return nil }
	seedJournal(t, "age2", journal.KindMetadata)
	_, exitCode := runRevert([]string{"--game", "age2", "--metadata"})
	if exitCode != internal.ErrInvalidDataPath {
		t.Fatalf("exitCode = %d, want ErrInvalidDataPath %d", exitCode, internal.ErrInvalidDataPath)
	}
	assertJournalKinds(t, "age2", journal.KindMetadata)
}

func TestRunRevertRemoveUserCertFailure(t *testing.T) {
	if runtime.GOOS == "linux" {
		t.Skip("the user certificate store is not used on Linux")
	}
	resetCmdState(t)
	saveCmdDeps(t)
	supportedGamesContainsFn = func(string) bool { return true }
	statFn = func(string) (os.FileInfo, error) { return mockFileInfo{isDir: true}, nil }
	removeUserCertsFn = func() ([]*x509.Certificate, error) { return nil, errors.New("fail") }
	initializeFn = func(string) error { return nil }
	seedJournal(t, "age2", journal.KindUserCert)
	_, exitCode := runRevert([]string{"--game", "age2", "--userCert"})
	if exitCode != internal.ErrUserCertRemove {
		t.Fatalf("exitCode = %d, want ErrUserCertRemove %d", exitCode, internal.ErrUserCertRemove)
	}
	assertJournalKinds(t, "age2", journal.KindUserCert)
}

func TestRunRevertMetadataRestoreFailure(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	supportedGamesContainsFn = func(string) bool { return true }
	statFn = func(string) (os.FileInfo, error) { return mockFileInfo{isDir: true}, nil }
	metadataRestoreFn = func(*commonUserData.Path) userData.Result { return userData.ResultFailed }
	initializeFn = func(string) error { return nil }
	seedJournal(t, "age2", journal.KindMetadata)
	_, exitCode := runRevert([]string{"--game", "age2", "--metadata", "--dataPath", t.TempDir()})
	if exitCode != internal.ErrMetadataRestore {
		t.Fatalf("exitCode = %d, want ErrMetadataRestore %d", exitCode, internal.ErrMetadataRestore)
	}
	assertJournalKinds(t, "age2", journal.KindMetadata)
}

func TestRunRevertProfilesRestoreFailure(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	supportedGamesContainsFn = func(string) bool { return true }
	statFn = func(string) (os.FileInfo, error) { return mockFileInfo{isDir: true}, nil }
	metadataRestoreFn = func(*commonUserData.Path) userData.Result { return userData.ResultDone }
	restoreProfilesFn = func(*commonUserData.Path, bool) userData.Result { return userData.ResultFailed }
	initializeFn = func(string) error { return nil }
	seedJournal(t, "age2", journal.KindProfiles)
	_, exitCode := runRevert([]string{"--game", "age2", "--profiles", "--dataPath", t.TempDir()})
	if exitCode != internal.ErrProfilesRestore {
		t.Fatalf("exitCode = %d, want ErrProfilesRestore %d", exitCode, internal.ErrProfilesRestore)
	}
	assertJournalKinds(t, "age2", journal.KindProfiles)
}

func TestRunRevertGamePathMissing(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	supportedGamesContainsFn = func(string) bool { return true }
	statFn = func(string) (os.FileInfo, error) { return mockFileInfo{isDir: true}, nil }
	newCACertFn = func(string, string) caCertifier {
		t.Error("the game's certificate store must not be touched without a game path")
		return &mockCACert{}
	}
	initializeFn = func(string) error { return nil }
	seedJournal(t, "age2", journal.KindGameCACert)
	_, exitCode := runRevert([]string{"--game", "age2", "--caStoreCert"})
	if exitCode != internal.ErrGamePathMissing {
		t.Fatalf("exitCode = %d, want ErrGamePathMissing %d", exitCode, internal.ErrGamePathMissing)
	}
	assertJournalKinds(t, "age2", journal.KindGameCACert)
}

func TestRunRevertGameCertRestoreFailure(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	supportedGamesContainsFn = func(string) bool { return true }
	statFn = func(string) (os.FileInfo, error) { return mockFileInfo{isDir: true}, nil }
	newCACertFn = func(string, string) caCertifier { return &mockCACert{restoreErr: errors.New("restore fail")} }
	initializeFn = func(string) error { return nil }
	seedJournal(t, "age2", journal.KindGameCACert)
	_, exitCode := runRevert([]string{"--game", "age2", "--caStoreCert", "--gamePath", "/tmp"})
	if exitCode != internal.ErrGameCertRestore {
		t.Fatalf("exitCode = %d, want ErrGameCertRestore %d", exitCode, internal.ErrGameCertRestore)
	}
	assertJournalKinds(t, "age2", journal.KindGameCACert)
}

func TestRunRevertAdminSuccess(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	supportedGamesContainsFn = func(string) bool { return true }
	statFn = func(string) (os.FileInfo, error) { return mockFileInfo{isDir: true}, nil }
	isAdminFn = func() bool { return true }
	connectAgentFn = func() error { return errors.New("not connected") }
	runRevertAdminFn = func(string, bool, bool, bool) (error, int) { return nil, common.ErrSuccess }
	stopAgentIfNeededFn = func() bool { return true }
	initializeFn = func(string) error { return nil }
	removeFileFn = func(string) error { return nil }
	seedJournal(t, "age2", journal.KindHosts, journal.KindMetadata)
	_, exitCode := runRevert([]string{"--game", "age2", "--ip"})
	if exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0", exitCode)
	}
	// Only the kinds the admin step undid are removed; the rest of the journal
	// is untouched.
	assertJournalKinds(t, "age2", journal.KindMetadata)
}

func TestRunRevertAdminFailure(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	supportedGamesContainsFn = func(string) bool { return true }
	statFn = func(string) (os.FileInfo, error) { return mockFileInfo{isDir: true}, nil }
	isAdminFn = func() bool { return true }
	connectAgentFn = func() error { return errors.New("not connected") }
	runRevertAdminFn = func(string, bool, bool, bool) (error, int) { return errors.New("fail"), 1 }
	metadataRestoreFn = func(*commonUserData.Path) userData.Result { return userData.ResultDone } // to avoid early
	restoreProfilesFn = func(*commonUserData.Path, bool) userData.Result { return userData.ResultDone }
	removeUserCertsFn = func() ([]*x509.Certificate, error) { return []*x509.Certificate{dummyCert}, nil }
	newCACertFn = func(string, string) caCertifier { return &mockCACert{} }
	initializeFn = func(string) error { return nil }
	// Trigger admin path via --ip (requires admin)
	// But we also need to ensure RemoveAll false, so RevertRequiresAdminElevationValues returns true for IPs
	seedJournal(t, "age2", journal.KindHosts)
	_, exitCode := runRevert([]string{"--game", "age2", "--ip"})
	if exitCode != internal.ErrAdminRevert {
		t.Fatalf("exitCode = %d, want ErrAdminRevert %d", exitCode, internal.ErrAdminRevert)
	}
	// The failed admin step conserves the kind it was asked to undo.
	assertJournalKinds(t, "age2", journal.KindHosts)
}

// Regression: the 'config-admin-agent' shutdown used to be the last statement
// of the happy path, so the ErrAdminRevert early return above leaked an
// elevated process that only the user could kill.
func TestRunRevertAdminFailureStopsAgent(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	supportedGamesContainsFn = func(string) bool { return true }
	isAdminFn = func() bool { return true }
	connectAgentFn = func() error { return errors.New("not connected") }
	runRevertAdminFn = func(string, bool, bool, bool) (error, int) { return errors.New("fail"), 1 }
	newCACertFn = func(string, string) caCertifier { return &mockCACert{} }
	initializeFn = func(string) error { return nil }
	configAdminAgentRunningFn = func() bool { return true }
	stopped := false
	stopAgentIfNeededFn = func() bool { stopped = true; return true }

	if _, exitCode := runRevert([]string{"--game", "age2", "--ip"}); exitCode != internal.ErrAdminRevert {
		t.Fatalf("exitCode = %d, want ErrAdminRevert %d", exitCode, internal.ErrAdminRevert)
	}
	if !stopped {
		t.Error("config-admin-agent was left running after a failed revert")
	}
}

// Regression: the stop was gated on agentConnected, which is only allocated
// inside the "revert needs elevation" branch. A running agent was therefore
// never stopped for configs using a custom hosts/cert file.
func TestRunRevertStopsAgentWithoutAdminElevation(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	isAdminFn = func() bool { return true }
	connectAgentFn = func() error { return errors.New("not connected") }
	initializeFn = func(string) error { return nil }
	configAdminAgentRunningFn = func() bool { return true }
	stopped := false
	stopAgentIfNeededFn = func() bool { stopped = true; return true }

	// No --ip and no --certs, so RevertRequiresAdminElevationValues is false.
	if _, exitCode := runRevert([]string{"--game", "age2"}); exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0", exitCode)
	}
	if !stopped {
		t.Error("config-admin-agent was left running although the revert needed no elevation")
	}
}

// No agent running means nothing to stop: the revert must not touch the IPC.
func TestRunRevertDoesNotStopAbsentAgent(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	isAdminFn = func() bool { return true }
	connectAgentFn = func() error { return errors.New("not connected") }
	runRevertAdminFn = func(string, bool, bool, bool) (error, int) { return nil, common.ErrSuccess }
	initializeFn = func(string) error { return nil }
	configAdminAgentRunningFn = func() bool { return false }
	stopAgentIfNeededFn = func() bool { t.Error("stopped an agent that was not running"); return true }

	if _, exitCode := runRevert([]string{"--game", "age2", "--ip"}); exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0", exitCode)
	}
}

// A revert that succeeded but could not stop the agent must report it, so the
// caller does not record the cleanup as done.
func TestRunRevertStopAgentFailureIsReported(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	isAdminFn = func() bool { return true }
	connectAgentFn = func() error { return nil }
	runRevertAdminFn = func(string, bool, bool, bool) (error, int) { return nil, common.ErrSuccess }
	initializeFn = func(string) error { return nil }
	configAdminAgentRunningFn = func() bool { return true }
	stopAgentIfNeededFn = func() bool { return false }

	if _, exitCode := runRevert([]string{"--game", "age2", "--ip"}); exitCode != internal.ErrRevertStopAgent {
		t.Fatalf("exitCode = %d, want ErrRevertStopAgent %d", exitCode, internal.ErrRevertStopAgent)
	}
}

// A stop failure must not mask an earlier, more specific failure.
func TestRunRevertStopAgentFailureKeepsOriginalExitCode(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	isAdminFn = func() bool { return true }
	connectAgentFn = func() error { return nil }
	runRevertAdminFn = func(string, bool, bool, bool) (error, int) { return errors.New("fail"), 1 }
	newCACertFn = func(string, string) caCertifier { return &mockCACert{} }
	initializeFn = func(string) error { return nil }
	configAdminAgentRunningFn = func() bool { return true }
	stopAgentIfNeededFn = func() bool { return false }

	if _, exitCode := runRevert([]string{"--game", "age2", "--ip"}); exitCode != internal.ErrAdminRevert {
		t.Fatalf("exitCode = %d, want the original ErrAdminRevert %d", exitCode, internal.ErrAdminRevert)
	}
}

// The key file is a temporary file the launcher created for the client, so the
// revert is the only thing that knows to remove it once the game is gone.
func TestRunRevertRemovesSigningKeyFile(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	initializeFn = func(string) error { return nil }
	configAdminAgentRunningFn = func() bool { return false }

	path := filepath.Join(t.TempDir(), "sigkey.der")
	if err := os.WriteFile(path, []byte("key"), 0600); err != nil {
		t.Fatal(err)
	}
	seedJournal(t, "age2", journal.KindSigKeyFile)

	if _, exitCode := runRevert([]string{"--game", "age2", "--sigKeyFilePath", path}); exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0", exitCode)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("signing key file survived the revert: %v", err)
	}
	// The successful removal clears the sigKeyFile entry from the journal.
	assertJournalKinds(t, "age2")
}

func TestRunRevertRemoveAllSuccess(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	supportedGamesContainsFn = func(string) bool { return true }
	statFn = func(string) (os.FileInfo, error) { return mockFileInfo{isDir: true}, nil }
	removeUserCertsFn = func() ([]*x509.Certificate, error) { return []*x509.Certificate{dummyCert}, nil }
	metadataRestoreFn = func(*commonUserData.Path) userData.Result { return userData.ResultDone }
	restoreProfilesFn = func(*commonUserData.Path, bool) userData.Result { return userData.ResultDone }
	newCACertFn = func(string, string) caCertifier { return &mockCACert{} }
	isAdminFn = func() bool { return true }
	connectAgentFn = func() error { return errors.New("not connected") }
	runRevertAdminFn = func(string, bool, bool, bool) (error, int) { return nil, common.ErrSuccess }
	stopAgentIfNeededFn = func() bool { return true }
	removeFileFn = func(string) error { return nil }
	initializeFn = func(string) error { return nil }
	seedJournal(t, "age2", journal.KindHosts, journal.KindLocalCert, journal.KindMetadata, journal.KindProfiles, journal.KindGameCACert)
	// RemoveAll triggers all flags
	_, exitCode := runRevert([]string{"--game", "age2", "--all", "--dataPath", "/tmp", "--gamePath", "/tmp"})
	if exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0", exitCode)
	}
	// A fully successful revert clears the journal of the game.
	assertJournalKinds(t, "age2")
}

// ---------------------------------------------------------------------------
// setUp tests
// ---------------------------------------------------------------------------

func TestRunSetUpAoE1DisablesMetadataAndCA(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	// AoE1 should force Metadata false and AddCACertData nil even if passed.
	// We pass --metadata and --caStoreCert, but they should be ignored.
	supportedGamesContainsFn = func(string) bool { return true }
	statFn = func(string) (os.FileInfo, error) { return mockFileInfo{isDir: true}, nil }
	initializeFn = func(string) error { return nil }
	bytesToCertFn = func([]byte) *x509.Certificate { return dummyCert }
	addUserCertsFn = func([]*x509.Certificate) error { return nil }
	metadataBackupFn = func(*commonUserData.Path) userData.Result {
		t.Error("metadata backup should not be called for AoE1")
		return userData.ResultDone
	}
	backupProfilesFn = func(*commonUserData.Path) userData.Result {
		t.Error("profiles backup should not be called unless requested")
		return userData.ResultDone
	}
	newCACertFn = func(string, string) caCertifier {
		t.Error("newCACert should not be called for AoE1")
		return &mockCACert{}
	}
	// Use non-admin path with no IP/cert to avoid admin call
	_, exitCode := runSetUp([]string{"--game", "age1"})
	if exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0", exitCode)
	}
}

func TestRunSetUpAoE4DisablesCA(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	supportedGamesContainsFn = func(string) bool { return true }
	statFn = func(string) (os.FileInfo, error) { return mockFileInfo{isDir: true}, nil }
	initializeFn = func(string) error { return nil }
	// AoE4 should disable AddCACertData
	newCACertFn = func(string, string) caCertifier {
		t.Error("newCACert should not be called for AoE4")
		return &mockCACert{}
	}
	_, exitCode := runSetUp([]string{"--game", "age4"})
	if exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0", exitCode)
	}
}

func TestRunSetUpInvalidGame(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	supportedGamesContainsFn = func(string) bool { return false }
	initializeFn = func(string) error { return nil }
	_, exitCode := runSetUp([]string{"--game", "age2", "--metadata"})
	if exitCode != launcherCommon.ErrInvalidGame {
		t.Fatalf("exitCode = %d, want ErrInvalidGame %d", exitCode, launcherCommon.ErrInvalidGame)
	}
}

func TestRunSetUpInvalidDataPath(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	supportedGamesContainsFn = func(string) bool { return true }
	statFn = func(string) (os.FileInfo, error) { return nil, os.ErrNotExist }
	initializeFn = func(string) error { return nil }
	_, exitCode := runSetUp([]string{"--game", "age2", "--metadata"})
	if exitCode != internal.ErrInvalidDataPath {
		t.Fatalf("exitCode = %d, want ErrInvalidDataPath", exitCode)
	}
}

func TestRunSetUpMissingLocalCertData(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	supportedGamesContainsFn = func(string) bool { return true }
	initializeFn = func(string) error { return nil }
	_, exitCode := runSetUp([]string{"--game", "age2", "--certFilePath", "/tmp/cert.pem"})
	if exitCode != internal.ErrMissingLocalCertData {
		t.Fatalf("exitCode = %d, want ErrMissingLocalCertData", exitCode)
	}
}

func TestRunSetUpUserCertParseFailure(t *testing.T) {
	if runtime.GOOS == "linux" {
		t.Skip("the user certificate store is not used on Linux")
	}
	successfulSetupDeps(t)
	bytesToCertFn = func([]byte) *x509.Certificate { return nil }
	encoded := "dGVzdA==" // base64 "test"
	_, exitCode := runSetUp([]string{"--game", "age2", "--userCert", encoded})
	if exitCode != internal.ErrUserCertAddParse {
		t.Fatalf("exitCode = %d, want ErrUserCertAddParse %d", exitCode, internal.ErrUserCertAddParse)
	}
	// The step owns its atomicity: its pending entry is removed.
	assertNoJournalEntries(t)
}

func TestRunSetUpUserCertAddFailure(t *testing.T) {
	if runtime.GOOS == "linux" {
		t.Skip("the user certificate store is not used on Linux")
	}
	successfulSetupDeps(t)
	forbidCompensation(t)
	addUserCertsFn = func([]*x509.Certificate) error { return errors.New("add fail") }
	encoded := "dGVzdA=="
	_, exitCode := runSetUp([]string{"--game", "age2", "--userCert", encoded})
	if exitCode != internal.ErrUserCertAdd {
		t.Fatalf("exitCode = %d, want ErrUserCertAdd %d", exitCode, internal.ErrUserCertAdd)
	}
	// The step owns its atomicity: its pending entry is removed and nothing is
	// compensated (forbidCompensation fails the test if it were).
	assertNoJournalEntries(t)
}

func TestRunSetUpMetadataBackupFailure(t *testing.T) {
	successfulSetupDeps(t)
	forbidCompensation(t)
	metadataBackupFn = func(*commonUserData.Path) userData.Result { return userData.ResultFailed }
	_, exitCode := runSetUp([]string{"--game", "age2", "--metadata", "--dataPath", "/tmp"})
	if exitCode != internal.ErrMetadataBackup {
		t.Fatalf("exitCode = %d, want ErrMetadataBackup %d", exitCode, internal.ErrMetadataBackup)
	}
	// The metadata backup is not atomic, so its pending entry is CONSERVED for
	// the revert (see TestRunSetUpMetadataBackupFailureKeepsPendingEntry), and
	// nothing is compensated (forbidCompensation fails the test if it were).
	entries, err := openTempJournal(t).Undoable("age2")
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	if len(entries) != 1 || entries[0].Kind != journal.KindMetadata || entries[0].State != journal.StatePending {
		t.Fatalf("journal = %v, want exactly one pending metadata entry", entries)
	}
}

func TestRunSetUpProfilesBackupFailure(t *testing.T) {
	successfulSetupDeps(t)
	forbidCompensation(t)
	backupProfilesFn = func(*commonUserData.Path) userData.Result { return userData.ResultFailed }
	_, exitCode := runSetUp([]string{"--game", "age2", "--profiles", "--dataPath", "/tmp"})
	if exitCode != internal.ErrProfilesBackup {
		t.Fatalf("exitCode = %d, want ErrProfilesBackup", exitCode)
	}
	// The profiles backup is fail-fast, not atomic: the pending entry is
	// CONSERVED for the revert (see
	// TestRunSetUpProfilesBackupFailureKeepsPendingEntry) and nothing is
	// compensated.
	entries, err := openTempJournal(t).Undoable("age2")
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	if len(entries) != 1 || entries[0].Kind != journal.KindProfiles || entries[0].State != journal.StatePending {
		t.Fatalf("journal = %v, want exactly one pending profiles entry", entries)
	}
}

func TestRunSetUpGamePathMissing(t *testing.T) {
	successfulSetupDeps(t)
	encoded := "dGVzdA=="
	_, exitCode := runSetUp([]string{"--game", "age2", "--caStoreCert", encoded})
	if exitCode != internal.ErrGamePathMissing {
		t.Fatalf("exitCode = %d, want ErrGamePathMissing %d", exitCode, internal.ErrGamePathMissing)
	}
}

func TestRunSetUpGameCertParseFailure(t *testing.T) {
	successfulSetupDeps(t)
	bytesToCertFn = func([]byte) *x509.Certificate { return nil }
	encoded := "dGVzdA=="
	_, exitCode := runSetUp([]string{"--game", "age2", "--caStoreCert", encoded, "--gamePath", "/tmp"})
	if exitCode != internal.ErrGameCertAddParse {
		t.Fatalf("exitCode = %d, want ErrGameCertAddParse %d", exitCode, internal.ErrGameCertAddParse)
	}
}

func TestRunSetUpGameCertBackupFailure(t *testing.T) {
	successfulSetupDeps(t)
	newCACertFn = func(string, string) caCertifier { return &mockCACert{backupErr: errors.New("backup fail")} }
	encoded := "dGVzdA=="
	_, exitCode := runSetUp([]string{"--game", "age2", "--caStoreCert", encoded, "--gamePath", "/tmp"})
	if exitCode != internal.ErrGameCertBackup {
		t.Fatalf("exitCode = %d, want ErrGameCertBackup %d", exitCode, internal.ErrGameCertBackup)
	}
}

func TestRunSetUpGameCertAppendFailure(t *testing.T) {
	successfulSetupDeps(t)
	gameCert := &countingCACert{appendErr: errors.New("append fail")}
	newCACertFn = func(string, string) caCertifier { return gameCert }
	encoded := "dGVzdA=="
	_, exitCode := runSetUp([]string{"--game", "age2", "--caStoreCert", encoded, "--gamePath", "/tmp"})
	if exitCode != internal.ErrGameCertAdd {
		t.Fatalf("exitCode = %d, want ErrGameCertAdd %d", exitCode, internal.ErrGameCertAdd)
	}
	// The step itself restores the backup it took (its internal atomicity), so
	// the global compensation entry points are never reached and its pending
	// entry is removed.
	if gameCert.backupCalls != 1 {
		t.Errorf("game store backup calls = %d, want 1", gameCert.backupCalls)
	}
	if gameCert.restoreCalls == 0 {
		t.Error("the gameCACert step must restore the game's store backup itself when its append fails")
	}
	entries, err := openTempJournal(t).Undoable("age2")
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	for _, entry := range entries {
		if entry.Kind == journal.KindGameCACert {
			t.Fatalf("the failed gameCACert step left its entry behind: %v", entries)
		}
	}
}

func TestRunSetUpHostsAddFailure(t *testing.T) {
	successfulSetupDeps(t)
	forbidCompensation(t)
	addHostsFn = func(net.IP, string, string, string, bool, func() *exec.Result) (bool, error) {
		return false, errors.New("hosts fail")
	}
	_, exitCode := runSetUp([]string{"--game", "age2", "--ip", "127.0.0.2", "--hostFilePath", "/tmp/hosts"})
	if exitCode != internal.ErrHostsAdd {
		t.Fatalf("exitCode = %d, want ErrHostsAdd %d", exitCode, internal.ErrHostsAdd)
	}
	// The hosts step with a custom hosts file touches no system hosts file, so
	// the only change it may have made is the custom one: the pending entry of
	// the file it may have written is conserved, and no hosts entry exists.
	entries, err := openTempJournal(t).Undoable("age2")
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("journal after the failed hosts step = %v, want only the pending hostFile entry", entries)
	}
	if entries[0].Kind != journal.KindHostFile {
		t.Fatalf("journal after the failed hosts step = %v, want only the hostFile entry", entries)
	}
	if entries[0].State != journal.StatePending {
		t.Errorf("%s entry state = %s, want pending", entries[0].Kind, entries[0].State)
	}
	if entries[0].Params[journal.ParamPath] != "/tmp/hosts" {
		t.Errorf("hostFile entry params = %v, want path /tmp/hosts", entries[0].Params)
	}
}

func TestRunSetUpCertFileCreateFailure(t *testing.T) {
	successfulSetupDeps(t)
	forbidCompensation(t)
	// The step may clean up its own half-written file through this seam.
	removeFileFn = func(string) error { return nil }
	createFileFn = func(string) (*os.File, error) { return nil, errors.New("create fail") }
	// Need localCert data for file creation path trigger
	encodedLocal := "dGVzdA==" // "test"
	_, exitCode := runSetUp([]string{"--game", "age2", "--certFilePath", "/tmp/cert.pem", "--localCert", encodedLocal})
	if exitCode != internal.ErrUserCertAdd {
		t.Fatalf("exitCode = %d, want ErrUserCertAdd", exitCode)
	}
	// The step owns its atomicity: its pending entry is removed. The run stops
	// here, so the admin step is never reached.
	assertNoJournalEntries(t)
}

func TestRunSetUpMissingSigKeyData(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	initializeFn = func(string) error { return nil }
	_, exitCode := runSetUp([]string{"--game", "age2", "--sigKeyFilePath", filepath.Join(t.TempDir(), "sigkey.der")})
	if exitCode != internal.ErrMissingSigKeyData {
		t.Fatalf("exitCode = %d, want ErrMissingSigKeyData", exitCode)
	}
}

// The signing key is served as DER and has to reach the file byte for byte: the
// client replaces the key it trusts with this file's contents, so a PEM wrapper
// or any re-encoding would make it verify against something the server never
// signed with.
func TestRunSetUpSavesSigningKeyFile(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	initializeFn = func(string) error { return nil }
	path := filepath.Join(t.TempDir(), "sigkey.der")
	data := []byte{0x30, 0x82, 0x01, 0x0a, 0x02}
	_, exitCode := runSetUp([]string{
		"--game", "age2",
		"--sigKeyFilePath", path,
		"--sigKeyData", base64.StdEncoding.EncodeToString(data),
	})
	if exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0", exitCode)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("key file: %v", err)
	}
	if !bytes.Equal(got, data) {
		t.Fatalf("key file = %v, want %v", got, data)
	}
}

func TestRunSetUpAdminSuccessViaAgent(t *testing.T) {
	successfulSetupDeps(t)
	connectAgentFn = func() error { return nil } // agent connected
	gotCanUseInternet := true
	runSetUpAdminFn = func(_ string, _ string, _ net.IP, _ bool, _ []byte, canUseInternet bool, _ bool, _ bool) (error, int) {
		gotCanUseInternet = canUseInternet
		return nil, common.ErrSuccess
	}
	_, exitCode := runSetUp([]string{"--game", "age2", "--ip", "127.0.0.2", "--internet=false"})
	if exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0", exitCode)
	}
	if gotCanUseInternet {
		t.Error("canUseInternet should be forwarded as false to runSetUpAdminFn")
	}
	// A successful admin run records (and promotes) the entries its result maps
	// to: here only the hosts were requested.
	entries, err := openTempJournal(t).Undoable("age2")
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	if len(entries) != 1 || entries[0].Kind != journal.KindHosts || entries[0].State != journal.StateApplied {
		t.Fatalf("journal after the successful admin run = %v, want one applied hosts entry", entries)
	}
}

func TestRunSetUpAdminFailureViaAgent(t *testing.T) {
	successfulSetupDeps(t)
	connectAgentFn = func() error { return nil } // agent connected
	runSetUpAdminFn = func(string, string, net.IP, bool, []byte, bool, bool, bool) (error, int) {
		return errors.New("admin fail"), 1
	}
	_, exitCode := runSetUp([]string{"--game", "age2", "--ip", "127.0.0.2"})
	if exitCode != internal.ErrAdminSetup {
		t.Fatalf("exitCode = %d, want ErrAdminSetup %d", exitCode, internal.ErrAdminSetup)
	}
	// The raw code 1 is none of the known admin codes, so the mapping is
	// conservative: the hosts the run asked for stay recorded, and nothing is
	// compensated.
	entries, err := openTempJournal(t).Undoable("age2")
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	if len(entries) != 1 || entries[0].Kind != journal.KindHosts {
		t.Fatalf("journal after the failed admin run = %v, want one hosts entry", entries)
	}
}

func TestRunSetUpSuccessMinimal(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	supportedGamesContainsFn = func(string) bool { return true }
	initializeFn = func(string) error { return nil }
	// Minimal setup with no optional features should succeed
	_, exitCode := runSetUp([]string{"--game", "age2"})
	if exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0", exitCode)
	}
}

// Regression: with a separate API server and a custom hosts file, the root
// pass must only map the root domains — the API pass has already written its
// half into the same file, and mapping every domain again would rewrite the
// API entries with the root server's address.
func TestRunSetUpRootOnlyHostFilePathMapsRootHalfOnly(t *testing.T) {
	successfulSetupDeps(t)
	forbidCompensation(t)
	var calledAll, calledApi, calledRoot bool
	var gotIp net.IP
	var gotHostFilePath string
	addHostsFn = func(net.IP, string, string, string, bool, func() *exec.Result) (bool, error) {
		calledAll = true
		return true, nil
	}
	addApiHostsFn = func(net.IP, string, string, string, bool, func() *exec.Result) (bool, error) {
		calledApi = true
		return true, nil
	}
	addRootHostsFn = func(ip net.IP, _ string, hostFilePath string, _ string, _ bool, _ func() *exec.Result) (bool, error) {
		calledRoot = true
		gotIp = ip
		gotHostFilePath = hostFilePath
		return true, nil
	}
	hostFilePath := filepath.Join(t.TempDir(), "hosts")
	_, exitCode := runSetUp([]string{
		"--game", "age2",
		"--ip", "127.0.0.2",
		"--rootOnly",
		"--hostFilePath", hostFilePath,
	})
	if exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0", exitCode)
	}
	if calledAll || calledApi {
		t.Error("root-only pass must not map the whole set or the API half")
	}
	if !calledRoot {
		t.Fatal("root-only pass must map the root domains")
	}
	if !gotIp.Equal(net.IPv4(127, 0, 0, 2).To4()) {
		t.Errorf("mapped IP = %v, want 127.0.0.2", gotIp)
	}
	if gotHostFilePath != hostFilePath {
		t.Errorf("hostFilePath = %q, want %q", gotHostFilePath, hostFilePath)
	}
}
