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
	// The observed updateTypes values do not prove an absolute, delta or
	// clamping semantic for any title; see models.AvatarStatClientUpdateMode.
	UpdateTypes i.Json[[]int32] `schema:"updateTypes"`
}

func SetAvatarStatValues(w http.ResponseWriter, r *http.Request) {
	var req setAvatarStatValuesRequest
	if err := i.Bind(r, &req); err != nil || len(req.Values.Data) < 1 || len(req.AvatarStatIds.Data) != len(req.Values.Data) || len(req.UpdateTypes.Data) != len(req.Values.Data) {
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
	// Progressive mode never accepts arbitrary client avatar-stat writes as
	// proof of official progression. The observed updateTypes values are kept
	// disabled until correlated captures establish their semantics. The HTTP
	// response stays [0] and no stat is mutated or pushed.
	if i.ProgressionMasterEnabled() {
		logger.Printf(
			"leaderboard.setAvatarStatValues: user=%d ignored (progression AvatarStats=%t, client updateTypes unsupported) ids=%v values=%v updateTypes=%v\n",
			u.GetId(), i.ProgressionAvatarStatsEnabled(), req.AvatarStatIds.Data, req.Values.Data, req.UpdateTypes.Data,
		)
		i.JSON(&w, i.A{0})
		return
	}
	var currentGameFixedAvatarNames mapset.Set[string]
	var avatarStatDefinitions models.AvatarStatDefinitions
	if definitions := g.LeaderboardDefinitions(); definitions != nil {
		avatarStatDefinitions = definitions.AvatarStatDefinitions()
	}
	// age1 has no leaderboards.json, so the definitions can be nil. The legacy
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
	// Preserve the request's last value per id and its first-seen order so the
	// resulting rows (and pushes) are deterministic.
	values := make(map[int32]int64)
	var orderedIds []int32
	for j := 0; j < len(req.AvatarStatIds.Data); j++ {
		avatarStatId := req.AvatarStatIds.Data[j]
		if fixedAvatarIds.ContainsOne(avatarStatId) {
			continue
		}
		if _, exists := values[avatarStatId]; !exists {
			orderedIds = append(orderedIds, avatarStatId)
		}
		values[avatarStatId] = req.Values.Data[j]
	}
	updates := make([]models.AvatarStatUpdate, 0, len(orderedIds))
	for _, avatarStatId := range orderedIds {
		updates = append(updates, models.AvatarStatUpdate{
			StatID: avatarStatId,
			Value:  values[avatarStatId],
			Mode:   models.AvatarStatUpdateAbsolute,
		})
	}
	var changed []models.AvatarStat
	if len(updates) > 0 {
		_ = data.WithReadWrite(func(avatarStats *models.AvatarStats) error {
			changed, _ = avatarStats.ApplyUpdates(0, updates, nil)
			return nil
		})
	}
	logger.Printf("leaderboard.setAvatarStatValues: user=%d ids=%v values=%v updateTypes=%v\n", u.GetId(), req.AvatarStatIds.Data, req.Values.Data, req.UpdateTypes.Data)
	// #650: one push per changed stat, one five-field row per push, using the
	// profile namespace from #737. Absent metadata is encoded as "".
	for _, avatarStat := range changed {
		row := avatarStat.Encode(u.GetId())
		wss.SendOrStoreMessage(
			sess,
			"AvatarStatsUpdatedMessage",
			i.A{
				i.A{row},
			},
		)
	}
	i.JSON(&w, i.A{0})
}
