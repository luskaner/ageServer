//go:build !windows

package webviewprofile

import "github.com/wailsapp/wails/v3/pkg/application"

// WindowsOptions is a no-op away from Windows, where Wails has no WebView2
// user-data path to set and each toolkit keeps its profile in its own
// per-user folder.
func WindowsOptions() application.WindowsOptions {
	return application.WindowsOptions{}
}
