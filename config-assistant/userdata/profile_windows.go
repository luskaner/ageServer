//go:build windows

package userdata

// steamProfile has no answer on a Windows host: the Linux Steam library of a
// Steam Deck or of another machine is not visible here, so the folder is typed
// by the user (or kept automatic for a Windows target).
func steamProfile(string) string {
	return ""
}
