package launcher

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTestFile(t *testing.T, path string, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestReadDocumentDefaults(t *testing.T) {
	configuration, loaded, sources, err := ReadDocument("", "")
	if err != nil {
		t.Fatalf("ReadDocument() error = %v", err)
	}
	if loaded.MainFile != "" || loaded.GameFile != "" {
		t.Fatalf("ReadDocument() loaded = %+v, want no files", loaded)
	}
	if configuration.Server.Start != ModeAuto || configuration.Server.Host != "0.0.0.0" {
		t.Fatalf("ReadDocument() defaults = %+v", configuration.Server)
	}
	if sources["Server.Start"] != DocumentSourceDefault {
		t.Fatalf("Server.Start source = %q, want default", sources["Server.Start"])
	}
}

func TestReadDocumentOverlaysGameOverMain(t *testing.T) {
	directory := t.TempDir()
	mainPath := filepath.Join(directory, "config.toml")
	gamePath := filepath.Join(directory, "config.age2.toml")
	writeTestFile(t, mainPath, "[Server]\nStart = 'false'\nHost = '192.0.2.1'\n\n[Config]\nLog = true\n")
	writeTestFile(t, gamePath, "[Client]\nExecutable = 'steam'\n\n[Client.Isolation]\nProfiles = 'true'\n")

	configuration, loaded, sources, err := ReadDocument(mainPath, gamePath)
	if err != nil {
		t.Fatalf("ReadDocument() error = %v", err)
	}
	if loaded.MainFile != mainPath || loaded.GameFile != gamePath {
		t.Fatalf("ReadDocument() loaded = %+v", loaded)
	}
	if configuration.Server.Start != ModeFalse || configuration.Server.Host != "192.0.2.1" {
		t.Fatalf("ReadDocument() server = %+v", configuration.Server)
	}
	if !configuration.Config.Log {
		t.Fatal("ReadDocument() did not apply the main file")
	}
	if configuration.Client.Executable.Path != "steam" || configuration.Client.Isolation.Profiles != ModeTrue {
		t.Fatalf("ReadDocument() client = %+v", configuration.Client)
	}
	if sources["Server.Start"] != DocumentSourceGlobal {
		t.Fatalf("Server.Start source = %q, want global", sources["Server.Start"])
	}
	if sources["Client.Isolation.Profiles"] != DocumentSourceGame {
		t.Fatalf("Client.Isolation.Profiles source = %q, want game", sources["Client.Isolation.Profiles"])
	}
	if sources["Config.CanUseInternet"] != DocumentSourceDefault {
		t.Fatalf("Config.CanUseInternet source = %q, want default", sources["Config.CanUseInternet"])
	}
}

func TestReadDocumentDoesNotReadEnvironment(t *testing.T) {
	t.Setenv("AGE_LANSERVER_LAUNCHER_SERVER_START", "false")
	configuration, _, sources, err := ReadDocument("", "")
	if err != nil {
		t.Fatalf("ReadDocument() error = %v", err)
	}
	if configuration.Server.Start != ModeAuto {
		t.Fatalf("ReadDocument() read the environment: Server.Start = %q", configuration.Server.Start)
	}
	if _, ok := sources["Server.Start"]; !ok {
		t.Fatal("ReadDocument() did not report the defaults")
	}
}

func TestReadDocumentMissingGameIsNormal(t *testing.T) {
	directory := t.TempDir()
	mainPath := filepath.Join(directory, "config.toml")
	writeTestFile(t, mainPath, "[Config]\nLog = true\n")
	configuration, loaded, _, err := ReadDocument(mainPath, filepath.Join(directory, "config.age2.toml"))
	if err != nil {
		t.Fatalf("ReadDocument() error = %v", err)
	}
	if loaded.GameFile != "" {
		t.Fatalf("ReadDocument() game file = %q, want empty", loaded.GameFile)
	}
	if !configuration.Config.Log {
		t.Fatal("ReadDocument() did not apply the main file")
	}
}

func TestReadDocumentParseErrorNamesTheFile(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "config.toml")
	writeTestFile(t, path, "[Server\n")
	_, _, _, err := ReadDocument(path, "")
	if err == nil {
		t.Fatal("ReadDocument() accepted invalid TOML")
	}
	if !strings.Contains(err.Error(), path) {
		t.Fatalf("ReadDocument() error %q does not name %q", err, path)
	}
}
