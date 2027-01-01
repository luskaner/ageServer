package common

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestShutdownTokenEnvOverride(t *testing.T) {
	t.Setenv(ShutdownTokenEnv, "env-token")
	// The environment wins even when a token file exists.
	dir := t.TempDir()
	exe := filepath.Join(dir, "server.exe")
	if err := os.WriteFile(ShutdownTokenFilePath(exe), []byte("file-token"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := ShutdownToken(exe); got != "env-token" {
		t.Fatalf("ShutdownToken = %q, want the environment override", got)
	}
}

func TestShutdownTokenFromFile(t *testing.T) {
	t.Setenv(ShutdownTokenEnv, "")
	dir := t.TempDir()
	exe := filepath.Join(dir, "server.exe")
	if err := os.WriteFile(ShutdownTokenFilePath(exe), []byte("file-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := ShutdownToken(exe); got != "file-token" {
		t.Fatalf("ShutdownToken = %q, want the file token trimmed", got)
	}
}

func TestShutdownTokenMissing(t *testing.T) {
	t.Setenv(ShutdownTokenEnv, "")
	if got := ShutdownToken(filepath.Join(t.TempDir(), "server.exe")); got != "" {
		t.Fatalf("ShutdownToken = %q, want empty when nothing provides a token", got)
	}
}

func TestEnsureShutdownToken(t *testing.T) {
	t.Setenv(ShutdownTokenEnv, "")
	dir := t.TempDir()
	exe := filepath.Join(dir, "server.exe")
	if err := EnsureShutdownToken(exe); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(ShutdownTokenFilePath(exe))
	if err != nil {
		t.Fatalf("token file was not written: %v", err)
	}
	// Windows does not map Unix permission bits; the 0600 matters on Unix.
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("token file mode = %o, want 600", info.Mode().Perm())
	}
	first := ShutdownToken(exe)
	if len(first) != 64 {
		t.Fatalf("token = %q, want 64 hex characters", first)
	}
	// A new start mints a new token.
	if err := EnsureShutdownToken(exe); err != nil {
		t.Fatal(err)
	}
	if second := ShutdownToken(exe); second == first {
		t.Fatal("EnsureShutdownToken reused the previous token")
	}
}

func TestEnsureShutdownTokenEnvOverride(t *testing.T) {
	t.Setenv(ShutdownTokenEnv, "env-token")
	dir := t.TempDir()
	exe := filepath.Join(dir, "server.exe")
	if err := EnsureShutdownToken(exe); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(ShutdownTokenFilePath(exe)); !os.IsNotExist(err) {
		t.Fatal("EnsureShutdownToken wrote a file despite the environment override")
	}
}
