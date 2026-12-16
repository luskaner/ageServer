package userdata

import (
	"path/filepath"
	"strings"
	"testing"

	agegame "github.com/luskaner/ageServer/common/game"

	"github.com/luskaner/ageServer/config-assistant/targetos"
)

func TestGameFolderFollowsTheLauncher(t *testing.T) {
	base := filepath.Join("C:", "Users", "me")
	want := filepath.Join(base, "Games", "Age of Empires 2 DE")
	if got := GameFolder(base, agegame.AoE2); got != want {
		t.Fatalf("GameFolder = %q, want %q", got, want)
	}
	want4 := filepath.Join(base, "My Games", "Age of Empires IV")
	if got := GameFolder(base, agegame.AoE4); got != want4 {
		t.Fatalf("AoE IV GameFolder = %q, want %q", got, want4)
	}
}

func TestCompleteProfileAddsDocumentsOnlyWhereTheGameNeedsIt(t *testing.T) {
	profile := "dosdevices/c:/users/steamuser"
	if got := CompleteProfile(profile, agegame.AoE2); got != profile {
		t.Fatalf("AoE II keeps the profile: %q", got)
	}
	got := CompleteProfile(profile, agegame.AoE4)
	if got != "dosdevices/c:/users/steamuser/Documents" {
		t.Fatalf("AoE IV: %q", got)
	}
	if again := CompleteProfile(got, agegame.AoE4); again != got {
		t.Fatalf("Documents was added twice: %q", again)
	}
}

func TestDecisionValidate(t *testing.T) {
	auto := Decision{Isolate: true, Auto: true}
	if err := auto.Validate(targetos.Windows); err != nil {
		t.Fatalf("Windows auto: %v", err)
	}
	if err := auto.Validate(targetos.Unix); err == nil {
		t.Fatal("Unix cannot derive the base")
	}
	explicit := Decision{Isolate: true, Base: "/home/me/prefix"}
	if err := explicit.Validate(targetos.Unix); err != nil {
		t.Fatalf("Unix explicit: %v", err)
	}
	relative := Decision{Isolate: true, Base: "prefix"}
	if err := relative.Validate(targetos.Unix); err == nil {
		t.Fatal("a relative base is not usable")
	}
	off := Decision{}
	if err := off.Validate(targetos.Unix); err != nil {
		t.Fatalf("without isolation no path is needed: %v", err)
	}
}

func TestModes(t *testing.T) {
	isolated := Decision{Isolate: true}
	profiles, metadata := isolated.Modes(agegame.AoE1)
	if profiles != "true" || metadata != "required" {
		t.Fatalf("AoE I has no metadata: %q %q", profiles, metadata)
	}
	profiles, metadata = isolated.Modes(agegame.AoE2)
	if profiles != "true" || metadata != "true" {
		t.Fatalf("AoE II isolates both: %q %q", profiles, metadata)
	}
	shared := Decision{Isolate: false}
	profiles, metadata = shared.Modes(agegame.AoE2)
	if profiles != "required" || metadata != "required" {
		t.Fatalf("without isolation both stay required: %q %q", profiles, metadata)
	}
	profiles, metadata = isolated.Modes(agegame.DoW)
	if profiles != "true" || metadata != "required" {
		t.Fatalf("DoW: DE has no metadata: %q %q", profiles, metadata)
	}
}

func TestLauncherValue(t *testing.T) {
	if got := (Decision{Isolate: true, Auto: true}).LauncherValue(targetos.Windows); got != WindowsAuto {
		t.Fatalf("auto = %q", got)
	}
	if got := (Decision{Isolate: true, Base: `/home/me/pfx`}).LauncherValue(targetos.Unix); got != "/home/me/pfx" {
		t.Fatalf("unix = %q", got)
	}
	if got := (Decision{Isolate: true, Base: `/home/me/pfx`}).LauncherValue(targetos.Windows); !strings.Contains(got, `\`) {
		t.Fatalf("windows separators = %q", got)
	}
}

func TestNormalizePath(t *testing.T) {
	if got := NormalizePath(`C:/Users/me/Documents`, targetos.Windows); got != `C:\Users\me\Documents` {
		t.Fatalf("windows: %q", got)
	}
	if got := NormalizePath(`C:\users\steamuser\Documents`, targetos.Unix); got != "C:/users/steamuser/Documents" {
		t.Fatalf("unix: %q", got)
	}
}
