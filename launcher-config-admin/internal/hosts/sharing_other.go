//go:build !windows

package hosts

func sharingConflict(error) bool { return false }
