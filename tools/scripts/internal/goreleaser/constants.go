package goreleaser

import (
	mapset "github.com/deckarep/golang-set/v3"
)

var UnixBasedOperatingSystems = mapset.NewSet(OSLinux, OSMacOS)
var operatingSystems = UnixBasedOperatingSystems.Union(mapset.NewSet(OSWindowsLegacy, OSWindowsModern))
var Targets64 *BinaryTargets
var Targets32 *BinaryTargets
var Targets3264 *BinaryTargets
var Targets64Windows *BinaryTargets
var TargetsWindowsGuiConfig *BinaryTargets
var Targets64WithWindows32 *BinaryTargets
var x64Architectures = []Architecture{ArchAmd64, ArchArm64}
var x86Architectures = []Architecture{Arch386, ArchArm32}

func init() {
	Targets32 = NewBinaryTargets()
	Targets64 = NewBinaryTargets()
	Targets64Windows = NewBinaryTargets()
	TargetsWindowsGuiConfig = NewBinaryTargets()
	for os := range operatingSystems.Iter() {
		for _, arch := range x86Architectures {
			if os.Archs().ContainsOne(arch) {
				var instructionSets []string
				if arch == ArchArm32 {
					instructionSets = []string{"5", "6"}
				}
				Targets32.AddTarget(os, arch, instructionSets...)
				if os == OSWindowsLegacy || os == OSWindowsModern {
					// GUI config (Wails app) builds for both Windows versions (including 386 via fork)
					TargetsWindowsGuiConfig.AddTarget(os, arch)
				}
			}
		}
		for _, arch := range x64Architectures {
			if os.Archs().ContainsOne(arch) {
				Targets64.AddTarget(os, arch)
				if os == OSWindowsModern {
					Targets64Windows.AddTarget(os, arch)
				}
				if os == OSWindowsLegacy || os == OSWindowsModern {
					// GUI config (Wails app) builds for both Windows versions
					TargetsWindowsGuiConfig.AddTarget(os, arch)
				}
			}
		}
	}
	Targets3264 = Targets32.Clone()
	Targets3264.AddMultipleTargets(Targets64)
	// Targets64WithWindows32 is Targets64 plus 32-bit Windows: the Wails fork
	// builds the GUI config editors for win7/win10 x86-32 too, but Linux and
	// macOS stay 64-bit only.
	Targets64WithWindows32 = Targets64.Clone()
	Targets64WithWindows32.AddTarget(OSWindowsLegacy, Arch386)
	Targets64WithWindows32.AddTarget(OSWindowsModern, Arch386)
}
