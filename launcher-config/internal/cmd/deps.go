package cmd

import (
	"crypto/x509"
	"net"
	"os"
	"os/signal"
	"syscall"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/common/executor"
	"github.com/luskaner/ageServer/common/executor/exec"
	"github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/common/hosts"
	launcherCommon "github.com/luskaner/ageServer/launcher-common"
	launcherCommonCmd "github.com/luskaner/ageServer/launcher-common/cmd/config"
	"github.com/luskaner/ageServer/launcher-common/journal"
	commonUserData "github.com/luskaner/ageServer/launcher-common/userData"
	"github.com/luskaner/ageServer/launcher-config/internal"
	"github.com/luskaner/ageServer/launcher-config/internal/admin"
	"github.com/luskaner/ageServer/launcher-config/internal/cmd/wrapper"
	"github.com/luskaner/ageServer/launcher-config/internal/userData"
)

type caCertifier interface {
	Backup() error
	Restore() (error, []*x509.Certificate)
	Append(certs []*x509.Certificate) error
}

var (
	isAdminFn                 = executor.IsAdmin
	connectAgentFn            = admin.ConnectAgentIfNeeded
	connectAgentRetriesFn     = admin.ConnectAgentIfNeededWithRetries
	runSetUpAdminFn           = admin.RunSetUp
	runRevertAdminFn          = admin.RunRevert
	runFlushCacheAdminFn      = admin.RunFlushCache
	startAgentFn              = admin.StartAgent
	stopAgentIfNeededFn       = admin.StopAgentIfNeeded
	configAdminAgentRunningFn = func() bool { return launcherCommon.ConfigAdminAgentRunning(false) }
	removeUserCertsFn         = wrapper.RemoveUserCerts
	addUserCertsFn            = wrapper.AddUserCerts
	newCACertFn               func(gameId string, gamePath string) caCertifier
	initializeFn              = internal.Initialize
	metadataFn                func(path *commonUserData.Path) userData.Data
	metadataBackupFn          func(path *commonUserData.Path) userData.Result
	metadataRestoreFn         func(path *commonUserData.Path) userData.Result
	backupProfilesFn          func(path *commonUserData.Path) userData.Result
	restoreProfilesFn         func(path *commonUserData.Path, reverseFailed bool) userData.Result
	addHostsFn                func(ip net.IP, gameId string, hostFilePath string, lineEnding string, withMacOsExclusive bool, flushFn func() *exec.Result) (bool, error)
	addApiHostsFn             func(ip net.IP, gameId string, hostFilePath string, lineEnding string, withMacOsExclusive bool, flushFn func() *exec.Result) (bool, error)
	addRootHostsFn            func(ip net.IP, gameId string, hostFilePath string, lineEnding string, withMacOsExclusive bool, flushFn func() *exec.Result) (bool, error)
	bytesToCertFn             = common.BytesToCertificate
	writeAsPemFn              = common.WriteAsPem
	createFileFn              = os.Create
	removeFileFn              = os.Remove
	statFn                    = os.Stat
	supportedGamesContainsFn  = func(gameId string) bool { return game.SupportedGames.ContainsOne(gameId) }
)

func init() {
	newCACertFn = func(gameId string, gamePath string) caCertifier {
		return internal.NewCACert(gameId, gamePath)
	}
	metadataFn = func(path *commonUserData.Path) userData.Data {
		return userData.Metadata(path)
	}
	metadataBackupFn = func(path *commonUserData.Path) userData.Result {
		return userData.Metadata(path).Backup()
	}
	metadataRestoreFn = func(path *commonUserData.Path) userData.Result {
		// The restore resolves the folder without creating it: a revert must not
		// leave an empty metadata folder behind in the user's data path.
		return userData.MetadataForRestore(path).Restore()
	}
	backupProfilesFn = func(path *commonUserData.Path) userData.Result {
		return userData.BackupProfiles(path)
	}
	restoreProfilesFn = func(path *commonUserData.Path, reverseFailed bool) userData.Result {
		return userData.RestoreProfiles(path, reverseFailed)
	}
	addHostsFn = func(ip net.IP, gameId string, hostFilePath string, lineEnding string, withMacOsExclusive bool, flushFn func() *exec.Result) (bool, error) {
		return hosts.AddHosts(ip, gameId, hostFilePath, lineEnding, withMacOsExclusive, flushFn)
	}
	addApiHostsFn = func(ip net.IP, gameId string, hostFilePath string, lineEnding string, withMacOsExclusive bool, flushFn func() *exec.Result) (bool, error) {
		return hosts.AddApiHosts(ip, gameId, hostFilePath, lineEnding, withMacOsExclusive, flushFn)
	}
	addRootHostsFn = func(ip net.IP, gameId string, hostFilePath string, lineEnding string, withMacOsExclusive bool, flushFn func() *exec.Result) (bool, error) {
		return hosts.AddRootHosts(ip, gameId, hostFilePath, lineEnding, withMacOsExclusive, flushFn)
	}
}

// Journal seams: a run obtains the journal ONLY through journalOpenFn and
// operates on it only through the functions below, so every test points its run
// at a journal inside t.TempDir(). No test may ever touch the real user journal
// (journal.Open resolves it through os.UserConfigDir).
var (
	journalOpenFn        = func() (*journal.Journal, error) { return journal.Open() }
	journalAppendFn      = func(j *journal.Journal, entry journal.Entry) error { return j.Append(entry) }
	journalMarkAppliedFn = func(j *journal.Journal, key string) error { return j.MarkApplied(key) }
	journalRemoveFn      = func(j *journal.Journal, gameId string, kinds ...journal.Kind) error {
		return j.Remove(gameId, kinds...)
	}
)

// newSignalChanFn is the termination-signal channel of a run: buffered, and
// subscribed to SIGINT/SIGTERM. A seam so tests can hand over a channel that is
// already signalled. The main flow of the run is its only reader (see
// signals.go: there is no goroutine over it), and reading it never touches the
// exit code.
var newSignalChanFn = func() chan os.Signal {
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)
	return sigs
}

// systemHostsUndoableWithoutElevationFn is the check the revert makes about a
// hosts record the elevation gate skipped: whether the mapping it describes is
// still in the system hosts file. It is the seam of the one piece of evidence a
// revert has about that record (launcherCommon.UndoableWithoutElevation reads the
// system hosts file), so a test can describe the machine's hosts as it needs.
var systemHostsUndoableWithoutElevationFn = func(values *launcherCommonCmd.RevertValues, kinds []journal.Kind) (undoable []journal.Kind, kept []journal.Kind) {
	return launcherCommon.UndoableWithoutElevation(values, kinds)
}

// Mirror of launcher-config-admin/internal/errors.go.
//
// Go forbids importing another module's internal package and launcher-common
// must not grow new exported Err* constants, so the admin exit codes are copied
// here to decode the result of the admin step (see PLAN Tarea 5).
//
// Keep this a mechanical copy of launcher-config-admin/internal/errors.go: same
// names, same order, same base (iota + launcherCommon.ErrLast), always appending
// new codes at the end of both blocks. A drift here silently decodes the wrong
// admin codes, and the comment over that block is the other half of this note.
const (
	adminErrLocalCertRemove = iota + launcherCommon.ErrLast
	adminErrIpMapRemove
	adminErrIpMapRemoveRevert
	adminErrLocalCertAdd
	adminErrLocalCertAddParse
	adminErrIpMapAdd
	adminErrIpMapAddRevert
	adminErrFlushCache
	adminErrFlushCacheDNS
	adminErrFlushCacheCerts
)
