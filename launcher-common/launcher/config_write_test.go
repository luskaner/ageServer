package launcher

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const mainTemplate = `# Launcher template
[Config]
# keep this comment
CanAddHost = true
Log = false

[Server]
Start = 'auto'
# the port comment
AnnouncePorts = [31978]

[Server.Api]
Host = '0.0.0.0'
`

const gameTemplate = `# Game template
[Config]
# commands stay here
SetupCommand = []

[Client]
Executable = 'auto'
# client comment
ExecutableArgs = []

[Client.Isolation]
Path = 'auto'
Metadata = 'required'
Profiles = 'required'
`

func useTemplates(t *testing.T) {
	t.Helper()
	directory := t.TempDir()
	writeTestFile(t, filepath.Join(directory, "resources", "config.toml"), mainTemplate)
	writeTestFile(t, filepath.Join(directory, "resources", "config.game.toml"), gameTemplate)
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(directory); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(previous) })
}

func TestSaveDocumentPreservesCommentsAndUnknownKeys(t *testing.T) {
	useTemplates(t)
	path := filepath.Join(t.TempDir(), "config.toml")
	writeTestFile(t, path, mainTemplate+"\n# unknown trailing comment\nUnknown = 'stay'\n")

	initial, _, _, err := ReadDocument(path, "")
	if err != nil {
		t.Fatal(err)
	}
	values := *initial
	values.Config.CanAddHost = false
	values.Server.Start = ModeFalse
	values.Server.Host = "192.0.2.10"
	if err := SaveDocument(path, values, *initial, DocumentKindMain, "", true); err != nil {
		t.Fatalf("SaveDocument() error = %v", err)
	}

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(content)
	for _, want := range []string{"# Launcher template", "# keep this comment", "# the port comment", "# unknown trailing comment", "Unknown = 'stay'", "CanAddHost = false", "Start = 'false'", "Host = '192.0.2.10'"} {
		if !strings.Contains(text, want) {
			t.Errorf("saved document does not contain %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "Start = 'auto'") {
		t.Errorf("saved document kept the old Start value:\n%s", text)
	}

	// A second save with the same values must not touch the file.
	before := text
	if err := SaveDocument(path, values, values, DocumentKindMain, "", true); err != nil {
		t.Fatalf("second SaveDocument() error = %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != before {
		t.Fatalf("second save rewrote the document:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

func TestSaveDocumentCreatesFromTemplate(t *testing.T) {
	useTemplates(t)
	path := filepath.Join(t.TempDir(), "config.age2.toml")
	initial := Configuration{}
	values := initial
	values.Client.Executable.Path = "steam"
	values.Client.Executable.Args = []string{"-log"}
	if err := SaveDocument(path, values, initial, DocumentKindGame, "age2", false); err != nil {
		t.Fatalf("SaveDocument() error = %v", err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(content)
	for _, want := range []string{"# Game template", "# commands stay here", "Executable = 'steam'", "ExecutableArgs = ['-log']"} {
		if !strings.Contains(text, want) {
			t.Errorf("created document does not contain %q:\n%s", want, text)
		}
	}
}

func TestSaveDocumentWritesGameCertificateOverride(t *testing.T) {
	useTemplates(t)
	path := filepath.Join(t.TempDir(), "config.age2.toml")
	initial, _, _, err := ReadDocument("", "")
	if err != nil {
		t.Fatal(err)
	}
	values := *initial
	values.Config.Certificate.CanTrustInGame = false
	if err := SaveDocument(path, values, *initial, DocumentKindGame, "age2", false); err != nil {
		t.Fatalf("SaveDocument() error = %v", err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "[Config.Certificate]") || !strings.Contains(string(content), "CanTrustInGame = false") {
		t.Fatalf("SaveDocument() did not write the per-game certificate override:\n%s", content)
	}
}

func TestSaveDocumentUsesSiblingGameTemplate(t *testing.T) {
	directory := t.TempDir()
	writeTestFile(t, filepath.Join(directory, "config.game.toml"), "# sibling template\n[Client]\nExecutable = 'auto'\n[Client.Isolation]\nPath = 'auto'\nMetadata = 'required'\nProfiles = 'required'\n")
	path := filepath.Join(directory, "config.age2.toml")
	initial := Configuration{}
	values := initial
	values.Client.Executable.Path = "steam"
	if err := SaveDocument(path, values, initial, DocumentKindGame, "age2", false); err != nil {
		t.Fatalf("SaveDocument() error = %v", err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "# sibling template") {
		t.Fatalf("SaveDocument() did not use the sibling template:\n%s", content)
	}
}

func TestTemplateDocumentUsesGeneratedGameFile(t *testing.T) {
	directory := t.TempDir()
	writeTestFile(t, filepath.Join(directory, "resources", "config.age2.toml"), "# generated game template\n[Client]\nExecutable = 'steam'\n")
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(directory); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(previous) })
	content, err := TemplateDocument(DocumentKindGame, "age2")
	if err != nil {
		t.Fatalf("TemplateDocument() error = %v", err)
	}
	if !strings.Contains(string(content), "# generated game template") {
		t.Fatalf("TemplateDocument() did not use config.age2.toml:\n%s", content)
	}
}

func TestTemplateDocumentFallsBackToBuiltInDefaults(t *testing.T) {
	// An installation without the shipped templates still creates a complete
	// document: the editor cannot require a file it only uses as a starting
	// point.
	t.Chdir(t.TempDir())
	mainContent, err := TemplateDocument(DocumentKindMain, "")
	if err != nil {
		t.Fatalf("TemplateDocument(main) error = %v", err)
	}
	if strings.Contains(string(mainContent), "Games =") {
		t.Errorf("generated main template pins Server.Games:\n%s", mainContent)
	}
	mainPath := filepath.Join(t.TempDir(), "config.toml")
	writeTestFile(t, mainPath, string(mainContent))
	configuration, _, _, err := ReadDocument(mainPath, "")
	if err != nil {
		t.Fatalf("ReadDocument(generated main) error = %v", err)
	}
	if configuration.Server.Start != "auto" {
		t.Errorf("generated main Server.Start = %q, want auto", configuration.Server.Start)
	}
	if len(configuration.Server.AnnouncePorts) != 1 || configuration.Server.AnnouncePorts[0] != 31978 {
		t.Errorf("generated main Server.AnnouncePorts = %v, want [31978]", configuration.Server.AnnouncePorts)
	}

	gameContent, err := TemplateDocument(DocumentKindGame, "age2")
	if err != nil {
		t.Fatalf("TemplateDocument(game) error = %v", err)
	}
	gamePath := filepath.Join(t.TempDir(), "config.age2.toml")
	writeTestFile(t, gamePath, string(gameContent))
	gameConfiguration, _, _, err := ReadDocument("", gamePath)
	if err != nil {
		t.Fatalf("ReadDocument(generated game) error = %v", err)
	}
	if gameConfiguration.Client.Executable.Path != "auto" {
		t.Errorf("generated game Client.Executable = %q, want auto", gameConfiguration.Client.Executable.Path)
	}
	if gameConfiguration.Client.Isolation.Metadata != "required" {
		t.Errorf("generated game Client.Isolation.Metadata = %q, want required", gameConfiguration.Client.Isolation.Metadata)
	}
}

func TestSaveDocumentRefusesAnExistingDestinationWithoutOverwrite(t *testing.T) {
	useTemplates(t)
	path := filepath.Join(t.TempDir(), "config.toml")
	writeTestFile(t, path, mainTemplate)
	initial, _, _, err := ReadDocument(path, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := SaveDocument(path, *initial, *initial, DocumentKindMain, "", false); err == nil {
		t.Fatal("SaveDocument() overwrote a destination without confirmation")
	}
}

func TestSaveDocumentRemovesEmptyGames(t *testing.T) {
	useTemplates(t)
	path := filepath.Join(t.TempDir(), "config.toml")
	writeTestFile(t, path, strings.Replace(mainTemplate, "Start = 'auto'", "Start = 'auto'\nGames = ['age2']", 1))
	initial, _, _, err := ReadDocument(path, "")
	if err != nil {
		t.Fatal(err)
	}
	values := *initial
	values.Server.Games = nil
	if err := SaveDocument(path, values, *initial, DocumentKindMain, "", true); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(content), "Games =") {
		t.Fatalf("SaveDocument() left an empty Games key:\n%s", content)
	}
}
