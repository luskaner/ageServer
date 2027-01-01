package shutdown

import (
	"crypto/subtle"
	"net"
	"net/http"
	"os"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/server/internal"
)

// Shutdown stops the server when the caller is the launcher on the same
// machine. GHSA-p7g6-2gq9-353m: authorization used to be the source IP alone
// (every local interface address, loopback included), which any local process
// satisfies. It now requires a loopback peer and the shared token the server
// minted at startup, compared in constant time.
func Shutdown(w http.ResponseWriter, r *http.Request) {
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	peer := net.ParseIP(ip)
	if peer == nil || !peer.IsLoopback() {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	exe, err := os.Executable()
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	expected := common.ShutdownToken(exe)
	provided := r.Header.Get(common.ShutdownTokenHeader)
	if expected == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) != 1 {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	internal.StopSignal <- os.Interrupt
}
