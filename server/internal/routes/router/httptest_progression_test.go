package router

import (
	"encoding/json"
	"net/url"
	"testing"
	"time"

	"github.com/luskaner/ageServer/common/game"
	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/models"
)

func uniquePlatformUserID() uint64 {
	return uint64(76561198000000000 + time.Now().UnixNano()%1000000000)
}

func TestProgressionAchievementsStartEmptyAndGrantFromTrustedMatch(t *testing.T) {
	useSafeMode(t, i.SafeFalse)
	useAvatarProgression(t, i.Progression{Enabled: true, Achievements: true})
	g := newTestGameWithResourceSetup(t, game.AoE2, func(f *fakeResources) {
		f.arrayFiles["achievements.json"] = i.A{0, i.A{
			i.A{2, "AZTEC_VICTORY", nil, nil, "", 1789983650, 0, -1},
		}, "fake"}
	})
	sid, user := newAvatarTestUser(t, g, uniquePlatformUserID())
	h := gameHandler(game.AoE2)

	rr := doRequest(h, "GET", "/game/Achievement/getAchievements", g, sid, "", nil)
	if rr.Code != 200 {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
	var response []any
	if err := json.Unmarshal(rr.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode achievements: %v", err)
	}
	rows := response[1].([]any)[0].([]any)[1].([]any)
	if len(rows) != 0 {
		t.Fatalf("progressive new profile achievements = %v, want empty", rows)
	}

	// Achievement 2 is AZTEC_VICTORY in the AoE2 catalogue. Without a match it
	// must not be grantable.
	rr = doRequest(h, "POST", "/game/achievement/grantAchievement", g, sid, "achievementID=2", nil)
	var grant []any
	if err := json.Unmarshal(rr.Body.Bytes(), &grant); err != nil || len(grant) < 1 || grant[0].(float64) != 2 {
		t.Fatalf("ineligible grant = %s", rr.Body.String())
	}

	form := url.Values{
		"match_id":    {"7791001"},
		"profile_ids": {jsonArray(int64(user.GetId()))},
		"results":     {"[1]"},
		"teamIDs":     {"[0]"},
		"race_ids":    {"[0]"},
		"xpGained":    {"[0]"},
	}
	rr = doRequest(h, "POST", "/game/party/reportMatch", g, sid, form.Encode(), nil)
	if rr.Code != 200 {
		t.Fatalf("reportMatch status=%d body=%s", rr.Code, rr.Body.String())
	}
	rr = doRequest(h, "POST", "/game/achievement/grantAchievement", g, sid, "achievementID=2", nil)
	if err := json.Unmarshal(rr.Body.Bytes(), &grant); err != nil || len(grant) < 2 || grant[0].(float64) != 0 {
		t.Fatalf("eligible grant = %s", rr.Body.String())
	}
	firstTimestamp := grant[1].(float64)
	rr = doRequest(h, "POST", "/game/achievement/grantAchievement", g, sid, "achievementID=2", nil)
	if err := json.Unmarshal(rr.Body.Bytes(), &grant); err != nil || len(grant) < 2 || grant[0].(float64) != 0 || grant[1].(float64) != firstTimestamp {
		t.Fatalf("duplicate grant = %s, want same timestamp %v", rr.Body.String(), firstTimestamp)
	}
}

func TestProgressionXPIsServerAuthoritativeAndIdempotent(t *testing.T) {
	useSafeMode(t, i.SafeFalse)
	useAvatarProgression(t, i.Progression{Enabled: true, XP: true})
	g := newTestGame(t, game.AoE2)
	sid, user := newAvatarTestUser(t, g, uniquePlatformUserID())
	h := gameHandler(game.AoE2)

	report := func(matchID string, xp int) {
		t.Helper()
		form := url.Values{
			"match_id":    {matchID},
			"profile_ids": {jsonArray(int64(user.GetId()))},
			"results":     {"[1]"},
			"teamIDs":     {"[0]"},
			"race_ids":    {"[0]"},
			"xpGained":    {jsonArray(int64(xp))},
		}
		rr := doRequest(h, "POST", "/game/party/reportMatch", g, sid, form.Encode(), nil)
		if rr.Code != 200 {
			t.Fatalf("reportMatch status=%d body=%s", rr.Code, rr.Body.String())
		}
	}
	report("7791002", 999999)
	firstXP := user.GetProfileExperience()
	if firstXP == 0 || firstXP >= 999999 {
		t.Fatalf("profile XP = %d, want server-derived value below the client value", firstXP)
	}
	if user.GetProfileLevel() < 2 {
		t.Fatalf("profile level = %d, want at least 2", user.GetProfileLevel())
	}
	report("7791002", 999999)
	if got := user.GetProfileExperience(); got != firstXP {
		t.Fatalf("repeated report XP = %d, want %d", got, firstXP)
	}

	// Disabling XP must not grant anything, while the match is still stored.
	useAvatarProgression(t, i.Progression{Enabled: true, XP: false})
	report("7791003", 500)
	if got := user.GetProfileExperience(); got != firstXP {
		t.Fatalf("disabled XP changed profile XP to %d, want %d", got, firstXP)
	}
}

func TestProgressionItemsArePerUserAndExposedInBothProjections(t *testing.T) {
	useSafeMode(t, i.SafeFalse)
	useAvatarProgression(t, i.Progression{Enabled: true, Items: true})
	g := newTestGame(t, game.AoE2)
	g.Items().Initialize([]byte(`{"itemCategories":[{"categoryID":1,"name":"Special","categoryGroup":"SystemItemCategory"}],"itemDefinitions":[{"id":10,"name":"item","imageData":"","metaData":"","available":1,"version":1,"level":1,"categoryIDs":[1]}]}`), i.A{})
	sid, user := newAvatarTestUser(t, g, uniquePlatformUserID())
	h := gameHandler(game.AoE2)

	// Progressive new profiles start with an empty inventory.
	rr := doRequest(h, "GET", "/game/item/getInventoryByProfileIDs?profileIDs="+url.QueryEscape(jsonArray(int64(user.GetId()))), g, sid, "", nil)
	if rr.Code != 200 {
		t.Fatalf("inventory status=%d body=%s", rr.Code, rr.Body.String())
	}
	var inventory []any
	if err := json.Unmarshal(rr.Body.Bytes(), &inventory); err != nil {
		t.Fatalf("decode inventory: %v", err)
	}
	rows := inventory[1].([]any)
	if len(rows) != 1 || len(rows[0].([]any)[1].([]any)) != 0 {
		t.Fatalf("progressive new inventory = %v, want one empty row", rows)
	}

	var definitionID int32
	for definition := range g.Items().IterDefinitions() {
		definitionID = definition.GetId()
		break
	}
	if definitionID == 0 {
		t.Fatal("test game has no item definitions")
	}
	applied, err := models.ApplyProgressionRewardTransaction(g, user, []i.ProgressionCategory{i.ProgressionItems}, []models.ProgressionRewardItem{{DefinitionID: definitionID, Amount: 1}}, nil)
	if err != nil || !applied {
		t.Fatalf("reward transaction applied=%v err=%v", applied, err)
	}
	rr = doRequest(h, "GET", "/game/item/getInventoryByProfileIDs?profileIDs="+url.QueryEscape(jsonArray(int64(user.GetId()))), g, sid, "", nil)
	if err := json.Unmarshal(rr.Body.Bytes(), &inventory); err != nil {
		t.Fatalf("decode inventory: %v", err)
	}
	rows = inventory[1].([]any)
	if len(rows) != 1 || len(rows[0].([]any)[1].([]any)) != 1 {
		t.Fatalf("inventory after reward = %v, want one item", rows)
	}

	// The public /community projection must expose the same persistent state.
	community := communityHandler()
	rr = doRequest(community, "GET", "/community/item/getInventoryByProfileIDs?profileids="+url.QueryEscape(jsonArray(int64(user.GetId()))), g, "", "", nil)
	if rr.Code != 200 {
		t.Fatalf("community inventory status=%d body=%s", rr.Code, rr.Body.String())
	}
	var communityResponse struct {
		ItemInstancesByProfileID []map[string][]any `json:"itemInstancesByProfileID"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &communityResponse); err != nil {
		t.Fatalf("decode community inventory: %v", err)
	}
	if len(communityResponse.ItemInstancesByProfileID) != 1 {
		t.Fatalf("community rows = %d, want 1", len(communityResponse.ItemInstancesByProfileID))
	}
	for _, instances := range communityResponse.ItemInstancesByProfileID[0] {
		if len(instances) != 1 {
			t.Fatalf("community inventory instances = %d, want 1", len(instances))
		}
	}
}
