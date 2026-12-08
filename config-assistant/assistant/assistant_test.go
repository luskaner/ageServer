package assistant

import (
	"testing"

	agegame "github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/config-assistant/game"
	"github.com/luskaner/ageServer/config-assistant/launchercfg"
	"github.com/luskaner/ageServer/config-assistant/targetos"
	"github.com/luskaner/ageServer/config-assistant/templates"
)

func TestOwnedSelection(t *testing.T) {
	entries := []templates.DLC{
		{ID: "1389240", Name: "Lords of the West"},
		{ID: "1557210", Name: "Dawn of the Dukes"},
		{ID: "1869820", Name: "Dynasties of India"},
		{ID: "2141580", Name: "Return of Rome"},
	}
	owned := map[string]bool{"1389240": true, "1557210": true, "1869820": true, "999": true}
	selection := ownedSelection(entries, owned)
	if len(selection) != 3 || !selection["1389240"] || !selection["1557210"] || !selection["1869820"] {
		t.Fatalf("selection = %v, want the three owned entries", selection)
	}
	if len(ownedSelection(entries, nil)) != 0 {
		t.Fatal("no owned app means no DLC")
	}
}

func TestCertificateModeControlsTheLauncherSettings(t *testing.T) {
	a := &Assistant{
		useEmu:          true,
		generalLoaded:   true,
		certificateMode: CertificateModeEmulator,
		general:         launchercfg.General{CanAddHost: true, CanTrustInPc: "auto"},
	}
	a.applyCertificateModeLocked()
	if !a.args.OverrideHostsCerts || a.general.CanAddHost || a.general.CanTrustInPc != "false" {
		t.Fatalf("emulator mode = args %v, hosts %v, trust %q", a.args, a.general.CanAddHost, a.general.CanTrustInPc)
	}

	a.certificateMode = "local"
	a.applyCertificateModeLocked()
	if a.args.OverrideHostsCerts || !a.general.CanAddHost || a.general.CanTrustInPc != "local" {
		t.Fatalf("system mode = args %v, hosts %v, trust %q", a.args, a.general.CanAddHost, a.general.CanTrustInPc)
	}

	a.certificateMode = "false"
	a.applyCertificateModeLocked()
	if a.args.OverrideHostsCerts || a.general.CanAddHost || a.general.CanTrustInPc != "false" {
		t.Fatalf("no-change mode = args %v, hosts %v, trust %q", a.args, a.general.CanAddHost, a.general.CanTrustInPc)
	}
}

func TestOfficialCertificateModeDefaultsToAutomatic(t *testing.T) {
	a := &Assistant{
		generalLoaded: true,
		general:       launchercfg.General{CanAddHost: false, CanTrustInPc: "false"},
	}
	a.applyCertificateModeLocked()
	if got := a.certificateModeLocked(); got != "auto" {
		t.Fatalf("official certificate mode = %q, want auto", got)
	}
	if !a.general.CanAddHost || a.general.CanTrustInPc != "auto" || a.args.OverrideHostsCerts {
		t.Fatalf("official defaults = hosts %v, trust %q, overrides %v", a.general.CanAddHost, a.general.CanTrustInPc, a.args.OverrideHostsCerts)
	}

	a.useEmu = true
	a.certificateMode = CertificateModeEmulator
	a.applyCertificateModeLocked()
	if a.general.CanAddHost || a.general.CanTrustInPc != "false" || !a.args.OverrideHostsCerts {
		t.Fatalf("Goldberg again = hosts %v, trust %q, overrides %v", a.general.CanAddHost, a.general.CanTrustInPc, a.args.OverrideHostsCerts)
	}
}

func TestSimpleModeReplacesOfficialSourceWithSteam(t *testing.T) {
	install := `C:\SteamLibrary\steamapps\common\AoE2DE`
	a := &Assistant{
		gameID:     agegame.AoE2,
		target:     targetos.Windows,
		gameSource: GameSourceSteamOfficial,
		useEmu:     false,
		installs: []game.Found{{
			ID:     agegame.AoE2,
			Source: game.SourceSteam,
			Path:   install,
		}},
		notes: make(map[string]string),
	}
	a.applySimpleDefaultsLocked()
	if !a.useEmu || a.gameSource != GameSourceSteam || a.gameDir != install {
		t.Fatalf("simple after official = useEmu %v, source %q, game %q", a.useEmu, a.gameSource, a.gameDir)
	}
	if a.certificateMode != CertificateModeEmulator {
		t.Fatalf("simple certificate mode = %q, want the emulator", a.certificateMode)
	}
}

func TestSourceChoicesWithoutDetection(t *testing.T) {
	a := &Assistant{
		gameID:   agegame.AoE2,
		target:   targetos.Windows,
		installs: []game.Found{},
		notes:    make(map[string]string),
	}

	for _, source := range []string{GameSourceSteam, GameSourceSteamOfficial, GameSourceStore} {
		if err := a.selectGameSourceLocked(source); err == nil {
			t.Fatalf("%s was accepted without a detected installation", source)
		}
	}

	if err := a.selectGameSourceLocked(GameSourceFolder); err != nil {
		t.Fatalf("manual Steam folder source: %v", err)
	}
	if !a.useEmu || a.gameSource != GameSourceFolder || a.gameDirOK {
		t.Fatalf("manual folder without a path = useEmu %v, source %q, game %v", a.useEmu, a.gameSource, a.gameDirOK)
	}

	if err := a.selectGameSourceLocked(GameSourceAuto); err != nil {
		t.Fatalf("automatic source: %v", err)
	}
	if a.useEmu || a.gameSource != GameSourceAuto || !a.gameDirOK {
		t.Fatalf("automatic = useEmu %v, source %q, game %v", a.useEmu, a.gameSource, a.gameDirOK)
	}
}

func TestDetectedSourcesWithoutDetection(t *testing.T) {
	unix := &Assistant{
		gameID:   agegame.AoE2,
		target:   targetos.Unix,
		installs: []game.Found{},
		notes:    make(map[string]string),
	}
	for _, source := range []string{GameSourceSteam, GameSourceSteamOfficial, GameSourceSteamWine, GameSourceSteamCrossOver} {
		if err := unix.selectGameSourceLocked(source); err == nil {
			t.Fatalf("%s was accepted without a detected Steam installation", source)
		}
	}

	store := &Assistant{
		gameID:   agegame.AoE3,
		target:   targetos.Windows,
		installs: []game.Found{},
		notes:    make(map[string]string),
	}
	if err := store.selectGameSourceLocked(GameSourceStore); err == nil {
		t.Fatal("the Microsoft Store source was accepted without a registration")
	}
}

func TestOfficialClientExecutable(t *testing.T) {
	cases := map[string]string{
		GameSourceAuto:           "auto",
		GameSourceSteamOfficial:  "steam",
		GameSourceStore:          "msstore",
		GameSourceSteamWine:      "steam_wine",
		GameSourceSteamCrossOver: "steam_crossover",
	}
	for source, want := range cases {
		if got := officialClientExecutable(source); got != want {
			t.Fatalf("%s = %q, want %q", source, got, want)
		}
	}
}

func TestSteamOfficialAvailability(t *testing.T) {
	cases := []struct {
		game string
		goos string
		want bool
	}{
		{agegame.AoE3, "windows", true},
		{agegame.AoE3, "linux", true},
		{agegame.AoE3, "darwin", false},
		{agegame.AoE2, "darwin", true},
	}
	for _, test := range cases {
		if got := steamOfficialAvailable(test.game, test.goos); got != test.want {
			t.Fatalf("%s on %s = %v, want %v", test.game, test.goos, got, test.want)
		}
	}
}

func TestSteamOfficialSource(t *testing.T) {
	a := &Assistant{
		gameID: agegame.AoE2,
		target: targetos.Windows,
		installs: []game.Found{{
			ID:     agegame.AoE2,
			Source: game.SourceSteam,
		}},
		notes: make(map[string]string),
	}
	if err := a.selectGameSourceLocked(GameSourceSteamOfficial); err != nil {
		t.Fatalf("official Steam source: %v", err)
	}
	if a.useEmu || a.gameSource != GameSourceSteamOfficial || !a.gameDirOK {
		t.Fatalf("official Steam = useEmu %v, source %q, game %v", a.useEmu, a.gameSource, a.gameDirOK)
	}
}

func TestSteamWineSourcesAreUnixOnly(t *testing.T) {
	unix := &Assistant{
		gameID: agegame.AoE3,
		target: targetos.Unix,
		installs: []game.Found{{
			ID:     agegame.AoE3,
			Source: game.SourceSteam,
		}},
		notes: make(map[string]string),
	}
	for _, source := range []string{GameSourceSteamWine, GameSourceSteamCrossOver} {
		if err := unix.selectGameSourceLocked(source); err != nil {
			t.Fatalf("%s source: %v", source, err)
		}
		if unix.useEmu || unix.gameSource != source || !unix.gameDirOK {
			t.Fatalf("%s = useEmu %v, source %q, game %v", source, unix.useEmu, unix.gameSource, unix.gameDirOK)
		}
	}

	windows := &Assistant{
		gameID: agegame.AoE3,
		target: targetos.Windows,
		notes:  make(map[string]string),
	}
	for _, source := range []string{GameSourceSteamWine, GameSourceSteamCrossOver} {
		if err := windows.selectGameSourceLocked(source); err == nil {
			t.Fatalf("%s was accepted on a Windows target", source)
		}
	}
}

func TestMicrosoftStoreSourceIsWindowsOnly(t *testing.T) {
	a := &Assistant{
		gameID: agegame.AoE3,
		target: targetos.Unix,
		notes:  make(map[string]string),
	}
	if err := a.selectGameSourceLocked(GameSourceStore); err == nil {
		t.Fatal("the Microsoft Store source was accepted on a Unix target")
	}
}

func TestCloneSelectionIsACopy(t *testing.T) {
	original := map[string]bool{"1": true}
	cloned := cloneSelection(original)
	cloned["2"] = true
	if !original["1"] || original["2"] {
		t.Fatalf("the original changed: %v", original)
	}
}
