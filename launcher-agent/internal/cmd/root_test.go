package cmd

import (
	"context"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/common/cmd"
	"github.com/luskaner/ageServer/common/fileLock"
	"github.com/luskaner/ageServer/launcher-agent/internal"
	"github.com/luskaner/ageServer/launcher-agent/internal/tray"
	"github.com/luskaner/ageServer/launcher-agent/internal/watch"
	"github.com/luskaner/ageServer/launcher-common/cmd/agent"
)

// fakeLocker stands in for the pid lock: the test is about what the run announces,
// and a real lock would collide with an agent that happens to be running.
type fakeLocker struct{}

func (fakeLocker) Lock() error   { return nil }
func (fakeLocker) Unlock() error { return nil }

// overrides swaps every side effect runRoot reaches out for, so a test decides the
// outcome instead of waiting a minute for a process that never starts.
func overrides(t *testing.T, gameID string, exitCode int) (announced func() (string, int, int)) {
	t.Helper()
	origValues, origLock, origChdir := values, createLockFn, chdirToExeFn
	origInit, origWatch, origNotify := initializeFn, watchFn, signalNotifyFn
	origAnnounce := announce
	origTray := startTrayFn

	values = &agent.Values{
		GameIdValues:  &cmd.GameIdValues{GameId: gameID},
		LogRootValues: &cmd.LogRootValues{},
	}
	createLockFn = func() fileLock.Locker { return fakeLocker{} }
	chdirToExeFn = func() {}
	// A nil log root already skips the real initialise, but the function is
	// replaced anyway so a change to that condition cannot start writing files.
	initializeFn = func(string) {}
	signalNotifyFn = func(chan<- os.Signal, ...os.Signal) {}
	watchFn = func(context.Context, *agent.Values, *watch.ExitCode, *sync.Once) {}
	startTrayFn = func(string, func()) *tray.Tray { return tray.Start("age2", func() {}) }

	var gotGame string
	var gotCode, calls int
	announce = func(game string, code int) {
		calls++
		gotGame, gotCode = game, code
	}
	// The exit code has to be produced by the watch, because that is where it comes
	// from in a real run: the caller reads it back after the cleanup.
	watchFn = func(ctx context.Context, _ *agent.Values, code *watch.ExitCode, _ *sync.Once) {
		if exitCode != common.ErrSuccess {
			code.Set(exitCode)
		}
	}

	t.Cleanup(func() {
		values, createLockFn, chdirToExeFn = origValues, origLock, origChdir
		initializeFn, watchFn, signalNotifyFn = origInit, origWatch, origNotify
		announce = origAnnounce
		startTrayFn = origTray
	})
	return func() (string, int, int) { return gotGame, gotCode, calls }
}

// A run announces its outcome, both ways.
//
// The agent outlives the launcher and prints to a console nobody is watching, so
// the notification is the only thing the user sees when the session ends. Missing
// it on the failure path would leave them with a machine they cannot account for
// and no signal that anything went wrong.
func TestRunRootAnnouncesBothOutcomes(t *testing.T) {
	for _, tc := range []struct {
		name     string
		exitCode int
	}{
		{"clean exit", common.ErrSuccess},
		{"failed exit", 42},
	} {
		t.Run(tc.name, func(t *testing.T) {
			announced := overrides(t, "age2", tc.exitCode)
			if _, exitCode := runRoot(nil); exitCode != tc.exitCode {
				t.Fatalf("exit code = %d, want %d", exitCode, tc.exitCode)
			}
			gotGame, gotCode, calls := announced()
			if calls != 1 {
				t.Fatalf("the outcome was announced %d times, want exactly 1", calls)
			}
			if gotCode != tc.exitCode {
				t.Errorf("announced exit code %d, want %d", gotCode, tc.exitCode)
			}
			if gotGame != "age2" {
				t.Errorf("announced game %q, want %q", gotGame, "age2")
			}
		})
	}
}

// The tray's Exit is a stop the user asked for, and it has to end up as one.
//
// This is the whole feature in one test: a run that is waiting for a game that is
// still open, the user clicking Exit, and the agent leaving with a code that says
// it was stopped. It goes through runRoot rather than through watch on purpose —
// the code is recorded by the caller, because only the caller can tell a stop
// apart from a teardown that reported an error.
func TestRunRootReportsATrayExitAsStopped(t *testing.T) {
	announced := overrides(t, "age2", common.ErrSuccess)
	exitRequested := make(chan func(), 1)
	var starts int
	// The game takes a long time and the run waits it out, which is the whole
	// reason there is anything to stop.
	watchFn = func(ctx context.Context, _ *agent.Values, _ *watch.ExitCode, _ *sync.Once) {
		<-ctx.Done()
	}
	startTrayFn = func(gameID string, onExit func()) *tray.Tray {
		starts++
		if gameID != "age2" {
			t.Errorf("the tray was given game %q, want %q", gameID, "age2")
		}
		exitRequested <- onExit
		return tray.Start("age2", onExit)
	}

	done := make(chan int, 1)
	go func() {
		_, exitCode := runRoot(nil)
		done <- exitCode
	}()

	// The click.
	(<-exitRequested)()

	select {
	case exitCode := <-done:
		if exitCode != internal.ErrStopped {
			t.Errorf("exit code = %d, want %d (ErrStopped)", exitCode, internal.ErrStopped)
		}
		if _, announcedCode, calls := announced(); calls != 1 || announcedCode != internal.ErrStopped {
			t.Errorf("announced %d, %d times; want %d, once", announcedCode, calls, internal.ErrStopped)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the run did not end after the tray's Exit")
	}
	if starts != 1 {
		t.Errorf("the tray was started %d times, want exactly 1", starts)
	}
}

// captureOsOutput swaps a destination standard stream for a pipe and returns
// the function that stops capturing and hands back what was written. It is
// how a test reads what a run said without pointing it at a file on the
// machine, and both streams are swapped because a stack trace goes to stderr
// while everything the run narrates goes to stdout.
func captureOsOutput(t *testing.T, target **os.File) (collect func() string) {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	original := *target
	*target = writer
	done := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(reader)
		done <- string(b)
	}()
	t.Cleanup(func() {
		*target = original
	})
	return func() string {
		_ = writer.Close()
		return <-done
	}
}

// The agent used to initialize its file log only when BOTH a log root and a
// base data path arrived, and the executor annulled the log root whenever the
// base data path was missing, so a default run (no isolation) initialized
// nothing at all: the 60 s death left not one line behind. A log root on its
// own has to be enough.
func TestRunRootInitializesTheLogWithOnlyALogRoot(t *testing.T) {
	_ = overrides(t, "age2", common.ErrSuccess)
	var gotRoot string
	var initialized bool
	initializeFn = func(logRoot string) {
		initialized = true
		gotRoot = logRoot
	}
	values.LogRoot = "log-folder"
	values.BaseDataPath = ""

	_, _ = runRoot(nil)

	if !initialized {
		t.Fatal("the log was not initialized although a log root was given")
	}
	if gotRoot != "log-folder" {
		t.Errorf("the log was initialized with %q, want %q", gotRoot, "log-folder")
	}
}

// With neither a log root nor a base data path there is no file to log to and
// the logger stays uninitialized (watch.loggerBufferFn handles that state);
// initializing it with an empty path would invent one.
func TestRunRootDoesNotInitializeTheLogWithoutAnyPath(t *testing.T) {
	_ = overrides(t, "age2", common.ErrSuccess)
	initialized := false
	initializeFn = func(string) { initialized = true }

	_, _ = runRoot(nil)

	if initialized {
		t.Error("the log was initialized although neither a log root nor a base data path was given")
	}
}

// Both paths is the case that already worked and must keep working.
func TestRunRootInitializesTheLogWithBothPaths(t *testing.T) {
	_ = overrides(t, "age2", common.ErrSuccess)
	var gotRoot string
	initializeFn = func(logRoot string) { gotRoot = logRoot }
	values.LogRoot = "log-folder"
	values.BaseDataPath = "data-folder"

	_, _ = runRoot(nil)

	if gotRoot != "log-folder" {
		t.Errorf("the log was initialized with %q, want %q", gotRoot, "log-folder")
	}
}

// A panic in one of the run's injected functions used to kill the agent with
// no recover anywhere in root.go: no exit code, no stack, nothing in the log.
// The run has to catch it, leave the stack (which starts with "goroutine")
// in its output and end with a code that is not success.
func TestRunRootRecoversAPanicInTheWatch(t *testing.T) {
	_ = overrides(t, "age2", common.ErrSuccess)
	watchFn = func(context.Context, *agent.Values, *watch.ExitCode, *sync.Once) {
		panic("watch exploded")
	}
	collectOut := captureOsOutput(t, &os.Stdout)
	collectErr := captureOsOutput(t, &os.Stderr)

	// The recover belongs to the run itself, so the panic has to unwind out of
	// this call and be caught there: if it reaches the test, there is nothing
	// catching it in production either.
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("runRoot let the panic escape: %v", r)
		}
	}()
	_, exitCode := runRoot(nil)

	out, errOut := collectOut(), collectErr()
	if exitCode == common.ErrSuccess {
		t.Errorf("a recovered panic ended the run with exit code %d, want a non-success code", exitCode)
	}
	if !strings.Contains(out+errOut, "goroutine") {
		t.Errorf("the recovered panic left no stack trace in the output (stdout: %q, stderr: %q)", out, errOut)
	}
}
