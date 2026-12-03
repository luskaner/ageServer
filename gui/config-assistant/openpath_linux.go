//go:build linux

package main

import (
	"fmt"
	"os/exec"
)

// openPath opens a folder with the desktop's file manager.
func openPath(path string) error {
	if err := exec.Command("xdg-open", path).Start(); err != nil {
		return fmt.Errorf("open %s: %w", path, err)
	}
	return nil
}
