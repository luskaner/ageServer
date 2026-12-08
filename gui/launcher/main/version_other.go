//go:build !windows

package main

// readFileVersion has no equivalent here: the Windows launcher keeps its
// version in a PE resource. binaryVersion falls back to the Go build info.
func readFileVersion(string) (string, bool) {
	return "", false
}
