package archive

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSafePathRejectsEscapes(t *testing.T) {
	destination := t.TempDir()
	for _, name := range []string{
		"../evil.dll",
		"a/../../evil.dll",
		`..\evil.dll`,
		"/absolute/evil.dll",
		`C:\Windows\evil.dll`,
		`C:/Windows/evil.dll`,
		`\\server\share\evil.dll`,
	} {
		if _, err := SafePath(destination, name); err == nil {
			t.Fatalf("SafePath accepted %q", name)
		}
	}
}

func TestSafePathAcceptsInside(t *testing.T) {
	destination := t.TempDir()
	for _, name := range []string{"dlls/a.dll", "release\\steamclient_experimental\\steamclient.dll", "./saves/"} {
		path, err := SafePath(destination, name)
		if err != nil {
			t.Fatalf("SafePath(%q): %v", name, err)
		}
		relative, err := filepath.Rel(destination, path)
		if err != nil || strings.HasPrefix(relative, "..") {
			t.Fatalf("SafePath(%q) = %q", name, path)
		}
	}
}

func TestExtractZipRefusesZipSlip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "malicious.zip")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	entry, err := writer.Create("../../escaped.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte("escaped")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	_ = file.Close()

	destination := filepath.Join(dir, "out")
	if err := ExtractZip(path, destination); err == nil {
		t.Fatal("a zip-slip entry must abort the extraction")
	}
	if _, err := os.Stat(filepath.Join(dir, "escaped.txt")); err == nil {
		t.Fatal("a file escaped the destination")
	}
}

func TestExtractZipWritesFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "good.zip")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	for name, content := range map[string]string{
		"release/steamclient_experimental/steamclient.dll":      "dll",
		"release/steamclient_experimental/ColdClientLoader.ini": "[SteamClient]\n",
	} {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	_ = file.Close()

	destination := filepath.Join(dir, "out")
	if err := ExtractZip(path, destination); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(destination, "release", "steamclient_experimental", "ColdClientLoader.ini"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(content), "[SteamClient]") {
		t.Fatalf("content %q", content)
	}
}

func TestExtractZipRefusesLinks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "link.zip")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	header := &zip.FileHeader{Name: "link", Method: zip.Deflate}
	header.SetMode(os.ModeSymlink | 0o777)
	entry, err := writer.CreateHeader(header)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte("/etc/passwd")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	_ = file.Close()
	if err := ExtractZip(path, filepath.Join(dir, "out")); err == nil {
		t.Fatal("a symlink entry must be refused")
	}
}
