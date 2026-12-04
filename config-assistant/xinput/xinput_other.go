//go:build !windows

package xinput

// needed is never true outside Windows: xinput1_4.dll is a Windows component,
// and only the machine that will run the game can tell whether it needs the
// forwarder.
func needed() bool {
	return false
}
