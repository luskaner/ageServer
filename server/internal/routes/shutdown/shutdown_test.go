package shutdown

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/server/internal"
)

func TestShutdownBlackBoxInvalidRemoteAddr(t *testing.T) {
	req := httptest.NewRequest("GET", "/shutdown", nil)
	req.RemoteAddr = "invalid"
	rr := httptest.NewRecorder()
	Shutdown(rr, req)
	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rr.Code)
	}
}

func TestShutdownRejectsNonLoopbackPeer(t *testing.T) {
	// GHSA-p7g6-2gq9-353m: a non-loopback source is refused even with a valid
	// token; the old check accepted every local interface address.
	t.Setenv(common.ShutdownTokenEnv, "test-token")
	req := httptest.NewRequest("POST", "/shutdown", nil)
	req.RemoteAddr = "203.0.113.1:12345" // TEST-NET-3, not loopback
	req.Header.Set(common.ShutdownTokenHeader, "test-token")
	rr := httptest.NewRecorder()
	Shutdown(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rr.Code)
	}
}

func TestShutdownRejectsLoopbackWithoutToken(t *testing.T) {
	t.Setenv(common.ShutdownTokenEnv, "")
	req := httptest.NewRequest("POST", "/shutdown", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rr := httptest.NewRecorder()
	Shutdown(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rr.Code)
	}
}

func TestShutdownRejectsLoopbackWithWrongToken(t *testing.T) {
	t.Setenv(common.ShutdownTokenEnv, "test-token")
	req := httptest.NewRequest("POST", "/shutdown", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	req.Header.Set(common.ShutdownTokenHeader, "wrong-token")
	rr := httptest.NewRecorder()
	Shutdown(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rr.Code)
	}
}

func TestShutdownLoopbackWithTokenStopsServer(t *testing.T) {
	t.Setenv(common.ShutdownTokenEnv, "test-token")
	internal.InitializeStopSignal()
	received := make(chan os.Signal, 1)
	go func() { received <- <-internal.StopSignal }()

	req := httptest.NewRequest("POST", "/shutdown", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	req.Header.Set(common.ShutdownTokenHeader, "test-token")
	rr := httptest.NewRecorder()
	Shutdown(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	select {
	case <-received:
	case <-time.After(2 * time.Second):
		t.Fatal("the stop signal was not sent")
	}
}
