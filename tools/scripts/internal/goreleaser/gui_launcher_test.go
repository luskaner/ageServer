package goreleaser

import (
	"slices"
	"strings"
	"testing"
)

// TestGuiLauncherFollowsLauncherPlatforms is the packaging contract of the
// window: it *is* the launcher, so it ships under the archive's own name (the
// destination, not the module path's last element), with
// the fork's legacy toolchain on Windows 7 and the Wails CGO-free backend on
// Linux and macOS.
//
// The launcher archive is x86-64/ARM64 only, so it must not be built for 386:
// that binary would fit no archive, and its helpers would be 64-bit anyway.
func TestGuiLauncherFollowsLauncherPlatforms(t *testing.T) {
	previous := osArgs
	osArgs = []string{"test", "/legacy"}
	t.Cleanup(func() { osArgs = previous })

	archive := NewArchive("launcher", Targets64, nil)
	gui := NewBinary("./gui/launcher/main", Targets64)
	gui.AddTags(OSLinux.Goos(), "purego")
	gui.AddTags(OSMacOS.Goos(), "purego")
	gui.AddEnv(OSLinux.Goos(), "CGO_ENABLED=0")
	gui.AddEnv(OSMacOS.Goos(), "CGO_ENABLED=0")
	archive.AddBinaryWithDestination(gui, "launcher")

	found := make(map[string]bool)
	for _, current := range archive.Builds() {
		if current.Binary != "launcher" {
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
		"launcher_win7_amd64",
		"launcher_win10_amd64",
		"launcher_win10_arm64",
		"launcher_linux_amd64",
		"launcher_linux_arm64",
		"launcher_mac_amd64",
		"launcher_mac_arm64",
	} {
		if !found[id] {
			t.Errorf("missing build %s", id)
		}
	}
	if len(found) != 7 {
		t.Errorf("got %d builds: %v", len(found), found)
	}
}

// TestGuiLauncherKeepsTagsWhenCloned: the full archive clones the launcher
// binaries, and the clone must keep the platform build settings.
func TestGuiLauncherKeepsTagsWhenCloned(t *testing.T) {
	gui := NewBinary("./gui/launcher/main", Targets64)
	gui.AddTags(OSLinux.Goos(), "purego")
	gui.AddEnv(OSLinux.Goos(), "CGO_ENABLED=0")

	launcher := NewArchive("launcher", Targets64, nil)
	launcher.AddBinaryWithDestination(gui, "launcher")
	full := launcher.CloneWithFilesPrefix("launcher")

	for _, current := range full.Builds() {
		if current.Goos[0] == "linux" && !slices.Equal(current.Tags, []string{"purego"}) {
			t.Fatalf("%s lost its tags: %v", current.ID, current.Tags)
		}
	}
}
