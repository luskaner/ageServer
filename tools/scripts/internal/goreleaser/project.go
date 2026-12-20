package goreleaser

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/goreleaser/goreleaser/v2/pkg/config"
	"gopkg.in/yaml.v3"
)

// uniqueBuildID returns an unused build ID, adding a numeric suffix when the
// prefixed candidate is already taken by another archive.
func uniqueBuildID(candidate string, used map[string]bool) string {
	if !used[candidate] {
		return candidate
	}
	for i := 2; ; i++ {
		withSuffix := fmt.Sprintf("%s-%d", candidate, i)
		if !used[withSuffix] {
			return withSuffix
		}
	}
}

func universalBinaries(binaries []config.Build) []config.UniversalBinary {
	var result []config.UniversalBinary
	for _, binary := range binaries {
		if slices.Contains(binary.Goos, OSMacOS.Goos()) {
			result = append(result, config.UniversalBinary{
				ID:           binary.ID,
				NameTemplate: binary.Binary,
				Replace:      true,
			})
		}
	}
	return result
}

func GenerateConfig(archives ...*Archive) error {
	return generateConfig(nil, nil, "", archives...)
}

func GenerateCurrentConfig(currentWindowsOS OperatingSystem, archives ...*Archive) error {
	return generateConfig(currentWindowsOS, currentWindowsArch(), "", archives...)
}

// applyInstructionSet makes the build target one specific instruction set of
// its architecture, e.g. GOAMD64=v3. Builds for another architecture keep the
// toolchain default.
func applyInstructionSet(build *config.Build, architecture Architecture, instructionSet string) {
	if instructionSet == "" || len(build.Goarch) != 1 || build.Goarch[0] != architecture.Goarch() {
		return
	}
	switch architecture {
	case ArchAmd64:
		build.Goamd64 = []string{instructionSet}
	case ArchArm64:
		build.Goarm64 = []string{instructionSet}
	}
}

// generateConfig builds the project configuration. Only single-target configs
// (a non-nil currentWindowsOS) are restricted to the host OS and architecture;
// the full config must contain every supported target regardless of the machine
// that generates it. A non-empty instructionSet is set on every build of that
// architecture, which only happens for single-target optimized configs.
func generateConfig(currentWindowsOS OperatingSystem, architecture Architecture, instructionSet string, archives ...*Archive) error {
	if instructionSet != "" && currentWindowsOS == nil {
		return fmt.Errorf("an instruction set needs a single-target configuration")
	}
	operatingSystem := currentWindowsOS

	project := config.Project{
		Version: 2,
	}
	usedBuildIDs := make(map[string]bool)
	for _, a := range archives {
		// A regular release ships a single universal macOS archive per
		// package, so the per-architecture macOS builds are merged into one
		// multi-architecture build (and universalized below). Single-target
		// builds (build-current) keep one build per host architecture.
		var mergedOSes []OperatingSystem
		if operatingSystem == nil {
			mergedOSes = []OperatingSystem{OSMacOS}
		}
		archiveBuilds := a.Builds(mergedOSes...)
		if operatingSystem != nil {
			archiveBuilds = slices.DeleteFunc(archiveBuilds, func(build config.Build) bool {
				// Build IDs use OS.Name() (e.g., "linux", "mac", "win7", "win10")
				osName := operatingSystem.Name()
				return !strings.Contains(build.ID, "_"+osName+"_") ||
					!slices.Contains(build.Goarch, architecture.Goarch())
			})
			for i := range archiveBuilds {
				applyInstructionSet(&archiveBuilds[i], architecture, instructionSet)
			}
		}
		// GoReleaser requires every build ID in the project to be unique, but
		// the ID is built from the binary's destination path. The server and
		// launcher archives both ship their configurator as `config` on
		// Windows, so the second archive to claim the path gets the archive
		// name as a prefix. The archive still carries the right binary: its
		// IDs are computed from the renamed builds below.
		for i := range archiveBuilds {
			if usedBuildIDs[archiveBuilds[i].ID] {
				archiveBuilds[i].ID = uniqueBuildID(a.Name()+"-"+archiveBuilds[i].ID, usedBuildIDs)
			}
			usedBuildIDs[archiveBuilds[i].ID] = true
		}
		project.Builds = append(project.Builds, archiveBuilds...)
		project.Archives = append(project.Archives, a.Archives(archiveBuilds)...)
	}
	main := "./config-helper"
	windowsTargets := Targets64Windows
	if currentWindowsOS == OSWindowsLegacy {
		windowsTargets = NewBinaryTargets()
		windowsTargets.AddTarget(OSWindowsLegacy, ArchAmd64)
	}
	// Filter config-helper builds to only current target
	if operatingSystem != nil {
		filteredWindowsTargets := NewBinaryTargets()
		for target, archs := range *windowsTargets {
			if target.Goos() == operatingSystem.Goos() {
				for arch := range archs {
					if arch.Goarch() == architecture.Goarch() {
						filteredWindowsTargets.AddTarget(target, arch)
					}
				}
			}
		}
		windowsTargets = filteredWindowsTargets
	}
	for target, archs := range *windowsTargets {
		for arch := range archs {
			binary := filepath.Join("bin", fmt.Sprintf("%s_%s", main, arch.Goarch()))
			id := fmt.Sprintf("%s_%s_%s", binary, target.Goos(), arch.Goarch())
			build := config.Build{
				ID:     id,
				Goos:   []string{target.Goos()},
				Goarch: []string{arch.Goarch()},
				Main:   main,
				Binary: binary,
			}
			if tool := target.Tool(); tool != "" {
				build.Tool = tool
			}
			applyInstructionSet(&build, architecture, instructionSet)
			project.Builds = append(project.Builds, build)
		}
	}
	for i, arch := range project.Archives {
		if strings.Contains(arch.ID, "win") {
			continue
		}
		// config-helper only compiles for Windows amd64/arm64 (Targets64Windows),
		// and those PE64 binaries are not executable on a 32-bit userland, so
		// the 32-bit archives must not ship them.
		if strings.Contains(arch.ID, "_386") || strings.Contains(arch.ID, "_arm-") {
			continue
		}
		var targets []string
		if strings.Contains(arch.ID, "launcher") || strings.Contains(arch.ID, "battle-server-manager") {
			targets = []string{"."}
		} else if strings.Contains(arch.ID, "full") {
			targets = []string{"./launcher", "./battle-server-manager"}
		} else {
			continue
		}
		amd64 := strings.Contains(arch.ID, "amd64")
		arm64 := strings.Contains(arch.ID, "arm64")
		if !amd64 && !arm64 {
			amd64 = true
			arm64 = true
		}
		var names []string
		if amd64 {
			names = append(names, "dist/bin/config-helper_amd64_windows_amd64_windows_amd64_v1")
		}
		if arm64 {
			names = append(names, "dist/bin/config-helper_arm64_windows_arm64_windows_arm64_v8.0")
		}
		for _, name := range names {
			for _, target := range targets {
				project.Archives[i].Files = append(project.Archives[i].Files, config.File{
					Source:      name,
					Destination: target,
				})
			}
		}
	}
	// An optimized archive only runs on CPUs with the chosen instruction set,
	// so its file name says which one the same way a per-instruction-set
	// archive generated from the targets does.
	if instructionSet != "" {
		for i := range project.Archives {
			project.Archives[i].ID += "-" + instructionSet
			project.Archives[i].NameTemplate += "-" + instructionSet
		}
	}
	project.UniversalBinaries = universalBinaries(project.Builds)
	if operatingSystem != nil {
		project.UniversalBinaries = nil
	}

	project.Checksum = config.Checksum{
		NameTemplate: `{{ .ProjectName }}_{{ .RawVersion }}_checksums.txt`,
	}
	project.Signs = []config.Sign{
		{
			Artifacts: "checksum",
			Cmd:       "gpg2",
			Args:      []string{"--batch", "-u", "{{ .Env.GPG_FINGERPRINT }}", "--output", "${signature}", "--detach-sign", "${artifact}"},
		},
	}
	project.Release = config.Release{
		Draft: true,
		// Re-running the workflow for the same tag must not reuse a draft that
		// already holds assets from a previous run: GitHub rejects those
		// uploads with 422 already_exists and GoReleaser has to delete and
		// re-upload each one. Replacing the draft keeps every run idempotent.
		ReplaceExistingDraft:     true,
		UseExistingDraft:         false,
		ReplaceExistingArtifacts: true,
		Prerelease:               `auto`,
	}
	marshal, err := yaml.Marshal(&project)
	if err != nil {
		return err
	}
	return os.WriteFile(".goreleaser.yaml", marshal, 0o644)
}
