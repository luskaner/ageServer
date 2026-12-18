package router

import (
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

type fakeOfficialUpstream struct {
	responses map[string]i.A
	handler   func(path string, query url.Values) (i.A, bool)
	calls     []string
	queries   map[string][]url.Values
	loggedOut bool
}

func (f *fakeOfficialUpstream) get(path string, query url.Values) (i.A, bool) {
	f.calls = append(f.calls, path)
	if f.queries == nil {
		f.queries = map[string][]url.Values{}
	}
	f.queries[path] = append(f.queries[path], query)
	if f.handler != nil {
		return f.handler(path, query)
	}
	resp, ok := f.responses[path]
	return resp, ok
}

func (f *fakeOfficialUpstream) logout() {
	f.calls = append(f.calls, "logout")
	f.loggedOut = true
}

func readProfileInfo(t *testing.T, user models.User) models.ProfileInfo {
	t.Helper()
	var info models.ProfileInfo
	if err := user.GetProfileInfo().WithReadOnly(func(data *models.ProfileInfo) error {
		if data != nil {
			info = *data
		}
		return nil
	}); err != nil {
		t.Fatalf("read profile info: %v", err)
	}
	return info
}

func readAchievements(t *testing.T, user models.User) models.Achievements {
	t.Helper()
	var data models.Achievements
	if err := user.GetAchievements().WithReadOnly(func(current *models.Achievements) error {
		if current != nil {
			data = *current
		}
		return nil
	}); err != nil {
		t.Fatalf("read achievements: %v", err)
	}
	return data
}

func readChallengeProgress(t *testing.T, user models.User) []models.ChallengeProgress {
	t.Helper()
	var rows []models.ChallengeProgress
	if err := user.GetChallengeProgress().WithReadOnly(func(data *[]models.ChallengeProgress) error {
		if data != nil {
			rows = append(rows, (*data)...)
		}
		return nil
	}); err != nil {
		t.Fatalf("read challenge progress: %v", err)
	}
	return rows
}

func newOfficialSyncTestUser(t *testing.T) (models.Game, models.User) {
	t.Helper()
	const platformUserID uint64 = 76561198999999971
	g := newTestGame(t, game.AoE4)
	dir := models.UserDataDir(game.AoE4, true, strconv.FormatUint(platformUserID, 10))
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	user := g.Users().GetOrCreateUser(
		game.AoE4,
		g.Items(),
		g.LeaderboardDefinitions().AvatarStatDefinitions(),
		"127.0.0.1:1234",
		"00:11:22:33:44:55",
		false,
		platformUserID,
		"officialuser",
	)
	if user == nil {
		t.Fatal("user was not created")
	}
	return g, user
}

func TestOfficialSyncCachesPersonalDataAndLogsOut(t *testing.T) {
	g, user := newOfficialSyncTestUser(t)
	sid := g.Sessions().Create(user.GetId(), 200)

	profileRow := i.A{
		1, 999, "/steam/76561198999999971", `{"v":1}`, "OfficialAlias", "OfficialAlias",
		"", 4321, 12345, 77, 2, nil, "76561198999999971", 3, i.A{},
	}
	upstream := &fakeOfficialUpstream{handler: func(path string, query url.Values) (i.A, bool) {
		switch path {
		case "/game/Leaderboard/getPersonalStat":
			if got := query.Get("profileids"); got != "[999]" {
				t.Errorf("profileids = %q, want [999]", got)
			}
			return i.A{0, i.A{}, i.A{profileRow}, i.A{}, i.A{
				i.A{101, 999, 555, "meta", 1700000000},
				i.A{102, 999, 7, nil, 1700000001},
			}}, true
		case "/game/Achievement/getAchievements":
			return i.A{0, i.A{i.A{999, i.A{
				i.A{11, 1700001000},
				i.A{12, 1700002000},
			}}}}, true
		case "/game/Challenge/getChallengeProgress":
			return i.A{0, i.A{
				i.A{1, 501, 1, 0, nil, 1700000005, 1700000000},
				i.A{2, 502, 0, 3, 1700009999, nil, 1700000010},
			}}, true
		case "/game/item/getInventoryByProfileIDs":
			if got := query.Get("profileIDs"); got != "[999]" {
				t.Errorf("profileIDs = %q, want [999]", got)
			}
			return i.A{0, i.A{i.A{"999", i.A{
				i.A{1001, 1, 2001, 999, 0, 0, "{}", 1700000000, 0, -1, 0, -1},
			}}}, i.A{}}, true
		case "/game/item/getItemLoadouts":
			return i.A{0, i.A{
				i.A{55, 999, "layout", 1001, "[]"},
			}}, true
		case "/game/account/getProfileProperty":
			return i.A{0, i.A{"on"}}, true
		default:
			return nil, false
		}
	}}

	runOfficialBackgroundSync(officialSync{
		upstream:       upstream,
		user:           user,
		title:          game.AoE4,
		profileID:      999,
		authProfileRow: profileRow,
	})

	if !upstream.loggedOut {
		t.Fatal("the official session was not logged out")
	}
	if len(upstream.calls) == 0 || upstream.calls[len(upstream.calls)-1] != "logout" {
		t.Fatalf("calls = %v, want logout last", upstream.calls)
	}

	info := readProfileInfo(t, user)
	if !info.Synced || info.XP != 12345 || info.Level != 77 || info.Region != 2 {
		t.Fatalf("profile info = %+v", info)
	}
	if user.GetProfileExperience() != 12345 || user.GetProfileLevel() != 77 || user.GetPlatformRelated() != 2 {
		t.Fatalf("user getters = xp %d level %d region %d",
			user.GetProfileExperience(), user.GetProfileLevel(), user.GetPlatformRelated())
	}
	var metadata string
	_ = user.GetAvatarMetadata().WithReadOnly(func(data *string) error {
		if data != nil {
			metadata = *data
		}
		return nil
	})
	if metadata != `{"v":1}` {
		t.Fatalf("avatar metadata = %q", metadata)
	}

	var stats []models.AvatarStat
	_ = user.GetAvatarStats().WithReadOnly(func(data *models.AvatarStats) error {
		if stat, ok := data.GetStat(101); ok {
			stats = append(stats, stat)
		}
		if stat, ok := data.GetStat(102); ok {
			stats = append(stats, stat)
		}
		return nil
	})
	if len(stats) != 2 || stats[0].Value != 555 || stats[1].Value != 7 {
		t.Fatalf("avatar stats = %+v", stats)
	}

	achievements := readAchievements(t, user)
	if !achievements.Synced || len(achievements.Rows) != 2 || achievements.Rows[0].ID != 11 || achievements.Rows[1].AchievedDate != 1700002000 {
		t.Fatalf("achievements = %+v", achievements)
	}

	progress := readChallengeProgress(t, user)
	if len(progress) != 2 {
		t.Fatalf("challenge progress rows = %d, want 2", len(progress))
	}
	if !models.ChallengeProgressCompleted(progress[0]) {
		t.Fatalf("challenge 1 is not completed: %+v", progress[0])
	}
	if models.ChallengeProgressCompleted(progress[1]) {
		t.Fatalf("challenge 2 should stay pending: %+v", progress[1])
	}

	var itemCount int
	_ = user.GetItems().WithReadOnly(func(items *map[int32]*models.MainItem) error {
		itemCount = len(*items)
		if item, ok := (*items)[1001]; !ok || item == nil {
			t.Fatalf("item 1001 missing: %v", *items)
		}
		return nil
	})
	if itemCount != 1 {
		t.Fatalf("item count = %d, want 1", itemCount)
	}

	var loadoutName string
	_ = user.GetItemLoadouts().WithReadOnly(func(data *models.MainItemLoadouts) error {
		if loadout := data.Get(55); loadout != nil {
			if encoded := loadout.Encode(user.GetId()); len(encoded) > 2 {
				loadoutName, _ = encoded[2].(string)
			}
		}
		return nil
	})
	if loadoutName != "layout" {
		t.Fatalf("loadout name = %q, want layout", loadoutName)
	}

	var properties map[string]string
	_ = user.GetProfileProperties().WithReadOnly(func(data *map[string]string) error {
		if data != nil {
			properties = *data
		}
		return nil
	})
	if properties["appearOffline"] != "on" {
		t.Fatalf("profile properties = %v", properties)
	}

	flags := models.UserOfficialData(user)
	if !flags.Profile || !flags.Achievements || !flags.Challenges || !flags.Items || !flags.AvatarStats || !flags.Loadouts {
		t.Fatalf("official flags = %+v, want every section synced", flags)
	}

	// The cached official data must be served even when [Safe] resolves to
	// true for the official session.
	sess, found := g.Sessions().GetById(sid)
	if !found {
		t.Fatal("session is missing")
	}
	sess.SetOfficial(true)
	useSafeMode(t, i.SafeAuto)
	oldAuth := i.Authentication
	i.Authentication = "required"
	t.Cleanup(func() { i.Authentication = oldAuth })

	h := gameHandler(game.AoE4)
	rr := doRequest(h, "GET", "/game/Achievement/getAchievements", g, sid, "", nil)
	if rr.Code != 200 {
		t.Fatalf("getAchievements status %d: %s", rr.Code, rr.Body.String())
	}
	ids := achievementIDs(t, rr.Body.Bytes())
	if len(ids) != 2 || ids[0] != 11 || ids[1] != 12 {
		t.Fatalf("getAchievements = %v, want [11 12]", ids)
	}

	rr = doRequest(h, "GET", "/game/Challenge/getChallengeProgress", g, sid, "", nil)
	if rr.Code != 200 {
		t.Fatalf("getChallengeProgress status %d: %s", rr.Code, rr.Body.String())
	}
	entries := challengeProgressEntries(t, rr.Body.Bytes())
	if len(entries) != 2 {
		t.Fatalf("getChallengeProgress returned %d rows, want 2", len(entries))
	}
	if entries[0][2].(float64) != 1 || entries[1][2].(float64) != 0 || entries[1][3].(float64) != 3 {
		t.Fatalf("getChallengeProgress rows = %v", entries)
	}

	rr = doRequest(h, "GET", "/game/item/getInventoryByProfileIDs?profileIDs=%5B"+strconv.Itoa(int(user.GetId()))+"%5D", g, sid, "", nil)
	if rr.Code != 200 {
		t.Fatalf("getInventoryByProfileIDs status %d: %s", rr.Code, rr.Body.String())
	}
	var inventory []any
	if err := json.Unmarshal(rr.Body.Bytes(), &inventory); err != nil {
		t.Fatalf("inventory response is not JSON: %v", err)
	}
	if rows, ok := inventory[1].([]any); !ok || len(rows) != 1 {
		t.Fatalf("inventory rows = %v", inventory)
	}

	rr = doRequest(h, "GET", "/game/item/getItemLoadouts", g, sid, "", nil)
	if rr.Code != 200 || !strings.Contains(rr.Body.String(), `"layout"`) {
		t.Fatalf("getItemLoadouts = %d %s", rr.Code, rr.Body.String())
	}
}

func TestOfficialSyncAuthWithoutCacheDoesNotFabricateProgress(t *testing.T) {
	g, user := newOfficialSyncTestUser(t)
	sid := g.Sessions().Create(user.GetId(), 200)
	sess, found := g.Sessions().GetById(sid)
	if !found {
		t.Fatal("session is missing")
	}
	sess.SetOfficial(true)
	useSafeMode(t, i.SafeAuto)
	oldAuth := i.Authentication
	i.Authentication = "required"
	t.Cleanup(func() { i.Authentication = oldAuth })

	h := gameHandler(game.AoE4)
	rr := doRequest(h, "GET", "/game/Achievement/getAchievements", g, sid, "", nil)
	if rr.Code != 200 {
		t.Fatalf("getAchievements status %d: %s", rr.Code, rr.Body.String())
	}
	if ids := achievementIDs(t, rr.Body.Bytes()); len(ids) != 0 {
		t.Fatalf("getAchievements = %v, want none before official sync", ids)
	}

	rr = doRequest(h, "GET", "/game/Challenge/getChallengeProgress", g, sid, "", nil)
	if rr.Code != 200 {
		t.Fatalf("getChallengeProgress status %d: %s", rr.Code, rr.Body.String())
	}
	entries := challengeProgressEntries(t, rr.Body.Bytes())
	if len(entries) == 0 {
		t.Fatal("getChallengeProgress returned no catalogue rows")
	}
	for _, entry := range entries {
		if entry[2].(float64) != 0 || entry[3].(float64) != 0 || entry[5] != nil {
			t.Fatalf("progress row before official sync is not pending: %v", entry)
		}
	}
}
