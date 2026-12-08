//go:build !windows

package bsmcfg

import (
	"os"

	"github.com/luskaner/ageServer/common/game/steam"
)

func detectCandidates(gameID string) []Candidate {
	installed, ok := steam.NewGame(gameID)
	if !ok {
		return nil
	}
	folder := installed.Path()
	if folder == "" {
		return nil
	}
	path, ok := candidatePath(folder, gameID)
	if !ok {
		return nil
	}
	if info, err := os.Stat(path); err != nil || info.IsDir() {
		return nil
	}
	return []Candidate{candidate(gameID, path, "Steam")}
}
