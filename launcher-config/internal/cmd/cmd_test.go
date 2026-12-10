package cmd

import (
	"testing"

	"github.com/luskaner/ageServer/common"
)

// forbidAgentStop fails the test if a run tries to stop the (real)
// config-admin-agent: an early exit must never reach the agent.
func forbidAgentStop(t *testing.T) {
	t.Helper()
	stopAgentIfNeededFn = func() bool {
		t.Error("an early exit must not stop the config-admin-agent")
		return true
	}
}

func resetCmdState(t *testing.T) {
	t.Helper()
	oldSetupValues := setupValues
	oldRevertValues := revertValues
	oldPath := path
	t.Cleanup(func() {
		setupValues = oldSetupValues
		revertValues = oldRevertValues
		path = oldPath
	})
	setupValues = nil
	revertValues = nil
	path = nil
}

func TestRunSetUpSyntaxError(t *testing.T) {
	resetCmdState(t)

	err, exitCode := runSetUp([]string{"--this-flag-does-not-exist"})

	if err == nil {
		t.Fatal("expected syntax error")
	}
	if exitCode != common.ErrSyntax {
		t.Fatalf("exitCode = %d, want ErrSyntax", exitCode)
	}
}

func TestRunSetUpMissingGameFlag(t *testing.T) {
	resetCmdState(t)

	err, exitCode := runSetUp([]string{})

	if err == nil {
		t.Fatal("expected error for missing --game flag")
	}
	if exitCode != common.ErrSyntax {
		t.Fatalf("exitCode = %d, want ErrSyntax", exitCode)
	}
}

func TestRunRevertSyntaxError(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	// An early exit must not even try to stop a (real) config-admin-agent.
	forbidAgentStop(t)

	err, exitCode := runRevert([]string{"--this-flag-does-not-exist"})

	if err == nil {
		t.Fatal("expected syntax error")
	}
	if exitCode != common.ErrSyntax {
		t.Fatalf("exitCode = %d, want ErrSyntax", exitCode)
	}
}

func TestRunRevertMissingGameFlag(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	// An early exit must not even try to stop a (real) config-admin-agent.
	forbidAgentStop(t)

	err, exitCode := runRevert([]string{})

	if err == nil {
		t.Fatal("expected error for missing --game flag")
	}
	if exitCode != common.ErrSyntax {
		t.Fatalf("exitCode = %d, want ErrSyntax", exitCode)
	}
}

func TestRunFlushCacheSyntaxError(t *testing.T) {
	resetCmdState(t)

	err, exitCode := runFlushCache([]string{"--this-flag-does-not-exist"})

	if err == nil {
		t.Fatal("expected syntax error")
	}
	if exitCode != common.ErrSyntax {
		t.Fatalf("exitCode = %d, want ErrSyntax", exitCode)
	}
}

func TestRunFlushCacheNoFlagsReturnsNoError(t *testing.T) {
	resetCmdState(t)

	err, exitCode := runFlushCache([]string{})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if exitCode != 0 {
		t.Fatalf("exitCode = %d, want 0", exitCode)
	}
}

func TestRunStopAgentNoError(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)
	// The real StopAgentIfNeeded connects to (and stops) a REAL running
	// config-admin-agent; the stub keeps the test off the machine and counts
	// the call.
	called := false
	stopAgentIfNeededFn = func() bool { called = true; return true }

	err, exitCode := runStopAgent([]string{})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if exitCode != 0 {
		t.Fatalf("exitCode = %d, want 0", exitCode)
	}
	if !called {
		t.Fatal("runStopAgent must call stopAgentIfNeededFn exactly once")
	}
}
