package assistant

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/luskaner/ageServer/common/bsManagerConfig"
	commonExecutor "github.com/luskaner/ageServer/common/executor/exec"
	agegame "github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/launcher-common/launcher"

	"github.com/luskaner/ageServer/config-assistant/bsmcfg"
	"github.com/luskaner/ageServer/config-assistant/downloads"
	"github.com/luskaner/ageServer/config-assistant/emu"
	"github.com/luskaner/ageServer/config-assistant/game"
	"github.com/luskaner/ageServer/config-assistant/launchercfg"
	"github.com/luskaner/ageServer/config-assistant/logging"
	"github.com/luskaner/ageServer/config-assistant/steam"
	"github.com/luskaner/ageServer/config-assistant/targetos"
	"github.com/luskaner/ageServer/config-assistant/templates"
	"github.com/luskaner/ageServer/config-assistant/usercfg"
	"github.com/luskaner/ageServer/config-assistant/userdata"
	"github.com/luskaner/ageServer/config-assistant/vcredist"
	"github.com/luskaner/ageServer/config-assistant/xinput"
)

// The two ways to fill the DLC page.
const (
	// DLCModeManual is the checklist the user ticks.
	DLCModeManual = "manual"
	// DLCModeSteam reads the DLCs the signed-in Steam account owns from the
	// store's own owned-apps list, not the local installation.
	DLCModeSteam = "steam"
)

// The two answers of the welcome page.
const (
	// ModeSimple fills every value it can and leaves the advanced pages alone.
	ModeSimple = "simple"
	// ModeAdvanced asks for each choice.
	ModeAdvanced = "advanced"
)

// The sources of a game folder the wizard can offer.
const (
	GameSourceAuto           = "auto"
	GameSourceSteam          = "steam"
	GameSourceSteamOfficial  = "steam_official"
	GameSourceStore          = "msstore"
	GameSourceSteamWine      = "steam_wine"
	GameSourceSteamCrossOver = "steam_crossover"
	GameSourceFolder         = "folder"
)

// officialGameSource reports a source that leaves the Goldberg loader out.
func officialGameSource(source string) bool {
	switch source {
	case GameSourceAuto, GameSourceSteamOfficial, GameSourceStore, GameSourceSteamWine, GameSourceSteamCrossOver:
		return true
	default:
		return false
	}
}

// officialClientExecutable is the launcher keyword for an official source.
func officialClientExecutable(source string) string {
	switch source {
	case GameSourceSteamOfficial:
		return "steam"
	case GameSourceStore:
		return "msstore"
	case GameSourceSteamWine:
		return "steam_wine"
	case GameSourceSteamCrossOver:
		return "steam_crossover"
	default:
		return launcher.ModeAuto
	}
}

// steamOfficialAvailable reports whether the launcher supports native Steam
// for this game on goos. macOS only has it for AoE II: DE.
func steamOfficialAvailable(gameID, goos string) bool {
	if gameID == "" {
		return false
	}
	return slices.Contains(launcher.ClientLauncherOptions(gameID, goos), "steam")
}

// CertificateModeEmulator is the Goldberg choice: its own DLL carries the
// hosts file and the certificate, so the launcher must not touch the machine.
// The other choices are the launcher's system modes (auto, local, user and
// false); false leaves both the hosts file and the certificate store alone.
const CertificateModeEmulator = "emulator"

// systemCertificateMode reports a launcher certificate mode, not the emulator.
func systemCertificateMode(mode string) bool {
	switch mode {
	case launcher.ModeAuto, "local", "user", launcher.ModeFalse:
		return true
	default:
		return false
	}
}

// CatalogGame is one game of the picker.
type CatalogGame struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Code string `json:"code"`
	Exe  string `json:"exe"`
	// AppID is the Steam application id.
	AppID string `json:"appId"`
	// Detected reports an installation found on this machine.
	Detected bool `json:"detected"`
	// Path is where it was found, when it was.
	Path string `json:"path"`
	// WindowsApps marks a Microsoft Store install.
	WindowsApps bool `json:"windowsApps"`
}

// GameInstall is one installation of the selected game the page can offer.
type GameInstall struct {
	Path        string `json:"path"`
	Source      string `json:"source"`
	WindowsApps bool   `json:"windowsApps"`
}

// IsolationState is the userData answer as the window paints it.
type IsolationState struct {
	Isolate bool   `json:"isolate"`
	Auto    bool   `json:"auto"`
	Base    string `json:"base"`
	// Folder is how the game's folder will be named.
	Folder string `json:"folder"`
	// NeedsBase reports that the target cannot derive the base.
	NeedsBase bool `json:"needsBase"`
}

// battleServerPlan is the step's answer, kept out of State because it is what
// Apply writes.
type battleServerPlan struct {
	enabled bool
	manager string
	exe     string
}

// BattleServerState is the optional battle-server-manager step: the manager
// installation and the game's BattleServer.exe that it will start.
type BattleServerState struct {
	Enabled      bool   `json:"enabled"`
	ManagerDir   string `json:"managerDir"`
	ManagerExe   string `json:"managerExe"`
	ConfigPath   string `json:"configPath"`
	Exe          string `json:"exe"`
	ManagerValid bool   `json:"managerValid"`
	ExeValid     bool   `json:"exeValid"`
	Issue        string `json:"issue"`
	// Candidates are the BattleServer.exe files found on this machine right now.
	Candidates []bsmcfg.Candidate `json:"candidates"`
}

// Decision is one value of the summary and where it came from: the automatic
// setup, the user, or the launcher's default.
type Decision struct {
	Label  string `json:"label"`
	Value  string `json:"value"`
	Source string `json:"source"` // automatic, user or default
}

// EditorsState is where the suite's full configuration editors are, when they
// ship beside the launcher. The summary offers them to change what the wizard
// does not cover.
type EditorsState struct {
	Launcher string `json:"launcher"`
	Server   string `json:"server"`
	Manager  string `json:"manager"`
}

// LauncherState is the ageServer launcher step.
type LauncherState struct {
	Root     string `json:"root"`
	Config   string `json:"config"`
	Version  string `json:"version"`
	Detected bool   `json:"detected"`
	// OverrideHostsCerts and SigKey are the arguments that will be written.
	OverrideHostsCerts bool `json:"overrideHostsCerts"`
	SigKey             bool `json:"sigKey"`
	// CertificateMode is how certificates and hosts are handled: emulator or
	// one of the launcher's system modes.
	CertificateMode string `json:"certificateMode"`
}

// Requirements is the state of the download step.
type Requirements struct {
	VC vcredist.Status `json:"vc"`
	// VCPostponed records that the user chose to continue without the runtime.
	VCPostponed bool `json:"vcPostponed"`
	// VCInstaller is the downloaded installer, when there is one.
	VCInstaller string                       `json:"vcInstaller"`
	FullRelease *downloads.FullReleaseResult `json:"fullRelease"`
	Emulator    *downloads.EmulatorResult    `json:"emulator"`
}

// Summary is what the apply step did.
type Summary struct {
	Applied      bool                       `json:"applied"`
	Emu          emu.Result                 `json:"emu"`
	Launcher     launchercfg.Result         `json:"launcher"`
	General      launchercfg.GeneralResult  `json:"general"`
	BattleServer bsmcfg.Result              `json:"battleServer"`
	Validation   []launcher.ValidationError `json:"validation"`
	Warnings     []string                   `json:"warnings"`
	LogPath      string                     `json:"logPath"`
	// Decisions says what was configured and whether the automatic setup, the
	// user or the launcher's default decided it.
	Decisions []Decision `json:"decisions"`
}

// GeneralState is the launcher's general configuration as the two new
// steps of the rail paint it.
type GeneralState struct {
	// Loaded reports that both documents were read and can be edited.
	Loaded bool `json:"loaded"`
	// Config is the effective configuration the steps edit.
	Config launchercfg.General `json:"config"`
}

// DLCState is the DLC page: how its selection is filled and the Steam account
// the automatic mode uses.
type DLCState struct {
	// Mode is DLCModeManual or DLCModeSteam.
	Mode string `json:"mode"`
	// SignedIn reports an account identified by Steam's sign-in.
	SignedIn bool   `json:"signedIn"`
	SteamID  string `json:"steamId"`
	// Owned and Available count this game's DLC entries.
	Owned     int `json:"owned"`
	Available int `json:"available"`
	// SyncedAt is when the last read succeeded, in RFC 3339.
	SyncedAt string `json:"syncedAt"`
	// FromSteam reports that the current selection came from a read.
	FromSteam bool `json:"fromSteam"`
	// Error is the last sign-in or read failure.
	Error string `json:"error"`
}

// State is everything the window paints.
type State struct {
	Version string `json:"version"`
	HostOS  string `json:"hostOs"`
	// Mode is ModeSimple or ModeAdvanced.
	Mode  string `json:"mode"`
	Steps []Step `json:"steps"`

	Games    []CatalogGame `json:"games"`
	GameID   string        `json:"gameId"`
	GameName string        `json:"gameName"`
	GameExe  string        `json:"gameExe"`
	// UseEmu says the Goldberg loader is part of the configuration. An
	// official launcher leaves it out.
	UseEmu     bool   `json:"useEmu"`
	GameSource string `json:"gameSource"`
	// OfficialSteam reports whether this game has the native Steam launcher
	// on this platform.
	OfficialSteam bool          `json:"officialSteam"`
	Installs      []GameInstall `json:"installs"`
	// GameDirValid reports whether the folder check passed.
	GameDirValid bool   `json:"gameDirValid"`
	GameDir      string `json:"gameDir"`
	EmuDir       string `json:"emuDir"`
	EmuDirValid  bool   `json:"emuDirValid"`

	Isolation    IsolationState    `json:"isolation"`
	User         usercfg.Values    `json:"user"`
	UserIssues   []usercfg.Issue   `json:"userIssues"`
	Languages    []string          `json:"languages"`
	Countries    []usercfg.Country `json:"countries"`
	DLCs         []templates.DLC   `json:"dlcs"`
	SelectedDLCs []string          `json:"selectedDlcs"`
	UnlockAll    bool              `json:"unlockAll"`
	HasDLCs      bool              `json:"hasDlcs"`
	DLC          DLCState          `json:"dlc"`
	DLLs         []emu.DLL         `json:"dlls"`
	OptionalDLLs []string          `json:"optionalDlls"`

	Launcher     LauncherState     `json:"launcher"`
	General      GeneralState      `json:"general"`
	BattleServer BattleServerState `json:"battleServer"`
	Editors      EditorsState      `json:"editors"`
	Requirements Requirements      `json:"requirements"`

	CacheRoot string   `json:"cacheRoot"`
	LogPath   string   `json:"logPath"`
	Summary   Summary  `json:"summary"`
	Warnings  []string `json:"warnings"`
	// ArchiveRoot is the full archive folder that contains the assistant. The
	// simple setup downloads and installs the emulator there.
	ArchiveRoot string `json:"archiveRoot"`
	// StartLauncher is the summary's answer: start the launcher when the
	// assistant closes.
	StartLauncher bool `json:"startLauncher"`
}

// Assistant owns the wizard's state and performs every step.
//
// It is the companion's logic, not a window: the application paints State and
// forwards the calls, and Emit is how a download or the apply is narrated.
type Assistant struct {
	// Emit narrates a step to whoever is listening: the application turns it
	// into one of its events. It is nil when nobody is listening.
	Emit func(name string, payload any)
	// OpenURL hands a URL to the system browser. Steam's password only ever
	// reaches Steam's own page, so the sign-in happens there and not in this
	// process. It is nil when the window did not provide one.
	OpenURL func(string) error
	// SteamAuth opens Steam's own sign-in page and returns the apps the
	// signed-in account owns. It is provided by the window, which owns the
	// embedded browser; the library never handles Steam credentials.
	SteamAuth func(context.Context) (steam.Auth, error)
	mu        sync.Mutex
	version   string
	settings  Settings
	log       *logging.Logger

	started   bool
	target    targetos.OS
	mode      string
	gameID    string
	gameDir   string
	gameDirOK bool
	useEmu    bool
	// certificateMode is CertificateModeEmulator or a system mode. It is empty
	// until the emulator is configured, when it defaults to the emulator.
	certificateMode string
	// officialCertificateMode is the separate choice for an official launcher.
	// It defaults to the system's automatic mode and never inherits the
	// emulator's choice.
	officialCertificateMode string
	gameSource              string
	installs                []game.Found
	emuDir                  string
	emuDirOK                bool
	isolation               userdata.Decision
	user                    usercfg.Values
	userIssues              []usercfg.Issue
	dlcs                    map[string]bool
	dlcsSaved               bool
	unlockAll               bool
	optionalDLLs            map[string]bool

	// Whether each value was chosen in the window, so the summary can tell an
	// automatic setup from a decision. They are not persisted: the summary is
	// written by the Apply of the run that made the choices.
	userGame      bool
	userGameDir   bool
	userEmuDir    bool
	userIsolation bool
	userBattle    bool
	userGeneral   bool
	userAccount   bool
	userDLCs      bool

	// The DLC page's Steam mode: the account Steam signed in and the DLCs the
	// account owns, as read from Steam's own session.
	dlcMode        string
	steamID        string
	steamAuthed    bool
	steamOwned     map[string]bool
	steamSynced    time.Time
	steamFromSteam bool
	dlcError       string

	// The optional battle-server-manager setup: the manager installation and
	// the game's BattleServer.exe it will start.
	battleServer battleServerPlan

	launcherRoot    string
	launcherLayout  launchercfg.Layout
	launcherVersion launchercfg.Version
	launcherCaps    launchercfg.Capabilities
	args            launchercfg.Args

	// The general configuration the two new steps edit: the values, and the
	// ones that were read before the first edit, which is what the writer
	// compares against so an untouched file stays byte-identical.
	general       launchercfg.General
	generalBefore launcher.Configuration
	generalLoaded bool

	detected    []game.Found
	warnings    []string
	vc          vcredist.Status
	vcPostponed bool
	vcInstaller string

	fullRelease *downloads.FullReleaseResult
	emulator    *downloads.EmulatorResult

	cacheRoot     string
	notes         map[string]string
	summary       Summary
	startLauncher bool
}

// New builds the wizard, restoring what the last run remembered.
func New(version string) *Assistant {
	settings, settingsFound := loadSettings()
	service := &Assistant{
		version:      version,
		settings:     settings,
		notes:        make(map[string]string),
		dlcs:         make(map[string]bool),
		optionalDLLs: make(map[string]bool),
		dlcMode:      DLCModeManual,
		steamOwned:   make(map[string]bool),
		cacheRoot:    strings.TrimSpace(settings.CacheRoot),
	}
	// The game runs on the machine the assistant is running on; there is no
	// other target to choose.
	service.target = targetos.Current()
	service.mode = settings.Mode
	if service.mode != ModeSimple && service.mode != ModeAdvanced {
		service.mode = ""
	}
	if service.cacheRoot == "" {
		if root, err := downloads.DefaultCacheRoot(); err == nil {
			service.cacheRoot = root
		}
	}
	// The simple setup keeps its downloads and its extraction folders in the
	// full archive the assistant ships in, so everything it needs stays
	// together and nothing lands in a system temporary folder.
	if service.mode == ModeSimple {
		if root := ArchiveRoot(); root != "" {
			service.cacheRoot = root
		}
	}
	service.vcInstaller = existingVCInstaller(service.cacheRoot)
	service.isolation = userdata.Default(service.target)
	if settingsFound {
		service.isolation = userdata.Decision{
			Isolate: settings.Isolate,
			Auto:    settings.IsolationAuto,
			Base:    settings.IsolationBase,
		}
	}
	if service.isolation.Auto && service.target != targetos.Windows {
		service.isolation.Auto = false
	}
	// The simple setup never asks about userData: the game keeps its real
	// profile, which is what the launcher calls Shared.
	if service.mode == ModeSimple {
		service.isolation = userdata.Decision{}
	}
	service.startLauncher = settings.StartLauncher
	if !settings.StartLauncherSet {
		service.startLauncher = true
	}
	if _, ok := agegame.InfoFor(settings.GameID); ok {
		service.gameID = settings.GameID
	}
	service.gameSource = settings.GameSource
	if service.gameSource == "" {
		service.gameSource = GameSourceFolder
	}
	service.useEmu = !officialGameSource(service.gameSource)
	service.certificateMode = strings.TrimSpace(settings.CertificateMode)
	if !systemCertificateMode(service.certificateMode) && service.certificateMode != CertificateModeEmulator {
		service.certificateMode = ""
	}
	service.gameDir = settings.GameDir
	if service.gameSource == GameSourceAuto {
		service.gameDir = ""
	}
	service.emuDir = settings.EmuDir
	if service.emuDir == "" {
		service.emuDir = defaultEmuDir()
	}
	// The simple setup installs the emulator in the full archive folder and
	// never asks for another one.
	if service.mode == ModeSimple {
		if root := ArchiveRoot(); root != "" {
			service.emuDir = root
		}
	}
	service.user = settings.User
	if service.user.AccountName == "" {
		service.user.AccountName = suggestedAccountName()
	}
	service.launcherRoot = strings.TrimSpace(settings.LauncherRoot)
	// A remembered launcher is a choice and survives. Otherwise the assistant
	// finds the one the full archive ships beside it (./launcher, ../launcher
	// or ../../launcher); the page only asks when none is found.
	if !launchercfg.IsInstallation(service.launcherRoot) {
		if root := launchercfg.FindInstallation(service.launcherRoot); root != "" {
			service.launcherRoot = root
		}
	}
	service.battleServer = battleServerPlan{
		enabled: settings.BattleServerEnabled,
		manager: strings.TrimSpace(settings.BattleServerDir),
		exe:     strings.TrimSpace(settings.BattleServerExe),
	}
	if service.mode == ModeSimple {
		service.preferArchiveComponents()
	}
	service.args = launchercfg.Args{OverrideHostsCerts: settings.OverrideHostsCerts}
	service.unlockAll = settings.UnlockAll
	service.dlcsSaved = settings.DLCsSaved
	if settings.DLCMode == DLCModeSteam {
		service.dlcMode = DLCModeSteam
	}
	service.steamID = strings.TrimSpace(settings.SteamID)
	for _, id := range settings.DLCs {
		service.dlcs[id] = true
	}
	// The simple setup used to mark every DLC as owned. That was not a Steam
	// read, so it must not stand in for the account's real ownership now: the
	// page starts on Steam and asks for a sign-in instead.
	if service.mode == ModeSimple && service.dlcMode != DLCModeSteam {
		service.dlcs = make(map[string]bool)
		service.dlcsSaved = false
		service.dlcMode = DLCModeSteam
	}
	if service.dlcMode == DLCModeSteam && service.dlcsSaved {
		service.steamOwned = cloneSelection(service.dlcs)
		service.steamFromSteam = true
	}
	service.steamAuthed = service.steamID != ""
	for _, name := range settings.OptionalDLLs {
		service.optionalDLLs[name] = true
	}
	service.detected = game.DetectAll()
	if service.gameID != "" {
		service.installs = game.DetectGameInstalls(service.gameID)
	}
	if service.gameID == "" && len(service.detected) == 1 {
		only := service.detected[0]
		// The simple setup only configures Steam installations: a lone
		// Microsoft Store install is not silently turned into the official
		// launcher there.
		if service.mode != ModeSimple || only.Source == game.SourceSteam {
			service.gameID = only.ID
			service.gameDir = only.Path
			service.gameDirOK = true
			service.gameSource = gameSourceOf(only)
			service.useEmu = service.gameSource != GameSourceStore
			service.installs = game.DetectGameInstalls(service.gameID)
		}
	}
	if service.gameID != "" && service.gameDir == "" {
		switch service.gameSource {
		case GameSourceAuto:
			service.gameDirOK = true
			service.emuDirOK = true
			service.useEmu = false
		case GameSourceSteamOfficial, GameSourceStore, GameSourceSteamWine, GameSourceSteamCrossOver:
			// These official launchers find the game without a folder; keep the
			// source the user chose.
			service.gameDirOK = true
			service.emuDirOK = true
			service.useEmu = false
		case GameSourceSteam:
			service.useEmu = true
			service.useSteamInstallLocked()
		default:
			if service.mode == ModeSimple {
				service.useSteamInstallLocked()
			} else {
				service.useDetectedInstallLocked(false)
			}
		}
	}
	if service.gameID != "" && service.gameDir != "" {
		// A remembered folder has to pass the same check as a typed one:
		// otherwise a game configured on a previous run looks invalid. A
		// Microsoft Store folder is protected, so its presence is the check.
		if service.gameSource == GameSourceStore || service.gameSource == GameSourceAuto {
			service.gameDirOK = true
			service.useEmu = false
		} else if service.target.RealValidation() {
			service.gameDirOK = game.ValidateFolder(service.gameDir, service.gameID) == nil
		} else {
			service.gameDirOK = filepath.IsAbs(service.gameDir)
		}
	}
	if service.gameID != "" {
		if service.useEmu {
			service.emuDirOK = emu.ValidateEmuDir(service.emuDir, service.gameDir, service.target) == nil
		} else {
			service.emuDirOK = true
		}
	}
	if service.battleServer.manager == "" {
		service.battleServer.manager = findManager(service.launcherRoot)
	}
	if service.battleServer.exe == "" && service.gameID != "" {
		service.battleServer.exe = bsManagerConfig.Auto
	}
	if service.launcherRoot != "" && service.gameID != "" {
		service.probeLauncherLocked()
	}
	service.loadGeneralLocked()
	if service.useEmu {
		service.autoServerArgsLocked()
	}
	service.refreshVCLocked()
	service.saveLocked()
	return service
}

// gameSourceOf is the source label a detected installation gets.
func gameSourceOf(found game.Found) string {
	if found.WindowsApps || found.Source == game.SourceStore {
		return GameSourceStore
	}
	if found.Source == game.SourceSteam {
		return GameSourceSteam
	}
	return GameSourceFolder
}

// gameInstalls turns the detected installations into the window's shape.
func gameInstalls(found []game.Found) []GameInstall {
	installs := make([]GameInstall, 0, len(found))
	for _, entry := range found {
		installs = append(installs, GameInstall{
			Path:        entry.Path,
			Source:      gameSourceOf(entry),
			WindowsApps: entry.WindowsApps,
		})
	}
	return installs
}

// useDetectedInstallLocked picks the first detected installation that can use
// the emulator, falling back to a Microsoft Store one, which needs the official
// launcher. user records that the choice came from the window, not the automatic
// setup.
func (s *Assistant) useDetectedInstallLocked(user bool) bool {
	if s.gameID == "" {
		return false
	}
	if len(s.installs) == 0 {
		s.installs = game.DetectGameInstalls(s.gameID)
	}
	if len(s.installs) == 0 {
		return false
	}
	chosen := s.installs[0]
	for _, install := range s.installs {
		if !install.WindowsApps {
			chosen = install
			break
		}
	}
	s.applyInstallLocked(chosen)
	if user {
		s.userGame = true
		s.userGameDir = true
	}
	return true
}

// useSteamInstallLocked picks the first Steam installation the simple setup can
// configure. A folder that Steam did not install stays unchosen: the page then
// asks for it by hand.
func (s *Assistant) useSteamInstallLocked() bool {
	if s.gameID == "" {
		return false
	}
	if len(s.installs) == 0 {
		s.installs = game.DetectGameInstalls(s.gameID)
	}
	for _, install := range s.installs {
		if install.Source == game.SourceSteam && !install.WindowsApps {
			s.applyInstallLocked(install)
			return true
		}
	}
	return false
}

// detectedInstallsLocked returns the current detection, refreshing it once if
// no scan has run for this game yet.
func (s *Assistant) detectedInstallsLocked() []game.Found {
	if s.installs == nil {
		s.installs = game.DetectGameInstalls(s.gameID)
	}
	return s.installs
}

// detectedSteamInstallLocked finds a Steam installation that Goldberg can use.
// A Microsoft Store registration is never returned.
func (s *Assistant) detectedSteamInstallLocked() (game.Found, bool) {
	for _, install := range s.detectedInstallsLocked() {
		if install.Source == game.SourceSteam && !install.WindowsApps {
			return install, true
		}
	}
	return game.Found{}, false
}

// detectedStoreInstallLocked finds the Microsoft Store registration, which is
// only usable through the official Xbox launcher.
func (s *Assistant) detectedStoreInstallLocked() (game.Found, bool) {
	for _, install := range s.detectedInstallsLocked() {
		if install.Source == game.SourceStore || install.WindowsApps {
			return install, true
		}
	}
	return game.Found{}, false
}

// applyInstallLocked records one detected folder. A Microsoft Store path is an
// official Xbox install: WindowsApps is protected and the Goldberg loader is
// not used, so the launcher resolves the game itself.
func (s *Assistant) applyInstallLocked(found game.Found) {
	s.gameDir = found.Path
	s.gameSource = gameSourceOf(found)
	s.useEmu = s.gameSource != GameSourceStore
	if !s.useEmu {
		s.gameDirOK = true
		s.emuDirOK = true
		s.restoreServerArgsLocked()
		s.setNoteLocked(stepGame, "Microsoft Store install: the official launcher is used; the Goldberg emulator is not.")
		return
	}
	if s.target.RealValidation() {
		s.gameDirOK = game.ValidateFolder(found.Path, s.gameID) == nil
	} else {
		s.gameDirOK = filepath.IsAbs(found.Path)
	}
	s.emuDirOK = emu.ValidateEmuDir(s.emuDir, s.gameDir, s.target) == nil
	s.autoServerArgsLocked()
	s.setNoteLocked(stepGame, "Steam folder: "+found.Path)
}

// useAutomaticInstallLocked asks the launcher to find the game itself. That is
// the official launcher only: without a folder the Goldberg loader has nothing
// to point at, so the emulator steps are not used.
func (s *Assistant) useAutomaticInstallLocked() {
	s.gameDir = ""
	s.gameDirOK = true
	s.emuDirOK = true
	s.useEmu = false
	s.gameSource = GameSourceAuto
	s.restoreServerArgsLocked()
	s.setNoteLocked(stepGame, "Automatic: the launcher finds the game; the Goldberg emulator is not used.")
}

// existingVCInstaller is the redistributable a previous run downloaded, when
// it is still a valid installer. The page can then offer to run it again after
// restarting instead of asking for another download.
func existingVCInstaller(cacheRoot string) string {
	if strings.TrimSpace(cacheRoot) == "" {
		return ""
	}
	path := filepath.Join(cacheRoot, "downloads", vcredist.InstallerName)
	if err := vcredist.ValidateInstaller(path); err != nil {
		return ""
	}
	return path
}

// suggestedAccountName is the OS user name the README's field suggests.
func suggestedAccountName() string {
	for _, name := range []string{os.Getenv("USERNAME"), os.Getenv("USER"), os.Getenv("LOGNAME")} {
		if name = strings.TrimSpace(name); name != "" {
			return name
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Base(home)
	}
	return ""
}

// defaultEmuDir is a per-user folder outside any game installation.
func defaultEmuDir() string {
	if dir, err := os.UserConfigDir(); err == nil {
		return filepath.Join(dir, "ageServerLauncherCompanion", "emulator")
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, "ageServerLauncherCompanion", "emulator")
	}
	return ""
}

// logLocked returns the run log, opening it on first use.
func (s *Assistant) logLocked() *logging.Logger {
	if s.log != nil {
		return s.log
	}
	dir := filepath.Join(s.cacheRoot, "logs")
	opened, err := logging.New(dir)
	if err != nil {
		s.warnLocked(fmt.Sprintf("The operation log could not be opened: %v", err))
		return nil
	}
	s.log = opened
	s.log.Infof("config-assistant %s on %s, target %s", s.version, targetos.Current(), s.target)
	return opened
}

func (s *Assistant) warnLocked(message string) {
	if slices.Contains(s.warnings, message) {
		return
	}
	s.warnings = append(s.warnings, message)
	if s.log != nil {
		s.log.Warnf("%s", message)
	}
}

// saveLocked persists the choices.
func (s *Assistant) saveLocked() {
	settings := Settings{
		Mode:                s.mode,
		GameID:              s.gameID,
		GameDir:             s.gameDir,
		GameSource:          s.gameSource,
		BattleServerEnabled: s.battleServer.enabled,
		BattleServerDir:     s.battleServer.manager,
		BattleServerExe:     s.battleServer.exe,
		EmuDir:              s.emuDir,
		LauncherRoot:        s.launcherRoot,
		CacheRoot:           s.cacheRoot,
		User:                s.user,
		DLCs:                sortedKeys(s.dlcs),
		DLCsSaved:           s.dlcsSaved,
		UnlockAll:           s.unlockAll,
		DLCMode:             s.dlcMode,
		SteamID:             s.steamID,
		OptionalDLLs:        sortedKeys(s.optionalDLLs),
		Isolate:             s.isolation.Isolate,
		IsolationAuto:       s.isolation.Auto,
		IsolationBase:       s.isolation.Base,
		CertificateMode:     s.certificateMode,
		OverrideHostsCerts:  s.args.OverrideHostsCerts,
		StartLauncher:       s.startLauncher,
		StartLauncherSet:    true,
	}
	s.settings = settings
	if err := settings.save(); err != nil && s.log != nil {
		s.log.Warnf("The settings could not be saved: %v", err)
	}
}

func sortedKeys(values map[string]bool) []string {
	keys := make([]string, 0, len(values))
	for key, value := range values {
		if value {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return keys
}

// probeLauncherLocked reads the launcher layout and version of the configured
// root, without failing when it is not there.
func (s *Assistant) probeLauncherLocked() {
	if s.launcherRoot == "" {
		return
	}
	layout, err := launchercfg.FoundInstallation(s.launcherRoot, s.gameID)
	if err != nil {
		s.warnLocked(err.Error())
		return
	}
	s.launcherLayout = layout
	s.launcherVersion, _ = launchercfg.VersionOf(filepath.Join(s.launcherRoot, launchercfg.LauncherExe))
	s.launcherCaps = launchercfg.CapabilitiesFor(s.launcherVersion)
	if !s.launcherVersion.Known() {
		s.args = launchercfg.Args{}
	}
}

// refreshVCLocked reads the runtime's state.
func (s *Assistant) refreshVCLocked() {
	status, err := vcredist.Detect(s.target)
	if err != nil {
		s.warnLocked(err.Error())
		status = vcredist.Status{Required: s.target == targetos.Windows, Minimum: vcredist.MinimumVersion, DownloadURL: vcredist.DownloadURL}
	}
	s.vc = status
}

// readyLocked reports whether a step's requirements are met.
func (s *Assistant) vcReadyLocked() bool {
	return !s.vc.Required || s.vc.MeetsMinimum || s.vcPostponed
}

func (s *Assistant) userReadyLocked() bool {
	return len(s.userIssues) == 0 && usercfg.Normalize(s.user).AccountName != ""
}

func (s *Assistant) gameReadyLocked() bool {
	if s.gameID == "" || !s.gameDirOK || s.isolation.Validate(s.target) != nil {
		return false
	}
	return !s.useEmu || s.emuDirOK
}

func (s *Assistant) requirementsReadyLocked() bool {
	return !s.useEmu || (s.vcReadyLocked() && s.fullRelease != nil && s.emulator != nil)
}

func (s *Assistant) launcherReadyLocked() bool {
	return s.launcherRoot != "" && s.launcherLayout.GameConfig != ""
}

// stepsLocked derives the rail from the real state of the run.
func (s *Assistant) stepsLocked() []Step {
	states := map[string]string{
		stepWelcome:      stepPending,
		stepRequirements: stepPending,
		stepGame:         stepPending,
		stepLauncher:     stepPending,
		stepBehavior:     stepPending,
		stepUser:         stepPending,
		stepDLCs:         stepPending,
		stepApply:        stepPending,
		stepSummary:      stepPending,
	}
	if s.started || s.gameID != "" {
		states[stepWelcome] = stepDone
	}
	if !s.useEmu {
		states[stepRequirements] = stepSkipped
	} else if s.requirementsReadyLocked() {
		states[stepRequirements] = stepDone
	}
	if s.gameReadyLocked() {
		states[stepGame] = stepDone
	}
	if s.launcherReadyLocked() {
		states[stepLauncher] = stepDone
		// The launch behavior is one step: a battle-server-manager that was
		// asked for has to be usable before the step is done. A document that
		// could not be read is not a wall: the step is skipped (Apply still
		// reaches it) and the warning says why.
		switch {
		case s.battleServer.enabled && !s.battleServerReadyLocked():
			states[stepBehavior] = stepPending
		case s.generalLoaded && launchercfg.BlockingGeneral(s.general.Issues) == nil:
			states[stepBehavior] = stepDone
		default:
			states[stepBehavior] = stepSkipped
		}
	}
	if !s.useEmu {
		states[stepUser] = stepSkipped
	} else if s.userReadyLocked() {
		states[stepUser] = stepDone
	}
	if !s.useEmu || (s.gameID != "" && !templates.HasDLCs(s.gameID)) {
		states[stepDLCs] = stepSkipped
	} else if s.dlcsSaved {
		states[stepDLCs] = stepDone
	}
	if s.summary.Applied {
		states[stepApply] = stepDone
		states[stepSummary] = stepDone
	}
	steps := make([]Step, 0, len(stepCatalog))
	activeSet := false
	for _, entry := range stepCatalog {
		state := states[entry.id]
		if state == stepPending && !activeSet {
			state = stepActive
			activeSet = true
		}
		steps = append(steps, Step{
			ID:    entry.id,
			Label: entry.label,
			Hint:  entry.hint,
			State: state,
			Note:  s.notes[entry.id],
		})
	}
	return steps
}

// setNoteLocked records what a step did.
func (s *Assistant) setNoteLocked(step string, note string) {
	s.notes[step] = note
}

// catalogLocked lists the games with what was detected.
func (s *Assistant) catalogLocked() []CatalogGame {
	byID := make(map[string]game.Found, len(s.detected))
	for _, found := range s.detected {
		if previous, ok := byID[found.ID]; !ok || (previous.WindowsApps && !found.WindowsApps) {
			byID[found.ID] = found
		}
	}
	games := make([]CatalogGame, 0, len(agegame.Catalog))
	for _, info := range agegame.Catalog {
		entry := CatalogGame{
			ID:    info.ID,
			Name:  info.Name,
			Code:  info.Code,
			Exe:   game.GameExe(info.ID),
			AppID: game.AppID(info.ID),
		}
		if found, ok := byID[info.ID]; ok {
			entry.Detected = true
			entry.Path = found.Path
			entry.WindowsApps = found.WindowsApps
		}
		games = append(games, entry)
	}
	return games
}

// State returns the whole wizard state.
func (s *Assistant) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stateLocked()
}

// certificateModeLocked is the choice the page shows. The emulator and an
// official launcher have independent choices: the official launcher defaults
// to the system's automatic mode instead of inheriting Goldberg's emulator
// setting or whichever value the read document happened to have.
func (s *Assistant) certificateModeLocked() string {
	if s.useEmu {
		if s.certificateMode == "" {
			return CertificateModeEmulator
		}
		return s.certificateMode
	}
	if systemCertificateMode(s.officialCertificateMode) {
		return s.officialCertificateMode
	}
	return launcher.ModeAuto
}

func (s *Assistant) stateLocked() State {
	state := State{
		Version:       s.version,
		HostOS:        targetos.Current().Name(),
		Mode:          s.mode,
		Steps:         s.stepsLocked(),
		Games:         s.catalogLocked(),
		GameID:        s.gameID,
		GameDir:       s.gameDir,
		GameDirValid:  s.gameDirOK,
		UseEmu:        s.useEmu,
		GameSource:    s.gameSource,
		OfficialSteam: steamOfficialAvailable(s.gameID, runtime.GOOS),
		Installs:      gameInstalls(s.installs),
		EmuDir:        s.emuDir,
		EmuDirValid:   s.emuDirOK,
		User:          s.user,
		UserIssues:    append([]usercfg.Issue(nil), s.userIssues...),
		Countries:     usercfg.CountriesList(),
		SelectedDLCs:  sortedKeys(s.dlcs),
		UnlockAll:     s.unlockAll,
		OptionalDLLs:  sortedKeys(s.optionalDLLs),
		CacheRoot:     s.cacheRoot,
		Summary:       s.summary,
		Warnings:      append([]string(nil), s.warnings...),
		ArchiveRoot:   ArchiveRoot(),
		StartLauncher: s.startLauncher,
		Launcher: LauncherState{
			Root:               s.launcherRoot,
			Config:             s.launcherLayout.GameConfig,
			Version:            s.launcherVersion.String(),
			Detected:           launchercfg.IsInstallation(s.launcherRoot),
			OverrideHostsCerts: s.args.OverrideHostsCerts,
			CertificateMode:    s.certificateModeLocked(),
		},
		General: GeneralState{
			Loaded: s.generalLoaded,
			Config: s.general,
		},
		BattleServer: s.battleServerStateLocked(),
		Editors:      s.editorsLocked(),
		Requirements: Requirements{
			VC:          s.vc,
			VCPostponed: s.vcPostponed,
			VCInstaller: s.vcInstaller,
			FullRelease: s.fullRelease,
			Emulator:    s.emulator,
		},
	}
	if info, ok := agegame.InfoFor(s.gameID); ok {
		state.GameName = info.Name
		state.GameExe = game.GameExe(info.ID)
		state.DLLs = emu.AvailableDLLs(info.ID)
	}
	if s.gameID != "" {
		if values, err := templates.For(s.gameID); err == nil {
			state.Languages = values.Languages
			state.HasDLCs = len(values.AppINI) > 0
			state.DLCs, _ = templates.DLCs(s.gameID)
		}
	}
	mode := s.dlcMode
	if mode != DLCModeSteam {
		mode = DLCModeManual
	}
	state.DLC = DLCState{
		Mode:      mode,
		SignedIn:  s.steamAuthed || s.steamID != "" || s.steamFromSteam,
		SteamID:   s.steamID,
		Owned:     len(s.steamOwned),
		Available: len(state.DLCs),
		FromSteam: s.steamFromSteam,
		Error:     s.dlcError,
	}
	if !s.steamSynced.IsZero() {
		state.DLC.SyncedAt = s.steamSynced.Format(time.RFC3339)
	}
	state.Isolation = IsolationState{
		Isolate:   s.isolation.Isolate,
		Auto:      s.isolation.Auto,
		Base:      s.isolation.Base,
		Folder:    userdata.GameFolder(isolationBaseForDisplay(s.isolation, s.target), s.gameID),
		NeedsBase: s.isolation.Isolate && s.target == targetos.Unix && strings.TrimSpace(s.isolation.Base) == "",
	}
	if s.log != nil {
		state.LogPath = s.log.Path()
	}
	return state
}

// isolationBaseForDisplay is the base the folder preview is built on. An
// automatic Windows base has no preview: the launcher derives it on the machine
// the game runs on.
func isolationBaseForDisplay(decision userdata.Decision, target targetos.OS) string {
	if target == targetos.Windows {
		if decision.Auto {
			// The launcher derives the base from the profile on the target
			// machine; the preview names the folder it will use there.
			return "%USERPROFILE%"
		}
		return decision.Base
	}
	return decision.Base
}

// emit narrates a step to whoever is listening.
func (s *Assistant) emit(name string, payload any) {
	if s.Emit != nil {
		s.Emit(name, payload)
	}
}

// Begin marks the welcome page as seen and records whether the user chose the
// automatic or the advanced setup. The simple setup fills every value it can
// before the first page is shown.
func (s *Assistant) Begin(mode string) State {
	s.mu.Lock()
	defer s.mu.Unlock()
	if mode == ModeSimple || mode == ModeAdvanced {
		s.mode = mode
	}
	if s.mode == "" {
		s.mode = ModeSimple
	}
	s.started = true
	if s.mode == ModeSimple {
		s.setNoteLocked(stepWelcome, "Simple setup: the assistant fills what it can.")
		s.applySimpleDefaultsLocked()
		s.autoConfigureLocked()
	} else {
		s.setNoteLocked(stepWelcome, "Advanced setup.")
		s.setNoteLocked(stepGame, "")
		s.setNoteLocked(stepBehavior, "")
	}
	s.saveLocked()
	return s.stateLocked()
}

// applySimpleDefaultsLocked is the simple setup's fixed answers: the emulator
// and every download live in the full archive folder, and userData stays
// Shared. None of them is a question the simple run asks.
func (s *Assistant) applySimpleDefaultsLocked() {
	if root := ArchiveRoot(); root != "" {
		s.cacheRoot = root
		s.emuDir = root
	}
	s.isolation = userdata.Decision{}
	s.preferArchiveComponents()
	// The simple setup is a Goldberg setup. An official source chosen in the
	// advanced setup has no folder for the emulator and would leave the simple
	// flow with its emulator steps hidden; start over from the detected Steam
	// installation instead of carrying that source into this mode.
	if officialGameSource(s.gameSource) {
		s.gameSource = GameSourceFolder
		s.gameDir = ""
		s.gameDirOK = false
	}
	s.useEmu = !officialGameSource(s.gameSource)
	s.certificateMode = CertificateModeEmulator
	if s.gameID != "" {
		if s.useEmu && (s.gameDir == "" || game.IsWindowsApps(s.gameDir)) {
			s.gameDir = ""
			s.gameDirOK = false
			s.gameSource = GameSourceFolder
			s.useSteamInstallLocked()
		}
		s.emuDirOK = !s.useEmu || emu.ValidateEmuDir(s.emuDir, s.gameDir, s.target) == nil
	}
}

// preferArchiveComponents points the simple run at the full archive the
// assistant is deployed in. A launcher or manager remembered from an older run
// must not hide the ones shipped beside this executable: that is the whole
// installation the simple setup is meant to configure.
func (s *Assistant) preferArchiveComponents() {
	if root := launchercfg.SiblingInstallation(); root != "" {
		s.launcherRoot = root
	}
	if dir := siblingManager(); dir != "" {
		s.battleServer.manager = dir
		if s.battleServer.enabled && strings.TrimSpace(s.battleServer.exe) == "" {
			s.battleServer.exe = bsManagerConfig.Auto
		}
	}
}

// autoConfigureLocked is the simple setup: pick the game and folders it can,
// turn on the manager when the game needs one, and use the launcher defaults.
// It never overwrites a value the user already chose.
func (s *Assistant) autoConfigureLocked() {
	if s.gameID == "" && len(s.detected) > 0 {
		// Only a Steam installation is taken automatically; with none, the
		// Game page asks which game and where it is.
		var chosen *game.Found
		for index := range s.detected {
			if s.detected[index].Source == game.SourceSteam && !s.detected[index].WindowsApps {
				chosen = &s.detected[index]
				break
			}
		}
		if chosen != nil {
			s.gameID = chosen.ID
			s.installs = game.DetectGameInstalls(chosen.ID)
		}
	}
	if s.gameID == "" {
		return
	}
	if s.gameSource != GameSourceAuto && s.gameSource != GameSourceStore && s.gameDir == "" {
		s.useSteamInstallLocked()
	}
	if s.gameSource == GameSourceStore && s.gameDir != "" {
		s.useEmu = false
		s.gameDirOK = true
		s.emuDirOK = true
	}
	if s.launcherRoot != "" {
		s.probeLauncherLocked()
		s.loadGeneralLocked()
	}
	if s.useEmu {
		s.emuDirOK = emu.ValidateEmuDir(s.emuDir, s.gameDir, s.target) == nil
		s.autoServerArgsLocked()
	}
	if s.battleServer.manager == "" {
		s.battleServer.manager = findManager(s.launcherRoot)
	}
	requiredManager := s.gameID == agegame.AoE4 || s.gameID == agegame.AoM
	if s.battleServer.enabled && !requiredManager && bsmcfg.ValidateManager(s.battleServer.manager) != nil {
		// A remembered manager that is no longer there must not turn a simple
		// run into a blocked step: turn the optional feature off and let the
		// launcher keep its existing manager settings.
		s.battleServer.enabled = false
		s.setNoteLocked(stepBehavior, "Simple setup: no battle-server-manager was found; the step is skipped.")
	}
	if !s.battleServer.enabled && (s.gameID == agegame.AoE4 || s.gameID == agegame.AoM) &&
		bsmcfg.ValidateManager(s.battleServer.manager) == nil {
		s.battleServer.enabled = true
		s.battleServer.exe = bsManagerConfig.Auto
		s.setNoteLocked(stepBehavior, "Simple setup: the manager starts the game's battle server.")
	}
	if s.battleServer.enabled {
		s.seedBattleServerLocked()
	}
	if s.user.AccountName == "" {
		s.user.AccountName = suggestedAccountName()
	}
	s.setNoteLocked(stepGame, "Simple setup filled this step; change it if needed.")
}

// DetectGames rescans the machine for installations.
func (s *Assistant) DetectGames() (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.detected = game.DetectAll()
	if s.gameID != "" {
		s.installs = game.DetectGameInstalls(s.gameID)
	}
	s.setNoteLocked(stepGame, fmt.Sprintf("%d installation(s) found on Steam and the Microsoft Store.", len(s.detected)))
	return s.stateLocked(), nil
}

// SelectGame picks the game and proposes its folders.
func (s *Assistant) SelectGame(gameID string) (State, error) {
	if _, ok := agegame.InfoFor(gameID); !ok {
		return State{}, fmt.Errorf("unsupported game %q", gameID)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.started = true
	previous := s.gameID
	s.gameID = gameID
	s.installs = game.DetectGameInstalls(gameID)
	if previous != gameID || (s.gameDir == "" && s.gameSource != GameSourceAuto && s.gameSource != GameSourceStore) {
		s.gameDir = ""
		s.gameDirOK = false
		s.gameSource = GameSourceFolder
		s.useEmu = true
		if s.mode == ModeSimple {
			if !s.useSteamInstallLocked() {
				s.emuDirOK = false
			}
		} else if !s.useDetectedInstallLocked(false) {
			s.emuDirOK = false
		}
	}
	if s.target == targetos.Unix && s.isolation.Base == "" {
		s.isolation.Base = userdata.ProposeBase(s.target, gameID)
	}
	valid := make(map[string]bool, len(s.dlcs))
	if entries, err := templates.DLCs(gameID); err == nil {
		ids := make(map[string]bool, len(entries))
		for _, entry := range entries {
			ids[entry.ID] = true
		}
		for id := range s.dlcs {
			if ids[id] {
				valid[id] = true
			}
		}
	}
	s.dlcs = valid
	s.dlcsSaved = false
	if s.mode == ModeSimple {
		s.dlcMode = DLCModeSteam
	}
	s.steamOwned = make(map[string]bool)
	s.steamSynced = time.Time{}
	s.steamFromSteam = false
	s.dlcError = ""
	if s.useEmu {
		s.emuDirOK = emu.ValidateEmuDir(s.emuDir, s.gameDir, s.target) == nil
	} else {
		s.emuDirOK = true
	}
	s.battleServer.exe = bsManagerConfig.Auto
	if s.battleServer.manager == "" {
		s.battleServer.manager = findManager(s.launcherRoot)
	}
	s.summary = Summary{}
	s.setNoteLocked(stepApply, "")
	s.setNoteLocked(stepSummary, "")
	if s.launcherRoot != "" {
		s.probeLauncherLocked()
		s.loadGeneralLocked()
	}
	if s.useEmu {
		s.autoServerArgsLocked()
	}
	s.userGame = true
	if info, ok := agegame.InfoFor(gameID); ok {
		s.setNoteLocked(stepGame, info.Name+" selected.")
	}
	s.saveLocked()
	return s.stateLocked(), nil
}

// SetGameInstall answers the installation picker: a detected folder, a
// Microsoft Store path, or a source: "auto" for the official launcher,
// "steam" or "folder" for Goldberg, "steam_official" for native Steam,
// "msstore" for the official Xbox launcher, and "steam_wine"/
// "steam_crossover" for the official Steam launcher on Linux and macOS.
// Automatic and the manual Steam folder work without a detection; the other
// sources are accepted only when their installation exists.
func (s *Assistant) SetGameInstall(path string) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gameID == "" {
		return State{}, errors.New("choose the game first")
	}
	path = strings.TrimSpace(path)
	switch strings.ToLower(path) {
	case GameSourceAuto:
		s.useAutomaticInstallLocked()
		s.userGameDir = true
		s.saveLocked()
		return s.stateLocked(), nil
	case GameSourceSteam, GameSourceSteamOfficial, GameSourceStore, GameSourceSteamWine, GameSourceSteamCrossOver, GameSourceFolder:
		if err := s.selectGameSourceLocked(strings.ToLower(path)); err != nil {
			return s.stateLocked(), err
		}
		s.userGameDir = true
		s.saveLocked()
		return s.stateLocked(), nil
	}
	for _, install := range s.installs {
		if strings.EqualFold(filepath.Clean(install.Path), filepath.Clean(path)) {
			s.applyInstallLocked(install)
			s.userGameDir = true
			s.saveLocked()
			return s.stateLocked(), nil
		}
	}
	return s.setGameDirLocked(path)
}

// selectGameSourceLocked applies one of the source choices. A detected source
// is accepted only when its installation exists; Automatic and the manual
// Steam folder do not need one.
func (s *Assistant) selectGameSourceLocked(source string) error {
	if s.gameID == "" {
		return errors.New("choose the game first")
	}
	switch source {
	case GameSourceAuto:
		s.useAutomaticInstallLocked()
		return nil
	case GameSourceSteam:
		install, ok := s.detectedSteamInstallLocked()
		if !ok {
			return errors.New("no Steam installation was detected; use the Steam folder source to choose it manually")
		}
		s.applyInstallLocked(install)
		return nil
	case GameSourceSteamOfficial:
		if !steamOfficialAvailable(s.gameID, runtime.GOOS) {
			return errors.New("the official Steam launcher is not available for this game on this platform")
		}
		if _, ok := s.detectedSteamInstallLocked(); !ok {
			return errors.New("no Steam installation was detected; use Automatic or choose the Steam folder manually")
		}
		s.gameSource = GameSourceSteamOfficial
		s.useEmu = false
		s.gameDir = ""
		s.gameDirOK = true
		s.emuDirOK = true
		s.restoreServerArgsLocked()
		s.setNoteLocked(stepGame, "Steam (official): the launcher finds the game; the Goldberg emulator is not used.")
		return nil
	case GameSourceStore:
		if s.target != targetos.Windows {
			return errors.New("the Microsoft Store is only available on Windows")
		}
		install, ok := s.detectedStoreInstallLocked()
		if !ok {
			return errors.New("no Microsoft Store installation was detected")
		}
		s.applyInstallLocked(install)
		return nil
	case GameSourceSteamWine, GameSourceSteamCrossOver:
		if s.target == targetos.Windows {
			return errors.New("Steam with Wine or CrossOver is only available on Linux and macOS")
		}
		if _, ok := s.detectedSteamInstallLocked(); !ok {
			return errors.New("no Steam installation was detected; use Automatic or choose the Steam folder manually")
		}
		s.gameSource = source
		s.useEmu = false
		s.gameDir = ""
		s.gameDirOK = true
		s.emuDirOK = true
		s.restoreServerArgsLocked()
		label := "Steam (Wine)"
		if source == GameSourceSteamCrossOver {
			label = "Steam (CrossOver)"
		}
		s.setNoteLocked(stepGame, label+": the official Steam launcher runs the game; the Goldberg emulator is not used.")
		return nil
	case GameSourceFolder:
		s.gameSource = GameSourceFolder
		s.useEmu = true
		if s.gameDir == "" || game.IsWindowsApps(s.gameDir) {
			s.gameDir = ""
			s.gameDirOK = false
			s.emuDirOK = false
			s.setNoteLocked(stepGame, "Steam folder: choose the Steam installation folder for Goldberg.")
			return nil
		}
		if s.target.RealValidation() {
			s.gameDirOK = game.ValidateFolder(s.gameDir, s.gameID) == nil
		} else {
			s.gameDirOK = filepath.IsAbs(s.gameDir)
		}
		s.emuDirOK = emu.ValidateEmuDir(s.emuDir, s.gameDir, s.target) == nil
		if s.gameDirOK {
			s.autoServerArgsLocked()
		}
		s.setNoteLocked(stepGame, "Steam folder: "+s.gameDir)
		return nil
	default:
		return fmt.Errorf("unknown installation source %q", source)
	}
}

// SetGameDir sets the Steam installation folder, from a typed path or a picked
// folder. A Microsoft Store path becomes the official Store source instead of
// a Goldberg one.
func (s *Assistant) SetGameDir(path string) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.setGameDirLocked(path)
}

func (s *Assistant) setGameDirLocked(path string) (State, error) {
	if s.gameID == "" {
		return State{}, errors.New("choose the game first")
	}
	if game.IsWindowsApps(path) {
		s.gameDir = path
		s.gameDirOK = true
		s.emuDirOK = true
		s.useEmu = false
		s.gameSource = GameSourceStore
		s.restoreServerArgsLocked()
		s.userGameDir = true
		s.setNoteLocked(stepGame, "Microsoft Store install: the official launcher is used; the Goldberg emulator is not.")
		s.saveLocked()
		return s.stateLocked(), nil
	}
	s.useEmu = true
	// Editing the folder under the Steam source keeps that source: the user
	// is correcting the Steam path, not choosing an unrelated folder.
	if s.gameSource != GameSourceSteam {
		s.gameSource = GameSourceFolder
	}
	if s.target.RealValidation() {
		if err := game.ValidateFolder(path, s.gameID); err != nil {
			s.gameDir = path
			s.gameDirOK = false
			s.saveLocked()
			return s.stateLocked(), err
		}
		s.gameDir = path
		s.gameDirOK = true
		if identified, ok := game.Identify(path); ok && identified != s.gameID {
			s.warnLocked(fmt.Sprintf("The folder contains %s, not %s.", identified, s.gameID))
		}
	} else {
		if !filepath.IsAbs(path) {
			return s.stateLocked(), errors.New("the game folder has to be an absolute path")
		}
		s.gameDir = path
		s.gameDirOK = true
	}
	s.emuDirOK = emu.ValidateEmuDir(s.emuDir, s.gameDir, s.target) == nil
	s.autoServerArgsLocked()
	s.userGameDir = true
	s.setNoteLocked(stepGame, "Steam folder: "+path)
	s.saveLocked()
	return s.stateLocked(), nil
}

// SetEmuDir sets the folder outside the game where the emulator is installed.
func (s *Assistant) SetEmuDir(path string) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := emu.ValidateEmuDir(path, s.gameDir, s.target); err != nil {
		s.emuDir = path
		s.emuDirOK = false
		s.saveLocked()
		return s.stateLocked(), err
	}
	s.emuDir = path
	s.emuDirOK = true
	s.userEmuDir = true
	s.setNoteLocked(stepGame, "Emulator folder: "+path)
	s.saveLocked()
	return s.stateLocked(), nil
}

// SetIsolation answers the userData question.
func (s *Assistant) SetIsolation(isolate bool, auto bool, base string) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if isolate && s.target == targetos.Windows && strings.TrimSpace(base) == "" {
		// Choosing isolation without a base is the launcher-derived answer, not
		// a refused click: the page selects it and the launcher fills the rest.
		auto = true
	}
	decision := userdata.Decision{Isolate: isolate, Auto: auto && s.target == targetos.Windows, Base: userdata.NormalizePath(base, s.target)}
	if err := decision.Validate(s.target); err != nil {
		return s.stateLocked(), err
	}
	s.isolation = decision
	s.userIsolation = true
	if decision.Isolate {
		s.setNoteLocked(stepGame, "Isolation on; userData: "+describeIsolation(decision, s.target))
	} else {
		s.setNoteLocked(stepGame, "Isolation off: the game uses the real profile.")
	}
	s.saveLocked()
	return s.stateLocked(), nil
}

func describeIsolation(decision userdata.Decision, target targetos.OS) string {
	if target == targetos.Windows && decision.Auto {
		return "derived from Documents by the launcher"
	}
	return decision.Base
}

// SetUser validates and stores the [user::general] values.
func (s *Assistant) SetUser(values usercfg.Values) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gameID == "" {
		return State{}, errors.New("choose the game first")
	}
	gameTemplates, err := templates.For(s.gameID)
	if err != nil {
		return State{}, err
	}
	s.user = usercfg.Normalize(values)
	s.userIssues = usercfg.Validate(s.user, gameTemplates.Languages)
	s.userAccount = true
	if len(s.userIssues) == 0 {
		s.setNoteLocked(stepUser, "Account values validated.")
	}
	s.saveLocked()
	return s.stateLocked(), nil
}

// SetDLCs stores the DLC selection.
func (s *Assistant) SetDLCs(ids []string, unlockAll bool) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gameID == "" {
		return State{}, errors.New("choose the game first")
	}
	known := make(map[string]bool)
	if entries, err := templates.DLCs(s.gameID); err == nil {
		for _, entry := range entries {
			known[entry.ID] = true
		}
	}
	selection := make(map[string]bool, len(ids))
	for _, id := range ids {
		if known[id] {
			selection[id] = true
		}
	}
	s.dlcs = selection
	s.unlockAll = unlockAll
	s.dlcsSaved = true
	s.userDLCs = true
	s.dlcMode = DLCModeManual
	s.steamFromSteam = false
	s.steamOwned = make(map[string]bool)
	s.steamSynced = time.Time{}
	if unlockAll {
		s.setNoteLocked(stepDLCs, "unlock_all is on: every DLC is reported as owned.")
	} else {
		s.setNoteLocked(stepDLCs, fmt.Sprintf("%d DLC(s) marked as owned.", len(selection)))
	}
	s.saveLocked()
	return s.stateLocked(), nil
}

// SetDLCMode chooses how the DLC page is filled: by hand or from Steam.
func (s *Assistant) SetDLCMode(mode string) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch mode {
	case DLCModeManual, DLCModeSteam:
	default:
		return s.stateLocked(), fmt.Errorf("unknown DLC mode %q", mode)
	}
	s.dlcMode = mode
	s.userDLCs = true
	s.dlcError = ""
	switch {
	case mode == DLCModeSteam && s.steamID != "":
		s.setNoteLocked(stepDLCs, "Signed in to Steam as "+s.steamID+".")
	case mode == DLCModeSteam:
		s.setNoteLocked(stepDLCs, "Sign in with Steam to read the DLCs the account owns.")
	case s.dlcsSaved:
		s.setNoteLocked(stepDLCs, fmt.Sprintf("%d DLC(s) marked by hand.", len(s.dlcs)))
	}
	s.saveLocked()
	return s.stateLocked(), nil
}

// SteamSignIn opens Steam's own sign-in page and fills the selection with the
// DLCs the signed-in account owns. The call blocks while the window is open, so
// it does not hold the state mutex.
func (s *Assistant) SteamSignIn() (State, error) {
	return s.readSteamDLCs()
}

// SteamReadDLCs refreshes the owned DLC list from Steam. The browser window may
// still have the account's Steam session, so a refresh often needs no new login.
func (s *Assistant) SteamReadDLCs() (State, error) {
	return s.readSteamDLCs()
}

func (s *Assistant) readSteamDLCs() (State, error) {
	s.mu.Lock()
	if s.gameID == "" {
		s.mu.Unlock()
		return State{}, errors.New("choose the game first")
	}
	auth := s.SteamAuth
	s.mu.Unlock()
	if auth == nil {
		return State{}, errors.New("the window cannot open Steam's sign-in page")
	}

	ctx, cancel := context.WithTimeout(context.Background(), steam.SignInTimeout)
	defer cancel()
	result, err := auth(ctx)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.dlcMode = DLCModeSteam
	if err != nil {
		s.dlcError = err.Error()
		s.setNoteLocked(stepDLCs, err.Error())
		s.saveLocked()
		return s.stateLocked(), err
	}
	entries, err := templates.DLCs(s.gameID)
	if err != nil {
		s.dlcError = err.Error()
		s.setNoteLocked(stepDLCs, err.Error())
		s.saveLocked()
		return s.stateLocked(), err
	}
	selection := ownedSelection(entries, result.OwnedApps)
	s.steamID = result.SteamID
	s.steamAuthed = true
	s.steamOwned = cloneSelection(selection)
	s.steamSynced = time.Now()
	s.steamFromSteam = true
	s.dlcs = cloneSelection(selection)
	s.unlockAll = false
	s.dlcsSaved = true
	s.userDLCs = true
	s.dlcError = ""
	s.setNoteLocked(stepDLCs, fmt.Sprintf("%d of %d DLC(s) owned by the Steam account.", len(selection), len(entries)))
	s.saveLocked()
	return s.stateLocked(), nil
}

// SteamSignOut forgets the Steam account the DLC page used. The selection a
// user made by hand stays; a selection that came from Steam is cleared so the
// step cannot look complete without the account that produced it.
func (s *Assistant) SteamSignOut() (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	wasFromSteam := s.steamFromSteam
	if s.steamID != "" || wasFromSteam {
		s.setNoteLocked(stepDLCs, "Signed out of Steam.")
	}
	s.steamID = ""
	s.steamAuthed = false
	s.steamOwned = make(map[string]bool)
	s.steamSynced = time.Time{}
	s.steamFromSteam = false
	s.dlcError = ""
	if wasFromSteam {
		s.dlcs = make(map[string]bool)
		s.dlcsSaved = false
	}
	s.dlcMode = DLCModeSteam
	s.saveLocked()
	return s.stateLocked(), nil
}

// ownedSelection keeps the template entries whose app id the Steam account
// owns. A DLC does not have to be installed for the account to own it.
func ownedSelection(entries []templates.DLC, owned map[string]bool) map[string]bool {
	selection := make(map[string]bool, len(entries))
	for _, entry := range entries {
		if owned[entry.ID] {
			selection[entry.ID] = true
		}
	}
	return selection
}

func cloneSelection(selection map[string]bool) map[string]bool {
	cloned := make(map[string]bool, len(selection))
	maps.Copy(cloned, selection)
	return cloned
}

// SetOptionalDLLs stores the optional DLLs the user ticked.
func (s *Assistant) SetOptionalDLLs(names []string) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	available := make(map[string]bool)
	for _, dll := range emu.AvailableDLLs(s.gameID) {
		if !dll.Required {
			available[dll.Name] = true
		}
	}
	selection := make(map[string]bool, len(names))
	for _, name := range names {
		if available[name] {
			selection[name] = true
		}
	}
	s.optionalDLLs = selection
	s.saveLocked()
	return s.stateLocked(), nil
}

// LauncherCandidates lists the folders that may hold an ageServer launcher.
func (s *Assistant) LauncherCandidates() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var existing []string
	for _, candidate := range launchercfg.Installations(s.launcherRoot) {
		if stat, err := os.Stat(candidate); err == nil && stat.IsDir() {
			existing = append(existing, candidate)
		}
	}
	return existing
}

// SetLauncher sets the launcher installation whose configuration is edited.
func (s *Assistant) SetLauncher(root string) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gameID == "" {
		return State{}, errors.New("choose the game first")
	}
	layout, err := launchercfg.FoundInstallation(root, s.gameID)
	if err != nil {
		return s.stateLocked(), err
	}
	s.launcherRoot = filepath.Clean(root)
	s.launcherLayout = layout
	s.launcherVersion, _ = launchercfg.VersionOf(filepath.Join(s.launcherRoot, launchercfg.LauncherExe))
	s.launcherCaps = launchercfg.CapabilitiesFor(s.launcherVersion)
	// Hosts and certificate overrides follow the certificate mode; the
	// signing-key argument stays a deliberate choice, never a default.
	s.args = launchercfg.Args{}
	for _, note := range launchercfg.NotesFor(filepath.Join(s.launcherRoot, launchercfg.LauncherExe), s.launcherVersion) {
		s.warnLocked(note)
	}
	if s.battleServer.manager == "" {
		s.battleServer.manager = findManager(s.launcherRoot)
	}
	s.loadGeneralLocked()
	s.setNoteLocked(stepLauncher, launcherNote(layout))
	s.saveLocked()
	return s.stateLocked(), nil
}

// loadGeneralLocked reads both documents of the selected launcher. A failure
// is a warning, not a failure: the launcher may be installed but its files
// may not be there yet, and the wizard can still write new ones.
func (s *Assistant) loadGeneralLocked() {
	s.generalLoaded = false
	if s.launcherRoot == "" || s.gameID == "" {
		return
	}
	configuration, general, err := launchercfg.ReadGeneral(s.launcherRoot, s.gameID)
	if err != nil {
		s.warnLocked("The general configuration could not be read: " + err.Error())
		return
	}
	s.general = general
	s.generalBefore = configuration
	s.generalLoaded = true
	if s.useEmu {
		s.autoServerArgsLocked()
	} else {
		s.applyCertificateModeLocked()
	}
	s.seedBattleServerLocked()
	if s.launcherLayout.GameConfig != "" {
		s.setNoteLocked(stepLauncher, launcherNote(s.launcherLayout))
	}
	s.setNoteLocked(stepBehavior, serverNote(general))
	if launchercfg.BlockingGeneral(general.Issues) == nil {
		s.setNoteLocked(stepBehavior, serverNote(general)+" "+connectionNote(general))
	}
}

// autoServerArgsLocked writes the server arguments the emulator configuration
// needs. With the official launcher the server arguments are left exactly as
// the document has them.
func (s *Assistant) autoServerArgsLocked() {
	if !s.useEmu || !s.generalLoaded {
		return
	}
	s.general.ServerArgs = []string{"-e", "{Game}", "--id", "{Id}"}
	if s.certificateMode == "" {
		s.certificateMode = CertificateModeEmulator
	}
	s.applyCertificateModeLocked()
}

// applyCertificateModeLocked keeps the host and certificate values in step
// with the mode the page selected. The emulator carries both through its own
// DLL and arguments; a system mode hands them back to the launcher, and the
// emulator's hosts-and-certificate DLL is then unnecessary.
func (s *Assistant) applyCertificateModeLocked() {
	if !s.generalLoaded {
		return
	}
	mode := s.certificateModeLocked()
	switch {
	case mode == CertificateModeEmulator:
		s.args.OverrideHostsCerts = true
		s.general.CanAddHost = false
		s.general.CanTrustInPc = launcher.ModeFalse
	case systemCertificateMode(mode):
		s.args.OverrideHostsCerts = false
		s.general.CanAddHost = mode != launcher.ModeFalse
		s.general.CanTrustInPc = mode
	default:
		return
	}
	s.general.ClientArgs = launchercfg.CertificateArgs(s.general.ClientArgs, mode == CertificateModeEmulator)
	s.general.Issues = launchercfg.GeneralIssues(s.general, s.gameID)
}

// restoreServerArgsLocked puts back the arguments the document had when the
// official launcher is selected: that mode leaves them as found.
func (s *Assistant) restoreServerArgsLocked() {
	if !s.generalLoaded {
		return
	}
	s.args.OverrideHostsCerts = false
	s.general.ServerArgs = append([]string(nil), s.generalBefore.Server.Executable.Args...)
	s.general.CanAddHost = s.generalBefore.Config.CanAddHost
	s.general.CanTrustInPc = s.generalBefore.Config.Certificate.CanTrustInPc
	// The document may have been written for Goldberg. The official mode has
	// its own default (system automatic), so seed the values the page shows
	// instead of leaving the emulator's disabled hosts/certificates behind.
	s.applyCertificateModeLocked()
}

func serverNote(general launchercfg.General) string {
	switch general.Start {
	case launcher.ModeFalse:
		if general.Host != "" {
			return "Connect to the server at " + general.Host + "."
		}
		return "Connect to a server the launch has to find."
	case launcher.ModeTrue:
		return "Start this launch's own server."
	default:
		return "Start a server only when the LAN is empty."
	}
}

// SetGeneral stores the values the launch behavior step edited.
func (s *Assistant) SetGeneral(general launchercfg.General) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.generalLoaded {
		return s.stateLocked(), errors.New("the launcher's configuration has not been read")
	}
	// The paths belong to the documents the run read, not to the form: a page
	// that only changed a value cannot rename the file it is writing.
	general.Path = s.general.Path
	general.GamePath = s.general.GamePath
	general.Exists = s.general.Exists
	general.GameExists = s.general.GameExists
	general.Issues = launchercfg.GeneralIssues(general, s.gameID)
	s.general = general
	if s.useEmu {
		s.applyCertificateModeLocked()
		general = s.general
	}
	s.userGeneral = true
	if launchercfg.BlockingGeneral(general.Issues) == nil {
		s.setNoteLocked(stepBehavior, serverNote(general)+" "+connectionNote(general))
	}
	s.saveLocked()
	return s.stateLocked(), nil
}

// SetCertificateMode chooses whether Goldberg or the launcher handles the
// server certificate and hosts. With the emulator this is the only switch that
// changes the launcher's host and certificate settings and arguments.
func (s *Assistant) SetCertificateMode(mode string) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.generalLoaded {
		return s.stateLocked(), errors.New("the launcher's configuration has not been read")
	}
	mode = strings.TrimSpace(mode)
	switch {
	case mode == CertificateModeEmulator:
		if !s.useEmu {
			return s.stateLocked(), errors.New("the emulator is not used with an official launcher")
		}
		s.certificateMode = mode
	case systemCertificateMode(mode):
		if s.useEmu {
			s.certificateMode = mode
		} else {
			s.officialCertificateMode = mode
		}
	default:
		return s.stateLocked(), fmt.Errorf("unknown certificate mode %q", mode)
	}
	s.applyCertificateModeLocked()
	s.userGeneral = true
	if launchercfg.BlockingGeneral(s.general.Issues) == nil {
		s.setNoteLocked(stepBehavior, serverNote(s.general)+" "+connectionNote(s.general))
	}
	s.saveLocked()
	return s.stateLocked(), nil
}

func connectionNote(general launchercfg.General) string {
	var granted []string
	if general.CanAddHost {
		granted = append(granted, "hosts")
	}
	if general.CanTrustInPc != launcher.ModeFalse {
		granted = append(granted, "the PC certificate")
	}
	if general.CanTrustInGame {
		granted = append(granted, "the game certificate")
	}
	if len(granted) == 0 {
		return "No change to the machine is allowed."
	}
	return "Allowed: " + strings.Join(granted, ", ") + "."
}

func launcherNote(layout launchercfg.Layout) string {
	// The rail is 240 px wide and wraps its note: a full path there is
	// broken in the middle of a word. The card under the page keeps the full
	// path, which is where a person reads it.
	name := filepath.Base(layout.GameConfig)
	if layout.Existed {
		return "Editing " + name
	}
	return "Creating " + name + " from the template"
}

// SetLauncherArgs confirms the optional launcher arguments. The signing-key
// argument is not part of the assistant anymore: it needs a newer launcher and
// adds nothing the emulator needs.
func (s *Assistant) SetLauncherArgs(overrideHostsCerts bool, _ bool) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.useEmu {
		overrideHostsCerts = s.certificateMode == CertificateModeEmulator
	}
	s.args = launchercfg.Args{OverrideHostsCerts: overrideHostsCerts}
	s.saveLocked()
	return s.stateLocked(), nil
}

// SetBattleServer stores the optional battle-server-manager answer: whether
// the launcher should run it and where it is installed, plus the game's
// BattleServer.exe that it should start.
func (s *Assistant) SetBattleServer(enabled bool, managerDir string, exe string) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gameID == "" {
		return State{}, errors.New("choose the game first")
	}
	wasEnabled := s.battleServer.enabled
	s.userBattle = true
	s.battleServer.enabled = enabled
	s.battleServer.manager = cleanPath(managerDir)
	s.battleServer.exe = cleanPath(exe)
	if enabled {
		if s.battleServer.manager == "" {
			s.battleServer.manager = findManager(s.launcherRoot)
		}
		s.seedBattleServerLocked()
		if s.battleServerReadyLocked() {
			s.setNoteLocked(stepBehavior, "battle-server-manager configured.")
		} else {
			s.setNoteLocked(stepBehavior, "battle-server-manager not ready.")
		}
	} else {
		if wasEnabled {
			s.revertBattleServerSeedLocked()
		}
		s.setNoteLocked(stepBehavior, "Skipped: the battle-server-manager is not configured.")
	}
	s.saveLocked()
	return s.stateLocked(), nil
}

// seedBattleServerLocked makes the launcher run the manager. The Server page
// paints the same General, so the value is there to read before Apply.
func (s *Assistant) seedBattleServerLocked() {
	if !s.battleServer.enabled || !s.generalLoaded {
		return
	}
	if bsmcfg.ValidateManager(s.battleServer.manager) != nil {
		return
	}
	s.general.ManagerRun = launcher.ModeTrue
	s.general.ManagerExecutable = bsmcfg.ManagerExe(s.battleServer.manager)
	if len(s.general.ManagerArgs) == 0 {
		s.general.ManagerArgs = []string{"-e", "{Game}", "-r"}
	}
	s.general.Issues = launchercfg.GeneralIssues(s.general, s.gameID)
}

// revertBattleServerSeedLocked puts back the manager values the document had
// when the optional step is turned off again.
func (s *Assistant) revertBattleServerSeedLocked() {
	if !s.generalLoaded {
		return
	}
	manager := s.generalBefore.Server.BattleServerManager
	s.general.ManagerRun = manager.Run
	s.general.ManagerExecutable = manager.Executable.Path
	s.general.ManagerArgs = append([]string(nil), manager.Executable.Args...)
	s.general.Issues = launchercfg.GeneralIssues(s.general, s.gameID)
}

func (s *Assistant) battleServerReadyLocked() bool {
	return s.battleServer.enabled &&
		bsmcfg.ValidateManager(s.battleServer.manager) == nil &&
		bsmcfg.ValidateExecutable(s.battleServer.exe) == nil
}

func (s *Assistant) battleServerStateLocked() BattleServerState {
	state := BattleServerState{
		Enabled:    s.battleServer.enabled,
		ManagerDir: s.battleServer.manager,
		Exe:        s.battleServer.exe,
		ExeValid:   bsmcfg.ValidateExecutable(s.battleServer.exe) == nil,
		Candidates: bsmcfg.ExecutableCandidates(s.gameID),
	}
	if s.battleServer.manager != "" {
		state.ManagerExe = bsmcfg.ManagerExe(s.battleServer.manager)
		state.ManagerValid = bsmcfg.ValidateManager(s.battleServer.manager) == nil
		if s.gameID != "" {
			state.ConfigPath = bsmcfg.ConfigPath(s.battleServer.manager, s.gameID)
		}
	}
	if s.battleServer.enabled {
		if err := bsmcfg.ValidateManager(s.battleServer.manager); err != nil {
			state.Issue = err.Error()
		} else if err := bsmcfg.ValidateExecutable(s.battleServer.exe); err != nil {
			state.Issue = err.Error()
		}
	}
	return state
}

// editorsLocked locates the full editors the release keeps in the archive:
// the launcher's editor in its folder, the server's in a sibling server folder
// (./server, ../server or ../../server), and the manager's inside its own
// installation.
func (s *Assistant) editorsLocked() EditorsState {
	var editors EditorsState
	if s.launcherRoot != "" {
		editors.Launcher = editorIn(s.launcherRoot, "config")
	}
	roots := launchercfg.SiblingFolders("server")
	if s.launcherRoot != "" {
		roots = append(roots,
			filepath.Join(s.launcherRoot, "server"),
			filepath.Join(filepath.Dir(s.launcherRoot), "server"),
		)
	}
	for _, root := range roots {
		if editors.Server = editorIn(root, "config"); editors.Server != "" {
			break
		}
	}
	if s.battleServer.manager != "" {
		editors.Manager = editorIn(s.battleServer.manager, "battle-server-config")
	}
	return editors
}

// siblingManager is the manager the full archive keeps beside the assistant.
func siblingManager() string {
	for _, dir := range launchercfg.SiblingFolders("battle-server-manager") {
		if bsmcfg.ValidateManager(dir) == nil {
			return filepath.Clean(dir)
		}
	}
	return ""
}

// findManager is the manager the full archive keeps beside the assistant,
// then the folders the launcher itself looks in.
func findManager(launcherRoot string) string {
	if dir := siblingManager(); dir != "" {
		return dir
	}
	return bsmcfg.Find(launcherRoot)
}

// editorIn is the executable of an editor shipped in a folder, if it is there.
func editorIn(dir string, name string) string {
	if dir == "" {
		return ""
	}
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join(dir, name)
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return ""
	}
	return path
}

// cleanPath normalizes a typed path; an empty value stays empty instead of
// becoming ".".
func cleanPath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	return filepath.Clean(path)
}

// RefreshVC re-reads the redistributable's state.
func (s *Assistant) RefreshVC() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refreshVCLocked()
	s.saveLocked()
	return s.stateLocked()
}

// PostponeVC records that the user continues without the runtime.
func (s *Assistant) PostponeVC(postpone bool) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.vcPostponed = postpone
	if postpone {
		s.warnLocked("Continuing without the Visual C++ Redistributable: the DLLs may fail to load.")
		s.setNoteLocked(stepRequirements, "Runtime postponed; the DLLs may fail to load.")
	}
	s.saveLocked()
	return s.stateLocked(), nil
}

// Prepare downloads and verifies both artifacts, one after the other. A
// failure in one does not stop the other: each card shows its own result, and
// the caller gets the partial state together with the combined error. The
// automatic run does not start while Windows Defender is active and does not
// exclude the archive folder; the manual buttons bypass this guard.
func (s *Assistant) Prepare(force bool) (State, error) {
	if err := s.verifyDefenderExclusion(); err != nil {
		s.failStep(stepRequirements, err)
		return s.State(), err
	}
	var failures []string
	if _, err := s.PrepareFullRelease(force); err != nil {
		failures = append(failures, "full release: "+err.Error())
	}
	if _, err := s.PrepareEmulator(force); err != nil {
		failures = append(failures, "emulator: "+err.Error())
	}
	state := s.State()
	if len(failures) > 0 {
		return state, errors.New(strings.Join(failures, "; "))
	}
	return state, nil
}

// PrepareFullRelease downloads, verifies and extracts the signed full release.
// It is the release card's own substep: it never touches the emulator.
func (s *Assistant) PrepareFullRelease(force bool) (State, error) {
	s.mu.Lock()
	cacheRoot := s.cacheRoot
	s.mu.Unlock()

	fetcher := downloads.NewFetcher(cacheRoot)
	fetcher.Progress = s.progressFunc()
	s.emit("prepare-progress", map[string]any{"phase": downloads.PhaseRelease, "percent": 0})
	full, err := fetcher.FullRelease(context.Background(), force)
	if err != nil {
		s.emit("prepare-error", map[string]any{"message": "Full release: " + err.Error()})
		s.failStep(stepRequirements, err)
		return s.State(), err
	}

	s.mu.Lock()
	s.fullRelease = &full
	s.logLocked()
	if s.log != nil {
		s.log.Infof("full release %s verified (zip %s)", full.Version, full.ZipPath)
	}
	for _, warning := range full.Warnings {
		s.warnLocked(warning)
	}
	s.noteRequirementsLocked()
	s.saveLocked()
	state := s.stateLocked()
	s.mu.Unlock()
	s.emit("prepare-done", map[string]any{"version": full.Version})
	return state, nil
}

// PrepareEmulator downloads, verifies and extracts the Goldberg emulator. It is
// the emulator card's own substep: it never touches the full release.
func (s *Assistant) PrepareEmulator(force bool) (State, error) {
	s.mu.Lock()
	cacheRoot := s.cacheRoot
	s.mu.Unlock()

	fetcher := downloads.NewFetcher(cacheRoot)
	fetcher.Progress = s.progressFunc()
	s.emit("prepare-progress", map[string]any{"phase": downloads.PhaseEmulator, "percent": 0})
	emulator, err := fetcher.Emulator(context.Background(), force)
	if err != nil {
		s.emit("prepare-error", map[string]any{"message": "Emulator: " + err.Error()})
		s.failStep(stepRequirements, err)
		return s.State(), err
	}

	s.mu.Lock()
	s.emulator = &emulator
	s.logLocked()
	if s.log != nil {
		s.log.Infof("emulator %s verified (sha256 %s)", emulator.Tag, emulator.SHA256)
	}
	for _, warning := range emulator.Warnings {
		s.warnLocked(warning)
	}
	s.noteRequirementsLocked()
	s.saveLocked()
	state := s.stateLocked()
	s.mu.Unlock()
	s.emit("prepare-done", map[string]any{"tag": emulator.Tag})
	return state, nil
}

// progressFunc narrates one artifact's byte progress to the page.
func (s *Assistant) progressFunc() downloads.ProgressFunc {
	return func(phase string, done int64, total int64) {
		percent := -1
		if total > 0 {
			percent = int(done * 100 / total)
		}
		s.emit("prepare-progress", map[string]any{"phase": phase, "done": done, "total": total, "percent": percent})
	}
}

// noteRequirementsLocked says on the rail what the two substeps have ready.
func (s *Assistant) noteRequirementsLocked() {
	switch {
	case s.fullRelease != nil && s.emulator != nil:
		s.setNoteLocked(stepRequirements, fmt.Sprintf("Release %s and emulator %s are ready.", s.fullRelease.Version, s.emulator.Tag))
	case s.fullRelease != nil:
		s.setNoteLocked(stepRequirements, "Release "+s.fullRelease.Version+" is ready; the emulator is still missing.")
	case s.emulator != nil:
		s.setNoteLocked(stepRequirements, "Emulator "+s.emulator.Tag+" is ready; the release is still missing.")
	}
}

// failStep records a failure on the rail and in the log.
func (s *Assistant) failStep(step string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.logLocked()
	if s.log != nil {
		s.log.Errorf("%s: %v", step, err)
	}
	s.setNoteLocked(step, err.Error())
	s.warnLocked(err.Error())
}

// DownloadVC saves the redistributable installer next to the other downloads.
func (s *Assistant) DownloadVC() (State, error) {
	s.mu.Lock()
	cacheRoot := s.cacheRoot
	s.mu.Unlock()
	target := filepath.Join(cacheRoot, "downloads", vcredist.InstallerName)
	client := downloads.NewClient()
	if err := client.Download(context.Background(), vcredist.DownloadURL, target, func(done int64, total int64) {
		percent := -1
		if total > 0 {
			percent = int(done * 100 / total)
		}
		s.emit("vc-progress", map[string]any{"done": done, "total": total, "percent": percent})
	}); err != nil {
		s.failStep(stepRequirements, err)
		return State{}, err
	}
	if err := vcredist.ValidateInstaller(target); err != nil {
		_ = os.Remove(target)
		s.mu.Lock()
		s.vcInstaller = ""
		s.mu.Unlock()
		s.failStep(stepRequirements, err)
		return State{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.vcInstaller = target
	s.logLocked()
	if s.log != nil {
		s.log.Infof("redistributable saved to %s", target)
	}
	if s.fullRelease == nil || s.emulator == nil {
		s.setNoteLocked(stepRequirements, "Redistributable saved to "+target)
	}
	s.saveLocked()
	return s.stateLocked(), nil
}

// InstallVC runs the downloaded installer, which asks Windows for elevation.
func (s *Assistant) InstallVC() (State, error) {
	s.mu.Lock()
	installer := s.vcInstaller
	s.mu.Unlock()
	if installer == "" {
		return State{}, errors.New("download the redistributable first")
	}
	if err := vcredist.RunInstaller(installer); err != nil {
		s.failStep(stepRequirements, err)
		return State{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refreshVCLocked()
	s.saveLocked()
	return s.stateLocked(), nil
}

// Apply writes the emulator and the launcher configuration.
func (s *Assistant) Apply() (State, error) {
	s.mu.Lock()
	if err := s.applyPreconditionLocked(); err != nil {
		s.mu.Unlock()
		return State{}, err
	}
	certificateMode := s.certificateModeLocked()
	var plan emu.Plan
	if s.useEmu {
		plan = emu.Plan{
			Target:             s.target,
			GameID:             s.gameID,
			GameDir:            s.gameDir,
			EmuDir:             s.emuDir,
			EmuSourceDir:       s.emulator.SourceDir,
			FullReleaseDir:     s.fullRelease.Dir,
			OptionalDLLs:       s.optionalDLLs,
			User:               s.user,
			DLCs:               s.dlcs,
			UnlockAll:          s.unlockAll,
			SystemCertificates: certificateMode != CertificateModeEmulator,
		}
	}
	options := launchercfg.ApplyOptions{
		Root:           s.launcherRoot,
		GameID:         s.gameID,
		Target:         s.target,
		GameDir:        s.gameDir,
		NeedClientPath: false,
		Isolation:      launchercfg.Isolation{},
		Args:           s.args,
	}
	useEmu := s.useEmu
	gameSource := s.gameSource
	if useEmu {
		options.LoaderExe = emu.LoaderExe(s.emuDir, s.target)
	} else {
		options.Official = true
		options.ClientExecutable = officialClientExecutable(gameSource)
	}
	if info, ok := agegame.InfoFor(s.gameID); ok {
		options.NeedClientPath = useEmu && info.HasCertificateStore
	}
	profiles, metadata := s.isolation.Modes(s.gameID)
	if !useEmu {
		// 'required' resolves to true with an official launcher. Shared userData
		// has to say false explicitly, or the official launcher would isolate it.
		if s.isolation.Isolate {
			profiles, metadata = "true", "true"
		} else {
			profiles, metadata = "false", "false"
		}
	}
	options.Isolation = launchercfg.Isolation{
		Path:     s.isolation.LauncherValue(s.target),
		Profiles: profiles,
		Metadata: metadata,
	}
	launcherConfigured := s.launcherRoot != "" && s.launcherLayout.GameConfig != ""
	generalConfigured := launcherConfigured && s.generalLoaded
	generalValues := s.general
	if generalValues.ManagerRun == launcher.ModeFalse {
		// A manager that does not run keeps no executable or arguments: the
		// launcher warns about them, and they are unused either way.
		generalValues.ManagerExecutable = ""
		generalValues.ManagerArgs = nil
	}
	generalBefore := s.generalBefore
	args := s.args
	// The signing-key argument is no longer part of the assistant; the host
	// and certificate overrides are the only launcher arguments it writes.
	args.SigKey = false
	if useEmu {
		// The overrides belong to the emulator's own certificate and hosts
		// handling; a system mode leaves them to the launcher.
		args.OverrideHostsCerts = certificateMode == CertificateModeEmulator
	}
	battleServer := s.battleServer
	s.logLocked()
	log := s.log
	s.mu.Unlock()

	if log != nil {
		log.Infof("applying to %s", plan.EmuDir)
	}
	summary := Summary{}
	var emuResult emu.Result
	var err error
	if useEmu {
		emuResult, err = emu.Apply(plan)
		if err != nil {
			s.failStep(stepApply, err)
			return State{}, err
		}
		summary.Emu = emuResult
		summary.Warnings = append(summary.Warnings, emuResult.Warnings...)
	}
	// The vs22 emulator imports XINPUT1_4.dll, which Windows 7 does not have.
	// Windows resolves it from the game executable's folder, where the loader
	// injects steamclient64.dll, so that is where the forwarder from the full
	// release goes.
	if useEmu {
		if path, err := xinput.Install(plan.FullReleaseDir, plan.GameDir, plan.Target); err != nil {
			summary.Warnings = append(summary.Warnings, err.Error())
		} else if path != "" {
			summary.Emu.Files = append(summary.Emu.Files, path)
		}
	}
	if battleServer.enabled {
		battleServerResult, err := bsmcfg.Apply(bsmcfg.ApplyOptions{
			ManagerDir: battleServer.manager,
			GameID:     s.gameID,
			Exe:        battleServer.exe,
		})
		if err != nil {
			s.failStep(stepApply, err)
			return State{}, err
		}
		summary.BattleServer = battleServerResult
	}
	if launcherConfigured {
		if useEmu {
			options.Args = confirmedArgs(args, emuResult.DLLs)
		}
		launcherResult, err := launchercfg.Apply(options)
		if err != nil {
			s.failStep(stepApply, err)
			return State{}, err
		}
		summary.Launcher = launcherResult
		validation, err := launchercfg.Validate(launcherResult.Path, s.gameID, s.target.ValidationGOOS())
		if err != nil {
			s.failStep(stepApply, err)
			return State{}, err
		}
		summary.Validation = launchercfg.QuietEmulatorArgs(validation, generalValues)
	}
	if generalConfigured {
		issues := launchercfg.GeneralIssues(generalValues, s.gameID)
		if err := launchercfg.BlockingGeneral(issues); err != nil {
			s.failStep(stepApply, err)
			return State{}, err
		}
		generalResult, err := launchercfg.ApplyGeneral(s.launcherRoot, s.gameID, generalBefore, generalValues.Configuration())
		if err != nil {
			s.failStep(stepApply, err)
			return State{}, err
		}
		summary.General = generalResult
		summary.Validation = append(summary.Validation, issues...)
	} else if launcherConfigured {
		summary.Warnings = append(summary.Warnings, "The launcher's general configuration was not edited: its document could not be read.")
	}
	if battleServer.enabled && !generalConfigured {
		summary.Warnings = append(summary.Warnings, "The battle-server-manager document was written, but the launcher's general configuration could not be read: set Server.BattleServerManager in the launcher yourself.")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	summary.Applied = true
	summary.Decisions = s.decisionsLocked(useEmu)
	if log != nil {
		summary.LogPath = log.Path()
	}
	s.summary = summary
	for _, warning := range summary.Warnings {
		s.warnLocked(warning)
	}
	filesWritten := len(summary.Emu.Files)
	if summary.Launcher.Path != "" {
		filesWritten++
	}
	if summary.General.MainPath != "" {
		filesWritten++
	}
	if summary.General.GamePath != "" {
		filesWritten++
	}
	if summary.BattleServer.Path != "" {
		filesWritten++
	}
	s.setNoteLocked(stepApply, fmt.Sprintf("%d file(s) written.", filesWritten))
	s.setNoteLocked(stepSummary, "Configuration complete.")
	if log != nil {
		for _, path := range summary.Emu.Files {
			log.Infof("wrote %s", path)
		}
		for _, backup := range summary.Emu.Backups {
			log.Infof("backup %s", backup)
		}
		if summary.Launcher.Path != "" {
			log.Infof("edited %s (backup %s)", summary.Launcher.Path, summary.Launcher.Backup)
		}
	}
	s.saveLocked()
	s.emit("apply-done", map[string]any{"files": len(emuResult.Files)})
	return s.stateLocked(), nil
}

// confirmedArgs only asks for an argument whose DLL is actually installed.
func confirmedArgs(args launchercfg.Args, dlls []string) launchercfg.Args {
	has := func(name string) bool {
		return slices.Contains(dlls, name)
	}
	return launchercfg.Args{
		OverrideHostsCerts: args.OverrideHostsCerts && has(emu.DLLAgeFakeHostsCerts),
		SigKey:             args.SigKey && has(emu.DLLAgeFakeSignKey),
	}
}

// applyPreconditionLocked tells the user exactly what is still missing.
func (s *Assistant) applyPreconditionLocked() error {
	var missing []string
	if s.gameID == "" {
		missing = append(missing, "the game")
	}
	if s.useEmu && (s.fullRelease == nil || s.emulator == nil) {
		missing = append(missing, "the downloads (release and emulator)")
	}
	if !s.gameDirOK {
		missing = append(missing, "a valid game folder")
	}
	if s.useEmu && !s.emuDirOK {
		missing = append(missing, "a valid emulator folder")
	}
	if err := s.isolation.Validate(s.target); err != nil {
		missing = append(missing, err.Error())
	}
	if s.useEmu && !s.vcReadyLocked() {
		missing = append(missing, "the Visual C++ Redistributable (install it or choose to continue without it)")
	}
	if s.launcherRoot == "" || s.launcherLayout.GameConfig == "" {
		missing = append(missing, "the ageServer launcher (the full archive's launcher folder)")
	}
	if s.generalLoaded {
		if err := launchercfg.BlockingGeneral(s.general.Issues); err != nil {
			missing = append(missing, err.Error())
		}
	}
	if s.battleServer.enabled {
		if err := bsmcfg.ValidateManager(s.battleServer.manager); err != nil {
			missing = append(missing, err.Error())
		}
		if err := bsmcfg.ValidateExecutable(s.battleServer.exe); err != nil {
			missing = append(missing, err.Error())
		}
	}
	languages := []string(nil)
	if gameTemplates, err := templates.For(s.gameID); err == nil {
		languages = gameTemplates.Languages
	}
	if s.useEmu {
		for _, issue := range usercfg.Validate(s.user, languages) {
			if issue.Field == "accountName" {
				missing = append(missing, "the account name")
			}
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("still missing: %s", strings.Join(missing, ", "))
	}
	return nil
}

// LogPath is the operation log of this run.
func (s *Assistant) LogPath() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.log == nil {
		s.logLocked()
	}
	if s.log == nil {
		return ""
	}
	return s.log.Path()
}

// Close releases the log. It is called when the window closes.
func (s *Assistant) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.log != nil {
		_ = s.log.Close()
		s.log = nil
	}
}

// SetStartLauncher records the summary's answer: whether Finish should open
// the launcher.
func (s *Assistant) SetStartLauncher(start bool) State {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.startLauncher = start
	s.saveLocked()
	return s.stateLocked()
}

// StartLauncher opens the configured ageServer launcher. It is the summary's
// option, so the window closes right after it returns.
func (s *Assistant) StartLauncher() error {
	s.mu.Lock()
	root := s.launcherRoot
	s.mu.Unlock()
	if root == "" || !launchercfg.IsInstallation(root) {
		return errors.New("the ageServer launcher was not found")
	}
	result := commonExecutor.Options{
		File: filepath.Join(root, launchercfg.LauncherExe),
	}.Exec()
	if result.Err != nil {
		return fmt.Errorf("start the launcher: %w", result.Err)
	}
	return nil
}
