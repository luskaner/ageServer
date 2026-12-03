//go:build windows

package main

import (
	"fmt"
	"os/exec"
)

// openPath opens a folder or reveals a file with Explorer.
func openPath(path string) error {
	command := exec.Command("explorer.exe", path)
	if err := command.Start(); err != nil {
		return fmt.Errorf("open %s: %w", path, err)
	}
	// Explorer returns a non-zero code even when it opened the folder, so the
	// process is not waited for.
	_ = command.Process.Release()
	return nil
}
