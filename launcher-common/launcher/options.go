package launcher

import (
	"github.com/luskaner/ageServer/common/game"
)

// ClientLauncherOptions lists the values Client.Executable accepts for a game on
// a platform: "auto", the official launchers that platform supports, and
// "custom" for a path.
//
// The rules are per platform and per game — the Microsoft Store launcher is
// Windows-only and not for AoM, native Steam on macOS only runs AoE II, the
// Wine/CrossOver variants are Unix-only — so they live next to the run that
// honours them instead of being repeated by a frontend, which would drift the
// first time one of the two changed.
func ClientLauncherOptions(gameID string, goos string) []string {
	options := []string{ModeAuto}
	switch goos {
	case "windows":
		options = append(options, "steam")
		if gameID != game.AoM && gameID != game.DoW {
			options = append(options, "msstore")
		}
	case "darwin":
		if gameID == game.AoE2 {
			options = append(options, "steam")
		}
		options = append(options, "steam_crossover", "steam_wine")
	default:
		options = append(options, "steam", "steam_crossover", "steam_wine")
	}
	return append(options, "custom")
}
