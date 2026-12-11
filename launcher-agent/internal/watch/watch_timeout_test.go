package watch

import (
	"context"
	"io"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/luskaner/ageServer/common/executor/exec"
	"github.com/luskaner/ageServer/launcher-agent/internal"
)

// The one minute window in which the game may still be starting is exactly
// when a teardown is most destructive: reverting the configuration (and
// stopping the server) while the game is launching leaves a machine whose
// hosts file, certificate and battle server are gone under a process that is
// about to need them. The age3/2026-11-09T22-07-11 session is that run: the
// agent hit 60 s without seeing a process, reverted everything and died. A
// timeout that found no process must record the failure and end the run
// without calling the revert.
func TestWatchGameTimeoutWithoutAProcessDoesNotRevertTheConfiguration(t *testing.T) {
	var reverted, revertCommands, killed int
	defer applyWatchOverrides(watchOverrides{
		waitUntilAnyProcessExistFnVal: func(context.Context, []string, time.Duration, time.Duration) map[string]*os.Process {
			return nil
		},
		serverKillDoFnVal: func(string) error {
			killed++
			return nil
		},
		configRevertFnVal: func(string, string, bool, io.Writer, func(*exec.Options), func([]string, bool, io.Writer, func(*exec.Options)) *exec.Result) bool {
			reverted++
			return true
		},
		runRevertCommandFnVal: func(io.Writer, func(*exec.Options)) error {
			revertCommands++
			return nil
		},
		// runningLoggerBuffer, not the no-op one: the buffer only decides
		// where the wrapped work is logged, and it is that work (the revert)
		// this test is watching for.
		loggerBufferFnVal: runningLoggerBuffer,
		gameLogsCopyFnVal: func(string, string, string) {},
	})()

	values := testValues()
	values.ServerExecutable = ""
	exitCode := NewExitCode()
	var once sync.Once
	Watch(context.Background(), values, exitCode, &once)

	if reverted != 0 {
		t.Errorf("the configuration revert ran %d times on the game-start timeout, want 0", reverted)
	}
	if revertCommands != 0 {
		t.Errorf("the revert command ran %d times on the game-start timeout, want 0", revertCommands)
	}
	if killed != 0 {
		t.Errorf("the server kill ran %d times on the game-start timeout, want 0", killed)
	}
	if exitCode.Get() != internal.ErrGameTimeoutStart {
		t.Errorf("exit code = %d, want %d (ErrGameTimeoutStart)", exitCode.Get(), internal.ErrGameTimeoutStart)
	}
}
