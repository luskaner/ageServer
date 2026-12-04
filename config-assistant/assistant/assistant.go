package assistant

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	agegame "github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/launcher-common/launcher"

	"github.com/luskaner/ageServer/config-assistant/downloads"
	"github.com/luskaner/ageServer/config-assistant/emu"
	"github.com/luskaner/ageServer/config-assistant/game"
	"github.com/luskaner/ageServer/config-assistant/launchercfg"
	"github.com/luskaner/ageServer/config-assistant/logging"
	"github.com/luskaner/ageServer/config-assistant/targetos"
	"github.com/luskaner/ageServer/config-assistant/templates"
	"github.com/luskaner/ageServer/config-assistant/usercfg"
	"github.com/luskaner/ageServer/config-assistant/userdata"
	"github.com/luskaner/ageServer/config-assistant/vcredist"
	"github.com/luskaner/ageServer/config-assistant/xinput"
)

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

// LauncherState is the ageServer launcher step.
type LauncherState struct {
	Root     string `json:"root"`
	Config   string `json:"config"`
	Version  string `json:"version"`
	Detected bool   `json:"detected"`
	Skipped  bool   `json:"skipped"`
	// OverrideHostsCerts and SigKey are the arguments that will be written.
	OverrideHostsCerts bool `json:"overrideHostsCerts"`
	SigKey             bool `json:"sigKey"`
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
	Applied    bool                       `json:"applied"`
	Emu        emu.Result                 `json:"emu"`
	Launcher   launchercfg.Result         `json:"launcher"`
	Validation []launcher.ValidationError `json:"validation"`
	Warnings   []string                   `json:"warnings"`
	LogPath    string                     `json:"logPath"`
}

// State is everything the window paints.
type State struct {
	Version      string `json:"version"`
	HostOS       string `json:"hostOs"`
	TargetOS     string `json:"targetOs"`
	TargetName   string `json:"targetName"`
	TargetIsHost bool   `json:"targetIsHost"`
	Steps        []Step `json:"steps"`

	Games    []CatalogGame `json:"games"`
	GameID   string        `json:"gameId"`
	GameName string        `json:"gameName"`
	GameExe  string        `json:"gameExe"`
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
	DLLs         []emu.DLL         `json:"dlls"`
	OptionalDLLs []string          `json:"optionalDlls"`

	Launcher     LauncherState `json:"launcher"`
	Requirements Requirements  `json:"requirements"`

	CacheRoot string   `json:"cacheRoot"`
	LogPath   string   `json:"logPath"`
	Summary   Summary  `json:"summary"`
	Warnings  []string `json:"warnings"`
}

// Assistant owns the wizard's state and performs every step.
//
// It is the companion's logic, not a window: the application paints State and
// forwards the calls, and Emit is how a download or the apply is narrated.
type Assistant struct {
	// Emit narrates a step to whoever is listening: the application turns it
	// into one of its events. It is nil when nobody is listening.
	Emit     func(name string, payload any)
	mu       sync.Mutex
	version  string
	settings Settings
	log      *logging.Logger

	started      bool
	target       targetos.OS
	gameID       string
	gameDir      string
	gameDirOK    bool
	emuDir       string
	emuDirOK     bool
	isolation    userdata.Decision
	user         usercfg.Values
	userIssues   []usercfg.Issue
	dlcs         map[string]bool
	dlcsSaved    bool
	unlockAll    bool
	optionalDLLs map[string]bool

	launcherRoot    string
	launcherLayout  launchercfg.Layout
	launcherVersion launchercfg.Version
	launcherCaps    launchercfg.Capabilities
	launcherSkipped bool
	args            launchercfg.Args

	detected    []game.Found
	warnings    []string
	vc          vcredist.Status
	vcPostponed bool
	vcInstaller string

	fullRelease *downloads.FullReleaseResult
	emulator    *downloads.EmulatorResult

	cacheRoot string
	notes     map[string]string
	summary   Summary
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
		cacheRoot:    strings.TrimSpace(settings.CacheRoot),
	}
	if service.cacheRoot == "" {
		if root, err := downloads.DefaultCacheRoot(); err == nil {
			service.cacheRoot = root
		}
	}
	service.vcInstaller = existingVCInstaller(service.cacheRoot)
	service.target = targetos.Current()
	if parsed, err := targetos.Parse(settings.TargetOS); err == nil {
		service.target = parsed
	}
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
	if _, ok := agegame.InfoFor(settings.GameID); ok {
		service.gameID = settings.GameID
	}
	service.gameDir = settings.GameDir
	service.emuDir = settings.EmuDir
	if service.emuDir == "" {
		service.emuDir = defaultEmuDir()
	}
	service.user = settings.User
	if service.user.AccountName == "" {
		service.user.AccountName = suggestedAccountName()
	}
	service.launcherRoot = settings.LauncherRoot
	service.launcherSkipped = settings.LauncherSkipped
	service.args = launchercfg.Args{OverrideHostsCerts: settings.OverrideHostsCerts, SigKey: settings.SigKey}
	service.unlockAll = settings.UnlockAll
	service.dlcsSaved = settings.DLCsSaved
	for _, id := range settings.DLCs {
		service.dlcs[id] = true
	}
	for _, name := range settings.OptionalDLLs {
		service.optionalDLLs[name] = true
	}
	service.detected = game.DetectAll()
	if service.gameID == "" && len(service.detected) == 1 {
		service.gameID = service.detected[0].ID
		service.gameDir = service.detected[0].Path
		service.gameDirOK = true
	}
	if service.gameID != "" && service.gameDir == "" {
		if found, ok := game.Detect(service.gameID); ok {
			service.gameDir = found.Path
			service.gameDirOK = true
		}
	}
	if service.gameID != "" && service.gameDir != "" {
		// A remembered folder has to pass the same check as a typed one:
		// otherwise a game configured on a previous run looks invalid.
		if service.target.RealValidation() {
			service.gameDirOK = game.ValidateFolder(service.gameDir, service.gameID) == nil
		} else {
			service.gameDirOK = filepath.IsAbs(service.gameDir)
		}
	}
	if service.gameID != "" {
		service.emuDirOK = emu.ValidateEmuDir(service.emuDir, service.gameDir, service.target) == nil
	}
	if service.launcherRoot != "" && service.gameID != "" {
		service.probeLauncherLocked()
	}
	service.refreshVCLocked()
	service.saveLocked()
	return service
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
	for _, existing := range s.warnings {
		if existing == message {
			return
		}
	}
	s.warnings = append(s.warnings, message)
	if s.log != nil {
		s.log.Warnf("%s", message)
	}
}

// saveLocked persists the choices.
func (s *Assistant) saveLocked() {
	settings := Settings{
		TargetOS:           string(s.target),
		GameID:             s.gameID,
		GameDir:            s.gameDir,
		EmuDir:             s.emuDir,
		LauncherRoot:       s.launcherRoot,
		CacheRoot:          s.cacheRoot,
		User:               s.user,
		DLCs:               sortedKeys(s.dlcs),
		DLCsSaved:          s.dlcsSaved,
		UnlockAll:          s.unlockAll,
		OptionalDLLs:       sortedKeys(s.optionalDLLs),
		Isolate:            s.isolation.Isolate,
		IsolationAuto:      s.isolation.Auto,
		IsolationBase:      s.isolation.Base,
		OverrideHostsCerts: s.args.OverrideHostsCerts,
		SigKey:             s.args.SigKey,
		LauncherSkipped:    s.launcherSkipped,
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
	return s.gameID != "" && s.gameDirOK && s.emuDirOK && s.isolation.Validate(s.target) == nil
}

func (s *Assistant) requirementsReadyLocked() bool {
	return s.vcReadyLocked() && s.fullRelease != nil && s.emulator != nil
}

func (s *Assistant) launcherReadyLocked() bool {
	return s.launcherSkipped || (s.launcherRoot != "" && s.launcherLayout.GameConfig != "")
}

// stepsLocked derives the rail from the real state of the run.
func (s *Assistant) stepsLocked() []Step {
	states := map[string]string{
		stepWelcome:      stepPending,
		stepTarget:       stepPending,
		stepRequirements: stepPending,
		stepGame:         stepPending,
		stepLauncher:     stepPending,
		stepUser:         stepPending,
		stepDLCs:         stepPending,
		stepApply:        stepPending,
		stepSummary:      stepPending,
	}
	if s.started || s.gameID != "" {
		states[stepWelcome] = stepDone
	}
	if s.target.Valid() {
		states[stepTarget] = stepDone
	}
	if s.requirementsReadyLocked() {
		states[stepRequirements] = stepDone
	}
	if s.gameReadyLocked() {
		states[stepGame] = stepDone
	}
	if s.launcherSkipped {
		states[stepLauncher] = stepSkipped
	} else if s.launcherReadyLocked() {
		states[stepLauncher] = stepDone
	}
	if s.userReadyLocked() {
		states[stepUser] = stepDone
	}
	if s.gameID != "" && !templates.HasDLCs(s.gameID) {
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
		byID[found.ID] = found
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

func (s *Assistant) stateLocked() State {
	state := State{
		Version:      s.version,
		HostOS:       targetos.Current().Name(),
		TargetOS:     string(s.target),
		TargetName:   s.target.Name(),
		TargetIsHost: s.target.IsCurrent(),
		Steps:        s.stepsLocked(),
		Games:        s.catalogLocked(),
		GameID:       s.gameID,
		GameDir:      s.gameDir,
		GameDirValid: s.gameDirOK,
		EmuDir:       s.emuDir,
		EmuDirValid:  s.emuDirOK,
		User:         s.user,
		UserIssues:   append([]usercfg.Issue(nil), s.userIssues...),
		Countries:    usercfg.CountriesList(),
		SelectedDLCs: sortedKeys(s.dlcs),
		UnlockAll:    s.unlockAll,
		OptionalDLLs: sortedKeys(s.optionalDLLs),
		CacheRoot:    s.cacheRoot,
		Summary:      s.summary,
		Warnings:     append([]string(nil), s.warnings...),
		Launcher: LauncherState{
			Root:               s.launcherRoot,
			Config:             s.launcherLayout.GameConfig,
			Version:            s.launcherVersion.String(),
			Detected:           s.launcherRoot != "",
			Skipped:            s.launcherSkipped,
			OverrideHostsCerts: s.args.OverrideHostsCerts,
			SigKey:             s.args.SigKey,
		},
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

// Begin marks the welcome page as seen.
func (s *Assistant) Begin() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.started = true
	s.setNoteLocked(stepWelcome, "Read the terms; starting.")
	s.saveLocked()
	return s.stateLocked()
}

// SelectTargetOS sets the operating system the game will run on.
func (s *Assistant) SelectTargetOS(value string) (State, error) {
	parsed, err := targetos.Parse(value)
	if err != nil {
		return State{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.started = true
	s.target = parsed
	s.refreshVCLocked()
	if s.target == targetos.Windows && s.isolation.Base == "" {
		s.isolation.Auto = true
	}
	if s.target == targetos.Unix {
		s.isolation.Auto = false
		if s.isolation.Base == "" {
			s.isolation.Base = userdata.ProposeBase(s.target, s.gameID)
		}
	}
	s.setNoteLocked(stepTarget, parsed.Name()+" destination.")
	if s.target != targetos.Current() {
		s.setNoteLocked(stepTarget, parsed.Name()+" destination; only syntax is checked here.")
	}
	s.saveLocked()
	return s.stateLocked(), nil
}

// DetectGames rescans the machine for installations.
func (s *Assistant) DetectGames() (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.detected = game.DetectAll()
	s.setNoteLocked(stepGame, fmt.Sprintf("%d installation(s) found on Steam.", len(s.detected)))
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
	s.gameID = gameID
	if found, ok := game.Detect(gameID); ok {
		s.gameDir = found.Path
		s.gameDirOK = game.ValidateFolder(found.Path, gameID) == nil
	} else {
		s.gameDir = ""
		s.gameDirOK = false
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
	s.emuDirOK = emu.ValidateEmuDir(s.emuDir, s.gameDir, s.target) == nil
	s.summary = Summary{}
	if info, ok := agegame.InfoFor(gameID); ok {
		s.setNoteLocked(stepGame, info.Name+" selected.")
	}
	s.saveLocked()
	return s.stateLocked(), nil
}

// SetGameDir sets the game installation folder, from a typed path or a picked
// folder.
func (s *Assistant) SetGameDir(path string) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gameID == "" {
		return State{}, errors.New("choose the game first")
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
	s.setNoteLocked(stepGame, "Folder: "+path)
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
	s.setNoteLocked(stepGame, "Emulator folder: "+path)
	s.saveLocked()
	return s.stateLocked(), nil
}

// SetIsolation answers the userData question.
func (s *Assistant) SetIsolation(isolate bool, auto bool, base string) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	decision := userdata.Decision{Isolate: isolate, Auto: auto && s.target == targetos.Windows, Base: userdata.NormalizePath(base, s.target)}
	if err := decision.Validate(s.target); err != nil {
		return s.stateLocked(), err
	}
	s.isolation = decision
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
	if unlockAll {
		s.setNoteLocked(stepDLCs, "unlock_all is on: every DLC is reported as owned.")
	} else {
		s.setNoteLocked(stepDLCs, fmt.Sprintf("%d DLC(s) marked as owned.", len(selection)))
	}
	s.saveLocked()
	return s.stateLocked(), nil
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
	s.launcherSkipped = false
	s.launcherVersion, _ = launchercfg.VersionOf(filepath.Join(s.launcherRoot, launchercfg.LauncherExe))
	s.launcherCaps = launchercfg.CapabilitiesFor(s.launcherVersion)
	s.args = launchercfg.Args{OverrideHostsCerts: s.launcherCaps.OverrideHostsCerts, SigKey: s.launcherCaps.SigKey}
	for _, note := range launchercfg.NotesFor(filepath.Join(s.launcherRoot, launchercfg.LauncherExe), s.launcherVersion) {
		s.warnLocked(note)
	}
	s.setNoteLocked(stepLauncher, launcherNote(layout))
	s.saveLocked()
	return s.stateLocked(), nil
}

func launcherNote(layout launchercfg.Layout) string {
	if layout.Existed {
		return "Editing " + layout.GameConfig
	}
	return "Creating " + layout.GameConfig + " from the template"
}

// SetLauncherArgs confirms the optional launcher arguments.
func (s *Assistant) SetLauncherArgs(overrideHostsCerts bool, sigKey bool) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.args = launchercfg.Args{OverrideHostsCerts: overrideHostsCerts, SigKey: sigKey}
	s.saveLocked()
	return s.stateLocked(), nil
}

// SkipLauncher records that the run finishes without editing the launcher.
func (s *Assistant) SkipLauncher(skip bool) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.launcherSkipped = skip
	if skip {
		s.setNoteLocked(stepLauncher, "Skipped: the launcher configuration is not edited.")
	} else if s.launcherLayout.GameConfig != "" {
		s.setNoteLocked(stepLauncher, launcherNote(s.launcherLayout))
	}
	s.saveLocked()
	return s.stateLocked(), nil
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

// Prepare downloads and verifies both artifacts. A failure in one does not
// stop the other: each card shows its own result, and the caller gets the
// partial state together with the combined error.
func (s *Assistant) Prepare(force bool) (State, error) {
	s.mu.Lock()
	cacheRoot := s.cacheRoot
	s.mu.Unlock()

	fetcher := downloads.NewFetcher(cacheRoot)
	fetcher.Progress = func(phase string, done int64, total int64) {
		percent := -1
		if total > 0 {
			percent = int(done * 100 / total)
		}
		s.emit("prepare-progress", map[string]any{"phase": phase, "done": done, "total": total, "percent": percent})
	}
	s.emit("prepare-progress", map[string]any{"phase": downloads.PhaseRelease, "percent": 0})
	full, fullErr := fetcher.FullRelease(context.Background(), force)
	if fullErr != nil {
		s.emit("prepare-error", map[string]any{"message": "Full release: " + fullErr.Error()})
	}
	s.emit("prepare-progress", map[string]any{"phase": downloads.PhaseEmulator, "percent": 0})
	emulator, emulatorErr := fetcher.Emulator(context.Background(), force)
	if emulatorErr != nil {
		s.emit("prepare-error", map[string]any{"message": "Emulator: " + emulatorErr.Error()})
	}

	s.mu.Lock()
	if fullErr == nil {
		s.fullRelease = &full
	}
	if emulatorErr == nil {
		s.emulator = &emulator
	}
	s.logLocked()
	if s.log != nil {
		if fullErr == nil {
			s.log.Infof("full release %s verified (zip %s)", full.Version, full.ZipPath)
		}
		if emulatorErr == nil {
			s.log.Infof("emulator %s verified (sha256 %s)", emulator.Tag, emulator.SHA256)
		}
	}
	if fullErr == nil {
		for _, warning := range full.Warnings {
			s.warnLocked(warning)
		}
	}
	if emulatorErr == nil {
		for _, warning := range emulator.Warnings {
			s.warnLocked(warning)
		}
	}
	s.saveLocked()
	s.mu.Unlock()

	if fullErr != nil || emulatorErr != nil {
		var failures []string
		if fullErr != nil {
			failures = append(failures, "full release: "+fullErr.Error())
		}
		if emulatorErr != nil {
			failures = append(failures, "emulator: "+emulatorErr.Error())
		}
		err := errors.New(strings.Join(failures, "; "))
		s.failStep(stepRequirements, err)
		return s.State(), err
	}

	s.mu.Lock()
	s.setNoteLocked(stepRequirements, fmt.Sprintf("Release %s and emulator %s are ready.", full.Version, emulator.Tag))
	s.saveLocked()
	s.mu.Unlock()
	s.emit("prepare-done", map[string]any{"version": full.Version, "tag": emulator.Tag})
	return s.State(), nil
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
	plan := emu.Plan{
		Target:         s.target,
		GameID:         s.gameID,
		GameDir:        s.gameDir,
		EmuDir:         s.emuDir,
		EmuSourceDir:   s.emulator.SourceDir,
		FullReleaseDir: s.fullRelease.Dir,
		OptionalDLLs:   s.optionalDLLs,
		User:           s.user,
		DLCs:           s.dlcs,
		UnlockAll:      s.unlockAll,
	}
	options := launchercfg.ApplyOptions{
		Root:           s.launcherRoot,
		GameID:         s.gameID,
		Target:         s.target,
		LoaderExe:      emu.LoaderExe(s.emuDir, s.target),
		GameDir:        s.gameDir,
		NeedClientPath: false,
		Isolation:      launchercfg.Isolation{},
		Args:           s.args,
	}
	if info, ok := agegame.InfoFor(s.gameID); ok {
		options.NeedClientPath = info.HasCertificateStore
	}
	profiles, metadata := s.isolation.Modes(s.gameID)
	options.Isolation = launchercfg.Isolation{
		Path:     s.isolation.LauncherValue(s.target),
		Profiles: profiles,
		Metadata: metadata,
	}
	launcherConfigured := !s.launcherSkipped && s.launcherRoot != ""
	args := s.args
	s.logLocked()
	log := s.log
	s.mu.Unlock()

	if log != nil {
		log.Infof("applying to %s", plan.EmuDir)
	}
	emuResult, err := emu.Apply(plan)
	if err != nil {
		s.failStep(stepApply, err)
		return State{}, err
	}
	summary := Summary{Emu: emuResult, Warnings: append([]string(nil), emuResult.Warnings...)}
	// The vs22 emulator imports XINPUT1_4.dll, which Windows 7 does not have.
	// Windows resolves it from the game executable's folder, where the loader
	// injects steamclient64.dll, so that is where the forwarder from the full
	// release goes.
	if path, err := xinput.Install(plan.FullReleaseDir, plan.GameDir, plan.Target); err != nil {
		summary.Warnings = append(summary.Warnings, err.Error())
	} else if path != "" {
		summary.Emu.Files = append(summary.Emu.Files, path)
	}
	if launcherConfigured {
		options.Args = confirmedArgs(args, emuResult.DLLs)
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
		summary.Validation = validation
	} else {
		summary.Warnings = append(summary.Warnings, "The ageServer launcher configuration was not edited: the emulator is configured, but the launcher still has to point at it.")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	summary.Applied = true
	if log != nil {
		summary.LogPath = log.Path()
	}
	s.summary = summary
	for _, warning := range summary.Warnings {
		s.warnLocked(warning)
	}
	s.setNoteLocked(stepApply, fmt.Sprintf("%d file(s) written.", len(summary.Emu.Files)))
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
		for _, dll := range dlls {
			if dll == name {
				return true
			}
		}
		return false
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
	if s.fullRelease == nil || s.emulator == nil {
		missing = append(missing, "the downloads (release and emulator)")
	}
	if !s.gameDirOK {
		missing = append(missing, "a valid game folder")
	}
	if !s.emuDirOK {
		missing = append(missing, "a valid emulator folder")
	}
	if err := s.isolation.Validate(s.target); err != nil {
		missing = append(missing, err.Error())
	}
	if !s.vcReadyLocked() {
		missing = append(missing, "the Visual C++ Redistributable (install it or choose to continue without it)")
	}
	languages := []string(nil)
	if gameTemplates, err := templates.For(s.gameID); err == nil {
		languages = gameTemplates.Languages
	}
	for _, issue := range usercfg.Validate(s.user, languages) {
		if issue.Field == "accountName" {
			missing = append(missing, "the account name")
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
