//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

var (
	versionDLL                  = syscall.NewLazyDLL("version.dll")
	procGetFileVersionInfoSizeW = versionDLL.NewProc("GetFileVersionInfoSizeW")
	procGetFileVersionInfoW     = versionDLL.NewProc("GetFileVersionInfoW")
	procVerQueryValueW          = versionDLL.NewProc("VerQueryValueW")
)

const vsFixedFileInfoSignature = 0xFEEF04BD

// fixedFileInfo mirrors VS_FIXEDFILEINFO. Only the signature and version
// fields are read.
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

// readFileVersion reads the FileVersion resource of a PE executable.
func readFileVersion(path string) (string, bool) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return "", false
	}
	size, _, _ := procGetFileVersionInfoSizeW.Call(uintptr(unsafe.Pointer(name)), 0)
	if size == 0 {
		return "", false
	}
	buffer := make([]byte, size)
	if result, _, _ := procGetFileVersionInfoW.Call(
		uintptr(unsafe.Pointer(name)),
		0,
		uintptr(size),
		uintptr(unsafe.Pointer(&buffer[0])),
	); result == 0 {
		return "", false
	}
	root, err := syscall.UTF16PtrFromString(`\`)
	if err != nil {
		return "", false
	}
	var info *fixedFileInfo
	var length uint32
	if result, _, _ := procVerQueryValueW.Call(
		uintptr(unsafe.Pointer(&buffer[0])),
		uintptr(unsafe.Pointer(root)),
		uintptr(unsafe.Pointer(&info)),
		uintptr(unsafe.Pointer(&length)),
	); result == 0 || info == nil || length == 0 {
		return "", false
	}
	if info.Signature != vsFixedFileInfoSignature {
		return "", false
	}
	return fileVersionString(info.FileVersionMS, info.FileVersionLS), true
}
