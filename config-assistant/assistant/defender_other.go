//go:build !windows

package assistant

import "errors"

// defenderStatus is empty away from Windows: the welcome page only offers the
// exclusion when Defender is running.
func defenderStatus(folder string) DefenderInfo {
	return DefenderInfo{Folder: folder}
}

// addDefenderExclusion is never reached off Windows.
func addDefenderExclusion(folder string) error {
	return errors.New("Windows Defender is only available on Windows")
}
