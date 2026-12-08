package launchercfg

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	agegame "github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/launcher-common/launcher"

	"github.com/luskaner/ageServer/config-assistant/targetos"
)

func TestParseVersion(t *testing.T) {
	for _, raw := range []string{"1.8.0.0", "1.8.0", "v1.8.0.0", "1.8.0.0 (build)"} {
		version, ok := ParseVersion(raw)
		if !ok || version.Major != 1 || version.Minor != 8 || version.Patch != 0 {
			t.Fatalf("ParseVersion(%q) = %+v, %v", raw, version, ok)
		}
		if got := version.String(); got != "1.8.0" {
			t.Fatalf("String() = %q, want three release components", got)
		}
	}
	if _, ok := ParseVersion("unknown"); ok {
		t.Fatal("'unknown' is not a version")
	}
}

func TestCapabilities(t *testing.T) {
	old := Version{Major: 1, Minor: 7, Patch: 9, Raw: "1.7.9"}
	if caps := CapabilitiesFor(old); caps.OverrideHostsCerts || caps.SigKey {
		t.Fatalf("1.7.9 should get no optional arguments: %+v", caps)
	}
	hosts := Version{Major: 1, Minor: 8, Patch: 0, Raw: "1.8.0"}
	if caps := CapabilitiesFor(hosts); !caps.OverrideHostsCerts || caps.SigKey {
		t.Fatalf("1.8.0 should get the hosts arguments only: %+v", caps)
	}
	modern := Version{Major: 1, Minor: 9, Patch: 0, Raw: "1.9.0"}
	if caps := CapabilitiesFor(modern); !caps.OverrideHostsCerts || !caps.SigKey {
		t.Fatalf("1.9.0 should get every argument: %+v", caps)
	}
	if caps := CapabilitiesFor(Version{}); caps.OverrideHostsCerts || caps.SigKey {
		t.Fatal("an unknown version gets no optional argument")
	}
}

func TestProbePrincipalConfigWins(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "launcher.exe"), "exe")
	writeFile(t, filepath.Join(root, "resources", "config.age2.toml"), "[Client]\nExecutable = 'auto'\n")
	writeFile(t, filepath.Join(root, "launcher", "main", "resources", "config.age2.toml"), "template")
	layout, err := Probe(root, agegame.AoE2)
	if err != nil {
		t.Fatal(err)
	}
	if !layout.Existed || layout.ReadPath != "resources" {
		t.Fatalf("layout %+v", layout)
	}
	if layout.GameConfig != filepath.Join(root, "resources", "config.age2.toml") {
		t.Fatalf("wrong document: %s", layout.GameConfig)
	}
}

func TestProbeShipsTemplate(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "launcher.exe"), "exe")
	writeFile(t, filepath.Join(root, "launcher", "main", "resources", "config.age3.toml"), "template")
	layout, err := Probe(root, agegame.AoE3)
	if err != nil {
		t.Fatal(err)
	}
	if layout.Existed {
		t.Fatal("there is no principal document yet")
	}
	if layout.Template != filepath.Join(root, "launcher", "main", "resources", "config.age3.toml") {
		t.Fatalf("template %s", layout.Template)
	}
	if layout.GameConfig != filepath.Join(root, "resources", "config.age3.toml") {
		t.Fatalf("the principal document must be created: %s", layout.GameConfig)
	}
}

func TestProbeBesideTheLauncher(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "launcher.exe"), "exe")
	writeFile(t, filepath.Join(root, "config.age1.toml"), "[Client]\n")
	layout, err := Probe(root, agegame.AoE1)
	if err != nil {
		t.Fatal(err)
	}
	if layout.ReadPath != "." || !layout.Existed {
		t.Fatalf("layout %+v", layout)
	}
}

func TestApplyWritesTheReadmeValues(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "launcher.exe"), "exe")
	document := filepath.Join(root, "resources", "config.age2.toml")
	writeFile(t, document, `# top comment
[Client]
# the launcher
Executable = 'auto'
ExecutableArgs = ['--existing']

[Client.Isolation]
Path = 'auto'
Metadata = 'required'
Profiles = 'required'
`)
	result, err := Apply(ApplyOptions{
		Root:           root,
		GameID:         agegame.AoE2,
		Target:         targetos.Windows,
		LoaderExe:      `C:\emu\steamclient_loader_x64.exe`,
		GameDir:        `D:\Games\AoE2DE`,
		NeedClientPath: true,
		Isolation: Isolation{
			Path:     `C:\Users\me\Documents`,
			Profiles: "true",
			Metadata: "true",
		},
		Args:  Args{OverrideHostsCerts: true, SigKey: true},
		Stamp: "20260101-000000",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Backup == "" {
		t.Fatal("an existing document has to be backed up")
	}
	content, err := os.ReadFile(document)
	if err != nil {
		t.Fatal(err)
	}
	text := string(content)
	for _, want := range []string{
		"# top comment",
		"# the launcher",
		"Executable = 'C:\\\\emu\\\\steamclient_loader_x64.exe'",
		"Path = 'D:\\\\Games\\\\AoE2DE'",
		`'--existing'`,
		`'--overrideHosts="{HostFilePath}"'`,
		`'--overrideCerts="{CertFilePath}"'`,
		`'--sigkey-der="{SigKeyFilePath}"'`,
		"Profiles = 'true'",
		"Metadata = 'true'",
		"Path = 'C:\\\\Users\\\\me\\\\Documents'",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}
	configuration, _, _, err := launcher.ReadDocument("", document)
	if err != nil {
		t.Fatalf("the result is not valid TOML: %v", err)
	}
	if got := configuration.Client.Executable.Args; len(got) != 4 {
		t.Fatalf("args %v", got)
	}
}

func TestApplyDoesNotDuplicateArguments(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "launcher.exe"), "exe")
	document := filepath.Join(root, "resources", "config.age2.toml")
	writeFile(t, document, `[Client]
Executable = 'auto'
ExecutableArgs = ['--overrideHosts="{HostFilePath}"', '--other', '--overrideCerts="{CertFilePath}"']
`)
	result, err := Apply(ApplyOptions{
		Root:           root,
		GameID:         agegame.AoE2,
		Target:         targetos.Windows,
		LoaderExe:      `C:\emu\loader.exe`,
		GameDir:        `D:\Games\AoE2DE`,
		NeedClientPath: true,
		Isolation:      Isolation{Path: "auto", Profiles: "required", Metadata: "required"},
		Args:           Args{OverrideHostsCerts: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Args) != 3 {
		t.Fatalf("args %v", result.Args)
	}
	if result.Args[1] != "--other" {
		t.Fatalf("the user's argument was moved: %v", result.Args)
	}
}

func TestApplySystemCertificatesRemovesTheOverrideArguments(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "launcher.exe"), "exe")
	document := filepath.Join(root, "resources", "config.age2.toml")
	writeFile(t, document, `[Client]
Executable = 'auto'
ExecutableArgs = ['--keep', '--overrideHosts="{HostFilePath}"', '--overrideCerts="{CertFilePath}"']
`)
	result, err := Apply(ApplyOptions{
		Root:           root,
		GameID:         agegame.AoE2,
		Target:         targetos.Windows,
		LoaderExe:      `C:\emu\loader.exe`,
		GameDir:        `D:\Games\AoE2DE`,
		NeedClientPath: true,
		Isolation:      Isolation{Path: "auto", Profiles: "required", Metadata: "required"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Args) != 1 || result.Args[0] != "--keep" {
		t.Fatalf("system certificates should leave only the user's argument: %v", result.Args)
	}
	configuration, _, _, err := launcher.ReadDocument("", document)
	if err != nil {
		t.Fatal(err)
	}
	if got := configuration.Client.Executable.Args; len(got) != 1 || got[0] != "--keep" {
		t.Fatalf("the document still overrides hosts or certificates: %v", got)
	}
}

func TestApplyOfficialKeepsTheArgumentsAndUsesTheDetectedPath(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "launcher.exe"), "exe")
	document := filepath.Join(root, "resources", "config.age2.toml")
	writeFile(t, document, `[Client]
Executable = 'C:\\old\\loader.exe'
ExecutableArgs = ['--keep']
Path = 'D:\\Games'
`)
	if _, err := Apply(ApplyOptions{
		Root:             root,
		GameID:           agegame.AoE2,
		Target:           targetos.Windows,
		Official:         true,
		ClientExecutable: "auto",
		Isolation:        Isolation{Path: "auto", Profiles: "true", Metadata: "true"},
	}); err != nil {
		t.Fatal(err)
	}
	configuration, _, _, err := launcher.ReadDocument("", document)
	if err != nil {
		t.Fatal(err)
	}
	if configuration.Client.Executable.Path != "auto" {
		t.Fatalf("executable = %q, want auto", configuration.Client.Executable.Path)
	}
	if configuration.Client.Path != "auto" {
		t.Fatalf("path = %q, want auto", configuration.Client.Path)
	}
	if len(configuration.Client.Executable.Args) != 1 || configuration.Client.Executable.Args[0] != "--keep" {
		t.Fatalf("args = %v, want the existing argument", configuration.Client.Executable.Args)
	}
}

func TestApplyRefusesIsolationWithoutPathOnUnix(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "launcher.exe"), "exe")
	writeFile(t, filepath.Join(root, "resources", "config.age2.toml"), "[Client]\nExecutable = 'auto'\n")
	_, err := Apply(ApplyOptions{
		Root:      root,
		GameID:    agegame.AoE2,
		Target:    targetos.Unix,
		LoaderExe: "/emu/loader.exe",
		GameDir:   "/games/aoe2",
		Isolation: Isolation{Profiles: "true", Metadata: "true"},
	})
	if err == nil {
		t.Fatal("an isolated profile on Unix needs a Path")
	}
}

func TestValidatePassesTheLauncherRules(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "launcher.exe"), "exe")
	document := filepath.Join(root, "resources", "config.age4.toml")
	writeFile(t, document, "[Client]\nExecutable = 'auto'\n")
	if _, err := Apply(ApplyOptions{
		Root:      root,
		GameID:    agegame.AoE4,
		Target:    targetos.Windows,
		LoaderExe: `C:\emu\loader.exe`,
		Isolation: Isolation{Path: "auto", Profiles: "true", Metadata: "true"},
	}); err != nil {
		t.Fatal(err)
	}
	issues, err := Validate(document, agegame.AoE4, "windows")
	if err != nil {
		t.Fatal(err)
	}
	for _, issue := range issues {
		if issue.Severity == launcher.SeverityError {
			t.Fatalf("validation error: %s: %s", issue.Field, issue.Message)
		}
	}
}

func TestInstallationsIncludesTheLastUsed(t *testing.T) {
	root := t.TempDir()
	found := false
	for _, candidate := range Installations(root) {
		if candidate == filepath.Clean(root) {
			found = true
		}
	}
	if !found {
		t.Fatalf("the last used folder is missing from %v", Installations(root))
	}
}

func TestSiblingInstallationFindsTheArchiveLauncher(t *testing.T) {
	root := t.TempDir()
	archive := filepath.Join(root, "build", "config-assistant")
	launcher := filepath.Join(root, "build", "launcher")
	writeFile(t, filepath.Join(archive, "config-assistant.exe"), "stub")
	writeFile(t, filepath.Join(launcher, LauncherExe), "stub")
	previous := executablePath
	executablePath = func() (string, error) {
		return filepath.Join(archive, "config-assistant.exe"), nil
	}
	t.Cleanup(func() { executablePath = previous })
	if got := SiblingInstallation(); got != filepath.Clean(launcher) {
		t.Fatalf("SiblingInstallation() = %q, want %q", got, launcher)
	}
}

func TestFindInstallationOnlyAcceptsLauncherFolders(t *testing.T) {
	root := t.TempDir()
	launcher := filepath.Join(root, "launcher")
	writeFile(t, filepath.Join(launcher, LauncherExe), "stub")
	if !IsInstallation(launcher) {
		t.Fatalf("%s should be a launcher folder", launcher)
	}
	if IsInstallation(root) {
		t.Fatalf("%s is not a launcher folder", root)
	}
	if got := FindInstallation(launcher); got != launcher {
		t.Fatalf("FindInstallation(%q) = %q, want %q", launcher, got, launcher)
	}
}

func writeFile(t *testing.T, path string, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
