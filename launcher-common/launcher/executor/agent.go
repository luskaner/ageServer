package executor

import (
	"io"

	"github.com/luskaner/ageServer/common/cmd"
	"github.com/luskaner/ageServer/common/executables"
	"github.com/luskaner/ageServer/common/executor/exec"
	commonGame "github.com/luskaner/ageServer/common/process/game"
	"github.com/luskaner/ageServer/launcher-common/cmd/agent"
)

// StartAgent launches agent.exe for the game it is about to start.
//
// Each of the two paths is passed on its own, and an empty one is left out
// instead of being invented. They used to annul each other: a missing base data
// path cleared the log root too, and since the base data path only exists when
// the user data is isolated, the default configuration started the agent with
// neither. The agent then initialized no file log at all (it required both), so a
// run that lasted a minute — the wait for a game that was still starting — left
// nothing behind: no log folder, no reason, nothing to read afterwards.
//
// The two are not a pair. The log root is where the agent writes its own log, and
// the base data path is only where it copies the game's logs from when the game
// ends; either is useful without the other, and the agent ignores what it does
// not need.
func StartAgent(game string, steamProcess bool, steamMacOsProcess bool, xboxProcess bool, serverExe string, broadcastBattleServer bool,
	battleServerExe string, battleServerRegion string, basePath string, logRoot string, out io.Writer, optionsFn func(options *exec.Options)) (result *exec.Result) {
	values, singleFs := agent.SingleFlagSet("", nil)
	values.BattleServerLANRebroadcast = broadcastBattleServer
	values.ProcessNames = commonGame.Processes(game, steamProcess, steamMacOsProcess, xboxProcess)
	values.ServerExecutable = serverExe
	values.BattleServerManagerExecutable = battleServerExe
	values.BattleServerRegion = battleServerRegion
	values.BaseDataPath = basePath
	values.LogRoot = logRoot
	values.GameId = game
	options := exec.Options{
		File: executables.NativeFileName(false, executables.LauncherAgent),
		Pid:  true,
		Args: cmd.FlagSetToArgs(singleFs.Fs(), false),
	}
	if optionsFn != nil {
		optionsFn(&options)
	}
	if out != nil {
		options.Stdout = out
		options.Stderr = out
	}
	result = options.Exec()
	return
}
