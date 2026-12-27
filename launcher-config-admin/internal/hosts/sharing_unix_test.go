//go:build darwin || dragonfly || freebsd || illumos || linux || netbsd || openbsd || solaris

package hosts

import (
	"os"
	"syscall"
	"testing"
)

func TestSharingConflictUnix(t *testing.T) {
	for _, tt := range []struct {
		name string
		err  error
		want bool
	}{
		{"would block", syscall.EWOULDBLOCK, true},
		{"again", syscall.EAGAIN, true},
		{"wrapped would block", &os.PathError{Op: "flock", Path: "hosts", Err: syscall.EWOULDBLOCK}, true},
		{"access denied", syscall.EACCES, false},
		{"not exist", syscall.ENOENT, false},
		{"nil", nil, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := sharingConflict(tt.err); got != tt.want {
				t.Fatalf("sharingConflict(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
}
