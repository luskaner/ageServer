package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testFile(t *testing.T, path string, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func chdirTemp(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(directory); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(previous) })
	return directory
}

func TestOpenPathMainReadsOneDocument(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	testFile(t, path, "# keep\n[Server]\nStart = 'false'\nHost = '192.0.2.20'\n")
	service := &ConfigService{}
	document, err := service.OpenPath(path)
	if err != nil {
		t.Fatalf("OpenPath() error = %v", err)
	}
	if document.Kind != "main" {
		t.Fatalf("OpenPath() kind = %q", document.Kind)
	}
	if document.Main == nil || document.Main.Server.Start != "false" {
		t.Fatalf("OpenPath() main = %+v", document.Main)
	}
	if document.Sources["Server.Start"] != "global" {
		t.Fatalf("Server.Start source = %q, want global", document.Sources["Server.Start"])
	}
}

func TestSaveMainPreservesComments(t *testing.T) {
	chdirTemp(t)
	path := filepath.Join(t.TempDir(), "config.toml")
	testFile(t, path, "# keep this\n[Server]\nStart = 'auto' # inline\nHost = '0.0.0.0'\n[Server.Api]\nHost = '0.0.0.0'\n")
	service := &ConfigService{}
	document, err := service.OpenPath(path)
	if err != nil {
		t.Fatal(err)
	}
	form := *document.Main
	initial := form
	form.Server.Start = "false"
	form.Server.Host = "192.0.2.30"
	if _, err := service.SaveMain(path, form, initial, true); err != nil {
		t.Fatalf("SaveMain() error = %v", err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(content)
	for _, want := range []string{"# keep this", "# inline", "Start = 'false'", "Host = '192.0.2.30'"} {
		if !strings.Contains(text, want) {
			t.Errorf("saved document does not contain %q:\n%s", want, text)
		}
	}
}

func TestOpenGameMissingCreatesDraftBesideMain(t *testing.T) {
	directory := t.TempDir()
	mainPath := filepath.Join(directory, "config.toml")
	testFile(t, mainPath, "[Server]\nStart = 'auto'\n")
	service := &ConfigService{}
	document, err := service.OpenGame(mainPath, "age2")
	if err != nil {
		t.Fatalf("OpenGame() error = %v", err)
	}
	if !document.New {
		t.Fatal("OpenGame() did not mark the missing document as new")
	}
	if document.Path != filepath.Join(directory, "config.age2.toml") {
		t.Fatalf("OpenGame() path = %q", document.Path)
	}
	if document.GameForm == nil || document.GameForm.Client.Executable != "auto" {
		t.Fatalf("OpenGame() form = %+v", document.GameForm)
	}
}

func TestOpenGameDraftUsesGameTemplate(t *testing.T) {
	directory := chdirTemp(t)
	testFile(t, filepath.Join(directory, "resources", "config.game.toml"), "[Client]\nExecutable = 'steam'\n[Client.Isolation]\nMetadata = 'required'\nProfiles = 'required'\nPath = 'auto'\n")
	mainPath := filepath.Join(directory, "config.toml")
	testFile(t, mainPath, "[Server]\nStart = 'auto'\n")
	service := &ConfigService{}
	document, err := service.OpenGame(mainPath, "age2")
	if err != nil {
		t.Fatalf("OpenGame() error = %v", err)
	}
	if document.GameForm == nil || document.GameForm.Client.Executable != "steam" {
		t.Fatalf("OpenGame() draft = %+v, want the template executable", document.GameForm)
	}
}

func TestOpenGameTemplateCreatesGameDocument(t *testing.T) {
	directory := t.TempDir()
	mainPath := filepath.Join(directory, "config.toml")
	testFile(t, mainPath, "[Server]\nStart = 'auto'\n")
	templatePath := filepath.Join(directory, "config.game.toml")
	testFile(t, templatePath, "[Client]\nExecutable = 'steam'\n[Client.Isolation]\nMetadata = 'required'\nProfiles = 'required'\nPath = 'auto'\n")
	document, err := (&ConfigService{}).OpenGameTemplate(templatePath, "age2")
	if err != nil {
		t.Fatalf("OpenGameTemplate() error = %v", err)
	}
	if document.Game != "age2" || document.Kind != "game" || !document.New {
		t.Fatalf("OpenGameTemplate() document = %+v", document)
	}
	if document.Path != filepath.Join(directory, "config.age2.toml") {
		t.Fatalf("OpenGameTemplate() path = %q", document.Path)
	}
	if document.GameForm == nil || document.GameForm.Client.Executable != "steam" {
		t.Fatalf("OpenGameTemplate() form = %+v", document.GameForm)
	}
	if !document.GameForm.Certificate.CanTrustInGame {
		t.Fatal("OpenGameTemplate() did not inherit the global certificate setting")
	}
}

func TestOpenGameTemplateOpensExistingGameDocument(t *testing.T) {
	directory := t.TempDir()
	templatePath := filepath.Join(directory, "config.game.toml")
	testFile(t, templatePath, "[Client]\nExecutable = 'steam'\n")
	testFile(t, filepath.Join(directory, "config.age2.toml"), "[Client]\nExecutable = 'auto'\n[Client.Isolation]\nMetadata = 'required'\nProfiles = 'required'\nPath = 'auto'\n")
	document, err := (&ConfigService{}).OpenGameTemplate(templatePath, "age2")
	if err != nil {
		t.Fatalf("OpenGameTemplate() error = %v", err)
	}
	if document.New {
		t.Fatal("OpenGameTemplate() did not open the existing game document")
	}
	if document.GameForm == nil || document.GameForm.Client.Executable != "auto" {
		t.Fatalf("OpenGameTemplate() form = %+v, want the existing document", document.GameForm)
	}
}

func TestSaveGameValidatesAgainstMainServerGames(t *testing.T) {
	directory := t.TempDir()
	mainPath := filepath.Join(directory, "config.toml")
	testFile(t, mainPath, "[Server]\nStart = 'auto'\nGames = ['age2']\n")
	path := filepath.Join(directory, "config.age3.toml")
	service := &ConfigService{}
	form := GameForm{
		Client: GameClientForm{Executable: "auto"},
		Isolation: IsolationForm{
			Metadata: "required",
			Profiles: "required",
			Path:     "auto",
		},
	}
	if _, err := service.SaveGame(path, "age3", form, form, true); err == nil {
		t.Fatal("SaveGame() accepted a game missing from Server.Games")
	} else if !strings.Contains(err.Error(), "Server.Games") {
		t.Fatalf("SaveGame() error = %v, want a Server.Games error", err)
	}
}

func TestOpenPathAsGameAcceptsRenamedFile(t *testing.T) {
	directory := t.TempDir()
	mainPath := filepath.Join(directory, "config.toml")
	testFile(t, mainPath, "[Server]\nStart = 'auto'\n")
	path := filepath.Join(directory, "my-age2.toml")
	testFile(t, path, "[Client]\nExecutable = 'steam'\nExecutableArgs = ['-old']\nPath = 'auto'\n[Client.Isolation]\nMetadata = 'required'\nProfiles = 'required'\nPath = 'auto'\n")
	service := &ConfigService{}
	if _, err := service.OpenPath(path); err == nil {
		t.Fatal("OpenPath() accepted a file name that does not identify its game")
	}
	document, err := service.OpenPathAsGame(path, "age2")
	if err != nil {
		t.Fatalf("OpenPathAsGame() error = %v", err)
	}
	if document.Kind != "game" || document.Game != "age2" || document.Path != path {
		t.Fatalf("unexpected renamed document: %+v", document)
	}
	if document.GameForm == nil {
		t.Fatal("OpenPathAsGame() did not return a game form")
	}
	initial := *document.GameForm
	form := initial
	form.Client.ExecutableArgs = []string{"-renamed"}
	saved, err := service.SaveGame(path, "age2", form, initial, true)
	if err != nil {
		t.Fatalf("SaveGame() error = %v", err)
	}
	if saved.Path != path || saved.Kind != "game" || saved.Game != "age2" {
		t.Fatalf("SaveGame() changed the renamed document: %+v", saved)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "-renamed") {
		t.Fatalf("the renamed document was not saved:\n%s", content)
	}
}

func TestOpenPathRejectsInvalidTOML(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	testFile(t, path, "[Server\nStart = 'auto'\n")
	service := &ConfigService{}
	if _, err := service.OpenPath(path); err == nil {
		t.Fatal("OpenPath() accepted invalid TOML")
	}
}

func TestSaveMainNoOpLeavesFileUnchanged(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	testFile(t, path, "# keep\n[Server]\nStart = 'auto'\nHost = '0.0.0.0'\n")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	service := &ConfigService{}
	document, err := service.OpenPath(path)
	if err != nil {
		t.Fatal(err)
	}
	form := *document.Main
	if _, err := service.SaveMain(path, form, form, true); err != nil {
		t.Fatalf("SaveMain() error = %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatalf("a no-op save changed the file:\n%s", after)
	}
}

func TestSaveMainRefusesExistingWithoutOverwrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	testFile(t, path, "[Server]\nStart = 'auto'\n")
	service := &ConfigService{}
	document, err := service.OpenPath(path)
	if err != nil {
		t.Fatal(err)
	}
	form := *document.Main
	form.Server.Host = "192.0.2.40"
	if _, err := service.SaveMain(path, form, *document.Main, false); err == nil {
		t.Fatal("SaveMain() overwrote an existing file without overwrite")
	}
}

func TestSaveGameWritesOnlyChangedKey(t *testing.T) {
	directory := t.TempDir()
	mainPath := filepath.Join(directory, "config.toml")
	testFile(t, mainPath, "[Server]\nStart = 'auto'\n")
	path := filepath.Join(directory, "config.age2.toml")
	testFile(t, path, "# keep\n[Config]\nSetupCommand = []\n[Client]\nExecutable = 'steam'\nExecutableArgs = ['-old']\nPath = 'auto'\n[Client.Isolation]\nMetadata = 'required'\nProfiles = 'required'\nPath = 'auto'\n")
	service := &ConfigService{}
	document, err := service.OpenPath(path)
	if err != nil {
		t.Fatal(err)
	}
	form := *document.GameForm
	initial := form
	form.Client.ExecutableArgs = []string{"-new"}
	if _, err := service.SaveGame(path, "age2", form, initial, true); err != nil {
		t.Fatalf("SaveGame() error = %v", err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(content)
	for _, want := range []string{"# keep", "Executable = 'steam'", "ExecutableArgs = ['-new']", "Metadata = 'required'"} {
		if !strings.Contains(text, want) {
			t.Errorf("saved game does not contain %q:\n%s", want, text)
		}
	}
}

func TestGameInheritsMainClientWithoutWritingIt(t *testing.T) {
	directory := t.TempDir()
	mainPath := filepath.Join(directory, "config.toml")
	testFile(t, mainPath, "[Server]\nStart = 'auto'\n[Config.Certificate]\nCanTrustInGame = true\n[Client]\nExecutable = 'steam'\n[Client.Isolation]\nMetadata = 'required'\nProfiles = 'required'\nPath = 'auto'\n")
	path := filepath.Join(directory, "config.age2.toml")
	testFile(t, path, "[Config]\nSetupCommand = []\n")
	service := &ConfigService{}
	document, err := service.OpenPath(path)
	if err != nil {
		t.Fatal(err)
	}
	if document.GameForm == nil || document.GameForm.Client.Executable != "steam" {
		t.Fatalf("game form did not inherit global client: %+v", document.GameForm)
	}
	if document.Sources["Client.Executable"] != "global" {
		t.Fatalf("Client.Executable source = %q, want global", document.Sources["Client.Executable"])
	}
	if document.Sources["Config.Certificate.CanTrustInGame"] != "global" {
		t.Fatalf("certificate source = %q, want global", document.Sources["Config.Certificate.CanTrustInGame"])
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	form := *document.GameForm
	if _, err := service.SaveGame(path, "age2", form, form, true); err != nil {
		t.Fatalf("SaveGame() error = %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatalf("a no-op game save wrote inherited values:\n%s", after)
	}
}

func TestSaveGameWritesCertificateOverride(t *testing.T) {
	directory := t.TempDir()
	mainPath := filepath.Join(directory, "config.toml")
	testFile(t, mainPath, "[Server]\nStart = 'auto'\n[Config.Certificate]\nCanTrustInGame = true\n")
	path := filepath.Join(directory, "config.age2.toml")
	testFile(t, path, "[Client]\nExecutable = 'auto'\n[Client.Isolation]\nMetadata = 'required'\nProfiles = 'required'\nPath = 'auto'\n")
	service := &ConfigService{}
	document, err := service.OpenPath(path)
	if err != nil {
		t.Fatal(err)
	}
	form := *document.GameForm
	initial := form
	form.Certificate.CanTrustInGame = false
	if _, err := service.SaveGame(path, "age2", form, initial, true); err != nil {
		t.Fatalf("SaveGame() error = %v", err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "[Config.Certificate]") || !strings.Contains(string(content), "CanTrustInGame = false") {
		t.Fatalf("SaveGame() did not write the per-game certificate override:\n%s", content)
	}
}

func TestCreateMainStartsFromTemplate(t *testing.T) {
	directory := chdirTemp(t)
	testFile(t, filepath.Join(directory, "resources", "config.toml"), "[Config.Certificate]\nCanTrustInPc = 'auto'\n[Server]\nStart = 'auto'\n")
	service := &ConfigService{}
	document, err := service.CreateMain()
	if err != nil {
		t.Fatalf("CreateMain() error = %v", err)
	}
	if document.Main == nil || document.Main.Certificate.CanTrustInPc != "auto" {
		t.Fatalf("CreateMain() form = %+v", document.Main)
	}
	if document.Path != filepath.Join("resources", "config.toml") {
		t.Fatalf("CreateMain() path = %q", document.Path)
	}
}
