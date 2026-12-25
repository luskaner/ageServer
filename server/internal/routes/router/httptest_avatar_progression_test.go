package router

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/luskaner/ageServer/common/game"
	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/models"
)

func useAvatarProgression(t *testing.T, progression i.Progression) {
	t.Helper()
	old := i.ProgressionConfigRuntime
	t.Cleanup(func() { i.ProgressionConfigRuntime = old })
	i.ProgressionConfigRuntime = progression
}

func leaderboardDefinitionsWithStats(rows ...i.A) func(*fakeResources) {
	return func(f *fakeResources) {
		leaderboards := make(i.A, 9)
		for index := range leaderboards {
			leaderboards[index] = i.A{}
		}
		avatarStats := make(i.A, len(rows))
		for index, row := range rows {
			avatarStats[index] = row
		}
		leaderboards[8] = avatarStats
		f.arrayFiles["leaderboards.json"] = leaderboards
	}
}

// newAvatarTestUser creates a user whose persisted data directory is unique to
// this test and removed afterwards, so router tests never read stats left by a
// previous run in the package's resources/userData tree.
func newAvatarTestUser(t *testing.T, g models.Game, platformUserID uint64) (string, models.User) {
	t.Helper()
	gameID := g.Title()
	var definitions models.AvatarStatDefinitions
	if leaderboards := g.LeaderboardDefinitions(); leaderboards != nil {
		definitions = leaderboards.AvatarStatDefinitions()
	}
	dir := models.UserDataDir(gameID, true, strconv.FormatUint(platformUserID, 10))
	_ = os.RemoveAll(dir)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	user := g.Users().GetOrCreateUser(gameID, g.Items(), definitions, "127.0.0.1:1234", "00:11:22:33:44:55", false, platformUserID, "testuser")
	if user == nil {
		t.Fatal("failed to create test user")
	}
	return g.Sessions().Create(user.GetId(), 200), user
}

func getAvatarStat(t *testing.T, user models.User, id int32) (int64, bool) {
	t.Helper()
	var value int64
	var ok bool
	if err := user.GetAvatarStats().WithReadOnly(func(stats *models.AvatarStats) error {
		var stat models.AvatarStat
		stat, ok = stats.GetStat(id)
		value = stat.Value
		return nil
	}); err != nil {
		t.Fatalf("read avatar stats: %v", err)
	}
	return value, ok
}

func avatarStatsSnapshot(t *testing.T, user models.User) string {
	t.Helper()
	var snapshot []byte
	if err := user.GetAvatarStats().WithReadOnly(func(stats *models.AvatarStats) error {
		var err error
		snapshot, err = json.Marshal(stats.Encode(user.GetId()))
		return err
	}); err != nil {
		t.Fatalf("snapshot avatar stats: %v", err)
	}
	return string(snapshot)
}

func encodeCountersZip(t *testing.T, counters []string) string {
	t.Helper()
	payload, err := json.Marshal(counters)
	if err != nil {
		t.Fatal(err)
	}
	var compressed bytes.Buffer
	writer := gzip.NewWriter(&compressed)
	if _, err = writer.Write(payload); err != nil {
		t.Fatal(err)
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(base64.StdEncoding.EncodeToString(compressed.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}

func avatarRowsFromMessages(t *testing.T, messages []i.A) []i.A {
	t.Helper()
	var rows []i.A
	for _, raw := range messages {
		wire, err := json.Marshal(raw)
		if err != nil {
			t.Fatalf("marshal queued message: %v", err)
		}
		var envelope []any
		if err := json.Unmarshal(wire, &envelope); err != nil {
			t.Fatalf("decode queued message: %v", err)
		}
		if len(envelope) < 2 {
			continue
		}
		action, _ := envelope[1].(string)
		if action != "AvatarStatsUpdatedMessage" {
			continue
		}
		if len(envelope) != 4 {
			t.Fatalf("avatar push envelope has %d fields, want 4: %s", len(envelope), wire)
		}
		field3, ok := envelope[3].([]any)
		if !ok || len(field3) != 1 {
			t.Fatalf("avatar push payload = %#v", envelope[3])
		}
		encodedStats, ok := field3[0].([]any)
		if !ok || len(encodedStats) != 1 {
			t.Fatalf("avatar push stats = %#v, want one row", field3[0])
		}
		row, ok := encodedStats[0].([]any)
		if !ok || len(row) != 5 {
			t.Fatalf("avatar push row = %#v, want five fields", encodedStats[0])
		}
		if int32(envelope[2].(float64)) != int32(row[1].(float64)) {
			t.Fatalf("recipient %v != row profile %v", envelope[2], row[1])
		}
		rows = append(rows, i.A{row[0], row[1], row[2], row[3], row[4]})
	}
	return rows
}

func TestSetAvatarStatValuesLegacyOnePushPerStatAndProfileNamespace(t *testing.T) {
	g := newTestGame(t, game.AoE2)
	useSafeMode(t, i.SafeFalse)
	useAvatarProgression(t, i.Progression{Enabled: false, AvatarStats: true})
	sid, user := newAvatarTestUser(t, g, 76561198000990101)
	h := gameHandler(game.AoE2)

	body := "avatarStat_ids=%5B1%2C2%5D&values=%5B10%2C20%5D&updateTypes=%5B0%2C2%5D"
	rr := doRequest(h, "POST", "/game/leaderboard/setAvatarStatValues", g, sid, body, nil)
	if rr.Code != 200 {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
	var response []any
	if err := json.Unmarshal(rr.Body.Bytes(), &response); err != nil || len(response) != 1 || response[0].(float64) != 0 {
		t.Fatalf("response=%s", rr.Body.String())
	}
	if got, ok := getAvatarStat(t, user, 1); !ok || got != 10 {
		t.Fatalf("stat 1 = %d (ok=%v), want 10", got, ok)
	}
	if got, ok := getAvatarStat(t, user, 2); !ok || got != 20 {
		t.Fatalf("stat 2 = %d (ok=%v), want 20", got, ok)
	}
	sess, _ := g.Sessions().GetById(sid)
	_, messages := sess.WaitForMessages(0)
	rows := avatarRowsFromMessages(t, messages)
	if len(rows) != 2 {
		t.Fatalf("avatar pushes = %d, want one push per stat (2): %#v", len(rows), rows)
	}
	seen := map[int32]bool{}
	for _, row := range rows {
		statID := int32(row[0].(float64))
		profileID := int32(row[1].(float64))
		if profileID != user.GetId() || profileID == user.GetProfileId() {
			t.Errorf("push row profile id = %d, want GetId=%d (not GetProfileId=%d)", profileID, user.GetId(), user.GetProfileId())
		}
		if row[3] != "" {
			t.Errorf("push metadata = %#v, want empty string", row[3])
		}
		seen[statID] = true
	}
	if !seen[1] || !seen[2] {
		t.Fatalf("pushed stat ids = %v, want 1 and 2", seen)
	}
}

func TestSetAvatarStatValuesProgressiveIgnoresClientWrites(t *testing.T) {
	for index, tc := range []struct {
		name        string
		progression i.Progression
	}{
		{"progressive AvatarStats on", i.Progression{Enabled: true, AvatarStats: true}},
		{"progressive AvatarStats off", i.Progression{Enabled: true, AvatarStats: false}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			useSafeMode(t, i.SafeFalse)
			useAvatarProgression(t, tc.progression)
			g := newTestGame(t, game.AoE2)
			sid, user := newAvatarTestUser(t, g, uint64(76561198000990201+index))
			h := gameHandler(game.AoE2)

			body := "avatarStat_ids=%5B1%2C2%5D&values=%5B99%2C88%5D&updateTypes=%5B0%2C2%5D"
			rr := doRequest(h, "POST", "/game/leaderboard/setAvatarStatValues", g, sid, body, nil)
			if rr.Code != 200 || strings.TrimSpace(rr.Body.String()) != "[0]" {
				t.Fatalf("status=%d body=%q, want [0]", rr.Code, rr.Body.String())
			}
			if _, ok := getAvatarStat(t, user, 1); ok {
				t.Fatal("progressive mode persisted a client stat write")
			}
			if _, ok := getAvatarStat(t, user, 2); ok {
				t.Fatal("progressive mode persisted a client stat write")
			}
		})
	}
}

func TestReportMatchAvatarStatsDisabledStoresMatchWithoutMutation(t *testing.T) {
	for index, tc := range []struct {
		name        string
		progression i.Progression
	}{
		{"progressive AvatarStats off", i.Progression{Enabled: true, AvatarStats: false}},
		{"legacy master off", i.Progression{Enabled: false, AvatarStats: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newTestGameWithResourceSetup(t, game.AoE2, leaderboardDefinitionsWithStats(
				i.A{1, "STAT_TOTAL_GAMES"},
				i.A{2, "STAT_NUM_WINS"},
			))
			useSafeMode(t, i.SafeFalse)
			useAvatarProgression(t, tc.progression)
			sid, user := newAvatarTestUser(t, g, uint64(76561198000990301+index))
			h := gameHandler(game.AoE2)
			before := avatarStatsSnapshot(t, user)
			matchID := int64(7790001 + index)

			form := url.Values{
				"match_id":    {jsonInt(matchID)},
				"profile_ids": {jsonArray(int64(user.GetId()))},
				"results":     {"[1]"},
				"teamIDs":     {"[0]"},
				"race_ids":    {"[0]"},
				"xpGained":    {"[10]"},
			}
			rr := doRequest(h, "POST", "/game/party/reportMatch", g, sid, form.Encode(), nil)
			if rr.Code != 200 {
				t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
			}
			if !g.MatchHistory().HasMatch(matchID) {
				t.Fatal("match was not stored while AvatarStats was disabled")
			}
			if after := avatarStatsSnapshot(t, user); after != before {
				t.Fatalf("disabled AvatarStats mutated stats: before=%s after=%s", before, after)
			}
			sess, _ := g.Sessions().GetById(sid)
			_, messages := sess.WaitForMessages(0)
			if rows := avatarRowsFromMessages(t, messages); len(rows) != 0 {
				t.Fatalf("disabled AvatarStats pushed %v", rows)
			}
		})
	}
}

func TestReportMatchAvatarStatsProgressionAppliesAndIsIdempotent(t *testing.T) {
	g := newTestGameWithResourceSetup(t, game.AoE2, leaderboardDefinitionsWithStats(
		i.A{1, "STAT_TOTAL_GAMES"},
		i.A{2, "STAT_GAMES_PLAYED_ONLINE"},
		i.A{3, "STAT_NUM_WINS"},
		i.A{4, "STAT_CAREER_UNITS_KILLED"},
		i.A{5, "STAT_HIGHEST_SCORE_TOTAL"},
	))
	useSafeMode(t, i.SafeFalse)
	useAvatarProgression(t, i.Progression{Enabled: true, AvatarStats: true})
	sid, user := newAvatarTestUser(t, g, 76561198000990401)
	h := gameHandler(game.AoE2)

	report := func(score int64) {
		t.Helper()
		form := url.Values{
			"match_id":    {"7790002"},
			"profile_ids": {jsonArray(int64(user.GetId()))},
			"results":     {"[1]"},
			"teamIDs":     {"[0]"},
			"race_ids":    {"[0]"},
			"xpGained":    {"[10]"},
			"countersZip": {encodeCountersZip(t, []string{`{"unitsKilled":4,"score":` + jsonInt(score) + `}`})},
		}
		rr := doRequest(h, "POST", "/game/party/reportMatch", g, sid, form.Encode(), nil)
		if rr.Code != 200 {
			t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
		}
	}
	report(100)
	expected := map[int32]int64{1: 1, 2: 1, 3: 1, 4: 4, 5: 100}
	for id, want := range expected {
		if got, ok := getAvatarStat(t, user, id); !ok || got != want {
			t.Errorf("stat %d = %d (ok=%v), want %d", id, got, ok, want)
		}
	}
	sess, _ := g.Sessions().GetById(sid)
	_, messages := sess.WaitForMessages(0)
	rows := avatarRowsFromMessages(t, messages)
	if len(rows) != len(expected) {
		t.Fatalf("avatar pushes = %d, want %d (one per stat): %#v", len(rows), len(expected), rows)
	}
	for _, row := range rows {
		if int32(row[1].(float64)) != user.GetId() {
			t.Errorf("push row profile = %v, want %d", row[1], user.GetId())
		}
		if row[3] != "" {
			t.Errorf("push metadata = %#v, want empty string", row[3])
		}
	}

	// Repeating the same match id must not increment anything again, even if
	// the repeated report carries a higher score.
	report(999)
	for id, want := range expected {
		if got, _ := getAvatarStat(t, user, id); got != want {
			t.Errorf("stat %d after repeated report = %d, want %d", id, got, want)
		}
	}
	_, messages = sess.WaitForMessages(0)
	if rows = avatarRowsFromMessages(t, messages); len(rows) != 0 {
		t.Fatalf("repeated report pushed avatar stats: %v", rows)
	}
}

func TestReportMatchAvatarStatsRespectsSafe(t *testing.T) {
	g := newTestGameWithResourceSetup(t, game.AoE2, leaderboardDefinitionsWithStats(
		i.A{1, "STAT_TOTAL_GAMES"},
		i.A{2, "STAT_NUM_WINS"},
	))
	useSafeMode(t, i.SafeTrue)
	useAvatarProgression(t, i.Progression{Enabled: true, AvatarStats: true})
	sid, user := newAvatarTestUser(t, g, 76561198000990501)
	h := gameHandler(game.AoE2)
	form := url.Values{
		"match_id":    {"7790003"},
		"profile_ids": {jsonArray(int64(user.GetId()))},
		"results":     {"[1]"},
		"teamIDs":     {"[0]"},
		"race_ids":    {"[0]"},
		"xpGained":    {"[10]"},
	}
	rr := doRequest(h, "POST", "/game/party/reportMatch", g, sid, form.Encode(), nil)
	if rr.Code != 200 {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
	if !g.MatchHistory().HasMatch(7790003) {
		t.Fatal("match was not stored in safe mode")
	}
	if _, ok := getAvatarStat(t, user, 1); ok {
		t.Fatal("safe session received match-derived avatar progression")
	}
	sess, _ := g.Sessions().GetById(sid)
	_, messages := sess.WaitForMessages(0)
	if rows := avatarRowsFromMessages(t, messages); len(rows) != 0 {
		t.Fatalf("safe session received avatar pushes: %v", rows)
	}
}

func TestApplyOfflineUpdatesRemainsEvidenceGatedNoOp(t *testing.T) {
	g := newTestGameWithResourceSetup(t, game.AoE2, leaderboardDefinitionsWithStats(
		i.A{1, "STAT_TOTAL_GAMES"},
		i.A{2, "STAT_NUM_WINS"},
	))
	useSafeMode(t, i.SafeFalse)
	useAvatarProgression(t, i.Progression{Enabled: true, AvatarStats: true})
	sid, user := newAvatarTestUser(t, g, 76561198000990601)
	h := gameHandler(game.AoE2)
	before := avatarStatsSnapshot(t, user)

	body := "avatarStat_ids=%5B1%2C2%5D&values=%5B10%2C20%5D&updateTypes=%5B0%2C2%5D&achievementsGranted=%5B%5D"
	rr := doRequest(h, "POST", "/game/leaderboard/applyOfflineUpdates", g, sid, body, nil)
	if rr.Code != 200 {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
	var response []any
	if err := json.Unmarshal(rr.Body.Bytes(), &response); err != nil {
		t.Fatalf("response is not JSON: %v", err)
	}
	if len(response) != 3 || response[0].(float64) != 0 {
		t.Fatalf("response=%s, want [0, [], []]", rr.Body.String())
	}
	if errs := response[1].([]any); len(errs) != 0 {
		t.Fatalf("updates=%v, want empty", response[1])
	}
	if errs := response[2].([]any); len(errs) != 0 {
		t.Fatalf("extra=%v, want empty", response[2])
	}
	if after := avatarStatsSnapshot(t, user); after != before {
		t.Fatalf("applyOfflineUpdates mutated stats: before=%s after=%s", before, after)
	}
}

func TestAvatarStatsDisabledDoesNotGateCustomizationMetadata(t *testing.T) {
	g := newTestGame(t, game.AoE2)
	useSafeMode(t, i.SafeFalse)
	useAvatarProgression(t, i.Progression{Enabled: true, AvatarStats: false})
	sid, user := newAvatarTestUser(t, g, 76561198000990701)
	h := gameHandler(game.AoE2)
	rr := doRequest(h, "POST", "/game/account/setAvatarMetadata", g, sid, "metadata=custom", nil)
	if rr.Code != 200 {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
	var metadata string
	if err := user.GetAvatarMetadata().WithReadOnly(func(value *string) error {
		metadata = *value
		return nil
	}); err != nil {
		t.Fatalf("read avatar metadata: %v", err)
	}
	if metadata != "custom" {
		t.Fatalf("avatar metadata = %q, want custom", metadata)
	}
}

func jsonArray(values ...int64) string {
	encoded, _ := json.Marshal(values)
	return string(encoded)
}

func jsonInt(value int64) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}
