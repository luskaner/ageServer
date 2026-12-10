package cmd

import (
	"errors"
	"os"
	"testing"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/launcher-config/internal"
)

// The termination signal of a flushCache / stopAgent run used to be handled by a
// goroutine that wrote the run's exit code: a data race and a non deterministic
// exit code (the process could return 0 after a signal that landed a moment
// earlier). Both commands now poll the signalWatcher of signals.go from the main
// flow, so these tests drive the seam newSignalChanFn with a channel that already
// holds a signal - the same pattern the setup and revert journal tests use - and
// pin the codes and narration of the paths that changed.
//
// They need no wait at all: the watcher has no goroutine, so a signal sent before
// a boundary is still queued in the buffered channel when that boundary drains it.

// preSignalledChanFn returns a newSignalChanFn replacement that hands over a
// channel already holding SIGINT, as if the signal had arrived before the run.
func preSignalledChanFn() func() chan os.Signal {
	return func() chan os.Signal {
		ch := make(chan os.Signal, 1)
		ch <- os.Interrupt
		return ch
	}
}

// A signal seen at the first boundary stops the run with common.ErrSignal before
// the elevated flush runs: nothing is flushed, nothing is started and no
// compensation is attempted (the flush is idempotent and the command keeps no
// journal).
func TestRunFlushCacheSignalBeforeFlushSkipsIt(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	isAdminFn = func() bool { return true }
	initializeFn = func(string) error { return nil }
	newSignalChanFn = preSignalledChanFn()
	runFlushCacheAdminFn = func(string, bool, bool) (error, int) {
		t.Error("the admin flush must not run after a termination signal")
		return nil, common.ErrSuccess
	}

	err, exitCode := runFlushCache([]string{"--flushIpCache"})
	if exitCode != common.ErrSignal {
		t.Fatalf("exitCode = %d, want ErrSignal %d", exitCode, common.ErrSignal)
	}
	if err != nil {
		t.Fatalf("err = %v, want nil: a signal is reported through the exit code", err)
	}
}

// A signal that arrives while the elevated flush is running is still queued when
// the run reaches its last boundary, so the main flow reports it even though the
// flush itself succeeded.
func TestRunFlushCacheSignalDuringAdminFlushIsReported(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	isAdminFn = func() bool { return true }
	initializeFn = func(string) error { return nil }
	ch := make(chan os.Signal, 1)
	newSignalChanFn = func() chan os.Signal { return ch }
	flushed := false
	runFlushCacheAdminFn = func(string, bool, bool) (error, int) {
		flushed = true
		// The signal lands while the step is in progress; nothing drains the
		// channel but the run itself, so it cannot be lost.
		ch <- os.Interrupt
		return nil, common.ErrSuccess
	}

	if _, exitCode := runFlushCache([]string{"--flushIpCache"}); exitCode != common.ErrSignal {
		t.Fatalf("exitCode = %d, want ErrSignal %d", exitCode, common.ErrSignal)
	}
	if !flushed {
		t.Error("the flush in progress must be allowed to finish")
	}
}

// A failure that already happened is the honest report of the run: a signal that
// arrives afterwards must not replace the code of the failed step.
func TestRunFlushCacheSignalDoesNotMaskFailure(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	isAdminFn = func() bool { return true }
	initializeFn = func(string) error { return nil }
	ch := make(chan os.Signal, 1)
	newSignalChanFn = func() chan os.Signal { return ch }
	runFlushCacheAdminFn = func(string, bool, bool) (error, int) {
		ch <- os.Interrupt
		return errors.New("admin failed"), 1
	}

	if _, exitCode := runFlushCache([]string{"--flushIpCache"}); exitCode != internal.ErrAdminSetup {
		t.Fatalf("exitCode = %d, want the failed step's ErrAdminSetup %d", exitCode, internal.ErrAdminSetup)
	}
}

// The no-flags path keeps reporting success: a run without signals is untouched
// by the migration.
func TestRunFlushCacheNoSignalStillSucceeds(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	initializeFn = func(string) error { return nil }
	newSignalChanFn = func() chan os.Signal { return make(chan os.Signal, 1) }

	err, exitCode := runFlushCache([]string{})
	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want %d", exitCode, common.ErrSuccess)
	}
}

// A signal seen before the stop skips it: the run stops at the boundary and the
// user asked to abort. Stopping is idempotent, so running the command again
// completes what was left undone.
func TestRunStopAgentSignalBeforeStopSkipsIt(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	newSignalChanFn = preSignalledChanFn()
	stopAgentIfNeededFn = func() bool {
		t.Error("the stop must not run after a termination signal")
		return true
	}

	err, exitCode := runStopAgent([]string{})
	if exitCode != common.ErrSignal {
		t.Fatalf("exitCode = %d, want ErrSignal %d", exitCode, common.ErrSignal)
	}
	if err != nil {
		t.Fatalf("err = %v, want nil: a signal is reported through the exit code", err)
	}
}

// A signal that arrives while the stop is running is reported, and the stop that
// was already in flight is allowed to finish.
func TestRunStopAgentSignalDuringStopIsReported(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	ch := make(chan os.Signal, 1)
	newSignalChanFn = func() chan os.Signal { return ch }
	stopped := false
	stopAgentIfNeededFn = func() bool {
		stopped = true
		ch <- os.Interrupt
		return true
	}

	if _, exitCode := runStopAgent([]string{}); exitCode != common.ErrSignal {
		t.Fatalf("exitCode = %d, want ErrSignal %d", exitCode, common.ErrSignal)
	}
	if !stopped {
		t.Error("the stop in progress must be allowed to finish")
	}
}

// The watcher itself: a signal queued before the first boundary is seen by that
// boundary and the answer stays true afterwards, so a run that stops at one
// boundary keeps reporting the termination at every later one.
func TestSignalWatcherSeesQueuedSignalAndStaysSet(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	ch := make(chan os.Signal, 1)
	ch <- os.Interrupt
	newSignalChanFn = func() chan os.Signal { return ch }

	watcher, stopWatching := watchSignals()
	defer stopWatching()
	for i := range 2 {
		if !watcher.triggered() {
			t.Fatalf("triggered() call %d = false, want true for an already signalled run", i+1)
		}
	}
}

// Two signals in a row are a single termination: one stops the run, the flag is
// sticky, and the second one (dropped by the signal package when the buffer is
// full, since the main flow is the only receiver) changes nothing.
func TestSignalWatcherTwoSignalsAreOneTermination(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	ch := make(chan os.Signal, 2)
	ch <- os.Interrupt
	ch <- os.Interrupt
	newSignalChanFn = func() chan os.Signal { return ch }

	watcher, stopWatching := watchSignals()
	defer stopWatching()
	for i := range 3 {
		if !watcher.triggered() {
			t.Fatalf("triggered() call %d = false, want true: the termination is sticky", i+1)
		}
	}
}
