package assistant

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func writeEditor(t *testing.T, dir string, name string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("stub"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestEditorsLockedFindsTheFullArchiveLayout(t *testing.T) {
	root := t.TempDir()
	launcher := filepath.Join(root, "launcher")
	launcherEditor := writeEditor(t, launcher, "config")
	serverEditor := writeEditor(t, filepath.Join(root, "server"), "config")
	manager := filepath.Join(root, "battle-server-manager")
	managerEditor := writeEditor(t, manager, "battle-server-config")
	assistant := &Assistant{
		launcherRoot: launcher,
		battleServer: battleServerPlan{manager: manager},
	}
	editors := assistant.editorsLocked()
	if editors.Launcher != launcherEditor || editors.Server != serverEditor || editors.Manager != managerEditor {
		t.Fatalf("editorsLocked() = %+v", editors)
	}
}

func TestEditorInFindsFilesAndRejectsFolders(t *testing.T) {
	dir := t.TempDir()
	name := "config"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("stub"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := editorIn(dir, "config"); got != path {
		t.Fatalf("editorIn(%q) = %q, want %q", dir, got, path)
	}
	if got := editorIn(dir, "battle-server-config"); got != "" {
		t.Fatalf("editorIn found a missing editor: %q", got)
	}
	folderName := "battle-server-config"
	if runtime.GOOS == "windows" {
		folderName += ".exe"
	}
	if err := os.Mkdir(filepath.Join(dir, folderName), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := editorIn(dir, "battle-server-config"); got != "" {
		t.Fatalf("editorIn accepted a folder: %q", got)
	}
	if got := editorIn("", "config"); got != "" {
		t.Fatalf("editorIn with no folder = %q", got)
	}
}
