package xinput

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/luskaner/ageServer/config-assistant/targetos"
)

func TestSourcePathFindsTheForwarder(t *testing.T) {
	dir := t.TempDir()
	tests := []struct {
		name   string
		source string
	}{
		{name: "exact name", source: Name},
		{name: "release suffix", source: "ageServerLauncherCompanion_xinput1_4_release_1.2.3.4.dll"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(dir, test.source)
			if err := os.WriteFile(path, []byte("forwarder"), 0o644); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Remove(path) })
			got, err := sourcePath(dir)
			if err != nil {
				t.Fatal(err)
			}
			if got != path {
				t.Fatalf("found %q, want %q", got, path)
			}
		})
	}
}

func TestSourcePathPrefersTheExactName(t *testing.T) {
	dir := t.TempDir()
	suffixed := filepath.Join(dir, "ageServerLauncherCompanion_xinput1_4_release_1.2.3.4.dll")
	if err := os.WriteFile(suffixed, []byte("forwarder"), 0o644); err != nil {
		t.Fatal(err)
	}
	exact := filepath.Join(dir, Name)
	if err := os.WriteFile(exact, []byte("forwarder"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := sourcePath(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got != exact {
		t.Fatalf("found %q, want %q", got, exact)
	}
}

func TestSourcePathReportsAMissingForwarder(t *testing.T) {
	if _, err := sourcePath(t.TempDir()); err == nil {
		t.Fatal("a release without the forwarder must fail")
	}
}

func TestInstallFromCopiesTheForwarder(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "ageServerLauncherCompanion_xinput1_4_release_1.2.3.4.dll")
	content := []byte("xinput1_4 forwarder contents")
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
	source := filepath.Join(dir, Name)
	if err := os.WriteFile(source, []byte("forwarder"), 0o644); err != nil {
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

func TestNeededOnlyForAWindowsTarget(t *testing.T) {
	if Needed(targetos.Unix) {
		t.Fatal("a Unix target never needs xinput1_4.dll")
	}
}
