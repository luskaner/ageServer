//go:build darwin || dragonfly || freebsd || illumos || linux || netbsd || openbsd || solaris

package hosts

import (
	"errors"
	"syscall"
)

// sharingConflict reports whether err is a transient lock contention.
// Unix files use advisory flock: opening never fails because another
// process holds the file, but flock(LOCK_EX|LOCK_NB) returns EWOULDBLOCK
// (EAGAIN) when a conflicting lock is held. Retrying briefly lets a
// reader that is about to release the file finish first.
func sharingConflict(err error) bool {
	return errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN)
}
