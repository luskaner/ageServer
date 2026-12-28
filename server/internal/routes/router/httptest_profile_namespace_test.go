package router

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/luskaner/ageServer/common/game"
	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/models"
)

// issue #737: the profile namespace (GetId, ProfileInfo.id) is distinct from
// the account namespace (GetProfileId, accountInfo.id) and the stat-group
// namespace (GetStatGroupID). These tests use those four titles where the
// official captures exist and make the three IDs deliberately different.

var profileNamespaceGameIDs = []string{game.AoE2, game.AoE3, game.AoE4, game.AoM}

func assertDistinctUserNamespaces(t *testing.T, user models.User) {
	t.Helper()
	if user.GetId() == user.GetProfileId() ||
		user.GetId() == user.GetStatGroupID() ||
		user.GetProfileId() == user.GetStatGroupID() {
		t.Fatalf("test user namespaces collide: id=%d profile=%d statGroup=%d",
			user.GetId(), user.GetProfileId(), user.GetStatGroupID())
	}
}

func namespaceTestUser(t *testing.T, g models.Game, gameID string, platformUserID uint64, alias string) models.User {
	t.Helper()
	var avatarDefinitions models.AvatarStatDefinitions
	if gameID != game.AoE1 {
		if definitions := g.LeaderboardDefinitions(); definitions != nil {
			avatarDefinitions = definitions.AvatarStatDefinitions()
		}
	}
	user := g.Users().GetOrCreateUser(gameID, g.Items(), avatarDefinitions,
		"127.0.0.1:1234", "00:11:22:33:44:55", false, platformUserID, alias)
	if user == nil {
		t.Fatal("could not create the user")
	}
	assertDistinctUserNamespaces(t, user)
	if user.GetAvatarStats() == nil {
		t.Fatal("the user has no avatar stats store")
	}
	if err := user.GetAvatarStats().WithReadWrite(func(stats *models.AvatarStats) error {
		stats.AddStat(models.NewAvatarStat(7, 42))
		return nil
	}); err != nil {
		t.Fatalf("seed avatar stat: %v", err)
	}
	return user
}

func decodeJSONResponse(t *testing.T, body []byte) i.A {
	t.Helper()
	var response i.A
	if err := json.Unmarshal(body, &response); err != nil {
		t.Fatalf("response is not JSON: %v (%s)", err, body)
	}
	return response
}

// Login must keep accountInfo.id in the account namespace, ProfileInfo[1] in
// the profile namespace and the stats rows in the profile namespace too.
func TestPlatformLoginKeepsNamespacesDistinct(t *testing.T) {
	for _, gameID := range profileNamespaceGameIDs {
		t.Run(gameID, func(t *testing.T) {
			g := newTestGame(t, gameID)
			const platformUserID = uint64(76561198000000100)
			user := namespaceTestUser(t, g, gameID, platformUserID, "profiletest")
			h := gameHandler(gameID)
			body := fmt.Sprintf(
				"accountType=STEAM&platformUserID=%d&alias=profiletest&title=%s&macAddress=00:11:22:33:44:55&clientLibVersion=200",
				platformUserID, gameID)
			rr := doRequest(h, "POST", "/game/login/platformlogin", g, "", body, nil)
			if rr.Code != http.StatusOK {
				t.Fatalf("status %d: %s", rr.Code, rr.Body.String())
			}
			response := decodeJSONResponse(t, rr.Body.Bytes())
			if len(response) < 14 {
				t.Fatalf("login response has %d fields, want at least 14: %s", len(response), rr.Body.String())
			}
			accountInfo, ok := response[4].([]any)
			if !ok || len(accountInfo) == 0 {
				t.Fatalf("accountInfo is %#v", response[4])
			}
			if got := int32(accountInfo[0].(float64)); got != user.GetProfileId() {
				t.Fatalf("accountInfo.id = %d, want the account namespace id %d (profile id is %d)",
					got, user.GetProfileId(), user.GetId())
			}
			profiles, ok := response[5].([]any)
			if !ok || len(profiles) != 1 {
				t.Fatalf("profiles = %#v, want one profile", response[5])
			}
			profile := profiles[0].([]any)
			profileNamespaceID := int32(profile[1].(float64))
			if profileNamespaceID != user.GetId() {
				t.Fatalf("ProfileInfo[1] = %d, want the profile namespace id %d", profileNamespaceID, user.GetId())
			}
			selectProfile, ok := response[10].([]any)
			if !ok || len(selectProfile) < 5 {
				t.Fatalf("selectProfile = %#v", response[10])
			}
			selectProfileInfo := selectProfile[1].([]any)
			if got := int32(selectProfileInfo[1].(float64)); got != profileNamespaceID {
				t.Fatalf("selectProfile ProfileInfo[1] = %d, want %d", got, profileNamespaceID)
			}
			stats, ok := selectProfile[4].([]any)
			if !ok || len(stats) == 0 {
				t.Fatalf("login stats = %#v, want the seeded row", selectProfile[4])
			}
			row := stats[0].([]any)
			if got := int32(row[1].(float64)); got != profileNamespaceID {
				t.Fatalf("login stats row[1] = %d, want the profile namespace id %d (account=%d, statGroup=%d)",
					got, profileNamespaceID, user.GetProfileId(), user.GetStatGroupID())
			}
		})
	}
}

// setAvatarStatValues must encode and address the AvatarStatsUpdatedMessage
// with the same profile namespace id as ProfileInfo[1].
func TestAvatarStatsUpdatedMessageUsesProfileNamespace(t *testing.T) {
	for _, gameID := range profileNamespaceGameIDs {
		t.Run(gameID, func(t *testing.T) {
			g := newTestGame(t, gameID)
			sid := createSession(t, g)
			sess, found := g.Sessions().GetById(sid)
			if !found {
				t.Fatal("session is missing")
			}
			user, found := g.Users().GetUserById(sess.GetUserId())
			if !found {
				t.Fatal("session user is missing")
			}
			assertDistinctUserNamespaces(t, user)
			h := gameHandler(gameID)
			rr := doRequest(h, "POST", "/game/leaderboard/setAvatarStatValues", g, sid,
				"avatarStat_ids=%5B7%5D&values=%5B42%5D&updateTypes=%5B1%5D", nil)
			if rr.Code != http.StatusOK {
				t.Fatalf("status %d: %s", rr.Code, rr.Body.String())
			}
			answer := decodeJSONResponse(t, rr.Body.Bytes())
			if len(answer) != 1 || answer[0] != float64(0) {
				t.Fatalf("answer = %s, want [0]", rr.Body.String())
			}

			_, messages := sess.WaitForMessages(0)
			var frame i.A
			for _, candidate := range messages {
				if len(candidate) < 4 {
					continue
				}
				if action, _ := candidate[1].(string); action == "AvatarStatsUpdatedMessage" {
					frame = candidate
					break
				}
			}
			if frame == nil {
				t.Fatalf("no AvatarStatsUpdatedMessage queued: %#v", messages)
			}
			profileInfo := user.EncodeProfileInfo(200)
			profileNamespaceID := profileInfo[1].(int32)
			if profileNamespaceID != user.GetId() {
				t.Fatalf("ProfileInfo[1] = %d, want %d", profileNamespaceID, user.GetId())
			}
			if recipient := frame[2].(int32); recipient != profileNamespaceID {
				t.Fatalf("AvatarStatsUpdatedMessage recipient = %d, want %d", recipient, profileNamespaceID)
			}
			payload, ok := frame[3].(i.A)
			if !ok || len(payload) != 1 {
				t.Fatalf("AvatarStatsUpdatedMessage payload = %#v", frame[3])
			}
			rows, ok := payload[0].(i.A)
			if !ok || len(rows) == 0 {
				t.Fatalf("AvatarStatsUpdatedMessage rows = %#v", payload[0])
			}
			row := rows[0].(i.A)
			if got := row[1].(int32); got != profileNamespaceID {
				t.Fatalf("AvatarStatsUpdatedMessage row[1] = %d, want %d (account=%d, statGroup=%d)",
					got, profileNamespaceID, user.GetProfileId(), user.GetStatGroupID())
			}
			if got := row[2].(int64); got != 42 {
				t.Fatalf("AvatarStatsUpdatedMessage value = %d, want 42", got)
			}
		})
	}
}

// getPersonalStat already used the profile namespace before this fix; it must
// keep resolving and encoding by that namespace and reject the account and
// stat-group namespaces.
func TestGetPersonalStatUsesProfileNamespace(t *testing.T) {
	for _, gameID := range profileNamespaceGameIDs {
		t.Run(gameID, func(t *testing.T) {
			g := newTestGame(t, gameID)
			sid := createSession(t, g)
			sess, found := g.Sessions().GetById(sid)
			if !found {
				t.Fatal("session is missing")
			}
			user, found := g.Users().GetUserById(sess.GetUserId())
			if !found {
				t.Fatal("session user is missing")
			}
			assertDistinctUserNamespaces(t, user)
			if user.GetAvatarStats() == nil {
				t.Fatal("the user has no avatar stats store")
			}
			if err := user.GetAvatarStats().WithReadWrite(func(stats *models.AvatarStats) error {
				stats.AddStat(models.NewAvatarStat(7, 42))
				return nil
			}); err != nil {
				t.Fatalf("seed avatar stat: %v", err)
			}
			h := gameHandler(gameID)

			rr := doRequest(h, "GET",
				fmt.Sprintf("/game/Leaderboard/getPersonalStat?profileids=[%d]", user.GetId()),
				g, sid, "", nil)
			if rr.Code != http.StatusOK {
				t.Fatalf("status %d: %s", rr.Code, rr.Body.String())
			}
			response := decodeJSONResponse(t, rr.Body.Bytes())
			if len(response) != 5 {
				t.Fatalf("response has %d blocks, want 5: %s", len(response), rr.Body.String())
			}
			profiles, ok := response[2].([]any)
			if !ok || len(profiles) != 1 {
				t.Fatalf("profileInfos = %#v, want one row", response[2])
			}
			profileInfo := profiles[0].([]any)
			if got := int32(profileInfo[1].(float64)); got != user.GetId() {
				t.Fatalf("ProfileInfo[1] = %d, want %d", got, user.GetId())
			}
			personalStats, ok := response[4].([]any)
			if !ok || len(personalStats) == 0 {
				t.Fatalf("personalStats = %#v, want the seeded row", response[4])
			}
			row := personalStats[0].([]any)
			if got := int32(row[1].(float64)); got != user.GetId() {
				t.Fatalf("personalStats row[1] = %d, want %d (account=%d, statGroup=%d)",
					got, user.GetId(), user.GetProfileId(), user.GetStatGroupID())
			}

			for _, tc := range []struct {
				name string
				id   int32
			}{
				{"account namespace is rejected", user.GetProfileId()},
				{"stat group namespace is rejected", user.GetStatGroupID()},
			} {
				t.Run(tc.name, func(t *testing.T) {
					rr := doRequest(h, "GET",
						fmt.Sprintf("/game/Leaderboard/getPersonalStat?profileids=[%d]", tc.id),
						g, sid, "", nil)
					if rr.Code != http.StatusOK {
						t.Fatalf("status %d: %s", rr.Code, rr.Body.String())
					}
					response := decodeJSONResponse(t, rr.Body.Bytes())
					if profiles, ok := response[2].([]any); !ok || len(profiles) != 0 {
						t.Fatalf("profileInfos = %#v, want none for profileids=%d", response[2], tc.id)
					}
					if stats, ok := response[4].([]any); !ok || len(stats) != 0 {
						t.Fatalf("personalStats = %#v, want none for profileids=%d", response[4], tc.id)
					}
				})
			}
		})
	}
}
