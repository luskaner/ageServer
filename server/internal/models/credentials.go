package models

import (
	"crypto/sha256"
	"encoding/base64"
	"net/url"
	"strings"
	"time"

	i "github.com/luskaner/ageServer/server/internal"
)

const credentialsExpiry = time.Minute * 5

func generateSignature() string {
	b := make([]byte, 32)
	i.WithRng(func(rand *i.RandReader) {
		for j := range len(b) {
			b[j] = byte(rand.UintN(256))
		}
	})
	hash := sha256.Sum256(b)
	return base64.StdEncoding.EncodeToString(hash[:])
}

type credentialKey = string

// CredentialValue is what a cloud-file credential binds to its signature: the
// blob key it was issued for and the operation scope (the SAS sp) it may be
// used for. The scope is bound at issuance (GHSA-hr2j-6m95-qwcj) because the
// signature does not cover the client-supplied sp query parameter: without
// this, a download credential could be replayed as an upload to the same key
// and vice versa.
type CredentialValue struct {
	Key   string
	Scope string
}

const (
	// ScopeDownload is the SAS sp of a read credential.
	ScopeDownload = "r"
	// ScopeUpload is the SAS sp of a write credential.
	ScopeUpload = "cw"
)

// AllowsDownload reports whether the credential scope permits reading the blob.
func (v *CredentialValue) AllowsDownload() bool {
	return v != nil && strings.ContainsRune(v.Scope, 'r')
}

// AllowsUpload reports whether the credential scope permits writing the blob.
func (v *CredentialValue) AllowsUpload() bool {
	return v != nil && (strings.ContainsRune(v.Scope, 'c') || strings.ContainsRune(v.Scope, 'w'))
}

type credentialValue = CredentialValue
type Credentials = *BaseSessions[credentialKey, credentialValue]
type Credential = *BaseSession[credentialKey, credentialValue]

func NewCredentials() Credentials {
	return NewBaseSessions[credentialKey, credentialValue](credentialsExpiry)
}

// CreateCredential issues a credential for key bound to the given operation
// scope. A nil key issues a credential that matches no blob.
func CreateCredential(creds Credentials, key *string, scope string) Credential {
	var value *credentialValue
	if key != nil {
		value = &credentialValue{Key: *key, Scope: scope}
	}
	return creds.CreateSession(generateSignature, value)
}

// CredentialExpiry is when a credential issued now would expire. Callers that
// answer without issuing one still report the same shape.
func CredentialExpiry() time.Time {
	return time.Now().Add(credentialsExpiry)
}

// SasQuery composes the SAS query the client appends to a cloud file URL.
// scope is "cw" to upload and "r" to download.
func SasQuery(id string, expiry time.Time, version, scope string) string {
	return "sig=" + url.QueryEscape(id) +
		"&se=" + url.QueryEscape(expiry.UTC().Format(time.RFC3339)) +
		"&sv=" + url.QueryEscape(version) +
		"&sp=" + scope + "&sr=b"
}
