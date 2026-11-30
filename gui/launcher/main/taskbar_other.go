//go:build !windows && !darwin && !linux

package main

import "unsafe"

// A system with neither a taskbar API nor a dock listening on the session bus
// has nothing to show the progress on. The common service still starts and stops
// this loop so the launcher code has one path.
const taskbarHandleOptional = true

func runTaskbarLoop(_ unsafe.Pointer, _ <-chan taskbarUpdate, _ <-chan struct{}, stopped chan<- struct{}) {
	close(stopped)
}
