//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
)

// openPath opens a file with its default application, or a folder in Explorer.
func openPath(path string) error {
	var command *exec.Cmd
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		command = exec.Command("explorer.exe", path)
	} else {
		command = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", path)
	}
	if err := command.Start(); err != nil {
		return fmt.Errorf("open %s: %w", path, err)
	}
	// Explorer and rundll32 return before the application has opened the path,
	// so the process is not waited for.
	_ = command.Process.Release()
	return nil
}
