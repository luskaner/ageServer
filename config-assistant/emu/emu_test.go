package emu

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	agegame "github.com/luskaner/ageServer/common/game"

	"github.com/luskaner/ageServer/config-assistant/targetos"
	"github.com/luskaner/ageServer/config-assistant/usercfg"
)

// fixture builds a fake emulator source and a fake full release.
func fixture(t *testing.T) (sourceDir string, fullDir string) {
	t.Helper()
	root := t.TempDir()
	sourceDir = filepath.Join(root, "emulator", "release", "steamclient_experimental")
	fullDir = filepath.Join(root, "full")
	if err := os.MkdirAll(sourceDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(fullDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range EmulatorFiles {
		content := "binary"
		if name == ColdClientLoader {
			content = "[SteamClient]\r\nExe=old.exe\r\nAppId=1\r\n; keep me\r\n\r\n[Injection]\r\nDllsToInjectFolder=.\r\n"
		}
		if err := os.WriteFile(filepath.Join(sourceDir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{
		"ageServerLauncherCompanion_Age2FakeOnline_release_1.0.0.0.dll",
		"ageServerLauncherCompanion_Age3FakeOnline_release_1.0.0.0.dll",
		"ageServerLauncherCompanion_AgeFakeHostsCerts_release_1.0.0.0.dll",
		"ageServerLauncherCompanion_AgeFakeSignKey_release_1.0.0.0.dll",
	} {
		if err := os.WriteFile(filepath.Join(fullDir, name), []byte("dll"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return sourceDir, fullDir
}

func planFor(t *testing.T, sourceDir string, fullDir string, gameID string) Plan {
	t.Helper()
	root := t.TempDir()
	gameDir := filepath.Join(root, "game")
	emuDir := filepath.Join(root, "emulator")
	if err := os.MkdirAll(gameDir, 0o755); err != nil {
		t.Fatal(err)
	}
	return Plan{
		Target:         targetos.Current(),
		GameID:         gameID,
		GameDir:        gameDir,
		EmuDir:         emuDir,
		EmuSourceDir:   sourceDir,
		FullReleaseDir: fullDir,
		User:           usercfg.Values{AccountName: "player", AccountSteamID: "76561198000000000", Language: "french", IPCountry: "ES"},
		DLCs:           map[string]bool{"2141580": true},
		Stamp:          "20260101-000000",
	}
}

func TestApplyWritesTheReadmeLayout(t *testing.T) {
	sourceDir, fullDir := fixture(t)
	plan := planFor(t, sourceDir, fullDir, agegame.AoE2)
	result, err := Apply(plan)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Backups) != 0 {
		t.Fatalf("a fresh installation has nothing to back up: %v", result.Backups)
	}
	for _, name := range []string{
		"steamclient.dll",
		"steamclient64.dll",
		"ColdClientLoader.ini",
		"steamclient_loader_x64.exe",
		"dlls/ageServerLauncherCompanion_Age2FakeOnline_release_1.0.0.0.dll",
		"steam_settings/supported_languages.txt",
		"steam_settings/achievements.json",
		"steam_settings/configs.app.ini",
		"steam_settings/configs.user.ini",
	} {
		if _, err := os.Stat(filepath.Join(plan.EmuDir, name)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(plan.EmuDir, "saves")); err != nil {
		t.Fatal("the saves folder was not created")
	}
	loader, err := os.ReadFile(filepath.Join(plan.EmuDir, "ColdClientLoader.ini"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Exe=" + filepath.Join(plan.GameDir, "AoE2DE_s.exe"),
		"AppId=813780",
		"DllsToInjectFolder=dlls",
		"; keep me",
	} {
		if !strings.Contains(string(loader), want) {
			t.Fatalf("missing %q in:\n%s", want, loader)
		}
	}
	app, err := os.ReadFile(filepath.Join(plan.EmuDir, "steam_settings", "configs.app.ini"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(app), "\n2141580=Age of Empires II: Definitive Edition - Return of Rome") {
		t.Fatalf("the selected DLC is not uncommented:\n%s", app)
	}
	if strings.Contains(string(app), "\n#2141580=") {
		t.Fatal("the selected DLC is still commented")
	}
	user, err := os.ReadFile(filepath.Join(plan.EmuDir, "steam_settings", "configs.user.ini"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(user), "account_name=player") || !strings.Contains(string(user), "language=french") {
		t.Fatalf("user values:\n%s", user)
	}
	languages, err := os.ReadFile(filepath.Join(plan.EmuDir, "steam_settings", "supported_languages.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if count := len(strings.Fields(string(languages))); count != 17 {
		t.Fatalf("AoE II has 17 languages, got %d", count)
	}
}

func TestApplyIsIdempotentAndKeepsManualDLCs(t *testing.T) {
	sourceDir, fullDir := fixture(t)
	plan := planFor(t, sourceDir, fullDir, agegame.AoE3)
	if _, err := Apply(plan); err != nil {
		t.Fatal(err)
	}
	appPath := filepath.Join(plan.EmuDir, "steam_settings", "configs.app.ini")
	content, err := os.ReadFile(appPath)
	if err != nil {
		t.Fatal(err)
	}
	// The user uncomments a DLC by hand after the run.
	manual := strings.Replace(string(content), "#2477660=", "2477660=", 1)
	if err := os.WriteFile(appPath, []byte(manual), 0o644); err != nil {
		t.Fatal(err)
	}
	plan.DLCs = map[string]bool{}
	plan.Stamp = "20260102-000000"
	result, err := Apply(plan)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Backups) == 0 {
		t.Fatal("a re-run has to back up the files it replaces")
	}
	content, err = os.ReadFile(appPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "\n2477660=") {
		t.Fatalf("the manual DLC was lost:\n%s", content)
	}
}

func TestAvailableDLLsFollowTheReadme(t *testing.T) {
	names := func(gameID string) []string {
		var values []string
		for _, dll := range AvailableDLLs(gameID) {
			values = append(values, dll.Name)
		}
		return values
	}
	if got := strings.Join(names(agegame.AoE1), ","); got != "AgeFakeHostsCerts,AgeFakeSignKey" {
		t.Fatalf("AoE I: %s", got)
	}
	if got := strings.Join(names(agegame.AoE2), ","); got != "Age2FakeOnline,AgeFakeHostsCerts,AgeFakeSignKey" {
		t.Fatalf("AoE II: %s", got)
	}
	if got := strings.Join(names(agegame.AoE3), ","); got != "Age3FakeOnline,AgeFakeHostsCerts,AgeFakeSignKey" {
		t.Fatalf("AoE III: %s", got)
	}
	if got := strings.Join(names(agegame.AoE4), ","); got != "AgeFakeHostsCerts,AgeFakeSignKey" {
		t.Fatalf("AoE IV: %s", got)
	}
	for _, dll := range AvailableDLLs(agegame.AoE3) {
		if dll.Name == DLLAge3FakeOnline && !dll.Required {
			t.Fatal("Age3FakeOnline is always installed")
		}
	}
	// AoE I's signing key is optional; every other game's is required.
	if dlls := AvailableDLLs(agegame.AoE1); dlls[1].Required {
		t.Fatal("AgeFakeSignKey is optional on AoE I")
	}
}

func TestSystemCertificatesDeployOnlyTheNeededDLLs(t *testing.T) {
	selected, err := selectedDLLs(Plan{GameID: agegame.AoE2, SystemCertificates: true})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(selected, ","), DLLAgeFakeHostsCerts) {
		t.Fatalf("the hosts-and-certificate DLL was deployed with system certificates: %v", selected)
	}
	for _, want := range []string{DLLAge2FakeOnline, DLLAgeFakeSignKey} {
		if !strings.Contains(strings.Join(selected, ","), want) {
			t.Fatalf("%s is still needed: %v", want, selected)
		}
	}
	selected, err = selectedDLLs(Plan{GameID: agegame.AoE1, SystemCertificates: true})
	if err != nil {
		t.Fatalf("a game with no remaining DLLs is still a valid system layout: %v", err)
	}
	if len(selected) != 0 {
		t.Fatalf("AoE I needs no emulator DLL with system certificates: %v", selected)
	}
}

func TestSystemCertificatesRemoveTheStaleHostsDLL(t *testing.T) {
	root := t.TempDir()
	dlls := filepath.Join(root, "dlls")
	if err := os.MkdirAll(dlls, 0o755); err != nil {
		t.Fatal(err)
	}
	hosts := filepath.Join(dlls, "AgeFakeHostsCerts_v1.dll")
	keep := filepath.Join(dlls, "Age2FakeOnline_v1.dll")
	for _, path := range []string{hosts, keep} {
		if err := os.WriteFile(path, []byte("dll"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	result := Result{}
	if err := removeDLLs(root, DLLAgeFakeHostsCerts, "20260101-000000", &result); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(hosts); !os.IsNotExist(err) {
		t.Fatalf("the stale hosts DLL is still there: %v", err)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("an unrelated DLL was removed: %v", err)
	}
	if len(result.Backups) == 0 {
		t.Fatal("removing the managed DLL should keep a backup")
	}
}

func TestValidateEmuDirRefusesTheGameFolder(t *testing.T) {
	root := t.TempDir()
	gameDir := filepath.Join(root, "game")
	if err := os.MkdirAll(gameDir, 0o755); err != nil {
		t.Fatal(err)
	}
	target := targetos.Current()
	if err := ValidateEmuDir(filepath.Join(gameDir, "emu"), gameDir, target); err == nil {
		t.Fatal("the emulator folder cannot be inside the game")
	}
	if err := ValidateEmuDir(filepath.Join(root, "emu"), gameDir, target); err != nil {
		t.Fatalf("a sibling folder is fine: %v", err)
	}
}

func TestValidateEmuDirSkipsTheFilesystemForAnotherTarget(t *testing.T) {
	// A path from another target must not be created or stat'ed, and is
	// judged by that target's conventions.
	if targetos.Current() == targetos.Windows {
		if err := ValidateEmuDir("/emu", "/game", targetos.Unix); err != nil {
			t.Fatalf("syntactic validation only: %v", err)
		}
		return
	}
	if err := ValidateEmuDir(`D:\emu`, `D:\game`, targetos.Windows); err != nil {
		t.Fatalf("syntactic validation only: %v", err)
	}
	if err := ValidateEmuDir(`D:\game\emu`, `D:\game`, targetos.Windows); err == nil {
		t.Fatal("the emulator folder cannot be inside the game")
	}
	if err := ValidateEmuDir("relative", "D:\\game", targetos.Windows); err == nil {
		t.Fatal("a relative Windows path has to be rejected")
	}
	if err := ValidateEmuDir("relative", "/game", targetos.Unix); err == nil {
		t.Fatal("a relative Unix path has to be rejected")
	}
}
