package xinput

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/luskaner/ageServer/config-assistant/targetos"
)

func TestInstallFromCopiesTheSystemDLL(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, Source)
	content := []byte("xinput1_3 contents")
	if err := os.WriteFile(source, content, 0o644); err != nil {
		t.Fatal(err)
	}
	gameDir := filepath.Join(dir, "game")
	if err := os.Mkdir(gameDir, 0o755); err != nil {
		t.Fatal(err)
	}
	written, err := installFrom(source, gameDir)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(gameDir, Name)
	if written != want {
		t.Fatalf("wrote %q, want %q", written, want)
	}
	got, err := os.ReadFile(want)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(content) {
		t.Fatalf("copied %q, want %q", got, content)
	}
}

func TestInstallFromKeepsAnExistingFile(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, Source)
	if err := os.WriteFile(source, []byte("system"), 0o644); err != nil {
		t.Fatal(err)
	}
	gameDir := filepath.Join(dir, "game")
	if err := os.Mkdir(gameDir, 0o755); err != nil {
		t.Fatal(err)
	}
	existing := filepath.Join(gameDir, Name)
	if err := os.WriteFile(existing, []byte("the game's own"), 0o644); err != nil {
		t.Fatal(err)
	}
	written, err := installFrom(source, gameDir)
	if err != nil {
		t.Fatal(err)
	}
	if written != "" {
		t.Fatalf("wrote %q over an existing file", written)
	}
	got, err := os.ReadFile(existing)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "the game's own" {
		t.Fatalf("existing file changed to %q", got)
	}
}

func TestInstallFromReportsAMissingSource(t *testing.T) {
	dir := t.TempDir()
	if _, err := installFrom(filepath.Join(dir, "missing.dll"), dir); err == nil {
		t.Fatal("a missing source must fail")
	}
}

func TestNeededOnlyForAWindowsTarget(t *testing.T) {
	if Needed(targetos.Unix) {
		t.Fatal("a Unix target never needs xinput1_4.dll")
	}
}
