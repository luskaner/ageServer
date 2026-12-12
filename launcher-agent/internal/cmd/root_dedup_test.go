package cmd

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/luskaner/ageServer/common"
	commonLogger "github.com/luskaner/ageServer/common/logger"
	"github.com/luskaner/ageServer/launcher-agent/internal"
	"github.com/luskaner/ageServer/launcher-agent/internal/watch"
	"github.com/luskaner/ageServer/launcher-common/cmd/agent"
	"github.com/luskaner/ageServer/launcher-common/cmdlog"
	"github.com/luskaner/ageServer/launcher-common/ui"
)

// Bug (a) of build/launcher/logs/age2/<stamp>/agent.txt: every message the
// agent emitted landed in agent.txt twice, once with the |MAIN| prefix and
// timestamps and once rendered without it. The launcher opens the run's log
// folder, hands it to the agent as its log root and starts the agent with both
// standard streams pointing at agent.txt inside that same folder; the agent
// then writes each message once through the common logger and once through the
// console mirror, and both writers land in the one file. One message is one
// line per destination: in agent.txt a message appears EXACTLY ONCE.
//
// This is red until the duplication is removed.
func TestAgentPathWritesEachMessageToAgentTxtExactlyOnce(t *testing.T) {
	logRoot := t.TempDir()
	// One folder, one file: the launcher's log root and the redirect target of
	// the agent's stdout are the same place, which is why two writers were
	// enough to double every line.
	destPath := filepath.Join(logRoot, "agent.txt")
	dest, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0666)
	if err != nil {
		t.Fatal(err)
	}

	origStdout := os.Stdout
	os.Stdout = dest
	t.Cleanup(func() {
		os.Stdout = origStdout
		// A nil console makes ui follow os.Stdout again, which is the state the
		// other tests of the package rely on.
		_ = ui.SetOutput(nil)
		commonLogger.Initialize(nil)
	})

	// main(): the console capability is resolved against the already redirected
	// stdout and the plain sink is left on the common buffer.
	cmdlog.Initialize()

	_ = overrides(t, "age2", common.ErrSuccess)
	// A run with a log root: the real session log, pointed at the very folder
	// the launcher opened.
	values.LogRoot = logRoot
	initializeFn = internal.Initialize

	const marker = "waiting-unique-marker-6b1f"
	watchFn = func(ctx context.Context, _ *agent.Values, code *watch.ExitCode, _ *sync.Once) {
		// The same path the real watch takes when it says "Waiting up to 1
		// minute for game to start...": one cmdlog message, two destinations.
		cmdlog.Step("%s waiting up to 1 minute for game to start", marker)
		code.Set(common.ErrSuccess)
	}

	_, exitCode := runRoot(nil)
	if exitCode != common.ErrSuccess {
		t.Fatalf("exit code = %d, want %d", exitCode, common.ErrSuccess)
	}
	if err := dest.Close(); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(destPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(content), marker); got != 1 {
		t.Fatalf("the message appears %d times in agent.txt, want exactly once (one line per message and per destination):\n%s", got, content)
	}
}

// Without a file logger nothing may be lost: the message still reaches the
// process output, which is what the launcher captures into agent.txt and what
// a run without a log root has instead of a session log. This pins the other
// half of the fix: removing the duplicate writer must not remove the only one.
func TestAgentPathStillWritesToTheProcessOutputWithoutAFileLogger(t *testing.T) {
	_ = overrides(t, "age2", common.ErrSuccess)
	// No log root: initializeFn never runs and internal.Logger stays nil, the
	// state of a run started without a log root.

	// The launcher's redirect: the process output IS the destination file.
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
		commonLogger.Initialize(nil)
	})

	const marker = "no-file-logger-marker-3c9d"
	watchFn = func(ctx context.Context, _ *agent.Values, code *watch.ExitCode, _ *sync.Once) {
		cmdlog.Step("%s waiting up to 1 minute for game to start", marker)
		code.Set(common.ErrSuccess)
	}

	_, exitCode := runRoot(nil)
	if exitCode != common.ErrSuccess {
		t.Fatalf("exit code = %d, want %d", exitCode, common.ErrSuccess)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), marker) {
		t.Fatalf("without a file logger the message never reached the process output:\n%s", out)
	}
}
