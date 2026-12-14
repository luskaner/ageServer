package goreleaser

import (
	"os"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestSelectArchives(t *testing.T) {
	server := NewArchive("server", Targets3264, nil)
	battleServerManager := NewArchive("battle-server-manager", Targets64, nil)
	launcher := NewArchive("launcher", Targets64, nil)
	full := NewArchive("full", Targets64, nil)
	archives := []*Archive{server, battleServerManager, launcher, full}

	selected, err := selectArchives(nil, archives...)
	if err != nil {
		t.Fatalf("selectArchives without names failed: %v", err)
	}
	if len(selected) != len(archives) {
		t.Errorf("selectArchives without names = %d archives, want all %d", len(selected), len(archives))
	}

	selected, err = selectArchives([]string{" launcher ", "full"}, archives...)
	if err != nil {
		t.Fatalf("selectArchives failed: %v", err)
	}
	names := make([]string, 0, len(selected))
	for _, archive := range selected {
		names = append(names, archive.Name())
	}
	// The selected archives keep the canonical order, not the request order.
	if got := strings.Join(names, ","); got != "launcher,full" {
		t.Errorf("selected archives = %q, want %q", got, "launcher,full")
	}

	selected, err = selectArchives([]string{"server", "server"}, archives...)
	if err != nil {
		t.Fatalf("selectArchives with a repeated name failed: %v", err)
	}
	if len(selected) != 1 || selected[0].Name() != "server" {
		t.Errorf("repeated name selected %d archives, want only server", len(selected))
	}

	if _, err = selectArchives([]string{"srv"}, archives...); err == nil {
		t.Error("selectArchives accepted an unknown archive name")
	}
}

func TestGenerateSelectedArchives(t *testing.T) {
	original, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Cleanup(func() { _ = os.Chdir(original) })
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}

	if err := Generate("server", "battle-server-manager"); err != nil {
		t.Fatalf("Generate failed: %v", err)
	}
	data, err := os.ReadFile(".goreleaser.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var project struct {
		Archives []struct {
			ID string `yaml:"id"`
		} `yaml:"archives"`
	}
	if err := yaml.Unmarshal(data, &project); err != nil {
		t.Fatalf("parse generated configuration: %v", err)
	}
	if len(project.Archives) == 0 {
		t.Fatal("generated configuration has no archives")
	}
	for _, archive := range project.Archives {
		if !strings.HasPrefix(archive.ID, "server_") && !strings.HasPrefix(archive.ID, "battle-server-manager_") {
			t.Errorf("archive %q is not server or battle-server-manager", archive.ID)
		}
	}
}

func TestGenerateRejectsUnknownArchive(t *testing.T) {
	original, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Cleanup(func() { _ = os.Chdir(original) })
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}

	if err := Generate("srv"); err == nil {
		t.Fatal("Generate accepted an unknown archive name")
	}
	if _, err := os.Stat(".goreleaser.yaml"); !os.IsNotExist(err) {
		t.Errorf("Generate wrote a configuration for an unknown archive: %v", err)
	}
}
