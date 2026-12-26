package models_test

import (
	"bytes"
	"crypto/rsa"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/models"
	"github.com/luskaner/ageServer/server/internal/routes/game/item"
)

// These drive the signItems handler from here, and not from its own package,
// because only this one can install a signing key.

func enableSigning(t *testing.T) {
	t.Helper()
	oldSign := i.SignConfigRuntime.Enabled
	i.SignConfigRuntime.Enabled = true
	t.Cleanup(func() { i.SignConfigRuntime.Enabled = oldSign })
}

func signItems(t *testing.T, query, body string) (result float64, signature string) {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/game/item/signItems"+query, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	item.SignItems(w, r)
	var arr i.A
	if err := json.Unmarshal(w.Body.Bytes(), &arr); err != nil {
		t.Fatalf("body %q is not a JSON array: %v", w.Body.String(), err)
	}
	if len(arr) != 2 {
		t.Fatalf("body = %v, want [result, signature]", arr)
	}
	return arr[0].(float64), arr[1].(string)
}

// signedDigest recovers the signed block with the public key, as the client
// does, and returns the bare SHA-512 digest at its tail.
func signedDigest(t *testing.T, key *rsa.PrivateKey, signature string) []byte {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(signature)
	if err != nil {
		t.Fatalf("base64: %v", err)
	}
	em := new(big.Int).Exp(new(big.Int).SetBytes(raw), big.NewInt(int64(key.E)), key.N)
	block := em.FillBytes(make([]byte, 256))
	if block[0] != 0x00 || block[1] != 0x01 || block[191] != 0x00 {
		t.Fatalf("block header = %02X %02X ... %02X, want 00 01 ... 00",
			block[0], block[1], block[191])
	}
	return block[192:]
}

// The client sends the crc it already computed, so the signature must cover that
// very number and not a crc of anything else in the request.
func TestSignItemsSignsTheReceivedCrc(t *testing.T) {
	key := models.UseTestKey(t)
	enableSigning(t)

	for _, tc := range []struct {
		name, query, body, crc string
	}{
		{"body", "", "crc=2744748663&callNum=7", "2744748663"},
		{"query and body", "?crc=2744748663&lastCallTime=5", "crc=2744748663&lastCallTime=5", "2744748663"},
		{"query", "?crc=2744748663", "", "2744748663"},
		{"body differs from query", "?crc=17", "crc=2744748663", "2744748663"},
		{"another crc", "", "crc=17", "17"},
		{"zero", "", "crc=0", "0"},
		{"largest", "", "crc=4294967295", "4294967295"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, signature := signItems(t, tc.query, tc.body)
			if result != 0 {
				t.Fatalf("result = %v, want 0", result)
			}
			want := sha512.Sum512([]byte(tc.crc))
			if got := signedDigest(t, key, signature); !bytes.Equal(got, want[:]) {
				t.Fatalf("signed digest is not SHA-512(%q)\n got: %x\nwant: %x", tc.crc, got, want)
			}
			if _, again := signItems(t, tc.query, tc.body); again != signature {
				t.Fatal("the same crc produced a different signature")
			}
		})
	}
}

// No official reply to these is known. They are refused, so that a missing value
// is never signed as crc 0.
func TestSignItemsRefusesWithoutAValidCrc(t *testing.T) {
	models.UseTestKey(t)
	enableSigning(t)

	for _, body := range []string{
		"", "itemIDs=[1,2]", "crc=", "crc=abc", "crc=-1", "crc=1.5", "crc=4294967296",
	} {
		if result, signature := signItems(t, "", body); result != 2 || signature != "" {
			t.Errorf("body %q = [%v, %q], want [2, \"\"]", body, result, signature)
		}
	}
}
