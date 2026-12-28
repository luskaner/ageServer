package leaderboard

import (
	"net/http"
	"slices"

	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/logger"
	"github.com/luskaner/ageServer/server/internal/models"
)

const (
	maxAvatarStatLeaderboardPageSize = 100
	avatarStatLeaderboardVerifiedLib = 162
)

type getAvatarStatLeaderBoardRequest struct {
	AvatarStatID int32 `schema:"avatarStat_id"`
	Start        int   `schema:"start"`
	Count        int   `schema:"count"`
}

type avatarStatLeaderboardRow struct {
	user        models.User
	value       int64
	lastUpdated int64
}

// GetAvatarStatLeaderBoard returns the AoE3 lib162 avatar-stat ladder page.
//
// The captured official shape for start=1&count=1 is
//
//	[0, [[avatarStatID, profileID, opaqueInt, str, value, timestamp, int]], [ProfileInfo]]
//
// and [0, [], []] when there is no row. Only entry[0] (the requested
// avatarStat_id) and entry[1] (the profile namespace id, equal to
// ProfileInfo[1]) are capture-proven relations. The remaining entry slots are
// LAN-local placeholders with the captured JSON types: slot 2 is the 1-based
// position in the local value-descending order, slot 3 is the alias, slot 4 is
// the stat value, slot 5 is its last-updated time and slot 6 is 0. Their
// official meanings, lastCallTime semantics, general pagination and the
// lib194 layout remain pending until evidence exists.
func GetAvatarStatLeaderBoard(w http.ResponseWriter, r *http.Request) {
	var req getAvatarStatLeaderBoardRequest
	if err := i.Bind(r, &req); err != nil {
		logger.Printf("leaderboard.getAvatarStatLeaderBoard: could not bind query: %s\n", err)
		i.JSON(&w, i.A{0, i.A{}, i.A{}})
		return
	}
	if req.AvatarStatID <= 0 {
		i.JSON(&w, i.A{0, i.A{}, i.A{}})
		return
	}
	clientLibVersion := models.SessionOrPanic(r).GetClientLibVersion()
	if clientLibVersion != avatarStatLeaderboardVerifiedLib {
		// Only the lib162 response layout has official captures. Keep the previous
		// empty answer for every other library (notably lib194) until its layout
		// is verified.
		logger.Printf(
			"leaderboard.getAvatarStatLeaderBoard: clientLibVersion=%d layout pending; returning empty\n",
			clientLibVersion,
		)
		i.JSON(&w, i.A{0, i.A{}, i.A{}})
		return
	}
	start := max(req.Start, 1)
	count := min(max(req.Count, 1), maxAvatarStatLeaderboardPageSize)

	users := models.G(r).Users()
	rows := collectAvatarStatLeaderboardRows(users, req.AvatarStatID)
	slices.SortStableFunc(rows, func(a, b avatarStatLeaderboardRow) int {
		if a.value != b.value {
			if a.value > b.value {
				return -1
			}
			return 1
		}
		switch {
		case a.user.GetId() < b.user.GetId():
			return -1
		case a.user.GetId() > b.user.GetId():
			return 1
		default:
			return 0
		}
	})
	startIndex := start - 1
	if startIndex >= len(rows) {
		i.JSON(&w, i.A{0, i.A{}, i.A{}})
		return
	}
	end := min(startIndex+count, len(rows))
	entries := i.A{}
	profiles := i.A{}
	for offset, row := range rows[startIndex:end] {
		profileInfo := row.user.EncodeProfileInfo(clientLibVersion)
		entries = append(entries, i.A{
			req.AvatarStatID,               // [0] requested avatarStat_id (capture-proven)
			profileInfo[1],                 // [1] ProfileInfo[1] profile namespace (capture-proven)
			int64(startIndex + offset + 1), // [2] LAN-local position; official meaning pending
			row.user.GetAlias(),            // [3] LAN-local alias; official meaning pending
			row.value,                      // [4] LAN-local stat value; official meaning pending
			row.lastUpdated,                // [5] LAN-local last-updated time; official meaning pending
			int64(0),                       // [6] LAN-local placeholder; official meaning pending
		})
		profiles = append(profiles, profileInfo)
	}
	logger.Printf(
		"leaderboard.getAvatarStatLeaderBoard: avatarStat_id=%d start=%d count=%d total=%d returned=%d\n",
		req.AvatarStatID,
		start,
		count,
		len(rows),
		len(entries),
	)
	i.JSON(&w, i.A{0, entries, profiles})
}

func collectAvatarStatLeaderboardRows(users models.Users, avatarStatID int32) []avatarStatLeaderboardRow {
	rows := make([]avatarStatLeaderboardRow, 0)
	for userID := range users.GetUserIds() {
		user, ok := users.GetUserById(userID)
		if !ok {
			continue
		}
		avatarStats := user.GetAvatarStats()
		if avatarStats == nil {
			continue
		}
		_ = avatarStats.WithReadOnly(func(stats *models.AvatarStats) error {
			if stats == nil {
				return nil
			}
			stat, found := stats.GetStat(avatarStatID)
			if !found {
				return nil
			}
			rows = append(rows, avatarStatLeaderboardRow{
				user:        user,
				value:       stat.Value,
				lastUpdated: stat.LastUpdated.Unix(),
			})
			return nil
		})
	}
	return rows
}
