package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/launcher-common/launcher"
)

// startupTarget is the document a launcher asked this window to open. The
// launcher passes the configuration it used, so a custom --config is edited
// instead of whichever file happens to be found from the executable.
type startupTarget struct {
	ConfigPath string
	Game       string
	// Highlight is the configuration key the launcher's failure points at. It
	// is a focus, not a filter: the document is still opened whole.
	Highlight string
}

// parseStartupTarget reads the small command line the launcher uses:
//
//	config --config resources/config.toml
//	config --config resources/config.toml --game age2
//	config --config resources/config.toml --game age2 --highlight Client.Path
//
// With no arguments the editor keeps its normal behaviour: it opens the default
// configuration, or shows the load screen when there is none.
func parseStartupTarget(args []string) (startupTarget, error) {
	var target startupTarget
	fs := flag.NewFlagSet("launcher-config-gui", flag.ContinueOnError)
	// A window has no console, so a usage message would go nowhere.
	fs.SetOutput(io.Discard)
	fs.StringVar(&target.ConfigPath, "config", "", "global launcher configuration to open")
	fs.StringVar(&target.Game, "game", "", "game whose configuration to open")
	fs.StringVar(&target.Highlight, "highlight", "", "configuration setting to highlight")
	if err := fs.Parse(args); err != nil {
		return startupTarget{}, err
	}
	if fs.NArg() > 0 {
		return startupTarget{}, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	if target.Game != "" {
		if _, ok := game.InfoFor(target.Game); !ok {
			return startupTarget{}, fmt.Errorf("unsupported game %q", target.Game)
		}
		if target.ConfigPath == "" {
			target.ConfigPath = defaultConfigPath()
		}
	}
	if target.ConfigPath != "" {
		path, err := filepath.Abs(target.ConfigPath)
		if err != nil {
			return startupTarget{}, fmt.Errorf("resolve configuration path: %w", err)
		}
		target.ConfigPath = path
	}
	return target, nil
}

// defaultConfigPath is the global file a --game run belongs to when no
// --config was given. It uses the launcher's search order, so resources is
// preferred over the working directory.
func defaultConfigPath() string {
	for _, path := range launcher.ConfigPaths2File("config.toml", "") {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path
		}
	}
	return filepath.Join(launcher.ConfigPaths()[0], "config.toml")
}

// StartupFocus is the setting the launcher asked this window to show after it
// opens. It is empty for an ordinary start or a failure with no setting to
// point at.
func (s *ConfigService) StartupFocus() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.startup.Highlight
}

// OpenStartup opens the document the launcher named. A target that cannot be
// read is an error for the load screen, not a silent fallback to another file.
func (s *ConfigService) OpenStartup() (*Document, error) {
	if s.startupErr != nil {
		return nil, s.startupErr
	}
	if s.startup.ConfigPath == "" {
		return s.OpenDefault()
	}
	if _, err := os.Stat(s.startup.ConfigPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("no launcher configuration found; tried %s", s.startup.ConfigPath)
		}
		return nil, fmt.Errorf("check launcher configuration %s: %w", s.startup.ConfigPath, err)
	}
	if s.startup.Game != "" {
		return s.OpenGame(s.startup.ConfigPath, s.startup.Game)
	}
	return s.OpenPath(s.startup.ConfigPath)
}
