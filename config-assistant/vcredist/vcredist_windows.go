//go:build windows

package vcredist

import (
	"errors"
	"fmt"
	"strings"

	commonExecutor "github.com/luskaner/ageServer/common/executor/exec"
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

// RunInstaller starts the installer with elevation through the shared
// executor and waits for it to finish, so the caller can read the resulting
// runtime state. It is only called after the window asked: installing a system
// component is never silent, and the caller has the alternative of keeping the
// file for the user to run later.
func RunInstaller(path string) error {
	result := commonExecutor.Options{
		File:       path,
		AsAdmin:    true,
		Wait:       true,
		ExitCode:   true,
		GUI:        true,
		ShowWindow: true,
		Args:       []string{"/install", "/passive", "/norestart"},
	}.Exec()
	if result.Err != nil {
		return fmt.Errorf("start the redistributable installer: %w", result.Err)
	}
	// 3010 means the install succeeded and Windows asks for a restart; 1638
	// means a newer runtime is already installed.
	if result.ExitCode != 0 && result.ExitCode != 3010 && result.ExitCode != 1638 {
		return fmt.Errorf("the redistributable installer exited with code %d", result.ExitCode)
	}
	return nil
}
