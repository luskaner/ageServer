//go:build windows

package game

import (
	agegame "github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/common/game/appx"
)

// storeInstalls lists the Microsoft Store installation of a game, when the
// Store package is registered for the current user. appx returns the protected
// WindowsApps folder; the caller treats it as an official Xbox install and does
// not try to write the Goldberg loader into it.
func storeInstalls(gameID string) []Found {
	info, ok := agegame.InfoFor(gameID)
	if !ok {
		return nil
	}
	installed, ok := appx.NewGame(gameID)
	if !ok {
		return nil
	}
	folder := installed.Path()
	if folder == "" {
		return nil
	}
	return []Found{describe(info, folder, SourceStore)}
}
