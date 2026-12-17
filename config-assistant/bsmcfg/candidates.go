package bsmcfg

import (
	"path/filepath"
	"strings"

	"github.com/luskaner/ageServer/common/battleServer"
	agegame "github.com/luskaner/ageServer/common/game"
)

// Candidate is one BattleServer.exe the assistant found on this machine.
type Candidate struct {
	GameID   string `json:"gameId"`
	GameName string `json:"gameName"`
	Path     string `json:"path"`
	Source   string `json:"source"`
}

// ExecutableCandidates lists the BattleServer.exe files the manager can use for a game,
// in the manager's own fallback order. AoM: RT and AoE IV have no usable
// BattleServer of their own, so they use the AoE II: DE one, exactly as the
// manager's automatic resolver does.
func ExecutableCandidates(gameID string) []Candidate {
	target := gameID
	if target == agegame.AoE4 || target == agegame.AoM || target == agegame.DoW {
		target = agegame.AoE2
	}
	var found []Candidate
	seen := make(map[string]bool)
	for _, priority := range battleServer.ResolvePathPriority(target) {
		for _, candidate := range detectCandidates(priority) {
			key := strings.ToLower(filepath.Clean(candidate.Path))
			if seen[key] {
				continue
			}
			seen[key] = true
			found = append(found, candidate)
		}
	}
	return found
}

// candidatePath joins a game folder and the BattleServer suffix the game uses.
func candidatePath(folder string, gameID string) (string, bool) {
	ok, suffix := battleServer.ResolvePath(gameID)
	if !ok || folder == "" {
		return "", false
	}
	return filepath.Join(folder, suffix), true
}

// candidate describes one executable, with the game whose folder holds it.
func candidate(gameID string, path string, source string) Candidate {
	info, _ := agegame.InfoFor(gameID)
	return Candidate{
		GameID:   gameID,
		GameName: info.Name,
		Path:     filepath.Clean(path),
		Source:   source,
	}
}
