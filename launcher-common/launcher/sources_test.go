package launcher

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/spf13/pflag"
)

// flagSetWith is a launcher flag set with one option parsed, which is what a
// flag layer looks like from the outside.
func flagSetWith(t *testing.T, args ...string) *pflag.FlagSet {
	t.Helper()
	var configFile, gameConfigFile, gameID, output string
	values := Values{
		ConfigFile:     &configFile,
		GameConfigFile: &gameConfigFile,
		GameID:         &gameID,
		Output:         &output,
	}
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	BindFlags(fs, values)
	if err := fs.Parse(args); err != nil {
		t.Fatalf("parse %v: %v", args, err)
	}
	return fs
}

func writeConfig(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

// TestSettingSourcesReportsTheWinningLayer covers the four layers and their
// order: a flag wins over the file, which wins over the defaults.
func TestSettingSourcesReportsTheWinningLayer(t *testing.T) {
	dir := t.TempDir()
	file := writeConfig(t, dir, "config.age2.toml", `
[Config]
CanUseInternet = false
CanAddHost = false

[Server]
Start = "false"
Host = "192.168.1.50"
`)

	loaded := Loaded{MainFile: file, FilesToPrint: []string{file}}
	sources := SettingSources(flagSetWith(t, "--internet=false", "--log=true"), loaded)

	cases := []struct {
		key  string
		want Source
	}{
		// Set by the file only.
		{"Server.Host", SourceFile},
		// Set by the file and by a flag: the flag is applied last.
		{"Config.CanUseInternet", SourceFlag},
		{"Config.Log", SourceFlag},
		// Only the defaults have it.
		{"Server.Stop", SourceDefault},
		{"Config.CanBroadcastBattleServer", SourceDefault},
	}
	for _, c := range cases {
		if got := sources[c.key]; got != c.want {
			t.Errorf("SettingSources()[%q] = %q, want %q", c.key, got, c.want)
		}
	}
}

// TestSettingSourcesReadsTheEnvironment: the environment is a layer of its own,
// above the file, and it is reported only when its name matches a setting.
func TestSettingSourcesReadsTheEnvironment(t *testing.T) {
	t.Setenv(envPrefix()+"Config_Log", "true")
	t.Setenv(envPrefix()+"Server_AnnouncePorts", "31978")

	sources := SettingSources(flagSetWith(t), Loaded{})
	if got := sources["Config.Log"]; got != SourceEnv {
		t.Errorf("Config.Log = %q, want %q", got, SourceEnv)
	}
	if got := sources["Server.AnnouncePorts"]; got != SourceEnv {
		t.Errorf("Server.AnnouncePorts = %q, want %q", got, SourceEnv)
	}

	// The environment wins over a file: it is the layer set for this invocation.
	dir := t.TempDir()
	file := writeConfig(t, dir, "config.toml", "[Config]\nLog = false\n")
	sources = SettingSources(flagSetWith(t), Loaded{MainFile: file, FilesToPrint: []string{file}})
	if got := sources["Config.Log"]; got != SourceEnv {
		t.Errorf("Config.Log with a file = %q, want %q", got, SourceEnv)
	}
}

// TestSettingSourcesNamesTheKeysTheLoaderNames: a screen matches these keys
// against the configuration struct, so a key spelled differently would be a row
// with no source forever.
func TestSettingSourcesNamesTheKeysTheLoaderNames(t *testing.T) {
	sources := SettingSources(flagSetWith(t, "--server", "192.168.1.10"), Loaded{})
	if got := sources["Server.Host"]; got != SourceFlag {
		t.Errorf("Server.Host = %q, want %q", got, SourceFlag)
	}

	keys := flattenKeys(defaultLayers())
	for _, want := range []string{
		"Config.CanAddHost",
		"Config.Certificate.CanTrustInPc",
		"Client.Isolation.Metadata",
		"Server.Api.Host",
		"Server.BattleServerManager.Run",
		"Server.AnnounceMulticastGroups",
	} {
		if !slices.Contains(keys, want) {
			t.Errorf("defaultLayers() has no key %q", want)
		}
	}
}

// TestFileKeysReadsWhatTheFileSets: an absent file or a broken one is an empty
// set, not a failure: the screen shows the value either way.
func TestFileKeysReadsWhatTheFileSets(t *testing.T) {
	dir := t.TempDir()
	file := writeConfig(t, dir, "config.toml", "[Server]\nHost = \"192.168.1.50\"\n")
	if keys := fileKeys(file); !slices.Contains(keys, "Server.Host") {
		t.Errorf("fileKeys() = %v, missing Server.Host", keys)
	}
	if keys := fileKeys(filepath.Join(dir, "missing.toml")); len(keys) != 0 {
		t.Errorf("fileKeys() of a missing file = %v, want none", keys)
	}
	if keys := fileKeys(writeConfig(t, dir, "broken.toml", "not = [toml")); len(keys) != 0 {
		t.Errorf("fileKeys() of a broken file = %v, want none", keys)
	}
}

// TestSettingOriginNamesWhereTheValueLives: the layer alone does not tell a
// person where to change a value, so the origin names the place — the file, the
// variable or the argument — and a value that comes from above the file is the
// one a file edit cannot fix.
func TestSettingOriginNamesWhereTheValueLives(t *testing.T) {
	dir := t.TempDir()
	main := writeConfig(t, dir, "config.toml", "[Server]\nHost = \"192.168.1.50\"\n")
	game := writeConfig(t, dir, "config.age2.toml", "[Server]\nHost = \"192.168.1.60\"\n")
	t.Setenv(envPrefix()+"Config_Log", "true")

	loaded := Loaded{MainFile: main, GameFile: game, FilesToPrint: []string{main, game}}
	fs := flagSetWith(t, "--internet=false")

	cases := []struct {
		key  string
		want string
	}{
		// A value only the built-in layers have.
		{"Server.Stop", "the built-in defaults"},
		// The game file is applied over the main one, so it is the one named.
		{"Server.Host", "the file " + game},
		{"Config.Log", "the environment variable " + envPrefix() + "Config_Log"},
		{"Config.CanUseInternet", "the argument --internet"},
		// A key no layer set has no origin, and a screen says nothing about it.
		{"Config.SetupCommand.Unset", ""},
	}
	for _, c := range cases {
		if got := SettingOrigin(c.key, fs, loaded); got != c.want {
			t.Errorf("SettingOrigin(%q) = %q, want %q", c.key, got, c.want)
		}
	}
}

// TestSettingOriginNamesTheArgumentThatWritesTheSetting: the flag is named after
// what it does, not after the key it fills, and the sentence has to name the one
// a person typed.
func TestSettingOriginNamesTheArgumentThatWritesTheSetting(t *testing.T) {
	if got, want := SettingOrigin("Server.Start", flagSetWith(t, "--serverStart=true"), Loaded{}), "the argument --serverStart"; got != want {
		t.Errorf("SettingOrigin(Server.Start) = %q, want %q", got, want)
	}
}
