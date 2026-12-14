package goreleaser

import (
	"os"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestOptimizedConfigTargetsOneArchitectureWithInstructionSet(t *testing.T) {
	tests := []struct {
		name       string
		targetOS   OperatingSystem
		targetArch Architecture
		field      string
		value      string
	}{
		{"amd64", OSWindowsModern, ArchAmd64, "goamd64", "v3"},
		{"arm64", OSLinux, ArchArm64, "goarm64", "v8.1,crypto"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			original, err := os.Getwd()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chdir(original) })
			if err := os.Chdir(dir); err != nil {
				t.Fatal(err)
			}

			archive := NewArchive("server", Targets3264, nil)
			archive.AddMainBinary(NewBinary("./server", Targets3264))
			if err := generateConfig(test.targetOS, test.targetArch, test.value, archive); err != nil {
				t.Fatalf("generateConfig failed: %v", err)
			}
			data, err := os.ReadFile(".goreleaser.yaml")
			if err != nil {
				t.Fatal(err)
			}
			var project struct {
				Builds []struct {
					ID      string   `yaml:"id"`
					Goos    []string `yaml:"goos"`
					Goarch  []string `yaml:"goarch"`
					Goamd64 []string `yaml:"goamd64"`
					Goarm64 []string `yaml:"goarm64"`
				} `yaml:"builds"`
				Archives []struct {
					ID string `yaml:"id"`
				} `yaml:"archives"`
			}
			if err := yaml.Unmarshal(data, &project); err != nil {
				t.Fatalf("parse generated configuration: %v", err)
			}
			if len(project.Builds) == 0 {
				t.Fatal("generated configuration has no builds")
			}
			for _, build := range project.Builds {
				if len(build.Goos) != 1 || build.Goos[0] != test.targetOS.Goos() {
					t.Errorf("build %q goos = %v, want only %s", build.ID, build.Goos, test.targetOS.Goos())
				}
				if len(build.Goarch) != 1 || build.Goarch[0] != test.targetArch.Goarch() {
					t.Errorf("build %q goarch = %v, want only %s", build.ID, build.Goarch, test.targetArch.Goarch())
				}
				values := build.Goamd64
				if test.field == "goarm64" {
					values = build.Goarm64
				}
				if len(values) != 1 || values[0] != test.value {
					t.Errorf("build %q %s = %v, want [%s]", build.ID, test.field, values, test.value)
				}
			}
			wantArchive := "server_" + test.targetOS.Name() + "_" + test.targetArch.Goarch() + "-" + test.value
			if len(project.Archives) != 1 || project.Archives[0].ID != wantArchive {
				t.Errorf("archives = %v, want only %q", project.Archives, wantArchive)
			}
		})
	}
}
