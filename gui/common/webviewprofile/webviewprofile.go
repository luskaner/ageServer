// Package webviewprofile picks where the Windows WebView2 of a GUI keeps its
// user data.
//
// Wails leaves the WebView2 user-data folder empty by default, which means
// %APPDATA%\<BinaryName.exe>. That folder has Medium integrity, so a GUI whose
// process runs at Low integrity cannot write it and WebView2 refuses to
// create its controller (800700aa / 8000ffff). A process gets Low integrity
// when it starts from a folder that carries the Low mandatory label — the
// project folder does, so every build output and every ZIP extracted inside
// it inherits Low — and Windows can also start a downloaded, extracted program
// at Low integrity.
//
// The fix is local: keep the profile next to the executable, in a folder the
// process itself can write, and fall back to the Wails default only when the
// executable's folder is not writable (an install under Program Files, where
// the process runs at Medium and %APPDATA% works fine).
package webviewprofile

import (
	"os"
	"path/filepath"
)

// profileFolderName is the folder, next to the executable, that holds one
// WebView2 profile per binary name.
const profileFolderName = ".webview2"

// candidatePath returns the WebView2 user-data folder for the executable at
// exePath: one folder per binary name next to the executable, so two GUIs
// that ship under the same binary name (the server and launcher configurators
// are both config.exe) never share — and lock — the same profile.
func candidatePath(exePath string) string {
	name := filepath.Base(exePath)
	name = name[:len(name)-len(filepath.Ext(name))]
	return filepath.Join(filepath.Dir(exePath), profileFolderName, name)
}

// writableProfileDir returns the candidate folder for exePath when this
// process can create it and write a file in it, and reports whether it did.
// The probe file is removed again; WebView2 fills the folder itself.
func writableProfileDir(exePath string) (string, bool) {
	dir := candidatePath(exePath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", false
	}
	probe, err := os.CreateTemp(dir, ".write-check-*")
	if err != nil {
		return "", false
	}
	name := probe.Name()
	if err := probe.Close(); err != nil {
		_ = os.Remove(name)
		return "", false
	}
	if err := os.Remove(name); err != nil {
		return "", false
	}
	return dir, true
}
