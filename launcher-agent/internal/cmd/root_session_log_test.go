package cmd

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/luskaner/ageServer/common"
	commonLogger "github.com/luskaner/ageServer/common/logger"
	"github.com/luskaner/ageServer/launcher-agent/internal"
	"github.com/luskaner/ageServer/launcher-agent/internal/watch"
	"github.com/luskaner/ageServer/launcher-common/cmd/agent"
	"github.com/luskaner/ageServer/launcher-common/cmdlog"
	"github.com/luskaner/ageServer/launcher-common/ui"
)

// Tarea E of PLAN.md: the agent's session log keeps its timestamps.
//
// What happened in the real run: the agent's captured stdout (agent.txt) has one
// line per message but no timestamp, and with --logRoot the agent produces only
// agent_end.txt — the plain, timestamped copy sits in commonLogger.Buf and
// nobody ever flushes it, so the agent's own session file does not exist.
// runRoot already calls commonLogger.Initialize(nil) (which is what removed the
// duplicate line); what is missing is the mechanism server and
// launcher-common/launcher/ops/logger use: opening the agent's own file log and
// closing it at the end.
//
// The hook points this file is red against:
//
//   - launcher-agent/internal/log.go — Initialize(logRoot) opens the agent's own
//     session file with commonLogger.NewOwnFileLogger(sessionLogName, logRoot,
//     "", true), so the plain copy that cmdlog sends to commonLogger.Buf (one
//     line per message, LOCAL wall-clock stamp, exactly as
//     common/logger/logger_localtime_test.go demands) has somewhere to go.
//   - launcher-agent/internal/cmd/root.go — runRoot calls
//     commonLogger.CloseFileLog() before it returns, so the buffer reaches the
//     file although the launcher is already gone.
//
// The session file this file demands is <logRoot>/agent_log.txt (sessionLogName
// plus the .txt that (*commonLogger.Root).Open appends). It has to be a NEW
// name: the launcher itself creates agent.txt in that very folder when it
// captures the agent's stdout, and Root.Open truncates (O_TRUNC), so a session
// file called agent.txt would wipe the capture.
const sessionLogName = "agent_log"

// sessionLogPath is where the agent's session log has to land inside the log
// root the launcher handed over.
func sessionLogPath(logRoot string) string {
	return filepath.Join(logRoot, sessionLogName+".txt")
}

// startAgentRun prepares one full run of runRoot the way the launcher starts the
// agent: standard output and the console capability point at the same pipe (the
// stream the launcher would capture into <logRoot>/agent.txt), the common
// logger's plain sink is the shared buffer, and logRoot — when given — is wired
// to the real internal.Initialize. It returns the function that ends the capture
// and hands back what the process said.
func startAgentRun(t *testing.T, logRoot string) (collect func() string) {
	t.Helper()
	_ = overrides(t, "age2", common.ErrSuccess)
	if logRoot != "" {
		values.LogRoot = logRoot
		initializeFn = internal.Initialize
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	origStdout := os.Stdout
	os.Stdout = writer
	restoreUI := ui.SetOutput(writer)
	t.Cleanup(func() {
		os.Stdout = origStdout
		restoreUI()
		// The rest of the package expects the common logger pointing at the
		// buffer with no file behind it and no logger of its own, whatever a
		// green run left behind in the shared state.
		commonLogger.CloseFileLog()
		commonLogger.FileLogger = nil
		commonLogger.Initialize(nil)
		internal.Logger = nil
	})
	// main(): the console capability is resolved against the already redirected
	// stdout and the plain sink is left on the common buffer.
	cmdlog.Initialize()
	output := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(reader)
		output <- string(b)
	}()
	return func() string {
		_ = writer.Close()
		return <-output
	}
}

// emitSessionMarker is the watch of a run that says one message — the same path
// the real watch takes when it narrates the wait — and then ends the run
// cleanly. The marker makes that one message findable in both destinations.
func emitSessionMarker(marker string) func(context.Context, *agent.Values, *watch.ExitCode, *sync.Once) {
	return func(_ context.Context, _ *agent.Values, code *watch.ExitCode, _ *sync.Once) {
		cmdlog.Step("%s waiting up to 1 minute for game to start", marker)
		code.Set(common.ErrSuccess)
	}
}

// noteUTCMachine records the one case the timestamp assertions cannot cover: a
// machine whose local time is UTC, where a UTC stamp and a local stamp are the
// same (the caveat of common/logger/logger_localtime_test.go).
func noteUTCMachine(t *testing.T) {
	t.Helper()
	if _, offset := time.Now().Zone(); offset == 0 {
		t.Logf("machine runs in UTC: a UTC stamp and a local stamp are indistinguishable here")
	}
}

// sessionStampRe matches, anchored to the start of a line, the stamp
// log.Logger prints with Ltime|Lmicroseconds: "HH:MM:SS.ffffff ".
var sessionStampRe = regexp.MustCompile(`^(\d{2}:\d{2}:\d{2}\.\d{6}) `)

// assertSessionStampIsLocal requires the stamp of the session log's line for
// marker, read as a LOCAL wall clock on the day the measurement was taken, to
// fall between before and after with a small tolerance for the second the two
// calls straddle. A stamp written in UTC on a machine that is not UTC is off by
// the whole offset and lands outside the window — the criterion of
// common/logger/logger_localtime_test.go, applied to the agent's session file.
func assertSessionStampIsLocal(t *testing.T, marker string, content string, before time.Time, after time.Time) {
	t.Helper()
	noteUTCMachine(t)
	var line string
	for _, candidate := range strings.Split(content, "\n") {
		if strings.Contains(candidate, marker) {
			line = candidate
			break
		}
	}
	if line == "" {
		t.Fatalf("no line of the session log contains the marker %q:\n%s", marker, content)
	}
	m := sessionStampRe.FindStringSubmatch(line)
	if m == nil {
		t.Fatalf("the session log line %q does not start with an HH:MM:SS.ffffff timestamp", line)
	}
	parsed, err := time.ParseInLocation("15:04:05.000000", m[1], time.Local)
	if err != nil {
		t.Fatalf("timestamp %q does not parse: %v", m[1], err)
	}
	stamped := time.Date(before.Year(), before.Month(), before.Day(), parsed.Hour(), parsed.Minute(), parsed.Second(), parsed.Nanosecond(), time.Local)
	// A run across midnight folds one day either way, so a 12 hour check is
	// never fooled by the fold itself.
	if stamped.Sub(before) > 12*time.Hour {
		stamped = stamped.AddDate(0, 0, -1)
	} else if before.Sub(stamped) > 12*time.Hour {
		stamped = stamped.AddDate(0, 0, 1)
	}
	const tolerance = 2 * time.Second
	if stamped.Before(before.Add(-tolerance)) || stamped.After(after.Add(tolerance)) {
		t.Fatalf(
			"the session log line's timestamp = %s (raw %q), want a local wall-clock time between %s and %s (±%s); a UTC stamp is off by the machine's UTC offset",
			stamped.Format(time.RFC3339), m[1],
			before.Format(time.RFC3339), after.Format(time.RFC3339), tolerance,
		)
	}
}

// Criterion 1, the copy itself: with a --logRoot, the agent writes its plain
// copy — the one cmdlog sends to commonLogger.Buf, one line per message with a
// timestamp and no rendering — into the session file of that logRoot, and every
// message appears there EXACTLY ONCE with a LOCAL timestamp on its line. Red
// today because the agent never opens the file (Initialize creates the Root but
// no own file logger) and never flushes the buffer (no CloseFileLog), so the
// session file does not exist at all.
func TestSessionLogReceivesEachMessageOnceWithALocalTimestamp(t *testing.T) {
	logRoot := t.TempDir()
	collect := startAgentRun(t, logRoot)
	const marker = "session-log-once-marker-e1"
	watchFn = emitSessionMarker(marker)

	before := time.Now()
	_, exitCode := runRoot(nil)
	after := time.Now()
	collect()

	if exitCode != common.ErrSuccess {
		t.Fatalf("exit code = %d, want %d", exitCode, common.ErrSuccess)
	}
	path := sessionLogPath(logRoot)
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the agent wrote no session log at %s (expected: internal.Initialize opens commonLogger.NewOwnFileLogger(%q, logRoot, \"\", true) and runRoot flushes it with commonLogger.CloseFileLog()): %v", path, sessionLogName, err)
	}
	if got := strings.Count(string(content), marker); got != 1 {
		t.Fatalf("the message appears %d times in the session log, want exactly once (one line per message and per destination):\n%s", got, content)
	}
	assertSessionStampIsLocal(t, marker, string(content), before, after)
}

// Criterion 1, the name: the launcher creates agent.txt in the same folder it
// hands over as the log root, and (*commonLogger.Root).Open truncates, so a
// session file called agent.txt would destroy the capture of the rendered
// stdout. The agent's session file is agent_log.txt — a name of its own — and a
// preexisting agent.txt survives the run byte for byte.
func TestSessionLogDoesNotTruncateTheLaunchersAgentTxt(t *testing.T) {
	logRoot := t.TempDir()
	agentTxt := filepath.Join(logRoot, "agent.txt")
	const captured = "the launcher's capture of the rendered stdout\n"
	if err := os.WriteFile(agentTxt, []byte(captured), 0666); err != nil {
		t.Fatal(err)
	}
	collect := startAgentRun(t, logRoot)
	const marker = "session-log-name-marker-e2"
	watchFn = emitSessionMarker(marker)

	_, _ = runRoot(nil)
	collect()

	content, err := os.ReadFile(agentTxt)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != captured {
		t.Fatalf("the launcher's agent.txt was rewritten by the agent's session log:\nwant %q\ngot %q", captured, content)
	}
	path := sessionLogPath(logRoot)
	sessionContent, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the agent wrote no session log at %s: %v", path, err)
	}
	if base := filepath.Base(path); base == "agent.txt" {
		t.Fatalf("the session file is called %q, which collides with the launcher's capture in the same folder", base)
	}
	if !strings.Contains(string(sessionContent), marker) {
		t.Fatalf("the session log at %s does not contain the message:\n%s", path, sessionContent)
	}
}

// Criterion 2: the process output — what the launcher captures into agent.txt —
// keeps ONE rendered line per message, with a log root and without one. Removing
// the duplicate writer must not remove the only one, and adding the session file
// must not add a second line to the console.
func TestSessionLogKeepsASingleLinePerMessageInTheProcessOutput(t *testing.T) {
	for _, tc := range []struct {
		name   string
		marker string
		logged bool
	}{
		{"with a log root", "session-log-stdout-marker-e3a", true},
		{"without a log root", "session-log-stdout-marker-e3b", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logRoot string
			if tc.logged {
				logRoot = t.TempDir()
			}
			collect := startAgentRun(t, logRoot)
			watchFn = emitSessionMarker(tc.marker)

			_, exitCode := runRoot(nil)
			out := collect()

			if exitCode != common.ErrSuccess {
				t.Fatalf("exit code = %d, want %d", exitCode, common.ErrSuccess)
			}
			if got := strings.Count(out, tc.marker); got != 1 {
				t.Fatalf("the message appears %d times in the process output, want exactly once:\n%s", got, out)
			}
		})
	}
}

// Criterion 3: without a --logRoot nothing is written. No session file, no
// agent_end.txt, no own file logger: a run with no folder of its own has only
// the console, and the fix for the session log must not change that.
func TestSessionLogCreatesNoFileWithoutALogRoot(t *testing.T) {
	// Whatever an earlier test of the package left in the shared common logger
	// state, this run starts from the state of a fresh process.
	commonLogger.CloseFileLog()
	commonLogger.FileLogger = nil
	commonLogger.Initialize(nil)

	collect := startAgentRun(t, "")
	const marker = "session-log-no-root-marker-e4"
	watchFn = emitSessionMarker(marker)

	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	entriesBefore, err := os.ReadDir(cwd)
	if err != nil {
		t.Fatal(err)
	}
	before := make(map[string]bool, len(entriesBefore))
	for _, entry := range entriesBefore {
		before[entry.Name()] = true
	}

	_, _ = runRoot(nil)
	collect()

	entriesAfter, err := os.ReadDir(cwd)
	if err != nil {
		t.Fatal(err)
	}
	var created []string
	for _, entry := range entriesAfter {
		if !before[entry.Name()] {
			created = append(created, entry.Name())
		}
	}
	if len(created) != 0 {
		t.Fatalf("a run without a log root created files in %s: %v", cwd, created)
	}
	if commonLogger.FileLogger != nil {
		t.Error("a run without a log root opened the agent's own file logger")
	}
}

// Criterion 4: nothing is lost on the way. The same message the watch says is in
// BOTH destinations after one run — exactly once in the session file and exactly
// once in the process output — because either can be the only one that survives.
func TestSessionLogAndTheProcessOutputBothReceiveTheMessage(t *testing.T) {
	logRoot := t.TempDir()
	collect := startAgentRun(t, logRoot)
	const marker = "session-log-both-marker-e5"
	watchFn = emitSessionMarker(marker)

	_, _ = runRoot(nil)
	out := collect()

	path := sessionLogPath(logRoot)
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the agent wrote no session log at %s: %v", path, err)
	}
	if got := strings.Count(string(content), marker); got != 1 {
		t.Fatalf("the session log has the message %d times, want exactly once:\n%s", got, content)
	}
	if got := strings.Count(out, marker); got != 1 {
		t.Fatalf("the process output has the message %d times, want exactly once:\n%s", got, out)
	}
}
