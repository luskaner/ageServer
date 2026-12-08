//go:build windows

package bsmcfg

import (
	"os"

	"github.com/luskaner/ageServer/common/game/appx"
	"github.com/luskaner/ageServer/common/game/steam"
)

func detectCandidates(gameID string) []Candidate {
	var found []Candidate
	if installed, ok := steam.NewGame(gameID); ok {
		if folder := installed.Path(); folder != "" {
			if path, ok := candidatePath(folder, gameID); ok {
				if info, err := os.Stat(path); err == nil && !info.IsDir() {
					found = append(found, candidate(gameID, path, "Steam"))
				}
			}
		}
	}
	if installed, ok := appx.NewGame(gameID); ok {
		if folder := installed.Path(); folder != "" {
			if path, ok := candidatePath(folder, gameID); ok {
				if info, err := os.Stat(path); err == nil && !info.IsDir() {
					found = append(found, candidate(gameID, path, "Microsoft Store"))
				}
			}
		}
	}
	return found
}
