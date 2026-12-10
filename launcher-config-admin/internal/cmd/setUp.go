package cmd

import (
	"crypto/x509"
	"errors"
	"os"
	"os/signal"
	"path/filepath"
	"sync/atomic"
	"syscall"

	"github.com/luskaner/ageServer/common"
	launcherCommonHosts "github.com/luskaner/ageServer/common/hosts"
	"github.com/luskaner/ageServer/common/logger"
	launcherCommonCmd "github.com/luskaner/ageServer/launcher-common/cmd/config"
	"github.com/luskaner/ageServer/launcher-common/cmd/config/admin"
	commonUi "github.com/luskaner/ageServer/launcher-common/ui"
	"github.com/luskaner/ageServer/launcher-config-admin/internal"
	"github.com/luskaner/ageServer/launcher-config-admin/internal/hosts"
)

// signalReceived records that a termination signal arrived while the run was in
// progress. Only the notification goroutine writes it; the main flow reads it
// through signalArrivedFn between steps.
var signalReceived atomic.Bool

// signalArrived reports whether a termination signal has arrived since the
// current run started.
func signalArrived() bool {
	return signalReceived.Load()
}

// watchSignals makes a termination signal observable to the main flow instead of
// unwinding the run from a goroutine: every step is undoable on its own (the
// journal records what was applied), so there is nothing to compensate here and
// the flow simply stops between steps reporting the signal code. The returned
// stop function unregisters the channel and makes the goroutine exit, so nothing
// outlives the run.
func watchSignals() (stop func()) {
	signalReceived.Store(false)
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		if _, ok := <-sigs; !ok {
			return
		}
		signalReceived.Store(true)
	}()
	return func() {
		// Stop first: it waits for any in-flight delivery, so closing the
		// channel afterwards cannot race with a send.
		signal.Stop(sigs)
		close(sigs)
	}
}

func logHostsDiagnostics() {
	hostsPath := launcherCommonHosts.Path()
	commonLogger.Println(commonUi.Detail("Hosts file path: %q", hostsPath))
	if info, statErr := os.Stat(hostsPath); statErr != nil {
		commonLogger.Println(commonUi.Detail("Hosts file stat failed: %v", statErr))
	} else {
		commonLogger.Println(commonUi.Detail("Hosts file info: size=%d mode=%v isDir=%v", info.Size(), info.Mode(), info.IsDir()))
	}
	backupPath := filepath.Join(filepath.Dir(hostsPath), "hosts.bak")
	commonLogger.Println(commonUi.Detail("Hosts backup path: %q", backupPath))
	if info, statErr := os.Stat(backupPath); statErr != nil {
		commonLogger.Println(commonUi.Detail("Hosts backup stat: %v", statErr))
	} else {
		commonLogger.Println(commonUi.Detail("Hosts backup info: size=%d mode=%v isDir=%v", info.Size(), info.Mode(), info.IsDir()))
		commonLogger.Println(commonUi.Detail("If the backup was created by a previous run, setup validates it and, when it does not match the current hosts file, renames it to hosts.bak.old-<timestamp> instead of deleting it. Do not delete it manually unless you want to discard it."))
	}
}

func runSetUp(args []string) (err error, exitCode int) {
	values, fs := admin.SetupFlagSet()
	if err = fs.Parse(args); err != nil {
		exitCode = common.ErrSyntax
		return
	}
	if err = launcherCommonCmd.ValidateSetupHostSet(values.SetupBaseValues); err != nil {
		exitCode = common.ErrSyntax
		return
	}

	// validate required flags
	if values.GameId == "" {
		return errors.New("required flag 'game' not set"), common.ErrSyntax
	}
	common.SetUseInternet(values.CanUseInternet)

	internal.SetUp = new(true)
	if values.LogRoot != "" {
		if initErr := initializeFn(values.LogRoot); initErr != nil {
			commonLogger.Println(commonUi.Fail("Failed to initialize file logging: %s", initErr))
		}
	}
	stopWatching := watchSignals()
	defer stopWatching()
	if len(values.AddLocalCertData) > 0 {
		commonLogger.Println(commonUi.Step("Adding local certificate"))
		crt := bytesToCertFn(values.AddLocalCertData)
		if crt == nil {
			commonLogger.Println(commonUi.Fail("Failed to parse certificate"))
			exitCode = internal.ErrLocalCertAddParse
			return
		}
		if err = trustCertsFn(false, []*x509.Certificate{crt}); err == nil {
			commonLogger.Println(commonUi.Ok("Successfully added local certificate"))
		} else {
			commonLogger.Println(commonUi.Fail("Failed to add local certificate"))
			commonLogger.Println(commonUi.Fault("Error: %s", err))
			exitCode = internal.ErrLocalCertAdd
			return
		}
	}
	if len(values.MapIp) > 0 {
		if signalArrivedFn() {
			commonLogger.Println(commonUi.Fail("Termination signal received: not adding IP mappings"))
			exitCode = common.ErrSignal
			return
		}
		commonLogger.Println(commonUi.Step("Adding IP mappings for game %s with IP %s...", values.GameId, values.MapIp.String()))
		mapHostsFn := addHostsFn
		if values.Api {
			mapHostsFn = addApiHostsFn
		} else if values.RootOnly {
			mapHostsFn = addRootHostsFn
		}
		if ok, addHostsErr := mapHostsFn(values.MapIp, values.GameId, "", "", values.MacOsExclusiveMappings, hosts.FlushDns); ok {
			commonLogger.Println(commonUi.Ok("Successfully added IP mappings"))
		} else {
			// The certificate applied by the previous step STAYS applied: there is
			// no compensating untrust here. The journal records what was applied
			// and the revert undoes it; running a compensation whose own failure
			// would leave the machine dirty WITHOUT a record is worse than being
			// honest about the failed step.
			exitCode = internal.ErrIpMapAdd
			commonLogger.Println(commonUi.Fail("Failed to add IP mappings"))
			if addHostsErr != nil {
				commonLogger.Println(commonUi.Fault("Error message: %s", addHostsErr))
			} else {
				commonLogger.Println(commonUi.Fault("Error message: unknown (AddHosts returned ok=false with nil error)"))
			}
			logHostsDiagnostics()
		}
	}
	return
}
