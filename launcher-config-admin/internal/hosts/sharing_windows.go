package hosts

import (
	"errors"
	"syscall"
)

func sharingConflict(err error) bool {
	const (
		sharingViolation syscall.Errno = 32 // ERROR_SHARING_VIOLATION
		lockViolation    syscall.Errno = 33 // ERROR_LOCK_VIOLATION
	)
	return errors.Is(err, sharingViolation) || errors.Is(err, lockViolation)
}
