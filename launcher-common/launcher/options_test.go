package launcher

import (
	"slices"
	"testing"

	"github.com/luskaner/ageServer/common/game"
)

func TestClientLauncherOptions(t *testing.T) {
	cases := []struct {
		name   string
		gameID string
		goos   string
		want   []string
		absent []string
	}{
		{
			name:   "windows offers the store launcher",
			gameID: game.AoE2,
			goos:   "windows",
			want:   []string{ModeAuto, "steam", "msstore", "custom"},
		},
		{
			name:   "the store launcher does not run AoM",
			gameID: game.AoM,
			goos:   "windows",
			want:   []string{ModeAuto, "steam", "custom"},
			absent: []string{"msstore"},
		},
		{
			name:   "macOS only runs AoE II with native Steam",
			gameID: game.AoE2,
			goos:   "darwin",
			want:   []string{ModeAuto, "steam", "steam_crossover", "steam_wine", "custom"},
		},
		{
			name:   "the Wine variants are macOS and Linux",
			gameID: game.AoE3,
			goos:   "darwin",
			want:   []string{ModeAuto, "steam_crossover", "steam_wine", "custom"},
		},
		{
			name:   "linux has no store launcher",
			gameID: game.AoE2,
			goos:   "linux",
			want:   []string{ModeAuto, "steam", "steam_crossover", "steam_wine", "custom"},
			absent: []string{"msstore"},
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			options := ClientLauncherOptions(test.gameID, test.goos)
			for _, value := range test.want {
				if !slices.Contains(options, value) {
					t.Fatalf("%q is missing from %v", value, options)
				}
			}
			for _, value := range test.absent {
				if slices.Contains(options, value) {
					t.Fatalf("%q is offered on %s: %v", value, test.goos, options)
				}
			}
		})
	}
}
