package cmdUtils

import (
	"testing"

	"github.com/luskaner/ageServer/common/game"
)

func TestKeyCertDoWUsesCASignedCert(t *testing.T) {
	orig := certificatePairs
	defer func() { certificatePairs = orig }()

	certificatePairs = func(string) (bool, string, string, string, string, string) {
		return true, "/ca/cert.pem", "/ca/key.pem", "/ca/ca.pem", "/self/cert.pem", "/self/key.pem"
	}

	certFile, keyFile, err := keyCert("/unused", game.DoW)
	if err != nil {
		t.Fatalf("keyCert(DoW) error: %v", err)
	}
	if certFile != "/ca/cert.pem" || keyFile != "/ca/key.pem" {
		t.Errorf("keyCert(DoW) = (%q, %q), want (/ca/cert.pem, /ca/key.pem)", certFile, keyFile)
	}
}
