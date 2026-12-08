package main

import (
	"errors"
	"strings"
	"sync"

	"github.com/luskaner/ageServer/config-assistant/assistant"
	"github.com/luskaner/ageServer/config-assistant/launchercfg"
	"github.com/luskaner/ageServer/config-assistant/usercfg"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// Service is the object the frontend is bound to.
//
// It owns no logic: the companion library keeps the wizard's state and performs
// every step, and this is the window around it. Every call is forwarded, the
// library's narration becomes an event, and the two things only a window can do
// (the native folder picker and opening a folder or a file) live here.
type Service struct {
	assistant *assistant.Assistant
	// The Steam sign-in window is asynchronous: the page posts the account's
	// owned apps back as a raw message while the service waits on this session.
	steamMu      sync.Mutex
	steamSession *steamAuthSession
}

// NewService builds the adapter over a fresh assistant.
func NewService(version string) *Service {
	logic := assistant.New(version)
	logic.Emit = func(name string, payload any) {
		if app := application.Get(); app != nil {
			app.Event.Emit(name, payload)
		}
	}
	// The file manager and the browser are different programs: Steam's sign-in
	// page has to reach the browser, not Explorer.
	logic.OpenURL = openURL
	service := &Service{assistant: logic}
	// Steam's password belongs to Steam's own page in the sign-in window; the
	// library only receives the account and the apps it owns.
	logic.SteamAuth = service.steamAuth
	return service
}

// State returns the whole wizard state.
func (s *Service) State() assistant.State {
	return s.assistant.State()
}

// Begin marks the welcome page as seen and records the chosen setup mode.
func (s *Service) Begin(mode string) assistant.State {
	return s.assistant.Begin(mode)
}

// DetectGames rescans the machine for installations.
func (s *Service) DetectGames() (assistant.State, error) {
	return s.assistant.DetectGames()
}

// SelectGame picks the game and proposes its folders.
func (s *Service) SelectGame(gameID string) (assistant.State, error) {
	return s.assistant.SelectGame(gameID)
}

// SetGameDir sets the game installation folder.
func (s *Service) SetGameDir(path string) (assistant.State, error) {
	return s.assistant.SetGameDir(path)
}

// SetGameInstall chooses a detected installation, a source (automatic, native
// Steam, Microsoft Store, Steam Wine/CrossOver or a manual Steam folder), or
// the automatic official launcher.
func (s *Service) SetGameInstall(path string) (assistant.State, error) {
	return s.assistant.SetGameInstall(path)
}

// SetEmuDir sets the folder outside the game where the emulator is installed.
func (s *Service) SetEmuDir(path string) (assistant.State, error) {
	return s.assistant.SetEmuDir(path)
}

// SetIsolation answers the userData question.
func (s *Service) SetIsolation(isolate bool, auto bool, base string) (assistant.State, error) {
	return s.assistant.SetIsolation(isolate, auto, base)
}

// SetUser validates and stores the [user::general] values.
func (s *Service) SetUser(values usercfg.Values) (assistant.State, error) {
	return s.assistant.SetUser(values)
}

// SetDLCs stores the DLC selection.
func (s *Service) SetDLCs(ids []string, unlockAll bool) (assistant.State, error) {
	return s.assistant.SetDLCs(ids, unlockAll)
}

// SetDLCMode chooses how the DLC page is filled: by hand or from Steam.
func (s *Service) SetDLCMode(mode string) (assistant.State, error) {
	return s.assistant.SetDLCMode(mode)
}

// SteamSignIn opens Steam's own sign-in page and reads the DLCs the account
// owns.
func (s *Service) SteamSignIn() (assistant.State, error) {
	return s.assistant.SteamSignIn()
}

// SteamReadDLCs reads the account's owned DLCs again.
func (s *Service) SteamReadDLCs() (assistant.State, error) {
	return s.assistant.SteamReadDLCs()
}

// SteamSignOut forgets the Steam account the DLC page used.
func (s *Service) SteamSignOut() (assistant.State, error) {
	return s.assistant.SteamSignOut()
}

// SetCertificateMode chooses whether Goldberg or the launcher handles the
// server certificate and hosts.
func (s *Service) SetCertificateMode(mode string) (assistant.State, error) {
	return s.assistant.SetCertificateMode(mode)
}

// SetBattleServer stores the optional battle-server-manager answer.
func (s *Service) SetBattleServer(enabled bool, managerDir string, exe string) (assistant.State, error) {
	return s.assistant.SetBattleServer(enabled, managerDir, exe)
}

// SetOptionalDLLs stores the optional DLLs the user ticked.
func (s *Service) SetOptionalDLLs(names []string) (assistant.State, error) {
	return s.assistant.SetOptionalDLLs(names)
}

// LauncherCandidates lists the folders that may hold an ageServer launcher.
func (s *Service) LauncherCandidates() []string {
	return s.assistant.LauncherCandidates()
}

// SetLauncher sets the launcher installation whose configuration is edited.
func (s *Service) SetLauncher(root string) (assistant.State, error) {
	return s.assistant.SetLauncher(root)
}

// SetLauncherArgs confirms the optional launcher arguments.
func (s *Service) SetLauncherArgs(overrideHostsCerts bool, sigKey bool) (assistant.State, error) {
	return s.assistant.SetLauncherArgs(overrideHostsCerts, sigKey)
}

// SetGeneral stores the launcher's general configuration the two new steps
// edited.
func (s *Service) SetGeneral(general launchercfg.General) (assistant.State, error) {
	return s.assistant.SetGeneral(general)
}

// RefreshVC re-reads the redistributable's state.
func (s *Service) RefreshVC() assistant.State {
	return s.assistant.RefreshVC()
}

// PostponeVC records that the user continues without the runtime.
func (s *Service) PostponeVC(postpone bool) (assistant.State, error) {
	return s.assistant.PostponeVC(postpone)
}

// Prepare downloads and verifies both artifacts.
func (s *Service) Prepare(force bool) (assistant.State, error) {
	return s.assistant.Prepare(force)
}

// PrepareFullRelease downloads and verifies the signed full release only.
func (s *Service) PrepareFullRelease(force bool) (assistant.State, error) {
	return s.assistant.PrepareFullRelease(force)
}

// PrepareEmulator downloads and verifies the Goldberg emulator only.
func (s *Service) PrepareEmulator(force bool) (assistant.State, error) {
	return s.assistant.PrepareEmulator(force)
}

// DefenderStatus reads Windows Defender's state for the welcome warning.
func (s *Service) DefenderStatus() assistant.DefenderInfo {
	return s.assistant.DefenderStatus()
}

// AddDefenderExclusion adds the full archive folder to Windows Defender's
// exclusions, asking Windows for elevation.
func (s *Service) AddDefenderExclusion() (assistant.DefenderInfo, error) {
	return s.assistant.AddDefenderExclusion()
}

// SetStartLauncher records whether Finish should open the launcher.
func (s *Service) SetStartLauncher(start bool) assistant.State {
	return s.assistant.SetStartLauncher(start)
}

// StartLauncher opens the configured launcher; Finish calls it before closing.
func (s *Service) StartLauncher() error {
	return s.assistant.StartLauncher()
}

// DownloadVC saves the redistributable installer next to the other downloads.
func (s *Service) DownloadVC() (assistant.State, error) {
	return s.assistant.DownloadVC()
}

// InstallVC runs the downloaded installer, which asks Windows for elevation.
func (s *Service) InstallVC() (assistant.State, error) {
	return s.assistant.InstallVC()
}

// Apply writes the emulator and the launcher configuration.
func (s *Service) Apply() (assistant.State, error) {
	return s.assistant.Apply()
}

// LogPath is the operation log of this run.
func (s *Service) LogPath() string {
	return s.assistant.LogPath()
}

// OpenFolder opens a folder or a file in the system's file manager.
func (s *Service) OpenFolder(path string) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("there is no folder to open")
	}
	return openPath(path)
}

// OpenLog opens the operation log with the system's default application.
func (s *Service) OpenLog() error {
	path := s.LogPath()
	if path == "" {
		return errors.New("the operation log could not be opened")
	}
	return openPath(path)
}

// BrowseFile asks the system for a file, which the BattleServer.exe path needs.
func (s *Service) BrowseFile(title string) (string, error) {
	app := application.Get()
	if app == nil {
		return "", errors.New("the window is not ready")
	}
	if strings.TrimSpace(title) == "" {
		title = "Choose a file"
	}
	dialog := app.Dialog.OpenFile()
	dialog.SetTitle(title)
	dialog.CanChooseFiles(true)
	dialog.CanChooseDirectories(false)
	return dialog.PromptForSingleSelection()
}

// BrowseFolder asks the system for a folder.
func (s *Service) BrowseFolder(title string) (string, error) {
	app := application.Get()
	if app == nil {
		return "", errors.New("the window is not ready")
	}
	if strings.TrimSpace(title) == "" {
		title = "Choose a folder"
	}
	dialog := app.Dialog.OpenFile()
	dialog.SetTitle(title)
	dialog.CanChooseFiles(false)
	dialog.CanChooseDirectories(true)
	return dialog.PromptForSingleSelection()
}

// Close releases the log. It is called when the window closes.
func (s *Service) Close() {
	s.assistant.Close()
}
