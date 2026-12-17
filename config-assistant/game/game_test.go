package game

import (
	"os"
	"path/filepath"
	"testing"

	agegame "github.com/luskaner/ageServer/common/game"
)

func TestIdentifyByMarker(t *testing.T) {
	for _, info := range agegame.Catalog {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, GameExe(info.ID)), []byte("exe"), 0o644); err != nil {
			t.Fatal(err)
		}
		identified, ok := Identify(dir)
		if !ok || identified != info.ID {
			t.Fatalf("%s: identified %q, %v", info.ID, identified, ok)
		}
		if err := ValidateFolder(dir, info.ID); err != nil {
			t.Fatalf("%s: %v", info.ID, err)
		}
	}
}

func TestValidateFolderRejectsAnotherGame(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, GameExe(agegame.AoE2)), []byte("exe"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ValidateFolder(dir, agegame.AoE3); err == nil {
		t.Fatal("the folder holds AoE II, not AoE III")
	}
	if err := ValidateFolder(dir, "unknown"); err == nil {
		t.Fatal("an unsupported game must fail")
	}
}

func TestAppIDs(t *testing.T) {
	want := map[string]string{
		agegame.AoE1: "1017900",
		agegame.AoE2: "813780",
		agegame.AoE3: "933110",
		agegame.AoE4: "1466860",
		agegame.AoM:  "1934680",
		agegame.DoW:  "3556750",
	}
	for gameID, appID := range want {
		if got := AppID(gameID); got != appID {
			t.Fatalf("%s app id %q, want %q", gameID, got, appID)
		}
	}
}

func TestIsWindowsApps(t *testing.T) {
	for _, path := range []string{
		`C:\Program Files\WindowsApps\Microsoft.AgeOfEmpires2_1.0.0.0_x64__8wekyb3d8bbwe`,
		"C:/XboxGames/WindowsApps/Game",
	} {
		if !IsWindowsApps(path) {
			t.Fatalf("%q is a Microsoft Store path", path)
		}
	}
	if IsWindowsApps(`D:\SteamLibrary\steamapps\common\AoE2DE`) {
		t.Fatal("a Steam path is not WindowsApps")
	}
}

func TestManualFound(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, GameExe(agegame.AoE4)), []byte("exe"), 0o644); err != nil {
		t.Fatal(err)
	}
	found := ManualFound(dir, agegame.AoE4)
	if found.ID != agegame.AoE4 || found.AppID != "1466860" || found.Source != SourceFolder {
		t.Fatalf("found %+v", found)
	}
	if found.Name != "Age of Empires IV: AE" {
		t.Fatalf("name %q", found.Name)
	}
}
