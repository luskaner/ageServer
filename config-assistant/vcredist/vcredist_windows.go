//go:build windows

package vcredist

import (
	"errors"
	"fmt"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// readInstalled reads Installed and Version from the runtime's key. The x64
// entry is the one used on ARM64 too, through emulation.
func readInstalled() (bool, string, error) {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, RegistryKey, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return false, "", nil
		}
		return false, "", fmt.Errorf("read %s: %w", RegistryKey, err)
	}
	defer func() { _ = key.Close() }()
	installed, _, err := key.GetIntegerValue("Installed")
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return false, "", fmt.Errorf("read Installed: %w", err)
	}
	version, _, _ := key.GetStringValue("Version")
	return installed == 1, strings.TrimSpace(version), nil
}

var (
	shell32           = windows.NewLazySystemDLL("shell32.dll")
	procShellExecuteW = shell32.NewProc("ShellExecuteW")
)

const swShownormal = 1

// RunInstaller starts the installer with elevation and waits for the user's
// answer to the UAC prompt.
//
// It is only called after the window asked: installing a system component is
// never silent, and the caller has the alternative of keeping the file for the
// user to run later.
func RunInstaller(path string) error {
	verb, err := windows.UTF16PtrFromString("runas")
	if err != nil {
		return err
	}
	file, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	args, err := windows.UTF16PtrFromString("/install /passive /norestart")
	if err != nil {
		return err
	}
	result, _, callErr := procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(verb)),
		uintptr(unsafe.Pointer(file)),
		uintptr(unsafe.Pointer(args)),
		0,
		swShownormal,
	)
	if result <= 32 {
		if result == 5 {
			return errors.New("Windows refused the elevation request")
		}
		return fmt.Errorf("start the redistributable installer: %w", callErr)
	}
	return nil
}
