package Client

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/luskaner/ageServer/common/game"
	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/models"
	"github.com/luskaner/ageServer/server/internal/models/athens"
	"github.com/luskaner/ageServer/server/internal/models/athens/user"
	"github.com/luskaner/ageServer/server/internal/models/playfab"
	"github.com/luskaner/ageServer/server/internal/models/playfab/data"
)

type mapStore struct {
	values map[string]models.StoredValue
}

func (m *mapStore) Load() (map[string]models.StoredValue, error) {
	loaded := make(map[string]models.StoredValue, len(m.values))
	maps.Copy(loaded, m.values)
	return loaded, nil
}

func (m *mapStore) Put(key string, value models.StoredValue) error {
	m.values[key] = value
	return nil
}

type stubGame struct {
	models.Game
	title    string
	sessions *playfab.MainSessions
}

func (s *stubGame) Title() string {
	return s.title
}

func (s *stubGame) PlayfabSessions() *playfab.MainSessions {
	return s.sessions
}

func TestMain(m *testing.M) {
	i.InitializeRng(1)
	os.Exit(m.Run())
}

func newSessionForUser(t *testing.T, title string, initialStore map[string]models.StoredValue) (models.User, *playfab.SessionData) {
	t.Helper()
	if initialStore == nil {
		initialStore = map[string]models.StoredValue{}
	}
	store := &mapStore{values: initialStore}
	persistentMap, err := models.NewPersistentStringMap(store)
	if err != nil {
		t.Fatalf("NewPersistentStringMap: %v", err)
	}

	sessions := &playfab.MainSessions{}
	sessions.Initialize()

	var u models.User
	var users models.Users
	if title == game.AoM {
		au := &user.Users{}
		au.Initialize()
		// Use GetOrCreateUser? It reads from disk. Instead create a temporary MainUsers backed by a custom store.
		u = au.Generate(title, persistentMap, nil, nil, "/steam/1", false, 76561198000000001, "aomPlayer")
		users = &singleUserUsers{Users: au, u: u}
	} else {
		mu := &models.MainUsers{}
		mu.Initialize()
		u = mu.Generate(title, persistentMap, nil, nil, "/steam/2", false, 76561198000000002, "aoe4Player")
		users = &singleUserUsers{Users: mu, u: u}
	}
	key := sessions.CreateWithUserId(users, u.GetId())
	sess, ok := sessions.GetById(key)
	if !ok {
		t.Fatal("failed to create session")
	}
	return u, sess
}

type singleUserUsers struct {
	models.Users
	u models.User
}

func (s *singleUserUsers) GetUserById(id int32) (models.User, bool) {
	if s.u.GetId() == id {
		return s.u, true
	}
	return nil, false
}

func withPlayfabContext(req *http.Request, g models.Game, sess *playfab.SessionData) *http.Request {
	ctx := context.WithValue(req.Context(), "game", g)
	ctx = context.WithValue(ctx, "session", sess)
	return req.WithContext(ctx)
}

func TestGetUserData(t *testing.T) {
	u, sess := newSessionForUser(t, game.AoE4, nil)
	g := &stubGame{title: game.AoE4}

	req := httptest.NewRequest(http.MethodPost, "/Client/GetUserData", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	req = withPlayfabContext(req, g, sess)

	rr := httptest.NewRecorder()
	GetUserData(rr, req)

	var resp struct {
		Code   int    `json:"code"`
		Status string `json:"status"`
		Data   struct {
			DataVersion uint32 `json:"DataVersion"`
			Data        map[string]struct {
				LastUpdated string `json:"LastUpdated"`
				Permission  string `json:"Permission"`
				Value       any    `json:"Value"`
			} `json:"Data"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v body=%s", err, rr.Body.String())
	}
	if resp.Code != 200 || resp.Status != "OK" {
		t.Fatalf("unexpected envelope: code=%d status=%q", resp.Code, resp.Status)
	}
	if resp.Data.DataVersion != 1 {
		t.Fatalf("DataVersion = %d, want 1", resp.Data.DataVersion)
	}
	entry, ok := resp.Data.Data["RLinkProfileID"]
	if !ok {
		t.Fatalf("missing RLinkProfileID in %+v", resp.Data.Data)
	}
	if entry.Permission != "Public" {
		t.Fatalf("Permission = %q, want %q", entry.Permission, "Public")
	}
	valStr, ok := entry.Value.(string)
	if !ok {
		t.Fatalf("Value type = %T (%v), want string", entry.Value, entry.Value)
	}
	if want := string(mustMarshal(t, u.GetId())); valStr != want {
		t.Fatalf("Value = %q, want %q", valStr, want)
	}
	if !strings.HasSuffix(entry.LastUpdated, "Z") {
		t.Fatalf("LastUpdated = %q, want Z suffix", entry.LastUpdated)
	}
	if _, err := time.Parse(data.CustomTimeFormat, entry.LastUpdated); err != nil {
		t.Fatalf("LastUpdated %q is not valid CustomTimeFormat: %v", entry.LastUpdated, err)
	}
}

func TestGetUserReadOnlyData_OmitsUnknownSeason0KeyAndNilValues(t *testing.T) {
	u, sess := newSessionForUser(t, game.AoM, nil)
	athensUser := u.(*user.User)
	_ = athensUser.PlayfabData.WithReadWrite(func(d *user.Data) error {
		d.DataVersion = 7
		d.StoryMissions["Mission_Season0_NilValue"] = data.BaseValue[user.StoryMission]{
			Permission: "Private",
			Value:      nil,
		}
		return nil
	})
	g := &stubGame{title: game.AoM}

	body := `{"Keys":["Mission_Season0_L0P0C1M1","Mission_Season0_Unknown","Mission_Season0_NilValue","CurrentGauntletProgress"]}`
	req := httptest.NewRequest(http.MethodPost, "/Client/GetUserReadOnlyData", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = withPlayfabContext(req, g, sess)

	rr := httptest.NewRecorder()
	GetUserReadOnlyData(rr, req)

	var resp struct {
		Code   int    `json:"code"`
		Status string `json:"status"`
		Data   struct {
			DataVersion uint32 `json:"DataVersion"`
			Data        map[string]struct {
				LastUpdated string `json:"LastUpdated"`
				Permission  string `json:"Permission"`
				Value       any    `json:"Value"`
			} `json:"Data"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v body=%s", err, rr.Body.String())
	}
	if resp.Code != 200 || resp.Data.DataVersion != 7 {
		t.Fatalf("unexpected header: code=%d version=%d", resp.Code, resp.Data.DataVersion)
	}
	if _, exists := resp.Data.Data["Mission_Season0_Unknown"]; exists {
		t.Fatalf("unknown Mission_Season0_ key should be omitted, got %+v", resp.Data.Data["Mission_Season0_Unknown"])
	}
	if _, exists := resp.Data.Data["Mission_Season0_NilValue"]; exists {
		t.Fatalf("nil-value Mission_Season0_ key should be omitted, got %+v", resp.Data.Data["Mission_Season0_NilValue"])
	}
	if _, exists := resp.Data.Data["CurrentGauntletProgress"]; exists {
		t.Fatalf("nil CurrentGauntletProgress should be omitted, got %+v", resp.Data.Data["CurrentGauntletProgress"])
	}
	known, exists := resp.Data.Data["Mission_Season0_L0P0C1M1"]
	if !exists {
		t.Fatalf("expected known Mission_Season0_L0P0C1M1 in response")
	}
	if known.Permission != "Private" {
		t.Fatalf("Permission = %q, want Private", known.Permission)
	}
	if _, ok := known.Value.(string); !ok {
		t.Fatalf("Value type = %T, want string", known.Value)
	}
}

func TestGetPlayerCombinedInfo_AoM(t *testing.T) {
	t.Run("default empty params returns empty payload", func(t *testing.T) {
		u, sess := newSessionForUser(t, game.AoM, nil)
		_ = u.(*user.User).PlayfabData.WithReadWrite(func(d *user.Data) error {
			d.DataVersion = 12
			return nil
		})
		ag := &athens.Game{
			Game: &stubGame{title: game.AoM},
			InventoryItems: []playfab.InventoryItem{
				{Id: "Item_Season0_Test_1", StackId: "default", Amount: 1, Type: "catalogItem"},
			},
		}

		req := httptest.NewRequest(http.MethodPost, "/Client/GetPlayerCombinedInfo", strings.NewReader(`{"InfoRequestParameters":{}}`))
		req.Header.Set("Content-Type", "application/json")
		req = withPlayfabContext(req, ag, sess)
		rr := httptest.NewRecorder()
		GetPlayerCombinedInfo(rr, req)

		var resp struct {
			Code int `json:"code"`
			Data struct {
				PlayFabId         string `json:"PlayFabId"`
				InfoResultPayload struct {
					UserInventory           []any          `json:"UserInventory"`
					UserReadOnlyData        map[string]any `json:"UserReadOnlyData"`
					UserReadOnlyDataVersion uint32         `json:"UserReadOnlyDataVersion"`
				} `json:"InfoResultPayload"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal: %v body=%s", err, rr.Body.String())
		}
		if resp.Code != 200 || resp.Data.PlayFabId != sess.PlayfabId() {
			t.Fatalf("unexpected envelope: %+v", resp)
		}
		if len(resp.Data.InfoResultPayload.UserInventory) != 0 {
			t.Fatalf("expected empty UserInventory when not requested, got %d", len(resp.Data.InfoResultPayload.UserInventory))
		}
		if len(resp.Data.InfoResultPayload.UserReadOnlyData) != 0 || resp.Data.InfoResultPayload.UserReadOnlyDataVersion != 0 {
			t.Fatalf("expected empty UserReadOnlyData when not requested, got %+v", resp.Data.InfoResultPayload)
		}
	})

	t.Run("requested read-only data and inventory returns persisted data and version", func(t *testing.T) {
		u, sess := newSessionForUser(t, game.AoM, nil)
		_ = u.(*user.User).PlayfabData.WithReadWrite(func(d *user.Data) error {
			d.DataVersion = 15
			return nil
		})
		ag := &athens.Game{
			Game: &stubGame{title: game.AoM},
			InventoryItems: []playfab.InventoryItem{
				{Id: "Item_Season0_Test_1", StackId: "default", Amount: 1, Type: "catalogItem"},
			},
		}

		body := `{"InfoRequestParameters":{"GetUserInventory":true,"GetUserReadOnlyData":true,"UserReadOnlyDataKeys":["PunchCardProgress","Mission_Season0_L0P0C1M1","Mission_Season0_Unknown"]}}`
		req := httptest.NewRequest(http.MethodPost, "/Client/GetPlayerCombinedInfo", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req = withPlayfabContext(req, ag, sess)
		rr := httptest.NewRecorder()
		GetPlayerCombinedInfo(rr, req)

		var resp struct {
			Code int `json:"code"`
			Data struct {
				InfoResultPayload struct {
					UserInventory           []playfab.InventoryItem `json:"UserInventory"`
					UserReadOnlyData        map[string]any          `json:"UserReadOnlyData"`
					UserReadOnlyDataVersion uint32                  `json:"UserReadOnlyDataVersion"`
				} `json:"InfoResultPayload"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal: %v body=%s", err, rr.Body.String())
		}
		if resp.Code != 200 {
			t.Fatalf("code = %d, want 200", resp.Code)
		}
		payload := resp.Data.InfoResultPayload
		if payload.UserReadOnlyDataVersion != 15 {
			t.Fatalf("UserReadOnlyDataVersion = %d, want 15", payload.UserReadOnlyDataVersion)
		}
		if len(payload.UserInventory) != 1 || payload.UserInventory[0].Id != "Item_Season0_Test_1" {
			t.Fatalf("UserInventory = %+v, want 1 expected item", payload.UserInventory)
		}
		if _, ok := payload.UserReadOnlyData["PunchCardProgress"]; !ok {
			t.Fatalf("missing PunchCardProgress in %+v", payload.UserReadOnlyData)
		}
		if _, ok := payload.UserReadOnlyData["Mission_Season0_L0P0C1M1"]; !ok {
			t.Fatalf("missing Mission_Season0_L0P0C1M1 in %+v", payload.UserReadOnlyData)
		}
		if _, ok := payload.UserReadOnlyData["Mission_Season0_Unknown"]; ok {
			t.Fatalf("unknown Mission_Season0_Unknown should be omitted")
		}
	})

	t.Run("user with empty playfab data returns empty read-only data", func(t *testing.T) {
		u, sess := newSessionForUser(t, game.AoM, nil)
		_ = u.(*user.User).PlayfabData.WithReadWrite(func(d *user.Data) error {
			*d = user.Data{}
			return nil
		})
		ag := &athens.Game{
			Game: &stubGame{title: game.AoM},
		}

		body := `{"InfoRequestParameters":{"GetUserReadOnlyData":true}}`
		req := httptest.NewRequest(http.MethodPost, "/Client/GetPlayerCombinedInfo", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req = withPlayfabContext(req, ag, sess)
		rr := httptest.NewRecorder()
		GetPlayerCombinedInfo(rr, req)

		var resp struct {
			Code int `json:"code"`
			Data struct {
				InfoResultPayload struct {
					UserReadOnlyData        map[string]any `json:"UserReadOnlyData"`
					UserReadOnlyDataVersion uint32         `json:"UserReadOnlyDataVersion"`
				} `json:"InfoResultPayload"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal: %v body=%s", err, rr.Body.String())
		}
		if resp.Data.InfoResultPayload.UserReadOnlyData == nil {
			t.Fatal("UserReadOnlyData should be empty object, not null")
		}
		if len(resp.Data.InfoResultPayload.UserReadOnlyData) != 0 || resp.Data.InfoResultPayload.UserReadOnlyDataVersion != 0 {
			t.Fatalf("expected empty UserReadOnlyData with version 0, got %+v", resp.Data.InfoResultPayload)
		}
	})
}

func TestGetPlayerCombinedInfo_AoE4AndBadRequest(t *testing.T) {
	u, sess := newSessionForUser(t, game.AoE4, nil)
	g := &stubGame{title: game.AoE4}

	t.Run("GetUserData true returns RLinkProfileID and version 1", func(t *testing.T) {
		body := `{"InfoRequestParameters":{"GetUserData":true}}`
		req := httptest.NewRequest(http.MethodPost, "/Client/GetPlayerCombinedInfo", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req = withPlayfabContext(req, g, sess)
		rr := httptest.NewRecorder()
		GetPlayerCombinedInfo(rr, req)

		var resp struct {
			Code int `json:"code"`
			Data struct {
				InfoResultPayload struct {
					UserDataVersion uint32 `json:"UserDataVersion"`
					UserData        map[string]struct {
						Permission string `json:"Permission"`
						Value      string `json:"Value"`
					} `json:"UserData"`
				} `json:"InfoResultPayload"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal: %v body=%s", err, rr.Body.String())
		}
		payload := resp.Data.InfoResultPayload
		if payload.UserDataVersion != 1 {
			t.Fatalf("UserDataVersion = %d, want 1", payload.UserDataVersion)
		}
		entry, ok := payload.UserData["RLinkProfileID"]
		if !ok || entry.Permission != "Public" || entry.Value != string(mustMarshal(t, u.GetId())) {
			t.Fatalf("unexpected RLinkProfileID: %+v", entry)
		}
	})

	t.Run("malformed JSON returns PlayFab 400 error", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/Client/GetPlayerCombinedInfo", strings.NewReader(`{invalid`))
		req.Header.Set("Content-Type", "application/json")
		req = withPlayfabContext(req, g, sess)
		rr := httptest.NewRecorder()
		GetPlayerCombinedInfo(rr, req)

		var resp struct {
			Code      int    `json:"code"`
			Status    string `json:"status"`
			ErrorCode int    `json:"errorCode"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal: %v body=%s", err, rr.Body.String())
		}
		if resp.Code != 400 || resp.Status != "BadRequest" {
			t.Fatalf("unexpected error response: %+v", resp)
		}
	})
}

func TestGetTimeFormatPreserved(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/Client/GetTime", strings.NewReader(`{}`))
	rr := httptest.NewRecorder()
	GetTime(rr, req)

	var resp struct {
		Code   int    `json:"code"`
		Status string `json:"status"`
		Data   struct {
			Time string `json:"Time"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v body=%s", err, rr.Body.String())
	}
	if resp.Code != 200 || resp.Status != "OK" {
		t.Fatalf("unexpected envelope: %+v", resp)
	}
	if !strings.HasSuffix(resp.Data.Time, "Z") {
		t.Fatalf("GetTime = %q, want Z suffix", resp.Data.Time)
	}
	if _, err := time.Parse(data.CustomTimeFormat, resp.Data.Time); err != nil {
		t.Fatalf("GetTime = %q is not valid CustomTimeFormat: %v", resp.Data.Time, err)
	}
}

func mustMarshal(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	return b
}

func TestLoginWithCustomIDNestsInfoResultPayload(t *testing.T) {
	// Issue #765: InfoResultPayload must be nested under its own key, not
	// flattened at the top level. The login payload has exactly UserInventory,
	// UserDataVersion, UserReadOnlyDataVersion and CharacterInventories -
	// no UserReadOnlyData and no UserData.
	resp := loginWithCustomIDResponse{
		InfoResultPayload: loginInfoResultPayload{
			UserInventory:           []any{},
			UserDataVersion:         0,
			UserReadOnlyDataVersion: 0,
			CharacterInventories:    []any{},
		},
	}
	data := mustMarshal(t, resp)
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	// InfoResultPayload must be present as a nested object.
	payload, ok := decoded["InfoResultPayload"].(map[string]any)
	if !ok {
		t.Fatalf("InfoResultPayload missing or not an object: %s", data)
	}
	// The payload must contain exactly the four expected fields.
	for _, field := range []string{"UserInventory", "UserDataVersion", "UserReadOnlyDataVersion", "CharacterInventories"} {
		if _, ok := payload[field]; !ok {
			t.Errorf("InfoResultPayload missing field %q: %s", field, data)
		}
	}
	// UserReadOnlyData and UserData must NOT be in the login payload.
	if _, ok := payload["UserReadOnlyData"]; ok {
		t.Errorf("InfoResultPayload must not contain UserReadOnlyData: %s", data)
	}
	if _, ok := payload["UserData"]; ok {
		t.Errorf("InfoResultPayload must not contain UserData: %s", data)
	}
	// The flattened fields must NOT appear at the top level.
	for _, field := range []string{"UserInventory", "UserDataVersion", "UserReadOnlyData", "UserReadOnlyDataVersion", "CharacterInventories"} {
		if _, ok := decoded[field]; ok {
			t.Errorf("field %q leaked to top level (flattened): %s", field, data)
		}
	}
}
