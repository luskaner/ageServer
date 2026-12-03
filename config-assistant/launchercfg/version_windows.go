//go:build windows

package launchercfg

import (
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	versionDLL                  = windows.NewLazySystemDLL("version.dll")
	procGetFileVersionInfoSizeW = versionDLL.NewProc("GetFileVersionInfoSizeW")
	procGetFileVersionInfoW     = versionDLL.NewProc("GetFileVersionInfoW")
	procVerQueryValueW          = versionDLL.NewProc("VerQueryValueW")
)

const vsFixedFileInfoSignature = 0xFEEF04BD

// fixedFileInfo mirrors VS_FIXEDFILEINFO. Only the version fields are read.
type fixedFileInfo struct {
	Signature        uint32
	StrucVersion     uint32
	FileVersionMS    uint32
	FileVersionLS    uint32
	ProductVersionMS uint32
	ProductVersionLS uint32
	FileFlagsMask    uint32
	FileFlags        uint32
	FileOS           uint32
	FileType         uint32
	FileSubtype      uint32
	FileDateMS       uint32
	FileDateLS       uint32
}

// ReadVersion reads the FileVersion resource of a PE executable.
func ReadVersion(path string) (Version, bool) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return Version{}, false
	}
	size, _, _ := procGetFileVersionInfoSizeW.Call(uintptr(unsafe.Pointer(name)), 0)
	if size == 0 {
		return Version{}, false
	}
	buffer := make([]byte, size)
	if result, _, _ := procGetFileVersionInfoW.Call(uintptr(unsafe.Pointer(name)), 0, uintptr(size), uintptr(unsafe.Pointer(&buffer[0]))); result == 0 {
		return Version{}, false
	}
	root, err := windows.UTF16PtrFromString(`\`)
	if err != nil {
		return Version{}, false
	}
	var info *fixedFileInfo
	var length uint32
	if result, _, _ := procVerQueryValueW.Call(
		uintptr(unsafe.Pointer(&buffer[0])),
		uintptr(unsafe.Pointer(root)),
		uintptr(unsafe.Pointer(&info)),
		uintptr(unsafe.Pointer(&length)),
	); result == 0 || info == nil || length == 0 {
		return Version{}, false
	}
	if info.Signature != vsFixedFileInfoSignature {
		return Version{}, false
	}
	raw := itoa(int(info.FileVersionMS>>16)) + "." + itoa(int(info.FileVersionMS&0xFFFF)) + "." +
		itoa(int(info.FileVersionLS>>16)) + "." + itoa(int(info.FileVersionLS&0xFFFF))
	return ParseVersion(raw)
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	var digits [12]byte
	index := len(digits)
	for value > 0 {
		index--
		digits[index] = byte('0' + value%10)
		value /= 10
	}
	return string(digits[index:])
}

// registryInstalls lists ageServer installations recorded by its uninstaller.
func registryInstalls() []string {
	roots := []struct {
		key  registry.Key
		path string
		view uint32
	}{
		{registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`, registry.WOW64_64KEY},
		{registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`, registry.WOW64_32KEY},
		{registry.CURRENT_USER, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`, 0},
	}
	var found []string
	for _, root := range roots {
		key, err := registry.OpenKey(root.key, root.path, registry.ENUMERATE_SUB_KEYS|root.view)
		if err != nil {
			continue
		}
		names, err := key.ReadSubKeyNames(-1)
		_ = key.Close()
		if err != nil {
			continue
		}
		for _, name := range names {
			entry, err := registry.OpenKey(root.key, root.path+`\`+name, registry.QUERY_VALUE|root.view)
			if err != nil {
				continue
			}
			display, _, _ := entry.GetStringValue("DisplayName")
			location, _, _ := entry.GetStringValue("InstallLocation")
			_ = entry.Close()
			if location == "" {
				continue
			}
			lower := strings.ToLower(display)
			if strings.Contains(lower, "ageserver") || strings.Contains(lower, "age server") {
				found = append(found, location)
			}
		}
	}
	return found
}
