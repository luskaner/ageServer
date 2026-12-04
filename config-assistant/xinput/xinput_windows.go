//go:build windows

package xinput

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// versionInfo is RTL_OSVERSIONINFOW. RtlGetVersion fills it without the
// compatibility shims GetVersionEx is subject to.
type versionInfo struct {
	size        uint32
	major       uint32
	minor       uint32
	build       uint32
	platformID  uint32
	servicePack [128]uint16
}

// needed reads the real Windows version: 6.1 is Windows 7.
func needed() bool {
	ntdll := windows.NewLazySystemDLL("ntdll.dll")
	rtlGetVersion := ntdll.NewProc("RtlGetVersion")
	if err := rtlGetVersion.Find(); err != nil {
		return false
	}
	info := versionInfo{size: uint32(unsafe.Sizeof(versionInfo{}))}
	status, _, _ := rtlGetVersion.Call(uintptr(unsafe.Pointer(&info)))
	return status == 0 && info.major == 6 && info.minor == 1
}
