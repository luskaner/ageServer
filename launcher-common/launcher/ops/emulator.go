package ops

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	commonGame "github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/common/game/executor/custom"
	commonProcessGame "github.com/luskaner/ageServer/common/process/game"
	"github.com/luskaner/ageServer/launcher-common/launcher"
)

// coldClientLoaderExe is the emulator's client loader: the executable a
// steamclient-mode configuration puts in Client.Executable, and therefore the
// process this run starts instead of the game.
//
// That indirection is why the game can fail to appear while every step of the
// run says it went well: the launcher starts the loader, the loader reads from
// its own ini which executable to start, and if that ini names another game the
// loader starts it (or exits, if it cannot) while the run has already said
// "Game started.". The launcher passes the game nothing but arguments; the game
// is the loader's decision.
const coldClientLoaderExe = "steamclient_loader_x64.exe"

// coldClientLoaderIni is the file next to the loader that holds that decision.
// The configuration assistant writes it next to the loader it writes
// (config-assistant/emu), so it is the one this run reads.
const coldClientLoaderIni = "ColdClientLoader.ini"

// coldClientLoaderGameSection is the ini section the loader reads the game from,
// the one the assistant writes the Exe key into.
const coldClientLoaderGameSection = "steamclient"

// isColdClientLoader reports whether the client executable is the emulator's
// ColdClientLoader instead of the game.
//
// The question is asked twice about the same run, because both answers hang off
// it: which ini has to be read before the launch (coldClientLoaderIni), and
// whether the end of the process the launcher started says anything about the
// game at all (reportLaunchEnded and game.go). The comparison is by file name:
// the configuration may carry the loader by name or by path, and the loader is
// a Windows executable, so the separators cannot be assumed to be the local
// ones (exeFileName).
func isColdClientLoader(executable string) bool {
	return executable != "" && strings.EqualFold(exeFileName(executable), coldClientLoaderExe)
}

// warnIfColdClientLoaderTargetsAnotherGame warns, before the client is started,
// when the ColdClientLoader.ini next to it names a game other than the one this
// run is launching.
//
// It is a warning and not a failure on purpose: the user may want that launch
// anyway (the ini is documented as a file they edit by hand, and it may point at
// a game this launcher does not know about), so the run says what it sees and
// starts what it was asked to start. What it must not do is stay silent, which
// is what made the age2 run of 2026-12-12 read "Game started." while an
// AoE3DE_s.exe loader had exited without a game: the ini's Exe entry pointed at
// AoE III: DE.
//
// Nothing else is read: a client that is not the loader is not this run's
// business, and an ini that is missing, unreadable or without the key leaves the
// run exactly as it was. Reading a file to help must never be able to break the
// launch, so every one of those cases returns in silence.
func warnIfColdClientLoaderTargetsAnotherGame(customExecutor custom.Exec, gameId string, report launcher.Reporter) {
	loaderPath := customExecutor.Executable
	if !isColdClientLoader(loaderPath) {
		return
	}
	iniPath := filepath.Join(filepath.Dir(loaderPath), coldClientLoaderIni)
	target, ok := coldClientLoaderTarget(iniPath)
	if !ok {
		return
	}
	marks := gameExeNames(gameId)
	if len(marks) == 0 {
		return
	}
	targetExe := exeFileName(target)
	if slices.ContainsFunc(marks, func(mark string) bool { return strings.EqualFold(mark, targetExe) }) {
		return
	}
	report.Warn(
		"The client's launcher is set to start another game: %s says Exe=%s, which is %s, while this run launches %s. The launcher is started anyway; if the game does not appear, point that Exe entry at %s.",
		iniPath,
		target,
		gameLabel(commonProcessGame.Game(targetExe, false)),
		gameLabel(gameId),
		strings.Join(marks, " or "),
	)
}

// coldClientLoaderTarget returns the path the ColdClientLoader.ini at iniPath
// tells the loader to start.
//
// The parse is line based and kept to the minimum the question needs: the value
// of the Exe key of the section the loader reads it from. The file is documented
// as one people edit by hand, so comments and anything else in it are skipped
// rather than rejected. It reports false for a file that is not there, one that
// cannot be read, and one that leaves the key out or empty, which are all the
// same answer here: there is no second game to talk about.
func coldClientLoaderTarget(iniPath string) (string, bool) {
	document, err := os.ReadFile(iniPath)
	if err != nil {
		return "", false
	}
	section := ""
	for line := range strings.SplitSeq(string(document), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "#") {
			continue
		}
		if rest, ok := strings.CutPrefix(line, "["); ok {
			if name, ok := strings.CutSuffix(rest, "]"); ok {
				section = strings.ToLower(strings.TrimSpace(name))
			}
			continue
		}
		if section != coldClientLoaderGameSection {
			continue
		}
		// Cut, not a key prefix match: ExeRunDir and ExeCommandLine are other
		// keys of the same section and must not answer for this one.
		name, value, found := strings.Cut(line, "=")
		if !found || !strings.EqualFold(strings.TrimSpace(name), "Exe") {
			continue
		}
		value = strings.Trim(strings.TrimSpace(value), `"`)
		if value == "" {
			return "", false
		}
		return value, true
	}
	return "", false
}

// gameExeNames returns the executable names this platform's process table gives
// a game: the same marks the agent is started with, so what the ini is compared
// against is the table the rest of the launcher already uses.
func gameExeNames(gameId string) []string {
	steamMacOsNative := runtime.GOOS == "darwin" && runtime.GOARCH == "arm64"
	names := commonProcessGame.Processes(gameId, true, steamMacOsNative, runtime.GOOS == "windows")
	// A set iterated into a message would print in a different order on every
	// run, and the launcher log is read afterwards.
	slices.Sort(names)
	return names
}

// gameLabel names a game for a message: the name a person reads and the
// identifier the configuration uses, so a log line can be matched against both.
func gameLabel(gameId string) string {
	if info, ok := commonGame.InfoFor(gameId); ok {
		return fmt.Sprintf("%s (%s)", info.Name, info.ID)
	}
	if gameId == "" {
		return "a game this launcher does not know"
	}
	return gameId
}

// gameProcessBySeam reports whether the process seam says one of the game's
// processes is running.
//
// It is the injectable half of "is the game there?": the same processFn that
// tells AgentRunning whether there is an agent. What it answers from is pid
// files, and the game does not write one, so on a real machine it can only ever
// say no about the game; gameProcessInTable is the half that sees one the
// launcher did not start itself.
func gameProcessBySeam(gameId string) bool {
	for _, name := range gameExeNames(gameId) {
		if _, proc, err := processFn(name); err == nil && proc != nil {
			return true
		}
	}
	return false
}

// gameProcessInTable reports whether the machine's process table holds one of
// the game's processes.
//
// It is the scan GameRunning (root.go) answers the same question with, and the
// reason the loader's outcome needs it: a game the ColdClientLoader started is a
// process in that table and nothing else, so the seam above cannot find it.
func gameProcessInTable(gameId string) bool {
	return anyProcessExists(gameExeNames(gameId))
}

// exeFileName is the file name of a path that may use either separator.
//
// The ini names a Windows executable, so on any other platform filepath.Base
// would hand back the whole string and the comparison would miss.
func exeFileName(path string) string {
	if index := strings.LastIndexAny(path, `\/`); index >= 0 {
		return path[index+1:]
	}
	return path
}
