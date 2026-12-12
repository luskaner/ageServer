package watch

import (
	"bytes"
	"context"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/luskaner/ageServer/common/executables"
	"github.com/luskaner/ageServer/common/executor/exec"
	commonLogger "github.com/luskaner/ageServer/common/logger"
	"github.com/luskaner/ageServer/launcher-agent/internal"
	"github.com/luskaner/ageServer/launcher-common/cmd/agent"
	"github.com/luskaner/ageServer/launcher-common/ui"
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

// timeoutSinks points the file log and the console at two buffers, so a test can
// read exactly what the timeout path said: plain text in the file log, marked
// lines in the console (the same split cmdlog_test.go pins down).
func timeoutSinks(t *testing.T) (fileLog, console *bytes.Buffer) {
	t.Helper()
	fileLog, console = &bytes.Buffer{}, &bytes.Buffer{}
	commonLogger.Initialize(fileLog)
	t.Cleanup(func() { commonLogger.Initialize(nil) })
	restoreOutput := ui.SetOutput(console)
	t.Cleanup(restoreOutput)
	return fileLog, console
}

// flatten collapses captured output to single-spaced text, so a phrase the
// console wrapped across lines is still found whole.
func flatten(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// runWatchTimeout drives Watch to the game-start timeout (the wait never finds a
// process) and returns the flattened output plus the exit code.
//
// journalHasEntries is the state of the configuration journal at the moment of
// the timeout, fed through the package's journal seam configJournalUndoableFn —
// the same function configurationLeft consults before saying anything about the
// applied configuration. It used to be carried by configRevertFn (the
// Reverter), which wired the pair backwards: the machine's real journal (or an
// empty APPDATA) decided what the closing message claimed, so the same two
// tests disagreed depending on which machine ran them. The journal seam makes
// the state part of the fixture, deterministic on any machine, and keeps the
// Reverter out of the timeout path — the closing message must derive its claim
// about the applied configuration from that state, never assert it blind,
// which is what the real age2/2026-12-12T02-46-57 log did.
//
// The Reverter is still stubbed, but only as a tripwire: the timeout path must
// not revert (TestWatchGameTimeoutWithoutAProcessDoesNotRevertTheConfiguration
// pins that), so the stub counts calls and the helper fails if any happened —
// the real launcherCommon.ConfigRevert would revert the machine for real.
func runWatchTimeout(t *testing.T, journalHasEntries bool) (out string, exitCode int) {
	t.Helper()
	var reverted int
	defer applyWatchOverrides(watchOverrides{
		waitUntilAnyProcessExistFnVal: func(context.Context, []string, time.Duration, time.Duration) map[string]*os.Process {
			return nil
		},
		serverKillDoFnVal: func(string) error { return nil },
		configRevertFnVal: func(string, string, bool, io.Writer, func(*exec.Options), func([]string, bool, io.Writer, func(*exec.Options)) *exec.Result) bool {
			// Tripwire, not a state carrier: the timeout path must not run
			// the Reverter at all (see
			// TestWatchGameTimeoutWithoutAProcessDoesNotRevertTheConfiguration),
			// and the real one would revert the machine for real.
			reverted++
			return true
		},
		runRevertCommandFnVal: func(io.Writer, func(*exec.Options)) error { return nil },
		loggerBufferFnVal:     runningLoggerBuffer,
		gameLogsCopyFnVal:     func(string, string, string) {},
	})()

	// The journal seam, not the Reverter, decides what the journal holds: one
	// entry when the fixture says there are entries, none otherwise. Without
	// this the message reads the machine's real journal
	// (%APPDATA%\ageServer\config-journal.json) and the same tests pass or
	// fail depending on which machine runs them.
	origJournal := configJournalUndoableFn
	defer func() { configJournalUndoableFn = origJournal }()
	configJournalUndoableFn = func(*agent.Values) (int, error) {
		if journalHasEntries {
			return 1, nil
		}
		return 0, nil
	}

	fileLog, console := timeoutSinks(t)

	values := testValues()
	values.ServerExecutable = ""
	code := NewExitCode()
	var once sync.Once
	Watch(context.Background(), values, code, &once)

	if reverted != 0 {
		t.Errorf("the configuration revert ran %d times on the game-start timeout, want 0", reverted)
	}

	return flatten(console.String()) + " " + flatten(fileLog.String()), code.Get()
}

// Con el journal vacio (no hay nada que revertir) el cierre no puede afirmar
// que la configuracion queda aplicada: esa frase, en el log real de
// age2/2026-12-12T02-46-57, es la que dejo al lector buscando un hosts file y
// un certificado que no existian. El exit code no cambia: sigue siendo
// ErrGameTimeoutStart.
//
// ROJO hoy: el mensaje afirma "the configuration is left applied" siempre, sin
// consultar el journal ni el estado de la reversion (ver runWatchTimeout).
func TestWatchTimeoutWithEmptyJournalDoesNotClaimTheConfigurationIsApplied(t *testing.T) {
	out, exitCode := runWatchTimeout(t, false)

	if exitCode != internal.ErrGameTimeoutStart {
		t.Errorf("exit code = %d, want %d (ErrGameTimeoutStart)", exitCode, internal.ErrGameTimeoutStart)
	}
	if strings.Contains(out, "configuration is left applied") {
		t.Errorf("with an empty journal the closing output still claims the configuration is left applied:\n%s", out)
	}
}

// Con entradas en el journal la frase es cierta y debe seguir estando, y el
// cierre debe nombrar el comando exacto que deshace lo que queda aplicado,
// porque es lo unico que el lector del log puede ejecutar (`bin\config.exe
// revert` en el log real).
//
// VERDE hoy (fija el comportamiento correcto): el mensaje ya contiene la frase
// y el comando; este test impide que el arreglo del caso vacio se lo lleve por
// delante.
func TestWatchTimeoutWithPendingEntriesNamesTheUndoCommand(t *testing.T) {
	out, exitCode := runWatchTimeout(t, true)

	if exitCode != internal.ErrGameTimeoutStart {
		t.Errorf("exit code = %d, want %d (ErrGameTimeoutStart)", exitCode, internal.ErrGameTimeoutStart)
	}
	if !strings.Contains(out, "configuration is left applied") {
		t.Errorf("with journal entries the closing output must say the configuration is left applied, got:\n%s", out)
	}
	want := executables.NativeFileName(false, executables.LauncherConfig) + " revert"
	if !strings.Contains(out, want) {
		t.Errorf("the closing output must name the undo command %q, got:\n%s", want, out)
	}
}
