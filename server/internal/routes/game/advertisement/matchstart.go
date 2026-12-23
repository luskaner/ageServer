package advertisement

import (
	"github.com/luskaner/ageServer/common/game"
	i "github.com/luskaner/ageServer/server/internal"
	challengeShared "github.com/luskaner/ageServer/server/internal/routes/game/challenge/shared"
)

// matchStartProgress returns the challenge progress element (6th payload
// element) of the MatchStartMessage for the recipient at recipientIndex of
// challengeProgress, which lists one [userId, records] entry per starting peer
// in peer order.
//
// Issue #719: with three or more AoE IV peers each recipient keeps their own
// list complete and gets the remote lists trimmed to
// challengeShared.MatchStartRemoteProgressCap records, so the message stays
// below the sizes the game client accepts (see that constant for the
// measurements). Any other title or player count gets the lists exactly as
// passed, like before. Stored progress and the challenge read endpoints are
// not affected: only the match start message is trimmed.
func matchStartProgress(gameTitle string, recipientIndex int, challengeProgress []i.A) []i.A {
	if gameTitle != game.AoE4 || len(challengeProgress) < 3 {
		return challengeProgress
	}
	progress := make([]i.A, len(challengeProgress))
	for j, entry := range challengeProgress {
		list, _ := entry[1].(i.A)
		if j != recipientIndex {
			list = challengeShared.CapChallengeProgressData(list, challengeShared.MatchStartRemoteProgressCap)
		}
		progress[j] = i.A{entry[0], list}
	}
	return progress
}
