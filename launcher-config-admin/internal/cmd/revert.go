package cmd

import (
	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/common/logger"
	"github.com/luskaner/ageServer/launcher-common/cmd/config/admin"
	commonUi "github.com/luskaner/ageServer/launcher-common/ui"
	"github.com/luskaner/ageServer/launcher-config-admin/internal"
)

// runRevert undoes the requested kinds. Both steps are ALWAYS attempted, no
// matter how the other one fails: they are independent (a certificate and a set
// of host mappings), and a compensation that re-applies what was just removed
// hides the real error and can leave the machine dirty without a record. The
// first failed step wins the exit code; a signal is left to the process default
// (nothing is compensated, so nothing has to be unwound from a goroutine).
func runRevert(args []string) (err error, exitCode int) {
	values, fs := admin.RevertFlagSet()
	if err = fs.Parse(args); err != nil {
		exitCode = common.ErrSyntax
		return
	}
	internal.SetUp = new(false)
	if values.LogRoot != "" {
		if initErr := initializeFn(values.LogRoot); initErr != nil {
			commonLogger.Println(commonUi.Fail("Failed to initialize file logging: %s", initErr))
		}
	}
	if values.RemoveAll {
		values.IPs = true
		values.Certs = true
	}
	if values.Certs {
		commonLogger.Println(commonUi.Step("Removing local certificate"))
		if _, certErr := untrustCertsFn(false); certErr == nil {
			commonLogger.Println(commonUi.Ok("Successfully removed local certificate"))
		} else {
			commonLogger.Println(commonUi.Fail("Failed to remove local certificate"))
			commonLogger.Println(commonUi.Fault("Error: %s", certErr))
			if exitCode == common.ErrSuccess {
				exitCode = internal.ErrLocalCertRemove
				err = certErr
			}
		}
	}
	if values.IPs {
		commonLogger.Println(commonUi.Step("Removing IP mappings"))
		if hostsErr := removeHostsFn(); hostsErr == nil {
			commonLogger.Println(commonUi.Ok("Successfully removed IP mappings"))
		} else {
			if exitCode == common.ErrSuccess {
				exitCode = internal.ErrIpMapRemove
				err = hostsErr
			}
			commonLogger.Println(commonUi.Fail("Failed to remove IP mappings"))
		}
	}
	return
}
