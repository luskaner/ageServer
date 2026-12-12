package webviewprofile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCandidatePathIsNextToTheExecutable(t *testing.T) {
	got := candidatePath(filepath.Join("some", "folder", "config.exe"))
	want := filepath.Join("some", "folder", profileFolderName, "config")
	if got != want {
		t.Errorf("candidatePath = %q, want %q", got, want)
	}
}

func TestCandidatePathKeepsSameBinaryNamesApart(t *testing.T) {
	// The server and launcher configurators both ship as config.exe, so the
	// profile folder has to differ by binary name, not by folder alone.
	server := candidatePath(filepath.Join("a", "config.exe"))
	launcher := candidatePath(filepath.Join("a", "launcher.exe"))
	if server == launcher {
		t.Errorf("config.exe and launcher.exe share the profile folder %q", server)
	}
}

func TestWritableProfileDirCreatesAndProbes(t *testing.T) {
	exePath := filepath.Join(t.TempDir(), "config.exe")
	dir, ok := writableProfileDir(exePath)
	if !ok {
		t.Fatal("writableProfileDir reported a writable folder as unusable")
	}
	if dir != candidatePath(exePath) {
		t.Errorf("writableProfileDir = %q, want %q", dir, candidatePath(exePath))
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("the write probe left %d file(s) behind in %q", len(entries), dir)
	}
}
