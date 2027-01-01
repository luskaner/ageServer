package router

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/luskaner/ageServer/common/game"
	i "github.com/luskaner/ageServer/server/internal"
)

func TestLoginRateLimiterWindows(t *testing.T) {
	l := newLoginRateLimiter(3, time.Minute)
	now := time.Now()
	l.now = func() time.Time { return now }
	for n := 1; n <= 3; n++ {
		if !l.allow("10.0.0.1:1234") {
			t.Fatalf("login %d was refused within the limit", n)
		}
	}
	if l.allow("10.0.0.1:1234") {
		t.Fatal("login over the limit was allowed")
	}
	if !l.allow("10.0.0.2:1234") {
		t.Fatal("another source was refused")
	}
	now = now.Add(time.Minute)
	if !l.allow("10.0.0.1:1234") {
		t.Fatal("login after the window slid was refused")
	}
}

func TestLoginRateLimiterSweepsExpiredSources(t *testing.T) {
	l := newLoginRateLimiter(60, time.Minute)
	now := time.Now()
	l.now = func() time.Time { return now }
	for n := 0; n < 100; n++ {
		l.allow("10.0.0." + strconv.Itoa(n) + ":1234")
	}
	now = now.Add(2 * time.Minute)
	l.allow("10.0.0.1:1234")
	if len(l.windows) != 1 {
		t.Fatalf("windows = %d, want 1 after the sweep", len(l.windows))
	}
}

func loginResultCode(t *testing.T, rrBody []byte) float64 {
	t.Helper()
	var response i.A
	if err := json.Unmarshal(rrBody, &response); err != nil {
		t.Fatalf("login response is not JSON: %v", err)
	}
	if len(response) == 0 {
		t.Fatal("login response is empty")
	}
	code, ok := response[0].(float64)
	if !ok {
		t.Fatalf("login resultCode = %#v", response[0])
	}
	return code
}

// TestPlatformloginRateLimited guards GHSA-9xjp-cg89-5cv8: once a source
// exhausts its window, even a well-formed login gets the standard login error
// instead of reaching user creation.
func TestPlatformloginRateLimited(t *testing.T) {
	previous := loginLimiter
	loginLimiter = newLoginRateLimiter(0, time.Minute)
	t.Cleanup(func() { loginLimiter = previous })

	g := newTestGame(t, game.AoE2)
	h := gameHandler(game.AoE2)
	body := "accountType=STEAM&platformUserID=76561198000000001&alias=test&title=age2" +
		"&macAddress=00:11:22:33:44:55&clientLibVersion=194"
	rr := doRequest(h, http.MethodPost, "/game/login/platformlogin", g, "", body, nil)
	if code := loginResultCode(t, rr.Body.Bytes()); code != 2 {
		t.Fatalf("rate-limited login resultCode = %v, want 2 (body %q)", code, rr.Body.String())
	}
}

// TestPlatformloginRejectsOversizedAlias guards the identity-field bound of
// GHSA-9xjp-cg89-5cv8: an alias over the cap is refused before user creation.
func TestPlatformloginRejectsOversizedAlias(t *testing.T) {
	g := newTestGame(t, game.AoE2)
	h := gameHandler(game.AoE2)
	body := fmt.Sprintf(
		"accountType=STEAM&platformUserID=76561198000000002&alias=%s&title=age2"+
			"&macAddress=00:11:22:33:44:55&clientLibVersion=194",
		strings.Repeat("a", maxLoginAliasLength+1),
	)
	rr := doRequest(h, http.MethodPost, "/game/login/platformlogin", g, "", body, nil)
	if code := loginResultCode(t, rr.Body.Bytes()); code != 2 {
		t.Fatalf("oversized-alias login resultCode = %v, want 2 (body %q)", code, rr.Body.String())
	}

	// The same login with an alias at the cap is not refused by the bound.
	body = fmt.Sprintf(
		"accountType=STEAM&platformUserID=76561198000000003&alias=%s&title=age2"+
			"&macAddress=00:11:22:33:44:55&clientLibVersion=194",
		strings.Repeat("a", maxLoginAliasLength),
	)
	rr = doRequest(h, http.MethodPost, "/game/login/platformlogin", g, "", body, nil)
	if code := loginResultCode(t, rr.Body.Bytes()); code == 2 {
		t.Fatalf("alias at the cap was refused: body %q", rr.Body.String())
	}
}
