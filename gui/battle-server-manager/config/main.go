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
	// The archive runs the editor from its root, next to resources/ and the
	// manager binary, so discovery is based on the executable, never the
	// caller's working directory.
	common.ChdirToExe()

	startupPath, startupErr := parseStartupPath(os.Args[1:])
	configService := &ConfigService{startupPath: startupPath, startupErr: startupErr}
	app := application.New(application.Options{
		Name:        "battle-server-config",
		Description: "Battle Server Manager Configurator",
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
		Title: "Battle Server Manager Configurator",
		// The same window as the other configurators, so the three editors
		// open at the same size and share one minimum layout.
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
