package cmd

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime/debug"
	"sync"
	"syscall"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/common/cmd"
	"github.com/luskaner/ageServer/common/fileLock"
	commonLogger "github.com/luskaner/ageServer/common/logger"
	"github.com/luskaner/ageServer/launcher-agent/internal"
	"github.com/luskaner/ageServer/launcher-agent/internal/notify"
	"github.com/luskaner/ageServer/launcher-agent/internal/tray"
	"github.com/luskaner/ageServer/launcher-agent/internal/watch"
	"github.com/luskaner/ageServer/launcher-common/cmd/agent"
	"github.com/luskaner/ageServer/launcher-common/cmdlog"
	"github.com/spf13/pflag"
)

var Version string
var values *agent.Values

var (
	createLockFn   = func() fileLock.Locker { return &fileLock.PidLock{} }
	chdirToExeFn   = common.ChdirToExe
	initializeFn   = internal.Initialize
	watchFn        = watch.Watch
	signalNotifyFn = signal.Notify
	// startTrayFn is behind a var for the same reason as the rest: a test decides
	// whether a run has an icon instead of putting one on the desktop of whoever
	// is running the tests.
	startTrayFn = tray.Start
)

func Execute() (err error, exitCode int) {
	var singleFs *cmd.SingleFlagSet
	values, singleFs = agent.SingleFlagSet(Version, runRoot)
	err, exitCode = singleFs.Execute()
	// A command line that does not parse is the one exit that never reaches
	// runRoot, so it is the one that would leave no closing line behind: main
	// prints the parse error, and the file the launcher captured keeps the error
	// without the reason or the code. Every other exit is reported by the run.
	if exitCode == common.ErrSyntax {
		recordOutcome(gameID(), exitCode, false)
	}
	return
}

// runRoot is one agent run: take the pid lock, set the log up, watch the game and
// report how it went.
//
// Everything it says when it leaves goes through one pair of calls at the end,
// because the two things a user needs after a run — whether the machine was put
// back and why the run ended — are exactly what used to be missing. The agent
// outlives the launcher and prints to a console nobody is watching, so what is
// left of a run is its notification and its log.
func runRoot(_ *pflag.FlagSet) (err error, exitCode int) {
	// The plain sink is deliberately NOT the console. The launcher starts the
	// agent with both standard streams pointing at the run's agent.txt, and
	// cmdlog already renders every message to that console, so a common logger
	// pointed at os.Stdout wrote each message a second time — with a timestamp
	// and a |MAIN| prefix — into the very same file the rendering went to: one
	// message, two lines. The renderer owns the process output; the plain text is
	// the file log's copy (the buffer, exactly as in every other program here),
	// and a run without a session log still says everything it has to say through
	// the rendered line the launcher captures.
	commonLogger.Initialize(nil)
	// The plain copy above is buffered, so it needs a flush on the way out and
	// exactly one: a buffer nobody drains is the session file that never existed,
	// and a second flush would be a copy of a copy. A defer is what makes it once
	// and on every path — a run that failed, one the deadline of the game cut
	// short, one stopped from the tray and one that never got past the pid lock
	// all leave through this line, and the first three are the ones whose log
	// somebody has to read afterwards. It runs last on purpose: what recordOutcome
	// and announce add to the buffer on their way out belongs in the file too. A
	// run without a log root has no file behind the buffer, and the call is a no-op
	// there.
	defer commonLogger.CloseFileLog()
	lock := createLockFn()
	if err = lock.Lock(); err != nil {
		cmdlog.Fail("Failed to lock pid file. Kill process agent if it is running in your task manager.")
		exitCode = common.ErrPidLock
		// No session, so no teardown: this run never applied nor reverted
		// anything, and saying so is the difference between "the other agent is
		// still holding the configuration" and "this one left it applied".
		recordOutcome(gameID(), exitCode, false)
		return
	}
	chdirToExeFn()
	// A log root on its own is enough to log with. It used to require the base
	// data path as well, and the executor cleared it whenever there was none,
	// which is the default configuration (no user data isolation): a default run
	// then initialized no file log at all and the 60 s death left not one line
	// behind. The base data path is only where the game logs are copied from, and
	// the watch decides about that on its own.
	if values.LogRoot != "" {
		initializeFn(values.LogRoot)
	}
	// Shared by the signal handler and Watch, which run concurrently, so the exit
	// code goes through a synchronised holder rather than a bare *int. It also
	// records whether the teardown ran, which is half of what the run reports when
	// it leaves.
	code := watch.NewExitCode()
	// The run's only recover. Everything that happens while the agent is alive —
	// the tray, the signal handler, the wait and the teardown — is inside the
	// session, and a panic there used to kill the process outright: no exit code,
	// no stack, nothing in the log, and a user left with a modified machine and
	// nothing to read. The value is handed back rather than acted on inside the
	// session so that the unwinding (which stops the tray and cancels the run)
	// finishes before anything else is printed.
	if panicked := runSession(code); panicked != nil {
		// SetIfSuccess and not Set: a failure recorded before the panic is the
		// more specific story, and the panic itself is reported on a line of its
		// own right after this.
		code.SetIfSuccess(common.ErrGeneral)
		reportPanic(panicked)
	}
	exitCode = code.Get()
	// The last three things a run does, in this order: say what happened where it
	// can be read afterwards, tell the user, and let go of the lock. The trace
	// comes before the notification because a notification can fail — or panic —
	// and the file is what remains after that.
	recordOutcome(gameID(), exitCode, code.TeardownRan())
	announce(gameID(), exitCode)
	_ = lock.Unlock()
	return
}

// runSession is everything the agent does while it is alive: wait for the game,
// outlive it, put the machine back.
//
// It reports a panic instead of dying on it. The alternative is what the agent
// used to do — vanish into a process that no longer exists, leaving the launcher
// (already gone) and the user (who cannot see it) with no explanation at all.
func runSession(code *watch.ExitCode) (panicked any) {
	defer func() {
		if p := recover(); p != nil {
			panicked = p
		}
	}()
	var cleanupOnce sync.Once
	// The one way a run is asked to stop before it has finished on its own.
	// A terminate signal and the tray's Exit both cancel it and nothing else:
	// neither of them tears anything down, because the teardown has an order and
	// an exactly-once guarantee that belong to watch.Cleanup and to nobody else.
	ctx, stopRun := context.WithCancel(context.Background())
	defer stopRun()
	sigs := make(chan os.Signal, 1)
	signalNotifyFn(sigs, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		_, ok := <-sigs
		if ok {
			cmdlog.Step("Received terminate signal, shutting down...")
			code.Set(common.ErrSignal)
			stopRun()
		}
	}()
	// Started before the wait, not after: the whole point is to be on screen for
	// the wait, which is where the run spends its life. It reports what is
	// happening through internal.SetActivity, which the steps below publish to.
	systemTray := startTrayFn(gameID(), stopRun)
	defer systemTray.Stop()
	watchFn(
		ctx,
		values,
		code,
		&cleanupOnce,
	)
	// A run that was stopped on purpose is recorded here rather than in the watch,
	// because the watch only knows that it was interrupted and an interrupted
	// wait is not a failed one. SetIfSuccess, and not Set, because the teardown
	// has already run by this point: a revert that failed is a worse thing to
	// report than the stop that led to it, and this must not paper over it.
	if ctx.Err() != nil {
		code.SetIfSuccess(internal.ErrStopped)
	}
	return
}

// gameID is the game this run is for, safe to ask for once the run is over: the
// pid lock and a panic can both end a run before the flags were read, and a
// report that panics while reporting a panic is no report at all.
func gameID() string {
	if values == nil || values.GameIdValues == nil {
		return ""
	}
	return *values.GameIdRef()
}

// exitReasons names the way a run ended, for the line it leaves behind.
//
// An exit code is a number nobody remembers, and the log is read by somebody who
// wants to know what happened rather than which integer it maps to. The reasons
// are short noun phrases so that they read well between the code and the state of
// the teardown.
var exitReasons = map[int]string{
	common.ErrSuccess:                    "the session ended cleanly",
	common.ErrGeneral:                    "an unexpected failure",
	common.ErrSyntax:                     "a bad command line",
	common.ErrSignal:                     "a terminate signal",
	common.ErrPidLock:                    "another agent held the pid lock",
	common.ErrFileLog:                    "a log file could not be written",
	common.ErrConfigParse:                "the configuration could not be read",
	internal.ErrGameTimeoutStart:         "the game did not start in time",
	internal.ErrBattleServerTimeOutStart: "the battle server did not start in time",
	internal.ErrFailedStopServer:         "the server could not be stopped",
	internal.ErrFailedWaitForProcess:     "waiting for the game failed",
	internal.ErrStopped:                  "the run was stopped on request",
}

func exitReason(exitCode int) string {
	if reason, ok := exitReasons[exitCode]; ok {
		return reason
	}
	return "an unknown reason"
}

// recordOutcome is the run's last line: why it ended, with which code, and
// whether the teardown ran.
//
// The three are not derivable from each other. The code says how the run ended
// and not what it did; the reason is the searchable half of it; and the teardown
// is the question a user is left with after a failure — whether the hosts file
// and the certificate are still applied, which is work they have to do by hand if
// nobody tried. A run that skipped the teardown on purpose (a game that never
// appeared) is indistinguishable in its exit code from one that tried and failed,
// and it is the one case where the log has to say so.
//
// It goes to both destinations a run has, because either can be the only one that
// survives. The console is what the launcher captured into agent.txt, which is the
// file a user is pointed at; the log root is where the rest of the run wrote its
// own files. A run started without a log root has no folder of its own, and a run
// whose console nobody captured has only the folder.
func recordOutcome(game string, exitCode int, teardownRan bool) {
	teardown := "the teardown ran"
	if !teardownRan {
		teardown = "the teardown did not run"
	}
	what := "Run"
	if game != "" {
		what = "Run for " + game
	}
	line := fmt.Sprintf("%s ended with exit code %d (%s); %s.", what, exitCode, exitReason(exitCode), teardown)
	switch exitCode {
	case common.ErrSuccess, internal.ErrStopped:
		cmdlog.Info("%s", line)
	default:
		// A failure, marked as one: the line is what a reader greps for after a
		// session that went wrong, and it has to stand out from the narration.
		cmdlog.Fail("%s", line)
	}
	// A nil logger hands the function a nil writer instead of skipping it, which is
	// the state of a run started without a log root. The console copy above is all
	// there is then, and the launcher's agent.txt is where it lands.
	_ = internal.Logger.Buffer("agent_end", func(writer io.Writer) {
		if writer == nil {
			return
		}
		_, _ = fmt.Fprintln(writer, line)
	})
}

// reportPanic leaves a panic where somebody can act on it: the sentence that says
// the run is over, and the stack that says where it died.
//
// The stack is the part a summary cannot carry and the reason the log of a crash
// is worth keeping. It goes to stderr, as the runtime would have printed it, and
// to the session log, for the same reason recordOutcome writes twice: the console
// is captured into agent.txt by the launcher and the log root is where a run
// without a captured console still leaves something behind.
func reportPanic(panicked any) {
	cmdlog.Fail("The agent panicked and could not finish: %v", panicked)
	stack := debug.Stack()
	_, _ = fmt.Fprintf(os.Stderr, "%s", stack)
	_ = internal.Logger.Buffer("panic", func(writer io.Writer) {
		if writer == nil {
			return
		}
		_, _ = fmt.Fprintf(writer, "panic: %v\n\n%s", panicked, stack)
	})
}

// announce is the notification, behind a var so a test can observe it without a
// desktop.
var announce = func(game string, exitCode int) {
	var err error
	switch exitCode {
	case common.ErrSuccess:
		err = notify.SessionEnded(game)
	case internal.ErrStopped:
		err = notify.SessionStopped(game)
	default:
		err = notify.SessionFailed(game, exitCode)
	}
	// A notification that cannot be shown changes nothing about the run: the exit
	// code was already decided and the file log already has the reason. It is
	// recorded so that a user who saw no notification can find out why.
	switch {
	case err == nil:
	case notify.Unsupported(err):
		cmdlog.Detail("This system cannot show desktop notifications: %s", err)
	default:
		cmdlog.Detail("Could not show the desktop notification: %s", err)
	}
}
