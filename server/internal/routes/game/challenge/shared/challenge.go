package shared

import (
	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/models"
)

// GetChallengeProgressData returns the persisted progress for a specific user
// with the default seven-field layout:
// [progressID, definitionID, completionCount, progress, expiryTime,
// lastCompletedTime, assignedTime].
//
// When safe is true every record is encoded as pending, without touching the
// persisted document. A missing/legacy value is represented as an empty list,
// never as shared state.
func GetChallengeProgressData(user models.User, safe bool) i.A {
	return GetChallengeProgressDataFor(user, "", 0, safe)
}

// GetChallengeProgressDataFor returns the persisted progress for a specific
// user encoded for the given game title and client library version.
func GetChallengeProgressDataFor(user models.User, gameTitle string, clientLibVersion uint16, safe bool) i.A {
	if user == nil || user.GetChallengeProgress() == nil {
		return i.A{}
	}
	if models.UserOfficialData(user).Challenges {
		// Cached official progress is the real progress of the account, so it
		// is served as is even for safe sessions.
		safe = false
	} else if i.Authentication != "disabled" {
		// Do not present local fabricated completions before the official
		// refresh has stored the account's progress.
		safe = true
	}
	result := i.A{}
	_ = user.GetChallengeProgress().WithReadOnly(func(data *[]models.ChallengeProgress) error {
		if safe {
			result = models.EncodeChallengeProgressPendingFor(*data, gameTitle, clientLibVersion)
		} else {
			result = models.EncodeChallengeProgressFor(*data, gameTitle, clientLibVersion)
		}
		return nil
	})
	return result
}

// MatchStartRemoteProgressCap bounds how many challenge progress records of a
// remote peer the AoE IV MatchStartMessage carries when three or more players
// start a match together (issue #719).
//
// ageServer unlocks every challenge of the catalog for every profile, so an
// AoE IV profile holds one progress record per definition of challenges.json
// (1,063 records) instead of the few hundred records an official profile
// accumulates (83-300 records, measured on official captures). Encoded, one
// list takes about 40-46 KB depending on whether the records are served as
// completed or pending. The start message embeds the list of every player for
// every recipient, so it grows by that amount per additional player: 2 players
// stay near 96 KB and start, but 3 players reach about 143 KB and every client
// stalls on "Assigning teams" until the match times out. The official service
// never sends a start message that large (its biggest captured one, an
// 8-player match, is 92,466 bytes), which points at a client-side limit
// somewhere between the working 96 KB and the failing 143 KB.
//
// The cap keeps the recipient's own list complete and trims only the remote
// lists, which stay inside the range the official service sends (83-300
// records). With the cap an 8-player start message stays near 81 KB, below
// every size known to work. Stored progress and the challenge read endpoints
// are not affected: only the match start message is trimmed.
const MatchStartRemoteProgressCap = 96

// CapChallengeProgressData returns data trimmed to at most max records, the
// first ones in list order. Lists already within the bound are returned
// unchanged, and a non-positive max disables the trim. The result never shares
// its backing array with the input.
func CapChallengeProgressData(data i.A, max int) i.A {
	if max <= 0 || len(data) <= max {
		return data
	}
	trimmed := make(i.A, max)
	copy(trimmed, data[:max])
	return trimmed
}
