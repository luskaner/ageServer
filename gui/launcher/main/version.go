package main

import (
	"fmt"
	"os"
	"runtime/debug"
)

// binaryVersion is the version shown by the window. It comes from the binary
// itself: Windows stores it in the PE resource, and a build-info module version
// is the fallback on the other targets. An empty answer keeps development.
func binaryVersion() string {
	if path, err := os.Executable(); err == nil {
		if value, ok := readFileVersion(path); ok {
			return value
		}
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		value := info.Main.Version
		if value != "" && value != "(devel)" {
			return value
		}
	}
	return ""
}

// fileVersionString formats the two DWORDs of a PE file version. The fourth
// component is a build counter, not part of the release version the window
// shows (v2.1.0).
func fileVersionString(ms uint32, ls uint32) string {
	return fmt.Sprintf("v%d.%d.%d", ms>>16, ms&0xffff, ls>>16)
}
