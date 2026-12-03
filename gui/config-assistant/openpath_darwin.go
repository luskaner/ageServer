//go:build darwin

package main

import (
	"fmt"
	"os/exec"
)

// openPath opens a folder or reveals a file with Finder.
func openPath(path string) error {
	if err := exec.Command("open", path).Start(); err != nil {
		return fmt.Errorf("open %s: %w", path, err)
	}
	return nil
}
