package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testFile(t *testing.T, path string, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func chdirTemp(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(directory); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(previous) })
	return directory
}

func TestGameDocumentsFindResourcesBeforeTheWorkingDirectory(t *testing.T) {
	directory := chdirTemp(t)
	testFile(t, filepath.Join(directory, "resources", "config.age2.toml"), "Region = 'auto'\n")
	testFile(t, filepath.Join(directory, "config.age3.toml"), "Region = 'auto'\n")
	documents := (&ConfigService{}).GameDocuments()
	if len(documents) != 5 {
		t.Fatalf("GameDocuments() returned %d entries", len(documents))
	}
	if !documents[1].Exists || !strings.HasSuffix(documents[1].Path, filepath.Join("resources", "config.age2.toml")) {
		t.Fatalf("age2 document = %+v", documents[1])
	}
	if !documents[2].Exists || !strings.HasSuffix(documents[2].Path, "config.age3.toml") {
		t.Fatalf("age3 document = %+v", documents[2])
	}
	if documents[0].Exists {
		t.Fatalf("age1 document unexpectedly exists: %+v", documents[0])
	}
}

func TestOpenGameMissingIsANewTemplate(t *testing.T) {
	chdirTemp(t)
	document, err := (&ConfigService{}).OpenGame("age2")
	if err != nil {
		t.Fatalf("OpenGame() error = %v", err)
	}
	if !document.New || document.Game != "age2" || document.Config.Executable.Path != "auto" {
		t.Fatalf("OpenGame() = %+v", document)
	}
	if len(document.ValidationErrors) != 0 {
		t.Fatalf("new template has issues: %+v", document.ValidationErrors)
	}
}

func TestSavePreservesCommentsAndASecondSaveIsANoOp(t *testing.T) {
	directory := chdirTemp(t)
	path := filepath.Join(directory, "config.age2.toml")
	base := "# keep\n[Executable]\n# path\nPath = 'auto' # inline\nExtraArgs = ['-old']\n[Unknown]\nKeep = 'yes'\n"
	testFile(t, path, base)
	service := &ConfigService{}
	document, err := service.OpenPath(path)
	if err != nil {
		t.Fatalf("OpenPath() error = %v", err)
	}
	form := document.Config
	form.Region = "eu"
	form.Executable.Path = `C:\Games\BattleServer.exe`
	form.Executable.ExtraArgs = []string{"-new"}
	form.Ports.Bs = 30003
	saved, err := service.Save(path, "age2", form, document.Content, false)
	if err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	if saved.Config.Region != "eu" || saved.Config.Ports.Bs != 30003 {
		t.Fatalf("saved config = %+v", saved.Config)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# keep", "# path", "Path = 'C:\\Games\\BattleServer.exe' # inline", "ExtraArgs = ['-new']", "Region = 'eu'", "[Unknown]\nKeep = 'yes'"} {
		if !strings.Contains(string(content), want) {
			t.Errorf("saved document does not contain %q:\n%s", want, content)
		}
	}
	before := string(content)
	if _, err := service.Save(path, "age2", form, saved.Content, false); err != nil {
		t.Fatalf("second Save() error = %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != before {
		t.Fatalf("a no-op save changed the file:\n%s", after)
	}
}

func TestSaveRefusesAnExternalChangeUntilForced(t *testing.T) {
	directory := chdirTemp(t)
	path := filepath.Join(directory, "config.age2.toml")
	testFile(t, path, "Region = 'auto'\n")
	service := &ConfigService{}
	document, err := service.OpenPath(path)
	if err != nil {
		t.Fatal(err)
	}
	testFile(t, path, "Region = 'changed elsewhere'\n")
	form := document.Config
	form.Name = "Mine"
	if _, err := service.Save(path, "age2", form, document.Content, false); err == nil {
		t.Fatal("Save() overwrote a document changed on disk")
	} else if !strings.Contains(err.Error(), "changed on disk") {
		t.Fatalf("Save() error = %v", err)
	}
	if _, err := service.Save(path, "age2", form, document.Content, true); err != nil {
		t.Fatalf("forced Save() error = %v", err)
	}
}

func TestSaveBlocksValidationErrors(t *testing.T) {
	chdirTemp(t)
	path := filepath.Join(t.TempDir(), "config.age2.toml")
	service := &ConfigService{}
	document, err := service.OpenGame("age2")
	if err != nil {
		t.Fatal(err)
	}
	form := document.Config
	form.Ports.Bs = 70000
	if _, err := service.Save(path, "age2", form, document.Content, true); err == nil {
		t.Fatal("Save() accepted an out-of-range port")
	} else if !strings.Contains(err.Error(), "Ports.Bs") {
		t.Fatalf("Save() error = %v", err)
	}
}

func TestOpenPathRejectsOtherDocuments(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	testFile(t, path, "Region = 'auto'\n")
	service := &ConfigService{}
	if _, err := service.OpenPath(path); err == nil {
		t.Fatal("OpenPath() accepted config.toml")
	}
	if _, err := service.OpenPath(filepath.Join(t.TempDir(), "config.nope.toml")); err == nil {
		t.Fatal("OpenPath() accepted an unsupported game")
	}
}

func TestParseStartupPath(t *testing.T) {
	path, err := parseStartupPath([]string{"config.age2.toml"})
	if err != nil {
		t.Fatalf("parseStartupPath() error = %v", err)
	}
	absolute, _ := filepath.Abs("config.age2.toml")
	if path != absolute {
		t.Fatalf("parseStartupPath() = %q, want %q", path, absolute)
	}
	if _, err := parseStartupPath([]string{"a", "b"}); err == nil {
		t.Fatal("parseStartupPath() accepted two paths")
	}
	if path, err := parseStartupPath(nil); err != nil || path != "" {
		t.Fatalf("parseStartupPath(nil) = (%q, %v)", path, err)
	}
}
