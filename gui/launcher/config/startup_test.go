package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestParseStartupTargetGlobal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	target, err := parseStartupTarget([]string{"--config", path})
	if err != nil {
		t.Fatalf("parseStartupTarget() error = %v", err)
	}
	if target.Game != "" {
		t.Fatalf("game = %q, want empty", target.Game)
	}
	want, err := filepath.Abs(path)
	if err != nil {
		t.Fatal(err)
	}
	if target.ConfigPath != want {
		t.Fatalf("config path = %q, want %q", target.ConfigPath, want)
	}
}

func TestParseStartupTargetGameUsesDefaultMain(t *testing.T) {
	directory := chdirTemp(t)
	testFile(t, filepath.Join(directory, "resources", "config.toml"), "[Server]\nStart = 'auto'\n")
	target, err := parseStartupTarget([]string{"--game", "age2"})
	if err != nil {
		t.Fatalf("parseStartupTarget() error = %v", err)
	}
	if target.Game != "age2" {
		t.Fatalf("game = %q, want age2", target.Game)
	}
	want, err := filepath.Abs(filepath.Join("resources", "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if target.ConfigPath != want {
		t.Fatalf("config path = %q, want %q", target.ConfigPath, want)
	}
}

func TestParseStartupTargetHighlight(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	target, err := parseStartupTarget([]string{
		"--config", path, "--game", "age2", "--highlight", "Client.Path",
	})
	if err != nil {
		t.Fatalf("parseStartupTarget() error = %v", err)
	}
	if target.Game != "age2" {
		t.Fatalf("game = %q, want age2", target.Game)
	}
	if target.Highlight != "Client.Path" {
		t.Fatalf("highlight = %q, want Client.Path", target.Highlight)
	}
	service := &ConfigService{startup: target}
	if got := service.StartupFocus(); got != "Client.Path" {
		t.Fatalf("StartupFocus() = %q, want Client.Path", got)
	}
}

func TestParseStartupTargetRejectsUnsupportedGame(t *testing.T) {
	if _, err := parseStartupTarget([]string{"--game", "nope"}); err == nil {
		t.Fatal("parseStartupTarget() accepted an unsupported game")
	}
}

func TestParseStartupTargetRejectsPositionalArguments(t *testing.T) {
	if _, err := parseStartupTarget([]string{"config.toml"}); err == nil {
		t.Fatal("parseStartupTarget() accepted a positional argument")
	}
}

func TestOpenStartupOpensRequestedGame(t *testing.T) {
	directory := t.TempDir()
	mainPath := filepath.Join(directory, "config.toml")
	testFile(t, mainPath, "[Server]\nStart = 'auto'\n")
	testFile(t, filepath.Join(directory, "config.age2.toml"), "[Client]\nExecutable = 'steam'\n")
	service := &ConfigService{startup: startupTarget{ConfigPath: mainPath, Game: "age2"}}
	document, err := service.OpenStartup()
	if err != nil {
		t.Fatalf("OpenStartup() error = %v", err)
	}
	if document.Game != "age2" || document.Kind != "game" {
		t.Fatalf("OpenStartup() document = %+v", document)
	}
	if document.GameForm == nil || document.GameForm.Client.Executable != "steam" {
		t.Fatalf("OpenStartup() form = %+v, want the requested game file", document.GameForm)
	}
}

func TestOpenStartupMissingGlobalNamesThePath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	service := &ConfigService{startup: startupTarget{ConfigPath: path}}
	_, err := service.OpenStartup()
	if err == nil || !strings.Contains(err.Error(), path) {
		t.Fatalf("OpenStartup() error = %v, want the missing path", err)
	}
}
