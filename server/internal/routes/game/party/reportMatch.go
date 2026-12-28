package party

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/luskaner/ageServer/common/game"
	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/logger"
	"github.com/luskaner/ageServer/server/internal/models"
	"github.com/luskaner/ageServer/server/internal/routes/wss"
)

// reportMatchRequest mirrors the form the client posts. The list fields travel
// as JSON arrays, which i.Json decodes transparently. ItemUpdates is kept as
// raw text so one malformed value cannot fail the whole bind.
type reportMatchRequest struct {
	MatchID     int64           `schema:"match_id"`
	ProfileIDs  i.Json[[]int32] `schema:"profile_ids"`
	Results     i.Json[[]int32] `schema:"results"`
	TeamIDs     i.Json[[]int32] `schema:"teamIDs"`
	RaceIDs     i.Json[[]int32] `schema:"race_ids"`
	XPGained    i.Json[[]int32] `schema:"xpGained"`
	CountersZip string          `schema:"countersZip"`
	ItemUpdates string          `schema:"itemUpdates"`
	// simplayerIDs is a client-side unsigned value: AoE III sends 4294967295
	// (0xFFFFFFFF, "no sim player") and int32 cannot hold it, which failed the
	// whole bind and dropped the match. It is only logged, so int64 is enough.
	SimPlayerIDs i.Json[[]int64] `schema:"simplayerIDs"`
	CheckSums    i.Json[[]int32] `schema:"checkSums"`
	LastCallTime int64           `schema:"lastCallTime"`
}

const maxReportCountersSize = 1 << 20

// reportResultIncomplete is the result code the client sends when a match is
// left or aborted before a final outcome. The client logs "skipping because
// the result is not the final match result" for it instead of showing the
// post-game results.
const reportResultIncomplete int32 = 3

const (
	// maxReportPlayersAoE is the largest party in an Age of Empires match.
	maxReportPlayersAoE = 8
	// maxReportPlayersAoM is the largest party in Age of Mythology: Retold.
	maxReportPlayersAoM = 12
)

// maxReportPlayersForGame returns the largest party a real report can contain.
// AoE IV's 16-slot advertisement override is lobby display metadata, not a
// match size: the game itself tops out at 8 players like the other Age titles.
// The 1 MiB body cap alone still lets an attacker send ~165k entries, which is
// what the per-player SQLite inserts, notification structures and log line
// amplify.
func maxReportPlayersForGame(title string) int {
	if title == game.AoM {
		return maxReportPlayersAoM
	}
	return maxReportPlayersAoE
}

// defaultMatchCustomUpdate holds the empty document used for a key the client
// did not send. Unknown keys are kept as received so client-side data such as
// customScoring survives a round trip through the server.
var defaultMatchCustomUpdate = map[string]string{
	"itemUpdates":           "[]",
	"challengeUpdates":      "[]",
	"eventChallengeUpdates": "[]",
	"clientUpdates":         "{}",
}

// reportMatchResponse matches the official positional response. A successful
// report uses result code 0; malformed or unprocessable reports use code 2.
// replays holds the descriptors for slots 2 and 3, in that order. The response
// always has 16 elements, including age1: see replay-implementation.md §7.2.
func reportMatchResponse(resultCode int, replays []i.A) i.A {
	slot2, slot3 := emptyReplayDescriptor(), emptyReplayDescriptor()
	if len(replays) > 0 {
		slot2 = replays[0]
	}
	if len(replays) > 1 {
		slot3 = replays[1]
	}
	return i.A{resultCode, i.A{}, slot2, slot3, nil, i.A{}, i.A{}, i.A{}, i.A{}, i.A{}, i.A{}, 0, nil, i.A{}, i.A{}, i.A{}}
}

func decodeReportCounters(encoded string, playerCount int) ([]string, error) {
	// An empty value means "keep whatever is stored": the SQL upsert only
	// replaces a column when the new value is not empty.
	counters := make([]string, playerCount)
	if strings.TrimSpace(encoded) == "" {
		return counters, nil
	}

	var compressedValue string
	if err := json.Unmarshal([]byte(encoded), &compressedValue); err != nil {
		return counters, err
	}
	compressed, err := base64.StdEncoding.DecodeString(compressedValue)
	if err != nil {
		return counters, err
	}
	reader, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return counters, err
	}
	payload, readErr := io.ReadAll(io.LimitReader(reader, maxReportCountersSize+1))
	closeErr := reader.Close()
	if readErr != nil {
		return counters, readErr
	}
	if closeErr != nil {
		return counters, closeErr
	}
	if len(payload) > maxReportCountersSize {
		return counters, errors.New("decompressed counters exceed the size limit")
	}

	var decoded []string
	if err := json.Unmarshal(payload, &decoded); err != nil {
		return counters, err
	}
	if len(decoded) != playerCount {
		return counters, errors.New("counter count does not match profile_ids")
	}
	return decoded, nil
}

func normalizeMatchCustomUpdates(updates []string, playerCount int) ([]string, error) {
	// An empty value means "keep whatever is stored".
	normalized := make([]string, playerCount)
	if len(updates) == 0 {
		return normalized, nil
	}
	if len(updates) != playerCount {
		return normalized, errors.New("itemUpdates count does not match profile_ids")
	}

	var firstErr error
	for idx, raw := range updates {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		var decoded map[string]json.RawMessage
		if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if decoded == nil {
			decoded = make(map[string]json.RawMessage)
		}
		for key, value := range defaultMatchCustomUpdate {
			if len(decoded[key]) == 0 {
				decoded[key] = json.RawMessage(value)
			}
		}
		encoded, err := json.Marshal(decoded)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		normalized[idx] = string(encoded)
	}
	return normalized, firstErr
}

// applyLobbyMetadata copies the lobby metadata the client sent when hosting the
// advertisement into the match record. The official service echoes these blobs
// back in getRecentMatchHistory as encodedOptions and encodedSlots, and the
// client needs them to render the post-game results.
func applyLobbyMetadata(r *http.Request, result *models.MatchResult) {
	advertisements := models.G(r).Advertisements()
	if advertisements == nil {
		return
	}
	for _, profile := range result.Players {
		adv := advertisements.GetUserAdvertisement(profile)
		if adv == nil {
			continue
		}
		advertisements.WithReadLock(adv.GetId(), func() {
			if result.EncodedOptions == "" {
				result.EncodedOptions = adv.UnsafeGetOptions()
			}
			if result.EncodedSlots == "" {
				result.EncodedSlots = adv.UnsafeGetSlotInfo()
			}
			if result.MaxPlayers == 0 {
				result.MaxPlayers = int32(adv.UnsafeGetMaxPlayers())
			}
			if result.Description == "" {
				result.Description = adv.UnsafeGetDescription()
			}
			if result.MapName == "" {
				result.MapName = adv.UnsafeGetMapName()
			}
		})
		return
	}
}

// reportListsWithinLimit rejects reports whose per-player lists are larger
// than any real match. profile_ids drives the per-player DB inserts,
// notifications and log line; results and teams are walked separately by
// winnerTeam and gameResultNotification. The remaining lists are included for
// consistency with the client protocol, which sends one value per player.
func reportListsWithinLimit(limit int, profileIDs, results, teams, races, xpGained []int32) bool {
	return len(profileIDs) <= limit &&
		len(results) <= limit &&
		len(teams) <= limit &&
		len(races) <= limit &&
		len(xpGained) <= limit
}

// shouldSendResultNotification reports whether the players should receive the
// GameResultNotificationMessage for a report. The official service does not
// send it for a single-player report whose only result is incomplete (capture
// match 214605253, results=[3]): the client compares that 3 with the loss it
// derives from the empty winning-team list and logs "Reporting Desync", which
// opens the "Error loading match results" dialog. Multiplayer incomplete
// reports (for example [3,3]) still get the notification without winning
// teams, as in the official captures.
func shouldSendResultNotification(players, results []int32) bool {
	return !(len(players) == 1 && len(results) == 1 && results[0] == reportResultIncomplete)
}

// isIncompleteReport reports whether every result of a report is the
// "not final" code the client sends when the match is left or aborted.
func isIncompleteReport(results []int32) bool {
	if len(results) == 0 {
		return false
	}
	for _, result := range results {
		if result != reportResultIncomplete {
			return false
		}
	}
	return true
}

// hasFinalResult reports whether the stored per-player results describe a
// finished match. Pending rows carry -1 and aborted reports carry 3.
func hasFinalResult(results []int32) bool {
	if len(results) == 0 {
		return false
	}
	for _, result := range results {
		if result == -1 || result == reportResultIncomplete {
			return false
		}
	}
	return true
}

func ReportMatch(w http.ResponseWriter, r *http.Request) {
	var req reportMatchRequest
	if err := i.Bind(r, &req); err != nil {
		logger.Printf("party.reportMatch: could not bind form: %s\n", err)
		i.JSON(&w, reportMatchResponse(2, nil))
		return
	}
	if req.MatchID == 0 {
		logger.Printf("party.reportMatch: missing or invalid match_id\n")
		i.JSON(&w, reportMatchResponse(2, nil))
		return
	}

	result := models.MatchResult{
		MatchID:    req.MatchID,
		Players:    req.ProfileIDs.Data,
		Results:    req.Results.Data,
		Teams:      req.TeamIDs.Data,
		Races:      req.RaceIDs.Data,
		XPGained:   req.XPGained.Data,
		WinnerTeam: -1,
		FinishedAt: time.Now(),
	}
	if len(result.Players) == 0 {
		logger.Printf("party.reportMatch: match=%d has no profile_ids\n", req.MatchID)
		i.JSON(&w, reportMatchResponse(2, nil))
		return
	}
	limit := maxReportPlayersForGame(models.G(r).Title())
	if !reportListsWithinLimit(limit, result.Players, result.Results, result.Teams, result.Races, result.XPGained) {
		logger.Printf(
			"party.reportMatch: match=%d lists exceed the %d-player limit (profile_ids=%d results=%d teamIDs=%d race_ids=%d xpGained=%d)\n",
			req.MatchID, limit,
			len(result.Players), len(result.Results), len(result.Teams), len(result.Races), len(result.XPGained),
		)
		i.JSON(&w, reportMatchResponse(2, nil))
		return
	}
	counters, err := decodeReportCounters(req.CountersZip, len(result.Players))
	if err != nil {
		logger.Printf("party.reportMatch: match=%d invalid countersZip: %s\n", req.MatchID, err)
	}
	result.Counters = counters
	var parsedUpdates i.Json[[]string]
	if parseErr := parsedUpdates.UnmarshalText([]byte(req.ItemUpdates)); parseErr != nil && strings.TrimSpace(req.ItemUpdates) != "" {
		// A malformed itemUpdates must not prevent the match from being stored.
		logger.Printf("party.reportMatch: match=%d invalid itemUpdates, using defaults: %s\n", req.MatchID, parseErr)
	}
	customUpdates, err := normalizeMatchCustomUpdates(parsedUpdates.Data, len(result.Players))
	if err != nil {
		logger.Printf("party.reportMatch: match=%d invalid itemUpdates: %s\n", req.MatchID, err)
	}
	result.CustomUpdates = customUpdates
	applyLobbyMetadata(r, &result)

	history := models.G(r).MatchHistory()
	if history == nil {
		logger.Printf("party.reportMatch: match=%d no match history store\n", req.MatchID)
		i.JSON(&w, reportMatchResponse(2, nil))
		return
	}
	// The client does not echo the queue or the ladder. Recover them from the
	// pending match that was recorded when the pairing was created, so a
	// Death Match/Empire Wars/co-op result is not scored as 1v1 Random Map
	// (D4/D13).
	if pending, ok := history.GetMatch(req.MatchID); ok {
		if pending.QueueType != "" {
			result.QueueType = pending.QueueType
		}
		if pending.LeaderboardID != 0 {
			result.LeaderboardID = pending.LeaderboardID
		}
		if pending.MatchType > 0 {
			result.MatchType = pending.MatchType
			result.QueueID = pending.MatchType
		}
		// A pending match only has a ladder when its queue was rated.
		result.Rated = pending.LeaderboardID > 0
	}
	// A client that desyncs after the result was stored sends a late
	// incomplete report ([3,3]) for the same match. Applying it would overwrite
	// the stored results and the notification would then carry no winning team,
	// which makes the client log "Reporting Desync". Keep the final result that
	// is already stored and accept the report without a notification.
	if isIncompleteReport(result.Results) && history.HasMatch(req.MatchID) {
		if stored, ok := history.GetMatchWithPlayers(req.MatchID); ok && hasFinalResult(stored.Results) {
			logger.Printf(
				"party.reportMatch: match=%d ignored late incomplete report results=%v; stored results=%v kept\n",
				req.MatchID, result.Results, stored.Results,
			)
			replays := replayDescriptorsFor(r, req.MatchID, reportMatchReplayKinds(models.G(r).Title()), false)
			i.JSON(&w, reportMatchResponse(0, replays))
			return
		}
	}
	ratings, rated := history.ApplyResult(result)
	if !history.HasMatch(req.MatchID) {
		logger.Printf("party.reportMatch: match=%d was not persisted\n", req.MatchID)
		i.JSON(&w, reportMatchResponse(2, nil))
		return
	}

	users := models.G(r).Users()
	storedProfiles := history.GetProfiles(result.Players)
	var updates []string
	statGroupIDs := make(map[int32]int32, len(result.Players))
	for _, profile := range result.Players {
		var userStatGroupID, storedStatGroupID, ratingStatGroupID int32
		if user, found := users.GetUserById(profile); found {
			userStatGroupID = user.GetStatGroupID()
		}
		if stored, ok := storedProfiles[profile]; ok && stored != nil {
			storedStatGroupID = stored.StatGroupID
		}
		rating := ratings[profile]
		if rating != nil {
			ratingStatGroupID = rating.StatID
		}
		statGroupIDs[profile] = models.ResolveStatGroupID(userStatGroupID, storedStatGroupID, ratingStatGroupID)
		if rating != nil {
			// Refresh the cached rating so the next profile encode shows the
			// new value without waiting for another database read.
			if user, found := users.GetUserById(profile); found {
				user.SetRating(rating.Rating)
			}
			updates = append(updates, strconv.FormatInt(int64(profile), 10)+"="+strconv.Itoa(int(rating.Rating)))
		}
	}
	logger.Printf(
		"party.reportMatch: stored match=%d profiles=%v results=%v teams=%v races=%v simplayerIDs=%v checkSums=%v lastCallTime=%d rated=%t ratings=[%s]\n",
		req.MatchID,
		result.Players,
		result.Results,
		result.Teams,
		result.Races,
		req.SimPlayerIDs.Data,
		req.CheckSums.Data,
		req.LastCallTime,
		rated,
		strings.Join(updates, " "),
	)
	// Server-validated avatar-stat progression runs only after the match is
	// persisted, only when [Progression] Enabled/AvatarStats is on, and never
	// for a safe profile. The updates are atomic and idempotent per match id,
	// so repeated client reports cannot count the same match twice.
	avatarStatChanges := models.ApplyMatchAvatarStats(models.G(r), result)
	for _, change := range avatarStatChanges {
		session, found := models.G(r).Sessions().GetByUserId(change.ProfileID)
		if !found {
			continue
		}
		for _, stat := range change.Stats {
			row := stat.Encode(change.ProfileID)
			wss.SendOrStoreMessage(session, "AvatarStatsUpdatedMessage", i.A{i.A{row}})
		}
	}
	// The official service answers every completed report with the result
	// notification, rated or not: the post-game screen waits for it and stays on
	// "Retrieving…" until it arrives. An unrated match simply carries the
	// default rating. A single-player incomplete report is not a completed
	// match and is not notified.
	progressionResult := models.ApplyMatchProgression(models.G(r), result, models.ProgressionLedgerKey(result, ""))
	if shouldSendResultNotification(result.Players, result.Results) {
		notification := gameResultNotification(models.G(r).Title(), result, ratings, statGroupIDs, progressionResult)
		for _, profile := range result.Players {
			if session, found := models.G(r).Sessions().GetByUserId(profile); found {
				wss.SendOrStoreMessage(session, "GameResultNotificationMessage", notification)
			}
		}
	}
	replays := replayDescriptorsFor(r, req.MatchID, reportMatchReplayKinds(models.G(r).Title()), false)
	response := reportMatchResponse(0, replays)
	response = applyProgressionToReportMatchResponse(response, progressionResult)
	i.JSON(&w, response)
}

// applyProgressionToReportMatchResponse fills the evidenced AoE4 multiplayer
// progression slots: slot 7 carries the seven-field challenge rows and slot 13
// the two-field progress results. Other titles and disabled categories keep
// the legacy empty slots.
func applyProgressionToReportMatchResponse(response i.A, result models.ProgressionMatchResult) i.A {
	if len(response) < 16 {
		return response
	}
	var challengeRows i.A
	var progressResults i.A
	for _, entries := range result.Challenges {
		for _, entry := range entries {
			challengeRows = append(challengeRows, models.EncodeChallengeProgressEntry(entry))
			definitionID, _ := models.ChallengeProgressDefinitionID(entry)
			progress, _ := entry[models.ChallengeProgressFieldProgress]
			progressResults = append(progressResults, i.A{definitionID, progress})
		}
	}
	if len(challengeRows) > 0 {
		response[7] = challengeRows
	}
	if len(progressResults) > 0 {
		response[13] = progressResults
	}
	return response
}

func gameResultNotification(title string, match models.MatchResult, ratings map[int32]*models.PlayerRating, statGroupIDs map[int32]int32, progressionResults ...models.ProgressionMatchResult) i.A {
	var progression models.ProgressionMatchResult
	if len(progressionResults) > 0 {
		progression = progressionResults[0]
	}
	matchTypeID := match.MatchType
	if matchTypeID <= 0 {
		if queueID, ok := models.QueueIDFromQueueType(match.QueueType); ok {
			matchTypeID = queueID
		}
	}
	results := make(i.A, 0, len(match.Players))
	leaderboardStats := make(i.A, 0, len(match.Players))
	// Slot 4 of every row is the list of teams that won, not the result of the
	// row: the client looks its own team up in it to decide win or loss. Sending
	// a fixed [0] makes every match a victory for team 0, and a client that lost
	// answers with "the server disagreed ... Reporting Desync", which is the
	// dialog the post-game screen shows. The official service leaves it empty
	// when nobody won.
	winningTeams := i.A{}
	for idx, result := range match.Results {
		if result != 1 || idx >= len(match.Teams) {
			continue
		}
		winningTeams = append(winningTeams, match.Teams[idx])
	}
	for idx, profileID := range match.Players {
		teamID := int32(0)
		if idx < len(match.Teams) {
			teamID = match.Teams[idx]
		}
		raceID := int32(0)
		if idx < len(match.Races) {
			raceID = match.Races[idx]
		}
		xpGained := int32(0)
		if idx < len(match.XPGained) {
			xpGained = match.XPGained[idx]
		}
		if awarded, ok := progression.XP[profileID]; ok {
			xpGained = int32(awarded)
		}
		counters := ""
		if idx < len(match.Counters) {
			counters = match.Counters[idx]
		}
		statGroupID := statGroupIDs[profileID]
		results = append(results, i.A{
			profileID,
			matchTypeID,
			raceID,
			teamID,
			winningTeams,
			statGroupID,
			countersPairs(counters),
			0,
			xpGained,
			i.A{},
			nil,
			i.A{},
			i.A{},
			i.A{},
			i.A{},
			i.A{},
			i.A{},
		})

		rating := ratings[profileID]
		if rating == nil {
			rating = &models.PlayerRating{
				ProfileID:     profileID,
				LeaderboardID: match.LeaderboardID,
				Rating:        models.DefaultRating,
				HighestRating: models.DefaultRating,
			}
		}
		leaderboardStats = append(
			leaderboardStats,
			models.EncodeLeaderboardStatForGame(title, statGroupID, rating.Rating, rating),
		)
	}

	return i.A{results, leaderboardStats, i.A{}, match.MatchID, "", i.A{}}
}

// countersPairs turns the counters JSON object the client sent into the
// [[key, value], ...] array the official service sends in the notification.
// The key order of the payload is preserved: encoding/json would sort it.
func countersPairs(raw string) i.A {
	pairs := i.A{}
	if strings.TrimSpace(raw) == "" {
		return pairs
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	token, err := decoder.Token()
	if err != nil {
		return pairs
	}
	if delim, ok := token.(json.Delim); !ok || delim != '{' {
		return pairs
	}
	for decoder.More() {
		keyToken, err := decoder.Token()
		if err != nil {
			return pairs
		}
		key, ok := keyToken.(string)
		if !ok {
			return pairs
		}
		var value any
		if err := decoder.Decode(&value); err != nil {
			return pairs
		}
		pairs = append(pairs, i.A{key, value})
	}
	return pairs
}
