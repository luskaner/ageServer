//go:build !windows

package userdata

import "github.com/luskaner/ageServer/common/game/steam"

// steamProfile is the Wine user profile of the Steam prefix, which only a Unix
// host can locate: it is where the Linux Steam library keeps the game's
// compatibility data.
func steamProfile(gameID string) string {
	return steam.UserProfilePath(gameID)
}
