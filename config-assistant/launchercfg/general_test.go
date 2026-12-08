package launchercfg

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/luskaner/ageServer/launcher-common/launcher"
)

// TestReadGeneralStartsFromDefaults pins the wizard's starting point: a launcher
// with no files reads the built-in defaults, and the two documents it will write
// are named the way the launcher resolves them.
func TestReadGeneralStartsFromDefaults(t *testing.T) {
	root := t.TempDir()
	configuration, general, err := ReadGeneral(root, "age2")
	if err != nil {
		t.Fatalf("read general: %v", err)
	}
	if general.Exists {
		t.Fatalf("general.exists = true on an empty folder")
	}
	if general.Path != filepath.Join(root, "resources", "config.toml") {
		t.Fatalf("general.path = %q", general.Path)
	}
	if general.GamePath != filepath.Join(root, "resources", "config.age2.toml") {
		t.Fatalf("general.gamePath = %q", general.GamePath)
	}
	if general.Start != configuration.Server.Start {
		t.Fatalf("general.start = %q, configuration says %q", general.Start, configuration.Server.Start)
	}
	if len(general.AnnouncePorts) == 0 {
		t.Fatalf("general.announcePorts is empty: the defaults were not read")
	}
}

// TestApplyGeneralWritesBothDocuments pins the split the launcher reads:
// Config/Server go to config.toml, the client to the game document, and a key
// that was not changed is not written on a second save.
func TestApplyGeneralWritesBothDocuments(t *testing.T) {
	root := t.TempDir()
	before, general, err := ReadGeneral(root, "age2")
	if err != nil {
		t.Fatalf("read general: %v", err)
	}
	general.CanAddHost = false
	general.Start = launcher.ModeTrue
	general.ClientExecutable = launcher.ModeAuto
	general.ClientPath = "C:/Games/AoE2"
	general.Issues = nil
	if err := BlockingGeneral(GeneralIssues(general, "age2")); err != nil {
		t.Fatalf("unexpected blocking issue: %v", err)
	}
	result, err := ApplyGeneral(root, "age2", before, general.Configuration())
	if err != nil {
		t.Fatalf("apply general: %v", err)
	}
	if !result.CreatedMain || !result.CreatedGame {
		t.Fatalf("created = %v/%v, want both documents", result.CreatedMain, result.CreatedGame)
	}
	mainContent, err := os.ReadFile(general.Path)
	if err != nil {
		t.Fatalf("read main: %v", err)
	}
	if !contains(mainContent, "CanAddHost") || !contains(mainContent, "Start") {
		t.Fatalf("config.toml does not contain the server settings:\n%s", mainContent)
	}
	gameContent, err := os.ReadFile(general.GamePath)
	if err != nil {
		t.Fatalf("read game: %v", err)
	}
	if !contains(gameContent, "Client") || !contains(gameContent, "Path") {
		t.Fatalf("config.age2.toml does not contain the client settings:\n%s", gameContent)
	}

	after, current, err := ReadGeneral(root, "age2")
	if err != nil {
		t.Fatalf("read general again: %v", err)
	}
	if current.CanAddHost {
		t.Fatalf("canAddHost was not written")
	}
	if current.Start != launcher.ModeTrue {
		t.Fatalf("start = %q", current.Start)
	}
	mainBytes, err := os.ReadFile(general.Path)
	if err != nil {
		t.Fatalf("read main again: %v", err)
	}
	gameBytes, err := os.ReadFile(general.GamePath)
	if err != nil {
		t.Fatalf("read game again: %v", err)
	}
	if _, err := ApplyGeneral(root, "age2", after, current.Configuration()); err != nil {
		t.Fatalf("second apply general: %v", err)
	}
	mainAfter, _ := os.ReadFile(general.Path)
	gameAfter, _ := os.ReadFile(general.GamePath)
	if string(mainBytes) != string(mainAfter) || string(gameBytes) != string(gameAfter) {
		t.Fatalf("a save with no edits rewrote a document")
	}

	if issues := GeneralIssues(current, "age2"); BlockingGeneral(issues) != nil {
		t.Fatalf("valid file does not pass validation: %v", BlockingGeneral(issues))
	}
}

// TestQuietEmulatorArgsDropsOnlyOverriddenFeatures pins the summary's warning
// filter: the two notes about the emulator arguments replacing the launcher's
// own host and certificate handling disappear once those features are off, and
// stay when the features are still on.
func TestQuietEmulatorArgsDropsOnlyOverriddenFeatures(t *testing.T) {
	issues := []launcher.ValidationError{
		{Field: "Client.ExecutableArgs", Message: "{HostFilePath} makes Config.CanAddHost irrelevant for this game.", Severity: launcher.SeverityWarning},
		{Field: "Client.ExecutableArgs", Message: "{CertFilePath} makes Config.Certificate.CanTrustInPc irrelevant for this game.", Severity: launcher.SeverityWarning},
		{Field: "Server.Start", Message: "another warning", Severity: launcher.SeverityWarning},
	}
	quiet := QuietEmulatorArgs(issues, General{CanAddHost: false, CanTrustInPc: launcher.ModeFalse})
	if len(quiet) != 1 || quiet[0].Field != "Server.Start" {
		t.Fatalf("filtered issues = %v, want only the unrelated warning", quiet)
	}
	kept := QuietEmulatorArgs(issues, General{CanAddHost: true, CanTrustInPc: launcher.ModeAuto})
	if len(kept) != len(issues) {
		t.Fatalf("issues with the features on = %v, want all of them", kept)
	}
}

func contains(content []byte, text string) bool {
	return strings.Contains(string(content), text)
}
