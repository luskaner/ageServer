package session

import (
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	mapset "github.com/deckarep/golang-set/v3"
	"github.com/spf13/pflag"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/common/cmd/bsManager"
	cmdServer "github.com/luskaner/ageServer/common/cmd/server"
	"github.com/luskaner/ageServer/common/executables"
	commonExecutor "github.com/luskaner/ageServer/common/executor/exec"
	"github.com/luskaner/ageServer/common/fileLock"
	commonGame "github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/common/game/executor/base"
	"github.com/luskaner/ageServer/common/game/executor/custom"
	commonServer "github.com/luskaner/ageServer/common/server"
	"github.com/luskaner/ageServer/common/uuid"
	launcherCommon "github.com/luskaner/ageServer/launcher-common"
	"github.com/luskaner/ageServer/launcher-common/launcher"
	"github.com/luskaner/ageServer/launcher-common/launcher/executor"
	"github.com/luskaner/ageServer/launcher-common/launcher/server"
)

type fakeFileInfo struct{ isDir bool }

func (f fakeFileInfo) Name() string       { return "fake" }
func (f fakeFileInfo) Size() int64        { return 0 }
func (f fakeFileInfo) Mode() os.FileMode  { return 0 }
func (f fakeFileInfo) ModTime() time.Time { return time.Time{} }
func (f fakeFileInfo) IsDir() bool        { return f.isDir }
func (f fakeFileInfo) Sys() any           { return nil }

type fakeExecutor struct {
	path string
}

func (f fakeExecutor) Do(_ []string, _ func(commonExecutor.Options)) *commonExecutor.Result {
	return &commonExecutor.Result{}
}
func (f fakeExecutor) GameProcesses() (bool, bool, bool) { return false, false, false }
func (f fakeExecutor) String() string                    { return "fake" }
func (f fakeExecutor) Path() string {
	if f.path != "" {
		return f.path
	}
	return "fakePath"
}

type fakePidLocker struct {
	lockErr   error
	unlockErr error
}

func (f *fakePidLocker) Lock() error   { return f.lockErr }
func (f *fakePidLocker) Unlock() error { return f.unlockErr }

var _ fileLock.Locker = (*fakePidLocker)(nil)

// fakeDialog is the backend runRoot tests run against: no test may open a real
// graphical window, and none may block reading stdin, which is what the real
// backends do while waiting for an answer.
type fakeDialog struct {
	confirmCalls int
	confirm      bool
}

func (f *fakeDialog) Name() string { return "fake" }

func (f *fakeDialog) SelectServer([]launcher.ServerCandidate, io.Reader) (int, bool) {
	return 0, true
}

func (f *fakeDialog) ListCandidates([]launcher.ServerCandidate) {}

func (f *fakeDialog) ConfirmStartServer(string, io.Reader) bool {
	f.confirmCalls++
	return f.confirm
}

// captureStdout redirects os.Stdout for the duration of fn and returns what was
// written to it.
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	orig := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = orig }()

	done := make(chan string, 1)
	go func() {
		var buf bytes.Buffer
		_, _ = io.Copy(&buf, r)
		done <- buf.String()
	}()

	fn()

	if err := w.Close(); err != nil {
		t.Fatalf("close pipe: %v", err)
	}
	return <-done
}

func TestResolveServerStop(t *testing.T) {
	cases := []struct {
		name     string
		cfgAuto  bool
		resolved string
		multi    bool
		want     string
		warn     bool
	}{
		{"auto starter multi", true, "true", true, "false", true},
		{"auto reuse multi", true, "false", true, "false", false},
		{"explicit true multi", false, "true", true, "true", true},
		{"explicit false multi", false, "false", true, "false", false},
		{"auto starter single", true, "true", false, "true", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, warnings := resolveServerStop(tc.cfgAuto, tc.resolved, tc.multi)
			if got != tc.want {
				t.Fatalf("resolveServerStop = %q, want %q", got, tc.want)
			}
			if (len(warnings) > 0) != tc.warn {
				t.Fatalf("warnings = %v, want warn=%v", warnings, tc.warn)
			}
		})
	}
}

func TestRunRootInvalidGame(t *testing.T) {
	safeRevertSeams(t)
	oldGameId, oldCfgFile, oldGameCfgFile := gameId, cfgFile, gameCfgFile
	defer func() { gameId, cfgFile, gameCfgFile = oldGameId, oldCfgFile, oldGameCfgFile }()

	gameId = ""
	cfgFile = ""
	gameCfgFile = ""

	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != common.ErrSyntax {
		t.Errorf("expected exit code %d for missing gameId, got %d", common.ErrSyntax, exitCode)
	}
}

func TestRunRootPidLockError(t *testing.T) {
	safeRevertSeams(t)
	origGameId, origCfgFile, origGameCfgFile := gameId, cfgFile, gameCfgFile
	origNewPidLock := newPidLockFn
	defer func() {
		gameId, cfgFile, gameCfgFile = origGameId, origCfgFile, origGameCfgFile
		newPidLockFn = origNewPidLock
	}()

	gameId = "aoe2"
	cfgFile = ""
	gameCfgFile = ""
	newPidLockFn = func() fileLock.Locker { return &fakePidLocker{lockErr: errors.New("pid lock")} }

	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != common.ErrPidLock {
		t.Errorf("expected exit code %d on pid lock error, got %d", common.ErrPidLock, exitCode)
	}
}

func validLauncherConfig() *launcher.Configuration {
	c := &launcher.Configuration{}
	c.Config.Certificate.CanTrustInPc = "local"
	c.Config.CanBroadcastBattleServer = "auto"
	c.Server.Start = "auto"
	c.Server.Stop = "auto"
	c.Server.BattleServerManager.Run = "true"
	c.Client.Isolation.Metadata = "required"
	c.Client.Isolation.Profiles = "required"
	c.Server.Executable.Path = "auto"
	c.Server.Executable.Args = []string{"-e", "{Game}", "--id", "{Id}"}
	c.Server.BattleServerManager.Executable.Args = []string{"-e", "{Game}", "-r"}
	c.Server.BattleServerManager.Executable.Path = "auto"
	c.Config.SetupCommand = []string{}
	c.Config.RevertCommand = []string{}
	c.Client.Executable.Path = "auto"
	c.Client.Isolation.Path = "auto"
	return c
}

func TestRunRootUnsupportedGame(t *testing.T) {
	safeRevertSeams(t)
	origGameId, origCfgFile, origGameCfgFile := gameId, cfgFile, gameCfgFile
	origNewPidLock := newPidLockFn
	origInitConfig := initConfigFn
	origOpenMainLog := openMainLogFn
	origIsAdmin := isAdminFn
	origGameSupported := gameSupportedGamesContainsOneFn
	defer func() {
		gameId, cfgFile, gameCfgFile = origGameId, origCfgFile, origGameCfgFile
		newPidLockFn = origNewPidLock
		initConfigFn = origInitConfig
		openMainLogFn = origOpenMainLog
		isAdminFn = origIsAdmin
		gameSupportedGamesContainsOneFn = origGameSupported
	}()

	gameId = "aoe2"
	cfgFile = ""
	gameCfgFile = ""
	newPidLockFn = func() fileLock.Locker { return &fakePidLocker{} }
	initConfigFn = func(fs *pflag.FlagSet) *launcher.Configuration {
		return validLauncherConfig()
	}
	openMainLogFn = func(gameID string) error { return nil }
	isAdminFn = func() bool { return false }
	gameSupportedGamesContainsOneFn = func(id string) bool { return false }

	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != launcherCommon.ErrInvalidGame {
		t.Errorf("expected exit code %d for unsupported game, got %d", launcherCommon.ErrInvalidGame, exitCode)
	}
}

func TestRunRootValidationFailures(t *testing.T) {
	tests := []struct {
		name     string
		mutate   func(c *launcher.Configuration)
		wantCode int
	}{
		{"invalid canTrustCertificate", func(c *launcher.Configuration) { c.Config.Certificate.CanTrustInPc = "bad" }, launcher.ErrInvalidCanTrustCertificate},
		{"invalid serverStart", func(c *launcher.Configuration) { c.Server.Start = "bad" }, launcher.ErrInvalidServerStart},
		{"invalid serverStop", func(c *launcher.Configuration) { c.Server.Stop = "bad" }, launcher.ErrInvalidServerStop},
		{"invalid battleServerManagerRun", func(c *launcher.Configuration) { c.Server.BattleServerManager.Run = "bad" }, launcher.ErrInvalidServerBattleServerManagerRun},
		{"invalid isolateMetadata", func(c *launcher.Configuration) { c.Client.Isolation.Metadata = "bad" }, launcher.ErrInvalidIsolateMetadata},
		{"invalid isolateProfiles", func(c *launcher.Configuration) { c.Client.Isolation.Profiles = "bad" }, launcher.ErrInvalidIsolateProfiles},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			safeRevertSeams(t)
			origGameId, origCfgFile, origGameCfgFile := gameId, cfgFile, gameCfgFile
			origNewPidLock := newPidLockFn
			origInitConfig := initConfigFn
			origOpenMainLog := openMainLogFn
			origIsAdmin := isAdminFn
			origGameSupported := gameSupportedGamesContainsOneFn
			defer func() {
				gameId, cfgFile, gameCfgFile = origGameId, origCfgFile, origGameCfgFile
				newPidLockFn = origNewPidLock
				initConfigFn = origInitConfig
				openMainLogFn = origOpenMainLog
				isAdminFn = origIsAdmin
				gameSupportedGamesContainsOneFn = origGameSupported
			}()
			gameId = "aoe2"
			cfgFile = ""
			gameCfgFile = ""
			newPidLockFn = func() fileLock.Locker { return &fakePidLocker{} }
			initConfigFn = func(fs *pflag.FlagSet) *launcher.Configuration {
				c := validLauncherConfig()
				tt.mutate(c)
				return c
			}
			openMainLogFn = func(gameID string) error { return nil }
			isAdminFn = func() bool { return false }
			gameSupportedGamesContainsOneFn = func(id string) bool { return true }
			fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
			_, exitCode := Run(context.Background(), fs)
			if exitCode != tt.wantCode {
				t.Errorf("%s: expected exit code %d, got %d", tt.name, tt.wantCode, exitCode)
			}
		})
	}
}

func TestRunRootOpenFileLogError(t *testing.T) {
	safeRevertSeams(t)
	origGameId, origCfgFile, origGameCfgFile := gameId, cfgFile, gameCfgFile
	origNewPidLock := newPidLockFn
	origInitConfig := initConfigFn
	origOpenMainLog := openMainLogFn
	defer func() {
		gameId, cfgFile, gameCfgFile = origGameId, origCfgFile, origGameCfgFile
		newPidLockFn = origNewPidLock
		initConfigFn = origInitConfig
		openMainLogFn = origOpenMainLog
	}()
	gameId = "aoe2"
	cfgFile = ""
	gameCfgFile = ""
	newPidLockFn = func() fileLock.Locker { return &fakePidLocker{} }
	initConfigFn = func(fs *pflag.FlagSet) *launcher.Configuration {
		return validLauncherConfig()
	}
	openMainLogFn = func(gameID string) error { return errors.New("open fail") }
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != common.ErrFileLog {
		t.Errorf("expected exit code %d for file log error, got %d", common.ErrFileLog, exitCode)
	}
}

func TestRunRootServerArgsParseFailure(t *testing.T) {
	safeRevertSeams(t)
	origGameId, origCfgFile, origGameCfgFile := gameId, cfgFile, gameCfgFile
	origNewPidLock := newPidLockFn
	origInitConfig := initConfigFn
	origOpenMainLog := openMainLogFn
	origIsAdmin := isAdminFn
	origGameSupported := gameSupportedGamesContainsOneFn
	origParseArgs := parseCommandArgsFn
	defer func() {
		gameId, cfgFile, gameCfgFile = origGameId, origCfgFile, origGameCfgFile
		newPidLockFn = origNewPidLock
		initConfigFn = origInitConfig
		openMainLogFn = origOpenMainLog
		isAdminFn = origIsAdmin
		gameSupportedGamesContainsOneFn = origGameSupported
		parseCommandArgsFn = origParseArgs
	}()
	gameId = "aoe2"
	cfgFile = ""
	gameCfgFile = ""
	newPidLockFn = func() fileLock.Locker { return &fakePidLocker{} }
	initConfigFn = func(fs *pflag.FlagSet) *launcher.Configuration {
		c := validLauncherConfig()
		c.Server.Args = []string{"bad-args"}
		return c
	}
	openMainLogFn = func(gameID string) error { return nil }
	isAdminFn = func() bool { return false }
	gameSupportedGamesContainsOneFn = func(id string) bool { return true }
	parseCommandArgsFn = func(args []string, values map[string]string) ([]string, error) {
		return nil, errors.New("parse fail")
	}
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != launcher.ErrInvalidServerArgs {
		t.Errorf("expected exit code %d for server args parse fail, got %d", launcher.ErrInvalidServerArgs, exitCode)
	}
}

func TestRunRootSetupCommandParseFailure(t *testing.T) {
	safeRevertSeams(t)
	origGameId, origCfgFile, origGameCfgFile := gameId, cfgFile, gameCfgFile
	origNewPidLock := newPidLockFn
	origInitConfig := initConfigFn
	origOpenMainLog := openMainLogFn
	origIsAdmin := isAdminFn
	origGameSupported := gameSupportedGamesContainsOneFn
	origParseArgs := parseCommandArgsFn
	defer func() {
		gameId, cfgFile, gameCfgFile = origGameId, origCfgFile, origGameCfgFile
		newPidLockFn = origNewPidLock
		initConfigFn = origInitConfig
		openMainLogFn = origOpenMainLog
		isAdminFn = origIsAdmin
		gameSupportedGamesContainsOneFn = origGameSupported
		parseCommandArgsFn = origParseArgs
	}()
	gameId = "aoe2"
	cfgFile = ""
	gameCfgFile = ""
	newPidLockFn = func() fileLock.Locker { return &fakePidLocker{} }
	initConfigFn = func(fs *pflag.FlagSet) *launcher.Configuration {
		c := validLauncherConfig()
		c.Config.SetupCommand = []string{"setup", "bad"}
		return c
	}
	openMainLogFn = func(gameID string) error { return nil }
	isAdminFn = func() bool { return false }
	gameSupportedGamesContainsOneFn = func(id string) bool { return true }
	// First call for server args should succeed, second for battleServerManager should succeed, third for setup should fail
	callCount := 0
	origFn := parseCommandArgsFn
	parseCommandArgsFn = func(args []string, values map[string]string) ([]string, error) {
		callCount++
		if callCount == 3 {
			return nil, errors.New("setup parse fail")
		}
		return origFn(args, values)
	}
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != launcher.ErrInvalidSetupCommand {
		t.Errorf("expected exit code %d for setup command parse fail, got %d", launcher.ErrInvalidSetupCommand, exitCode)
	}
}

func TestRunRootInvalidIsolationPath(t *testing.T) {
	safeRevertSeams(t)
	origGameId, origCfgFile, origGameCfgFile := gameId, cfgFile, gameCfgFile
	origNewPidLock := newPidLockFn
	origInitConfig := initConfigFn
	origOpenMainLog := openMainLogFn
	origIsAdmin := isAdminFn
	origGameSupported := gameSupportedGamesContainsOneFn
	origParsePath := commonParsePathFn
	defer func() {
		gameId, cfgFile, gameCfgFile = origGameId, origCfgFile, origGameCfgFile
		newPidLockFn = origNewPidLock
		initConfigFn = origInitConfig
		openMainLogFn = origOpenMainLog
		isAdminFn = origIsAdmin
		gameSupportedGamesContainsOneFn = origGameSupported
		commonParsePathFn = origParsePath
	}()
	gameId = "aoe2"
	newPidLockFn = func() fileLock.Locker { return &fakePidLocker{} }
	initConfigFn = func(fs *pflag.FlagSet) *launcher.Configuration {
		c := validLauncherConfig()
		c.Client.Isolation.Path = "custom/path"
		return c
	}
	openMainLogFn = func(gameID string) error { return nil }
	isAdminFn = func() bool { return false }
	gameSupportedGamesContainsOneFn = func(id string) bool { return true }
	commonParsePathFn = func(slice []string, _ map[string]string) (os.FileInfo, string, error) {
		return nil, "", errors.New("bad path")
	}
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != launcher.ErrInvalidIsolationPath {
		t.Errorf("expected %d for invalid isolation path, got %d", launcher.ErrInvalidIsolationPath, exitCode)
	}
}

func TestRunRootInvalidServerExecutable(t *testing.T) {
	safeRevertSeams(t)
	origGameId, origCfgFile, origGameCfgFile := gameId, cfgFile, gameCfgFile
	origNewPidLock := newPidLockFn
	origInitConfig := initConfigFn
	origOpenMainLog := openMainLogFn
	origIsAdmin := isAdminFn
	origGameSupported := gameSupportedGamesContainsOneFn
	origParsePath := commonParsePathFn
	defer func() {
		gameId, cfgFile, gameCfgFile = origGameId, origCfgFile, origGameCfgFile
		newPidLockFn = origNewPidLock
		initConfigFn = origInitConfig
		openMainLogFn = origOpenMainLog
		isAdminFn = origIsAdmin
		gameSupportedGamesContainsOneFn = origGameSupported
		commonParsePathFn = origParsePath
	}()
	gameId = "aoe2"
	newPidLockFn = func() fileLock.Locker { return &fakePidLocker{} }
	initConfigFn = func(fs *pflag.FlagSet) *launcher.Configuration {
		c := validLauncherConfig()
		c.Server.Executable.Path = "bad/server.exe"
		return c
	}
	openMainLogFn = func(gameID string) error { return nil }
	isAdminFn = func() bool { return false }
	gameSupportedGamesContainsOneFn = func(id string) bool { return true }
	commonParsePathFn = func(slice []string, _ map[string]string) (os.FileInfo, string, error) {
		// isolation path success (auto -> not called), server path fails
		if len(slice) > 0 && slice[0] == "bad/server.exe" {
			return nil, "", errors.New("bad")
		}
		return fakeFileInfo{isDir: false}, "ok", nil
	}
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != launcher.ErrInvalidServerPath {
		t.Errorf("expected %d for invalid server path, got %d", launcher.ErrInvalidServerPath, exitCode)
	}
}

func TestRunRootGameLauncherNotFound(t *testing.T) {
	safeRevertSeams(t)
	origGameId, origCfgFile, origGameCfgFile := gameId, cfgFile, gameCfgFile
	origNewPidLock := newPidLockFn
	origInitConfig := initConfigFn
	origOpenMainLog := openMainLogFn
	origIsAdmin := isAdminFn
	origGameSupported := gameSupportedGamesContainsOneFn
	origMakeExec := makeExecFn
	defer func() {
		gameId, cfgFile, gameCfgFile = origGameId, origCfgFile, origGameCfgFile
		newPidLockFn = origNewPidLock
		initConfigFn = origInitConfig
		openMainLogFn = origOpenMainLog
		isAdminFn = origIsAdmin
		gameSupportedGamesContainsOneFn = origGameSupported
		makeExecFn = origMakeExec
	}()
	gameId = "aoe2"
	newPidLockFn = func() fileLock.Locker { return &fakePidLocker{} }
	initConfigFn = func(fs *pflag.FlagSet) *launcher.Configuration {
		return validLauncherConfig()
	}
	openMainLogFn = func(gameID string) error { return nil }
	isAdminFn = func() bool { return false }
	gameSupportedGamesContainsOneFn = func(id string) bool { return true }
	makeExecFn = func(gameId, clientExecutable string) base.Executor {
		return nil
	}
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != launcher.ErrGameLauncherNotFound {
		t.Errorf("expected %d for game launcher not found, got %d", launcher.ErrGameLauncherNotFound, exitCode)
	}
}

func TestRunRootGameAlreadyRunning(t *testing.T) {
	safeRevertSeams(t)
	origGameId, origCfgFile, origGameCfgFile := gameId, cfgFile, gameCfgFile
	origNewPidLock := newPidLockFn
	origInitConfig := initConfigFn
	origOpenMainLog := openMainLogFn
	origIsAdmin := isAdminFn
	origGameSupported := gameSupportedGamesContainsOneFn
	origMakeExec := makeExecFn
	origIsolationPath := configIsolationPathFn
	origGameRunning := gameRunningFn
	origProcess := commonProcessProcessFn
	defer func() {
		gameId, cfgFile, gameCfgFile = origGameId, origCfgFile, origGameCfgFile
		newPidLockFn = origNewPidLock
		initConfigFn = origInitConfig
		openMainLogFn = origOpenMainLog
		isAdminFn = origIsAdmin
		gameSupportedGamesContainsOneFn = origGameSupported
		makeExecFn = origMakeExec
		configIsolationPathFn = origIsolationPath
		gameRunningFn = origGameRunning
		commonProcessProcessFn = origProcess
	}()
	gameId = "age1"
	newPidLockFn = func() fileLock.Locker { return &fakePidLocker{} }
	initConfigFn = func(fs *pflag.FlagSet) *launcher.Configuration {
		c := validLauncherConfig()
		c.Client.Executable.Path = "auto"
		return c
	}
	openMainLogFn = func(gameID string) error { return nil }
	isAdminFn = func() bool { return false }
	gameSupportedGamesContainsOneFn = func(id string) bool { return true }
	makeExecFn = func(gameId, clientExecutable string) base.Executor {
		return fakeExecutor{}
	}
	configIsolationPathFn = func(exec base.Executor) string { return t.TempDir() }
	commonProcessProcessFn = func(s string) (string, *os.Process, error) { return "", nil, nil }
	gameRunningFn = func() bool { return true }
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != launcher.ErrGameAlreadyRunning {
		t.Errorf("expected %d for game already running, got %d", launcher.ErrGameAlreadyRunning, exitCode)
	}
}

func TestRunRootConfigRevertBufferError(t *testing.T) {
	safeRevertSeams(t)
	origGameId, origCfgFile, origGameCfgFile := gameId, cfgFile, gameCfgFile
	origNewPidLock := newPidLockFn
	origInitConfig := initConfigFn
	origOpenMainLog := openMainLogFn
	origIsAdmin := isAdminFn
	origGameSupported := gameSupportedGamesContainsOneFn
	origMakeExec := makeExecFn
	origIsolationPath := configIsolationPathFn
	origGameRunning := gameRunningFn
	origProcess := commonProcessProcessFn
	origBuffer := commonLoggerFileLoggerBufferFn
	origKillAgent := configKillAgentFn
	defer func() {
		gameId, cfgFile, gameCfgFile = origGameId, origCfgFile, origGameCfgFile
		newPidLockFn = origNewPidLock
		initConfigFn = origInitConfig
		openMainLogFn = origOpenMainLog
		isAdminFn = origIsAdmin
		gameSupportedGamesContainsOneFn = origGameSupported
		makeExecFn = origMakeExec
		configIsolationPathFn = origIsolationPath
		gameRunningFn = origGameRunning
		commonProcessProcessFn = origProcess
		commonLoggerFileLoggerBufferFn = origBuffer
		configKillAgentFn = origKillAgent
	}()
	gameId = "age1"
	newPidLockFn = func() fileLock.Locker { return &fakePidLocker{} }
	initConfigFn = func(fs *pflag.FlagSet) *launcher.Configuration {
		return validLauncherConfig()
	}
	openMainLogFn = func(gameID string) error { return nil }
	isAdminFn = func() bool { return false }
	gameSupportedGamesContainsOneFn = func(id string) bool { return true }
	makeExecFn = func(gameId, clientExecutable string) base.Executor { return fakeExecutor{} }
	configIsolationPathFn = func(exec base.Executor) string { return t.TempDir() }
	commonProcessProcessFn = func(s string) (string, *os.Process, error) { return "", nil, nil }
	gameRunningFn = func() bool { return false }
	configKillAgentFn = func() {}
	commonLoggerFileLoggerBufferFn = func(name string, fn func(io.Writer)) error { return errors.New("buffer fail") }
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != common.ErrFileLog {
		t.Errorf("expected %d for buffer error, got %d", common.ErrFileLog, exitCode)
	}
}

type runRootOverrides struct {
	gameId                            string
	cfg                               func() *launcher.Configuration
	isAdmin                           bool
	gameSupported                     bool
	makeExec                          base.Executor
	isolationPath                     string
	processFn                         func(string) (string, *os.Process, error)
	gameRunning                       bool
	openLog                           error
	bufferFn                          func(string, func(io.Writer)) error
	killAgent                         func()
	newPidLock                        func() fileLock.Locker
	parseCommandArgsFn                func([]string, map[string]string) ([]string, error)
	resolveIsolateValueFnVal          func(string, bool) bool
	configSetGameIdFnVal              func(string)
	configIsolationPathFnVal          func(base.Executor) string
	commonParsePathFnVal              func([]string, map[string]string) (os.FileInfo, string, error)
	commonEnhancedViperFnVal          func(string) []string
	configNativeMacOsGameFnVal        func(base.Executor, bool) bool
	configBattleServerRequiredFnVal   func(base.Executor) bool
	newConfigFlushCacheOptionsFnVal   func(bool, string, bool, bool) *executor.ConfigFlushCacheOptions
	discoverServersFnVal              func(string, bool, mapset.Set[netip.Addr], mapset.Set[uint16]) (uuid.UUID, net.IP, string, bool)
	netipParseAddrFnVal               func(string) (netip.Addr, error)
	serverFilterServerIPsFnVal        func(uuid.UUID, string, string, mapset.Set[netip.Addr]) (uuid.UUID, []server.MesuredIpAddress, *commonServer.AnnounceMessageDataSupportedLatest)
	serverGetExecutablePathFnVal      func(string) string
	serverGenerateCertsFnVal          func(string, []string, bool) int
	configRunBattleServerManagerFnVal func(string, *pflag.FlagSet, *bsManager.StartValues, bool) int
	bsManagerStartFlagSetFnVal        func([]string) (*bsManager.StartValues, *pflag.FlagSet)
	configStartServerFnVal            func(string, *pflag.FlagSet, *cmdServer.Values, bool) (int, string, *commonServer.AnnounceMessageDataSupportedLatest)
	serverReadCACertFnVal             func(string) *x509.Certificate
	configMapHostsFnVal               func(string, string, bool, bool, bool, bool) int
	serverProbeApiFnVal               func(string, bool, *x509.CertPool) (int, error)
	serverReadApiCACertFnVal          func(string) *x509.Certificate
	configMapApiHostsFnVal            func(string, string, bool, bool, bool) int
	configAddApiCertFnVal             func(string, *x509.Certificate, string, bool, bool) int
	configAddCertFnVal                func(string, uuid.UUID, *x509.Certificate, string, bool, bool, bool) int
	configAddSigKeyFnVal              func(string) int
	configIsolateUserDataFnVal        func(bool, bool, string) int
	configAddCACertToGameFnVal        func(string, uuid.UUID, *x509.Certificate, string, string, bool, bool, bool) int
	configAddApiCACertToGameFnVal     func(string, *x509.Certificate, string, string, bool, bool) int
	configLaunchAgentAndGameFnVal     func(base.Executor, custom.Exec, []string, string, string, string) int
	uuidParseFnVal                    func(string) (uuid.UUID, error)
	uuidMustParseFnVal                func(string) uuid.UUID
	uuidNilFnVal                      func() uuid.UUID
	executablesNativeFileNameFnVal    func(bool, string) string
	configRunSetupCommandFnVal        func([]string) *commonExecutor.Result
	dnsConnectivityFnVal              func() bool
	configRunStopAgentFnVal           func() *commonExecutor.Result
	waitForProcessFnVal               func(context.Context, *os.Process, *time.Duration) bool
	dialogNewFnVal                    func() launcher.Dialog
	initialConfigRevertFnVal          func(string, string, bool, io.Writer, func(*commonExecutor.Options), func([]string, bool, io.Writer, func(*commonExecutor.Options)) *commonExecutor.Result) bool
	finalTeardownRevertFnVal          func()
}

func applyOverrides(t *testing.T, o runRootOverrides) func() {
	t.Helper()
	safeRevertSeams(t)
	origGameId, origCfgFile, origGameCfgFile := gameId, cfgFile, gameCfgFile
	origNewPidLock := newPidLockFn
	origInitConfig := initConfigFn
	origOpenMainLog := openMainLogFn
	origIsAdmin := isAdminFn
	origGameSupported := gameSupportedGamesContainsOneFn
	origMakeExec := makeExecFn
	origIsolationPath := configIsolationPathFn
	origGameRunning := gameRunningFn
	origProcess := commonProcessProcessFn
	origBuffer := commonLoggerFileLoggerBufferFn
	origKillAgent := configKillAgentFn
	origParseCommandArgs := parseCommandArgsFn
	origResolveIsolate := resolveIsolateValueFn
	origConfigSetGameId := configSetGameIdFn
	origCommonParsePath := commonParsePathFn
	origCommonEnhancedViper := commonEnhancedViperFn
	origConfigNativeMacOsGame := configNativeMacOsGameFn
	origConfigBattleServerRequired := configBattleServerRequiredFn
	origNewConfigFlushCacheOptions := newConfigFlushCacheOptionsFn
	origDiscoverServers := discoverServersFn
	origNetipParseAddr := netipParseAddrFn
	origServerFilterServerIPs := serverFilterServerIPsFn
	origServerGetExecutablePath := serverGetExecutablePathFn
	origServerGenerateCerts := serverGenerateCertsFn
	origConfigRunBattleServerManager := configRunBattleServerManagerFn
	origBsManagerStartFlagSet := bsManagerStartFlagSetFn
	origConfigStartServer := configStartServerFn
	origServerReadCACert := serverReadCACertFn
	origConfigMapHosts := configMapHostsFn
	origConfigAddCert := configAddCertFn
	origConfigAddApiCACertToGame := configAddApiCACertToGameFn
	origConfigAddSigKey := configAddSigKeyFn
	origConfigIsolateUserData := configIsolateUserDataFn
	origConfigAddCACertToGame := configAddCACertToGameFn
	origConfigLaunchAgentAndGame := configLaunchAgentAndGameFn
	origUuidParse := uuidParseFn
	origUuidMustParse := uuidMustParseFn
	origUuidNil := uuidNilFn
	origExecutablesNativeFileName := executablesNativeFileNameFn
	origConfigRunSetupCommand := configRunSetupCommandFn
	origDNSConnectivity := dnsConnectivityFn
	origRunStopAgent := configRunStopAgentFn
	origWaitForProcess := commonProcessWaitForProcessFn
	origDialogNew := dialogNewFn
	origInitialConfigRevert := initialConfigRevertFn
	origFinalTeardownRevert := finalTeardownRevertFn
	t.Cleanup(launcher.ResetDialog)

	gameId = o.gameId
	cfgFile = ""
	gameCfgFile = ""
	if o.newPidLock != nil {
		newPidLockFn = o.newPidLock
	} else {
		newPidLockFn = func() fileLock.Locker { return &fakePidLocker{} }
	}
	if o.cfg != nil {
		initConfigFn = func(fs *pflag.FlagSet) *launcher.Configuration { return o.cfg() }
	} else {
		initConfigFn = func(fs *pflag.FlagSet) *launcher.Configuration { return validLauncherConfig() }
	}
	if o.openLog != nil {
		openMainLogFn = func(gameID string) error { return o.openLog }
	} else {
		openMainLogFn = func(gameID string) error { return nil }
	}
	isAdminFn = func() bool { return o.isAdmin }
	gameSupportedGamesContainsOneFn = func(id string) bool { return o.gameSupported }
	if o.makeExec != nil {
		makeExecFn = func(g, c string) base.Executor { return o.makeExec }
	} else {
		makeExecFn = func(g, c string) base.Executor { return fakeExecutor{} }
	}
	if o.isolationPath != "" {
		configIsolationPathFn = func(exec base.Executor) string { return o.isolationPath }
	} else {
		configIsolationPathFn = func(exec base.Executor) string { return t.TempDir() }
	}
	if o.processFn != nil {
		commonProcessProcessFn = o.processFn
	} else {
		commonProcessProcessFn = func(s string) (string, *os.Process, error) { return "", nil, nil }
	}
	gameRunningFn = func() bool { return o.gameRunning }
	if o.bufferFn != nil {
		commonLoggerFileLoggerBufferFn = o.bufferFn
	} else {
		commonLoggerFileLoggerBufferFn = func(name string, fn func(io.Writer)) error { return nil }
	}
	if o.killAgent != nil {
		configKillAgentFn = o.killAgent
	} else {
		configKillAgentFn = func() {}
	}
	if o.parseCommandArgsFn != nil {
		parseCommandArgsFn = o.parseCommandArgsFn
	} else {
		parseCommandArgsFn = defaultParseCommandArgs
	}
	if o.resolveIsolateValueFnVal != nil {
		resolveIsolateValueFn = o.resolveIsolateValueFnVal
	} else {
		resolveIsolateValueFn = func(v string, b bool) bool { return v == "true" || (v == "required" && b) }
	}
	if o.configSetGameIdFnVal != nil {
		configSetGameIdFn = o.configSetGameIdFnVal
	} else {
		configSetGameIdFn = func(s string) {}
	}
	if o.commonParsePathFnVal != nil {
		commonParsePathFn = o.commonParsePathFnVal
	} else {
		commonParsePathFn = func(s []string, m map[string]string) (os.FileInfo, string, error) {
			return fakeFileInfo{isDir: true}, t.TempDir(), nil
		}
	}
	if o.commonEnhancedViperFnVal != nil {
		commonEnhancedViperFn = o.commonEnhancedViperFnVal
	} else {
		commonEnhancedViperFn = func(s string) []string { return []string{s} }
	}
	if o.configNativeMacOsGameFnVal != nil {
		configNativeMacOsGameFn = o.configNativeMacOsGameFnVal
	} else {
		configNativeMacOsGameFn = func(e base.Executor, b bool) bool { return false }
	}
	if o.configBattleServerRequiredFnVal != nil {
		configBattleServerRequiredFn = o.configBattleServerRequiredFnVal
	} else {
		configBattleServerRequiredFn = func(e base.Executor) bool { return false }
	}
	if o.newConfigFlushCacheOptionsFnVal != nil {
		newConfigFlushCacheOptionsFn = o.newConfigFlushCacheOptionsFnVal
	} else {
		// The real flush shells out to launcher-config, which is not built for
		// these tests, and on Linux it is also requested for certificate
		// changes. Tests that exercise the flush install their own override.
		newConfigFlushCacheOptionsFn = func(bool, string, bool, bool) *executor.ConfigFlushCacheOptions {
			return nil
		}
	}
	if o.discoverServersFnVal != nil {
		discoverServersFn = o.discoverServersFnVal
	} else {
		discoverServersFn = func(string, bool, mapset.Set[netip.Addr], mapset.Set[uint16]) (uuid.UUID, net.IP, string, bool) {
			return uuid.Nil(), nil, "", false
		}
	}
	if o.netipParseAddrFnVal != nil {
		netipParseAddrFn = o.netipParseAddrFnVal
	} else {
		netipParseAddrFn = netip.ParseAddr
	}
	if o.serverFilterServerIPsFnVal != nil {
		serverFilterServerIPsFn = o.serverFilterServerIPsFnVal
	} else {
		serverFilterServerIPsFn = func(uuid.UUID, string, string, mapset.Set[netip.Addr]) (uuid.UUID, []server.MesuredIpAddress, *commonServer.AnnounceMessageDataSupportedLatest) {
			return uuid.Nil(), nil, nil
		}
	}
	if o.serverGetExecutablePathFnVal != nil {
		serverGetExecutablePathFn = o.serverGetExecutablePathFnVal
	} else {
		serverGetExecutablePathFn = func(s string) string { return s }
	}
	if o.serverGenerateCertsFnVal != nil {
		serverGenerateCertsFn = o.serverGenerateCertsFnVal
	} else {
		serverGenerateCertsFn = func(s string, g []string, b bool) int { return common.ErrSuccess }
	}
	if o.configRunBattleServerManagerFnVal != nil {
		configRunBattleServerManagerFn = o.configRunBattleServerManagerFnVal
	} else {
		configRunBattleServerManagerFn = func(s string, fs *pflag.FlagSet, v *bsManager.StartValues, b bool) int { return common.ErrSuccess }
	}
	if o.bsManagerStartFlagSetFnVal != nil {
		bsManagerStartFlagSetFn = o.bsManagerStartFlagSetFnVal
	} else {
		bsManagerStartFlagSetFn = bsManager.StartFlagSet
	}
	if o.configStartServerFnVal != nil {
		configStartServerFn = o.configStartServerFnVal
	} else {
		configStartServerFn = func(s string, fs *pflag.FlagSet, v *cmdServer.Values, b bool) (int, string, *commonServer.AnnounceMessageDataSupportedLatest) {
			return common.ErrSuccess, "127.0.0.1", nil
		}
	}
	if o.serverReadCACertFnVal != nil {
		serverReadCACertFn = o.serverReadCACertFnVal
	} else {
		serverReadCACertFn = func(s string) *x509.Certificate { return &x509.Certificate{} }
	}
	if o.configMapHostsFnVal != nil {
		configMapHostsFn = o.configMapHostsFnVal
	} else {
		configMapHostsFn = func(s1, s2 string, b1, b2, b3, b4 bool) int { return common.ErrSuccess }
	}
	if o.serverProbeApiFnVal != nil {
		serverProbeApiFn = o.serverProbeApiFnVal
	} else {
		serverProbeApiFn = func(string, bool, *x509.CertPool) (int, error) { return http.StatusOK, nil }
	}
	if o.serverReadApiCACertFnVal != nil {
		serverReadApiCACertFn = o.serverReadApiCACertFnVal
	} else {
		serverReadApiCACertFn = func(string) *x509.Certificate { return &x509.Certificate{} }
	}
	if o.configMapApiHostsFnVal != nil {
		configMapApiHostsFn = o.configMapApiHostsFnVal
	} else {
		configMapApiHostsFn = func(s1, s2 string, b1, b2, b3 bool) int { return common.ErrSuccess }
	}
	if o.configAddApiCertFnVal != nil {
		configAddApiCertFn = o.configAddApiCertFnVal
	} else {
		configAddApiCertFn = func(s string, c *x509.Certificate, s2 string, b1, b2 bool) int { return common.ErrSuccess }
	}
	if o.configAddCertFnVal != nil {
		configAddCertFn = o.configAddCertFnVal
	} else {
		configAddCertFn = func(s1 string, u uuid.UUID, c *x509.Certificate, s2 string, b1, b2, b3 bool) int {
			return common.ErrSuccess
		}
	}
	if o.configAddApiCACertToGameFnVal != nil {
		configAddApiCACertToGameFn = o.configAddApiCACertToGameFnVal
	} else {
		configAddApiCACertToGameFn = func(s1 string, c *x509.Certificate, s2, s3 string, b1, b2 bool) int {
			return common.ErrSuccess
		}
	}
	if o.configAddSigKeyFnVal != nil {
		configAddSigKeyFn = o.configAddSigKeyFnVal
	} else {
		configAddSigKeyFn = func(string) int { return common.ErrSuccess }
	}
	if o.configIsolateUserDataFnVal != nil {
		configIsolateUserDataFn = o.configIsolateUserDataFnVal
	} else {
		configIsolateUserDataFn = func(b1, b2 bool, s string) int { return common.ErrSuccess }
	}
	if o.configAddCACertToGameFnVal != nil {
		configAddCACertToGameFn = o.configAddCACertToGameFnVal
	} else {
		configAddCACertToGameFn = func(s1 string, u uuid.UUID, c *x509.Certificate, s2, s3 string, b1, b2, b3 bool) int {
			return common.ErrSuccess
		}
	}
	if o.configLaunchAgentAndGameFnVal != nil {
		configLaunchAgentAndGameFn = o.configLaunchAgentAndGameFnVal
	} else {
		configLaunchAgentAndGameFn = func(e base.Executor, ce custom.Exec, as []string, s1, s2, s3 string) int { return common.ErrSuccess }
	}
	if o.uuidParseFnVal != nil {
		uuidParseFn = o.uuidParseFnVal
	} else {
		uuidParseFn = uuid.Parse
	}
	if o.uuidMustParseFnVal != nil {
		uuidMustParseFn = o.uuidMustParseFnVal
	} else {
		uuidMustParseFn = uuid.MustParse
	}
	if o.uuidNilFnVal != nil {
		uuidNilFn = o.uuidNilFnVal
	} else {
		uuidNilFn = uuid.Nil
	}
	if o.executablesNativeFileNameFnVal != nil {
		executablesNativeFileNameFn = o.executablesNativeFileNameFnVal
	} else {
		executablesNativeFileNameFn = func(b bool, s string) string { return s }
	}
	if o.configRunSetupCommandFnVal != nil {
		configRunSetupCommandFn = o.configRunSetupCommandFnVal
	} else {
		configRunSetupCommandFn = func(s []string) *commonExecutor.Result { return &commonExecutor.Result{} }
	}
	if o.dnsConnectivityFnVal != nil {
		dnsConnectivityFn = o.dnsConnectivityFnVal
	} else {
		dnsConnectivityFn = func() bool { return false }
	}
	if o.configRunStopAgentFnVal != nil {
		configRunStopAgentFn = o.configRunStopAgentFnVal
	} else {
		configRunStopAgentFn = func() *commonExecutor.Result { return &commonExecutor.Result{} }
	}
	if o.waitForProcessFnVal != nil {
		commonProcessWaitForProcessFn = o.waitForProcessFnVal
	} else {
		commonProcessWaitForProcessFn = func(context.Context, *os.Process, *time.Duration) bool { return true }
	}
	if o.dialogNewFnVal != nil {
		dialogNewFn = o.dialogNewFnVal
	} else {
		// Confirm by default so the tests keep reaching the server start path,
		// which is what they were written for.
		dialogNewFn = func() launcher.Dialog {
			return &fakeDialog{confirm: true}
		}
	}
	if o.initialConfigRevertFnVal != nil {
		initialConfigRevertFn = o.initialConfigRevertFnVal
	}
	if o.finalTeardownRevertFnVal != nil {
		finalTeardownRevertFn = o.finalTeardownRevertFnVal
	}

	return func() {
		launcher.ResetDialog()
		gameId, cfgFile, gameCfgFile = origGameId, origCfgFile, origGameCfgFile
		newPidLockFn = origNewPidLock
		initConfigFn = origInitConfig
		openMainLogFn = origOpenMainLog
		isAdminFn = origIsAdmin
		gameSupportedGamesContainsOneFn = origGameSupported
		makeExecFn = origMakeExec
		configIsolationPathFn = origIsolationPath
		gameRunningFn = origGameRunning
		commonProcessProcessFn = origProcess
		commonLoggerFileLoggerBufferFn = origBuffer
		configKillAgentFn = origKillAgent
		parseCommandArgsFn = origParseCommandArgs
		resolveIsolateValueFn = origResolveIsolate
		configSetGameIdFn = origConfigSetGameId
		commonParsePathFn = origCommonParsePath
		commonEnhancedViperFn = origCommonEnhancedViper
		configNativeMacOsGameFn = origConfigNativeMacOsGame
		configBattleServerRequiredFn = origConfigBattleServerRequired
		newConfigFlushCacheOptionsFn = origNewConfigFlushCacheOptions
		discoverServersFn = origDiscoverServers
		netipParseAddrFn = origNetipParseAddr
		serverFilterServerIPsFn = origServerFilterServerIPs
		serverGetExecutablePathFn = origServerGetExecutablePath
		serverGenerateCertsFn = origServerGenerateCerts
		configRunBattleServerManagerFn = origConfigRunBattleServerManager
		bsManagerStartFlagSetFn = origBsManagerStartFlagSet
		configStartServerFn = origConfigStartServer
		serverReadCACertFn = origServerReadCACert
		configMapHostsFn = origConfigMapHosts
		configAddCertFn = origConfigAddCert
		configAddApiCACertToGameFn = origConfigAddApiCACertToGame
		configAddSigKeyFn = origConfigAddSigKey
		configIsolateUserDataFn = origConfigIsolateUserData
		configAddCACertToGameFn = origConfigAddCACertToGame
		configLaunchAgentAndGameFn = origConfigLaunchAgentAndGame
		uuidParseFn = origUuidParse
		uuidMustParseFn = origUuidMustParse
		uuidNilFn = origUuidNil
		executablesNativeFileNameFn = origExecutablesNativeFileName
		configRunSetupCommandFn = origConfigRunSetupCommand
		dnsConnectivityFn = origDNSConnectivity
		configRunStopAgentFn = origRunStopAgent
		commonProcessWaitForProcessFn = origWaitForProcess
		dialogNewFn = origDialogNew
		initialConfigRevertFn = origInitialConfigRevert
		finalTeardownRevertFn = origFinalTeardownRevert
	}
}

func defaultParseCommandArgs(args []string, values map[string]string) ([]string, error) {
	result := make([]string, len(args))
	for i, arg := range args {
		for k, v := range values {
			arg = strings.ReplaceAll(arg, "{"+k+"}", v)
		}
		result[i] = arg
	}
	return result, nil
}

func TestRunRootFlushCacheError(t *testing.T) {
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		newConfigFlushCacheOptionsFnVal: func(canAddHost bool, canTrust string, customHostFile, customCertFile bool) *executor.ConfigFlushCacheOptions {
			if canAddHost || canTrust != "false" {
				return &executor.ConfigFlushCacheOptions{}
			}
			return nil
		},
	})
	defer restore()
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode == common.ErrSuccess {
		t.Errorf("expected non-success for flush cache with empty FlushCacheValues, got %d", exitCode)
	}
}

func TestRunRootMulticastInvalid(t *testing.T) {
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		cfg: func() *launcher.Configuration {
			c := validLauncherConfig()
			c.Server.AnnounceMulticastGroups = []string{"not-a-multicast"}
			return c
		},
	})
	defer restore()
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != launcher.ErrAnnouncementMulticastGroup {
		t.Errorf("expected %d for invalid multicast group, got %d", launcher.ErrAnnouncementMulticastGroup, exitCode)
	}
}

func TestRunRootPortInvalid(t *testing.T) {
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		cfg: func() *launcher.Configuration {
			c := validLauncherConfig()
			c.Server.AnnouncePorts = []int{70000}
			return c
		},
	})
	defer restore()
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != launcher.ErrInvalidAnnouncePorts {
		t.Errorf("expected %d for invalid announce port, got %d", launcher.ErrInvalidAnnouncePorts, exitCode)
	}
}

func TestRunRootServerFoundByDiscovery(t *testing.T) {
	discoveredUUID := uuid.New()
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		discoverServersFnVal: func(gameTitle string, single bool, mc mapset.Set[netip.Addr], ports mapset.Set[uint16]) (uuid.UUID, net.IP, string, bool) {
			return discoveredUUID, net.ParseIP("192.168.1.100"), "", false
		},
		serverReadCACertFnVal: func(host string) *x509.Certificate {
			return &x509.Certificate{}
		},
		configLaunchAgentAndGameFnVal: func(e base.Executor, ce custom.Exec, as []string, s1, s2, s3 string) int {
			return common.ErrSuccess
		},
	})
	defer restore()
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != common.ErrSuccess {
		t.Errorf("expected success for server found by discovery, got %d", exitCode)
	}
}

func TestRunRootServerHostEmpty(t *testing.T) {
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		cfg: func() *launcher.Configuration {
			c := validLauncherConfig()
			c.Server.Start = "false"
			c.Server.Host = ""
			return c
		},
	})
	defer restore()
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != launcher.ErrInvalidServerHost {
		t.Errorf("expected %d for empty serverHost, got %d", launcher.ErrInvalidServerHost, exitCode)
	}
}

func TestRunRootServerHostIPv6(t *testing.T) {
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		cfg: func() *launcher.Configuration {
			c := validLauncherConfig()
			c.Server.Start = "false"
			c.Server.Host = "::1"
			return c
		},
	})
	defer restore()
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != launcher.ErrInvalidServerHost {
		t.Errorf("expected %d for IPv6 serverHost, got %d", launcher.ErrInvalidServerHost, exitCode)
	}
}

func TestRunRootServerHostResolutionFailure(t *testing.T) {
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		cfg: func() *launcher.Configuration {
			c := validLauncherConfig()
			c.Server.Start = "false"
			c.Server.Host = "192.168.1.50"
			return c
		},
		serverFilterServerIPsFnVal: func(id uuid.UUID, name, game string, addrs mapset.Set[netip.Addr]) (uuid.UUID, []server.MesuredIpAddress, *commonServer.AnnounceMessageDataSupportedLatest) {
			return uuid.Nil(), nil, nil
		},
	})
	defer restore()
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != launcher.ErrInvalidServerHost {
		t.Errorf("expected %d for server host resolution failure, got %d", launcher.ErrInvalidServerHost, exitCode)
	}
}

func TestRunRootServerExecutableNotFound(t *testing.T) {
	restore := applyOverrides(t, runRootOverrides{
		gameId:                       "age2",
		isAdmin:                      false,
		gameSupported:                true,
		serverGetExecutablePathFnVal: func(s string) string { return "" },
	})
	defer restore()
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != launcher.ErrServerExecutable {
		t.Errorf("expected %d for server executable not found, got %d", launcher.ErrServerExecutable, exitCode)
	}
}

func TestRunRootReadCertFailure(t *testing.T) {
	restore := applyOverrides(t, runRootOverrides{
		gameId:                "age2",
		isAdmin:               false,
		gameSupported:         true,
		serverReadCACertFnVal: func(host string) *x509.Certificate { return nil },
	})
	defer restore()
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != launcher.ErrReadCert {
		t.Errorf("expected %d for read cert failure, got %d", launcher.ErrReadCert, exitCode)
	}
}

func TestRunRootMapHostsFailure(t *testing.T) {
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		configMapHostsFnVal: func(s1, s2 string, b1, b2, b3, b4 bool) int {
			return common.ErrGeneral
		},
	})
	defer restore()
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != common.ErrGeneral {
		t.Errorf("expected %d for map hosts failure, got %d", common.ErrGeneral, exitCode)
	}
}

func TestRunRootAddCertFailure(t *testing.T) {
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		configAddCertFnVal: func(s1 string, u uuid.UUID, c *x509.Certificate, s2 string, b1, b2, b3 bool) int {
			return common.ErrGeneral
		},
	})
	defer restore()
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != common.ErrGeneral {
		t.Errorf("expected %d for add cert failure, got %d", common.ErrGeneral, exitCode)
	}
}

// A run whose client arguments never mention the signing key must not fetch it:
// the server only serves one when signing is configured, and a client that does
// not verify signatures has no use for the file.
func TestRunRootDoesNotFetchSigningKeyUnlessClientArgsUseIt(t *testing.T) {
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		configAddSigKeyFnVal: func(string) int {
			t.Error("the signing key was fetched although no client argument asks for it")
			return common.ErrSuccess
		},
	})
	defer restore()
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != common.ErrSuccess {
		t.Errorf("expected success without fetching a signing key, got %d", exitCode)
	}
}

// The key has to come from the server the run connected to: pointing the client
// at a key from anywhere else would make it verify against the wrong one.
func TestRunRootFetchesSigningKeyFromTheServerInUse(t *testing.T) {
	var gotHost string
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		cfg: func() *launcher.Configuration {
			c := validLauncherConfig()
			c.Client.Args = []string{"--sigkey-der={SigKeyFilePath}"}
			return c
		},
		configAddSigKeyFnVal: func(host string) int {
			gotHost = host
			return common.ErrSuccess
		},
	})
	defer restore()
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != common.ErrSuccess {
		t.Fatalf("expected success with a signing key, got %d", exitCode)
	}
	if gotHost != "127.0.0.1" {
		t.Errorf("signing key fetched from %q, want the server in use (127.0.0.1)", gotHost)
	}
}

// Without the key the client would verify catalogues against Microsoft's key and
// reject everything the server sends, so the run stops instead of launching a
// game that cannot work.
func TestRunRootSigningKeyFailureAborts(t *testing.T) {
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		cfg: func() *launcher.Configuration {
			c := validLauncherConfig()
			c.Client.Args = []string{"--sigkey-der={SigKeyFilePath}"}
			return c
		},
		configAddSigKeyFnVal: func(string) int { return launcher.ErrReadSigKey },
	})
	defer restore()
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != launcher.ErrReadSigKey {
		t.Errorf("expected %d for a missing signing key, got %d", launcher.ErrReadSigKey, exitCode)
	}
}

func TestRunRootIsolateUserDataFailure(t *testing.T) {
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		configIsolateUserDataFnVal: func(b1, b2 bool, s string) int {
			return common.ErrGeneral
		},
	})
	defer restore()
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != common.ErrGeneral {
		t.Errorf("expected %d for isolate user data failure, got %d", common.ErrGeneral, exitCode)
	}
}

func TestRunRootStartServerFailure(t *testing.T) {
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		configStartServerFnVal: func(s string, fs *pflag.FlagSet, v *cmdServer.Values, b bool) (int, string, *commonServer.AnnounceMessageDataSupportedLatest) {
			return common.ErrGeneral, "", nil
		},
	})
	defer restore()
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != common.ErrGeneral {
		t.Errorf("expected %d for start server failure, got %d", common.ErrGeneral, exitCode)
	}
}

func TestRunRootBattleServerManagerParseFailure(t *testing.T) {
	callCount := 0
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		cfg: func() *launcher.Configuration {
			c := validLauncherConfig()
			c.Server.BattleServerManager.Run = "true"
			return c
		},
		parseCommandArgsFn: func(args []string, values map[string]string) ([]string, error) {
			callCount++
			if callCount == 2 {
				return nil, errors.New("bs manager parse fail")
			}
			return defaultParseCommandArgs(args, values)
		},
	})
	defer restore()
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != launcher.ErrInvalidServerBattleServerManagerArgs {
		t.Errorf("expected %d for battle server manager parse failure, got %d", launcher.ErrInvalidServerBattleServerManagerArgs, exitCode)
	}
}

func TestRunRootLaunchAgentSuccess(t *testing.T) {
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age1",
		isAdmin:       false,
		gameSupported: true,
		configLaunchAgentAndGameFnVal: func(e base.Executor, ce custom.Exec, as []string, s1, s2, s3 string) int {
			return common.ErrSuccess
		},
	})
	defer restore()
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != common.ErrSuccess {
		t.Errorf("expected success for launch agent, got %d", exitCode)
	}
}

func TestRunRootServerFoundWithFilter(t *testing.T) {
	discoveredUUID := uuid.New()
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		cfg: func() *launcher.Configuration {
			c := validLauncherConfig()
			c.Server.Start = "false"
			c.Server.Host = "192.168.1.50"
			return c
		},
		serverFilterServerIPsFnVal: func(id uuid.UUID, name, game string, addrs mapset.Set[netip.Addr]) (uuid.UUID, []server.MesuredIpAddress, *commonServer.AnnounceMessageDataSupportedLatest) {
			fakeData := &commonServer.AnnounceMessageDataSupportedLatest{}
			return discoveredUUID, []server.MesuredIpAddress{{Ip: net.ParseIP("192.168.1.50")}}, fakeData
		},
		serverReadCACertFnVal: func(host string) *x509.Certificate {
			return &x509.Certificate{}
		},
		configLaunchAgentAndGameFnVal: func(e base.Executor, ce custom.Exec, as []string, s1, s2, s3 string) int {
			return common.ErrSuccess
		},
	})
	defer restore()
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != common.ErrSuccess {
		t.Errorf("expected success for server found with filter, got %d", exitCode)
	}
}

func TestRunRootServerNotFoundNoServerHost(t *testing.T) {
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		discoverServersFnVal: func(gameTitle string, single bool, mc mapset.Set[netip.Addr], ports mapset.Set[uint16]) (uuid.UUID, net.IP, string, bool) {
			return uuid.Nil(), nil, "", false
		},
		serverGetExecutablePathFnVal: func(s string) string { return s },
		serverReadCACertFnVal: func(host string) *x509.Certificate {
			return &x509.Certificate{}
		},
		configLaunchAgentAndGameFnVal: func(e base.Executor, ce custom.Exec, as []string, s1, s2, s3 string) int {
			return common.ErrSuccess
		},
	})
	defer restore()
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != common.ErrSuccess {
		t.Errorf("expected success when starting server after no discovery, got %d", exitCode)
	}
}

func TestRunRootCanUseInternetDisabledByConfig(t *testing.T) {
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		cfg: func() *launcher.Configuration {
			c := validLauncherConfig()
			c.Config.CanUseInternet = false
			return c
		},
		dnsConnectivityFnVal: func() bool { return true },
	})
	defer restore()
	origInternet := launcher.CanUseInternet
	defer func() {
		launcher.CanUseInternet = origInternet
		common.SetUseInternet(origInternet)
	}()
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != common.ErrSuccess {
		t.Fatalf("expected success, got %d", exitCode)
	}
	if launcher.CanUseInternet {
		t.Error("launcher.CanUseInternet should be false when config disables internet")
	}
}

func TestRunRootCanUseInternetProbeWhenConnectivity(t *testing.T) {
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		cfg: func() *launcher.Configuration {
			c := validLauncherConfig()
			c.Config.CanUseInternet = true
			return c
		},
		dnsConnectivityFnVal: func() bool { return true },
	})
	defer restore()
	origInternet := launcher.CanUseInternet
	defer func() {
		launcher.CanUseInternet = origInternet
		common.SetUseInternet(origInternet)
	}()
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != common.ErrSuccess {
		t.Fatalf("expected success, got %d", exitCode)
	}
	if !launcher.CanUseInternet {
		t.Error("launcher.CanUseInternet should be true when connectivity probe succeeds")
	}
}

func TestRunRootCanUseInternetProbeNoConnectivity(t *testing.T) {
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		cfg: func() *launcher.Configuration {
			c := validLauncherConfig()
			c.Config.CanUseInternet = true
			return c
		},
		dnsConnectivityFnVal: func() bool { return false },
	})
	defer restore()
	origInternet := launcher.CanUseInternet
	defer func() {
		launcher.CanUseInternet = origInternet
		common.SetUseInternet(origInternet)
	}()
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != common.ErrSuccess {
		t.Fatalf("expected success, got %d", exitCode)
	}
	if launcher.CanUseInternet {
		t.Error("launcher.CanUseInternet should be false when connectivity probe fails")
	}
}

func TestRunRootCanTrustCertificateAuto(t *testing.T) {
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		cfg: func() *launcher.Configuration {
			c := validLauncherConfig()
			c.Config.Certificate.CanTrustInPc = "auto"
			return c
		},
	})
	defer restore()
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != common.ErrSuccess {
		t.Errorf("expected success for canTrustCertificate auto, got %d", exitCode)
	}
}

// Regression: the launcher used to wait 10s for a leftover 'config-admin-agent'
// to exit on its own, which never happens because nothing asks it to. It then
// reused the stale agent, which still held the previous session's mapped-ips and
// certificate state, so the next setUp failed with "already mapped". It must ask
// the agent to stop instead.
func TestRunRootStopsLeftoverConfigAdminAgent(t *testing.T) {
	stopAgentCalls := 0
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		cfg:           validLauncherConfig,
		// Only the config-admin-agent looks alive; agent.exe must not.
		processFn: func(name string) (string, *os.Process, error) {
			if strings.Contains(name, executables.LauncherConfigAdminAgent) {
				return "", &os.Process{Pid: 4242}, nil
			}
			return "", nil, nil
		},
		configRunStopAgentFnVal: func() *commonExecutor.Result {
			stopAgentCalls++
			return &commonExecutor.Result{ExitCode: common.ErrSuccess}
		},
	})
	defer restore()
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	if _, exitCode := Run(context.Background(), fs); exitCode != common.ErrSuccess {
		t.Fatalf("stopping a leftover agent must not fail the launch, got %d", exitCode)
	}
	if stopAgentCalls != 1 {
		t.Errorf("stopAgent called %d times, want exactly 1", stopAgentCalls)
	}
}

// The old code waited on the leftover process, which is the behaviour this
// replaced. It must not wait at all for config-admin-agent, or every launch
// after a leak stalls before doing anything.
func TestRunRootDoesNotWaitForLeftoverConfigAdminAgent(t *testing.T) {
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		cfg:           validLauncherConfig,
		processFn: func(name string) (string, *os.Process, error) {
			if strings.Contains(name, executables.LauncherConfigAdminAgent) {
				return "", &os.Process{Pid: 4242}, nil
			}
			return "", nil, nil
		},
		configRunStopAgentFnVal: func() *commonExecutor.Result {
			return &commonExecutor.Result{ExitCode: common.ErrSuccess}
		},
		waitForProcessFnVal: func(_ context.Context, proc *os.Process, d *time.Duration) bool {
			t.Errorf("waited for pid %d; the leftover agent must be asked to stop, not waited on", proc.Pid)
			return true
		},
	})
	defer restore()
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	if _, exitCode := Run(context.Background(), fs); exitCode != common.ErrSuccess {
		t.Fatalf("got %d", exitCode)
	}
}

// No agent running means nothing to stop and no child process spawned.
func TestRunRootNoStopAgentWhenNoneRunning(t *testing.T) {
	stopAgentCalls := 0
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		cfg:           validLauncherConfig,
		processFn:     func(string) (string, *os.Process, error) { return "", nil, nil },
		configRunStopAgentFnVal: func() *commonExecutor.Result {
			stopAgentCalls++
			return &commonExecutor.Result{ExitCode: common.ErrSuccess}
		},
	})
	defer restore()
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	if _, exitCode := Run(context.Background(), fs); exitCode != common.ErrSuccess {
		t.Fatalf("got %d", exitCode)
	}
	if stopAgentCalls != 0 {
		t.Errorf("stopAgent called %d times with no agent running, want 0", stopAgentCalls)
	}
}

// Regression: a failed stop must be reported but must not abort the launch. The
// launcher's job at that point is to clean up, not to refuse to start.
func TestRunRootSurvivesFailedStopAgent(t *testing.T) {
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		cfg:           validLauncherConfig,
		processFn: func(name string) (string, *os.Process, error) {
			if strings.Contains(name, executables.LauncherConfigAdminAgent) {
				return "", &os.Process{Pid: 4242}, nil
			}
			return "", nil, nil
		},
		configRunStopAgentFnVal: func() *commonExecutor.Result {
			return &commonExecutor.Result{Err: errors.New("stop failed"), ExitCode: 1}
		},
	})
	defer restore()
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	if _, exitCode := Run(context.Background(), fs); exitCode != common.ErrSuccess {
		t.Fatalf("a failed agent stop must not fail the launch, got %d", exitCode)
	}
}

// Regression: the signal handler and the deferred cleanup both used to run
// config.Revert() and lock.Unlock() with no guard, so a Ctrl+C arriving while
// the main path was finishing spawned two config.exe reverts over one hosts
// lock and two stop-agent clients on one named pipe, and os.Exit could truncate
// a revert still in flight. Teardown must happen at most once, and the second
// caller must wait rather than race past.
func TestRunRootTeardownRunsOnceUnderSignal(t *testing.T) {
	var sigs chan<- os.Signal
	unlocked := make(chan struct{}, 4)

	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		cfg:           validLauncherConfig,
		newPidLock: func() fileLock.Locker {
			return &fakePidLocker{}
		},
	})
	defer restore()

	// Own the pid lock so Unlock is observable.
	locker := &countingLocker{onUnlock: func() { unlocked <- struct{}{} }}
	origPidLock := newPidLockFn
	newPidLockFn = func() fileLock.Locker { return locker }
	t.Cleanup(func() { newPidLockFn = origPidLock })

	origSignal := signalNotifyFn
	origStop := signalStopFn
	signalNotifyFn = func(c chan<- os.Signal, _ ...os.Signal) { sigs = c }
	signalStopFn = func(chan<- os.Signal) {}
	t.Cleanup(func() { signalNotifyFn = origSignal; signalStopFn = origStop })

	// Hold runRoot inside the "a previous agent is still running" wait so the
	// signal lands while the main path is still running, which is the race.
	waiting := make(chan struct{})
	release := make(chan struct{})
	origWait := commonProcessWaitForProcessFn
	commonProcessWaitForProcessFn = func(_ context.Context, _ *os.Process, _ *time.Duration) bool {
		close(waiting)
		<-release
		return true
	}
	t.Cleanup(func() { commonProcessWaitForProcessFn = origWait })

	origProcess := commonProcessProcessFn
	commonProcessProcessFn = func(name string) (string, *os.Process, error) {
		if strings.Contains(name, executables.LauncherAgent) {
			return "", &os.Process{Pid: 1}, nil
		}
		return "", nil, nil
	}
	t.Cleanup(func() { commonProcessProcessFn = origProcess })

	done := make(chan struct{})
	go func() {
		defer close(done)
		fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
		_, _ = Run(context.Background(), fs)
	}()

	<-waiting
	sigs <- syscall.SIGINT
	// Wait for the signal path to finish its teardown before letting the main
	// path return, so both definitely reach teardown.
	select {
	case <-unlocked:
	case <-time.After(10 * time.Second):
		t.Fatal("signal path never completed teardown")
	}
	close(release)
	<-done

	if n := locker.calls(); n != 1 {
		t.Errorf("lock unlocked %d times, want exactly 1", n)
	}
}

// countingLocker records Unlock calls.
type countingLocker struct {
	fakePidLocker
	calls32  atomic.Int32
	onUnlock func()
}

func (c *countingLocker) Unlock() error {
	c.calls32.Add(1)
	if c.onUnlock != nil {
		c.onUnlock()
	}
	return nil
}

func (c *countingLocker) calls() int32 { return c.calls32.Load() }

// Regression: the old prompt only had "press enter", so there was no way to
// decline. A declined confirmation must abort with its own exit code, and
// nothing may be started on the user's behalf.
func TestRunRootServerStartCanceled(t *testing.T) {
	dlg := &fakeDialog{confirm: false}
	startServerCalls := 0
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		dialogNewFnVal: func() launcher.Dialog {
			return dlg
		},
		configStartServerFnVal: func(string, *pflag.FlagSet, *cmdServer.Values, bool) (int, string, *commonServer.AnnounceMessageDataSupportedLatest) {
			startServerCalls++
			return common.ErrSuccess, "127.0.0.1", nil
		},
	})
	defer restore()
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	if _, exitCode := Run(context.Background(), fs); exitCode != launcher.ErrServerStartCanceled {
		t.Fatalf("got %d, want %d", exitCode, launcher.ErrServerStartCanceled)
	}
	if dlg.confirmCalls != 1 {
		t.Errorf("the confirmation was asked %d times, want 1", dlg.confirmCalls)
	}
	if startServerCalls != 0 {
		t.Errorf("the server was started %d times after the user canceled", startServerCalls)
	}
}

func TestRunRootServerStartConfirmed(t *testing.T) {
	dlg := &fakeDialog{confirm: true}
	var gotValues *cmdServer.Values
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		dialogNewFnVal: func() launcher.Dialog {
			return dlg
		},
		configStartServerFnVal: func(_ string, _ *pflag.FlagSet, v *cmdServer.Values, b bool) (int, string, *commonServer.AnnounceMessageDataSupportedLatest) {
			gotValues = v
			return common.ErrSuccess, "127.0.0.1", nil
		},
	})
	defer restore()
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	if _, exitCode := Run(context.Background(), fs); exitCode != common.ErrSuccess {
		t.Fatalf("got %d, want success", exitCode)
	}
	if dlg.confirmCalls != 1 {
		t.Errorf("the confirmation was asked %d times, want 1", dlg.confirmCalls)
	}
	if gotValues == nil {
		t.Fatal("the server was never started")
	}
	if len(gotValues.GameIds) != 1 || gotValues.GameIds[0] != "age2" {
		t.Errorf("server started with game ids %v, want [age2]", gotValues.GameIds)
	}
}

// The dialog double answers false, so a call would surface as an unexpected
// exit code rather than as a silent false positive.
func TestRunRootServerStartWithoutConfirmationSkipsDialog(t *testing.T) {
	dlg := &fakeDialog{confirm: false}
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		cfg: func() *launcher.Configuration {
			c := validLauncherConfig()
			c.Server.StartWithoutConfirmation = true
			return c
		},
		dialogNewFnVal: func() launcher.Dialog {
			return dlg
		},
	})
	defer restore()
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	if _, exitCode := Run(context.Background(), fs); exitCode != common.ErrSuccess {
		t.Fatalf("got %d, want success without asking", exitCode)
	}
	if dlg.confirmCalls != 0 {
		t.Errorf("the confirmation was asked %d times, want 0", dlg.confirmCalls)
	}
}

// The header used to announce the config files and the game three times over: in
// the summary at the top, in a line of its own where they were loaded, and once
// more as "Game age2." when the game was about to be looked for. One place is
// enough, and the phases have to be visible as headings.
func TestRunRootHeaderHasNoDuplicates(t *testing.T) {
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		dialogNewFnVal: func() launcher.Dialog {
			return &fakeDialog{confirm: true}
		},
	})
	defer restore()
	// The headings and the summary are drawn by the Presenter, so a test that
	// asserts on them has to install one that draws somewhere it can read.
	installFrontend(t, stdoutReporter{}, stdoutPresenter{})
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	out := captureStdout(t, func() {
		if _, exitCode := Run(context.Background(), fs); exitCode != common.ErrSuccess {
			t.Errorf("got %d, want success", exitCode)
		}
	})
	for _, gone := range []string{
		"Using main config file",
		"Using game config file",
		"Game age2",
		"Dialog backend",
	} {
		if strings.Contains(out, gone) {
			t.Errorf("%q is printed more than once, got:\n%s", gone, out)
		}
	}
	for _, want := range []string{"Configuration", "Initial teardown", "Execution"} {
		if !strings.Contains(out, want) {
			t.Errorf("the %q heading is missing, got:\n%s", want, out)
		}
	}
	// The teardown of what the previous run left behind always happens, and it is
	// its own phase before Execution. The teardown of this run's own changes must
	// not add a second one: on a clean run it has nothing to undo, and a heading
	// over nothing is worse than no heading. The two are named apart, so one can
	// never be mistaken for the other.
	if n := strings.Count(out, "teardown"); n != 1 {
		t.Errorf("a teardown heading appears %d times, want 1, got:\n%s", n, out)
	}
	if strings.Contains(out, "Final teardown") {
		t.Errorf("a clean run must not announce a final teardown, got:\n%s", out)
	}
	// And the phases have to be in the order they happen in.
	configuration := strings.Index(out, "Configuration")
	teardown := strings.Index(out, "Initial teardown")
	execution := strings.Index(out, "Execution")
	if !(configuration < teardown && teardown < execution) {
		t.Errorf("phases out of order, got:\n%s", out)
	}
	// The game is named exactly once, in the summary.
	if n := strings.Count(out, "age2"); n != 1 {
		t.Errorf("the game is named %d times, want 1, got:\n%s", n, out)
	}
}

// stdoutReporter writes everything undecorated to the standard output, so a test
// that asserts on what a run printed can capture it.
//
// It stands in for the console's reporter, which decorates and writes to the log
// file as well. The decoration is that frontend's business and is covered where
// it lives.
type stdoutReporter struct{ launcher.Discard }

func (stdoutReporter) Ok(f string, a ...any)     { fmt.Println(fmt.Sprintf(f, a...)) }
func (stdoutReporter) Fail(f string, a ...any)   { fmt.Println(fmt.Sprintf(f, a...)) }
func (stdoutReporter) Warn(f string, a ...any)   { fmt.Println(fmt.Sprintf(f, a...)) }
func (stdoutReporter) Info(f string, a ...any)   { fmt.Println(fmt.Sprintf(f, a...)) }
func (stdoutReporter) Step(f string, a ...any)   { fmt.Println(fmt.Sprintf(f, a...)) }
func (stdoutReporter) Detail(f string, a ...any) { fmt.Println(fmt.Sprintf(f, a...)) }
func (stdoutReporter) Fault(f string, a ...any)  { fmt.Println(fmt.Sprintf(f, a...)) }
func (stdoutReporter) Println(a ...any)          { fmt.Println(a...) }
func (stdoutReporter) Printf(f string, a ...any) { fmt.Printf(f, a...) }

// installFrontend points the session at a reporter and a presenter for the
// duration of a test.
func installFrontend(t *testing.T, r launcher.Reporter, p launcher.Presenter) {
	t.Helper()
	installReporter(t, r)
	orig := launcher.ActivePresenter()
	t.Cleanup(func() { launcher.SetPresenter(orig) })
	launcher.SetPresenter(p)
}

// stdoutPresenter draws on the standard output, undecorated, so a test that
// asserts on what a run drew can capture it.
type stdoutPresenter struct{ launcher.SilentPresenter }

func (stdoutPresenter) Banner(program, version string) { fmt.Printf("%s %s\n", program, version) }
func (stdoutPresenter) Section(title string)           { fmt.Printf("\n%s\n", title) }
func (stdoutPresenter) KV(_ int, key, value string)    { fmt.Printf("%s: %s\n", key, value) }

func (stdoutPresenter) Start(label string) launcher.Spinner {
	fmt.Println(label)
	return &stdoutSpinner{}
}

func (stdoutPresenter) BeginProgress() launcher.Progress { return &stdoutProgress{} }
func (stdoutPresenter) ClearProgress()                   {}

type stdoutSpinner struct{}

func (*stdoutSpinner) Done(f string, a ...any) { fmt.Println(fmt.Sprintf(f, a...)) }
func (*stdoutSpinner) Fail(f string, a ...any) { fmt.Println(fmt.Sprintf(f, a...)) }
func (*stdoutSpinner) Info(f string, a ...any) { fmt.Println(fmt.Sprintf(f, a...)) }
func (*stdoutSpinner) Stop()                   {}

type stdoutProgress struct{}

func (*stdoutProgress) Set(int) {}
func (*stdoutProgress) Done()   {}
func (*stdoutProgress) Fail()   {}

// The session has to run the real setup command, because that is what marks that
// a revert may be needed.
//
// The marker lives inside Config.RunSetupCommand, and the session reaches it
// through an injectable that the test harness replaces with a fake that succeeds.
// So "the real one runs" is the half of this that can be observed from here: the
// command in this test does not exist, so the real one fails, and the run says so.
// The marker itself is asserted where it is set, in the operations package.
//
// What is deliberately not asserted here is that the revert command then runs.
// That depends on a store in the temporary directory and on a global file logger,
// both of which every test in this process shares, and the teardown consumes the
// store when it does run: the question is real but it is not answerable from
// here without making the harness own that state.
func TestRunRunsTheRealSetupCommand(t *testing.T) {
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		cfg: func() *launcher.Configuration {
			c := validLauncherConfig()
			// A command that does not exist, so the real setup command fails
			// here and the run goes no further.
			c.Config.SetupCommand = []string{"no-such-setup-command"}
			return c
		},
		configRunSetupCommandFnVal: config.RunSetupCommand,
	})
	defer restore()

	rec := &recordingReporter{}
	installFrontend(t, rec, stdoutPresenter{})

	_, exitCode := Run(context.Background(), pflag.NewFlagSet("test", pflag.ContinueOnError))
	if exitCode != launcher.ErrSetupCommand {
		t.Fatalf("exit code = %d, want %d from the setup command", exitCode, launcher.ErrSetupCommand)
	}
	// The fake the harness installs elsewhere returns success, which would end the
	// run here with no complaint at all. A reported failure is the proof that the
	// real command ran.
	said := false
	for _, line := range rec.faults {
		if strings.Contains(line, "no-such-setup-command") {
			said = true
		}
	}
	if !said {
		t.Errorf("the setup command's own failure was never reported, faults: %q", rec.faults)
	}
}

// The game is found first and the server it will use is verified next, before
// any pass changes the machine. With a standalone API server the session then
// runs its API pass — probe, certificate, mapping — and the server's own
// afterwards, both server passes marked as the split's root half, and the game's
// bundle receiving both certificates.
func TestRunRootApiSeparateRunsItsPassesFirstAndSplit(t *testing.T) {
	var order []string
	record := func(step string) string {
		order = append(order, step)
		return step
	}
	apiCert := &x509.Certificate{}
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		cfg: func() *launcher.Configuration {
			c := validLauncherConfig()
			c.Server.Start = "false"
			c.Server.Host = "192.168.1.50"
			c.Server.Api.Host = "10.1.2.3"
			return c
		},
		serverFilterServerIPsFnVal: func(id uuid.UUID, name, game string, addrs mapset.Set[netip.Addr]) (uuid.UUID, []server.MesuredIpAddress, *commonServer.AnnounceMessageDataSupportedLatest) {
			record("resolve-server")
			return uuid.New(), []server.MesuredIpAddress{{Ip: net.ParseIP("192.168.1.50")}}, &commonServer.AnnounceMessageDataSupportedLatest{}
		},
		serverProbeApiFnVal: func(string, bool, *x509.CertPool) (int, error) {
			record("probe-api")
			return http.StatusOK, nil
		},
		serverReadApiCACertFnVal: func(string) *x509.Certificate {
			record("read-api-cert")
			return apiCert
		},
		configMapApiHostsFnVal: func(string, string, bool, bool, bool) int {
			record("map-api-hosts")
			return common.ErrSuccess
		},
		configAddApiCertFnVal: func(string, *x509.Certificate, string, bool, bool) int {
			record("add-api-cert")
			return common.ErrSuccess
		},
		configMapHostsFnVal: func(s1, s2 string, b1, b2, b3, b4 bool) int {
			record("map-hosts")
			if !b4 {
				t.Error("the server's host pass ran without knowing the API is separate")
			}
			return common.ErrSuccess
		},
		configAddCertFnVal: func(s1 string, u uuid.UUID, c *x509.Certificate, s2 string, b1, b2, b3 bool) int {
			record("add-cert")
			if !b3 {
				t.Error("the server's certificate pass ran without knowing the API is separate")
			}
			return common.ErrSuccess
		},
		configAddCACertToGameFnVal: func(string, uuid.UUID, *x509.Certificate, string, string, bool, bool, bool) int {
			record("add-game-ca")
			return common.ErrSuccess
		},
		configAddApiCACertToGameFnVal: func(string, *x509.Certificate, string, string, bool, bool) int {
			record("add-game-api-ca")
			return common.ErrSuccess
		},
		configLaunchAgentAndGameFnVal: func(base.Executor, custom.Exec, []string, string, string, string) int {
			record("launch")
			return common.ErrSuccess
		},
	})
	defer restore()
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != common.ErrSuccess {
		t.Fatalf("expected a successful run with a separate API server, got %d", exitCode)
	}
	want := []string{
		"resolve-server",
		"probe-api", "read-api-cert", "map-api-hosts", "add-api-cert",
		"map-hosts", "add-cert", "add-game-ca", "add-game-api-ca", "launch",
	}
	if len(order) != len(want) {
		t.Fatalf("the session ran %v, want %v", order, want)
	}
	for i, step := range want {
		if order[i] != step {
			t.Fatalf("step %d was %s, want %s (full order %v)", i, order[i], step, order)
		}
	}
}

// A probe that does not answer 200 stops the run before anything touches the
// machine: the server the run uses is verified first, and the API server whose
// failure ends the run is the first thing configured after it.
func TestRunRootApiProbeFailureRunsNothingElse(t *testing.T) {
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		cfg: func() *launcher.Configuration {
			c := validLauncherConfig()
			c.Server.Start = "false"
			c.Server.Host = "192.168.1.50"
			c.Server.Api.Host = "10.1.2.3"
			return c
		},
		serverFilterServerIPsFnVal: func(uuid.UUID, string, string, mapset.Set[netip.Addr]) (uuid.UUID, []server.MesuredIpAddress, *commonServer.AnnounceMessageDataSupportedLatest) {
			return uuid.New(), []server.MesuredIpAddress{{Ip: net.ParseIP("192.168.1.50")}}, &commonServer.AnnounceMessageDataSupportedLatest{}
		},
		serverProbeApiFnVal: func(string, bool, *x509.CertPool) (int, error) {
			return http.StatusServiceUnavailable, nil
		},
		serverReadApiCACertFnVal: func(string) *x509.Certificate {
			t.Error("the API certificate was read although the probe did not answer 200")
			return &x509.Certificate{}
		},
		configMapApiHostsFnVal: func(string, string, bool, bool, bool) int {
			t.Error("the API domains were mapped although the probe did not answer 200")
			return common.ErrSuccess
		},
		configAddApiCertFnVal: func(string, *x509.Certificate, string, bool, bool) int {
			t.Error("the API certificate was trusted although the probe did not answer 200")
			return common.ErrSuccess
		},
		configMapHostsFnVal: func(string, string, bool, bool, bool, bool) int {
			t.Error("the root domains were mapped although the probe did not answer 200")
			return common.ErrSuccess
		},
	})
	defer restore()
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != launcher.ErrApiServerUnreachable {
		t.Fatalf("expected %d for an API probe that does not answer 200, got %d", launcher.ErrApiServerUnreachable, exitCode)
	}
}

// tempRevertStores reemplaza los dos ArgsStore globales por ficheros temporales,
// igual que en ops: ningún test puede leer ni escribir el store legacy ni el
// store de comandos del usuario real.
func tempRevertStores(t *testing.T) {
	t.Helper()
	origConfig := launcherCommon.RevertConfigStore
	origCommand := launcherCommon.RevertCommandStore
	launcherCommon.RevertConfigStore = launcherCommon.NewArgsStore(filepath.Join(t.TempDir(), "revert_config.txt"))
	launcherCommon.RevertCommandStore = launcherCommon.NewArgsStore(filepath.Join(t.TempDir(), "revert_command.txt"))
	t.Cleanup(func() {
		launcherCommon.RevertConfigStore = origConfig
		launcherCommon.RevertCommandStore = origCommand
	})
}

// Los recorders que safeRevertSeams instala cuentan sus llamadas aquí: los
// tests pueden leerlos, pero ninguno ejecuta nada real.
var (
	safeInitialRevertCalls atomic.Int32
	safeFinalRevertCalls   atomic.Int32
)

// safeRevertSeams instala, para todo test que ejecute una sesión, los valores
// que mantienen el teardown lejos de la máquina real: el revert del teardown
// inicial y el del final pasan a ser recorders que no ejecutan nada (ningún
// KillAgent sondeando un launcher-agent sobrante, ningún ConfigRevert leyendo
// el store legacy y el journal del usuario que ejecuta los tests), los dos
// stores viven en ficheros temporales y el directorio de configuración del
// usuario —de donde journal.DefaultPath saca la ruta del journal— resuelve
// dentro de uno temporal. Un test que inyecte sus propios recorders lo hace
// después de esto, así que los suyos ganan sin perder el aislamiento.
func safeRevertSeams(t *testing.T) {
	t.Helper()
	tempRevertStores(t)
	t.Setenv("AppData", t.TempDir())         // os.UserConfigDir en Windows
	t.Setenv("XDG_CONFIG_HOME", t.TempDir()) // os.UserConfigDir en Linux
	t.Setenv("HOME", t.TempDir())            // os.UserConfigDir en darwin
	safeInitialRevertCalls.Store(0)
	safeFinalRevertCalls.Store(0)
	origInitial, origFinal := initialConfigRevertFn, finalTeardownRevertFn
	initialConfigRevertFn = func(gameId string, logRoot string, headless bool, out io.Writer, optionsFn func(*commonExecutor.Options), runRevertFn func([]string, bool, io.Writer, func(*commonExecutor.Options)) *commonExecutor.Result) bool {
		safeInitialRevertCalls.Add(1)
		return true
	}
	finalTeardownRevertFn = func() { safeFinalRevertCalls.Add(1) }
	t.Cleanup(func() { initialConfigRevertFn, finalTeardownRevertFn = origInitial, origFinal })
}

// revertInitialBuffer solo ejecuta el callback del buffer del teardown inicial,
// que es el que llama al revert de configuración. El resto de buffers (el del
// revert command, por ejemplo) no ejecutan su callback: ejecutarlo correría un
// comando guardado, que no es lo que estos tests observan.
func revertInitialBuffer(t *testing.T) func(string, func(io.Writer)) error {
	t.Helper()
	return func(name string, fn func(io.Writer)) error {
		if name == "config_revert_initial" {
			fn(nil)
		}
		return nil
	}
}

// configRevertRecorder devuelve un sustituto del seam initialConfigRevertFn que
// cuenta sus llamadas y anota el gameId recibido, sin ejecutar revert alguno.
func configRevertRecorder(calls *[]string) func(string, string, bool, io.Writer, func(*commonExecutor.Options), func([]string, bool, io.Writer, func(*commonExecutor.Options)) *commonExecutor.Result) bool {
	return func(gameId string, _ string, _ bool, _ io.Writer, _ func(*commonExecutor.Options), _ func([]string, bool, io.Writer, func(*commonExecutor.Options)) *commonExecutor.Result) bool {
		*calls = append(*calls, gameId)
		return true
	}
}

// (a) Un paso intermedio que falla deja la máquina cambiada, así que el teardown
// final debe revertir exactamente una vez; el teardown inicial (punto de
// recuperación de lo pendiente de cualquier juego) también corre exactamente una
// vez y siempre con gameId vacío. Las frases de narración de las dos fases de
// teardown no cambian: la GUI las empareja literalmente.
func TestRunRootFailedStepRunsInitialAndFinalTeardownRevertOnce(t *testing.T) {
	var initialGameIds []string
	finalCalls := 0
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		configMapHostsFnVal: func(string, string, bool, bool, bool, bool) int {
			return common.ErrGeneral
		},
		bufferFn:                 revertInitialBuffer(t),
		initialConfigRevertFnVal: configRevertRecorder(&initialGameIds),
		finalTeardownRevertFnVal: func() { finalCalls++ },
	})
	defer restore()
	// Con argumentos en el store legacy el anuncio de la fase es honesto sin
	// leer ningún journal real; se siembra tras applyOverrides, que instala
	// los stores temporales que este test usa.
	if err := launcherCommon.RevertConfigStore.Store([]string{"--ip"}); err != nil {
		t.Fatal(err)
	}

	installFrontend(t, stdoutReporter{}, stdoutPresenter{})
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	out := captureStdout(t, func() {
		if _, exitCode := Run(context.Background(), fs); exitCode != common.ErrGeneral {
			t.Errorf("exit code = %d, want %d for the failing host mapping", exitCode, common.ErrGeneral)
		}
	})
	if finalCalls != 1 {
		t.Errorf("finalTeardownRevertFn called %d times, want exactly 1", finalCalls)
	}
	if len(initialGameIds) != 1 {
		t.Fatalf("initialConfigRevertFn called %d times, want exactly 1", len(initialGameIds))
	}
	if initialGameIds[0] != "" {
		t.Errorf("initialConfigRevertFn gameId = %q, want the empty game (every game's pending work)", initialGameIds[0])
	}
	if !strings.Contains(out, "Initial teardown") {
		t.Errorf("the %q heading is missing, got:\n%s", "Initial teardown", out)
	}
	if !strings.Contains(out, "Final teardown") {
		t.Errorf("the %q heading is missing, got:\n%s", "Final teardown", out)
	}
	if !strings.Contains(out, "Cleaning up (if needed)...") {
		t.Errorf("the initial teardown's step line is missing, got:\n%s", out)
	}
}

// (b) Un run con éxito no tiene nada que deshacer al salir: el launcher-agent
// hace la limpieza cuando el juego termina. El teardown inicial, en cambio,
// sigue corriendo una vez con gameId vacío.
func TestRunRootSuccessfulRunSkipsFinalTeardownRevert(t *testing.T) {
	var initialGameIds []string
	finalCalls := 0
	restore := applyOverrides(t, runRootOverrides{
		gameId:                   "age2",
		isAdmin:                  false,
		gameSupported:            true,
		bufferFn:                 revertInitialBuffer(t),
		initialConfigRevertFnVal: configRevertRecorder(&initialGameIds),
		finalTeardownRevertFnVal: func() { finalCalls++ },
	})
	defer restore()

	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	if _, exitCode := Run(context.Background(), fs); exitCode != common.ErrSuccess {
		t.Fatalf("exit code = %d, want success", exitCode)
	}
	if finalCalls != 0 {
		t.Errorf("finalTeardownRevertFn called %d times on a successful run, want 0", finalCalls)
	}
	if len(initialGameIds) != 1 || initialGameIds[0] != "" {
		t.Errorf("initialConfigRevertFn calls = %v, want exactly one with the empty game", initialGameIds)
	}
}

// (c) Dos sesiones con comandos de revert distintos no se fusionan: el segundo
// Run deja el store con exactamente su comando. La unión (el Store de siempre)
// produciría a.exe|-x|b.exe|-y, que ejecutaría los dos comandos mezclados.
func TestRunRootRevertCommandReplacesNotMerges(t *testing.T) {
	runs := 0
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
		cfg: func() *launcher.Configuration {
			c := validLauncherConfig()
			runs++
			if runs == 1 {
				c.Config.RevertCommand = []string{"a.exe", "-x"}
			} else {
				c.Config.RevertCommand = []string{"b.exe", "-y"}
			}
			return c
		},
	})
	defer restore()

	wantCommands := [][]string{{"a.exe", "-x"}, {"b.exe", "-y"}}
	for i, want := range wantCommands {
		if _, exitCode := Run(context.Background(), pflag.NewFlagSet("test", pflag.ContinueOnError)); exitCode != common.ErrSuccess {
			t.Fatalf("run %d exited with %d, want success", i+1, exitCode)
		}
		err, flags := launcherCommon.RevertCommandStore.Load()
		if err != nil {
			t.Fatalf("run %d: loading the store: %v", i+1, err)
		}
		if len(flags) != len(want) {
			t.Fatalf("run %d: RevertCommandStore holds %v, want exactly %v", i+1, flags, want)
		}
		for j := range want {
			if flags[j] != want[j] {
				t.Fatalf("run %d: RevertCommandStore holds %v, want exactly %v", i+1, flags, want)
			}
		}
	}
}

// T1: an invalid data path must never resolve to the directory the binaries
// live in. Client.Isolation.Path == "" used to be treated as an explicit path
// (common.ParsePath("") == cwd == the exe dir after ChdirToExe), silently
// isolating the user data inside the binaries' directory. From now on "" must
// mean exactly the same as "auto": autodetection via configIsolationPathFn,
// never an explicit ParsePath call.
func TestRunRootEmptyIsolationPathBehavesLikeAuto(t *testing.T) {
	runCase := func(t *testing.T, isolationPath string) (parsePathCalls int, isolationCalls int) {
		t.Helper()
		restore := applyOverrides(t, runRootOverrides{
			gameId:        "age2",
			isAdmin:       false,
			gameSupported: true,
		})
		defer restore()
		configIsolationPathFn = func(base.Executor) string {
			isolationCalls++
			return t.TempDir()
		}
		commonParsePathFn = func(slice []string, _ map[string]string) (os.FileInfo, string, error) {
			parsePathCalls++
			// Same behavior as the applyOverrides default: any parsed path is
			// an existing directory, so only the call count can differ between
			// the two variants.
			return fakeFileInfo{isDir: true}, t.TempDir(), nil
		}
		origIsolate := configIsolateUserDataFn
		isolateCalls := 0
		configIsolateUserDataFn = func(b1, b2 bool, path string) int {
			isolateCalls++
			return origIsolate(b1, b2, path)
		}
		c := validLauncherConfig()
		c.Client.Isolation.Path = isolationPath
		initConfigFn = func(*pflag.FlagSet) *launcher.Configuration { return c }
		fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
		_, exitCode := Run(context.Background(), fs)
		if exitCode != common.ErrSuccess {
			t.Fatalf("exit code = %d, want %d", exitCode, common.ErrSuccess)
		}
		if isolateCalls == 0 {
			t.Fatal("the run never reached the user data isolation step")
		}
		return
	}

	for _, tc := range []struct {
		name string
		path string
	}{
		{"auto", launcher.ModeAuto},
		{"empty", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parsePathCalls, isolationCalls := runCase(t, tc.path)
			if isolationCalls != 1 {
				t.Errorf("configIsolationPathFn calls = %d, want 1 (autodetection must run for %q)", isolationCalls, tc.path)
			}
			baselineParsePathCalls, _ := runCase(t, launcher.ModeAuto)
			if parsePathCalls != baselineParsePathCalls {
				t.Errorf("ParsePath calls = %d, want %d (as with \"auto\"): an empty Isolation.Path must not be parsed as an explicit path", parsePathCalls, baselineParsePathCalls)
			}
		})
	}
}

// T1: when the autodetection itself cannot find an isolation path, the run
// must fail with ErrInvalidIsolationPath instead of falling back to the
// process' directory.
func TestRunRootFailedAutoIsolationPathFailsRun(t *testing.T) {
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
	})
	defer restore()
	configIsolationPathFn = func(base.Executor) string { return "" }
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != launcher.ErrInvalidIsolationPath {
		t.Errorf("exit code = %d, want %d for a failed isolation autodetection", exitCode, launcher.ErrInvalidIsolationPath)
	}
}

// T1: a data path that resolves to the directory of the process (which is the
// directory of the binaries in production, because they ChdirToExe) must be
// rejected with ErrInvalidIsolationPath before any user data isolation or
// autodetection happens.
func TestRunRootIsolationPathEqualToProcessDirRejected(t *testing.T) {
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		isAdmin:       false,
		gameSupported: true,
	})
	defer restore()
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	configIsolationPathFn = func(base.Executor) string {
		t.Error("configIsolationPathFn must not run when an explicit isolation path was rejected")
		return ""
	}
	commonParsePathFn = func([]string, map[string]string) (os.FileInfo, string, error) {
		// The "explicit" path parses fine to the process' directory: only the
		// equality guard must reject it.
		return fakeFileInfo{isDir: true}, cwd, nil
	}
	isolateUserDataCalled := false
	origIsolate := configIsolateUserDataFn
	configIsolateUserDataFn = func(bool, bool, string) int {
		isolateUserDataCalled = true
		return origIsolate(false, false, "")
	}
	c := validLauncherConfig()
	// Non-empty and non-"auto" so the run takes the explicit path branch.
	c.Client.Isolation.Path = "explicit/path/from/config"
	initConfigFn = func(*pflag.FlagSet) *launcher.Configuration { return c }
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	_, exitCode := Run(context.Background(), fs)
	if exitCode != launcher.ErrInvalidIsolationPath {
		t.Errorf("exit code = %d, want %d for an isolation path equal to the process directory", exitCode, launcher.ErrInvalidIsolationPath)
	}
	if isolateUserDataCalled {
		t.Error("configIsolateUserDataFn ran even though the isolation path was rejected")
	}
}

func TestRunDoWLaunchAndMsstoreRejection(t *testing.T) {
	t.Run("official_launcher_isolates_profiles_without_metadata", func(t *testing.T) {
		wantBasePath := t.TempDir()
		var gotIsolateMeta, gotIsolateProfiles bool
		var gotIsolatePath, gotAgentBasePath string

		restore := applyOverrides(t, runRootOverrides{
			gameId:        commonGame.DoW,
			isAdmin:       false,
			gameSupported: true,
			cfg:           validLauncherConfig,
			isolationPath: wantBasePath,
			configIsolateUserDataFnVal: func(meta, profiles bool, path string) int {
				gotIsolateMeta, gotIsolateProfiles, gotIsolatePath = meta, profiles, path
				return common.ErrSuccess
			},
			configLaunchAgentAndGameFnVal: func(_ base.Executor, _ custom.Exec, _ []string, _, _, basePath string) int {
				gotAgentBasePath = basePath
				return common.ErrSuccess
			},
		})
		defer restore()

		_, exitCode := Run(context.Background(), pflag.NewFlagSet("test", pflag.ContinueOnError))
		if exitCode != common.ErrSuccess {
			t.Fatalf("Run(dow) exitCode = %d, want %d", exitCode, common.ErrSuccess)
		}
		if gotIsolateMeta || !gotIsolateProfiles || gotIsolatePath != wantBasePath {
			t.Errorf("configIsolateUserDataFn got (%v, %v, %q), want (false, true, %q)",
				gotIsolateMeta, gotIsolateProfiles, gotIsolatePath, wantBasePath)
		}
		if gotAgentBasePath != wantBasePath {
			t.Errorf("configLaunchAgentAndGameFn basePath = %q, want %q", gotAgentBasePath, wantBasePath)
		}
	})

	t.Run("msstore_rejected", func(t *testing.T) {
		restore := applyOverrides(t, runRootOverrides{
			gameId:        commonGame.DoW,
			isAdmin:       false,
			gameSupported: true,
			cfg: func() *launcher.Configuration {
				c := validLauncherConfig()
				c.Client.Executable.Path = "msstore"
				return c
			},
		})
		defer restore()

		_, exitCode := Run(context.Background(), pflag.NewFlagSet("test", pflag.ContinueOnError))
		wantCode := launcher.ErrInvalidClientPath
		if runtime.GOOS == "windows" {
			wantCode = launcher.ErrGameUnsupportedLauncherCombo
		}
		if exitCode != wantCode {
			t.Fatalf("Run(dow, msstore) on %s exitCode = %d, want %d", runtime.GOOS, exitCode, wantCode)
		}
	})

	t.Run("standalone_api_host_skipped_for_dow_with_no_api_hosts", func(t *testing.T) {
		probeCalled := false
		origProbe := serverProbeApiFn
		serverProbeApiFn = func(string, bool, *x509.CertPool) (int, error) {
			probeCalled = true
			return http.StatusServiceUnavailable, errors.New("unreachable")
		}
		t.Cleanup(func() { serverProbeApiFn = origProbe })

		restore := applyOverrides(t, runRootOverrides{
			gameId:        commonGame.DoW,
			isAdmin:       false,
			gameSupported: true,
			cfg: func() *launcher.Configuration {
				c := validLauncherConfig()
				c.Server.Api.Host = "10.0.0.99"
				return c
			},
		})
		defer restore()

		_, exitCode := Run(context.Background(), pflag.NewFlagSet("test", pflag.ContinueOnError))
		if exitCode != common.ErrSuccess {
			t.Fatalf("Run(dow, separate api host) exitCode = %d, want %d", exitCode, common.ErrSuccess)
		}
		if probeCalled {
			t.Error("serverProbeApiFn was called for DoW even though DoW has no API hosts")
		}
	})
}
