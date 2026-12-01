package launcher

import (
	"os"
	"testing"

	"github.com/spf13/pflag"
)

// loadWithFlags resolves a configuration with a flag set built the way a
// frontend builds it, from a directory with no config file so the defaults and
// the flags are all there is.
func loadWithFlags(t *testing.T, args []string) (Values, *Configuration) {
	t.Helper()
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(previous); err != nil {
			t.Errorf("restore working directory: %v", err)
		}
	})

	var configFile, gameConfigFile, gameID, output string
	values := Values{
		ConfigFile:     &configFile,
		GameConfigFile: &gameConfigFile,
		GameID:         &gameID,
		Output:         &output,
	}
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	fs.Usage = func() {}
	if err := BindFlags(fs, values); err != nil {
		t.Fatal(err)
	}
	if err := fs.Parse(args); err != nil {
		t.Fatal(err)
	}
	configuration, _, err := LoadConfig(fs, values, Discard{})
	if err != nil {
		t.Fatal(err)
	}
	return values, configuration
}

// TestClientPathFlagsReachTheConfiguration: Client.Path and
// Client.Isolation.Path had no flag before, so a window could not set them for
// one run without writing config.toml.
func TestClientPathFlagsReachTheConfiguration(t *testing.T) {
	_, configuration := loadWithFlags(t, []string{
		"--clientPath", "C:/games/age2",
		"--isolationPath", "C:/iso/age2",
	})
	if configuration.Client.Path != "C:/games/age2" {
		t.Errorf("Client.Path = %q, want the flag value", configuration.Client.Path)
	}
	if configuration.Client.Isolation.Path != "C:/iso/age2" {
		t.Errorf("Client.Isolation.Path = %q, want the flag value", configuration.Client.Isolation.Path)
	}
}

// TestClientPathFlagsAreOptional: without them, the resolved configuration is
// the one the launcher always had.
func TestClientPathFlagsAreOptional(t *testing.T) {
	_, configuration := loadWithFlags(t, nil)
	if configuration.Client.Path != "auto" {
		t.Errorf("Client.Path = %q, want auto", configuration.Client.Path)
	}
	if configuration.Client.Isolation.Path != "" {
		t.Errorf("Client.Isolation.Path = %q, want the empty default", configuration.Client.Isolation.Path)
	}
}
