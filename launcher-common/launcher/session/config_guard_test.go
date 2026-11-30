package session

import (
	"context"
	"errors"
	"testing"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/common/fileLock"
	"github.com/luskaner/ageServer/launcher-common/launcher"
	"github.com/spf13/pflag"
)

// exclusivePidLocker is a pid lock that can only be taken once: a second Lock
// while it is held fails, exactly like a real one owned by a live process.
type exclusivePidLocker struct {
	held bool
}

func (l *exclusivePidLocker) Lock() error {
	if l.held {
		return fileLock.ErrAlreadyRunning
	}
	l.held = true
	return nil
}

func (l *exclusivePidLocker) Unlock() error {
	l.held = false
	return nil
}

// TestRunReleasesPidLockWhenConfigFails is the two-run case: the first run
// cannot load its configuration and must return the parse code, and it must also
// have released the pid lock, or the second run would stop at ErrPidLock before
// reaching the log. The guard runs before the deferred teardown that usually
// releases the lock is installed, so this is the only way to observe it.
func TestRunReleasesPidLockWhenConfigFails(t *testing.T) {
	locker := &exclusivePidLocker{}
	configCalls := 0
	restore := applyOverrides(t, runRootOverrides{
		gameId:        "age2",
		gameSupported: true,
		newPidLock:    func() fileLock.Locker { return locker },
		cfg: func() *launcher.Configuration {
			configCalls++
			if configCalls == 1 {
				return nil
			}
			return validLauncherConfig()
		},
		// The second run stops here, right after taking the lock: reaching this
		// point at all is what proves the first run let it go.
		openLog: errors.New("stop after the lock"),
	})
	defer restore()

	err, exitCode := Run(context.Background(), pflag.NewFlagSet("test", pflag.ContinueOnError))
	if exitCode != common.ErrConfigParse {
		t.Fatalf("first run: exit code = %d, want %d", exitCode, common.ErrConfigParse)
	}
	if err == nil {
		t.Fatal("first run returned no error")
	}
	if locker.held {
		t.Fatal("first run left the pid lock taken")
	}

	_, exitCode = Run(context.Background(), pflag.NewFlagSet("test", pflag.ContinueOnError))
	if exitCode == common.ErrPidLock {
		t.Fatal("second run could not take the pid lock the first run left behind")
	}
	if exitCode != common.ErrFileLog {
		t.Fatalf("second run: exit code = %d, want %d", exitCode, common.ErrFileLog)
	}
}
