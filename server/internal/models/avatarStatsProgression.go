package models

import (
	"encoding/json"
	"strconv"
	"strings"

	commonGame "github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/logger"
)

// AvatarStatChange is one profile's changed stats from a trusted match report.
// The route emits one AvatarStatsUpdatedMessage per stat, matching the #650
// one-row-per-push contract.
type AvatarStatChange struct {
	ProfileID int32
	Stats     []AvatarStat
}

// AvatarStatClientUpdateMode documents the updateTypes the client can send to
// setAvatarStatValues. The reviewed captures only establish the observed
// values (AoE2: 2; AoE4: 0 and 2; AoM: 0) and those values do not prove an
// absolute, delta or clamping semantic for any title. Every interpretation is
// therefore disabled: legacy mode keeps the historical set-absolute behavior
// and progressive mode ignores client writes entirely, so an unsupported
// updateTypes value is never persisted as official progression. When
// correlated evidence establishes a case, add it here with its proven mode.
func AvatarStatClientUpdateMode(gameID string, updateType int32) (AvatarStatUpdateMode, bool) {
	_ = updateType
	switch gameID {
	case commonGame.AoE2, commonGame.AoE4, commonGame.AoM:
		// Observed values: AoE2 2; AoE4 0/2; AoM 0. Semantics unproven.
		return AvatarStatUpdateAbsolute, false
	default:
		// AoE1/AoE3 have no official setAvatarStatValues capture.
		return AvatarStatUpdateAbsolute, false
	}
}

// IsReservedAvatarStatName reports whether a stat is owned by the AoM Gauntlet
// subissue (#781). This handler must never write those two stats; the Gauntlet
// progression writer is their only owner.
func IsReservedAvatarStatName(gameID, name string) bool {
	return gameID == commonGame.AoM &&
		(name == "STAT_GAUNTLET_REWARD_XP" || name == "STAT_GAUNTLET_REWARD_FAVOUR")
}

func avatarStatAllowed(gameID string, definitions AvatarStatDefinitions) func(int32) bool {
	return func(statID int32) bool {
		if definitions == nil {
			return false
		}
		name, ok := definitions.GetNameById(statID)
		if !ok {
			return false
		}
		return !IsReservedAvatarStatName(gameID, name)
	}
}

type matchCounterRule struct {
	statName string
	mode     AvatarStatUpdateMode
	aliases  []string
}

// matchCounterRules lists the counter keys that map to a catalog stat without
// guessing. Only counters whose meaning is directly established by the stat
// name are listed; per-civ victory stats, ELO ladders, offline counters,
// event/achievement stats and Gauntlet rewards remain disabled until separate
// evidence defines their formulas.
var matchCounterRules = map[string][]matchCounterRule{
	commonGame.AoE2: {
		// Cumulative career counters.
		{statName: "STAT_CAREER_UNITS_KILLED", mode: AvatarStatUpdateDelta, aliases: []string{"unitskilled", "unitkilled", "kills"}},
		{statName: "STAT_CAREER_UNITS_LOST", mode: AvatarStatUpdateDelta, aliases: []string{"unitslost"}},
		{statName: "STAT_CAREER_UNITS_CONVERTED", mode: AvatarStatUpdateDelta, aliases: []string{"unitsconverted", "converted"}},
		{statName: "STAT_CAREER_BUILDINGS_RAZED", mode: AvatarStatUpdateDelta, aliases: []string{"buildingsrazed", "razed"}},
		{statName: "STAT_CAREER_BUILDINGS_LOST", mode: AvatarStatUpdateDelta, aliases: []string{"buildingslost"}},
		// Highest values are absolute candidates and only move upward.
		{statName: "STAT_HIGHEST_SCORE_TOTAL", mode: AvatarStatUpdateMaximum, aliases: []string{"score", "scoretotal", "totalscore"}},
		{statName: "STAT_HIGHEST_SCORE_ECONOMIC", mode: AvatarStatUpdateMaximum, aliases: []string{"scoreeconomic", "economic", "econscore"}},
		{statName: "STAT_HIGHEST_SCORE_TECHNOLOGY", mode: AvatarStatUpdateMaximum, aliases: []string{"scoretechnology", "technology", "techscore"}},
	},
	commonGame.AoE3: {
		{statName: "STAT_RANKED_TOTAL_UNITS_KILLED", mode: AvatarStatUpdateDelta, aliases: []string{"unitskilled", "unitkilled", "kills"}},
		{statName: "STAT_RANKED_TOTAL_UNITS_LOST", mode: AvatarStatUpdateDelta, aliases: []string{"unitslost"}},
		{statName: "STAT_RANKED_TOTAL_UNITS_CONVERTED", mode: AvatarStatUpdateDelta, aliases: []string{"unitsconverted", "converted"}},
		{statName: "STAT_RANKED_TOTAL_BUILDINGS_RAZED", mode: AvatarStatUpdateDelta, aliases: []string{"buildingsrazed", "razed"}},
		{statName: "STAT_RANKED_TOTAL_BUILDINGS_LOST", mode: AvatarStatUpdateDelta, aliases: []string{"buildingslost"}},
		{statName: "STAT_RANKED_HIGHEST_SCORE_TOTAL", mode: AvatarStatUpdateMaximum, aliases: []string{"score", "scoretotal", "totalscore"}},
		{statName: "STAT_RANKED_HIGHEST_SCORE_MILITARY", mode: AvatarStatUpdateMaximum, aliases: []string{"scoremilitary", "military"}},
		{statName: "STAT_RANKED_HIGHEST_SCORE_ECONOMIC", mode: AvatarStatUpdateMaximum, aliases: []string{"scoreeconomic", "economic", "econscore"}},
	},
}

func normalizeCounterKey(key string) string {
	key = strings.ToLower(strings.TrimSpace(key))
	replacer := strings.NewReplacer("_", "", "-", "", " ", "")
	return replacer.Replace(key)
}

// parseMatchCounters decodes one player's counters JSON object. It accepts
// both a direct JSON object and the JSON-string-wrapped form some captures
// carry. Non-numeric values are ignored; malformed input returns nil.
func parseMatchCounters(raw string) map[string]int64 {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "{}" {
		return nil
	}
	if strings.HasPrefix(raw, `"`) {
		var unwrapped string
		if err := json.Unmarshal([]byte(raw), &unwrapped); err != nil {
			return nil
		}
		raw = strings.TrimSpace(unwrapped)
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	var object map[string]any
	if err := decoder.Decode(&object); err != nil {
		return nil
	}
	result := make(map[string]int64, len(object))
	for key, value := range object {
		var number int64
		switch typed := value.(type) {
		case json.Number:
			parsed, err := strconv.ParseInt(typed.String(), 10, 64)
			if err != nil {
				if floatValue, floatErr := strconv.ParseFloat(typed.String(), 64); floatErr == nil {
					number = int64(floatValue)
				} else {
					continue
				}
			} else {
				number = parsed
			}
		case float64:
			number = int64(typed)
		default:
			continue
		}
		result[normalizeCounterKey(key)] = number
	}
	return result
}

func matchCounterValue(counters map[string]int64, aliases []string) (int64, bool) {
	for _, alias := range aliases {
		if value, ok := counters[alias]; ok {
			return value, true
		}
	}
	return 0, false
}

func finalResult(result int32) bool {
	return result == 0 || result == 1
}

// DeriveMatchAvatarStatUpdates derives the supported avatar-stat updates of a
// finalized match report, keyed by profile id. It is pure: applying the
// returned updates, filtering unknown/reserved stats and deduplicating repeated
// match ids is done by ApplyMatchAvatarStats.
func DeriveMatchAvatarStatUpdates(gameID string, definitions AvatarStatDefinitions, match MatchResult) map[int32][]AvatarStatUpdate {
	if definitions == nil || len(match.Players) == 0 || len(match.Results) != len(match.Players) {
		return nil
	}
	for _, result := range match.Results {
		if !finalResult(result) {
			return nil
		}
	}
	add := func(updates []AvatarStatUpdate, statName string, mode AvatarStatUpdateMode, value int64) []AvatarStatUpdate {
		if IsReservedAvatarStatName(gameID, statName) {
			return updates
		}
		id, ok := definitions.GetIdByName(statName)
		if !ok {
			return updates
		}
		return append(updates, AvatarStatUpdate{StatID: id, Value: value, Mode: mode})
	}
	result := make(map[int32][]AvatarStatUpdate, len(match.Players))
	for index, profileID := range match.Players {
		playerResult := match.Results[index]
		var updates []AvatarStatUpdate
		switch gameID {
		case commonGame.AoE2:
			updates = add(updates, "STAT_TOTAL_GAMES", AvatarStatUpdateDelta, 1)
			updates = add(updates, "STAT_GAMES_PLAYED_ONLINE", AvatarStatUpdateDelta, 1)
			if playerResult == 1 {
				updates = add(updates, "STAT_NUM_WINS", AvatarStatUpdateDelta, 1)
			}
		case commonGame.AoE3:
			ranked := match.Rated || match.LeaderboardID > 0
			if ranked {
				updates = add(updates, "STAT_RANKED_TOTAL_GAMES", AvatarStatUpdateDelta, 1)
				if playerResult == 1 {
					updates = add(updates, "STAT_RANKED_TOTAL_WINS", AvatarStatUpdateDelta, 1)
				}
			}
		}
		rankedForCounters := true
		if gameID == commonGame.AoE3 {
			rankedForCounters = match.Rated || match.LeaderboardID > 0
		}
		if rankedForCounters && index < len(match.Counters) {
			counters := parseMatchCounters(match.Counters[index])
			if len(counters) > 0 {
				for _, rule := range matchCounterRules[gameID] {
					value, ok := matchCounterValue(counters, rule.aliases)
					if !ok {
						continue
					}
					// A match report cannot lower lifetime progress: negative
					// counter values are ignored rather than treated as a
					// decrement.
					if value < 0 && rule.mode == AvatarStatUpdateDelta {
						continue
					}
					updates = add(updates, rule.statName, rule.mode, value)
				}
			}
		}
		if len(updates) > 0 {
			result[profileID] = updates
		}
	}
	return result
}

// ApplyMatchAvatarStats applies the trusted match-derived avatar stat updates
// for each profile, atomically per profile and idempotently per match id. It
// returns the changed stats so the caller can push one message per stat.
//
// Nothing mutates when [Progression] Enabled or AvatarStats is false, when the
// match has no final result, or when [Safe] applies to that profile. Match
// history storage stays independent of this function.
func ApplyMatchAvatarStats(game Game, match MatchResult) []AvatarStatChange {
	if game == nil || !internal.ProgressionAvatarStatsEnabled() {
		return nil
	}
	var definitions AvatarStatDefinitions
	if leaderboards := game.LeaderboardDefinitions(); leaderboards != nil {
		definitions = leaderboards.AvatarStatDefinitions()
	}
	if definitions == nil {
		return nil
	}
	updatesByProfile := DeriveMatchAvatarStatUpdates(game.Title(), definitions, match)
	if len(updatesByProfile) == 0 {
		return nil
	}
	allowed := avatarStatAllowed(game.Title(), definitions)
	var changes []AvatarStatChange
	for _, profileID := range match.Players {
		updates := updatesByProfile[profileID]
		if len(updates) == 0 {
			continue
		}
		user, ok := game.Users().GetUserById(profileID)
		if !ok || user == nil {
			continue
		}
		if SafeForUser(game, user) {
			logger.Printf("leaderboard.avatarStatsProgression: user=%d match=%d skipped (safe mode)\n", user.GetId(), match.MatchID)
			continue
		}
		data := user.GetAvatarStats()
		if data == nil {
			continue
		}
		var profileChanges []AvatarStat
		var applied bool
		err := data.WithReadWrite(func(avatarStats *AvatarStats) error {
			profileChanges, applied = avatarStats.ApplyUpdates(match.MatchID, updates, allowed)
			return nil
		})
		if err != nil {
			logger.Printf("leaderboard.avatarStatsProgression: user=%d match=%d apply failed: %s\n", user.GetId(), match.MatchID, err)
			continue
		}
		if applied && len(profileChanges) > 0 {
			logger.Printf("leaderboard.avatarStatsProgression: user=%d match=%d updated=%d stats\n", user.GetId(), match.MatchID, len(profileChanges))
			changes = append(changes, AvatarStatChange{ProfileID: profileID, Stats: profileChanges})
		}
	}
	return changes
}
