//go:build linux

package wrapper

import (
	"crypto/x509"
	"testing"
)

// On Linux both wrappers are documented no-ops ("Must not be called" on the
// platforms where they would touch the user's ROOT store), so calling them for
// real asserts their no-op contract without touching any certificate store.
// On non-Linux platforms they delegate to the real cert store and have no seam
// to substitute, so any test there would mutate real machine state and is
// deliberately absent (the cmd package covers them through the
// removeUserCertsFn/addUserCertsFn doubles instead).
func TestWrapperLinuxNoOps(t *testing.T) {
	crts, err := RemoveUserCerts()
	if err != nil {
		t.Fatalf("RemoveUserCerts: unexpected error %v", err)
	}
	if crts != nil {
		t.Fatalf("RemoveUserCerts = %v, want no certificates", crts)
	}
	cert := &x509.Certificate{Raw: []byte("dummy")}
	if err := AddUserCerts([]*x509.Certificate{cert}); err != nil {
		t.Fatalf("AddUserCerts: unexpected error %v", err)
	}
	if err := AddUserCerts(nil); err != nil {
		t.Fatalf("AddUserCerts(nil): unexpected error %v", err)
	}
}
