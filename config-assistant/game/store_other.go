//go:build !windows

package game

// storeInstalls has no Microsoft Store equivalent outside Windows.
func storeInstalls(string) []Found {
	return nil
}
