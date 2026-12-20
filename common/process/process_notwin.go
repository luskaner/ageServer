//go:build !windows

// This file provides FindProcess and FindProcessWithStartTime for all non-Windows systems.
// It relies on GetProcessStartTime being defined in platform-specific files:
//   - process_linux.go for Linux
//   - process_darwin.go for Darwin
//   - process_other.go for other Unix systems (fallback)

package process

import (
	"errors"
	"io/fs"
	"os"

	"golang.org/x/sys/unix"
)

func FindProcess(pid int) (proc *os.Process, err error) {
	return FindProcessWithStartTime(pid, 0)
}

func FindProcessWithStartTime(pid int, expectedStartTime int64) (proc *os.Process, err error) {
	proc, err = os.FindProcess(pid)
	if err != nil {
		return
	}
	var alive, permitted bool
	if err, alive, permitted = status(proc); err != nil {
		proc = nil
		return
	}
	if !alive {
		// The PID is gone: a clean "not running" answer, not an error.
		proc = nil
		return
	}
	if !permitted {
		err = nil
	}
	if expectedStartTime != 0 {
		actualStartTime, startErr := GetProcessStartTime(pid)
		if startErr != nil {
			if errors.Is(startErr, unix.EPERM) {
				// Process exists but we can't validate start time due to permissions
				// Treat as valid since Signal(0) already confirmed existence
				return
			}
			if errors.Is(startErr, os.ErrProcessDone) || errors.Is(startErr, unix.ESRCH) || errors.Is(startErr, fs.ErrNotExist) {
				// The process exited between the existence check and the start
				// time lookup: absence, same as the check above.
				proc = nil
				err = nil
				return
			}
			proc = nil
			err = startErr
			return
		}
		if actualStartTime != expectedStartTime {
			proc = nil
			err = ErrStartTimeMismatch
			return
		}
	}
	return
}

// On this platform os.Process.Signal(os.Interrupt) works, so KillProc may try to
// be polite before resorting to Kill.
const platformSupportsGracefulSignal = true
