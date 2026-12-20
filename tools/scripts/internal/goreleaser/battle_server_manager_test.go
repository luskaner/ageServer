package goreleaser

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// The fake GOROOT_LEGACY the tests hand to the generator. Every Windows 7 build
// must pin its tool to <goroot>/bin/go, which the generator normalises, so the
// expected value is the same on every host.
const (
	bsmLegacyToolRoot = "/legacy"
	bsmLegacyTool     = bsmLegacyToolRoot + "/bin/go"
)

// bsmArchiveNamePrefix is the beginning of every battle-server-manager archive
// name; the platform suffix is what the 32-bit archives must add.
const bsmArchiveNamePrefix = "{{ .ProjectName }}_battle-server-manager_{{ .RawVersion }}_"

// bsmConfigHelperSourcePrefix is the source directory of the precompiled
// config-helper binaries the generator injects into the non-Windows archives.
const bsmConfigHelperSourcePrefix = "dist/bin/config-helper_"

// bsmBuild is the part of a generated build this contract reads.
type bsmBuild struct {
	ID     string   `yaml:"id"`
	Goos   []string `yaml:"goos"`
	Goarch []string `yaml:"goarch"`
	Goarm  []string `yaml:"goarm"`
	Tool   string   `yaml:"tool"`
}

// bsmArchive is the part of a generated archive this contract reads. The id and
// the files come from generatedArchive (config_game_test.go) so the package
// keeps a single description of an archive instead of two diverging ones.
type bsmArchive struct {
	generatedArchive `yaml:",inline"`
	IDs              []string `yaml:"ids"`
	NameTemplate     string   `yaml:"name_template"`
	Formats          []string `yaml:"formats"`
}

// bsmProject is what the contract tests read out of the generated
// .goreleaser.yaml.
type bsmProject struct {
	Builds   []bsmBuild   `yaml:"builds"`
	Archives []bsmArchive `yaml:"archives"`
}

// bsmGenerateRelease writes the complete release configuration into a temporary
// directory and returns it parsed. It simulates the legacy Windows toolchain by
// replacing osArgs (the pattern of coverage_test.go) and reads the YAML back
// through an absolute path, so nothing depends on the host OS: the test has to
// behave the same on ubuntu-latest and windows-latest.
func bsmGenerateRelease(t *testing.T) bsmProject {
	t.Helper()

	previousArgs := osArgs
	osArgs = []string{"generateGoreleaserConfig", bsmLegacyToolRoot}
	t.Cleanup(func() { osArgs = previousArgs })

	original, err := os.Getwd()
	if err != nil {
		t.Fatalf("get the working directory: %v", err)
	}
	dir := t.TempDir()
	// Registered after t.TempDir so it runs before the directory is removed:
	// on Windows the temporary directory cannot be deleted while it is the
	// working directory.
	t.Cleanup(func() { _ = os.Chdir(original) })
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("change to the temporary directory: %v", err)
	}

	if err := Generate(); err != nil {
		t.Fatalf("Generate failed: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, ".goreleaser.yaml"))
	if err != nil {
		t.Fatalf("read the generated configuration: %v", err)
	}
	var project bsmProject
	if err := yaml.Unmarshal(data, &project); err != nil {
		t.Fatalf("parse the generated configuration: %v", err)
	}
	if len(project.Builds) == 0 {
		t.Fatal("the generated configuration has no builds")
	}
	if len(project.Archives) == 0 {
		t.Fatal("the generated configuration has no archives")
	}
	return project
}

// bsmSet compares identifiers as a set: the generator walks maps, so the order
// of a slice such as an archive's ids is not stable and must not be asserted.
func bsmSet(values []string) map[string]bool {
	set := make(map[string]bool, len(values))
	for _, value := range values {
		set[value] = true
	}
	return set
}

// bsmKeys returns the sorted keys of a set or of an indexed lookup, for failure
// messages that say what the configuration does contain.
func bsmKeys[V any](values map[string]V) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

// bsmBuilds indexes the generated builds by ID.
func bsmBuilds(project bsmProject) map[string]bsmBuild {
	builds := make(map[string]bsmBuild, len(project.Builds))
	for _, build := range project.Builds {
		builds[build.ID] = build
	}
	return builds
}

// bsmArchives indexes the generated archives by ID.
func bsmArchives(project bsmProject) map[string]bsmArchive {
	archives := make(map[string]bsmArchive, len(project.Archives))
	for _, archive := range project.Archives {
		archives[archive.ID] = archive
	}
	return archives
}

// bsmIsBattleServerManagerComponent reports whether an identifier names the
// battle server manager CLI or its configurator.
func bsmIsBattleServerManagerComponent(identifier string) bool {
	return strings.Contains(identifier, "battle-server-manager") ||
		strings.Contains(identifier, "battle-server-config")
}

// bsmComponentKeys keeps only the battle-server-manager/build identifiers so a
// failure message stays readable instead of dumping the whole release.
func bsmComponentKeys[V any](values map[string]V) string {
	keys := make([]string, 0, len(values))
	for key := range values {
		if bsmIsBattleServerManagerComponent(key) {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return strings.Join(keys, ", ")
}

// bsmNames32BitTarget reports whether an archive or build identifier names a
// 32-bit target.
func bsmNames32BitTarget(identifier string) bool {
	return strings.Contains(identifier, "386") ||
		strings.Contains(identifier, "arm-5") ||
		strings.Contains(identifier, "arm-6")
}

// bsmThirtyTwoBitArchiveIDs is the archive matrix this contract adds: the CLI
// for Windows 7/10 x86-32, Linux x86-32 and Linux ARMv5/ARMv6.
var bsmThirtyTwoBitArchiveIDs = []string{
	"battle-server-manager_win7_386",
	"battle-server-manager_win10_386",
	"battle-server-manager_linux_386",
	"battle-server-manager_linux_arm-5",
	"battle-server-manager_linux_arm-6",
}

// TestBattleServerManagerHas32BitBuilds pins the build matrix: the battle server
// manager CLI follows the server (Windows 7/10 x86-32, Linux x86-32, Linux
// ARMv5 and ARMv6) and the configurator gains the two Windows x86-32 targets.
func TestBattleServerManagerHas32BitBuilds(t *testing.T) {
	project := bsmGenerateRelease(t)
	builds := bsmBuilds(project)

	targets := []struct {
		id         string
		goos       []string
		goarch     []string
		goarm      []string
		tool       string
		assertTool bool
	}{
		{id: "battle-server-manager_win7_386", goos: []string{"windows"}, goarch: []string{"386"}, tool: bsmLegacyTool, assertTool: true},
		{id: "battle-server-manager_win10_386", goos: []string{"windows"}, goarch: []string{"386"}},
		{id: "battle-server-manager_linux_386", goos: []string{"linux"}, goarch: []string{"386"}},
		{id: "battle-server-manager_linux_arm_5", goos: []string{"linux"}, goarch: []string{"arm"}, goarm: []string{"5"}},
		{id: "battle-server-manager_linux_arm_6", goos: []string{"linux"}, goarch: []string{"arm"}, goarm: []string{"6"}},
		{id: "battle-server-config_win7_386", goos: []string{"windows"}, goarch: []string{"386"}, tool: bsmLegacyTool, assertTool: true},
		{id: "battle-server-config_win10_386", goos: []string{"windows"}, goarch: []string{"386"}},
	}
	for _, target := range targets {
		build, exists := builds[target.id]
		if !exists {
			t.Errorf("missing build %q (battle-server builds: %s)", target.id, bsmComponentKeys(builds))
			continue
		}
		if !slices.Equal(build.Goos, target.goos) {
			t.Errorf("%s goos = %v, want %v", target.id, build.Goos, target.goos)
		}
		if !slices.Equal(build.Goarch, target.goarch) {
			t.Errorf("%s goarch = %v, want %v", target.id, build.Goarch, target.goarch)
		}
		if len(target.goarm) > 0 && !slices.Equal(build.Goarm, target.goarm) {
			t.Errorf("%s goarm = %v, want %v", target.id, build.Goarm, target.goarm)
		}
		if target.assertTool && build.Tool != target.tool {
			t.Errorf("%s tool = %q, want %q", target.id, build.Tool, target.tool)
		}
	}
}

// TestBattleServerManagerHasNo32BitEditorOutsideWindows keeps the scope of the
// change: the configurator is a Wails application and only gains the Windows
// x86-32 targets; Linux keeps shipping the CLI alone and macOS, which has no
// 32-bit target at all, must stay out of the 32-bit matrix.
func TestBattleServerManagerHasNo32BitEditorOutsideWindows(t *testing.T) {
	project := bsmGenerateRelease(t)
	builds := bsmBuilds(project)

	for _, id := range []string{
		"battle-server-config_linux_386",
		"battle-server-config_linux_arm_5",
		"battle-server-config_linux_arm_6",
	} {
		if build, exists := builds[id]; exists {
			t.Errorf("the 32-bit configurator must stay Windows-only, found %q (goos %v, goarch %v)", build.ID, build.Goos, build.Goarch)
		}
	}

	// No battle-server-manager/battle-server-config build may target macOS with
	// a 32-bit architecture.
	for _, build := range project.Builds {
		if !bsmIsBattleServerManagerComponent(build.ID) || !slices.Contains(build.Goos, "darwin") {
			continue
		}
		for _, arch := range build.Goarch {
			if arch == "386" || arch == "arm" {
				t.Errorf("%s is a 32-bit macOS build (goos %v, goarch %v)", build.ID, build.Goos, build.Goarch)
			}
		}
	}
}

// TestBattleServerManagerHas32BitArchives pins how the new archives are named
// and packed: the documented name template with the x86-32/ARMv5/ARMv6 suffix,
// zip on Windows and tar.gz on Linux.
func TestBattleServerManagerHas32BitArchives(t *testing.T) {
	project := bsmGenerateRelease(t)
	archives := bsmArchives(project)

	expected := []struct {
		id     string
		suffix string
		format string
	}{
		{id: "battle-server-manager_win7_386", suffix: "win7_x86-32", format: "zip"},
		{id: "battle-server-manager_win10_386", suffix: "win10_x86-32", format: "zip"},
		{id: "battle-server-manager_linux_386", suffix: "linux_x86-32", format: "tar.gz"},
		{id: "battle-server-manager_linux_arm-5", suffix: "linux_arm-5", format: "tar.gz"},
		{id: "battle-server-manager_linux_arm-6", suffix: "linux_arm-6", format: "tar.gz"},
	}
	for _, want := range expected {
		archive, exists := archives[want.id]
		if !exists {
			t.Errorf("missing archive %q (battle-server archives: %s)", want.id, bsmComponentKeys(archives))
			continue
		}
		if wantName := bsmArchiveNamePrefix + want.suffix; archive.NameTemplate != wantName {
			t.Errorf("%s name_template = %q, want %q", want.id, archive.NameTemplate, wantName)
		}
		if !strings.HasSuffix(archive.NameTemplate, "_"+want.suffix) {
			t.Errorf("%s name_template = %q, want it to end with %q", want.id, archive.NameTemplate, "_"+want.suffix)
		}
		formats := bsmSet(archive.Formats)
		if len(formats) != 1 || !formats[want.format] {
			t.Errorf("%s formats = %v, want only %q", want.id, archive.Formats, want.format)
		}
	}
}

// TestBattleServerManager32BitArchiveIDs pins which builds each new archive
// carries: the Windows archives ship the CLI next to the configurator, and the
// Linux archives ship only the CLI. The ids are compared as a set because their
// order comes from iterating a map.
func TestBattleServerManager32BitArchiveIDs(t *testing.T) {
	project := bsmGenerateRelease(t)
	archives := bsmArchives(project)

	windows := []struct {
		archiveID string
		cliID     string
		editorID  string
	}{
		{archiveID: "battle-server-manager_win7_386", cliID: "battle-server-manager_win7_386", editorID: "battle-server-config_win7_386"},
		{archiveID: "battle-server-manager_win10_386", cliID: "battle-server-manager_win10_386", editorID: "battle-server-config_win10_386"},
	}
	for _, want := range windows {
		archive, exists := archives[want.archiveID]
		if !exists {
			t.Errorf("missing archive %q", want.archiveID)
			continue
		}
		ids := bsmSet(archive.IDs)
		if !ids[want.cliID] {
			t.Errorf("%s ids = %v, want the CLI build %q", want.archiveID, archive.IDs, want.cliID)
		}
		if !ids[want.editorID] {
			t.Errorf("%s ids = %v, want the configurator build %q", want.archiveID, archive.IDs, want.editorID)
		}
		for id := range ids {
			if !bsmIsBattleServerManagerComponent(id) {
				t.Errorf("%s references the unrelated build %q (ids: %v)", want.archiveID, id, archive.IDs)
			}
		}
	}

	linux := []struct {
		archiveID string
		cliID     string
	}{
		{archiveID: "battle-server-manager_linux_386", cliID: "battle-server-manager_linux_386"},
		{archiveID: "battle-server-manager_linux_arm-5", cliID: "battle-server-manager_linux_arm_5"},
		{archiveID: "battle-server-manager_linux_arm-6", cliID: "battle-server-manager_linux_arm_6"},
	}
	for _, want := range linux {
		archive, exists := archives[want.archiveID]
		if !exists {
			t.Errorf("missing archive %q", want.archiveID)
			continue
		}
		ids := bsmSet(archive.IDs)
		if len(ids) != 1 || !ids[want.cliID] {
			t.Errorf("%s ids = %v, want only the CLI build %q", want.archiveID, archive.IDs, want.cliID)
		}
	}
}

// TestBattleServerManager32BitArchivesSkip64BitConfigHelper pins the packaging
// decision of the 32-bit matrix: config-helper is only ever compiled for
// Windows amd64/arm64, so its precompiled PE64 binaries are not executable on a
// 32-bit userland and the 32-bit archives must not ship them. The universal
// macOS archive keeps shipping both helpers, as it does today.
func TestBattleServerManager32BitArchivesSkip64BitConfigHelper(t *testing.T) {
	project := bsmGenerateRelease(t)
	archives := bsmArchives(project)

	for _, id := range bsmThirtyTwoBitArchiveIDs {
		archive, exists := archives[id]
		if !exists {
			t.Errorf("missing archive %q", id)
			continue
		}
		for _, file := range archive.Files {
			if strings.HasPrefix(file.Source, bsmConfigHelperSourcePrefix) {
				t.Errorf("%s ships the 64-bit helper %q, which a 32-bit userland cannot run", id, file.Source)
			}
		}
	}

	mac, exists := archives["battle-server-manager_mac"]
	if !exists {
		t.Fatal("missing archive \"battle-server-manager_mac\"")
	}
	helpers := make(map[string]bool)
	for _, file := range mac.Files {
		if strings.HasPrefix(file.Source, bsmConfigHelperSourcePrefix) {
			helpers[file.Source] = true
		}
	}
	if len(helpers) != 2 {
		t.Errorf("battle-server-manager_mac ships %d config-helper sources (%s), want both precompiled helpers",
			len(helpers), strings.Join(bsmKeys(helpers), ", "))
	}
}

// TestBattleServerManagerKeeps64BitArchives is the no-regression guard of the
// change: the 64-bit archives must all survive, and no launcher/full archive
// may start carrying 32-bit builds.
//
// The full archive may still emit orphan 32-bit builds prefixed with its own
// name: when two archives claim the same build ID the generator renames the
// later one (full-<id>), exactly as it already does today with the server
// builds it clones through CloneForOperatingSystems. Nothing references those
// builds, so no full_* archive carries them and no 32-bit artifact reaches the
// release from there.
func TestBattleServerManagerKeeps64BitArchives(t *testing.T) {
	project := bsmGenerateRelease(t)
	archives := bsmArchives(project)

	for _, id := range []string{
		"battle-server-manager_win7_amd64",
		"battle-server-manager_win10_amd64",
		"battle-server-manager_win10_arm64",
		"battle-server-manager_linux_amd64",
		"battle-server-manager_linux_arm64",
		"battle-server-manager_mac",
	} {
		if _, exists := archives[id]; !exists {
			t.Errorf("missing 64-bit archive %q (battle-server archives: %s)", id, bsmComponentKeys(archives))
		}
	}

	for _, archive := range project.Archives {
		if !strings.HasPrefix(archive.ID, "full_") && !strings.HasPrefix(archive.ID, "launcher_") {
			continue
		}
		if bsmNames32BitTarget(archive.ID) {
			t.Errorf("%s is a 32-bit archive for a package that stays 64-bit only", archive.ID)
		}
		for _, id := range archive.IDs {
			if bsmNames32BitTarget(id) {
				t.Errorf("%s references the 32-bit build %q (ids: %v)", archive.ID, id, archive.IDs)
			}
		}
	}
}
