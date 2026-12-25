package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/pflag"

	"github.com/luskaner/ageServer/server/internal"
)

func TestInitConfigProgressionDefaultsAndParsing(t *testing.T) {
	resetState(t)
	cfgFile := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(cfgFile, []byte("# defaults\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	values.CfgFile = cfgFile
	cfg, _ := initConfig(pflag.NewFlagSet("test", pflag.ContinueOnError))
	if cfg.Progression != (internal.Progression{}) {
		t.Fatalf("Progression defaults = %+v, want every key false", cfg.Progression)
	}

	content := "[Progression]\nEnabled = true\nAvatarStats = true\nPlayFabGauntlet = true\n"
	if err := os.WriteFile(cfgFile, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	values.CfgFile = cfgFile
	cfg, _ = initConfig(pflag.NewFlagSet("test", pflag.ContinueOnError))
	if !cfg.Progression.Enabled || !cfg.Progression.AvatarStats || !cfg.Progression.PlayFabGauntlet {
		t.Fatalf("Progression parsed = %+v", cfg.Progression)
	}
	if cfg.Progression.XP || cfg.Progression.Items || cfg.Progression.Currency {
		t.Fatalf("unset Progression keys became true: %+v", cfg.Progression)
	}

	old := internal.ProgressionConfigRuntime
	t.Cleanup(func() { internal.ProgressionConfigRuntime = old })
	applyProgressionConfig(cfg)
	if !internal.ProgressionAvatarStatsEnabled() {
		t.Fatal("AvatarStats should be active after applyProgressionConfig")
	}
	if internal.ProgressionActive(internal.ProgressionXP) {
		t.Fatal("XP should stay inactive")
	}
}
