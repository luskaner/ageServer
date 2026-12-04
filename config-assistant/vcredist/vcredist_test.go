package vcredist

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAtLeast(t *testing.T) {
	valid := map[string]bool{
		"14.50.0":      true,
		"v14.50.35615": true,
		"14.51.1":      true,
		"15.0.0":       true,
		"14.49.99999":  true,
		"14.40.0":      true,
		"14.39.9":      false,
		"14.0.0":       false,
	}
	for version, want := range valid {
		if got := AtLeast(version, MinimumVersion); got != want {
			t.Fatalf("AtLeast(%q) = %v, want %v", version, got, want)
		}
	}
	if AtLeast("", MinimumVersion) {
		t.Fatal("an empty version does not meet the minimum")
	}
}

func TestValidateInstaller(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "vc_redist.x64.exe")
	if err := os.WriteFile(good, append([]byte("MZ"), make([]byte, 1<<20)...), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ValidateInstaller(good); err != nil {
		t.Fatalf("a PE file was refused: %v", err)
	}

	page := filepath.Join(dir, "page.exe")
	if err := os.WriteFile(page, []byte("<html>not the installer</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ValidateInstaller(page); err == nil {
		t.Fatal("an HTML page was accepted as an installer")
	}

	short := filepath.Join(dir, "short.exe")
	if err := os.WriteFile(short, []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ValidateInstaller(short); err == nil {
		t.Fatal("a two-byte file was accepted as an installer")
	}
}

func TestDetectSkipsUnixTargets(t *testing.T) {
	status, err := Detect("unix")
	if err != nil {
		t.Fatal(err)
	}
	if status.Required || status.Installed {
		t.Fatalf("a Unix target does not need the Windows runtime: %+v", status)
	}
	if status.Minimum != MinimumVersion || status.DownloadURL != DownloadURL {
		t.Fatalf("constants %+v", status)
	}
}

func TestDescribe(t *testing.T) {
	cases := []Status{
		{Required: false},
		{Required: true},
		{Required: true, Installed: true, Version: "14.40.1"},
		{Required: true, Installed: true, Version: "14.50.0", MeetsMinimum: true},
	}
	for _, status := range cases {
		if status.Describe() == "" {
			t.Fatalf("no sentence for %+v", status)
		}
	}
}
