// Package targetos models the operating system the configured game will run on.
//
// The assistant runs on the machine it is started on, but the emulator and the
// launcher may be prepared for a different one: a Linux user preparing a
// Windows install, or a Windows user preparing the Wine prefix of a Steam
// Deck. Linux and macOS share one option because every difference the wizard
// cares about (the Windows-style paths inside the prefix, the need for an
// explicit userData path) is the same for both.
package targetos

import (
	"fmt"
	"runtime"
)

// OS is the destination operating system.
type OS string

const (
	// Windows is a native Windows install.
	Windows OS = "windows"
	// Unix covers Linux and macOS, where the game runs inside a Wine prefix.
	Unix OS = "unix"
)

// Current is the operating system this process runs on.
func Current() OS {
	if runtime.GOOS == "windows" {
		return Windows
	}
	return Unix
}

// Parse reads the value the window sends back.
func Parse(value string) (OS, error) {
	switch value {
	case string(Windows):
		return Windows, nil
	case string(Unix):
		return Unix, nil
	default:
		return "", fmt.Errorf("unsupported target operating system %q", value)
	}
}

// Valid reports whether o is a known target.
func (o OS) Valid() bool {
	return o == Windows || o == Unix
}

// Name is the label the window shows.
func (o OS) Name() string {
	switch o {
	case Windows:
		return "Windows"
	case Unix:
		return "Unix (Linux and macOS)"
	default:
		return string(o)
	}
}

// IsCurrent reports whether the target is the machine the assistant runs on.
// Only then can a path be checked against the filesystem: a Windows install
// prepared from Linux has paths that do not exist here, and creating them would
// be wrong.
func (o OS) IsCurrent() bool {
	return o == Current()
}

// RealValidation reports whether paths may be touched. A target different from
// the host is validated syntactically only.
func (o OS) RealValidation() bool {
	return o.IsCurrent()
}

// ValidationGOOS is the runtime.GOOS spelling the ageServer launcher validation
// expects. A Unix target is validated as Linux because that is the stricter of
// the two: it is the platform that requires Client.Isolation.Path when the
// profile is isolated.
func (o OS) ValidationGOOS() string {
	if o == Windows {
		return "windows"
	}
	return "linux"
}

// Wine reports whether the game runs inside a Wine prefix.
func (o OS) Wine() bool {
	return o == Unix
}
