package main

import (
	"github.com/luskaner/ageServer/gui/common/appearance"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// SystemService reports how the desktop the application runs on looks, so the
// interface can follow it instead of imposing colours of its own. It also holds
// the one thing a successful run asks the window to do on its own: close.
type SystemService struct{}

// AccentColour returns the colour the desktop highlights controls with, as a
// #rrggbb string. It is empty when the system offers no accent colour to read,
// and the interface then keeps its own.
func (s *SystemService) AccentColour() string {
	return appearance.SystemAccentColour()
}

// CloseWindow closes the window once a successful launch has nothing left to
// show. It is the same close the title bar asks for, so a run in flight is still
// cancelled and waited for rather than abandoned; with no run there is nothing
// to wait for and the window simply closes.
func (s *SystemService) CloseWindow() {
	app := application.Get()
	if app == nil {
		return
	}
	if window := app.Window.Current(); window != nil {
		window.Close()
	}
}
