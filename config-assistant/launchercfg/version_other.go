//go:build !windows

package launchercfg

// ReadVersion has no portable answer: the version lives in a Windows PE
// resource, and the launcher whose document is edited usually runs on another
// machine anyway. The window asks the user instead and treats an unanswered
// launcher as too old for the optional arguments.
func ReadVersion(string) (Version, bool) {
	return Version{}, false
}

// registryInstalls has no equivalent here.
func registryInstalls() []string {
	return nil
}
