package process

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/luskaner/ageServer/common"
)

const PidFileSize = 16 // uint64 PID + uint64 StartTime

var waitDuration = 3 * time.Second

var osTempDirFn = os.TempDir
var osStatFn = os.Stat
var osReadFileFn = os.ReadFile
var osRemoveFn = os.Remove
var waitForProcessFn = WaitForProcess
var killProcFn = KillProc
var processFn = Process
var findProcessWithStartTimeFn = FindProcessWithStartTime
var procSignalFn = func(p *os.Process, sig os.Signal) error { return p.Signal(sig) }
var procKillFn = func(p *os.Process) error { return p.Kill() }
var filepathAbsFn = filepath.Abs

// PidPaths returns the candidate pid file locations for an executable, in the
// order a lock tries them: the temp folder first, then the executable's own.
//
// The temp candidate is keyed on the base name, so it does not care how the
// caller spells the path. The exe-dir candidate used to be filepath.Dir of
// whatever the caller happened to pass, which does care, and the callers
// disagree: every binary chdirs to its own directory on startup
// (common.ChdirToExe), so a process already sitting in bin/ passes the bare
// "config-admin-agent.exe" while the launcher, one level up, passes
// "bin\config-admin-agent.exe". Those resolved to bin\ and bin\bin\ for the same
// file, so whenever the temp location was unavailable two callers could look at
// two different pid files and each conclude the other process was not running.
//
// Resolving to an absolute path first anchors the candidate to the target's
// real directory whatever the current working directory is. PidLock takes the
// first candidate it can write (see common/fileLock.openPidFile), because a
// candidate whose file it cannot write is not a lock it can hold.
func PidPaths(exePath string) (paths []string) {
	name := common.Name + "-" + filepath.Base(exePath) + ".pid"
	tmp := osTempDirFn()
	if tmp != "" {
		if d, e := osStatFn(tmp); e == nil && d.IsDir() {
			paths = append(paths, filepath.Join(tmp, name))
		}
	}
	dir := filepath.Dir(exePath)
	if abs, e := filepathAbsFn(exePath); e == nil {
		dir = filepath.Dir(abs)
	}
	paths = append(paths, filepath.Join(dir, name))
	return
}

// ErrStartTimeMismatch means the pid written in a pid file is alive but was not
// started at the time recorded next to it, so the process the file describes is
// provably gone and the file is an orphan.
//
// It is a sentinel because it is the one lookup failure that IS evidence of
// absence: every other error (a denied OpenProcess, an unreadable stat, a
// platform call that failed) says nothing about the process, so a caller such as
// Process must not treat it as one.
var ErrStartTimeMismatch = errors.New("process start time mismatch")

func Process(exe string) (pidPath string, proc *os.Process, err error) {
	pidPaths := PidPaths(exe)
	// inconclusive is the first candidate whose payload could not be turned into
	// a verdict: its start time could not be obtained, so neither "the process is
	// gone" nor "it is running" can be concluded from it. The other candidates
	// are still looked at (one of them may prove the process alive), and if none
	// does the file is left where it is and the error is reported as what it is:
	// "unknown", never "dead".
	var inconclusiveErr error
	var inconclusivePath string
	for _, candidate := range pidPaths {
		var data []byte
		var localErr error
		data, localErr = osReadFileFn(candidate)
		if localErr != nil {
			continue
		}
		if len(data) != PidFileSize {
			// A file whose length is not PidFileSize is not evidence of an
			// orphan, and deleting it here raced whoever legitimately owns it.
			// A process that has just created its pid file and not yet written
			// the payload is indistinguishable from a corrupted one, and the
			// file cannot be created and filled atomically with a plain open.
			//
			// On Windows the delete failed while the owner held it open and the
			// error was swallowed, so nothing happened. On Unix it succeeded and
			// unlinked the file out from under the PidLock that was about to be
			// taken on it: the owner kept writing to the orphaned inode while
			// the path was gone, and the next instance created a second pid
			// file and took the lock on that one. Both processes then held "the"
			// pid lock, so ErrAlreadyRunning never fired.
			//
			// Leaving the file is safe. A payload nobody can parse cannot make a
			// live process look like it is running, and the next PidLock
			// rewrites it in place.
			continue
		}
		pid := int(binary.LittleEndian.Uint64(data[0:8]))
		startTime := int64(binary.LittleEndian.Uint64(data[8:16]))
		var found *os.Process
		var findErr error
		found, findErr = findProcessWithStartTimeFn(pid, startTime)
		if found != nil {
			return candidate, found, nil
		}
		if findErr != nil && !errors.Is(findErr, ErrStartTimeMismatch) && !errors.Is(findErr, os.ErrProcessDone) {
			// A transient failure (the start time could not be read: no access to
			// the process, an I/O error) proves nothing about the process, so it
			// is neither an orphan nor a live one. Deleting the file here made a
			// live agent look dead and unlinked the file the owner was about to
			// lock; keeping it costs nothing, because the next PidLock rewrites
			// it in place.
			if inconclusiveErr == nil {
				inconclusiveErr = findErr
				inconclusivePath = candidate
			}
			continue
		}
		// Proven absence: the process does not exist (no entry at all, and no
		// error) or it exists with another start time (ErrStartTimeMismatch).
		// Only then is the file an orphan, and only then is deleting it safe.
		// Error ignored: file may have been removed by a concurrent process
		// (race condition).
		_ = osRemoveFn(candidate)
	}
	if inconclusiveErr != nil {
		return inconclusivePath, nil, inconclusiveErr
	}
	pidPath = pidPaths[0]
	return
}

func KillPidProc(pidPath string, proc *os.Process) (err error) {
	err = killProcFn(proc)
	if err != nil {
		return
	}
	if _, err = osStatFn(pidPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			err = nil
		}
		return err
	}
	return osRemoveFn(pidPath)
}

// ErrKillTimeout means the process was told to terminate but had not exited
// within waitDuration.
var ErrKillTimeout = errors.New("timeout waiting for the process to exit")

// supportsGracefulSignal is false on Windows, where os.Process.Signal only
// accepts os.Kill. Sending os.Interrupt always fails there with "not supported",
// so the graceful branch in KillProc could never run and its error was silently
// discarded, making the function look like it tried to be polite when it had not.
// A package var so tests can exercise the branch explicitly on any platform.
var supportsGracefulSignal = platformSupportsGracefulSignal

func KillProc(proc *os.Process) (err error) {
	if supportsGracefulSignal {
		if err = procSignalFn(proc, os.Interrupt); err == nil && waitForProcessFn(proc, &waitDuration) {
			return
		}
	}
	err = procKillFn(proc)
	if err != nil {
		return
	}
	if !waitForProcessFn(proc, &waitDuration) {
		err = ErrKillTimeout
	}
	return
}

func Kill(exe string) error {
	pidPath, proc, err := processFn(exe)
	if err != nil {
		return err
	} else if proc != nil {
		return KillPidProc(pidPath, proc)
	}
	return nil
}
