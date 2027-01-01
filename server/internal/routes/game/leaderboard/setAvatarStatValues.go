package leaderboard

import (
	"net/http"

	mapset "github.com/deckarep/golang-set/v3"
	"github.com/luskaner/ageServer/common/game"
	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/logger"
	"github.com/luskaner/ageServer/server/internal/models"
	"github.com/luskaner/ageServer/server/internal/routes/wss"
)

// TODO: Any fixed stats for aoe4?

var fixedAvatarNames = map[string]mapset.Set[string]{
	game.AoM: mapset.NewSet[string]("STAT_GAUNTLET_REWARD_FAVOUR", "STAT_GAUNTLET_REWARD_XP"),
}

type setAvatarStatValuesRequest struct {
	AvatarStatIds i.Json[[]int32] `schema:"avatarStat_ids"`
	Values        i.Json[[]int64] `schema:"values"`
	// TODO: Implement when we know what it means
	UpdateTypes i.Json[[]int32] `schema:"updateTypes"`
}

// maxAvatarStatIdsPerRequest bounds the client-supplied avatarStat_ids array.
// The official avatar-stat catalog has ~703 definitions per game, so no
// legitimate request needs anywhere near this many entries (GHSA-fpfj-2vp6-gfm6:
// an unbounded array caused quadratic CPU/memory in this handler).
const maxAvatarStatIdsPerRequest = 1024

func SetAvatarStatValues(w http.ResponseWriter, r *http.Request) {
	var req setAvatarStatValuesRequest
	if err := i.Bind(r, &req); err != nil || len(req.Values.Data) < 1 || len(req.AvatarStatIds.Data) != len(req.Values.Data) || len(req.UpdateTypes.Data) != len(req.Values.Data) || len(req.AvatarStatIds.Data) > maxAvatarStatIdsPerRequest {
		i.JSON(&w, i.A{2})
		return
	}
	g := models.G(r)
	users := g.Users()
	sess := models.SessionOrPanic(r)
	u, ok := users.GetUserById(sess.GetUserId())
	if !ok {
		i.JSON(&w, i.A{2})
		return
	}
	if models.SafeForRequest(r) {
		logger.Printf("leaderboard.setAvatarStatValues: user=%d skipped (safe mode)\n", u.GetId())
		i.JSON(&w, i.A{0})
		return
	}
	var encodedAvatarStats i.A
	var currentGameFixedAvatarNames mapset.Set[string]
	var avatarStatDefinitions models.AvatarStatDefinitions
	if definitions := g.LeaderboardDefinitions(); definitions != nil {
		avatarStatDefinitions = definitions.AvatarStatDefinitions()
	}
	// age1 has no leaderboards.json, so the definitions can be nil. The
	// handler must not panic: it simply stores unknown avatar stats without
	// validating them against the catalog (D19).
	data := u.GetAvatarStats()
	if data == nil {
		logger.Printf("leaderboard.setAvatarStatValues: user=%d has no avatar stats store (no leaderboards.json)\n", u.GetId())
		i.JSON(&w, i.A{0})
		return
	}
	fixedAvatarIds := mapset.NewThreadUnsafeSet[int32]()
	if currentGameFixedAvatarNames, ok = fixedAvatarNames[g.Title()]; ok && avatarStatDefinitions != nil {
		for name := range currentGameFixedAvatarNames.Iter() {
			if id, ok := avatarStatDefinitions.GetIdByName(name); ok {
				fixedAvatarIds.Add(id)
			}
		}
	}
	values := make(map[int32]int64)
	statIDs := make([]int32, 0, len(req.AvatarStatIds.Data))
	for j := 0; j < len(req.AvatarStatIds.Data); j++ {
		avatarStatId := req.AvatarStatIds.Data[j]
		if fixedAvatarIds.ContainsOne(avatarStatId) {
			continue
		}
		if _, exists := values[avatarStatId]; !exists {
			statIDs = append(statIDs, avatarStatId)
		}
		values[avatarStatId] = req.Values.Data[j]
	}
	if len(statIDs) > 0 {
		_ = data.WithReadWrite(func(avatarStats *models.AvatarStats) error {
			for _, avatarStatId := range statIDs {
				value := values[avatarStatId]
				var avatarStat models.AvatarStat
				if avatarStat, ok = avatarStats.GetStat(avatarStatId); ok {
					avatarStat.SetValue(value)
				} else {
					avatarStat = models.NewAvatarStat(avatarStatId, value)
				}
				avatarStats.SetStat(avatarStat)
				encodedAvatarStats = append(encodedAvatarStats, avatarStat.Encode(u.GetId()))
			}
			return nil
		})
	}
	logger.Printf("leaderboard.setAvatarStatValues: user=%d ids=%d values=%d updateTypes=%d\n", u.GetId(), len(req.AvatarStatIds.Data), len(req.Values.Data), len(req.UpdateTypes.Data))
	for _, encodedAvatarStat := range encodedAvatarStats {
		// Official captured traffic emits one message per changed stat, each
		// carrying a single five-field row.
		wss.SendOrStoreMessage(
			sess,
			"AvatarStatsUpdatedMessage",
			i.A{
				i.A{encodedAvatarStat},
			},
		)
	}
	i.JSON(&w, i.A{0})
}
