// Package userdata answers the two questions the launcher's isolation needs:
// whether the game profile is isolated and, when it is, which base folder it
// hangs from.
//
// The base is the folder the launcher derives `Games/<game>` (or
// `My Games/<game>`) from: the user profile on Windows, the Wine prefix's
// `users/<user>` on Unix. Client.Isolation.Path keeps that base in
// config.<game>.toml.
package userdata

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"

	agegame "github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/launcher-common/userData"

	"github.com/luskaner/ageServer/config-assistant/targetos"
)

// Decision is what the wizard decided about isolation.
type Decision struct {
	// Isolate is the answer to "keep the profile apart from the real one".
	Isolate bool `json:"isolate"`
	// Auto asks the launcher to derive the base itself. Only Windows can.
	Auto bool `json:"auto"`
	// Base is the userData base folder when it is not automatic.
	Base string `json:"base"`
}

// WindowsAuto is the value the launcher resolves from the Documents folder.
const WindowsAuto = "auto"

// Default asks for the official launcher's behaviour: isolation on, the base
// derived by the launcher where that is possible.
func Default(target targetos.OS) Decision {
	if target == targetos.Windows {
		return Decision{Isolate: true, Auto: true}
	}
	return Decision{Isolate: true}
}

// ProposeBase is the base folder the assistant can suggest without asking.
//
// Windows derives it in the launcher (`auto`), so there is nothing to propose.
// Unix needs a real path for an isolated profile, and the Wine prefix of the
// Steam library is the one that belongs to this game: it is proposed when it
// can be computed, and left empty for the user to fill in when it cannot.
func ProposeBase(target targetos.OS, gameID string) string {
	if target == targetos.Windows {
		return WindowsAuto
	}
	profile := steamProfile(gameID)
	if profile == "" {
		return ""
	}
	return CompleteProfile(profile, gameID)
}

// CompleteProfile finishes a Wine user profile with the part the game's data
// hangs from.
//
// wine.UserProfile returns `dosdevices/c:/users/<user>`, which is the Windows
// `%USERPROFILE%`; AoE IV keeps its data in `Documents`, while the other games
// keep it directly under the profile. The helper may or may not have added the
// Documents level already, so it is added once.
func CompleteProfile(profile string, gameID string) string {
	if gameID != agegame.AoE4 {
		return profile
	}
	normalised := strings.ReplaceAll(profile, `\`, "/")
	if strings.HasSuffix(strings.ToLower(normalised), "/documents") {
		return profile
	}
	return path.Join(normalised, "Documents")
}

// GameFolder is the folder the game's data ends up in: the base plus the
// `Games`/`My Games` level userData.NewPath adds.
//
// It is a preview, so it composes the folder instead of validating the base:
// the wizard shows what the launcher will use on the target machine, and an
// automatic Windows base (`%USERPROFILE%`) or a Wine profile is not a path this
// process can open. The launcher itself still goes through userData.NewPath,
// which refuses a base whose meaning depends on the working directory.
func GameFolder(base string, gameID string) string {
	if base == "" {
		return ""
	}
	return userData.FolderUnder(base, gameID)
}

// LauncherValue is what [Client.Isolation] Path gets.
//
// An automatic Windows base is written as `auto` so the launcher derives it on
// the machine the game runs on; a Unix base is always explicit because the
// launcher cannot derive one there.
func (d Decision) LauncherValue(target targetos.OS) string {
	if target == targetos.Windows && d.Auto {
		return WindowsAuto
	}
	return normalizeSeparators(d.Base, target)
}

func normalizeSeparators(value string, target targetos.OS) string {
	if value == "" {
		return ""
	}
	if target == targetos.Windows {
		return strings.ReplaceAll(value, "/", `\`)
	}
	return strings.ReplaceAll(value, `\`, "/")
}

// Validate checks a decision against the target.
func (d Decision) Validate(target targetos.OS) error {
	if !d.Isolate {
		return nil
	}
	if target == targetos.Windows {
		if d.Auto {
			return nil
		}
		if strings.TrimSpace(d.Base) == "" {
			return fmt.Errorf("choose the userData folder, or let the launcher derive it")
		}
		return nil
	}
	if strings.TrimSpace(d.Base) == "" {
		return fmt.Errorf("an isolated profile on Unix needs the userData folder: the launcher cannot derive it from the Wine prefix")
	}
	value := normalizeSeparators(d.Base, target)
	if !strings.HasPrefix(value, "/") {
		return fmt.Errorf("the userData folder has to be an absolute path")
	}
	if strings.ContainsRune(value, '\x00') {
		return fmt.Errorf("the userData folder contains an invalid character")
	}
	return nil
}

// Modes returns the Client.Isolation values the decision writes.
func (d Decision) Modes(gameID string) (profiles string, metadata string) {
	if !d.Isolate {
		// 'required' with a custom launcher resolves to no isolation, which is
		// the launcher's documented way to share the real profile.
		return "required", "required"
	}
	profiles = "true"
	metadata = "true"
	if gameID == agegame.AoE1 || gameID == agegame.DoW {
		// AoE: DE and DoW: DE have no metadata cache the launcher can isolate.
		metadata = "required"
	}
	return profiles, metadata
}

// NormalizePath cleans a typed base folder for the target's conventions.
func NormalizePath(value string, target targetos.OS) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if target == targetos.Windows {
		return filepath.Clean(strings.ReplaceAll(value, "/", `\`))
	}
	return path.Clean(strings.ReplaceAll(value, `\`, "/"))
}
