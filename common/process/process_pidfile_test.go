package process

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// A pid file that is empty or cannot be read is not an orphan: it is a file a
// starting process is still filling in, or one whose owner is alive and holds
// the lock. Deleting it used to unlink the path out from under that owner's
// PidLock (the next instance then created a second pid file and both ran), and
// every reader reported the live agent as dead. The file must survive the
// lookup untouched, and the result must be the inconclusive "not running, try
// again" state — err nil, proc nil — that a caller such as PidLock resolves by
// taking the lock and rewriting the file in place, never by declaring the
// process gone.
func TestProcessEmptyPidFileIsNotRemovedNorReportedDead(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "tracked-process.exe")
	// Only the exe-dir candidate: the temp one lives in the shared os.TempDir,
	// which no test here is allowed to touch.
	origTemp := osTempDirFn
	defer func() { osTempDirFn = origTemp }()
	osTempDirFn = func() string { return "" }
	pidPath := PidPaths(exe)[0]
	if err := os.WriteFile(pidPath, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	removals := 0
	origRemove := osRemoveFn
	origFind := findProcessWithStartTimeFn
	defer func() { osRemoveFn, findProcessWithStartTimeFn = origRemove, origFind }()
	osRemoveFn = func(string) error {
		removals++
		return nil
	}
	// An empty payload contains no pid: looking one up would mean the decision
	// was made from a file that was never read.
	findProcessWithStartTimeFn = func(int, int64) (*os.Process, error) {
		t.Error("the pid of an empty pid file was looked up")
		return nil, nil
	}

	gotPath, proc, err := Process(exe)

	if err != nil {
		t.Fatalf("an empty pid file must be inconclusive, not an error, got %v", err)
	}
	if proc != nil {
		t.Fatal("an empty pid file must not claim a live process")
	}
	if gotPath != pidPath {
		t.Fatalf("pidPath = %q, want %q", gotPath, pidPath)
	}
	if removals != 0 {
		t.Fatal("the empty pid file was removed")
	}
	if _, statErr := os.Stat(pidPath); statErr != nil {
		t.Fatalf("the pid file did not survive the lookup: %v", statErr)
	}
	data, err := os.ReadFile(pidPath)
	if err != nil || len(data) != 0 {
		t.Fatalf("the pid file was modified: %v, %d bytes", err, len(data))
	}
}

// A file that cannot be read at all is the same story: no evidence, no verdict,
// nothing deleted.
func TestProcessUnreadablePidFileIsNotRemoved(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "tracked-process.exe")
	origTemp := osTempDirFn
	defer func() { osTempDirFn = origTemp }()
	osTempDirFn = func() string { return "" }
	pidPath := PidPaths(exe)[0]
	if err := os.WriteFile(pidPath, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	removals := 0
	origRemove := osRemoveFn
	origRead := osReadFileFn
	defer func() { osRemoveFn, osReadFileFn = origRemove, origRead }()
	osRemoveFn = func(string) error {
		removals++
		return nil
	}
	osReadFileFn = func(string) ([]byte, error) { return nil, errors.New("unreadable") }

	_, proc, err := Process(exe)

	if err != nil {
		t.Fatalf("an unreadable pid file must be inconclusive, not an error, got %v", err)
	}
	if proc != nil {
		t.Fatal("an unreadable pid file must not claim a live process")
	}
	if removals != 0 {
		t.Fatal("the unreadable pid file was removed")
	}
	if _, statErr := os.Stat(pidPath); statErr != nil {
		t.Fatalf("the pid file did not survive the lookup: %v", statErr)
	}
}

// A pid file whose payload cannot be turned into a verdict is not an orphan
// either. The payload is complete (PidFileSize bytes), so the pid and the start
// time it records are readable — what fails is the lookup of that start time (a
// denied OpenProcess, an I/O error): a transient failure that says nothing about
// the process. Deleting the file on it made a live agent read as dead and
// unlinked the file its owner was about to lock, so the file must survive and
// the answer must be the inconclusive one: an error, never the "not running"
// (nil, nil) that every caller reports as "dead".
func TestProcessTransientStartTimeErrorKeepsPidFileAndIsNotDead(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "tracked-process.exe")
	// Only the exe-dir candidate, as in the empty-file test: the temp one lives
	// in the shared os.TempDir.
	origTemp := osTempDirFn
	defer func() { osTempDirFn = origTemp }()
	osTempDirFn = func() string { return "" }
	pidPath := PidPaths(exe)[0]
	data := make([]byte, PidFileSize)
	binary.LittleEndian.PutUint64(data[0:8], uint64(4242))
	binary.LittleEndian.PutUint64(data[8:16], uint64(999))
	if err := os.WriteFile(pidPath, data, 0o644); err != nil {
		t.Fatal(err)
	}

	transient := errors.New("access is denied: the start time cannot be read")
	removals := 0
	origRemove := osRemoveFn
	origFind := findProcessWithStartTimeFn
	defer func() { osRemoveFn, findProcessWithStartTimeFn = origRemove, origFind }()
	osRemoveFn = func(string) error {
		removals++
		return nil
	}
	findProcessWithStartTimeFn = func(int, int64) (*os.Process, error) {
		return nil, transient
	}

	gotPath, proc, err := Process(exe)

	if proc != nil {
		t.Fatal("a transient start time error must not claim a live process")
	}
	// "dead" is exactly err == nil && proc == nil for the callers that report the
	// state (launcher-common/launcher/ops/logger/log.go prints "dead" for it), so
	// the inconclusive answer has to be the error, and the one that was returned.
	if err == nil {
		t.Fatal(`a transient start time error must be inconclusive, not a clean "dead"`)
	}
	if !errors.Is(err, transient) {
		t.Fatalf("Process error = %v, want the transient error %v", err, transient)
	}
	if gotPath != pidPath {
		t.Fatalf("pidPath = %q, want the pid file that could not be inspected, %q", gotPath, pidPath)
	}
	if removals != 0 {
		t.Fatal("the pid file of a process that could not be inspected was removed")
	}
	if _, statErr := os.Stat(pidPath); statErr != nil {
		t.Fatalf("the pid file did not survive the lookup: %v", statErr)
	}
	survived, readErr := os.ReadFile(pidPath)
	if readErr != nil || !bytes.Equal(survived, data) {
		t.Fatalf("the pid file was modified: %v, %d bytes", readErr, len(survived))
	}
}

// os.ErrProcessDone is proof the recorded process is gone (Go returns it for a
// dead PID on Unix), so the file is an orphan and must be removed with a clean
// "not running" answer.
func TestProcessErrProcessDoneRemovesTheOrphan(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "finished.exe")
	origTemp := osTempDirFn
	defer func() { osTempDirFn = origTemp }()
	osTempDirFn = func() string { return "" }
	pidPath := PidPaths(exe)[0]
	data := make([]byte, PidFileSize)
	binary.LittleEndian.PutUint64(data[0:8], uint64(2_000_000_000))
	binary.LittleEndian.PutUint64(data[8:16], uint64(0))
	if err := os.WriteFile(pidPath, data, 0o644); err != nil {
		t.Fatal(err)
	}

	origFind := findProcessWithStartTimeFn
	defer func() { findProcessWithStartTimeFn = origFind }()
	findProcessWithStartTimeFn = func(int, int64) (*os.Process, error) {
		return nil, os.ErrProcessDone
	}

	_, proc, err := Process(exe)
	if err != nil {
		t.Fatalf("finished process must not produce an error, got %v", err)
	}
	if proc != nil {
		t.Fatal("finished process must not claim a live process")
	}
	if _, statErr := os.Stat(pidPath); !os.IsNotExist(statErr) {
		t.Fatalf("the orphan pid file was not removed: %v", statErr)
	}
}

// The other side of the boundary, pinned so the fix cannot be widened into
// "never delete anything": a start time that WAS obtained and does not match is
// proof that the recorded process is gone (the pid now belongs to another), so
// the file is an orphan, it is removed, and the answer is the clean "not
// running" state the stale-pid-file test already covers.
func TestProcessStartTimeMismatchRemovesTheOrphan(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "reused-pid.exe")
	origTemp := osTempDirFn
	defer func() { osTempDirFn = origTemp }()
	osTempDirFn = func() string { return "" }
	pidPath := PidPaths(exe)[0]
	data := make([]byte, PidFileSize)
	binary.LittleEndian.PutUint64(data[0:8], uint64(os.Getpid()))
	binary.LittleEndian.PutUint64(data[8:16], uint64(1))
	if err := os.WriteFile(pidPath, data, 0o644); err != nil {
		t.Fatal(err)
	}

	origFind := findProcessWithStartTimeFn
	defer func() { findProcessWithStartTimeFn = origFind }()
	findProcessWithStartTimeFn = func(int, int64) (*os.Process, error) {
		return nil, ErrStartTimeMismatch
	}

	_, proc, err := Process(exe)

	if err != nil {
		t.Fatalf("a proven mismatch must not produce an error, got %v", err)
	}
	if proc != nil {
		t.Fatal("a proven mismatch must not claim a live process")
	}
	if _, statErr := os.Stat(pidPath); !os.IsNotExist(statErr) {
		t.Fatalf("the orphan pid file was not removed: %v", statErr)
	}
}
