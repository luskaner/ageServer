package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/launcher-common/launcher"
)

func TestConfigurationTargetForMissing(t *testing.T) {
	tests := []struct {
		name    string
		missing MissingKind
		want    ConfigurationTarget
	}{
		{name: "client executable", missing: MissingClientExecutable, want: ConfigurationTarget{Document: "game", Field: "Client.Executable"}},
		{name: "client path", missing: MissingClientPath, want: ConfigurationTarget{Document: "game", Field: "Client.Path"}},
		{name: "isolation path", missing: MissingIsolationPath, want: ConfigurationTarget{Document: "game", Field: "Client.Isolation.Path"}},
		{name: "server host", missing: MissingServerHost, want: ConfigurationTarget{Document: "main", Field: "Server.Host"}},
		{name: "server", missing: MissingServer, want: ConfigurationTarget{Document: "main", Field: "Server.Start"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := configurationTargetFor(common.ErrGeneral, []Missing{{Kind: test.missing}})
			if got == nil || *got != test.want {
				t.Fatalf("configurationTargetFor() = %+v, want %+v", got, test.want)
			}
		})
	}
}

func TestConfigurationTargetForCodes(t *testing.T) {
	tests := []struct {
		name string
		code int
		want ConfigurationTarget
	}{
		{name: "server executable", code: launcher.ErrServerExecutable, want: ConfigurationTarget{Document: "main", Field: "Server.Executable"}},
		{name: "server start setting", code: launcher.ErrInvalidServerStart, want: ConfigurationTarget{Document: "main", Field: "Server.Start"}},
		{name: "hosts mapping", code: launcher.ErrConfigIpMap, want: ConfigurationTarget{Document: "main", Field: "Config.CanAddHost"}},
		{name: "setup command", code: launcher.ErrInvalidSetupCommand, want: ConfigurationTarget{Document: "game", Field: "Config.SetupCommand"}},
		{name: "isolation profiles", code: launcher.ErrInvalidIsolateProfiles, want: ConfigurationTarget{Document: "game", Field: "Client.Isolation.Profiles"}},
		{name: "game parse", code: launcher.ErrGameConfigParse, want: ConfigurationTarget{Document: "game"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := configurationTargetFor(test.code, nil)
			if got == nil || *got != test.want {
				t.Fatalf("configurationTargetFor() = %+v, want %+v", got, test.want)
			}
		})
	}
}

func TestConfigurationTargetForLoadFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("[Server]\nExecutableArgs = ['--bad']\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	service := &RunService{cliArgs: []string{"--config", path, "--game", "age2"}}
	target := service.ConfigurationTargetFor("age2")
	if target == nil || *target != (ConfigurationTarget{Document: "main", Field: "Server.ExecutableArgs"}) {
		t.Fatalf("ConfigurationTargetFor() = %+v, want Server.ExecutableArgs", target)
	}
}

func TestOutcomeFromLoadErrorConfiguration(t *testing.T) {
	out := outcomeFromLoadError(&launcher.ExitError{Code: common.ErrConfigParse, Game: true})
	if out.Configuration == nil || *out.Configuration != (ConfigurationTarget{Document: "game"}) {
		t.Fatalf("game parse target = %+v, want the game document", out.Configuration)
	}
	out = outcomeFromLoadError(&launcher.ExitError{Code: launcher.ErrInvalidServerArgs})
	if out.Configuration == nil || *out.Configuration != (ConfigurationTarget{Document: "main", Field: "Server.ExecutableArgs"}) {
		t.Fatalf("server arguments target = %+v, want Server.ExecutableArgs", out.Configuration)
	}
}
