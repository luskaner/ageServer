// Package verify checks the two proofs the release publishes: the OpenPGP
// signature of the checksum file and the SHA-256 hashes it lists.
//
// The public keys are embedded next to this file instead of read from the
// companion repository because go:embed cannot reach outside the module. A
// test compares the copy with the companion's release_public.key so the two
// cannot drift.
//
// The bundle carries the current ageLANServer release key and the companion
// release key. v1.5.0.0 was signed with the signing subkey of the companion
// key even though its tag publishes the current key; both keys are pinned so
// that release verifies without accepting an unknown key.
package verify

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf16"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
)

//go:embed release_public.key
var keyFiles embed.FS

const (
	// ExpectedFingerprint pins the current ageLANServer release key. The
	// signature check alone would accept any key an attacker swapped in; the
	// fingerprint is the part that has to come from outside the download.
	ExpectedFingerprint = "6D6F015DD8240FE510C9B0DD8E84B54547EBBA56"
	// CompanionFingerprint pins the companion release key, published at
	// v1.4.0.0. v1.5.0.0 was signed with its signing subkey.
	CompanionFingerprint = "8DA2EFEE04AEB09F68854D0BE2DC7E39EFBC3479"
	// CompanionSigningFingerprint is the subkey that signed v1.5.0.0.
	CompanionSigningFingerprint = "2F40AABC0DC4FCC410D84891E7E3E57AB53A9218"
)

// KeyFile is the embedded copy, exposed for the equality test with the
// repository root and for reporting the key the assistant trusts.
func KeyFile() ([]byte, error) {
	return keyFiles.ReadFile("release_public.key")
}

// KeyRing parses the embedded key and checks its fingerprint.
func KeyRing() (openpgp.EntityList, error) {
	armored, err := KeyFile()
	if err != nil {
		return nil, fmt.Errorf("read embedded release key: %w", err)
	}
	entities, err := openpgp.ReadArmoredKeyRing(bytes.NewReader(armored))
	if err != nil {
		return nil, fmt.Errorf("parse embedded release key: %w", err)
	}
	if len(entities) == 0 {
		return nil, errors.New("embedded release key holds no key")
	}
	found := make(map[string]bool, len(entities))
	names := make([]string, 0, len(entities))
	for _, entity := range entities {
		fingerprint := Fingerprint(entity)
		found[fingerprint] = true
		names = append(names, fingerprint)
	}
	for _, expected := range []string{ExpectedFingerprint, CompanionFingerprint} {
		if !found[expected] {
			return nil, fmt.Errorf("embedded release key has %s, expected both %s and %s",
				strings.Join(names, ", "), ExpectedFingerprint, CompanionFingerprint)
		}
	}
	return entities, nil
}

// Fingerprint formats the primary key fingerprint the way gpg prints it.
func Fingerprint(entity *openpgp.Entity) string {
	if entity == nil || entity.PrimaryKey == nil {
		return ""
	}
	return strings.ToUpper(hex.EncodeToString(entity.PrimaryKey.Fingerprint))
}

// Fingerprints lists every key in the embedded ring, for a support log.
func Fingerprints() ([]string, error) {
	keys, err := KeyRing()
	if err != nil {
		return nil, err
	}
	prints := make([]string, 0, len(keys))
	for _, entity := range keys {
		prints = append(prints, Fingerprint(entity))
	}
	return prints, nil
}

// VerifyDetachedSignature checks a detached signature of checksums against the
// embedded key. It is the first step of the release verification: the hashes
// mean nothing until the file that lists them is known to be ours.
func VerifyDetachedSignature(checksums []byte, signature []byte) error {
	keys, err := KeyRing()
	if err != nil {
		return err
	}
	signer, err := openpgp.CheckDetachedSignature(keys, bytes.NewReader(checksums), bytes.NewReader(signature), &packet.Config{})
	if err != nil {
		// Name the key that actually signed when it is not one of ours: it is
		// the difference between "the file was tampered with" and "the release
		// was signed with a key this build does not trust".
		if issuer := SignatureIssuer(signature); issuer != "" && !trustedKeys(keys)[issuer] {
			return fmt.Errorf("the checksum file signature was made by key %s, not a trusted release key (%s or %s): %w", issuer, ExpectedFingerprint, CompanionFingerprint, err)
		}
		return fmt.Errorf("the checksum file signature does not verify with a release key (%s or %s): %w", ExpectedFingerprint, CompanionFingerprint, err)
	}
	if signer == nil {
		return errors.New("the checksum file signature does not name a signer")
	}
	return nil
}

// SignatureIssuer names the key that produced a detached signature, for
// diagnostics when it is not the release key. It returns the full fingerprint
// when the signature carries one, and the 16-digit key id otherwise.
func SignatureIssuer(signature []byte) string {
	reader := packet.NewReader(bytes.NewReader(signature))
	for {
		next, err := reader.Next()
		if err != nil {
			return ""
		}
		sig, ok := next.(*packet.Signature)
		if !ok {
			continue
		}
		if len(sig.IssuerFingerprint) > 0 {
			return strings.ToUpper(hex.EncodeToString(sig.IssuerFingerprint))
		}
		if sig.IssuerKeyId != nil {
			return fmt.Sprintf("%016X", *sig.IssuerKeyId)
		}
		return ""
	}
}

// trustedKeys collects the fingerprints and key ids of the embedded ring,
// subkeys included, so a signature that failed for another reason is not
// blamed on the wrong key.
func trustedKeys(keys openpgp.EntityList) map[string]bool {
	trusted := make(map[string]bool)
	add := func(fingerprint []byte) {
		if len(fingerprint) == 0 {
			return
		}
		full := strings.ToUpper(hex.EncodeToString(fingerprint))
		trusted[full] = true
		if len(full) >= 16 {
			trusted[full[len(full)-16:]] = true
		}
	}
	for _, entity := range keys {
		if entity.PrimaryKey != nil {
			add(entity.PrimaryKey.Fingerprint)
		}
		for _, subkey := range entity.Subkeys {
			if subkey.PublicKey != nil {
				add(subkey.PublicKey.Fingerprint)
			}
		}
	}
	return trusted
}

// ParseChecksums reads the `sha256  name` lines of a checksum file.
//
// PowerShell 5.1 writes UTF-16LE when asked for a text file, and other tools
// add a BOM or a binary-mode marker, so the parser accepts all of them instead
// of demanding the exact bytes our workflow produces.
func ParseChecksums(content []byte) (map[string]string, error) {
	text, err := decodeText(content)
	if err != nil {
		return nil, err
	}
	hashes := make(map[string]string)
	for number, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return nil, fmt.Errorf("checksum line %d is not '<hash> <file>': %q", number+1, line)
		}
		hash := strings.ToLower(fields[0])
		if len(hash) != sha256.Size*2 {
			return nil, fmt.Errorf("checksum line %d has a %d-character hash, want %d", number+1, len(hash), sha256.Size*2)
		}
		if _, err := hex.DecodeString(hash); err != nil {
			return nil, fmt.Errorf("checksum line %d has an invalid hash: %w", number+1, err)
		}
		// sha256sum writes a '*' before the name in binary mode.
		name := strings.TrimPrefix(strings.Join(fields[1:], " "), "*")
		if name == "" {
			return nil, fmt.Errorf("checksum line %d has no file name", number+1)
		}
		hashes[name] = hash
	}
	if len(hashes) == 0 {
		return nil, errors.New("the checksum file lists no files")
	}
	return hashes, nil
}

// decodeText strips a UTF-8 BOM or decodes UTF-16LE, and rejects the rest.
func decodeText(content []byte) (string, error) {
	switch {
	case len(content) >= 3 && content[0] == 0xEF && content[1] == 0xBB && content[2] == 0xBF:
		return string(content[3:]), nil
	case len(content) >= 2 && content[0] == 0xFF && content[1] == 0xFE:
		payload := content[2:]
		if len(payload)%2 != 0 {
			return "", errors.New("the checksum file is truncated UTF-16LE")
		}
		units := make([]uint16, len(payload)/2)
		for index := range units {
			units[index] = uint16(payload[2*index]) | uint16(payload[2*index+1])<<8
		}
		return string(utf16.Decode(units)), nil
	case len(content) >= 2 && content[0] == 0xFE && content[1] == 0xFF:
		return "", errors.New("the checksum file is UTF-16BE, which the release never produces")
	default:
		return string(content), nil
	}
}

// SHA256File hashes a file without loading it into memory.
func SHA256File(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = file.Close() }()
	sum := sha256.New()
	if _, err := io.Copy(sum, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

// CheckFile compares a file with the hash a checksum file lists for it. The
// name is matched by base name so a file downloaded into the cache under the
// same name verifies no matter where it was saved.
func CheckFile(path string, hashes map[string]string) error {
	base := baseName(path)
	want, ok := hashes[base]
	if !ok {
		return fmt.Errorf("the checksum file does not list %s", base)
	}
	got, err := SHA256File(path)
	if err != nil {
		return fmt.Errorf("hash %s: %w", base, err)
	}
	if !strings.EqualFold(got, want) {
		return fmt.Errorf("%s has SHA-256 %s, the signed list says %s", base, got, want)
	}
	return nil
}

// baseName accepts both slash styles so a checksum file produced on Windows
// (where the workflow writes backslashes in the path) still matches.
func baseName(path string) string {
	path = strings.ReplaceAll(path, `\`, "/")
	if index := strings.LastIndex(path, "/"); index >= 0 {
		return path[index+1:]
	}
	return path
}
