//go:build arm64

package goreleaser

import (
	"runtime"

	"golang.org/x/sys/cpu"
)

// detectHostInstructionSet maps the AArch64 features the operating system
// reports to a GOARM64 value. The large atomics extension (LSE) is the change
// that GOARM64 v8.1 turns on, and the crypto extensions enable the accelerated
// AES and SHA instructions. Higher versions are not inferred: the optional
// feature bits do not prove that the rest of a version is present.
func detectHostInstructionSet() (string, bool) {
	// x/sys reads the AArch64 features from the kernel on Linux and from
	// sysctl on macOS. Other systems report nothing useful.
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		return "", false
	}
	a := &cpu.ARM64
	if !a.HasFP || !a.HasASIMD {
		return "", false
	}
	version := "v8.0"
	if a.HasATOMICS {
		version = "v8.1"
	}
	if a.HasAES && a.HasPMULL && a.HasSHA1 && a.HasSHA2 {
		version += ",crypto"
	}
	return version, true
}
