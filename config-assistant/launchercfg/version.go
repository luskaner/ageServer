package launchercfg

import (
	"fmt"
	"strconv"
	"strings"
)

// Version is the launcher's file version, in the four parts the PE resource
// carries.
type Version struct {
	Major int    `json:"major"`
	Minor int    `json:"minor"`
	Patch int    `json:"patch"`
	Build int    `json:"build"`
	Raw   string `json:"raw"`
}

// Known reports whether a version was read. An unknown launcher gets the
// conservative treatment: no optional argument is added.
func (v Version) Known() bool {
	return v.Raw != ""
}

// String is the dotted version.
func (v Version) String() string {
	if !v.Known() {
		return "unknown"
	}
	return v.Raw
}

// AtLeast compares against a dotted minimum.
func (v Version) AtLeast(major int, minor int, patch int) bool {
	if !v.Known() {
		return false
	}
	if v.Major != major {
		return v.Major > major
	}
	if v.Minor != minor {
		return v.Minor > minor
	}
	return v.Patch >= patch
}

// The releases that introduced each optional argument, as the README documents
// them. The signing-key argument came with AddSigKey, a later release than the
// hosts and certificate overrides.
const (
	overrideHostsMajor = 1
	overrideHostsMinor = 8
	overrideHostsPatch = 0

	sigKeyMajor = 1
	sigKeyMinor = 9
	sigKeyPatch = 0
)

// Capabilities is what a launcher version understands.
type Capabilities struct {
	OverrideHostsCerts bool   `json:"overrideHostsCerts"`
	SigKey             bool   `json:"sigKey"`
	Version            string `json:"version"`
}

// CapabilitiesFor decides the optional arguments for a version.
func CapabilitiesFor(version Version) Capabilities {
	return Capabilities{
		OverrideHostsCerts: version.AtLeast(overrideHostsMajor, overrideHostsMinor, overrideHostsPatch),
		SigKey:             version.AtLeast(sigKeyMajor, sigKeyMinor, sigKeyPatch),
		Version:            version.String(),
	}
}

// ParseVersion reads "1.8.0.0", "1.8.0" or a resource string such as
// "1.8.0.0 (build)".
func ParseVersion(raw string) (Version, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Version{}, false
	}
	number := strings.TrimSpace(strings.TrimLeft(raw, "vV"))
	for index, char := range number {
		if (char < '0' || char > '9') && char != '.' {
			number = strings.TrimSpace(number[:index])
			break
		}
	}
	number = strings.TrimSuffix(number, ".")
	if number == "" {
		return Version{}, false
	}
	parts := strings.Split(number, ".")
	if len(parts) > 4 {
		return Version{}, false
	}
	values := make([]int, 4)
	for index, part := range parts {
		value, err := strconv.Atoi(part)
		if err != nil || value < 0 {
			return Version{}, false
		}
		values[index] = value
	}
	return Version{
		Major: values[0],
		Minor: values[1],
		Patch: values[2],
		Build: values[3],
		Raw:   strings.Join(parts, "."),
	}, true
}

// VersionOf reads the launcher's version from its executable. It is a variable
// so a test can answer without a Windows binary.
var VersionOf = ReadVersion

// NotesFor is the sentence a page shows next to the detected version.
func NotesFor(exePath string, version Version) []string {
	_, notes := capabilityReport(exePath, version)
	return notes
}

// capabilityReport is the sentence a page shows next to the detected version.
func capabilityReport(exePath string, version Version) (Capabilities, []string) {
	capabilities := CapabilitiesFor(version)
	var notes []string
	if !version.Known() {
		notes = append(notes, fmt.Sprintf("The version of %s could not be read, so the optional arguments are not added.", exePath))
		return capabilities, notes
	}
	if !capabilities.OverrideHostsCerts {
		notes = append(notes, "This launcher predates 1.8.0: --overrideHosts and --overrideCerts are not added, and AgeFakeHostsCerts.dll will only handle host resolution if the launcher is newer.")
	}
	if !capabilities.SigKey {
		notes = append(notes, "This launcher does not support {SigKeyFilePath}: --sigkey-der is not added, and AgeFakeSignKey.dll stays inert.")
	}
	return capabilities, notes
}
