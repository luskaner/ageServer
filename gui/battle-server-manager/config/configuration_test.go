package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/luskaner/ageServer/common/bsManagerConfig"
)

func TestEmbeddedTemplateMatchesTheManagerTemplate(t *testing.T) {
	path := filepath.Join("..", "..", "..", "battle-server-manager", "resources", "config.game.toml")
	managerTemplate, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read manager template: %v", err)
	}
	if string(templateContent) != string(managerTemplate) {
		t.Fatalf("embedded template drifted from %s", path)
	}
}

func TestNewTemplateUsesAutomaticExecutable(t *testing.T) {
	content, err := newTemplate()
	if err != nil {
		t.Fatalf("newTemplate() error = %v", err)
	}
	if !strings.Contains(content, "Path = 'auto'") {
		t.Fatalf("new template does not use the automatic path:\n%s", content)
	}
	if strings.Contains(content, "SteamLibrary") {
		t.Fatalf("new template kept the example machine path:\n%s", content)
	}
	for _, comment := range []string{"# Internal ID", "# Ports to listen to.", "# Extra arguments"} {
		if !strings.Contains(content, comment) {
			t.Errorf("new template lost the comment %q", comment)
		}
	}
}

func TestParseConfigurationUsesDefaultsForMissingKeys(t *testing.T) {
	configuration, err := parseConfiguration([]byte("[Executable]\nPath = 'auto'\n"))
	if err != nil {
		t.Fatalf("parseConfiguration() error = %v", err)
	}
	if configuration.Region != bsManagerConfig.Auto || configuration.Ports.Bs != 0 {
		t.Fatalf("configuration = %+v, want manager defaults", configuration)
	}
	if configuration.Executable.ExtraArgs == nil {
		t.Fatal("ExtraArgs is nil, want an empty list")
	}
}

func TestApplyConfigurationKeepsCommentsUnknownKeysAndLineEndings(t *testing.T) {
	base := "# top\r\nUnknown = 'keep'\r\n[Executable]\r\n# path comment\r\nPath = 'old' # inline\r\nExtraArgs = ['-a', '-b']\r\n[Other]\r\nValue = 1\r\n"
	configuration := bsManagerConfig.Defaults()
	configuration.Region = "eu"
	configuration.Executable.Path = `C:\Games\BattleServer.exe`
	configuration.Executable.ExtraArgs = []string{"-custom", "it's here"}
	configuration.Ports.Bs = 30003
	content, err := applyConfiguration(base, configuration)
	if err != nil {
		t.Fatalf("applyConfiguration() error = %v", err)
	}
	for _, want := range []string{
		"# top\r\n",
		"Unknown = 'keep'\r\n",
		"# path comment\r\n",
		"Path = 'C:\\Games\\BattleServer.exe' # inline\r\n",
		"Region = 'eu'\r\n",
		"ExtraArgs = ['-custom', \"it's here\"]\r\n",
		"Bs = 30003\r\n",
		"[Other]\r\nValue = 1\r\n",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("edited document does not contain %q:\n%s", want, content)
		}
	}
	if strings.Contains(content, "Path = 'old'") {
		t.Errorf("edited document kept the old path:\n%s", content)
	}
}

func TestValidateConfiguration(t *testing.T) {
	configuration := bsManagerConfig.Defaults()
	configuration.Ports.Bs = 70000
	configuration.Ports.WebSocket = 30003
	configuration.Ports.OutOfBand = 30003
	configuration.Executable.Path = filepath.Join(t.TempDir(), "missing.exe")
	configuration.Executable.ExtraArgs = []string{"-name", "other", "-custom"}
	issues := validateConfiguration("age2", configuration, "")
	if countSeverity(issues, "error") < 2 {
		t.Fatalf("validation errors = %+v, want the port range and duplicate", issues)
	}
	if countSeverity(issues, "warning") < 2 {
		t.Fatalf("validation warnings = %+v, want the missing path and owned flag", issues)
	}
	if !strings.Contains(messages(issues), "between 0 and 65535") || !strings.Contains(messages(issues), "-name") {
		t.Fatalf("validation messages = %s", messages(issues))
	}
}

func TestValidateEmptyPathsDoNotAlsoWarnAboutMissingFiles(t *testing.T) {
	configuration := bsManagerConfig.Defaults()
	configuration.CertsPath = ""
	configuration.Executable.Path = ""
	issues := validateConfiguration("age2", configuration, "")
	if countSeverity(issues, "error") != 2 || countSeverity(issues, "warning") != 0 {
		t.Fatalf("empty path issues = %+v, want two errors and no filesystem warnings", issues)
	}
}

func TestValidateOutOfBandForAge1Warns(t *testing.T) {
	configuration := bsManagerConfig.Defaults()
	configuration.Ports.OutOfBand = 30005
	issues := validateConfiguration("age1", configuration, "")
	if countSeverity(issues, "warning") != 1 || !strings.Contains(messages(issues), "ignored") {
		t.Fatalf("Age of Empires: DE warnings = %+v", issues)
	}
}

func countSeverity(issues []ValidationError, severity string) int {
	count := 0
	for _, issue := range issues {
		if issue.Severity == severity {
			count++
		}
	}
	return count
}

func messages(issues []ValidationError) string {
	var result strings.Builder
	for _, issue := range issues {
		result.WriteString(issue.Field)
		result.WriteString(": ")
		result.WriteString(issue.Message)
		result.WriteString("\n")
	}
	return result.String()
}
