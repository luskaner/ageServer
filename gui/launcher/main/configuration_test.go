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
		want       []string
	}{
		{name: "global", configPath: "/tmp/config.toml", want: []string{"--config", "/tmp/config.toml"}},
		{
			name:       "game",
			configPath: "/tmp/config.toml",
			gameID:     "age2",
			want:       []string{"--config", "/tmp/config.toml", "--game", "age2"},
		},
		{name: "no target"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := configurationArguments(test.configPath, test.gameID)
			if !slices.Equal(got, test.want) {
				t.Fatalf("configurationArguments() = %q, want %q", got, test.want)
			}
		})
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
	err := service.OpenConfiguration("", "age2")
	if err == nil {
		t.Fatal("OpenConfiguration() accepted a game without a global configuration")
	}
}

func TestOpenConfigurationRejectsUnsupportedGame(t *testing.T) {
	service := &SystemService{}
	if err := service.OpenConfiguration("/tmp/config.toml", "nope"); err == nil {
		t.Fatal("OpenConfiguration() accepted an unsupported game")
	}
}
