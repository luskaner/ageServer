package cmd

import (
	"github.com/luskaner/ageServer/common"
	commonLogger "github.com/luskaner/ageServer/common/logger"
	launcherCommonCmd "github.com/luskaner/ageServer/launcher-common/cmd/config"
	commonUi "github.com/luskaner/ageServer/launcher-common/ui"
	"github.com/luskaner/ageServer/launcher-config/internal"
)

func runFlushCache(args []string) (err error, exitCode int) {
	flushCacheValues, flags := launcherCommonCmd.FlushCacheFlagSet()
	if err = flags.Parse(args); err != nil {
		exitCode = common.ErrSyntax
		return
	}
	// A termination signal only stops the run at a step boundary: the main flow
	// polls the watcher (see signals.go) and reports common.ErrSignal itself, so
	// no goroutine writes the exit code of the run any more.
	//
	// There is nothing to compensate when the signal arrives: flushing a cache is
	// idempotent (running the command again repeats the flush that was left
	// undone), this command keeps no journal, and the one lasting side effect it
	// can cause - a started config-admin-agent - is the very thing `stopAgent`
	// exists for and is also stopped by this same flow when it cannot be reached.
	// The old handler therefore only wrote the exit code and compensating nothing
	// in it loses nothing.
	watcher, stopWatching := watchSignals()
	defer stopWatching()
	if flushCacheValues.LogRoot != "" {
		if initErr := initializeFn(flushCacheValues.LogRoot); initErr != nil {
			commonLogger.Println(commonUi.Fail("Failed to initialize file logging: %s", initErr))
		}
	}
	if flushCacheValues.IPs || flushCacheValues.Certs {
		if watcher.triggered() {
			commonLogger.Println(commonUi.Fail("Termination signal received: not flushing the caches"))
			return nil, common.ErrSignal
		}
		if isAdminFn() {
			err, exitCode = runFlushCacheAdminFn(flushCacheValues.LogRoot, flushCacheValues.IPs, flushCacheValues.Certs)
			if err == nil && exitCode == common.ErrSuccess {
				commonLogger.Println(commonUi.Ok("Successfully ran config-admin"))
			} else {
				if err != nil {
					commonLogger.Println(commonUi.Fault("Received error:"))
					commonLogger.Println(commonUi.Detail("%s", err))
				}
				if exitCode != common.ErrSuccess {
					commonLogger.Println(commonUi.Fault("Received exit code:"))
					commonLogger.Println(commonUi.Detail("%d", exitCode))
				}
				exitCode = internal.ErrAdminSetup
			}
		} else {
			agentStarted := connectAgentFn() == nil
			if agentStarted {
				exitCode = internal.ErrAgentAlreadyStarted
				return
			}
			result := startAgentFn(flushCacheValues.IPs, flushCacheValues.Certs)
			if !result.Success() {
				commonLogger.Println(commonUi.Fail("Failed to start config-admin-agent"))
				if result != nil {
					if result.Err != nil {
						commonLogger.Println(commonUi.Detail("%s", result.Err))
					}
					if result.ExitCode != common.ErrSuccess {
						commonLogger.Println(commonUi.Detail("%d", result.ExitCode))
					}
				}
				exitCode = internal.ErrStartAgent
			} else {
				agentStarted = connectAgentRetriesFn()
				if !agentStarted {
					commonLogger.Println(commonUi.Fail("Failed to connect to config-admin-agent after starting it. Kill it using the task manager."))
					_ = stopAgentIfNeededFn()
					exitCode = internal.ErrStartAgentVerify
				}
			}
		}
	}
	if watcher.triggered() {
		commonLogger.Println(commonUi.Fail("Termination signal received: cancelling the run"))
		// A failure that already happened is the honest report of the run: the
		// signal only explains why nothing else ran, so it must not mask the code
		// of the failed step (same precedence as the revert).
		if exitCode == common.ErrSuccess {
			return nil, common.ErrSignal
		}
	}
	return
}
