package main

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/luskaner/ageServerLauncherCompanion/config-assistant/assistant"
	"github.com/luskaner/ageServerLauncherCompanion/config-assistant/usercfg"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// Service is the object the frontend is bound to.
//
// It owns no logic: the companion library keeps the wizard's state and performs
// every step, and this is the window around it. Every call is forwarded, the
// library's narration becomes an event, and the two things only a window can do
// (the native folder picker and opening a folder in the file manager) live here.
type Service struct {
	assistant *assistant.Assistant
}

// NewService builds the adapter over a fresh assistant.
func NewService(version string) *Service {
	logic := assistant.New(version)
	logic.Emit = func(name string, payload any) {
		if app := application.Get(); app != nil {
			app.Event.Emit(name, payload)
		}
	}
	return &Service{assistant: logic}
}

// State returns the whole wizard state.
func (s *Service) State() assistant.State {
	return s.assistant.State()
}

// Begin marks the welcome page as seen.
func (s *Service) Begin() assistant.State {
	return s.assistant.Begin()
}

// SelectTargetOS sets the operating system the game will run on.
func (s *Service) SelectTargetOS(value string) (assistant.State, error) {
	return s.assistant.SelectTargetOS(value)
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

// SkipLauncher records that the run finishes without editing the launcher.
func (s *Service) SkipLauncher(skip bool) (assistant.State, error) {
	return s.assistant.SkipLauncher(skip)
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

// OpenLog opens the operation log's folder.
func (s *Service) OpenLog() error {
	path := s.LogPath()
	if path == "" {
		return errors.New("the operation log could not be opened")
	}
	return openPath(filepath.Dir(path))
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
