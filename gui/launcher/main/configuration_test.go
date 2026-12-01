package main

import (
	"slices"
	"testing"
)

func TestConfigurationArguments(t *testing.T) {
	tests := []struct {
		name       string
		configPath string
		gameID     string
		highlight  string
		want       []string
	}{
		{name: "global", configPath: "/tmp/config.toml", want: []string{"--config", "/tmp/config.toml"}},
		{
			name:       "game",
			configPath: "/tmp/config.toml",
			gameID:     "age2",
			want:       []string{"--config", "/tmp/config.toml", "--game", "age2"},
		},
		{
			name:       "highlighted game setting",
			configPath: "/tmp/config.toml",
			gameID:     "age2",
			highlight:  "Client.Path",
			want:       []string{"--config", "/tmp/config.toml", "--game", "age2", "--highlight", "Client.Path"},
		},
		{name: "no target"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := configurationArguments(test.configPath, test.gameID, test.highlight)
			if !slices.Equal(got, test.want) {
				t.Fatalf("configurationArguments() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestConfigurationEnvironmentDropsMCP(t *testing.T) {
	got := configurationEnvironment([]string{"PATH=/bin", "WAILS_MCP=1", "WAILS_MCP_PORT=9098", "HOME=/tmp"})
	want := []string{"PATH=/bin", "HOME=/tmp"}
	if !slices.Equal(got, want) {
		t.Fatalf("configurationEnvironment() = %q, want %q", got, want)
	}
}

func TestConfigurationEditorName(t *testing.T) {
	if got := configurationEditorName("windows"); got != "config.exe" {
		t.Fatalf("windows name = %q, want config.exe", got)
	}
	if got := configurationEditorName("linux"); got != "config" {
		t.Fatalf("linux name = %q, want config", got)
	}
}

func TestOpenConfigurationRejectsGameWithoutGlobalConfiguration(t *testing.T) {
	service := &SystemService{}
	err := service.OpenConfiguration("", "age2", "")
	if err == nil {
		t.Fatal("OpenConfiguration() accepted a game without a global configuration")
	}
}

func TestOpenConfigurationRejectsUnsupportedGame(t *testing.T) {
	service := &SystemService{}
	if err := service.OpenConfiguration("/tmp/config.toml", "nope", ""); err == nil {
		t.Fatal("OpenConfiguration() accepted an unsupported game")
	}
}
