package goreleaser

import (
	"slices"
	"strings"
	"testing"
)

// TestLauncherConfigFollowsLauncherPlatforms pins the configurator archive
// contract: the same seven launcher targets, the CGO-free backend on Linux and
// macOS, no 386 build, and a root destination that cannot shadow bin/config.
func TestLauncherConfigFollowsLauncherPlatforms(t *testing.T) {
	previous := osArgs
	osArgs = []string{"test", "/legacy"}
	t.Cleanup(func() { osArgs = previous })

	archive := NewArchive("launcher", Targets64, nil)
	configurator := NewBinary("./gui/launcher/config", Targets64)
	configurator.AddTags(OSLinux.Goos(), "purego")
	configurator.AddTags(OSMacOS.Goos(), "purego")
	configurator.AddEnv(OSLinux.Goos(), "CGO_ENABLED=0")
	configurator.AddEnv(OSMacOS.Goos(), "CGO_ENABLED=0")
	archive.AddBinaryWithDestination(configurator, "config")

	found := make(map[string]bool)
	for _, current := range archive.Builds() {
		if current.Binary != "config" {
			t.Fatalf("unexpected binary %q", current.Binary)
		}
		found[current.ID] = true
		switch current.Goos[0] {
		case "linux", "darwin":
			if !slices.Equal(current.Tags, []string{"purego"}) {
				t.Errorf("%s tags = %v, want purego", current.ID, current.Tags)
			}
			if !slices.Equal(current.Env, []string{"CGO_ENABLED=0"}) {
				t.Errorf("%s env = %v, want CGO_ENABLED=0", current.ID, current.Env)
			}
		case "windows":
			if len(current.Tags) != 0 {
				t.Errorf("%s tags = %v, want none on Windows", current.ID, current.Tags)
			}
			if strings.Contains(current.ID, "_win7_") && current.Tool == "" {
				t.Errorf("%s has no legacy toolchain", current.ID)
			}
			if len(current.Go386) != 0 || strings.Contains(current.ID, "_386") {
				t.Errorf("%s is a 386 build, which no launcher archive carries", current.ID)
			}
		}
	}

	for _, id := range []string{
		"config_win7_amd64",
		"config_win10_amd64",
		"config_win10_arm64",
		"config_linux_amd64",
		"config_linux_arm64",
		"config_mac_amd64",
		"config_mac_arm64",
	} {
		if !found[id] {
			t.Errorf("missing build %s", id)
		}
	}
	if len(found) != 7 {
		t.Errorf("got %d builds: %v", len(found), found)
	}

	// The full archive clones the launcher, so the same binary must appear as
	// launcher/config and keep its platform settings.
	full := archive.CloneWithFilesPrefix("launcher")
	for _, current := range full.Builds() {
		if current.Binary != "launcher/config" {
			t.Fatalf("cloned binary = %q, want launcher/config", current.Binary)
		}
		if current.Goos[0] == "linux" || current.Goos[0] == "darwin" {
			if !slices.Equal(current.Tags, []string{"purego"}) {
				t.Errorf("cloned %s tags = %v", current.ID, current.Tags)
			}
		}
	}
}
