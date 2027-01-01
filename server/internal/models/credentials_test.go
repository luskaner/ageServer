package models

import (
	"testing"

	"github.com/luskaner/ageServer/server/internal"
)

func TestGenerateSignature(t *testing.T) {
	// Need to initialize rng first
	internal.InitializeRng(42)
	sig1 := generateSignature()
	sig2 := generateSignature()
	if sig1 == sig2 {
		t.Fatal("signatures should be different")
	}
	if len(sig1) == 0 {
		t.Fatal("empty signature")
	}
}

func TestNewCredentialsAndCreate(t *testing.T) {
	creds := NewCredentials()
	if creds == nil {
		t.Fatal("nil creds")
	}
	key := "testkey"
	cred := CreateCredential(creds, &key, ScopeDownload)
	if cred == nil {
		t.Fatal("nil cred")
	}
	data := cred.Data()
	if data == nil || data.Key != key || data.Scope != ScopeDownload {
		t.Fatalf("credential data = %+v, want key %q scope %q", data, key, ScopeDownload)
	}
	if !data.AllowsDownload() || data.AllowsUpload() {
		t.Fatal("download credential scope mismatch")
	}
	// Test with nil key
	cred2 := CreateCredential(creds, nil, ScopeUpload)
	if cred2 == nil {
		t.Fatal("nil cred2")
	}
	if cred2.Data() != nil {
		t.Fatal("nil-key credential should carry no data")
	}
}

func TestCredentialScopesAreNotInterchangeable(t *testing.T) {
	internal.InitializeRng(42)
	creds := NewCredentials()
	key := "replays/1/0/x.gz"
	upload := CreateCredential(creds, &key, ScopeUpload)
	download := CreateCredential(creds, &key, ScopeDownload)
	if !upload.Data().AllowsUpload() || upload.Data().AllowsDownload() {
		t.Fatal("upload credential should allow upload only")
	}
	if !download.Data().AllowsDownload() || download.Data().AllowsUpload() {
		t.Fatal("download credential should allow download only")
	}
	// Both credentials resolve through the store, each with its own scope.
	if got, ok := creds.Get(upload.Id()); !ok || !got.Data().AllowsUpload() {
		t.Fatal("upload credential did not resolve with its scope")
	}
	if got, ok := creds.Get(download.Id()); !ok || !got.Data().AllowsDownload() {
		t.Fatal("download credential did not resolve with its scope")
	}
}
