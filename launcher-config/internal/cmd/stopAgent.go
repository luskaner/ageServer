package cmd

import (
	"github.com/luskaner/ageServer/common"
	commonLogger "github.com/luskaner/ageServer/common/logger"
	commonUi "github.com/luskaner/ageServer/launcher-common/ui"
)

func runStopAgent(_ []string) (err error, exitCode int) {
	// A termination signal only stops the run at a step boundary: the main flow
	// polls the watcher (see signals.go) and reports common.ErrSignal itself, so
	// no goroutine writes the exit code of the run any more.
	//
	// There is nothing to compensate when the signal arrives: stopping the agent
	// is idempotent (StopAgentIfNeeded is a no-op when no agent is running), so a
	// run abandoned before or during the stop is completed by running the command
	// again. The old handler only wrote the exit code, so no undo was lost.
	watcher, stopWatching := watchSignals()
	defer stopWatching()
	if watcher.triggered() {
		commonLogger.Println(commonUi.Fail("Termination signal received: not stopping the agent"))
		return nil, common.ErrSignal
	}
	commonLogger.Println(commonUi.Step("Stopping agent if needed..."))
	_ = stopAgentIfNeededFn()
	if watcher.triggered() {
		commonLogger.Println(commonUi.Fail("Termination signal received: cancelling the run"))
		return nil, common.ErrSignal
	}
	return
}
