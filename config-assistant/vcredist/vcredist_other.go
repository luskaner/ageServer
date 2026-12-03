//go:build !windows

package vcredist

import "errors"

// readInstalled has no answer outside Windows: the runtime is a Windows
// component, and a Unix target is not checked from here.
func readInstalled() (bool, string, error) {
	return false, "", nil
}

// RunInstaller has nothing to run outside Windows.
func RunInstaller(string) error {
	return errors.New("the Visual C++ Redistributable installer only runs on Windows")
}
