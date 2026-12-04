//go:build !windows

package xinput

import "errors"

// needed is never true outside Windows: xinput1_4.dll is a Windows component,
// and the copy has to come from the machine that will run the game.
func needed() bool {
	return false
}

// sourcePath has nothing to offer outside Windows.
func sourcePath() (string, error) {
	return "", errors.New("xinput1_4.dll can only be provided on Windows")
}
