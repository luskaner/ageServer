package main

import (
	"embed"
	"log"
	"os"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/gui/common/appearance"
	"github.com/luskaner/ageServer/gui/common/backdrop"
	"github.com/luskaner/ageServer/gui/common/webviewprofile"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	// The editor is run from the archive root, next to launcher, so the
	// resources folder is next to the executable and not the caller's cwd.
	common.ChdirToExe()

	target, targetErr := parseStartupTarget(os.Args[1:])
	configService := &ConfigService{startup: target, startupErr: targetErr}
	app := application.New(application.Options{
		Name:        "launcher-config-gui",
		Description: "ageServer Launcher Configurator",
		Services: []application.Service{
			application.NewService(configService),
			application.NewService(&SystemService{config: configService}),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
		Windows: webviewprofile.WindowsOptions(),
	})

	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "ageServer Launcher Configurator",
		// The server configurator's window, so the two windows open at the same
		// size; the two columns of settings still fit at the shared floor.
		Width:            1000,
		Height:           618,
		MinWidth:         640,
		MinHeight:        480,
		BackgroundType:   application.BackgroundTypeTranslucent,
		BackgroundColour: application.NewRGBA(0, 0, 0, 0),
		Mac: application.MacWindow{
			InvisibleTitleBarHeight: 50,
			Backdrop:                application.MacBackdropTranslucent,
			TitleBar:                application.MacTitleBarHiddenInset,
		},
		Windows: application.WindowsWindow{
			BackdropType: application.Mica,
		},
		EnableFileDrop: true,
		URL:            "/",
	})
	backdrop.SetupWindowBackdrop(window)

	app.Event.OnApplicationEvent(events.Common.ThemeChanged, func(*application.ApplicationEvent) {
		app.Event.Emit("system-theme-changed")
	})
	appearance.WatchAccentColour(func(string) {
		app.Event.Emit("system-theme-changed")
	})
	// Closing with unsaved edits must ask Save / Discard / Cancel, not lose the
	// form. The event is cancelled and the window asks; its actions call
	// SystemService.CloseWindow, which permits this close to pass.
	window.OnWindowEvent(events.Common.WindowClosing, func(event *application.WindowEvent) {
		if configService.shouldBlockClose() {
			event.Cancel()
			app.Event.Emit("close-requested")
		}
	})
	window.OnWindowEvent(events.Common.WindowFilesDropped, func(event *application.WindowEvent) {
		application.Get().Event.Emit("files-dropped", map[string]any{
			"files":   event.Context().DroppedFiles(),
			"details": event.Context().DropTargetDetails(),
		})
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
