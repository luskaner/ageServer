package steam

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

const manifestFixture = `"AppState"
{
	"appid"		"813780"
	"installdir"		"AoE2DE"
	"InstalledDepots"
	{
		"813781"
		{
			"manifest"		"1"
			"size"		"100"
		}
		"1557210"
		{
			"manifest"		"2"
		}
	}
	"SharedDepots"
	{
		"228990"		"228980"
	}
}
`

const loginUsersFixture = `"users"
{
	"76561198000000000"
	{
		"AccountName"		"player"
		"PersonaName"		"Player"
		"MostRecent"		"0"
		"Timestamp"		"1"
	}
	"76561198000000001"
	{
		"AccountName"		"other"
		"PersonaName"		"Other"
		"MostRecent"		"1"
		"Timestamp"		"2"
	}
}
`

func writeFixture(t *testing.T, path string, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("create %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestLibraryFolder(t *testing.T) {
	gameDir := filepath.Join(t.TempDir(), "library", "steamapps", "common", "AoE2DE")
	want := filepath.Join(filepath.Dir(filepath.Dir(gameDir)))
	got, err := LibraryFolder(gameDir)
	if err != nil {
		t.Fatalf("LibraryFolder: %v", err)
	}
	if got != want {
		t.Fatalf("LibraryFolder = %q, want %q", got, want)
	}
	if _, err := LibraryFolder(filepath.Join(t.TempDir(), "Games", "AoE2DE")); err == nil {
		t.Fatal("a folder outside steamapps/common is not a Steam library")
	}
	if _, err := LibraryFolder(""); err == nil {
		t.Fatal("an empty folder is refused")
	}
}

func TestInstalledDepots(t *testing.T) {
	steamapps := filepath.Join(t.TempDir(), "steamapps")
	writeFixture(t, filepath.Join(steamapps, "appmanifest_813780.acf"), manifestFixture)
	depots, err := InstalledDepots(steamapps, "813780")
	if err != nil {
		t.Fatalf("InstalledDepots: %v", err)
	}
	for _, id := range []string{"813781", "1557210", "228990", "228980"} {
		if !depots[id] {
			t.Errorf("depot %s is missing from %v", id, depots)
		}
	}
	if depots["813780"] {
		t.Error("the app id itself is not a depot")
	}
}

func TestInstalledDepotsWithoutManifest(t *testing.T) {
	steamapps := filepath.Join(t.TempDir(), "steamapps")
	if _, err := InstalledDepots(steamapps, "813780"); err == nil {
		t.Fatal("a copy installed outside Steam has no manifest and is reported")
	}
	if _, err := InstalledDepots(steamapps, ""); err == nil {
		t.Fatal("a game without an app id is refused")
	}
}

func TestLocalAccount(t *testing.T) {
	library := t.TempDir()
	steamapps := filepath.Join(library, "steamapps")
	writeFixture(t, filepath.Join(library, "config", "loginusers.vdf"), loginUsersFixture)
	account, ok := LocalAccount(steamapps)
	if !ok {
		t.Fatal("the most recent account was not found")
	}
	if account.SteamID != "76561198000000001" || account.Persona != "Other" {
		t.Fatalf("account = %+v, want the MostRecent one", account)
	}
	if _, ok := LocalAccount(filepath.Join(t.TempDir(), "steamapps")); ok {
		t.Fatal("a library without loginusers.vdf has no account")
	}
}

func TestClaimedSteamID(t *testing.T) {
	id, err := claimedSteamID(claimedIDPrefix + "76561198000000000")
	if err != nil || id != "76561198000000000" {
		t.Fatalf("claimedSteamID = %q, %v", id, err)
	}
	for _, claimed := range []string{
		"",
		"https://example.com/openid/id/76561198000000000",
		claimedIDPrefix + "not-a-number",
		claimedIDPrefix + "1",
	} {
		if _, err := claimedSteamID(claimed); err == nil {
			t.Errorf("%q was accepted", claimed)
		}
	}
}

func TestSignInWithoutBrowser(t *testing.T) {
	if _, err := SignIn(context.Background(), nil); err == nil {
		t.Fatal("a window that cannot open a browser reports it")
	}
}
