package main

import (
	"fmt"

	"github.com/luskaner/ageServer/gui/common/appearance"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// SystemService reports and drives the desktop around the window.
type SystemService struct {
	config *ConfigService
}

// AccentColour returns the colour the desktop highlights controls with.
func (s *SystemService) AccentColour() string {
	return appearance.SystemAccentColour()
}

// CloseWindow closes the window after the document is saved or discarded. It
// permits the close through the native unsaved-changes guard.
func (s *SystemService) CloseWindow() {
	app := application.Get()
	if app == nil {
		return
	}
	if s.config != nil {
		s.config.permitClose()
	}
	if window := app.Window.Current(); window != nil {
		window.Close()
	}
}

// Reveal opens the file manager at a document's folder and selects the file.
func (s *SystemService) Reveal(path string) error {
	app := application.Get()
	if app == nil {
		return fmt.Errorf("application is not running")
	}
	return app.Env.OpenFileManager(path, true)
}
