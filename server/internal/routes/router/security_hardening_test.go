package router

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/server/internal/models"
	"github.com/luskaner/ageServer/server/internal/routes/game/advertisement"
)

func securityTestResultCode(t *testing.T, rr *httptest.ResponseRecorder) float64 {
	t.Helper()
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %q", rr.Code, rr.Body.String())
	}
	var response []any
	if err := json.Unmarshal(rr.Body.Bytes(), &response); err != nil {
		t.Fatalf("response is not JSON: %v (body %q)", err, rr.Body.String())
	}
	if len(response) == 0 {
		t.Fatalf("response is empty: %q", rr.Body.String())
	}
	code, ok := response[0].(float64)
	if !ok {
		t.Fatalf("result code is %T in %q", response[0], rr.Body.String())
	}
	return code
}

func securityTestUserSession(t *testing.T, g models.Game, platformID uint64, alias string) (models.User, string) {
	t.Helper()
	// Keep the users created by these tests in a temporary directory so
	// persisted loadouts from one run cannot affect the next one.
	if users, ok := g.Users().(*models.MainUsers); ok {
		users.StoreFactory = func(string, bool, uint64) (models.UserStore, error) {
			return models.NewJSONUserStore(t.TempDir()), nil
		}
	}
	var avatarDefs models.AvatarStatDefinitions
	if g.Title() != game.AoE1 {
		avatarDefs = g.LeaderboardDefinitions().AvatarStatDefinitions()
	}
	u := g.Users().GetOrCreateUser(g.Title(), g.Items(), avatarDefs, "127.0.0.2:1234", "AA:BB:CC:DD:EE:FF", false, platformID, alias)
	if u == nil {
		t.Fatal("failed to create user")
	}
	return u, g.Sessions().Create(u.GetId(), 200)
}

func TestChallengeUpdateProgressBoundsAndValidatesRecords(t *testing.T) {
	g := newTestGame(t, game.AoE3)
	h := gameHandler(game.AoE3)
	user, sid := securityTestUserSession(t, g, 76561198000999001, "challengeSecurity")
	progress := user.GetChallengeProgress()
	if progress == nil {
		t.Fatal("user has no challenge progress store")
	}
	progressCount := func() int {
		t.Helper()
		var count int
		if err := progress.WithReadOnly(func(data *[]models.ChallengeProgress) error {
			if data != nil {
				count = len(*data)
			}
			return nil
		}); err != nil {
			t.Fatalf("read progress: %v", err)
		}
		return count
	}
	initial := progressCount()

	rr := doRequest(h, "POST", "/game/challenge/updateProgress", g, sid,
		`{"records":[{"progressID":999,"definition.definitionID":999999}]}`, nil)
	if code := securityTestResultCode(t, rr); code != 0 {
		t.Fatalf("unknown definition result code = %v, want 0", code)
	}
	if got := progressCount(); got != initial {
		t.Fatalf("unknown definition grew progress from %d to %d", initial, got)
	}

	rr = doRequest(h, "POST", "/game/challenge/updateProgress", g, sid,
		`{"records":[{"progressID":999}]}`, nil)
	if code := securityTestResultCode(t, rr); code != 0 {
		t.Fatalf("unknown progressID result code = %v, want 0", code)
	}
	if got := progressCount(); got != initial {
		t.Fatalf("unknown progressID grew progress from %d to %d", initial, got)
	}

	// The fake catalog has one definition, so two extracted records exceed the
	// per-request cap derived from the catalog.
	rr = doRequest(h, "POST", "/game/challenge/updateProgress", g, sid,
		`{"records":[{"progressID":1,"definition.definitionID":1},{"progressID":2,"definition.definitionID":1}]}`, nil)
	if code := securityTestResultCode(t, rr); code != 2 {
		t.Fatalf("oversized progress result code = %v, want 2", code)
	}
	if got := progressCount(); got != initial {
		t.Fatalf("oversized progress grew progress from %d to %d", initial, got)
	}

	rr = doRequest(h, "POST", "/game/challenge/updateProgress", g, sid,
		`{"records":[{"progressID":1,"definition.definitionID":1,"progress":7}]}`, nil)
	if code := securityTestResultCode(t, rr); code != 0 {
		t.Fatalf("valid progress result code = %v, want 0", code)
	}
}

func TestAddProfilePropertyRejectsBeyondLimits(t *testing.T) {
	g := newTestGame(t, game.AoE4)
	h := gameHandler(game.AoE4)
	user, sid := securityTestUserSession(t, g, 76561198000999002, "propertySecurity")
	store := user.GetProfileProperties()
	if store == nil {
		t.Fatal("user has no profile properties store")
	}
	length := func() int {
		t.Helper()
		var count int
		if err := store.WithReadOnly(func(data *map[string]string) error {
			if data != nil {
				count = len(*data)
			}
			return nil
		}); err != nil {
			t.Fatalf("read profile properties: %v", err)
		}
		return count
	}

	for i := range models.MaxProfileProperties {
		body := fmt.Sprintf("property_id=p%d&property_value=v%d", i, i)
		rr := doRequest(h, "POST", "/game/account/addProfileProperty", g, sid, body, nil)
		if code := securityTestResultCode(t, rr); code != 0 {
			t.Fatalf("property %d result code = %v, want 0", i, code)
		}
	}
	if got := length(); got != models.MaxProfileProperties {
		t.Fatalf("properties = %d, want %d", got, models.MaxProfileProperties)
	}

	rr := doRequest(h, "POST", "/game/account/addProfileProperty", g, sid,
		fmt.Sprintf("property_id=p%d&property_value=extra", models.MaxProfileProperties), nil)
	if code := securityTestResultCode(t, rr); code != 2 {
		t.Fatalf("over-cap property result code = %v, want 2", code)
	}
	if got := length(); got != models.MaxProfileProperties {
		t.Fatalf("over-cap property grew store to %d", got)
	}

	rr = doRequest(h, "POST", "/game/account/addProfileProperty", g, sid, "property_id=p0&property_value=updated", nil)
	if code := securityTestResultCode(t, rr); code != 0 {
		t.Fatalf("updating an existing property result code = %v, want 0", code)
	}

	longKey := strings.Repeat("k", models.MaxProfilePropertyKeyLength+1)
	rr = doRequest(h, "POST", "/game/account/addProfileProperty", g, sid,
		"property_id="+longKey+"&property_value=v", nil)
	if code := securityTestResultCode(t, rr); code != 2 {
		t.Fatalf("oversized key result code = %v, want 2", code)
	}

	bigValue := strings.Repeat("x", models.MaxProfilePropertiesBytes)
	rr = doRequest(h, "POST", "/game/account/addProfileProperty", g, sid,
		"property_id=big&property_value="+bigValue, nil)
	if code := securityTestResultCode(t, rr); code != 2 {
		t.Fatalf("oversized value result code = %v, want 2", code)
	}
	if got := length(); got != models.MaxProfileProperties {
		t.Fatalf("rejected property grew store to %d", got)
	}
}

func TestItemLoadoutCaps(t *testing.T) {
	g := newTestGame(t, game.AoE2)
	h := gameHandler(game.AoE2)
	user, sid := securityTestUserSession(t, g, 76561198000999003, "loadoutSecurity")
	store := user.GetItemLoadouts()
	if store == nil {
		t.Fatal("user has no item loadouts store")
	}
	loadoutCount := func() int {
		t.Helper()
		var count int
		if err := store.WithReadOnly(func(data *models.MainItemLoadouts) error {
			if data != nil {
				count = len(data.ItemLoadouts)
			}
			return nil
		}); err != nil {
			t.Fatalf("read loadouts: %v", err)
		}
		return count
	}

	var loadoutID int32
	for i := range models.MaxItemLoadouts {
		rr := doRequest(h, "POST", "/game/item/createItemLoadout", g, sid, "name=L&type=1", nil)
		if code := securityTestResultCode(t, rr); code != 0 {
			t.Fatalf("loadout %d result code = %v, want 0", i, code)
		}
		if i == 0 {
			var response []any
			if err := json.Unmarshal(rr.Body.Bytes(), &response); err != nil {
				t.Fatalf("decode loadout response: %v", err)
			}
			row, ok := response[1].([]any)
			if !ok || len(row) == 0 {
				t.Fatalf("loadout response row = %#v", response[1])
			}
			id, ok := row[0].(float64)
			if !ok {
				t.Fatalf("loadout id = %#v", row[0])
			}
			loadoutID = int32(id)
		}
	}
	if got := loadoutCount(); got != models.MaxItemLoadouts {
		t.Fatalf("loadouts = %d, want %d", got, models.MaxItemLoadouts)
	}

	rr := doRequest(h, "POST", "/game/item/createItemLoadout", g, sid, "name=overflow&type=1", nil)
	if code := securityTestResultCode(t, rr); code != 2 {
		t.Fatalf("over-cap loadout result code = %v, want 2", code)
	}
	if got := loadoutCount(); got != models.MaxItemLoadouts {
		t.Fatalf("over-cap loadout grew store to %d", got)
	}

	ids := make([]string, models.MaxItemOrLocIDsPerLoadout+1)
	for i := range ids {
		ids[i] = "1"
	}
	updateBody := fmt.Sprintf("id=%d&name=big&type=1&itemOrLocIDs=[%s]", loadoutID, strings.Join(ids, ","))
	rr = doRequest(h, "POST", "/game/item/updateItemLoadout", g, sid, updateBody, nil)
	if code := securityTestResultCode(t, rr); code != 2 {
		t.Fatalf("oversized updateItemLoadout result code = %v, want 2", code)
	}
	createBody := fmt.Sprintf("name=big&type=1&itemOrLocIDs=[%s]", strings.Join(ids, ","))
	rr = doRequest(h, "POST", "/game/item/createItemLoadout", g, sid, createBody, nil)
	if code := securityTestResultCode(t, rr); code != 2 {
		t.Fatalf("oversized createItemLoadout result code = %v, want 2", code)
	}
}

func advertisementTagsBody(advID int32, numericCount, stringCount int) string {
	numericNames := make([]string, numericCount)
	numericValues := make([]string, numericCount)
	for i := range numericCount {
		numericNames[i] = fmt.Sprintf(`"n%d"`, i)
		numericValues[i] = strconv.Itoa(i + 1)
	}
	stringNames := make([]string, stringCount)
	stringValues := make([]string, stringCount)
	for i := range stringCount {
		stringNames[i] = fmt.Sprintf(`"s%d"`, i)
		stringValues[i] = fmt.Sprintf(`"v%d"`, i)
	}
	return fmt.Sprintf(
		"advertisementid=%d&numericTagNames=[%s]&numericTagValues=[%s]&stringTagNames=[%s]&stringTagValues=[%s]",
		advID,
		strings.Join(numericNames, ","),
		strings.Join(numericValues, ","),
		strings.Join(stringNames, ","),
		strings.Join(stringValues, ","),
	)
}

func TestAdvertisementUpdateTagsCaps(t *testing.T) {
	g := newTestGame(t, game.AoE2)
	h := gameHandler(game.AoE2)
	user, sid := securityTestUserSession(t, g, 76561198000999004, "tagsSecurity")
	hostBody := fmt.Sprintf(
		"advertisementid=-1&hostid=%d&party=-1&relayRegion=550e8400-e29b-41d4-a716-446655440000&race=1&team=0&visible=1&joinable=1&description=test",
		user.GetId(),
	)
	rr := doRequest(h, "POST", "/game/advertisement/host", g, sid, hostBody, nil)
	if code := securityTestResultCode(t, rr); code != 0 {
		t.Fatalf("host result code = %v, want 0", code)
	}
	var hostResponse []any
	if err := json.Unmarshal(rr.Body.Bytes(), &hostResponse); err != nil {
		t.Fatalf("decode host response: %v", err)
	}
	advIDValue, ok := hostResponse[1].(float64)
	if !ok {
		t.Fatalf("advertisement id = %#v", hostResponse[1])
	}
	advID := int32(advIDValue)

	rr = doRequest(h, "POST", "/game/advertisement/updateTags", g, sid,
		advertisementTagsBody(advID, advertisement.MaxNumericTagsPerAdvertisement, 0), nil)
	if code := securityTestResultCode(t, rr); code != 0 {
		t.Fatalf("max numeric tags result code = %v, want 0", code)
	}
	rr = doRequest(h, "POST", "/game/advertisement/updateTags", g, sid,
		advertisementTagsBody(advID, advertisement.MaxNumericTagsPerAdvertisement+1, 0), nil)
	if code := securityTestResultCode(t, rr); code != 2 {
		t.Fatalf("over-cap numeric tags result code = %v, want 2", code)
	}

	rr = doRequest(h, "POST", "/game/advertisement/updateTags", g, sid,
		advertisementTagsBody(advID, 0, advertisement.MaxStringTagsPerAdvertisement), nil)
	if code := securityTestResultCode(t, rr); code != 0 {
		t.Fatalf("max string tags result code = %v, want 0", code)
	}
	rr = doRequest(h, "POST", "/game/advertisement/updateTags", g, sid,
		advertisementTagsBody(advID, 0, advertisement.MaxStringTagsPerAdvertisement+1), nil)
	if code := securityTestResultCode(t, rr); code != 2 {
		t.Fatalf("over-cap string tags result code = %v, want 2", code)
	}

	adv, found := g.Advertisements().GetAdvertisement(advID)
	if !found {
		t.Fatal("advertisement is missing")
	}
	g.Advertisements().WithReadLock(advID, func() {
		if adv.UnsafeMatchesTags(map[string]int32{"n64": 65}, nil) {
			t.Error("rejected numeric tag was stored")
		}
		if adv.UnsafeMatchesTags(nil, map[string]string{"s64": "v64"}) {
			t.Error("rejected string tag was stored")
		}
		if !adv.UnsafeMatchesTags(nil, map[string]string{"s63": "v63"}) {
			t.Error("accepted string tag is missing")
		}
	})
}
