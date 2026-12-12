//go:build windows

package webviewprofile

import (
	"os"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// WindowsOptions returns the application-level Windows options with the
// WebView2 user-data folder set to the writable profile next to the
// executable (see the package comment). When that folder cannot be used, the
// path stays empty and Wails keeps its default of %APPDATA%\<BinaryName.exe>.
func WindowsOptions() application.WindowsOptions {
	exePath, err := os.Executable()
	if err != nil {
		return application.WindowsOptions{}
	}
	if dir, ok := writableProfileDir(exePath); ok {
		return application.WindowsOptions{WebviewUserDataPath: dir}
	}
	return application.WindowsOptions{}
}
