//go:build amd64

package goreleaser

import "golang.org/x/sys/cpu"

// detectHostInstructionSet returns the highest GOAMD64 level the host CPU and
// operating system support. The levels are the ones the Go toolchain defines:
// v2 needs SSE4.2 and POPCNT, v3 needs AVX2 plus the BMI, F16C, FMA and MOVBE
// extensions, and v4 needs the AVX-512 foundation, byte/word, conflict
// detection, doubleword/quadword and vector length extensions.
func detectHostInstructionSet() (string, bool) {
	x := &cpu.X86
	switch {
	case x.HasAVX512F && x.HasAVX512BW && x.HasAVX512CD && x.HasAVX512DQ && x.HasAVX512VL:
		return "v4", true
	case x.HasAVX && x.HasAVX2 && x.HasBMI1 && x.HasBMI2 && x.HasF16C && x.HasFMA && x.HasMOVBE && x.HasOSXSAVE:
		return "v3", true
	case x.HasSSE42 && x.HasPOPCNT:
		return "v2", true
	}
	return "v1", true
}
