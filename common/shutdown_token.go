package common

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
)

// Shared secret for the Windows-only /shutdown endpoint (GHSA-p7g6-2gq9-353m).
// The endpoint used to authorize by source IP alone, which every local process
// satisfies; it now requires a loopback peer and this token, presented in the
// ShutdownTokenHeader header.
//
// The token comes from the ShutdownTokenEnv environment variable when set,
// else from the ShutdownTokenFile file next to the server executable. The
// server mints that file at startup (EnsureShutdownToken) so the launcher can
// stop a server it started gracefully; when no token is available the
// endpoint refuses the call and the launcher falls back to killing the
// process.
const (
	ShutdownTokenEnv    = "AGESERVER_SHUTDOWN_TOKEN"
	ShutdownTokenFile   = "shutdown.token"
	ShutdownTokenHeader = "X-Shutdown-Token"
)

// ShutdownTokenFilePath is where the token file lives for a server executable.
func ShutdownTokenFilePath(exePath string) string {
	return filepath.Join(filepath.Dir(exePath), ShutdownTokenFile)
}

// ShutdownToken resolves the token /shutdown expects for the given server
// executable: the environment override first, then the token file. It returns
// "" when neither provides one.
func ShutdownToken(exePath string) string {
	if token := os.Getenv(ShutdownTokenEnv); token != "" {
		return token
	}
	data, err := os.ReadFile(ShutdownTokenFilePath(exePath))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// EnsureShutdownToken mints a fresh random token file next to the server
// executable when the environment does not provide a token. A new token is
// written on every server start, which invalidates tokens of previous runs.
func EnsureShutdownToken(exePath string) error {
	if os.Getenv(ShutdownTokenEnv) != "" {
		return nil
	}
	token := make([]byte, 32)
	if _, err := rand.Read(token); err != nil {
		return err
	}
	return os.WriteFile(ShutdownTokenFilePath(exePath), []byte(hex.EncodeToString(token)), 0o600)
}
