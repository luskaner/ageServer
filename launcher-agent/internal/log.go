package internal

import (
	commonLogger "github.com/luskaner/ageServer/common/logger"
	"github.com/luskaner/ageServer/launcher-common/cmdlog"
)

var Logger *commonLogger.Root

// Initialize points the session log at logRoot, which is the folder the launcher
// opened for this run.
//
// A folder that cannot be created is reported here and nowhere else: Logger stays
// nil, every later write to it is skipped, and the run would otherwise be silent
// about the one thing that explains why its log folder is empty. The line goes to
// the console, which the launcher redirected into agent.txt, so a run with no
// session log still says in the only file it has that there is no session log.
func Initialize(logRoot string) {
	err, logger := commonLogger.NewFile(logRoot, "", true)
	Logger = logger
	if err != nil {
		cmdlog.Fail("Failed to initialize the log in %s: %s", logRoot, err)
		cmdlog.Detail("This run is only logged to the console.")
	}
}
