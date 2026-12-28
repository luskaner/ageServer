package router

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"github.com/luskaner/ageServer/common/game"
	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/models"
)

const aoe4PresenceCatalog = `[0,[[0,"offline","Offline","0"],[1,"online","Online","1"],[2,"lobby_online","Online","2"],[3,"appear_offline","Offline","3"]],"sig"]`

func newPresenceTestGame(t *testing.T, gameID string) models.Game {
	t.Helper()
	if gameID != game.AoE4 {
		return newTestGame(t, gameID)
	}
	return newTestGameWithResourceSetup(t, gameID, func(resources *fakeResources) {
		var catalog i.A
		if err := json.Unmarshal([]byte(aoe4PresenceCatalog), &catalog); err != nil {
			t.Fatalf("decode AoE4 presence catalog: %v", err)
		}
		resources.arrayFiles["presenceData.json"] = catalog
	})
}

func loginWithLanguage(t *testing.T, g models.Game, gameID string, platformUserID uint64, clientLibVersion uint16, language string) (models.User, models.Session) {
	t.Helper()
	form := url.Values{}
	form.Set("accountType", "STEAM")
	form.Set("platformUserID", fmt.Sprint(platformUserID))
	form.Set("alias", "presence-user")
	form.Set("title", gameID)
	form.Set("macAddress", "00:11:22:33:44:55")
	form.Set("clientLibVersion", fmt.Sprint(clientLibVersion))
	form.Set("language", language)
	rr := doRequest(gameHandler(gameID), http.MethodPost, "/game/login/platformlogin", g, "", form.Encode(), nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("platformlogin status = %d: %s", rr.Code, rr.Body.String())
	}
	var response []any
	if err := json.Unmarshal(rr.Body.Bytes(), &response); err != nil {
		t.Fatalf("platformlogin answer is not JSON: %v (%s)", err, rr.Body.String())
	}
	if len(response) == 0 || response[0] != float64(0) {
		t.Fatalf("platformlogin answer = %s, want result 0", rr.Body.String())
	}
	user, ok := g.Users().GetUserByPlatformUserId(false, platformUserID)
	if !ok || user == nil {
		t.Fatal("logged-in user was not created")
	}
	sess, ok := g.Sessions().GetByUserId(user.GetId())
	if !ok {
		t.Fatal("logged-in session was not created")
	}
	return user, sess
}

func decodePresenceFrame(t *testing.T, frame i.A, wantRecipient int32) []any {
	t.Helper()
	if len(frame) != 4 {
		t.Fatalf("PresenceMessage frame = %#v, want four fields", frame)
	}
	if action, _ := frame[1].(string); action != "PresenceMessage" {
		t.Fatalf("frame action = %#v, want PresenceMessage", frame[1])
	}
	if recipient, ok := frame[2].(int32); !ok || recipient != wantRecipient {
		t.Fatalf("frame recipient = %#v, want %d", frame[2], wantRecipient)
	}
	encodedPayload, err := json.Marshal(frame[3])
	if err != nil {
		t.Fatalf("marshal presence payload: %v", err)
	}
	var payload []any
	if err := json.Unmarshal(encodedPayload, &payload); err != nil {
		t.Fatalf("decode presence payload %s: %v", encodedPayload, err)
	}
	if len(payload) != 1 {
		t.Fatalf("presence payload = %#v, want one profile row", payload)
	}
	row, ok := payload[0].([]any)
	if !ok {
		t.Fatalf("presence row = %#v, want array", payload[0])
	}
	return row
}

func waitForPresenceFrame(t *testing.T, sess models.Session) i.A {
	t.Helper()
	_, messages := sess.WaitForMessages(0)
	for _, message := range messages {
		if len(message) == 4 {
			if action, _ := message[1].(string); action == "PresenceMessage" {
				return message
			}
		}
	}
	t.Fatalf("no PresenceMessage in %#v", messages)
	return nil
}

func waitWithoutPresenceFrame(t *testing.T, sess models.Session) {
	t.Helper()
	sess.AddMessage(i.A{0, "TestSentinel", sess.GetUserId(), i.A{}})
	_, messages := sess.WaitForMessages(0)
	for _, message := range messages {
		if len(message) >= 2 {
			if action, _ := message[1].(string); action == "PresenceMessage" {
				t.Fatalf("unexpected PresenceMessage in %#v", messages)
			}
		}
	}
}

func assertPresenceTail(t *testing.T, row []any, wantWidth int, wantID int32, wantLabel any, wantProperties [][]any) {
	t.Helper()
	if len(row) != wantWidth {
		t.Fatalf("profile row has %d fields, want %d: %#v", len(row), wantWidth, row)
	}
	tail := row[len(row)-3:]
	if len(tail) != 3 {
		t.Fatalf("presence tail = %#v, want 3 fields", tail)
	}
	presenceID, ok := tail[0].(float64)
	if !ok || int32(presenceID) != wantID {
		t.Fatalf("presence id = %#v, want %d", tail[0], wantID)
	}
	if wantLabel == nil {
		if tail[1] != nil {
			t.Fatalf("presence label = %#v, want null", tail[1])
		}
	} else if tail[1] != wantLabel {
		t.Fatalf("presence label = %#v, want %#v", tail[1], wantLabel)
	}
	properties, ok := tail[2].([]any)
	if !ok {
		t.Fatalf("presence properties = %#v, want array", tail[2])
	}
	if len(properties) != len(wantProperties) {
		t.Fatalf("presence properties = %#v, want %#v", properties, wantProperties)
	}
	for index, wantProperty := range wantProperties {
		property, ok := properties[index].([]any)
		if !ok || len(property) != 2 {
			t.Fatalf("presence property %d = %#v, want [id,value]", index, properties[index])
		}
		id, ok := property[0].(float64)
		if !ok || int32(id) != int32(wantProperty[0].(float64)) {
			t.Fatalf("presence property %d id = %#v, want %#v", index, property[0], wantProperty[0])
		}
		if property[1] != wantProperty[1] {
			t.Fatalf("presence property %d value = %#v, want %#v", index, property[1], wantProperty[1])
		}
	}
}

func TestPresenceInitialSelfPushPerGameAndLibrary(t *testing.T) {
	cases := []struct {
		name        string
		gameID      string
		lib         uint16
		wantWidth   int
		wantLabel   any
		wantProps   [][]any
		platformUID uint64
	}{
		{"AoE2_lib185", game.AoE2, 185, 17, nil, [][]any{}, 76561198000100001},
		{"AoE2_lib190", game.AoE2, 190, 18, nil, [][]any{}, 76561198000100002},
		{"AoE2_lib192", game.AoE2, 192, 18, nil, [][]any{}, 76561198000100003},
		{"AoE2_lib193", game.AoE2, 193, 18, nil, [][]any{}, 76561198000100004},
		{"AoE2_lib194", game.AoE2, 194, 18, nil, [][]any{}, 76561198000100005},
		{"AoE3_lib194", game.AoE3, 194, 18, nil, [][]any{}, 76561198000100006},
		{"AoE4_lib190", game.AoE4, 190, 18, "Online", [][]any{{float64(1409823), ""}}, 76561198000100007},
		{"AoE4_lib191", game.AoE4, 191, 18, "Online", [][]any{{float64(1409823), ""}}, 76561198000100008},
		{"AoE4_lib195", game.AoE4, 195, 18, "Online", [][]any{{float64(1409823), ""}}, 76561198000100009},
		{"AoE4_lib197", game.AoE4, 197, 18, "Online", [][]any{{float64(1409823), ""}}, 76561198000100010},
		{"AoM_lib187", game.AoM, 187, 17, nil, [][]any{{float64(1), "RP_In_The_Main_Menu"}}, 76561198000100011},
		{"AoM_lib191", game.AoM, 191, 18, nil, [][]any{{float64(1), "RP_In_The_Main_Menu"}}, 76561198000100012},
		{"AoM_lib193", game.AoM, 193, 18, nil, [][]any{{float64(1), "RP_In_The_Main_Menu"}}, 76561198000100013},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := newPresenceTestGame(t, tc.gameID)
			user, sess := loginWithLanguage(t, g, tc.gameID, tc.platformUID, tc.lib, "en")
			if got := sess.GetLanguage(); got != "en" {
				t.Fatalf("session language = %q, want en", got)
			}
			frame := waitForPresenceFrame(t, sess)
			row := decodePresenceFrame(t, frame, user.GetId())
			assertPresenceTail(t, row, tc.wantWidth, 1, tc.wantLabel, tc.wantProps)
		})
	}
}

func TestAoE4PresenceLanguageAndAppearOffline(t *testing.T) {
	t.Run("Spanish initial label", func(t *testing.T) {
		g := newPresenceTestGame(t, game.AoE4)
		user, sess := loginWithLanguage(t, g, game.AoE4, 76561198000100020, 197, "es")
		row := decodePresenceFrame(t, waitForPresenceFrame(t, sess), user.GetId())
		assertPresenceTail(t, row, 18, 1, "En línea", [][]any{{float64(1409823), ""}})
	})

	t.Run("English initial label", func(t *testing.T) {
		g := newPresenceTestGame(t, game.AoE4)
		user, sess := loginWithLanguage(t, g, game.AoE4, 76561198000100021, 197, "en")
		row := decodePresenceFrame(t, waitForPresenceFrame(t, sess), user.GetId())
		assertPresenceTail(t, row, 18, 1, "Online", [][]any{{float64(1409823), ""}})
	})

	t.Run("appear offline keeps label and empty property", func(t *testing.T) {
		g := newPresenceTestGame(t, game.AoE4)
		user, sess := loginWithLanguage(t, g, game.AoE4, 76561198000100022, 197, "en")
		_ = decodePresenceFrame(t, waitForPresenceFrame(t, sess), user.GetId())
		h := gameHandler(game.AoE4)
		rr := doRequest(h, http.MethodPost, "/game/relationship/setPresence", g, sess.Id(), "presence_id=3", nil)
		if answer := decodeJSONResponse(t, rr.Body.Bytes()); len(answer) != 1 || answer[0] != float64(0) {
			t.Fatalf("setPresence(3) = %s, want [0]", rr.Body.String())
		}
		row := decodePresenceFrame(t, waitForPresenceFrame(t, sess), user.GetId())
		assertPresenceTail(t, row, 18, 3, "Offline", [][]any{{float64(1409823), ""}})

		form := url.Values{"presencePropertyDef_id": {"1409823"}, "value": {""}}
		rr = doRequest(h, http.MethodPost, "/game/relationship/setPresenceProperty", g, sess.Id(), form.Encode(), nil)
		if answer := decodeJSONResponse(t, rr.Body.Bytes()); len(answer) != 1 || answer[0] != float64(0) {
			t.Fatalf("setPresenceProperty empty = %s, want [0]", rr.Body.String())
		}
		row = decodePresenceFrame(t, waitForPresenceFrame(t, sess), user.GetId())
		assertPresenceTail(t, row, 18, 3, "Offline", [][]any{{float64(1409823), ""}})

		form.Set("value", "12345")
		rr = doRequest(h, http.MethodPost, "/game/relationship/setPresenceProperty", g, sess.Id(), form.Encode(), nil)
		row = decodePresenceFrame(t, waitForPresenceFrame(t, sess), user.GetId())
		assertPresenceTail(t, row, 18, 3, "Offline", [][]any{{float64(1409823), "12345"}})

		form.Set("value", "")
		rr = doRequest(h, http.MethodPost, "/game/relationship/setPresenceProperty", g, sess.Id(), form.Encode(), nil)
		row = decodePresenceFrame(t, waitForPresenceFrame(t, sess), user.GetId())
		assertPresenceTail(t, row, 18, 3, "Offline", [][]any{{float64(1409823), ""}})
	})
}

func TestAoE2SetPresenceValidationAndChronology(t *testing.T) {
	g := newPresenceTestGame(t, game.AoE2)
	user, sess := loginWithLanguage(t, g, game.AoE2, 76561198000100030, 194, "en")
	initialRow := decodePresenceFrame(t, waitForPresenceFrame(t, sess), user.GetId())
	assertPresenceTail(t, initialRow, 18, 1, nil, [][]any{})

	h := gameHandler(game.AoE2)
	rr := doRequest(h, http.MethodPost, "/game/relationship/setPresence", g, sess.Id(), "presence_id=1", nil)
	if answer := decodeJSONResponse(t, rr.Body.Bytes()); len(answer) != 1 || answer[0] != float64(2) {
		t.Fatalf("later setPresence(1) = %s, want [2]", rr.Body.String())
	}
	if got := user.GetPresence(); got != 1 {
		t.Fatalf("presence after rejection = %d, want initial 1", got)
	}
	waitWithoutPresenceFrame(t, sess)

	for _, tc := range []struct {
		id   string
		want float64
	}{
		{"2", 2},
		{"4", 4},
	} {
		rr = doRequest(h, http.MethodPost, "/game/relationship/setPresence", g, sess.Id(), "presence_id="+tc.id, nil)
		if answer := decodeJSONResponse(t, rr.Body.Bytes()); len(answer) != 1 || answer[0] != float64(0) {
			t.Fatalf("setPresence(%s) = %s, want [0]", tc.id, rr.Body.String())
		}
		if got := user.GetPresence(); int32(got) != int32(tc.want) {
			t.Fatalf("presence after setPresence(%s) = %d, want %v", tc.id, got, tc.want)
		}
		row := decodePresenceFrame(t, waitForPresenceFrame(t, sess), user.GetId())
		assertPresenceTail(t, row, 18, int32(tc.want), nil, [][]any{})
	}
}

func TestAoE3SetPresencePending(t *testing.T) {
	t.Skip("pending: no official AoE3 setPresence capture")
}
