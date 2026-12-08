package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// OpenLauncherEditor starts the launcher's own configuration editor, opened at
// the documents this run configured. The editor runs on its own so its window
// outlives the assistant's.
func (s *Service) OpenLauncherEditor() error {
	state := s.assistant.State()
	editor := state.Editors.Launcher
	if editor == "" {
		return errors.New("the launcher configuration editor (config) was not found next to the configured launcher")
	}
	main, game := state.Summary.General.MainPath, state.Summary.General.GamePath
	if main == "" {
		main = state.General.Config.Path
	}
	if game == "" {
		game = state.General.Config.GamePath
	}
	var args []string
	if main != "" {
		args = append(args, "--config", main)
		if state.GameID != "" {
			args = append(args, "--game", state.GameID)
		}
	}
	return startConfigEditor(editor, filepath.Dir(editor), args)
}

// OpenServerEditor starts the server configuration editor. The editor searches
// its own resources/config folder, so it runs with the server folder as its
// working directory.
func (s *Service) OpenServerEditor() error {
	editor := s.assistant.State().Editors.Server
	if editor == "" {
		return errors.New("the server configuration editor (config) was not found in the server folder")
	}
	return startConfigEditor(editor, filepath.Dir(editor), nil)
}

// OpenBattleServerEditor starts the battle-server-manager's editor at the
// game's document, when it exists; otherwise the editor opens its start screen.
func (s *Service) OpenBattleServerEditor() error {
	state := s.assistant.State()
	editor := state.Editors.Manager
	if editor == "" {
		return errors.New("the battle-server-manager configuration editor (battle-server-config) was not found in the manager folder")
	}
	var args []string
	if path := state.BattleServer.ConfigPath; path != "" {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			args = append(args, path)
		}
	}
	return startConfigEditor(editor, state.BattleServer.ManagerDir, args)
}

// startConfigEditor checks the executable and starts it without waiting for
// the window to close.
func startConfigEditor(editor string, dir string, args []string) error {
	info, err := os.Stat(editor)
	if err != nil {
		return fmt.Errorf("check %s: %w", editor, err)
	}
	if info.IsDir() {
		return fmt.Errorf("%s is a folder", editor)
	}
	cmd := exec.Command(editor, args...)
	cmd.Dir = dir
	// A development build of both windows has an MCP server each. The editor
	// must not inherit the assistant's port: it would try to bind the one the
	// assistant already owns and exit before its window appears.
	cmd.Env = editorEnvironment(os.Environ())
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start %s: %w", filepath.Base(editor), err)
	}
	go func() {
		_ = cmd.Wait()
	}()
	return nil
}

func editorEnvironment(environment []string) []string {
	filtered := make([]string, 0, len(environment))
	for _, entry := range environment {
		name := entry
		if before, _, ok := strings.Cut(entry, "="); ok {
			name = before
		}
		if name == "WAILS_MCP" || name == "WAILS_MCP_PORT" {
			continue
		}
		filtered = append(filtered, entry)
	}
	return filtered
}
