package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/luskaner/ageServer/common/game"
)

// OpenConfiguration starts the launcher configuration editor next to this
// window. configPath is the global file the launcher is using; gameID selects
// one config.<game>.toml, or is empty for config.toml itself. The editor runs
// on its own so its window outlives the launcher one.
func (s *SystemService) OpenConfiguration(configPath string, gameID string) error {
	if gameID != "" {
		if _, ok := game.InfoFor(gameID); !ok {
			return fmt.Errorf("unsupported game %q", gameID)
		}
		if configPath == "" {
			return errors.New("a global configuration is required before a game configuration can be opened")
		}
	}
	if configPath != "" {
		path, err := filepath.Abs(configPath)
		if err != nil {
			return fmt.Errorf("resolve configuration path: %w", err)
		}
		configPath = path
	}
	editor, err := configurationEditorPath()
	if err != nil {
		return err
	}
	cmd := exec.Command(editor, configurationArguments(configPath, gameID)...)
	cmd.Dir = filepath.Dir(editor)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start configuration editor: %w", err)
	}
	// Reap the child when it closes without making this window wait for it.
	go func() {
		_ = cmd.Wait()
	}()
	return nil
}

// configurationEditorPath finds the editor the release keeps next to the
// launcher. The internal helper in bin/ is a different program and is never
// used here.
func configurationEditorPath() (string, error) {
	executable, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("locate the launcher: %w", err)
	}
	name := configurationEditorName(runtime.GOOS)
	path := filepath.Join(filepath.Dir(executable), name)
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("configuration editor not found at %s; it ships next to the launcher", path)
		}
		return "", fmt.Errorf("check configuration editor %s: %w", path, err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("configuration editor path %s is a directory", path)
	}
	return path, nil
}

func configurationEditorName(goos string) string {
	if goos == "windows" {
		return "config.exe"
	}
	return "config"
}

func configurationArguments(configPath string, gameID string) []string {
	var args []string
	if configPath != "" {
		args = append(args, "--config", configPath)
	}
	if gameID != "" {
		args = append(args, "--game", gameID)
	}
	return args
}
