package main

import (
	"embed"
	"errors"
	"log"
	"os"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/common/game"
	commonLogger "github.com/luskaner/ageServer/common/logger"
	"github.com/luskaner/ageServer/gui/common/appearance"
	"github.com/luskaner/ageServer/gui/common/backdrop"
	"github.com/luskaner/ageServer/gui/common/webviewprofile"
	"github.com/luskaner/ageServer/launcher-common/launcher"
	"github.com/spf13/pflag"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// Wails embeds the frontend files into the binary.
//
//go:embed all:frontend/dist
var assets embed.FS

// version is the launcher's own version. A build can set it at link time with
// -X main.version=...; otherwise it is filled from the executable's metadata in
// main, so the window never carries a release number in the source.
var version = ""

// main parses the command line, creates the window and runs it.
//
// The window takes the launcher's flags: main parses os.Args[1:] once to decide
// the initial state, and each run re-applies them on a flag set of its own, so a
// script that invoked the old console launcher gets the same words honoured.
// Wails does not consume these arguments: it only reacts to one containing
// "://" or to a declared file association, neither of which happens here.
func main() {
	// The startup contract of every launcher binary: everything is relative to
	// the executable, and the file log has to know its writer before anything
	// prints. ui.Initialize is console-only and is not called on purpose.
	common.ChdirToExe()
	commonLogger.Initialize(nil)

	cliArgs := os.Args[1:]
	startup := parseCommandLine(cliArgs)
	if version == "" {
		version = binaryVersion()
	}
	if version == "" {
		version = "development"
	}
	service := newRunService(version, cliArgs, startup)

	// The window the second instance of this application brings forward. It is
	// declared here because the single-instance callback needs it before the
	// window exists.
	var window *application.WebviewWindow

	app := application.New(application.Options{
		Name:        "launcher-gui",
		Description: "ageServer launcher",
		Services: []application.Service{
			application.NewService(service),
			application.NewService(&SystemService{}),
		},
		// One window per machine, like the launcher is one run per machine: a
		// second launch is the same application, so it is brought
		// forward instead of opening a copy that would collide with the run's pid
		// lock and with the window's own choice of game.
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "com.luskaner.ageserver.launcher",
			OnSecondInstanceLaunch: func(application.SecondInstanceData) {
				if window == nil {
					return
				}
				window.Restore()
				window.Focus()
			},
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
		Windows: webviewprofile.WindowsOptions(),
	})

	window = app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "ageServer Launcher",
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
		URL: "/",
	})
	backdrop.SetupWindowBackdrop(window)

	// The taskbar button belongs to the top-level window. Start once the handle
	// exists and again on show, because the native handle can still be nil at
	// construction on some platforms.
	startTaskbarProgress(window.NativeWindow())
	defer stopTaskbarProgress()
	window.OnWindowEvent(events.Common.WindowShow, func(*application.WindowEvent) {
		startTaskbarProgress(window.NativeWindow())
	})

	app.Event.OnApplicationEvent(events.Common.ThemeChanged, func(*application.ApplicationEvent) {
		app.Event.Emit("system-theme-changed")
	})
	appearance.WatchAccentColour(func(string) {
		app.Event.Emit("system-theme-changed")
	})

	// Closing the window during a launch cancels it and waits for the teardown:
	// skipping it would leave the hosts, the certificates and the isolation of
	// a half-done run behind. It covers the whole launch, not only the run: the
	// window can be closed while the missing-server question is open, which is
	// why RunService cancels the pre-run phase too. A cancelled close can be
	// followed by a permitted one, which is what happens here once it ends.
	window.OnWindowEvent(events.Common.WindowClosing, func(event *application.WindowEvent) {
		if service.cancelRunning() {
			event.Cancel()
			go func() {
				<-service.doneChan()
				window.Close()
			}()
		}
	})

	if err := app.Run(); err != nil {
		// Never os.Exit with a run in flight: the deferred teardown would be
		// skipped. The process is ending either way, but the log says why.
		log.Print(err)
	}
}

// parseCommandLine reads the process arguments once, for the window's initial
// state. It does not keep the flag set: LoadConfig reads values back by name,
// and the marks of a first parse would survive into the next run (see
// RunService.newFlagSet).
func parseCommandLine(args []string) UIState {
	var configFile, gameConfigFile, gameID, output string
	values := launcher.Values{
		ConfigFile:     &configFile,
		GameConfigFile: &gameConfigFile,
		GameID:         &gameID,
		Output:         &output,
	}
	fs := pflag.NewFlagSet("launcher-gui", pflag.ContinueOnError)
	// A window has no stderr: --help would otherwise print the usage where nobody
	// can read it.
	fs.Usage = func() {}
	if err := launcher.BindFlags(fs, values); err != nil {
		return UIState{Kind: "syntax", Message: err.Error()}
	}
	err := fs.Parse(args)
	switch {
	case err == nil:
		// A --game the run can use answers the first screen's question, so the
		// window skips it. An unsupported one does not: the run would reject it,
		// and the picker is a better answer than a failure.
		gameID := ""
		if game.SupportedGames.ContainsOne(*values.GameID) {
			gameID = *values.GameID
		}
		return UIState{Kind: "ready", Game: gameID}
	case errors.Is(err, pflag.ErrHelp):
		return UIState{Kind: "help", Usage: fs.FlagUsages()}
	default:
		// The same syntax failure the console reports as common.ErrSyntax,
		// painted instead of printed. -v/--version is not part of BindFlags, so
		// it lands here too; the window shows its version in the rail.
		return UIState{Kind: "syntax", Message: err.Error(), Usage: fs.FlagUsages()}
	}
}
