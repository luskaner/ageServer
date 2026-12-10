package cmd

import (
	"runtime"

	"github.com/luskaner/ageServer/common"
	launcherCommonHosts "github.com/luskaner/ageServer/common/hosts"
	"github.com/luskaner/ageServer/launcher-common/cert"
	"github.com/luskaner/ageServer/launcher-config-admin/internal"
	"github.com/luskaner/ageServer/launcher-config-admin/internal/hosts"
)

var (
	bytesToCertFn  = common.BytesToCertificate
	trustCertsFn   = cert.TrustCertificates
	untrustCertsFn = cert.UntrustCertificates
	addHostsFn     = launcherCommonHosts.AddHosts
	addApiHostsFn  = launcherCommonHosts.AddApiHosts
	addRootHostsFn = launcherCommonHosts.AddRootHosts
	removeHostsFn  = hosts.RemoveHosts
	flushDnsFn     = hosts.FlushDns
	flushCertsFn   = cert.FlushCerts
	initializeFn   = internal.Initialize
	runtimeGOOS    = runtime.GOOS

	// signalArrivedFn is consulted by the main flow BETWEEN steps to find out
	// whether a termination signal has already arrived. The notification
	// goroutine only raises the atomic flag behind it; no goroutine writes the
	// exit code or unwinds anything concurrently.
	signalArrivedFn = signalArrived
)
