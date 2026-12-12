package ops

import (
	"io"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/common/executables"
	commonExecutor "github.com/luskaner/ageServer/common/executor/exec"
	"github.com/luskaner/ageServer/common/game/executor/base"
	"github.com/luskaner/ageServer/common/game/executor/custom"
	commonLogger "github.com/luskaner/ageServer/common/logger"
	commonProcess "github.com/luskaner/ageServer/common/process"
	"github.com/luskaner/ageServer/launcher-common/launcher"
	"github.com/luskaner/ageServer/launcher-common/launcher/executor"
	"github.com/luskaner/ageServer/launcher-common/launcher/game/battleServerBroadcast"
)

// processFn is indirected so a test can decide whether an agent is running, which
// is the difference between a teardown that prints a step and one that prints
// nothing.
var processFn = commonProcess.Process

// AgentRunning reports whether there is an agent (agent.exe) process to stop.
//
// It is not the config-admin-agent: that one is the elevated helper the shared
// configuration code prints through, and it is probed by ConfigAdminAgentRunning.
// This is the session's own agent, the one that watches the game and reverts the
// configuration when it exits.
func (c *Config) AgentRunning() bool {
	_, proc, err := processFn(executables.NativeFileName(false, executables.LauncherAgent))
	return err == nil && proc != nil
}

// KillAgent stops the agent, and says so only when there was one.
//
// Announcing "Stopping agent..." over an agent that is not running would be a
// step that did not happen, and on a clean run that is every run.
func (c *Config) KillAgent() {
	agent := executables.NativeFileName(false, executables.LauncherAgent)
	if _, proc, err := processFn(agent); err != nil || proc == nil {
		return
	}
	c.report().Step("Stopping agent...")
	if err := commonProcess.Kill(agent); err != nil {
		c.report().Warn("Failed to kill it: %s, try using the task manager.", err)
		return
	}
	c.report().Ok("Agent stopped.")
}

// clientArgsValues are the replacement values the client launcher arguments may
// use: the files this run produced for it to read.
//
// On Windows the separators are doubled because these arguments are split the
// same way as a command line, where a lone backslash is an escape character.
// Nothing else about the paths is rewritten: the client is told where the file
// actually is.
func (c *Config) clientArgsValues() map[string]string {
	values := make(map[string]string)
	add := func(name string, path string) {
		if path == "" {
			return
		}
		if runtime.GOOS == "windows" {
			path = strings.ReplaceAll(path, `\`, `\\`)
		}
		values[name] = path
	}
	add("HostFilePath", c.hostFilePath)
	add("CertFilePath", c.certFilePath)
	// With the API embedded in the server (no separate API pass ran) the API
	// server is the root server, so its certificate is the same PEM: reuse
	// that file instead of leaving the placeholder unreplaced.
	if c.apiCertFilePath != "" {
		add("ApiCertFilePath", c.apiCertFilePath)
	} else {
		add("ApiCertFilePath", c.certFilePath)
	}
	// Converted before add escapes it: the client's signing key DLL reads this
	// one from a command line it splits on spaces, so it may need the short form
	// of the path, whose separators must not then be doubled twice.
	sigKeyPath, _ := sigKeyArgPath(c.sigKeyFilePath)
	add("SigKeyFilePath", sigKeyPath)
	if len(values) == 0 {
		return nil
	}
	return values
}

func (c *Config) LaunchAgentAndGame(executer base.Executor, customExecutor custom.Exec, clientExecutableArgs []string, canTrustCertificate string, canBroadcastBattleServer string, basePath string) (exitCode int) {
	if canBroadcastBattleServer != "false" {
		if battleServerBroadcast.Required() {
			canBroadcastBattleServer = "true"
		} else {
			canBroadcastBattleServer = "false"
		}
	}
	loggerPath := commonLogger.FileLogger.Folder()
	revertCommand := c.RevertCommand()
	requiresConfigRevert := c.RequiresConfigRevert()
	if loggerPath != "" || len(revertCommand) > 0 || canBroadcastBattleServer == "true" || len(c.serverExe) > 0 || requiresConfigRevert {
		str := "Starting agent"
		if canBroadcastBattleServer == "true" {
			str += ", authorize it in firewall if needed"
		}
		c.report().Step("%s", str+"...")
		steamProcess, steamMacOsNative, xboxProcess := executer.GameProcesses()
		var err error
		var f *os.File
		if f, err = commonLogger.FileLogger.Open("agent"); err != nil {
			c.report().Fail("Error message: %s", err.Error())
			return common.ErrFileLog
		}
		// Convert explicitly: assigning a nil *os.File directly to io.Writer
		// produces a non-nil interface holding a nil pointer, which passes
		// StartAgent's `out != nil` guard and breaks the child process.
		var out io.Writer
		if f != nil {
			out = f
		}
		result := executor.StartAgent(
			c.gameId,
			steamProcess,
			steamMacOsNative,
			xboxProcess,
			c.serverExe,
			canBroadcastBattleServer == "true",
			c.battleServerExe,
			c.battleServerRegion,
			basePath,
			loggerPath,
			out,
			func(options *commonExecutor.Options) {
				commonLogger.Println("start agent", options.String())
			},
		)
		// Close the parent's handle: the child inherited its own copy.
		_ = f.Close()
		if !result.Success() {
			c.report().Fail("Failed to start agent.")
			exitCode = launcher.ErrAgentStart
			if result.Err != nil {
				c.report().Fault("Error message: %s", result.Err.Error())
			}
			if result.ExitCode != common.ErrSuccess {
				c.report().Fault("Exit code: %d.", result.ExitCode)
			}
			return
		}

		c.report().Ok("Agent started.")
	}
	str := "Starting game"
	if customExecutor.Executable != "" {
		str += ", authorize it if needed"
	}
	c.report().Step("%s", str+"...")
	var result *commonExecutor.Result
	values := c.clientArgsValues()
	args, err := ParseCommandArgs(clientExecutableArgs, values)
	if err != nil {
		c.report().Fail("Failed to parse client executable arguments")
		exitCode = launcher.ErrInvalidClientArgs
		return
	}

	// Said before the client is started, not after: when the client is the
	// emulator's ColdClientLoader, the game it starts is the one its ini names,
	// and a run that launches one game while the ini names another has nothing
	// else to go on once the loader has exited.
	warnIfColdClientLoaderTargetsAnotherGame(customExecutor, c.gameId, c.report())
	// The client is either the game or a launcher that starts it and exits, and
	// the two cannot be read the same way once the process is started (see the
	// branch below).
	loader := isColdClientLoader(customExecutor.Executable)

	if result = executer.Do(args, func(options commonExecutor.Options) {
		commonLogger.Println("start game", options.String())
	}); !result.Success() && result.Err != nil {
		if customExecutor.Executable != "" && adminError(result) {
			if canTrustCertificate == "user" {
				c.report().Warn("Using a user certificate. If it fails to connect to the server, try setting the config setting Config.Certificate.CanTrustInPc to \"local\".")
			}
			result = customExecutor.DoElevated(args, func(options commonExecutor.Options) {
				commonLogger.Println("start elevated game", options.String())
			})
		}
	}
	// The ColdClientLoader is not the game: it starts the executable its ini
	// names and exits, so the end of the process this run started says nothing
	// about the game by itself, and neither does an error-free Result (a loader
	// that started the game and one that gave up at once come back the same
	// way). The only thing that tells those apart is whether the game's process
	// is there, and that is asked for the loader alone: any other client is the
	// game itself, launched fire-and-forget, and a probe or a wait there would
	// turn today's "Game started." into a step that sits and guesses.
	if loader && result.Err == nil {
		// A loader that ended with code 0 and left no game behind cannot be told
		// apart from a launch that worked: Result.ExitCode == 0 IS
		// Result.Success(), the shape a working launch comes back with, and the
		// run has never failed it. Only what the step can prove is reported
		// below.
		endedCleanly := result.Success() && result.Pid == 0
		if !endedCleanly && !c.coldClientLoaderStartedTheGame(result) {
			exitCode = launcher.ErrGameLauncherStart
			c.reportLaunchEnded(executer, result)
			c.KillAgent()
			return
		}
		c.report().Ok("Game started.")
		return
	}
	if !result.Success() {
		exitCode = launcher.ErrGameLauncherStart
		if result.Err != nil {
			c.report().Fail("Game failed to start. Error message: %s", result.Err.Error())
		} else {
			c.reportLaunchEnded(executer, result)
		}
		c.KillAgent()
	} else {
		c.report().Ok("Game started.")
	}
	return
}

// coldClientLoaderGameWait bounds how long a launch through the ColdClientLoader
// is given for the game to appear.
//
// It is not a wait for the loader (the loader ends as soon as it has started the
// game): it is the room a game needs between being started and being a process
// the launcher can see. Nothing the run says depends on it: a launch whose loader
// is still running when it runs out is not judged at all, so the bound only
// decides how long the step looks, never what it claims.
const coldClientLoaderGameWait = 5 * time.Second

// coldClientLoaderGamePoll is how often that window looks again.
const coldClientLoaderGamePoll = 250 * time.Millisecond

// coldClientLoaderStartedTheGame reports whether the game behind a
// ColdClientLoader launch is running, which is the only thing that can tell a
// launch that worked from the one of age2/2026-12-12T02-46-57.
//
// The loader is not the game: it reads its ini, starts the executable named
// there, and exits. So its end is the normal case even when the launch worked
// (the release loader exits as soon as it has injected, and the exit code the
// run had nothing to read was 3 while the ini named AoE3). What decides is the
// game's process, and there are two ways to ask:
//
//   - Result.Pid == 0 is the executor saying the loader already ended (the shape
//     a Wait:true/ExitCode:true launch comes back with). The loader exits once it
//     has started the game, so one look at the process seam answers it and a
//     window there would only delay the news.
//   - Result.Pid != 0 is the fire-and-forget chain this launcher uses today: the
//     loader was started this instant and the game cannot be up yet, so the
//     window is what gives it the time to appear. It looks at the process table,
//     not at the seam, because the game keeps no pid file the seam could read
//     (gameProcessInTable).
//
// The launch cannot be turned into a Wait:true/ExitCode:true one from here
// either: the Options a client is started with are assembled inside custom.Exec
// (common/game/executor/custom), which starts it with Pid:true and Wait:false and
// hands its optionsFn a copy, so changing them is a change of common/** and not
// of this package. Result.Pid is therefore the only "the process has ended"
// signal this package has, and the fire-and-forget case needs the window.
//
// Neither waits on anything unbounded: the window is a deadline on a loop that
// ends either with an answer or with the loader still alive, and a loader still
// alive after the window is a launch this step cannot call failed (it has not
// failed: it is on its way). The run then keeps the answer it gave before, which
// is the process it launched being there.
func (c *Config) coldClientLoaderStartedTheGame(result *commonExecutor.Result) bool {
	if result.Pid == 0 {
		return gameProcessBySeam(c.gameId)
	}
	deadline := time.Now().Add(coldClientLoaderGameWait)
	for time.Now().Before(deadline) {
		if gameProcessBySeam(c.gameId) || gameProcessInTable(c.gameId) {
			return true
		}
		time.Sleep(coldClientLoaderGamePoll)
	}
	// Still in the process table after the window: the loader has not failed, it
	// is still on its way. A step that cannot tell cannot say it failed.
	return anyProcessExists([]string{coldClientLoaderExe})
}

// reportLaunchEnded reports a launch whose process already ended, saying which
// code it ended with and what is behind it.
//
// It is not the same as a launch that could not start: there was no error at all,
// the process ran and returned a code of its own. What was launched is the
// client's launcher, not the game, so that code is the whole of what the step
// knows, and "Game started." was a claim it could not make. The
// age2/2026-12-12T02-46-57 run is that case: steamclient_loader_x64.exe exited
// immediately (its ColdClientLoader.ini pointed at another game), the run said
// "Game started.", and nothing happened while nothing said why.
func (c *Config) reportLaunchEnded(executer base.Executor, result *commonExecutor.Result) {
	if result.ExitCode != common.ErrSuccess {
		c.report().Fail("Game failed to start: the launcher process exited with exit code %d before the game appeared.", result.ExitCode)
	} else {
		c.report().Fail("Game failed to start: the launcher process ended before the game appeared.")
	}
	c.report().Fail("Likely causes: %s.", strings.Join(likelyCauses(executer), "; "))
}

// likelyCauses names the reasons a launcher ends at once with no game behind it,
// in the order they are worth checking on the platform the run is on.
//
// It is the only help the step can give without touching the machine: the run
// launched a process that is gone, and what is left is the list of things that
// make that happen.
func likelyCauses(executer base.Executor) []string {
	steamProcess, _, xboxProcess := executer.GameProcesses()
	var causes []string
	if steamProcess {
		causes = append(causes,
			"Steam is not running",
			"the game is not installed in the library Steam was told to open",
		)
	}
	if xboxProcess {
		causes = append(causes,
			"the Xbox app is not running or the account is not signed in",
		)
	}
	if len(causes) == 0 {
		causes = append(causes, "the game executable is not where the configuration says it is")
	}
	causes = append(causes, "the client's launcher is configured for another executable")
	return causes
}
