package cmd

import (
	"crypto/x509"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/launcher-common/journal"
	commonUserData "github.com/luskaner/ageServer/launcher-common/userData"
	"github.com/luskaner/ageServer/launcher-config/internal"
	"github.com/luskaner/ageServer/launcher-config/internal/userData"
)

// The old per-helper tests of setUp.go's compensation helpers
// (removeUserCert, restoreMetadata, restoreProfiles, restoreGameCert) are gone
// with undoSetUp itself; the replacement semantics (a failing step is not
// compensated and the journal records what did run) is covered by
// TestRunSetUpDoesNotCompensateFailedSteps below and by the tests of
// setUp_journal_test.go.

// withOsArgs points os.Args at args for the duration of the test: Execute
// reads os.Args[1:], which under `go test` holds the test framework's own
// flags. os.Args is process-local state restored on cleanup, not machine
// state. There is no t.Parallel in this package, so the swap is race free.
func withOsArgs(t *testing.T, args ...string) {
	t.Helper()
	oldArgs := os.Args
	oldVersion := Version
	t.Cleanup(func() {
		os.Args = oldArgs
		Version = oldVersion
	})
	os.Args = append([]string{"launcher-config.test"}, args...)
}

// Replaces the old TestUndoSetUpAllBranches: there is no global compensation
// anymore, so a failing step leaves the earlier steps applied in the journal
// and nothing is undone.
func TestRunSetUpDoesNotCompensateFailedSteps(t *testing.T) {
	successfulSetupDeps(t)
	forbidCompensation(t)
	backupProfilesFn = func(*commonUserData.Path) userData.Result { return userData.ResultFailed }
	_, exitCode := runSetUp([]string{"--game", "age2", "--metadata", "--profiles", "--dataPath", "data"})
	if exitCode != internal.ErrProfilesBackup {
		t.Fatalf("exitCode = %d, want ErrProfilesBackup %d", exitCode, internal.ErrProfilesBackup)
	}
	entries, err := openTempJournal(t).Undoable("age2")
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	// The applied metadata entry is untouched and the failed profiles backup
	// CONSERVES its pending entry: the backup is fail-fast, so the profiles it
	// already moved stay moved and the record is what makes the revert ask for
	// them (see setUp_journal_test.go). Nothing is compensated.
	if len(entries) != 2 {
		t.Fatalf("journal after the failed run = %v, want the applied metadata entry and the conserved pending profiles entry", entries)
	}
	if !slices.ContainsFunc(entries, func(entry journal.Entry) bool {
		return entry.Kind == journal.KindMetadata && entry.State == journal.StateApplied
	}) {
		t.Fatalf("journal after the failed run = %v, want the applied metadata entry", entries)
	}
	if !slices.ContainsFunc(entries, func(entry journal.Entry) bool {
		return entry.Kind == journal.KindProfiles && entry.State == journal.StatePending
	}) {
		t.Fatalf("journal after the failed run = %v, want the conserved pending profiles entry", entries)
	}
}

// The old compensation-branch tests (TestUndoRevertBranches and the per-helper
// tests of revert.go's addUserCerts/backupMetadata/backupProfiles/addCaCerts)
// are gone with undoRevert itself. The replacement semantics — a failing step
// conserves its journal entries, a successful one removes them, nothing is
// ever re-applied — is covered by the tests of revert_journal_test.go and by
// the runRevert tests of cmd_comprehensive_test.go.

// Execute wires the four commands into the root flag set and then defers to
// it: an unknown command is a syntax error naming the command, no arguments
// prints the help and succeeds, and every registered command is reachable
// through the flag set. Dispatching "flushCache" with no flags is the one
// command that succeeds without touching any dependency, and "setup"/"revert"
// without --game are rejected before doing anything, so nothing here touches
// real state.
func TestExecuteRegistersCommands(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	Version = "test"

	// Unknown command: a real error (not just a non-zero code) that names it.
	withOsArgs(t, "definitely-not-a-command")
	err, exitCode := Execute()
	if err == nil || !strings.Contains(err.Error(), "definitely-not-a-command") {
		t.Fatalf("err = %v, want an unknown-command error naming it", err)
	}
	if exitCode != common.ErrSyntax {
		t.Fatalf("exitCode = %d, want ErrSyntax %d", exitCode, common.ErrSyntax)
	}

	// No arguments: the help is shown, the run succeeds and nothing is
	// dispatched.
	withOsArgs(t)
	err, exitCode = Execute()
	if err != nil {
		t.Fatalf("Execute with no arguments: unexpected error %v", err)
	}
	if exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want ErrSuccess", exitCode)
	}

	// The commands really are registered and dispatched by Execute (each call
	// builds a fresh flag set, so each scenario re-enters Execute).
	// flushCache with no flags succeeds without touching any dependency, and
	// stopAgent succeeds with the real admin dependency replaced by a stub (it
	// would otherwise connect to and stop a REAL running agent). setup and
	// revert without --game fail with ErrSyntax, which proves the dispatch
	// reached their handlers and they validate the flags.
	stopAgentIfNeededFn = func() bool { return true }
	for _, test := range []struct {
		name     string
		wantCode int
		wantErr  bool
	}{{"flushCache", common.ErrSuccess, false}, {"stopAgent", common.ErrSuccess, false},
		{"setup", common.ErrSyntax, true}, {"revert", common.ErrSyntax, true}} {
		withOsArgs(t, test.name)
		err, exitCode = Execute()
		if (err != nil) != test.wantErr {
			t.Fatalf("%s with no arguments: err = %v, wantErr = %v", test.name, err, test.wantErr)
		}
		if exitCode != test.wantCode {
			t.Fatalf("%s with no arguments: exitCode = %d, want %d", test.name, exitCode, test.wantCode)
		}
	}
}

// The init() lambdas of deps.go keep the real implementations wired, and each
// of them has observable behavior inside t.TempDir(): the CA cert factory
// answers per game, the metadata factory resolves the active metadata path,
// and the file helpers stay the os seam.
func TestInitLambdasCoverage(t *testing.T) {
	saveCmdDeps(t)
	base := t.TempDir()
	p := commonUserData.NewPath(base, "age2")

	// newCACertFn keeps the init() wiring to internal.NewCACert: age1 has no
	// CA store (the interface wraps a typed nil *CACert, so the check goes
	// through reflection) and age2 gets the real internal implementation.
	if c := newCACertFn("age1", base); c == nil || !reflect.ValueOf(c).IsNil() {
		t.Fatalf("age1 should have no CA store (typed nil), got %v", c)
	}
	c2, ok := newCACertFn("age2", base).(*internal.CACert)
	if !ok || c2 == nil {
		t.Fatalf("age2 should get the internal CACert implementation, got %T", c2)
	}

	// metadataFn resolves the active metadata directory inside the temp dir
	// (Metadatas creates it).
	md := metadataFn(p)
	if md.Path == "" {
		t.Fatal("metadataFn returned an empty path for age2")
	}
	if !strings.HasPrefix(md.Path, base) {
		t.Fatalf("metadata path %q is outside the temp dir %q", md.Path, base)
	}

	// The metadataBackupFn and metadataRestoreFn lambdas run the real metadata
	// backup and restore: after a backup the data lives in .bak, after a
	// restore it is back at the active path.
	if err := os.WriteFile(filepath.Join(md.Path, "data.xml"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	if !metadataBackupFn(p).Success() {
		t.Fatal("metadataBackupFn should succeed on a fresh metadata directory")
	}
	if _, err := os.Stat(md.Path + ".bak"); err != nil {
		t.Fatalf("expected the metadata backup at %s.bak: %v", md.Path, err)
	}
	if !metadataRestoreFn(p).Success() {
		t.Fatal("metadataRestoreFn should succeed after a backup")
	}
	if _, err := os.Stat(filepath.Join(md.Path, "data.xml")); err != nil {
		t.Fatalf("expected the metadata content back at %s: %v", md.Path, err)
	}

	// supportedGamesContainsFn keeps the default wiring.
	if !supportedGamesContainsFn("age2") {
		t.Fatal("age2 should be supported")
	}
	if supportedGamesContainsFn("unknown") {
		t.Fatal("unknown should not be supported")
	}

	// bytesToCertFn keeps rejecting input that is not a certificate.
	if bytesToCertFn([]byte("not a cert")) != nil {
		t.Fatal("bytesToCertFn should not parse garbage")
	}

	// createFileFn, removeFileFn and statFn stay the os.* seam.
	tmpFile := filepath.Join(base, "tmpfile")
	f, err := createFileFn(tmpFile)
	if err != nil {
		t.Fatalf("createFileFn failed: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if _, err := statFn(tmpFile); err != nil {
		t.Fatalf("statFn failed: %v", err)
	}
	if err := removeFileFn(tmpFile); err != nil {
		t.Fatalf("removeFileFn failed: %v", err)
	}
	if _, err := statFn(tmpFile); err == nil {
		t.Fatal("statFn should fail for a removed file")
	}
}

// The init-assigned lambdas of deps.go must run the real profile backup and
// restore: a profile with content ends up in its .bak after a backup and back
// in place after a restore, all of it inside t.TempDir().
func TestDepsInitCoversMetadataBackupRestore(t *testing.T) {
	base := t.TempDir()
	p := commonUserData.NewPath(base, "age1")
	usersDir := filepath.Join(p.String(), "Users")
	if err := os.MkdirAll(filepath.Join(usersDir, "player1"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(usersDir, "player1", "save.dat"), []byte("data"), 0644); err != nil {
		t.Fatal(err)
	}

	if !backupProfilesFn(p).Success() {
		t.Fatal("backupProfilesFn should succeed with one profile")
	}
	if _, err := os.Stat(filepath.Join(usersDir, "player1.bak", "save.dat")); err != nil {
		t.Fatalf("expected the profile content in player1.bak after backupProfilesFn: %v", err)
	}
	if entries, err := os.ReadDir(filepath.Join(usersDir, "player1")); err != nil || len(entries) != 0 {
		t.Fatalf("expected the active profile empty after backupProfilesFn (entries=%d, err=%v)", len(entries), err)
	}

	if !restoreProfilesFn(p, true).Success() {
		t.Fatal("restoreProfilesFn should succeed after a successful backup")
	}
	if _, err := os.Stat(filepath.Join(usersDir, "player1", "save.dat")); err != nil {
		t.Fatalf("expected the profile content back after restoreProfilesFn: %v", err)
	}
}

// With no revert flag set the flags -> kinds table maps to nothing, so every
// step (including the admin one) is skipped and the run succeeds without
// touching any dependency: not even the game/data path validation of the
// metadata and profiles steps runs.
func TestRunRevertNoFlagsSucceeds(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	// No step may run: each of these spies fails the test if the run reaches
	// any effect (removing certificates, restoring metadata or profiles,
	// touching the game's CA store or a file, running the elevated admin).
	removeUserCertsFn = func() ([]*x509.Certificate, error) {
		t.Error("the user cert step must not run with no flags")
		return nil, nil
	}
	metadataRestoreFn = func(*commonUserData.Path) userData.Result {
		t.Error("the metadata step must not run with no flags")
		return userData.ResultFailed
	}
	restoreProfilesFn = func(*commonUserData.Path, bool) userData.Result {
		t.Error("the profiles step must not run with no flags")
		return userData.ResultFailed
	}
	newCACertFn = func(string, string) caCertifier {
		t.Error("the game CA cert step must not run with no flags")
		return nil
	}
	removeFileFn = func(string) error {
		t.Error("the file steps must not run with no flags")
		return nil
	}
	err, code := runRevert([]string{"--game", "age2"})
	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if code != common.ErrSuccess {
		t.Fatalf("code = %d, want %d", code, common.ErrSuccess)
	}
}

func TestRunSetUpCertFileFailureAlreadyCovered(t *testing.T) {
	// Cover branch where localCertData missing
	resetCmdState(t)
	saveCmdDeps(t)
	supportedGamesContainsFn = func(string) bool { return true }
	initializeFn = func(string) error { return nil }
	_, code := runSetUp([]string{"--game", "age2", "--certFilePath", filepath.Join(t.TempDir(), "cert.pem")})
	if code != internal.ErrMissingLocalCertData {
		t.Fatalf("code = %d, want ErrMissingLocalCertData", code)
	}
}

func TestFlushCacheNoFlagsAlreadyCovered(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	// No flags should return success without needing mocks
	_, code := runFlushCache([]string{})
	if code != common.ErrSuccess {
		t.Fatalf("code = %d", code)
	}
}
