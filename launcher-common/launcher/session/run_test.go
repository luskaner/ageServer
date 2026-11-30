package session

import (
	"context"
	"crypto/x509"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/luskaner/ageServer/common"
	cmdServer "github.com/luskaner/ageServer/common/cmd/server"
	"github.com/luskaner/ageServer/common/fileLock"
	"github.com/luskaner/ageServer/common/game/executor/base"
	"github.com/luskaner/ageServer/common/game/executor/custom"
	commonServer "github.com/luskaner/ageServer/common/server"
	"github.com/luskaner/ageServer/launcher-common/launcher"
	"github.com/spf13/pflag"
)

// safeModeRun performs a run against a server that announces the given [Safe]
// mode and returns what the run wrote as warnings.
func safeModeRun(t *testing.T, mode string) []string {
	t.Helper()
	dlg := &fakeDialog{confirm: true}
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		dialogNewFnVal: func() launcher.Dialog {
			return dlg
		},
		configStartServerFnVal: func(string, *pflag.FlagSet, *cmdServer.Values, bool) (int, string, *commonServer.AnnounceMessageDataSupportedLatest) {
			return common.ErrSuccess, "127.0.0.1", &commonServer.AnnounceMessageDataSupportedLatest{Safe: mode}
		},
		serverReadCACertFnVal: func(string) *x509.Certificate { return &x509.Certificate{} },
		configLaunchAgentAndGameFnVal: func(base.Executor, custom.Exec, []string, string, string, string) int {
			return common.ErrSuccess
		},
	})
	defer restore()
	rec := &recordingReporter{}
	installReporter(t, rec)
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	if _, exitCode := Run(context.Background(), fs); exitCode != common.ErrSuccess {
		t.Fatalf("got %d, want success", exitCode)
	}
	return rec.warns
}

// The server's mode is news, not a question, and it is the opposite of what it
// used to be: Safe mode grants nothing, so a server that is NOT in Safe mode is
// the one worth a line. Asking for an acknowledgement only delayed a launch
// nobody had doubted.
func TestRunSessionReportsUnsafeMode(t *testing.T) {
	if warns := safeModeRun(t, "false"); !slices.Contains(warns, launcher.SafeModeNotice) {
		t.Fatalf("warnings = %q, want the Safe mode notice", warns)
	}
}

func TestRunSessionSaysNothingInSafeMode(t *testing.T) {
	if warns := safeModeRun(t, "true"); slices.Contains(warns, launcher.SafeModeNotice) {
		t.Fatalf("Safe mode reported the notice of the opposite mode: %q", warns)
	}
}

func TestRunSessionStopsWhenCancelled(t *testing.T) {
	var mapHostsCalls, launchCalls atomic.Int32
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		newPidLock:    func() fileLock.Locker { return &fakePidLocker{} },
		configStartServerFnVal: func(string, *pflag.FlagSet, *cmdServer.Values, bool) (int, string, *commonServer.AnnounceMessageDataSupportedLatest) {
			return common.ErrSuccess, "192.168.1.10", nil
		},
		serverReadCACertFnVal: func(string) *x509.Certificate { return nil },
		configMapHostsFnVal: func(string, string, bool, bool, bool, bool) int {
			mapHostsCalls.Add(1)
			return common.ErrSuccess
		},
		configLaunchAgentAndGameFnVal: func(base.Executor, custom.Exec, []string, string, string, string) int {
			launchCalls.Add(1)
			return common.ErrSuccess
		},
	})
	defer restore()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, exitCode := Run(ctx, pflag.NewFlagSet("test", pflag.ContinueOnError)); exitCode != launcher.ErrCanceled {
		t.Fatalf("exit code = %d, want %d for a cancelled run", exitCode, launcher.ErrCanceled)
	}
	// The point of checking before each phase rather than inside them: a stop
	// that arrives before anything was changed must not go on to change it.
	if n := mapHostsCalls.Load(); n != 0 {
		t.Errorf("hosts were mapped %d times after being told to stop", n)
	}
	if n := launchCalls.Load(); n != 0 {
		t.Errorf("the game was launched %d times after being told to stop", n)
	}
}

// Cancelling a run that has not started yet costs nothing and undoes nothing,
// so it must not report a failure the user has to act on.
func TestRunSessionCancelledBeforeAnythingHappened(t *testing.T) {
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		newPidLock:    func() fileLock.Locker { return &fakePidLocker{} },
	})
	defer restore()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, exitCode := Run(ctx, pflag.NewFlagSet("test", pflag.ContinueOnError)); exitCode != launcher.ErrCanceled {
		t.Fatalf("exit code = %d, want %d", exitCode, launcher.ErrCanceled)
	}
}

// A run nobody cancelled is unaffected by all of this.
func TestRunSessionWithoutCancellationIsUnchanged(t *testing.T) {
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
	})
	defer restore()

	_, exitCode := Run(context.Background(), pflag.NewFlagSet("test", pflag.ContinueOnError))
	if exitCode == launcher.ErrCanceled {
		t.Error("a run nobody cancelled reported itself cancelled")
	}
}
