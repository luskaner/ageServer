package bsmcfg

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/luskaner/ageServer/common/bsManagerConfig"
)

func managerDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(ManagerExe(dir), []byte("stub"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "resources"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestFindLooksBesideTheLauncher(t *testing.T) {
	root := t.TempDir()
	manager := filepath.Join(root, "battle-server-manager")
	if err := os.MkdirAll(manager, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ManagerExe(manager), []byte("stub"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := Find(root); got != manager {
		t.Fatalf("Find(%q) = %q, want %q", root, got, manager)
	}
	if got := Find(t.TempDir()); got != "" {
		t.Fatalf("Find(empty root) = %q, want no manager", got)
	}
}

func TestApplyCreatesTheDocumentFromTheTemplate(t *testing.T) {
	dir := managerDir(t)
	template := "# keep me\n[Executable]\nPath = 'auto'\n"
	if err := os.WriteFile(filepath.Join(dir, "resources", "config.game.toml"), []byte(template), 0o644); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(t.TempDir(), "BattleServer.exe")
	if err := os.WriteFile(exe, []byte("stub"), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := Apply(ApplyOptions{ManagerDir: dir, GameID: "age2", Exe: exe})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Created || result.Backup != "" {
		t.Fatalf("result = %+v, want a created document with no backup", result)
	}
	content, err := os.ReadFile(result.Path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "# keep me") {
		t.Fatalf("template comment lost:\n%s", content)
	}
	if !strings.Contains(string(content), "'"+exe+"'") {
		t.Fatalf("path not written:\n%s", content)
	}
}

func TestApplyBacksUpAnExistingDocument(t *testing.T) {
	dir := managerDir(t)
	path := ConfigPath(dir, "age1")
	if err := os.WriteFile(path, []byte("[Executable]\nPath = 'old'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(t.TempDir(), "BattleServer.exe")
	if err := os.WriteFile(exe, []byte("stub"), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := Apply(ApplyOptions{ManagerDir: dir, GameID: "age1", Exe: exe, Stamp: "20260101-000000"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Created || result.Backup == "" {
		t.Fatalf("result = %+v, want an edited document with a backup", result)
	}
	if _, err := os.Stat(result.Backup); err != nil {
		t.Fatalf("backup missing: %v", err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "'"+exe+"'") {
		t.Fatalf("new path missing:\n%s", content)
	}
}

func TestApplyWritesTheAutomaticPath(t *testing.T) {
	dir := managerDir(t)
	path := ConfigPath(dir, "age2")
	if err := os.WriteFile(path, []byte("[Executable]\nPath = 'old'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := Apply(ApplyOptions{ManagerDir: dir, GameID: "age2", Exe: bsManagerConfig.Auto, Stamp: "20260101-000000"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Path != path {
		t.Fatalf("result.Path = %q, want %q", result.Path, path)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "Path = 'auto'") {
		t.Fatalf("automatic path not written:\n%s", content)
	}
}

func TestValidation(t *testing.T) {
	if err := ValidateManager(""); err == nil {
		t.Fatal("an empty manager folder is valid")
	}
	if err := ValidateExecutable(bsManagerConfig.Auto); err != nil {
		t.Fatalf("ValidateExecutable(auto) = %v", err)
	}
	dir := managerDir(t)
	if err := ValidateManager(dir); err != nil {
		t.Fatalf("ValidateManager(%q) = %v", dir, err)
	}
	exe := filepath.Join(t.TempDir(), "BattleServer.exe")
	if err := ValidateExecutable(exe); err == nil {
		t.Fatal("a missing executable is valid")
	}
	if err := os.WriteFile(exe, []byte("stub"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ValidateExecutable(exe); err != nil {
		t.Fatalf("ValidateExecutable(%q) = %v", exe, err)
	}
	if got := ManagerName(); runtime.GOOS == "windows" && got != "battle-server-manager.exe" {
		t.Fatalf("ManagerName() = %q", got)
	}
}
