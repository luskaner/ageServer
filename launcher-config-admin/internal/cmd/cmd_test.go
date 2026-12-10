package cmd

import (
	"crypto/x509"
	"errors"
	"net"
	"os"
	"testing"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/common/executor/exec"
	"github.com/luskaner/ageServer/launcher-config-admin/internal"
)

func resetState(t *testing.T) {
	t.Helper()
	oldBytes := bytesToCertFn
	oldTrust := trustCertsFn
	oldUntrust := untrustCertsFn
	oldAddHosts := addHostsFn
	oldAddApiHosts := addApiHostsFn
	oldAddRootHosts := addRootHostsFn
	oldRemoveHosts := removeHostsFn
	oldFlushDns := flushDnsFn
	oldFlushCerts := flushCertsFn
	oldInit := initializeFn
	oldGOOS := runtimeGOOS
	oldSignalArrived := signalArrivedFn
	oldSetUp := internal.SetUp
	oldLogger := internal.Logger
	t.Cleanup(func() {
		bytesToCertFn = oldBytes
		trustCertsFn = oldTrust
		untrustCertsFn = oldUntrust
		addHostsFn = oldAddHosts
		addApiHostsFn = oldAddApiHosts
		addRootHostsFn = oldAddRootHosts
		removeHostsFn = oldRemoveHosts
		flushDnsFn = oldFlushDns
		flushCertsFn = oldFlushCerts
		initializeFn = oldInit
		runtimeGOOS = oldGOOS
		signalArrivedFn = oldSignalArrived
		internal.SetUp = oldSetUp
		internal.Logger = oldLogger
	})
	internal.Logger = nil
	internal.SetUp = nil
}

// helpers for mock results
func successResult() *exec.Result { return &exec.Result{ExitCode: common.ErrSuccess} }
func failureResult() *exec.Result { return &exec.Result{ExitCode: 1, Err: errors.New("fail")} }

var dummyCert = &x509.Certificate{Raw: []byte("dummy")}

// -------------------------------------------------------------------
// runSetUp tests
// -------------------------------------------------------------------

func TestRunSetUpSyntaxError(t *testing.T) {
	resetState(t)
	_, code := runSetUp([]string{"--not-exist"})
	if code != common.ErrSyntax {
		t.Fatalf("code=%d want syntax", code)
	}
	if internal.SetUp != nil {
		t.Fatal("SetUp must stay nil on a syntax error: the flags are parsed before the run is marked as a setup")
	}
}

func TestRunSetUpMissingGame(t *testing.T) {
	resetState(t)
	_, code := runSetUp([]string{})
	if code != common.ErrSyntax {
		t.Fatalf("code=%d want syntax", code)
	}
}

func TestRunSetUpCertParseFailure(t *testing.T) {
	resetState(t)
	bytesToCertFn = func([]byte) *x509.Certificate { return nil }
	initializeFn = func(string) error { return nil }
	_, code := runSetUp([]string{"--game", "age2", "--localCert", "dGVzdA=="})
	if code != internal.ErrLocalCertAddParse {
		t.Fatalf("code=%d want ErrLocalCertAddParse %d", code, internal.ErrLocalCertAddParse)
	}
}

func TestRunSetUpCertAddFailure(t *testing.T) {
	resetState(t)
	bytesToCertFn = func([]byte) *x509.Certificate { return dummyCert }
	trustCertsFn = func(bool, []*x509.Certificate) error { return errors.New("fail") }
	initializeFn = func(string) error { return nil }
	_, code := runSetUp([]string{"--game", "age2", "--localCert", "dGVzdA=="})
	if code != internal.ErrLocalCertAdd {
		t.Fatalf("code=%d want ErrLocalCertAdd %d", code, internal.ErrLocalCertAdd)
	}
}

// A failed certificate means the hosts were never attempted: the certificate
// step aborts the run before reaching them.
func TestRunSetUpCertAddFailureDoesNotAttemptHosts(t *testing.T) {
	resetState(t)
	bytesToCertFn = func([]byte) *x509.Certificate { return dummyCert }
	trustCertsFn = func(bool, []*x509.Certificate) error { return errors.New("fail") }
	addHostsFn = func(net.IP, string, string, string, bool, func() *exec.Result) (bool, error) {
		t.Error("hosts must not be attempted after the certificate step failed")
		return true, nil
	}
	initializeFn = func(string) error { return nil }
	_, code := runSetUp([]string{"--game", "age2", "--localCert", "dGVzdA==", "--ip", "127.0.0.2"})
	if code != internal.ErrLocalCertAdd {
		t.Fatalf("code=%d want ErrLocalCertAdd %d", code, internal.ErrLocalCertAdd)
	}
}

func TestRunSetUpCertAddSuccessNoIP(t *testing.T) {
	resetState(t)
	bytesToCertFn = func([]byte) *x509.Certificate { return dummyCert }
	trustCertsFn = func(bool, []*x509.Certificate) error { return nil }
	initializeFn = func(string) error { return nil }
	_, code := runSetUp([]string{"--game", "age2", "--localCert", "dGVzdA=="})
	if code != common.ErrSuccess {
		t.Fatalf("code=%d want 0", code)
	}
	if internal.SetUp == nil || !*internal.SetUp {
		t.Fatal("SetUp should be true")
	}
}

func TestRunSetUpInitializeFailureStillSucceeds(t *testing.T) {
	resetState(t)
	initializeFn = func(string) error { return errors.New("init fail") }
	// No cert, no IP, just game and logRoot -> should succeed even if init fails
	_, code := runSetUp([]string{"--game", "age2", "--logRoot", "/tmp/log"})
	if code != common.ErrSuccess {
		t.Fatalf("code=%d want success even if init fails", code)
	}
}

func TestRunSetUpAddHostsSuccess(t *testing.T) {
	resetState(t)
	addHostsFn = func(net.IP, string, string, string, bool, func() *exec.Result) (bool, error) { return true, nil }
	initializeFn = func(string) error { return nil }
	_, code := runSetUp([]string{"--game", "age2", "--ip", "127.0.0.2"})
	if code != common.ErrSuccess {
		t.Fatalf("code=%d want 0", code)
	}
}

func TestRunSetUpAddHostsFailureNoCert(t *testing.T) {
	resetState(t)
	addHostsFn = func(net.IP, string, string, string, bool, func() *exec.Result) (bool, error) {
		return false, errors.New("hosts fail")
	}
	initializeFn = func(string) error { return nil }
	_, code := runSetUp([]string{"--game", "age2", "--ip", "127.0.0.2"})
	if code != internal.ErrIpMapAdd {
		t.Fatalf("code=%d want ErrIpMapAdd %d", code, internal.ErrIpMapAdd)
	}
}

// There is no compensatory untrust any more: when the hosts fail after the
// certificate was trusted, the applied certificate STAYS applied (the journal
// in config.exe records it and the revert undoes it) and the code is exactly
// ErrIpMapAdd, not a revert code.
func TestRunSetUpAddHostsFailureKeepsCertificateApplied(t *testing.T) {
	resetState(t)
	bytesToCertFn = func([]byte) *x509.Certificate { return dummyCert }
	trustCalls := 0
	trustCertsFn = func(bool, []*x509.Certificate) error {
		trustCalls++
		return nil
	}
	untrustCertsFn = func(bool) ([]*x509.Certificate, error) {
		t.Error("a failed hosts step must not untrust the applied certificate")
		return nil, nil
	}
	addHostsFn = func(net.IP, string, string, string, bool, func() *exec.Result) (bool, error) {
		return false, errors.New("hosts fail")
	}
	initializeFn = func(string) error { return nil }
	_, code := runSetUp([]string{"--game", "age2", "--localCert", "dGVzdA==", "--ip", "127.0.0.2"})
	if code != internal.ErrIpMapAdd {
		t.Fatalf("code=%d want ErrIpMapAdd %d", code, internal.ErrIpMapAdd)
	}
	if trustCalls != 1 {
		t.Fatalf("trustCertsFn called %d times, want 1 (the certificate stays applied)", trustCalls)
	}
}

// Even an untrust that WOULD fail must not happen, and must not change the
// exit code: no compensation is attempted at all.
func TestRunSetUpAddHostsFailureNeverCompensates(t *testing.T) {
	resetState(t)
	bytesToCertFn = func([]byte) *x509.Certificate { return dummyCert }
	trustCertsFn = func(bool, []*x509.Certificate) error { return nil }
	untrustCertsFn = func(bool) ([]*x509.Certificate, error) {
		t.Error("no compensation must be attempted when the hosts step fails")
		return nil, errors.New("untrust fail")
	}
	addHostsFn = func(net.IP, string, string, string, bool, func() *exec.Result) (bool, error) {
		return false, errors.New("hosts fail")
	}
	initializeFn = func(string) error { return nil }
	_, code := runSetUp([]string{"--game", "age2", "--localCert", "dGVzdA==", "--ip", "127.0.0.2"})
	if code != internal.ErrIpMapAdd {
		t.Fatalf("code=%d want ErrIpMapAdd %d", code, internal.ErrIpMapAdd)
	}
}

// A signal that arrives between the certificate step and the hosts step stops
// the run before the hosts: nothing is compensated (the applied certificate
// stays applied) and the code is the one the signal produces.
func TestRunSetUpSignalBetweenStepsSkipsHostsAndKeepsCertificate(t *testing.T) {
	resetState(t)
	bytesToCertFn = func([]byte) *x509.Certificate { return dummyCert }
	certStepDone := false
	trustCertsFn = func(bool, []*x509.Certificate) error {
		certStepDone = true
		return nil
	}
	// The signal "arrives" right after the certificate step: consultations
	// before it say false, every consultation after it says true.
	signalArrivedFn = func() bool { return certStepDone }
	untrustCertsFn = func(bool) ([]*x509.Certificate, error) {
		t.Error("a signal must not trigger any compensation")
		return nil, nil
	}
	addHostsFn = func(net.IP, string, string, string, bool, func() *exec.Result) (bool, error) {
		t.Error("a signal between the steps must stop the run before the hosts step")
		return true, nil
	}
	initializeFn = func(string) error { return nil }
	_, code := runSetUp([]string{"--game", "age2", "--localCert", "dGVzdA==", "--ip", "127.0.0.2"})
	if code != common.ErrSignal {
		t.Fatalf("code=%d want ErrSignal %d", code, common.ErrSignal)
	}
	if !certStepDone {
		t.Fatal("the certificate step should have run before the signal")
	}
}

func TestRunSetUpBothCertAndIPSuccess(t *testing.T) {
	resetState(t)
	bytesToCertFn = func([]byte) *x509.Certificate { return dummyCert }
	trustCertsFn = func(bool, []*x509.Certificate) error { return nil }
	addHostsFn = func(net.IP, string, string, string, bool, func() *exec.Result) (bool, error) { return true, nil }
	initializeFn = func(string) error { return nil }
	_, code := runSetUp([]string{"--game", "age2", "--localCert", "dGVzdA==", "--ip", "127.0.0.2"})
	if code != common.ErrSuccess {
		t.Fatalf("code=%d want 0", code)
	}
}

// -------------------------------------------------------------------
// runRevert tests
// -------------------------------------------------------------------

func TestRunRevertSyntaxError(t *testing.T) {
	resetState(t)
	_, code := runRevert([]string{"--bad"})
	if code != common.ErrSyntax {
		t.Fatalf("code=%d want syntax", code)
	}
}

func TestRunRevertRemoveAllNoFlags(t *testing.T) {
	resetState(t)
	untrustCertsFn = func(bool) ([]*x509.Certificate, error) { return []*x509.Certificate{dummyCert}, nil }
	removeHostsFn = func() error { return nil }
	initializeFn = func(string) error { return nil }
	_, code := runRevert([]string{"--all"})
	if code != common.ErrSuccess {
		t.Fatalf("code=%d want 0", code)
	}
	if internal.SetUp == nil || *internal.SetUp {
		t.Fatal("SetUp should be false for revert")
	}
}

func TestRunRevertCertsRemoveFailureNoRemoveAll(t *testing.T) {
	resetState(t)
	untrustCertsFn = func(bool) ([]*x509.Certificate, error) { return nil, errors.New("fail") }
	initializeFn = func(string) error { return nil }
	_, code := runRevert([]string{"--localCert"})
	if code != internal.ErrLocalCertRemove {
		t.Fatalf("code=%d want ErrLocalCertRemove %d", code, internal.ErrLocalCertRemove)
	}
}

// Both revert steps are independent: a certificate failure must not stop the
// IP mappings from being attempted, and the exit code is the FIRST failure,
// even without --all.
func TestRunRevertCertFailureStillAttemptsIPsWithoutRemoveAll(t *testing.T) {
	resetState(t)
	untrustCertsFn = func(bool) ([]*x509.Certificate, error) { return nil, errors.New("fail") }
	removeHostsCalls := 0
	removeHostsFn = func() error {
		removeHostsCalls++
		return nil
	}
	initializeFn = func(string) error { return nil }
	_, code := runRevert([]string{"--localCert", "--ip"})
	if code != internal.ErrLocalCertRemove {
		t.Fatalf("code=%d want ErrLocalCertRemove %d", code, internal.ErrLocalCertRemove)
	}
	if removeHostsCalls != 1 {
		t.Fatalf("removeHostsFn called %d times, want 1 (steps are attempted independently)", removeHostsCalls)
	}
}

// With --all a certificate failure is no longer swallowed: the IPs are still
// attempted, but the first failed step wins the exit code.
func TestRunRevertRemoveAllCertFailureStillAttemptsIPs(t *testing.T) {
	resetState(t)
	untrustCertsFn = func(bool) ([]*x509.Certificate, error) { return nil, errors.New("fail") }
	removeHostsCalls := 0
	removeHostsFn = func() error {
		removeHostsCalls++
		return nil
	}
	initializeFn = func(string) error { return nil }
	_, code := runRevert([]string{"--all"})
	if code != internal.ErrLocalCertRemove {
		t.Fatalf("code=%d want ErrLocalCertRemove %d (first failed step wins)", code, internal.ErrLocalCertRemove)
	}
	if removeHostsCalls != 1 {
		t.Fatalf("removeHostsFn called %d times, want 1 (steps are attempted independently)", removeHostsCalls)
	}
}

// When both steps fail with --all, the exit code is the first failure, not
// success and not the last failure.
func TestRunRevertRemoveAllBothFailFirstFailureWins(t *testing.T) {
	resetState(t)
	untrustCertsFn = func(bool) ([]*x509.Certificate, error) { return nil, errors.New("fail") }
	removeHostsFn = func() error { return errors.New("hosts fail") }
	initializeFn = func(string) error { return nil }
	_, code := runRevert([]string{"--all"})
	if code != internal.ErrLocalCertRemove {
		t.Fatalf("code=%d want ErrLocalCertRemove %d (first failed step wins)", code, internal.ErrLocalCertRemove)
	}
}

func TestRunRevertIPsRemoveSuccessAfterCert(t *testing.T) {
	resetState(t)
	untrustCertsFn = func(bool) ([]*x509.Certificate, error) { return []*x509.Certificate{dummyCert}, nil }
	removeHostsFn = func() error { return nil }
	initializeFn = func(string) error { return nil }
	_, code := runRevert([]string{"--localCert", "--ip"})
	if code != common.ErrSuccess {
		t.Fatalf("code=%d want 0", code)
	}
}

func TestRunRevertIPsRemoveFailureNoCert(t *testing.T) {
	resetState(t)
	removeHostsFn = func() error { return errors.New("fail") }
	initializeFn = func(string) error { return nil }
	_, code := runRevert([]string{"--ip"})
	if code != internal.ErrIpMapRemove {
		t.Fatalf("code=%d want ErrIpMapRemove %d", code, internal.ErrIpMapRemove)
	}
}

// There is no re-trust compensation any more: a failed hosts removal leaves
// the certificates removed and reports ErrIpMapRemove, whatever a re-trust
// would have returned.
func TestRunRevertIPsRemoveFailureDoesNotReTrustCertificate(t *testing.T) {
	resetState(t)
	untrustCertsFn = func(bool) ([]*x509.Certificate, error) { return []*x509.Certificate{dummyCert}, nil }
	trustCertsFn = func(bool, []*x509.Certificate) error {
		t.Error("a failed hosts removal must not re-trust the removed certificates")
		return nil
	}
	removeHostsFn = func() error { return errors.New("fail") }
	initializeFn = func(string) error { return nil }
	_, code := runRevert([]string{"--localCert", "--ip"})
	if code != internal.ErrIpMapRemove {
		t.Fatalf("code=%d want ErrIpMapRemove %d", code, internal.ErrIpMapRemove)
	}
}

// Even a re-trust that WOULD fail must not be attempted, and must not change
// the exit code to a revert code.
func TestRunRevertIPsRemoveFailureReTrustFailureDoesNotChangeCode(t *testing.T) {
	resetState(t)
	untrustCertsFn = func(bool) ([]*x509.Certificate, error) { return []*x509.Certificate{dummyCert}, nil }
	trustCertsFn = func(bool, []*x509.Certificate) error {
		t.Error("no re-trust compensation must be attempted when the hosts removal fails")
		return errors.New("trust fail")
	}
	removeHostsFn = func() error { return errors.New("fail") }
	initializeFn = func(string) error { return nil }
	_, code := runRevert([]string{"--localCert", "--ip"})
	if code != internal.ErrIpMapRemove {
		t.Fatalf("code=%d want ErrIpMapRemove %d", code, internal.ErrIpMapRemove)
	}
}

// With --all there is no re-trust compensation either: the code stays the
// honest hosts failure.
func TestRunRevertRemoveAllIPsFailureNoReTrust(t *testing.T) {
	resetState(t)
	untrustCertsFn = func(bool) ([]*x509.Certificate, error) { return []*x509.Certificate{dummyCert}, nil }
	trustCertsFn = func(bool, []*x509.Certificate) error {
		t.Error("trust should not be called with RemoveAll")
		return nil
	}
	removeHostsFn = func() error { return errors.New("fail") }
	initializeFn = func(string) error { return nil }
	_, code := runRevert([]string{"--all"})
	if code != internal.ErrIpMapRemove {
		t.Fatalf("code=%d want ErrIpMapRemove %d", code, internal.ErrIpMapRemove)
	}
}

func TestRunRevertNoFlagsSuccess(t *testing.T) {
	resetState(t)
	initializeFn = func(string) error { return nil }
	_, code := runRevert([]string{})
	if code != common.ErrSuccess {
		t.Fatalf("code=%d want 0", code)
	}
}

func TestRunRevertOnlyCertsSuccess(t *testing.T) {
	resetState(t)
	untrustCertsFn = func(bool) ([]*x509.Certificate, error) { return []*x509.Certificate{dummyCert}, nil }
	initializeFn = func(string) error { return nil }
	_, code := runRevert([]string{"--localCert"})
	if code != common.ErrSuccess {
		t.Fatalf("code=%d want 0", code)
	}
}

// -------------------------------------------------------------------
// flushCache tests
// -------------------------------------------------------------------

func TestRunFlushCacheSyntaxError(t *testing.T) {
	resetState(t)
	_, code := runFlushCache([]string{"--bad"})
	if code != common.ErrSyntax {
		t.Fatalf("code=%d want syntax", code)
	}
}

func TestRunFlushCacheNoFlags(t *testing.T) {
	resetState(t)
	initializeFn = func(string) error { return nil }
	_, code := runFlushCache([]string{})
	if code != common.ErrSuccess {
		t.Fatalf("code=%d want 0", code)
	}
}

func TestRunFlushCacheIPsSuccess(t *testing.T) {
	resetState(t)
	flushDnsFn = func() *exec.Result { return successResult() }
	initializeFn = func(string) error { return nil }
	_, code := runFlushCache([]string{"--flushIpCache"})
	if code != common.ErrSuccess {
		t.Fatalf("code=%d want 0", code)
	}
}

func TestRunFlushCacheIPsFailure(t *testing.T) {
	resetState(t)
	flushDnsFn = func() *exec.Result { return failureResult() }
	initializeFn = func(string) error { return nil }
	_, code := runFlushCache([]string{"--flushIpCache"})
	if code != internal.ErrFlushCacheDNS {
		t.Fatalf("code=%d want ErrFlushCacheDNS %d", code, internal.ErrFlushCacheDNS)
	}
}

func TestRunFlushCacheInitializeFailureStillProceeds(t *testing.T) {
	resetState(t)
	initializeFn = func(string) error { return errors.New("init fail") }
	flushDnsFn = func() *exec.Result { return successResult() }
	_, code := runFlushCache([]string{"--flushIpCache", "--logRoot", "/tmp"})
	if code != common.ErrSuccess {
		t.Fatalf("code=%d want 0", code)
	}
}

func TestRunFlushCacheCertsSuccessOnLinux(t *testing.T) {
	resetState(t)
	runtimeGOOS = "linux"
	flushCertsFn = func() *exec.Result { return successResult() }
	initializeFn = func(string) error { return nil }
	_, code := runFlushCache([]string{"--flushCertsCache"})
	if code != common.ErrSuccess {
		t.Fatalf("code=%d want 0", code)
	}
}

func TestRunFlushCacheCertsFailureOnLinux(t *testing.T) {
	resetState(t)
	runtimeGOOS = "linux"
	flushCertsFn = func() *exec.Result { return failureResult() }
	initializeFn = func(string) error { return nil }
	_, code := runFlushCache([]string{"--flushCertsCache"})
	if code != internal.ErrFlushCacheCerts {
		t.Fatalf("code=%d want ErrFlushCacheCerts %d", code, internal.ErrFlushCacheCerts)
	}
}

func TestRunFlushCacheCertsFailureWithOnlyExitCode(t *testing.T) {
	resetState(t)
	runtimeGOOS = "linux"
	flushCertsFn = func() *exec.Result { return &exec.Result{ExitCode: 5} }
	initializeFn = func(string) error { return nil }
	_, code := runFlushCache([]string{"--flushCertsCache"})
	if code != internal.ErrFlushCacheCerts {
		t.Fatalf("code=%d want ErrFlushCacheCerts", code)
	}
}

func TestRunFlushCacheBothFailOnLinuxCombined(t *testing.T) {
	resetState(t)
	runtimeGOOS = "linux"
	flushCertsFn = func() *exec.Result { return failureResult() }
	flushDnsFn = func() *exec.Result { return failureResult() }
	initializeFn = func(string) error { return nil }
	_, code := runFlushCache([]string{"--flushCertsCache", "--flushIpCache"})
	if code != internal.ErrFlushCache {
		t.Fatalf("code=%d want ErrFlushCache %d", code, internal.ErrFlushCache)
	}
}

func TestRunFlushCacheCertsSuccessThenIPsFailureOnLinux(t *testing.T) {
	resetState(t)
	runtimeGOOS = "linux"
	flushCertsFn = func() *exec.Result { return successResult() }
	flushDnsFn = func() *exec.Result { return failureResult() }
	initializeFn = func(string) error { return nil }
	_, code := runFlushCache([]string{"--flushCertsCache", "--flushIpCache"})
	if code != internal.ErrFlushCacheDNS {
		t.Fatalf("code=%d want ErrFlushCacheDNS", code)
	}
}

// -------------------------------------------------------------------
// root Execute tests
// -------------------------------------------------------------------

func TestExecuteSetsVersionAndHandlesUnknown(t *testing.T) {
	resetState(t)
	oldArgs := os.Args
	oldVersion := Version
	t.Cleanup(func() {
		os.Args = oldArgs
		Version = oldVersion
	})
	Version = "dev"

	// With no command the root flag set is built, help is printed and the call
	// succeeds.
	rootFlagSet = nil
	os.Args = []string{"launcher-config-admin"}
	err, code := Execute()
	if err != nil || code != common.ErrSuccess {
		t.Fatalf("Execute() with no args = (%v, %d), want (nil, %d)", err, code, common.ErrSuccess)
	}
	if rootFlagSet == nil {
		t.Fatal("rootFlagSet should be set")
	}

	// An unknown command is refused instead of being silently accepted.
	rootFlagSet = nil
	os.Args = []string{"launcher-config-admin", "not-a-command"}
	err, code = Execute()
	if err == nil || code != common.ErrSyntax {
		t.Fatalf("Execute() with an unknown command = (%v, %d), want an error and %d", err, code, common.ErrSyntax)
	}
}

// A session that points the API domains at a standalone API server runs two
// host passes; this binary has to map exactly the half it is told, or the
// second pass overwrites the first one's domains.
func TestRunSetUpMapsTheHalfItIsTold(t *testing.T) {
	resetState(t)
	initializeFn = func(string) error { return nil }
	var hostSetsUsed []string
	addHostsFn = func(net.IP, string, string, string, bool, func() *exec.Result) (bool, error) {
		hostSetsUsed = append(hostSetsUsed, "all")
		return true, nil
	}
	addApiHostsFn = func(net.IP, string, string, string, bool, func() *exec.Result) (bool, error) {
		hostSetsUsed = append(hostSetsUsed, "api")
		return true, nil
	}
	addRootHostsFn = func(net.IP, string, string, string, bool, func() *exec.Result) (bool, error) {
		hostSetsUsed = append(hostSetsUsed, "root")
		return true, nil
	}
	type argsAndWant struct {
		args []string
		want string
	}
	for _, aw := range []argsAndWant{
		{args: []string{"--game", "age2", "--ip", "127.0.0.2"}, want: "all"},
		{args: []string{"--game", "age2", "--ip", "127.0.0.2", "--api"}, want: "api"},
		{args: []string{"--game", "age2", "--ip", "127.0.0.2", "--rootOnly"}, want: "root"},
	} {
		if _, code := runSetUp(aw.args); code != common.ErrSuccess {
			t.Fatalf("runSetUp(%v) = %d, want success", aw.args, code)
		}
	}
	if len(hostSetsUsed) != 3 {
		t.Fatalf("map set used %+v, want [all api root]", hostSetsUsed)
	}
	for i, want := range []string{"all", "api", "root"} {
		if hostSetsUsed[i] != want {
			t.Fatalf("pass %d mapped %s, want %s", i, hostSetsUsed[i], want)
		}
	}
}

// Asking for both halves at once resolves to neither being special, and the
// caller almost certainly meant one: refuse it instead of mapping everything.
func TestRunSetUpRefusesApiAndRootOnlyTogether(t *testing.T) {
	resetState(t)
	initializeFn = func(string) error { return nil }
	addHostsFn = func(net.IP, string, string, string, bool, func() *exec.Result) (bool, error) {
		t.Error("--api --rootOnly was accepted and mapped with the whole set")
		return true, nil
	}
	_, code := runSetUp([]string{"--game", "age2", "--ip", "127.0.0.2", "--api", "--rootOnly"})
	if code != common.ErrSyntax {
		t.Fatalf("code=%d want syntax", code)
	}
}
