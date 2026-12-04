//go:build windows

package xinput

import (
	"fmt"
	"os"
	"path/filepath"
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

// sourcePath finds the 64-bit xinput1_3.dll. A 32-bit process on 64-bit
// Windows is redirected from System32 to SysWOW64, so Sysnative is tried
// first; it only resolves for those processes, and the System32 path is the
// right one everywhere else.
func sourcePath() (string, error) {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	for _, candidate := range []string{
		filepath.Join(root, "Sysnative", Source),
		filepath.Join(root, "System32", Source),
	} {
		if stat, err := os.Stat(candidate); err == nil && !stat.IsDir() {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("%s was not found in %s; Windows 7 ships it, so the installation looks damaged", Source, filepath.Join(root, "System32"))
}
