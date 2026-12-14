//go:build !amd64 && !arm64

package goreleaser

// detectHostInstructionSet reports that this tool cannot read the CPU features
// of the host, so --optimized is not available there.
func detectHostInstructionSet() (string, bool) {
	return "", false
}
