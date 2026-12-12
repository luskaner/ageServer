package internal

import (
	commonLogger "github.com/luskaner/ageServer/common/logger"
	"github.com/luskaner/ageServer/launcher-common/cmdlog"
)

// logName is the session file of a run inside the log root the launcher opened.
//
// It carries a name of its own, and that is the whole point: the launcher creates
// agent.txt in the very folder it hands over as the log root and captures this
// process' console into it, while (*commonLogger.Root).Open truncates. A session
// file called agent.txt would therefore wipe the capture it is meant to be read
// next to.
const logName = "agent_log"

var Logger *commonLogger.Root

// Initialize points this run's log at logRoot, which is the folder the launcher
// opened for it.
//
// Two files come out of here, and they are not the same one. Logger is the Root
// the run buffers its own documents into (agent_end.txt, panic.txt), and the own
// file logger is the session file: the plain, timestamped copy of every message
// cmdlog hands to commonLogger.Buf, exactly as the server and the launcher do it.
// Without that second half the buffer is filled and never flushed, so a run left
// only agent_end.txt behind and the log a user is pointed at was missing the run
// that produced it.
//
// The stamp of the session file is the local wall clock, because
// commonLogger.Initialize asks for time and microseconds and not for log.LUTC:
// the line is read next to the journal, the file system and the game's own logs.
//
// A folder that cannot be created is reported here and nowhere else: Logger stays
// nil, every later write to it is skipped, and the run would otherwise be silent
// about the one thing that explains why its log folder is empty. The line goes to
// the console, which the launcher redirected into agent.txt, so a run with no
// session log still says in the only file it has that there is no session log.
func Initialize(logRoot string) {
	if err := commonLogger.NewOwnFileLogger(logName, logRoot, "", true); err != nil {
		Logger = nil
		cmdlog.Fail("Failed to initialize the log in %s: %s", logRoot, err)
		cmdlog.Detail("This run is only logged to the console.")
		return
	}
	// The Root of the own file logger, so the documents buffered below land in the
	// folder of the session file the launcher handed over and not in one of their
	// own. Its Folder() is that same folder, which is what the revert reads when it
	// is told where to log.
	Logger = commonLogger.FileLogger
}
