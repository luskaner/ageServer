package verify

import (
	"bytes"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/luskaner/ageServer/config-assistant/internal/companion"
)

func TestEmbeddedKeyMatchesCompanionRoot(t *testing.T) {
	embedded, err := KeyFile()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(companion.Checkout(), "release_public.key")
	root, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		t.Skipf("%s does not exist; the companion checkout is not beside this repository", path)
	}
	if err != nil {
		t.Fatalf("read the companion's release_public.key: %v", err)
	}
	if !bytes.Equal(embedded, root) {
		t.Fatal("the embedded release_public.key differs from the companion's copy")
	}
}

func TestKeyRingFingerprint(t *testing.T) {
	keys, err := KeyRing()
	if err != nil {
		t.Fatal(err)
	}
	found := make(map[string]bool, len(keys))
	for _, key := range keys {
		found[Fingerprint(key)] = true
	}
	for _, want := range []string{ExpectedFingerprint, CompanionFingerprint} {
		if !found[want] {
			t.Fatalf("fingerprint %s missing from %v", want, found)
		}
	}
}

func TestSignatureOfAnotherKeyIsRejected(t *testing.T) {
	key, err := openpgp.NewEntity("test", "", "test@example.com", nil)
	if err != nil {
		t.Fatal(err)
	}
	content := []byte("abc  file.zip\n")
	var signed bytes.Buffer
	if err := openpgp.DetachSign(&signed, key, bytes.NewReader(content), nil); err != nil {
		t.Fatal(err)
	}
	err = VerifyDetachedSignature(content, signed.Bytes())
	if err == nil {
		t.Fatal("a signature from another key must not verify")
	}
	issuer := SignatureIssuer(signed.Bytes())
	if issuer == "" {
		t.Fatal("the signature carries no issuer to report")
	}
	if !strings.Contains(err.Error(), issuer) {
		t.Fatalf("the error does not name the signing key %s: %v", issuer, err)
	}
}

// TestCompanionReleaseSignature checks a real detached signature published by
// v1.5.0.0. That release was signed with the signing subkey of the companion
// key, not with the current key its tag publishes, which is why the bundle
// carries both keys.
func TestCompanionReleaseSignature(t *testing.T) {
	checksums, err := os.ReadFile(filepath.Join("testdata", "ageServerLauncherCompanion_checksums_release_v1.5.0.0.txt"))
	if err != nil {
		t.Fatal(err)
	}
	signature, err := os.ReadFile(filepath.Join("testdata", "ageServerLauncherCompanion_checksums_release_v1.5.0.0.txt.sig"))
	if err != nil {
		t.Fatal(err)
	}
	if issuer := SignatureIssuer(signature); issuer != CompanionSigningFingerprint {
		t.Fatalf("signature issuer %s, want %s", issuer, CompanionSigningFingerprint)
	}
	if err := VerifyDetachedSignature(checksums, signature); err != nil {
		t.Fatalf("the v1.5.0.0 checksum signature does not verify: %v", err)
	}
}

func TestSignatureIsRejectedWhenTheContentChanges(t *testing.T) {
	// The real signature cannot be produced here (the private key is the
	// release's), so the test checks that nothing accidentally verifies.
	if err := VerifyDetachedSignature([]byte("abc  file.zip\n"), []byte("not a signature")); err == nil {
		t.Fatal("garbage must not verify")
	}
	if issuer := SignatureIssuer([]byte("not a signature")); issuer != "" {
		t.Fatalf("garbage reports issuer %q", issuer)
	}
}

func TestParseChecksums(t *testing.T) {
	hash := strings.Repeat("a1", 32)
	utf8 := []byte("# comment\r\n" + hash + "  ageServerLauncherCompanion_full_release_v1.2.3.4.zip\r\n" +
		strings.Repeat("b2", 32) + " *other.zip\n")
	hashes, err := ParseChecksums(utf8)
	if err != nil {
		t.Fatal(err)
	}
	if hashes["ageServerLauncherCompanion_full_release_v1.2.3.4.zip"] != hash {
		t.Fatalf("missing zip hash: %v", hashes)
	}
	if hashes["other.zip"] != strings.Repeat("b2", 32) {
		t.Fatalf("binary-mode marker was not stripped: %v", hashes)
	}

	// The same file written by PowerShell 5.1 as UTF-16LE with a BOM.
	utf16 := []byte{0xFF, 0xFE}
	for _, r := range []rune(string(utf8)) {
		utf16 = append(utf16, byte(r), byte(r>>8))
	}
	decoded, err := ParseChecksums(utf16)
	if err != nil {
		t.Fatalf("UTF-16LE: %v", err)
	}
	if decoded["other.zip"] != strings.Repeat("b2", 32) {
		t.Fatalf("UTF-16LE hashes differ: %v", decoded)
	}

	bom := append([]byte{0xEF, 0xBB, 0xBF}, []byte(hash+"  x.zip\n")...)
	if _, err := ParseChecksums(bom); err != nil {
		t.Fatalf("UTF-8 BOM: %v", err)
	}
}

func TestParseChecksumsRejectsMalformed(t *testing.T) {
	for _, content := range []string{
		"",
		"not-a-hash file.zip\n",
		strings.Repeat("a1", 32) + "\n",
		strings.Repeat("z", 64) + " file.zip\n",
	} {
		if _, err := ParseChecksums([]byte(content)); err == nil {
			t.Fatalf("accepted %q", content)
		}
	}
}

func TestCheckFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "archive.zip")
	if err := os.WriteFile(path, []byte("content"), 0o644); err != nil {
		t.Fatal(err)
	}
	sum, err := SHA256File(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(sum) != 64 {
		t.Fatalf("hash %q", sum)
	}
	if _, err := hex.DecodeString(sum); err != nil {
		t.Fatal(err)
	}
	hashes := map[string]string{"archive.zip": sum}
	if err := CheckFile(path, hashes); err != nil {
		t.Fatal(err)
	}
	hashes["archive.zip"] = strings.Repeat("0", 64)
	if err := CheckFile(path, hashes); err == nil {
		t.Fatal("a different hash must fail")
	}
	if err := CheckFile(path, map[string]string{}); err == nil {
		t.Fatal("a file the list does not name must fail")
	}
}
