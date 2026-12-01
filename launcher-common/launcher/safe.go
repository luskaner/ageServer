package launcher

// SafeModeNotice is the advisory a run writes when the server it ended up using
// is not in Safe mode. The server is the authority; the launcher only mirrors
// its mode, and it mirrors it as a line of the run rather than as a question:
// nothing depends on the answer, so blocking the launch to collect one would
// only delay it.
const SafeModeNotice = "The server is not running in Safe mode: achievements, challenges and avatar stats will be granted, and if you use the official launcher progress may not synchronize with it."

// SafeAppliesToClient reports whether the server's [Safe] mode applies to this
// client. mode is the announced value, or "" from a server that predates the
// field. Exceptions are not known to the launcher, so an official client is
// warned even when its account may be listed.
func SafeAppliesToClient(mode string, officialClient bool) bool {
	switch mode {
	case "true":
		return true
	case "false":
		return false
	case "auto":
		return officialClient
	default:
		return false
	}
}
