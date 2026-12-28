package router

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/luskaner/ageServer/common/game"
	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/models"
)

const avatarStatLeaderboardLib162 = 162

func createAvatarStatLeaderboardUser(t *testing.T, g models.Game, platformUserID uint64, alias string, stats map[int32]int64) models.User {
	t.Helper()
	var avatarDefinitions models.AvatarStatDefinitions
	if definitions := g.LeaderboardDefinitions(); definitions != nil {
		avatarDefinitions = definitions.AvatarStatDefinitions()
	}
	user := g.Users().GetOrCreateUser(game.AoE3, g.Items(), avatarDefinitions,
		"127.0.0.1:1234", "00:11:22:33:44:55", false, platformUserID, alias)
	if user == nil {
		t.Fatal("could not create the user")
	}
	assertDistinctUserNamespaces(t, user)
	if user.GetAvatarStats() == nil {
		t.Fatal("the user has no avatar stats store")
	}
	if err := user.GetAvatarStats().WithReadWrite(func(data *models.AvatarStats) error {
		for id, value := range stats {
			if _, found := data.GetStat(id); found {
				continue
			}
			data.AddStat(models.NewAvatarStat(id, value))
		}
		return nil
	}); err != nil {
		t.Fatalf("seed avatar stats: %v", err)
	}
	return user
}

func avatarStatLeaderboardRequest(t *testing.T, g models.Game, sessionID string, statID int32) (int, i.A, string) {
	t.Helper()
	h := gameHandler(game.AoE3)
	path := fmt.Sprintf(
		"/game/Leaderboard/getAvatarStatLeaderBoard?avatarStat_id=%d&start=1&count=1&lastCallTime=0",
		statID,
	)
	rr := doRequest(h, http.MethodGet, path, g, sessionID, "", nil)
	return rr.Code, decodeJSONResponse(t, rr.Body.Bytes()), rr.Body.String()
}

func TestGetAvatarStatLeaderBoardLib162(t *testing.T) {
	g := newTestGame(t, game.AoE3)
	requester := createAvatarStatLeaderboardUser(t, g, 76561198000000161, "alpha", map[int32]int64{7: 10, 9: 5})
	top := createAvatarStatLeaderboardUser(t, g, 76561198000000162, "beta", map[int32]int64{7: 50})
	sessionID := g.Sessions().Create(requester.GetId(), avatarStatLeaderboardLib162)

	status, response, body := avatarStatLeaderboardRequest(t, g, sessionID, 7)
	if status != http.StatusOK {
		t.Fatalf("status %d: %s", status, body)
	}
	if len(response) != 3 || response[0] != float64(0) {
		t.Fatalf("response = %s, want three blocks with result 0", body)
	}
	entries, ok := response[1].([]any)
	if !ok || len(entries) != 1 {
		t.Fatalf("entries = %#v, want one row: %s", response[1], body)
	}
	profileInfos, ok := response[2].([]any)
	if !ok || len(profileInfos) != 1 {
		t.Fatalf("profileInfos = %#v, want one row: %s", response[2], body)
	}
	entry, ok := entries[0].([]any)
	if !ok || len(entry) != 7 {
		t.Fatalf("entry = %#v, want seven fields: %s", entries[0], body)
	}
	for _, idx := range []int{0, 1, 2, 4, 5, 6} {
		if _, isNumber := entry[idx].(float64); !isNumber {
			t.Errorf("entry[%d] = %#v, want integer JSON number", idx, entry[idx])
		}
	}
	if _, isString := entry[3].(string); !isString {
		t.Errorf("entry[3] = %#v, want string", entry[3])
	}
	if got := int32(entry[0].(float64)); got != 7 {
		t.Errorf("entry[0] = %d, want requested avatarStat_id 7", got)
	}
	profileInfo, ok := profileInfos[0].([]any)
	if !ok || len(profileInfo) != 14 {
		t.Fatalf("ProfileInfo = %#v, want 14 fields for lib162: %s", profileInfos[0], body)
	}
	if got := int32(entry[1].(float64)); got != int32(profileInfo[1].(float64)) {
		t.Errorf("entry[1] = %d, want ProfileInfo[1] = %v", got, profileInfo[1])
	}
	if got := int32(entry[1].(float64)); got != top.GetId() {
		t.Errorf("entry[1] = %d, want top profile %d (ranked by LAN value)", got, top.GetId())
	}
	if got := int32(profileInfo[1].(float64)); got != top.GetId() {
		t.Errorf("ProfileInfo[1] = %d, want %d (not account %d or statGroup %d)",
			got, top.GetId(), top.GetProfileId(), top.GetStatGroupID())
	}

	// A second avatar-stat id must select its own row and keep the same
	// entry[0]/request and entry[1]/ProfileInfo[1] relations.
	status, response, body = avatarStatLeaderboardRequest(t, g, sessionID, 9)
	if status != http.StatusOK {
		t.Fatalf("status %d: %s", status, body)
	}
	entries, _ = response[1].([]any)
	profileInfos, _ = response[2].([]any)
	if len(entries) != 1 || len(profileInfos) != 1 {
		t.Fatalf("stat 9 response = %s, want one entry and one profile", body)
	}
	entry = entries[0].([]any)
	profileInfo = profileInfos[0].([]any)
	if got := int32(entry[0].(float64)); got != 9 {
		t.Errorf("entry[0] = %d, want requested avatarStat_id 9", got)
	}
	if got, want := int32(entry[1].(float64)), int32(profileInfo[1].(float64)); got != want || got != requester.GetId() {
		t.Errorf("entry[1] = %d, ProfileInfo[1] = %d, want requester %d", got, want, requester.GetId())
	}
	if len(profileInfo) != 14 {
		t.Errorf("ProfileInfo has %d fields, want 14 for lib162", len(profileInfo))
	}

	// A stat with no stored row keeps both arrays empty and carries no
	// residual ProfileInfo.
	status, response, body = avatarStatLeaderboardRequest(t, g, sessionID, 12345)
	if status != http.StatusOK {
		t.Fatalf("status %d: %s", status, body)
	}
	if len(response) != 3 || response[0] != float64(0) {
		t.Fatalf("empty response = %s, want [0,[],[]]", body)
	}
	entries, entriesOK := response[1].([]any)
	profileInfos, profilesOK := response[2].([]any)
	if !entriesOK || !profilesOK || len(entries) != 0 || len(profileInfos) != 0 {
		t.Fatalf("empty response = %s, want both blocks empty", body)
	}
	if strings.Contains(body, "null") {
		t.Fatalf("empty response contains null: %s", body)
	}
}

func TestGetAvatarStatLeaderBoardLib194Pending(t *testing.T) {
	g := newTestGame(t, game.AoE3)
	requester := createAvatarStatLeaderboardUser(t, g, 76561198000000164, "lib194", map[int32]int64{7: 42})
	sessionID := g.Sessions().Create(requester.GetId(), 194)

	status, response, body := avatarStatLeaderboardRequest(t, g, sessionID, 7)
	if status != http.StatusOK {
		t.Fatalf("status %d: %s", status, body)
	}
	if len(response) != 3 || response[0] != float64(0) {
		t.Fatalf("response = %s, want [0,[],[]] while lib194 layout is pending", body)
	}
	entries, entriesOK := response[1].([]any)
	profileInfos, profilesOK := response[2].([]any)
	if !entriesOK || !profilesOK || len(entries) != 0 || len(profileInfos) != 0 {
		t.Fatalf("response = %s, want both blocks empty while lib194 layout is pending", body)
	}
}

func TestGetAvatarStatLeaderBoardEmpty(t *testing.T) {
	g := newTestGame(t, game.AoE3)
	requester := createAvatarStatLeaderboardUser(t, g, 76561198000000163, "empty", nil)
	sessionID := g.Sessions().Create(requester.GetId(), avatarStatLeaderboardLib162)

	status, response, body := avatarStatLeaderboardRequest(t, g, sessionID, 7)
	if status != http.StatusOK {
		t.Fatalf("status %d: %s", status, body)
	}
	if len(response) != 3 || response[0] != float64(0) {
		t.Fatalf("response = %s, want [0,[],[]]", body)
	}
	entries, entriesOK := response[1].([]any)
	profileInfos, profilesOK := response[2].([]any)
	if !entriesOK || !profilesOK || len(entries) != 0 || len(profileInfos) != 0 {
		t.Fatalf("response = %s, want both blocks empty", body)
	}
}
