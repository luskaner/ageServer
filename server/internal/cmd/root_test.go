package cmd

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	mapset "github.com/deckarep/golang-set/v3"
	"github.com/luskaner/ageServer/common"
	commonCmd "github.com/luskaner/ageServer/common/cmd"
	"github.com/luskaner/ageServer/common/cmd/server"
	"github.com/luskaner/ageServer/common/fileLock"
	commonLogger "github.com/luskaner/ageServer/common/logger"
	"github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/ip"
	"github.com/luskaner/ageServer/server/internal/logger"
	"github.com/spf13/pflag"
)

func resetState(t *testing.T) {
	t.Helper()
	oldNewPid := fileLockNewFn
	oldLock := fileLockLockFn
	oldUnlock := fileLockUnlockFn
	oldLoggerInit := commonLoggerInitFn
	oldLoggerClose := commonLoggerCloseFn
	oldOpenLog := loggerOpenMainFileLogFn
	oldIsAdmin := isAdminFn
	oldInitCfg := initConfigFn
	oldValues := values
	oldConnectivity := internal.CanUseInternet
	oldLogger := commonLogger.FileLogger
	oldDNS := dnsConnectivityFn
	oldCache := cacheNetworkInterfacesFn
	oldSigningKeyPairCheck := signingKeyPairCheckFn
	oldCertPairFolder := certificatePairFolderFn
	oldSign := internal.SignConfigRuntime.Enabled
	oldInitGame := initializeGameFn
	// Every announcement seam is saved here even though only some tests replace
	// it: a leaked stub would make a later test see another test's wiring.
	oldQueryConnections := queryConnectionsFn
	oldListenQueryConnections := listenQueryConnectionsFn
	oldBroadcastConnections := broadcastConnectionsFn
	oldEmitAnnouncements := emitAnnouncementsFn
	oldLoggerWarn := loggerWarnFn
	t.Cleanup(func() {
		fileLockNewFn = oldNewPid
		fileLockLockFn = oldLock
		fileLockUnlockFn = oldUnlock
		commonLoggerInitFn = oldLoggerInit
		commonLoggerCloseFn = oldLoggerClose
		loggerOpenMainFileLogFn = oldOpenLog
		isAdminFn = oldIsAdmin
		initConfigFn = oldInitCfg
		values = oldValues
		internal.CanUseInternet = oldConnectivity
		commonLogger.FileLogger = oldLogger
		dnsConnectivityFn = oldDNS
		cacheNetworkInterfacesFn = oldCache
		signingKeyPairCheckFn = oldSigningKeyPairCheck
		certificatePairFolderFn = oldCertPairFolder
		internal.SignConfigRuntime.Enabled = oldSign
		initializeGameFn = oldInitGame
		queryConnectionsFn = oldQueryConnections
		listenQueryConnectionsFn = oldListenQueryConnections
		broadcastConnectionsFn = oldBroadcastConnections
		emitAnnouncementsFn = oldEmitAnnouncements
		loggerWarnFn = oldLoggerWarn
	})
	commonLogger.FileLogger = nil
	values = &server.Values{
		LogRootValues: &commonCmd.LogRootValues{},
		// The embedded battle server is off and the game is stubbed out: these
		// tests cover startup up to the step each one names, and a run that got
		// past that step has to return instead of binding :443 and waiting for
		// the stop signal.
		StartBsIfMissing: "false",
	}
	initializeGameFn = func(string, []internal.BattleServer) error {
		return errors.New("game initialisation is not part of this test")
	}
	commonLoggerInitFn = func(io.Writer) {}
	commonLoggerCloseFn = func() {}
	loggerOpenMainFileLogFn = func(string, bool) error { return nil }
	fileLockNewFn = func() *fileLock.PidLock { return &fileLock.PidLock{} }
	fileLockLockFn = func(*fileLock.PidLock) error { return nil }
	fileLockUnlockFn = func(*fileLock.PidLock) error { return nil }
	isAdminFn = func() bool { return true }
	// Pass by default so each test keeps exercising its own failure; the signing
	// key has its own test below.
	signingKeyPairCheckFn = func(string) error { return nil }
	initConfigFn = func(*pflag.FlagSet) (*internal.Configuration, string) {
		return &internal.Configuration{
			Log:            false,
			Internet:       internal.Internet{Enabled: true},
			Authentication: "disabled",
			Games: internal.Games{
				Enabled: []string{"age1"},
				Age1:    internal.Game{Hosts: []string{"127.0.0.1"}},
			},
			Announcement: internal.Announcement{Enabled: false},
		}, ""
	}
}

// signingConfig is the default one with Sign turned on, for the tests that care
// about what signing needs from the install.
func signingConfig(*pflag.FlagSet) (*internal.Configuration, string) {
	return &internal.Configuration{
		Log: false, Sign: internal.SignConfig{Enabled: true}, Internet: internal.Internet{Enabled: true},
		Authentication: "disabled",
		Games: internal.Games{
			Enabled: []string{"age1"},
			Age1:    internal.Game{Hosts: []string{"127.0.0.1"}},
		},
		Announcement: internal.Announcement{Enabled: false},
	}, ""
}

func TestRunRootPidLockFailure(t *testing.T) {
	resetState(t)
	fileLockLockFn = func(*fileLock.PidLock) error { return errors.New("lock fail") }
	_, code := runRoot(nil)
	if code != common.ErrPidLock {
		t.Fatalf("code=%d want ErrPidLock", code)
	}
}

func TestRunRootInvalidAuth(t *testing.T) {
	resetState(t)
	initConfigFn = func(*pflag.FlagSet) (*internal.Configuration, string) {
		return &internal.Configuration{
			Log: false, Internet: internal.Internet{Enabled: true}, Authentication: "invalid",
			Games:        internal.Games{Enabled: []string{"age1"}, Age1: internal.Game{Hosts: []string{"127.0.0.1"}}},
			Announcement: internal.Announcement{Enabled: false},
		}, ""
	}
	_, code := runRoot(nil)
	if code != internal.ErrInvalidAuthentication {
		t.Fatalf("code=%d", code)
	}
}

func TestRunRootOpenLogFailure(t *testing.T) {
	resetState(t)
	loggerOpenMainFileLogFn = func(string, bool) error { return errors.New("log fail") }
	initConfigFn = func(*pflag.FlagSet) (*internal.Configuration, string) {
		return &internal.Configuration{
			Log: true, Internet: internal.Internet{Enabled: true}, Authentication: "disabled",
			Games:        internal.Games{Enabled: []string{"age1"}, Age1: internal.Game{Hosts: []string{"127.0.0.1"}}},
			Announcement: internal.Announcement{Enabled: false},
		}, ""
	}
	values.LogRoot = "/tmp"
	_, code := runRoot(nil)
	if code != common.ErrFileLog {
		t.Fatalf("code=%d", code)
	}
}

func TestRunRootNoGames(t *testing.T) {
	resetState(t)
	initConfigFn = func(*pflag.FlagSet) (*internal.Configuration, string) {
		return &internal.Configuration{
			Log: false, Internet: internal.Internet{Enabled: true}, Authentication: "disabled",
			Games:        internal.Games{Enabled: []string{}},
			Announcement: internal.Announcement{Enabled: false},
		}, ""
	}
	values.Id = "00000000-0000-0000-0000-000000000000"
	_, code := runRoot(nil)
	if code != internal.ErrGames {
		t.Fatalf("code=%d", code)
	}
}

func TestRunRootInvalidGame(t *testing.T) {
	resetState(t)
	initConfigFn = func(*pflag.FlagSet) (*internal.Configuration, string) {
		return &internal.Configuration{
			Log: false, Internet: internal.Internet{Enabled: true}, Authentication: "disabled",
			Games:        internal.Games{Enabled: []string{"invalidGame"}},
			Announcement: internal.Announcement{Enabled: false},
		}, ""
	}
	values.Id = "00000000-0000-0000-0000-000000000000"
	_, code := runRoot(nil)
	if code != internal.ErrGames {
		t.Fatalf("code=%d", code)
	}
}

func TestRunRootInvalidID(t *testing.T) {
	resetState(t)
	initConfigFn = func(*pflag.FlagSet) (*internal.Configuration, string) {
		return &internal.Configuration{
			Log: false, Internet: internal.Internet{Enabled: true}, Authentication: "disabled",
			Games:        internal.Games{Enabled: []string{"age1"}, Age1: internal.Game{Hosts: []string{"127.0.0.1"}}},
			Announcement: internal.Announcement{Enabled: false},
		}, ""
	}
	values.Id = "bad-uuid"
	_, code := runRoot(nil)
	if code != internal.ErrInvalidId {
		t.Fatalf("code=%d want ErrInvalidId", code)
	}
}

func TestRunRootCertFolderEmpty(t *testing.T) {
	resetState(t)
	certificatePairFolderFn = func(string) string { return "" }
	values.Id = "00000000-0000-0000-0000-000000000000"
	_, code := runRoot(nil)
	if code != internal.ErrCertDirectory {
		t.Fatalf("code=%d", code)
	}
}

func TestRunRootMulticastInvalid(t *testing.T) {
	resetState(t)
	certificatePairFolderFn = func(string) string { return t.TempDir() }
	initConfigFn = func(*pflag.FlagSet) (*internal.Configuration, string) {
		return &internal.Configuration{
			Log: false, Internet: internal.Internet{Enabled: true}, Authentication: "disabled",
			Games:        internal.Games{Enabled: []string{"age1"}, Age1: internal.Game{Hosts: []string{"127.0.0.1"}}},
			Announcement: internal.Announcement{Enabled: true, Multicast: true, MulticastGroup: "999.999.999.999", Port: 8080},
		}, ""
	}
	values.Id = "00000000-0000-0000-0000-000000000000"
	_, code := runRoot(nil)
	if code != internal.ErrMulticastGroup {
		t.Fatalf("code=%d want ErrMulticastGroup %d", code, internal.ErrMulticastGroup)
	}
}

func TestRunRootRequiredAuthNoInternet(t *testing.T) {
	resetState(t)
	initConfigFn = func(*pflag.FlagSet) (*internal.Configuration, string) {
		return &internal.Configuration{
			Log: false, Internet: internal.Internet{Enabled: false}, Authentication: "required",
			Games:        internal.Games{Enabled: []string{"age1"}, Age1: internal.Game{Hosts: []string{"127.0.0.1"}}},
			Announcement: internal.Announcement{Enabled: false},
		}, ""
	}
	_, code := runRoot(nil)
	if code != internal.ErrInvalidAuthentication {
		t.Fatalf("code=%d want ErrInvalidAuthentication", code)
	}
}

func TestRunRootRequiredAuthProbeFails(t *testing.T) {
	resetState(t)
	dnsConnectivityFn = func() bool { return false }
	initConfigFn = func(*pflag.FlagSet) (*internal.Configuration, string) {
		return &internal.Configuration{
			Log: false, Internet: internal.Internet{Enabled: true}, Authentication: "required",
			Games:        internal.Games{Enabled: []string{"age1"}, Age1: internal.Game{Hosts: []string{"127.0.0.1"}}},
			Announcement: internal.Announcement{Enabled: false},
		}, ""
	}
	_, code := runRoot(nil)
	if code != internal.ErrInvalidAuthentication {
		t.Fatalf("code=%d want ErrInvalidAuthentication", code)
	}
}

func TestRunRootNoInternetPropagatesFlag(t *testing.T) {
	resetState(t)
	certificatePairFolderFn = func(string) string { return t.TempDir() }
	initConfigFn = func(*pflag.FlagSet) (*internal.Configuration, string) {
		return &internal.Configuration{
			Log: false, Internet: internal.Internet{Enabled: false}, Authentication: "disabled",
			Games:        internal.Games{Enabled: []string{"age1"}, Age1: internal.Game{Hosts: []string{"127.0.0.1"}}},
			Announcement: internal.Announcement{Enabled: true, Multicast: true, MulticastGroup: "999.999.999.999", Port: 8080},
		}, ""
	}
	values.Id = "00000000-0000-0000-0000-000000000000"
	_, code := runRoot(nil)
	if code != internal.ErrMulticastGroup {
		t.Fatalf("code=%d want ErrMulticastGroup %d", code, internal.ErrMulticastGroup)
	}
	if internal.CanUseInternet {
		t.Fatal("CanUseInternet should be false when cfg disables it")
	}
}

// A server that was told to sign but cannot is as broken as one without TLS
// material, so startup has to stop rather than serve unsigned captures.
func TestRunRootSigningKeyPairMissing(t *testing.T) {
	resetState(t)
	certificatePairFolderFn = func(string) string { return t.TempDir() }
	initConfigFn = signingConfig
	signingKeyPairCheckFn = func(folder string) error {
		return fmt.Errorf("cannot sign without %s", filepath.Join(folder, "sigkey.pem"))
	}
	values.Id = "00000000-0000-0000-0000-000000000000"
	_, code := runRoot(nil)
	if code != internal.ErrSigningKey {
		t.Fatalf("code=%d, want %d", code, internal.ErrSigningKey)
	}
}

func TestRunRootSigningKeyPairPresent(t *testing.T) {
	resetState(t)
	certificatePairFolderFn = func(string) string { return t.TempDir() }
	initConfigFn = signingConfig
	called := false
	signingKeyPairCheckFn = func(folder string) error {
		called = true
		if folder == "" {
			t.Fatal("expected the resolved certificate folder to be passed through")
		}
		return nil
	}
	values.Id = "00000000-0000-0000-0000-000000000000"
	_, _ = runRoot(nil)
	if !called {
		t.Fatal("startup never checked the signing key pair")
	}
}

// With Sign off nothing is signed, so demanding a key would fail installs that
// serve perfectly fine off the captured signatures.
func TestRunRootSigningKeyPairUncheckedWhenNotSigning(t *testing.T) {
	resetState(t)
	certificatePairFolderFn = func(string) string { return t.TempDir() }
	signingKeyPairCheckFn = func(string) error {
		t.Fatal("startup demanded a signing key while Sign is off")
		return nil
	}
	values.Id = "00000000-0000-0000-0000-000000000000"
	_, _ = runRoot(nil)
	if internal.SignConfigRuntime.Enabled {
		t.Fatal("Sign should stay off when the config leaves it off")
	}
}

// modsConfig is the default one with the mods API on and its storage pointed at
// a temporary folder, so the test never writes into resources/mods.
func modsConfig(t *testing.T, maxUploadSize string) func(*pflag.FlagSet) (*internal.Configuration, string) {
	t.Helper()
	dir := t.TempDir()
	return func(*pflag.FlagSet) (*internal.Configuration, string) {
		return &internal.Configuration{
			Log: false, Internet: internal.Internet{Enabled: true}, Authentication: "disabled",
			Games: internal.Games{
				Enabled: []string{"age1"},
				Age1:    internal.Game{Hosts: []string{"127.0.0.1"}},
			},
			Announcement: internal.Announcement{Enabled: false},
			Api:          internal.Api{Enabled: true},
			Mods: internal.Mods{
				Enabled:       true,
				DBPath:        filepath.Join(dir, "mods.db"),
				UploadDir:     filepath.Join(dir, "uploads"),
				MaxUploadSize: maxUploadSize,
			},
		}, ""
	}
}

func TestRunRootModsServerFailure(t *testing.T) {
	resetState(t)
	certificatePairFolderFn = func(string) string { return t.TempDir() }
	initConfigFn = modsConfig(t, "1MB")
	oldNew := newModsServerFn
	t.Cleanup(func() { newModsServerFn = oldNew })
	newModsServerFn = func(internal.ModsConfiguration) (internal.ModsServer, error) {
		return nil, errors.New("cannot open the mods database")
	}
	values.Id = "00000000-0000-0000-0000-000000000000"
	_, code := runRoot(nil)
	if code != internal.ErrMods {
		t.Fatalf("code=%d, want %d", code, internal.ErrMods)
	}
}

func TestRunRootModsInvalidUploadSize(t *testing.T) {
	resetState(t)
	certificatePairFolderFn = func(string) string { return t.TempDir() }
	initConfigFn = modsConfig(t, "not-a-size")
	oldNew := newModsServerFn
	t.Cleanup(func() { newModsServerFn = oldNew })
	newModsServerFn = func(internal.ModsConfiguration) (internal.ModsServer, error) {
		t.Fatal("the mods API must not be built with an invalid size")
		return nil, nil
	}
	values.Id = "00000000-0000-0000-0000-000000000000"
	_, code := runRoot(nil)
	if code != internal.ErrMods {
		t.Fatalf("code=%d, want %d", code, internal.ErrMods)
	}
}

// TestInitConfigDefaults pins the defaults of [CustomFiles] and [Mods] in
// initConfig: the shipped template and the config editor repeat them, and a
// silent change there (a renamed folder, a flipped switch) would only surface
// at runtime.
func TestInitConfigDefaults(t *testing.T) {
	resetState(t)
	cfgFile := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(cfgFile, []byte("# empty document: this test covers the defaults\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	values.CfgFile = cfgFile

	cfg, usedFile := initConfig(pflag.NewFlagSet("test", pflag.ContinueOnError))
	if usedFile != cfgFile {
		t.Fatalf("usedFile = %q, want %q", usedFile, cfgFile)
	}
	wantCustomFiles := internal.CustomFiles{
		Enabled:      true,
		Folder:       "resources/custom-files",
		MaxFileSize:  "32MB",
		MaxTotalSize: "256MB",
		Expiry:       "12h",
	}
	if cfg.CustomFiles != wantCustomFiles {
		t.Fatalf("CustomFiles = %+v, want %+v", cfg.CustomFiles, wantCustomFiles)
	}
	wantMods := internal.Mods{
		Enabled:            true,
		DBPath:             "resources/mods/mods.db",
		UploadDir:          "resources/mods/uploads",
		MaxUploadSize:      "256MB",
		RequireAuthForRead: false,
	}
	if cfg.Mods != wantMods {
		t.Fatalf("Mods = %+v, want %+v", cfg.Mods, wantMods)
	}
	if !cfg.Api.Enabled {
		t.Fatal("Api.Enabled must default to true")
	}
	if len(cfg.Proxy.Main.OmitHeaders) != 0 || len(cfg.Proxy.Api.OmitHeaders) != 0 || len(cfg.Proxy.Cdn.OmitHeaders) != 0 {
		t.Fatalf("Proxy = %+v, want empty defaults for every service", cfg.Proxy)
	}
}

func TestInitConfigProxyOmitHeaders(t *testing.T) {
	resetState(t)
	cfgFile := filepath.Join(t.TempDir(), "config.toml")
	content := "[Proxy.Main]\nOmitHeaders = ['X-Main']\n[Proxy.Api]\nOmitHeaders = ['User-Agent', 'X-Api']\n[Proxy.Cdn]\nOmitHeaders = ['X-Cdn']\n"
	if err := os.WriteFile(cfgFile, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	values.CfgFile = cfgFile

	cfg, _ := initConfig(pflag.NewFlagSet("test", pflag.ContinueOnError))
	if len(cfg.Proxy.Main.OmitHeaders) != 1 || cfg.Proxy.Main.OmitHeaders[0] != "X-Main" {
		t.Fatalf("Proxy.Main.OmitHeaders = %v, want [X-Main]", cfg.Proxy.Main.OmitHeaders)
	}
	if len(cfg.Proxy.Api.OmitHeaders) != 2 || cfg.Proxy.Api.OmitHeaders[0] != "User-Agent" || cfg.Proxy.Api.OmitHeaders[1] != "X-Api" {
		t.Fatalf("Proxy.Api.OmitHeaders = %v, want [User-Agent X-Api]", cfg.Proxy.Api.OmitHeaders)
	}
	if len(cfg.Proxy.Cdn.OmitHeaders) != 1 || cfg.Proxy.Cdn.OmitHeaders[0] != "X-Cdn" {
		t.Fatalf("Proxy.Cdn.OmitHeaders = %v, want [X-Cdn]", cfg.Proxy.Cdn.OmitHeaders)
	}
}

// Turning the API tree off while the mods API that lives in it is on is a
// configuration that cannot run, so it has to fail the boot instead of serving
// one of the two answers.
func TestRunRootApiDisabledWithModsFailsTheBoot(t *testing.T) {
	resetState(t)
	certificatePairFolderFn = func(string) string { return t.TempDir() }
	base := modsConfig(t, "1MB")
	initConfigFn = func(fs *pflag.FlagSet) (*internal.Configuration, string) {
		cfg, usedFile := base(fs)
		cfg.Api.Enabled = false
		return cfg, usedFile
	}
	values.Id = "00000000-0000-0000-0000-000000000000"
	_, code := runRoot(nil)
	if code != internal.ErrApiDisabledWithMods {
		t.Fatalf("code=%d, want %d", code, internal.ErrApiDisabledWithMods)
	}
}

// With the mods API off, turning the tree off is a valid configuration: the
// server has nothing left to serve there.
func TestRunRootApiDisabledWithoutModsBoots(t *testing.T) {
	resetState(t)
	certificatePairFolderFn = func(string) string { return t.TempDir() }
	base := modsConfig(t, "1MB")
	initConfigFn = func(fs *pflag.FlagSet) (*internal.Configuration, string) {
		cfg, usedFile := base(fs)
		cfg.Api.Enabled = false
		cfg.Mods.Enabled = false
		return cfg, usedFile
	}
	values.Id = "00000000-0000-0000-0000-000000000000"
	_, code := runRoot(nil)
	if code == internal.ErrApiDisabledWithMods {
		t.Fatal("a tree that is off with no mods API must not be a conflict")
	}
}

// announceConfig is the default test configuration with the [Announcement]
// section the caller asks for, with Broadcast left at the value 2.1.0 shipped
// as the default (true): that keeps the emission gate of every test written
// before the key existed on the path it covers (directed broadcast on, plus the
// group when Multicast is on). announceConfigBroadcast is the variant that
// turns Broadcast off.
func announceConfig(enabled, multicast bool, group string, port int) func(*pflag.FlagSet) (*internal.Configuration, string) {
	return announceConfigBroadcast(enabled, true, multicast, group, port)
}

// announceConfigBroadcast is announceConfig with [Announcement] Broadcast
// spelled out. A multicast group is only required when Multicast is on: the
// startup validation aborts with ErrMulticastGroup before the wiring otherwise,
// so the tests that want to reach the wiring fill it in. The embedded battle
// server is pinned off (the --startBsIfMissing flag is not consumed by
// runRoot(nil), so the per-game value is what decides) because otherwise startup
// stops at the battle server before the game phase.
func announceConfigBroadcast(enabled, broadcast, multicast bool, group string, port int) func(*pflag.FlagSet) (*internal.Configuration, string) {
	return func(*pflag.FlagSet) (*internal.Configuration, string) {
		return &internal.Configuration{
			Log: false, Internet: internal.Internet{Enabled: true}, Authentication: "disabled",
			Games: internal.Games{
				Enabled: []string{"age1"},
				Age1: internal.Game{
					Hosts:                []string{"127.0.0.1"},
					EmbeddedBattleServer: internal.EmbeddedBattleServer{StartIfMissing: "false"},
				},
			},
			Announcement: internal.Announcement{
				Enabled:        enabled,
				Broadcast:      broadcast,
				Multicast:      multicast,
				MulticastGroup: group,
				Port:           port,
			},
		}, ""
	}
}

// broadcastCall is one recorded call to the broadcast seam. directed is the
// Announcement.Broadcast value the wiring passed, which decides whether the
// seam dials the directed broadcast pairs at all.
type broadcastCall struct {
	groups   mapset.Set[netip.Addr]
	port     int
	directed bool
}

// emitCall is one recorded call to the emission seam. The emission runs in a
// goroutine, so every test reads it from a channel instead of a variable: that
// keeps the race detector quiet and fails, rather than hangs, when the wiring
// never ran.
type emitCall struct {
	conns []*net.UDPConn
	every time.Duration
}

// recvSeam reads one recorded seam call, failing the test instead of blocking
// when startup never reached the seam it names.
func recvSeam[T any](t *testing.T, calls <-chan T, what string) T {
	t.Helper()
	select {
	case call := <-calls:
		return call
	case <-time.After(5 * time.Second):
		var zero T
		t.Fatalf("startup never called %s", what)
		return zero
	}
}

// noSeamCall asserts that a seam stays unused. It waits before concluding
// instead of checking the channel length: a wrongly started goroutine records
// itself on its own schedule, so an immediate check could miss it.
func noSeamCall[T any](t *testing.T, calls <-chan T, what string) {
	t.Helper()
	select {
	case call := <-calls:
		t.Fatalf("%s was called: %+v", what, call)
	case <-time.After(500 * time.Millisecond):
	}
}

// The announcement seams default to the real implementations, so a run that
// does not stub them reaches the ip package instead of a placeholder. Function
// values are only comparable to nil, hence the pointer comparison.
func TestAnnouncementSeamsDefaultToTheRealImplementations(t *testing.T) {
	resetState(t)
	if got, want := reflect.ValueOf(broadcastConnectionsFn).Pointer(), reflect.ValueOf(ip.BroadcastConnections).Pointer(); got != want {
		t.Fatal("broadcastConnectionsFn does not default to ip.BroadcastConnections")
	}
	if got, want := reflect.ValueOf(emitAnnouncementsFn).Pointer(), reflect.ValueOf(ip.EmitAnnouncements).Pointer(); got != want {
		t.Fatal("emitAnnouncementsFn does not default to ip.EmitAnnouncements")
	}
	if got, want := reflect.ValueOf(loggerWarnFn).Pointer(), reflect.ValueOf(logger.Warn).Pointer(); got != want {
		t.Fatal("loggerWarnFn does not default to logger.Warn")
	}
	if got, want := reflect.ValueOf(queryConnectionsFn).Pointer(), reflect.ValueOf(ip.QueryConnections).Pointer(); got != want {
		t.Fatal("queryConnectionsFn does not default to ip.QueryConnections")
	}
	if got, want := reflect.ValueOf(listenQueryConnectionsFn).Pointer(), reflect.ValueOf(ip.ListenQueryConnections).Pointer(); got != want {
		t.Fatal("listenQueryConnectionsFn does not default to ip.ListenQueryConnections")
	}
}

// The emission sockets are dialed during startup, before the game phase, so a
// broadcast that cannot be prepared has to stop the boot through the exit code
// the listen side already uses instead of leaving the run without emitters.
func TestRunRootAnnouncementEmitErrorFailsBoot(t *testing.T) {
	resetState(t)
	certificatePairFolderFn = func(string) string { return t.TempDir() }
	initConfigFn = announceConfig(true, true, common.AnnounceMulticastGroup, 45873)
	broadcastConnectionsFn = func(mapset.Set[netip.Addr], int, bool) (error, []*net.UDPConn) {
		return errors.New("cannot dial the broadcast addresses"), nil
	}
	emits := make(chan emitCall, 1)
	emitAnnouncementsFn = func(conns []*net.UDPConn, every time.Duration) {
		emits <- emitCall{conns: conns, every: every}
	}
	values.Id = "00000000-0000-0000-0000-000000000000"
	_, code := runRoot(nil)
	if code != internal.ErrAnnounce {
		t.Fatalf("code=%d, want %d (ErrAnnounce)", code, internal.ErrAnnounce)
	}
	noSeamCall(t, emits, "the emission seam after the broadcast failed")
}

// Announcements on means the server emits: the wiring hands the group set it
// built for the responder to the broadcast seam and passes the configured port
// through, then starts the emission with the shared period. The run then fails
// at the game phase, which is how this test pins the ordering: with the wiring
// after the game phase neither seam would ever have run.
func TestRunRootAnnouncementEmitsOnStartup(t *testing.T) {
	resetState(t)
	certificatePairFolderFn = func(string) string { return t.TempDir() }
	const port = 45874
	initConfigFn = announceConfig(true, true, common.AnnounceMulticastGroup, port)
	// A loopback socket the test owns, so the emission stub is handed a real
	// conn and the startup teardown can be checked to have closed it.
	sink, listenErr := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if listenErr != nil {
		t.Fatalf("listen on loopback: %s", listenErr)
	}
	t.Cleanup(func() { _ = sink.Close() })
	conn, dialErr := net.DialUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)}, sink.LocalAddr().(*net.UDPAddr))
	if dialErr != nil {
		t.Fatalf("dial the loopback sink: %s", dialErr)
	}
	broadcasts := make(chan broadcastCall, 1)
	broadcastConnectionsFn = func(groups mapset.Set[netip.Addr], p int, directed bool) (error, []*net.UDPConn) {
		broadcasts <- broadcastCall{groups: groups, port: p, directed: directed}
		return nil, []*net.UDPConn{conn}
	}
	emits := make(chan emitCall, 1)
	emitAnnouncementsFn = func(conns []*net.UDPConn, every time.Duration) {
		emits <- emitCall{conns: conns, every: every}
	}
	values.Id = "00000000-0000-0000-0000-000000000000"
	_, code := runRoot(nil)
	if code != internal.ErrGame {
		t.Fatalf("code=%d, want %d (ErrGame): the wiring has to run before the game phase", code, internal.ErrGame)
	}
	broadcast := recvSeam(t, broadcasts, "the broadcast seam with announcements enabled")
	if broadcast.port != port {
		t.Fatalf("broadcast port = %d, want the configured %d", broadcast.port, port)
	}
	// Case (a): Enabled and Broadcast on, so the directed pairs are dialed.
	if !broadcast.directed {
		t.Fatal("broadcast directed = false, want true with Announcement.Broadcast on")
	}
	groups := broadcast.groups.ToSlice()
	wantGroup := netip.MustParseAddr(common.AnnounceMulticastGroup)
	if len(groups) != 1 || groups[0] != wantGroup {
		t.Fatalf("broadcast groups = %v, want exactly [%s]", groups, wantGroup)
	}
	emit := recvSeam(t, emits, "the emission seam")
	if emit.every != common.AnnounceBroadcastEvery {
		t.Fatalf("emission period = %v, want %v", emit.every, common.AnnounceBroadcastEvery)
	}
	if len(emit.conns) != 1 || emit.conns[0] != conn {
		t.Fatalf("emission conns = %v, want exactly the broadcast conn", emit.conns)
	}
	// The emission conns belong to the startup teardown, not to the announce
	// responder: after the run returns nothing else could have closed this one.
	if _, writeErr := conn.Write([]byte("probe")); !errors.Is(writeErr, net.ErrClosed) {
		t.Fatalf("the emission conn outlived the run (write error = %v): it is not in the teardown list", writeErr)
	}
}

// The emission loops until its conns are closed, so startup must run it on its
// own goroutine: a synchronous call would hang the boot at the wiring instead
// of reaching the rest of it. The stub blocks until the end of the test, which
// only a run that does not wait for it can survive.
func TestRunRootAnnouncementEmissionDoesNotBlockStartup(t *testing.T) {
	resetState(t)
	certificatePairFolderFn = func(string) string { return t.TempDir() }
	initConfigFn = announceConfig(true, true, common.AnnounceMulticastGroup, 45878)
	sink, listenErr := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if listenErr != nil {
		t.Fatalf("listen on loopback: %s", listenErr)
	}
	t.Cleanup(func() { _ = sink.Close() })
	conn, dialErr := net.DialUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)}, sink.LocalAddr().(*net.UDPAddr))
	if dialErr != nil {
		t.Fatalf("dial the loopback sink: %s", dialErr)
	}
	broadcastConnectionsFn = func(mapset.Set[netip.Addr], int, bool) (error, []*net.UDPConn) {
		return nil, []*net.UDPConn{conn}
	}
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseEmit := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releaseEmit)
	emitAnnouncementsFn = func([]*net.UDPConn, time.Duration) {
		select {
		case started <- struct{}{}:
		default:
		}
		<-release
	}
	values.Id = "00000000-0000-0000-0000-000000000000"
	done := make(chan int, 1)
	go func() {
		_, runCode := runRoot(nil)
		done <- runCode
	}()
	select {
	case code := <-done:
		if code != internal.ErrGame {
			t.Fatalf("code=%d, want %d (ErrGame)", code, internal.ErrGame)
		}
	case <-time.After(5 * time.Second):
		// Let the run finish so the goroutine does not outlive the test.
		releaseEmit()
		t.Fatal("startup waited for the emission instead of running it on its own goroutine")
	}
	recvSeam(t, started, "the emission goroutine")
}

// Without multicast the announcement still goes out, over the directed
// broadcasts only, so the seam has to receive an empty group set rather than
// the configured group.
func TestRunRootAnnouncementEmitsWithoutMulticast(t *testing.T) {
	resetState(t)
	certificatePairFolderFn = func(string) string { return t.TempDir() }
	const port = 45875
	initConfigFn = announceConfig(true, false, "", port)
	broadcasts := make(chan broadcastCall, 1)
	broadcastConnectionsFn = func(groups mapset.Set[netip.Addr], p int, directed bool) (error, []*net.UDPConn) {
		broadcasts <- broadcastCall{groups: groups, port: p, directed: directed}
		return nil, nil
	}
	emitAnnouncementsFn = func([]*net.UDPConn, time.Duration) {}
	warns := make(chan string, 4)
	loggerWarnFn = func(format string, a ...any) { warns <- fmt.Sprintf(format, a...) }
	values.Id = "00000000-0000-0000-0000-000000000000"
	_, code := runRoot(nil)
	if code != internal.ErrGame {
		t.Fatalf("code=%d, want %d (ErrGame)", code, internal.ErrGame)
	}
	broadcast := recvSeam(t, broadcasts, "the broadcast seam with Multicast off")
	if !broadcast.directed {
		t.Fatal("broadcast directed = false, want true with Announcement.Broadcast on")
	}
	if !broadcast.groups.IsEmpty() {
		t.Fatalf("broadcast groups = %v, want none with Multicast off", broadcast.groups.ToSlice())
	}
	if broadcast.port != port {
		t.Fatalf("broadcast port = %d, want the configured %d", broadcast.port, port)
	}
}

// Nothing is broadcast, nothing listens and nothing warns about interfaces when
// the [Announcement] section is off: the run ends on the game phase like any
// other run without announcements. Multicast is left on with a valid group so
// only Enabled can keep the seams silent.
func TestRunRootAnnouncementDisabledSkipsEmission(t *testing.T) {
	resetState(t)
	certificatePairFolderFn = func(string) string { return t.TempDir() }
	initConfigFn = announceConfig(false, true, common.AnnounceMulticastGroup, 45876)
	broadcastConnectionsFn = func(mapset.Set[netip.Addr], int, bool) (error, []*net.UDPConn) {
		t.Errorf("broadcast seam called with [Announcement] Enabled = false")
		return nil, nil
	}
	emits := make(chan emitCall, 1)
	emitAnnouncementsFn = func(conns []*net.UDPConn, every time.Duration) {
		emits <- emitCall{conns: conns, every: every}
	}
	queryConnectionsFn = func(netip.Addr, mapset.Set[netip.Addr], int) (error, []*net.UDPConn) {
		t.Errorf("query seam called with [Announcement] Enabled = false")
		return nil, nil
	}
	listenQueryConnectionsFn = func([]*net.UDPConn) {
		t.Errorf("listen-query seam called with [Announcement] Enabled = false")
	}
	warns := make(chan string, 4)
	loggerWarnFn = func(format string, a ...any) { warns <- fmt.Sprintf(format, a...) }
	values.Id = "00000000-0000-0000-0000-000000000000"
	_, code := runRoot(nil)
	if code != internal.ErrGame {
		t.Fatalf("code=%d, want %d (ErrGame)", code, internal.ErrGame)
	}
	noSeamCall(t, emits, "the emission seam with [Announcement] Enabled = false")
	noSeamCall(t, warns, "the missing-interfaces warning with [Announcement] Enabled = false")
}

// An empty broadcast leaves the server with no interface to announce on. That
// is not a boot failure, but it is not silent either: the emission must not be
// started with nothing to write on, and the run has to say so exactly once.
func TestRunRootAnnouncementNoInterfacesWarns(t *testing.T) {
	resetState(t)
	certificatePairFolderFn = func(string) string { return t.TempDir() }
	initConfigFn = announceConfig(true, true, common.AnnounceMulticastGroup, 45877)
	broadcastConnectionsFn = func(mapset.Set[netip.Addr], int, bool) (error, []*net.UDPConn) {
		return nil, nil
	}
	emits := make(chan emitCall, 1)
	emitAnnouncementsFn = func(conns []*net.UDPConn, every time.Duration) {
		emits <- emitCall{conns: conns, every: every}
	}
	warns := make(chan string, 4)
	loggerWarnFn = func(format string, a ...any) { warns <- fmt.Sprintf(format, a...) }
	values.Id = "00000000-0000-0000-0000-000000000000"
	_, code := runRoot(nil)
	if code != internal.ErrGame {
		t.Fatalf("code=%d, want %d (ErrGame)", code, internal.ErrGame)
	}
	noSeamCall(t, emits, "the emission seam with no connections to emit on")
	msg := recvSeam(t, warns, "the warning about the missing announce interfaces")
	if strings.TrimSpace(msg) == "" {
		t.Fatal("the warning about the missing announce interfaces is empty")
	}
	lower := strings.ToLower(msg)
	if !strings.Contains(lower, "announc") && !strings.Contains(lower, "interface") {
		t.Fatalf("the warning does not say there is nothing to announce on: %q", msg)
	}
	noSeamCall(t, warns, "a second warning about the missing announce interfaces")
}

// Case (b) of the emission gate: with Announcement.Broadcast off but Multicast
// on, the periodic announcement still goes out, over the multicast group alone.
// The seam is told not to dial the directed broadcast pairs (directed=false) and
// keeps receiving the same group set the responder uses, and the emission is
// started with the conns the seam returned.
func TestRunRootAnnouncementBroadcastOffMulticastOnEmitsOnGroupOnly(t *testing.T) {
	resetState(t)
	certificatePairFolderFn = func(string) string { return t.TempDir() }
	const port = 45879
	initConfigFn = announceConfigBroadcast(true, false, true, common.AnnounceMulticastGroup, port)
	sink, listenErr := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if listenErr != nil {
		t.Fatalf("listen on loopback: %s", listenErr)
	}
	t.Cleanup(func() { _ = sink.Close() })
	conn, dialErr := net.DialUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)}, sink.LocalAddr().(*net.UDPAddr))
	if dialErr != nil {
		t.Fatalf("dial the loopback sink: %s", dialErr)
	}
	broadcasts := make(chan broadcastCall, 1)
	broadcastConnectionsFn = func(groups mapset.Set[netip.Addr], p int, directed bool) (error, []*net.UDPConn) {
		broadcasts <- broadcastCall{groups: groups, port: p, directed: directed}
		return nil, []*net.UDPConn{conn}
	}
	emits := make(chan emitCall, 1)
	emitAnnouncementsFn = func(conns []*net.UDPConn, every time.Duration) {
		emits <- emitCall{conns: conns, every: every}
	}
	warns := make(chan string, 4)
	loggerWarnFn = func(format string, a ...any) { warns <- fmt.Sprintf(format, a...) }
	values.Id = "00000000-0000-0000-0000-000000000000"
	_, code := runRoot(nil)
	if code != internal.ErrGame {
		t.Fatalf("code=%d, want %d (ErrGame): the wiring has to run before the game phase", code, internal.ErrGame)
	}
	broadcast := recvSeam(t, broadcasts, "the broadcast seam with Broadcast off and Multicast on")
	if broadcast.directed {
		t.Fatal("broadcast directed = true, want false with Announcement.Broadcast off")
	}
	if broadcast.port != port {
		t.Fatalf("broadcast port = %d, want the configured %d", broadcast.port, port)
	}
	groups := broadcast.groups.ToSlice()
	wantGroup := netip.MustParseAddr(common.AnnounceMulticastGroup)
	if len(groups) != 1 || groups[0] != wantGroup {
		t.Fatalf("broadcast groups = %v, want exactly [%s]", groups, wantGroup)
	}
	emit := recvSeam(t, emits, "the emission seam with Broadcast off and Multicast on")
	if emit.every != common.AnnounceBroadcastEvery {
		t.Fatalf("emission period = %v, want %v", emit.every, common.AnnounceBroadcastEvery)
	}
	if len(emit.conns) != 1 || emit.conns[0] != conn {
		t.Fatalf("emission conns = %v, want exactly the group conn", emit.conns)
	}
	noSeamCall(t, warns, "the missing-interfaces warning with Broadcast off and Multicast on")
	noSeamCall(t, broadcasts, "a second call to the broadcast seam")
}

// Case (c) of the emission gate: an announcement section that is on with both
// Broadcast and Multicast off has nothing left to emit periodically. That is a
// configuration decision, so the seam is never dialed and the run stays silent:
// neither the emission nor the missing-interfaces warning may appear.
func TestRunRootAnnouncementBroadcastOffMulticastOffSkipsEmission(t *testing.T) {
	resetState(t)
	certificatePairFolderFn = func(string) string { return t.TempDir() }
	initConfigFn = announceConfigBroadcast(true, false, false, "", 45880)
	broadcasts := make(chan broadcastCall, 1)
	broadcastConnectionsFn = func(groups mapset.Set[netip.Addr], p int, directed bool) (error, []*net.UDPConn) {
		broadcasts <- broadcastCall{groups: groups, port: p, directed: directed}
		return nil, nil
	}
	emits := make(chan emitCall, 1)
	emitAnnouncementsFn = func(conns []*net.UDPConn, every time.Duration) {
		emits <- emitCall{conns: conns, every: every}
	}
	warns := make(chan string, 4)
	loggerWarnFn = func(format string, a ...any) { warns <- fmt.Sprintf(format, a...) }
	values.Id = "00000000-0000-0000-0000-000000000000"
	_, code := runRoot(nil)
	if code != internal.ErrGame {
		t.Fatalf("code=%d, want %d (ErrGame): the gate must not stop the boot", code, internal.ErrGame)
	}
	noSeamCall(t, broadcasts, "the broadcast seam with Broadcast and Multicast off")
	noSeamCall(t, emits, "the emission seam with Broadcast and Multicast off")
	noSeamCall(t, warns, "the missing-interfaces warning with Broadcast and Multicast off")
}

// Criterion (config.go + root.go initConfig): [Announcement] Broadcast decodes
// into Configuration.Announcement.Broadcast, the koanf default keeps it on for
// documents that do not mention it (the 2.1.0 behaviour), and the flag of the
// previous task (--announceBroadcast) is bound to the same key, so the file and
// the flag are one switch.
func TestInitConfigAnnounceBroadcast(t *testing.T) {
	// initWithDocument writes content to a config.toml, points the run at it and
	// returns the flag set to hand to initConfig.
	initWithDocument := func(t *testing.T, content string) *pflag.FlagSet {
		t.Helper()
		cfgFile := filepath.Join(t.TempDir(), "config.toml")
		if err := os.WriteFile(cfgFile, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		values.CfgFile = cfgFile
		return pflag.NewFlagSet("test", pflag.ContinueOnError)
	}

	t.Run("document turning it off", func(t *testing.T) {
		resetState(t)
		cfg, _ := initConfig(initWithDocument(t, "[Announcement]\nBroadcast = false\n"))
		if cfg.Announcement.Broadcast {
			t.Fatal("Announcement.Broadcast = true, want false from the config document")
		}
	})

	t.Run("default is on", func(t *testing.T) {
		resetState(t)
		cfg, _ := initConfig(initWithDocument(t, "# no [Announcement] section: the defaults decide\n"))
		if !cfg.Announcement.Broadcast {
			t.Fatal("Announcement.Broadcast = false, want the true default so an update keeps the previous behaviour")
		}
	})

	t.Run("flag off wins", func(t *testing.T) {
		resetState(t)
		fs := initWithDocument(t, "# no [Announcement] section: only the flag changes anything\n")
		// The real server flag set, so the binding is checked against the flag
		// the binary actually declares (--announceBroadcast, -b).
		_, singleFs := server.SingleFlagSet("test", nil, func(*pflag.FlagSet) (error, int) { return nil, 0 })
		fs = singleFs.Fs()
		if fs.Lookup("announceBroadcast") == nil {
			t.Fatal("the server flag set does not declare --announceBroadcast")
		}
		if err := fs.Set("announceBroadcast", "false"); err != nil {
			t.Fatalf("set --announceBroadcast=false: %v", err)
		}
		cfg, _ := initConfig(fs)
		if cfg.Announcement.Broadcast {
			t.Fatal("Announcement.Broadcast = true with --announceBroadcast=false: the flag is not bound to Announcement.Broadcast")
		}
	})
}
