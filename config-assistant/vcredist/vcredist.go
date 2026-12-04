// Package vcredist checks the Microsoft Visual C++ Redistributable the DLLs and
// the emulator need.
//
// This repository's DLLs and the vs22 emulator are built with the VS2022
// toolset (v143), so what has to be installed is the 14.40 series: a v14
// redistributable has to be at least as new as the toolset that produced the
// binary. The VS2022 redistributable is also the newest one that still
// installs on Windows 7 SP1, which the vs22 emulator targets.
package vcredist

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/luskaner/ageServer/config-assistant/targetos"
)

const (
	// MinimumVersion is the oldest runtime the v143 binaries load with.
	MinimumVersion = "14.40.0"
	// DownloadURL is the VS2022 x64 redistributable. The page behind it serves
	// the latest 14.4x build.
	DownloadURL = "https://aka.ms/vs/17/release/vc_redist.x64.exe"
	// InstallerName is how the downloaded file is saved.
	InstallerName = "vc_redist.x64.exe"
	// RegistryKey is where the runtime records itself.
	RegistryKey = `SOFTWARE\Microsoft\VisualStudio\14.0\VC\Runtimes\x64`
)

// ValidateInstaller checks that a downloaded redistributable is a Windows
// executable of a plausible size. It catches an HTML error page saved under the
// installer name and a truncated file before the page offers to run it.
func ValidateInstaller(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open the redistributable: %w", err)
	}
	defer func() { _ = file.Close() }()
	stat, err := file.Stat()
	if err != nil {
		return fmt.Errorf("read the redistributable: %w", err)
	}
	if stat.Size() < 1<<20 {
		return fmt.Errorf("the redistributable is only %d bytes", stat.Size())
	}
	var header [2]byte
	if _, err := io.ReadFull(file, header[:]); err != nil {
		return fmt.Errorf("read the redistributable header: %w", err)
	}
	if string(header[:]) != "MZ" {
		return fmt.Errorf("the redistributable is not a Windows executable")
	}
	return nil
}

// Status is what the step shows.
type Status struct {
	// Required is true when the target is Windows. A Unix target runs the
	// Windows binaries inside a Wine prefix, which has its own runtime.
	Required bool `json:"required"`
	// Installed reports the runtime's presence.
	Installed bool `json:"installed"`
	// Version is the installed version, when it was read.
	Version string `json:"version"`
	// MeetsMinimum reports whether the installed version can load the DLLs.
	MeetsMinimum bool `json:"meetsMinimum"`
	// Minimum and DownloadURL are the constants, repeated for the page.
	Minimum     string `json:"minimum"`
	DownloadURL string `json:"downloadUrl"`
}

// Detect reads the runtime's registry entry on Windows. On any other host the
// step is not applicable.
func Detect(target targetos.OS) (Status, error) {
	status := Status{
		Required:    target == targetos.Windows,
		Minimum:     MinimumVersion,
		DownloadURL: DownloadURL,
	}
	if !status.Required {
		return status, nil
	}
	installed, version, err := readInstalled()
	if err != nil {
		return status, err
	}
	status.Installed = installed
	status.Version = version
	status.MeetsMinimum = installed && AtLeast(version, MinimumVersion)
	return status, nil
}

// AtLeast compares two dotted versions, ignoring a leading 'v' and any trailing
// qualifier.
func AtLeast(version string, minimum string) bool {
	got, ok := parse(version)
	if !ok {
		return false
	}
	want, ok := parse(minimum)
	if !ok {
		return false
	}
	for index := 0; index < len(want); index++ {
		value := 0
		if index < len(got) {
			value = got[index]
		}
		if value != want[index] {
			return value > want[index]
		}
	}
	return true
}

func parse(version string) ([]int, bool) {
	version = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(version), "v"))
	version = strings.TrimPrefix(version, "V")
	if version == "" {
		return nil, false
	}
	parts := strings.Split(version, ".")
	values := make([]int, 0, len(parts))
	for _, part := range parts {
		digits := part
		for index, char := range part {
			if char < '0' || char > '9' {
				digits = part[:index]
				break
			}
		}
		if digits == "" {
			break
		}
		value, err := strconv.Atoi(digits)
		if err != nil {
			return nil, false
		}
		values = append(values, value)
	}
	if len(values) == 0 {
		return nil, false
	}
	return values, true
}

// Describe is the sentence the step shows.
func (s Status) Describe() string {
	switch {
	case !s.Required:
		return "Not needed for a Unix target: the Windows binaries run inside the Wine prefix, which brings its own runtime."
	case !s.Installed:
		return fmt.Sprintf("Not installed. The DLLs need the Microsoft Visual C++ Redistributable %s or newer.", s.Minimum)
	case !s.MeetsMinimum:
		return fmt.Sprintf("Version %s is too old: the DLLs need %s or newer.", s.Version, s.Minimum)
	default:
		return fmt.Sprintf("Version %s is installed.", s.Version)
	}
}
