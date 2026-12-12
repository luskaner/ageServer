package main

import (
	"embed"
	"log"

	"github.com/luskaner/ageServer/gui/common/appearance"
	"github.com/luskaner/ageServer/gui/common/backdrop"
	"github.com/luskaner/ageServer/gui/common/webviewprofile"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// The frontend is embedded in the binary, as in the ageServer launcher.
//
//go:embed all:frontend/dist
var assets embed.FS

// version is replaced at release time.
var version = "development"

func main() {
	service := NewService(version)
	app := application.New(application.Options{
		Name:        "config-assistant-gui",
		Description: "ageServer configuration assistant",
		Services: []application.Service{
			application.NewService(service),
			application.NewService(&SystemService{}),
		},
		// One assistant per machine: a second launch brings the window forward
		// instead of opening a copy that would race the first one's files.
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "com.luskaner.ageserver.assistant",
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		// Steam's sign-in window posts the account's owned apps back through
		// WebView2's raw message channel. The service accepts it only while it
		// is waiting for that window and only from Steam's store origin.
		RawMessageHandler: service.handleRawMessage,
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
		Windows: webviewprofile.WindowsOptions(),
	})

	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:  "ageServer Configuration Assistant",
		Width:  1000,
		Height: 700,
		// The window is as translucent as the launcher's and the configurators':
		// the native Mica backdrop shows through the rail and the cards.
		BackgroundType:   application.BackgroundTypeTranslucent,
		BackgroundColour: application.NewRGBA(0, 0, 0, 0),
		MinWidth:         900,
		MinHeight:        600,
		Mac: application.MacWindow{
			InvisibleTitleBarHeight: 50,
			Backdrop:                application.MacBackdropTranslucent,
			TitleBar:                application.MacTitleBarHiddenInset,
		},
		Windows: application.WindowsWindow{
			BackdropType: application.Mica,
		},
		URL: "/",
	})
	// Windows 10 has no Mica: the shared helper swaps the untinted blur for the
	// acrylic material the other windows use.
	backdrop.SetupWindowBackdrop(window)

	// The interface follows the desktop it runs on, as the other windows do:
	// the scheme comes from `auto` in the shared kit, and the accent colour is
	// read again when the desktop changes it or the window comes back.
	app.Event.OnApplicationEvent(events.Common.ThemeChanged, func(*application.ApplicationEvent) {
		app.Event.Emit("system-theme-changed")
	})
	appearance.WatchAccentColour(func(string) {
		app.Event.Emit("system-theme-changed")
	})

	// The operation log is closed with the window so the last lines are on
	// disk when the user goes looking for it.
	window.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) {
		service.Close()
	})

	if err := app.Run(); err != nil {
		log.Print(err)
	}
}
