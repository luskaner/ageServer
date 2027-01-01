package Client

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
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
	users    models.Users
}

func (s *stubGame) Title() string {
	return s.title
}

func (s *stubGame) PlayfabSessions() *playfab.MainSessions {
	return s.sessions
}

func (s *stubGame) Users() models.Users {
	return s.users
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

// noUsers is a Users stub that finds nobody, for the unknown-user login paths
// (issue #765).
type noUsers struct{ models.Users }

func (noUsers) GetUserById(int32) (models.User, bool) { return nil, false }

func (noUsers) GetUserByPlatformUserId(bool, uint64) (models.User, bool) { return nil, false }

// validTicketHex builds the minimal plaintext ticket layout ParseSteamIDHex
// accepts: ownership length, version, steamID.
func validTicketHex(steamID uint64) string {
	buf := make([]byte, 16)
	binary.LittleEndian.PutUint32(buf[0:4], 16)
	binary.LittleEndian.PutUint32(buf[4:8], 1)
	binary.LittleEndian.PutUint64(buf[8:16], steamID)
	return hex.EncodeToString(buf)
}

func postLogin(t *testing.T, handler func(http.ResponseWriter, *http.Request), g models.Game, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/Client/Login", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = withPlayfabContext(req, g, nil)
	rr := httptest.NewRecorder()
	handler(rr, req)
	return rr
}

// TestLoginWithSteamInvalidTicket guards issue #765: an unparseable ticket
// answers the official HTTP 400 / errorCode 1010 / InvalidSteamTicket shape,
// written exactly once.
func TestLoginWithSteamInvalidTicket(t *testing.T) {
	sessions := &playfab.MainSessions{}
	sessions.Initialize()
	g := &stubGame{title: game.AoE4, sessions: sessions, users: noUsers{}}
	rr := postLogin(t, LoginWithSteam, g, `{"SteamTicket":"not-hex-at-all"}`)
	var resp struct {
		Code      int32  `json:"code"`
		ErrorCode int32  `json:"errorCode"`
		Error     string `json:"error"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v body=%s", err, rr.Body.String())
	}
	if resp.Code != 400 || resp.ErrorCode != 1010 || resp.Error != "InvalidSteamTicket" {
		t.Fatalf("invalid ticket = code %d errorCode %d error %q, want 400/1010/InvalidSteamTicket (body %s)",
			resp.Code, resp.ErrorCode, resp.Error, rr.Body.String())
	}
	if strings.Count(rr.Body.String(), "errorCode") != 1 {
		t.Fatalf("the error body was written more than once: %s", rr.Body.String())
	}
}

// TestLoginWithSteamUnknownUser guards issue #765: a well-formed ticket of a
// user the server does not know must not produce a 200 with empty ids.
func TestLoginWithSteamUnknownUser(t *testing.T) {
	sessions := &playfab.MainSessions{}
	sessions.Initialize()
	g := &stubGame{title: game.AoE4, sessions: sessions, users: noUsers{}}
	body, err := json.Marshal(map[string]string{"SteamTicket": validTicketHex(76561198099999999)})
	if err != nil {
		t.Fatal(err)
	}
	rr := postLogin(t, LoginWithSteam, g, string(body))
	var resp struct {
		Code      int32 `json:"code"`
		ErrorCode int32 `json:"errorCode"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v body=%s", err, rr.Body.String())
	}
	if resp.Code != 400 {
		t.Fatalf("unknown user = code %d, want 400 (body %s)", resp.Code, rr.Body.String())
	}
	if strings.Contains(rr.Body.String(), "SessionTicket") {
		t.Fatalf("unknown user got a login payload with (empty) ids: %s", rr.Body.String())
	}
}

// TestLoginWithCustomIDUnknownUser guards issue #765 on the CustomID path: an
// id that parses but names no user answers 400, not a 200 with empty ids.
func TestLoginWithCustomIDUnknownUser(t *testing.T) {
	sessions := &playfab.MainSessions{}
	sessions.Initialize()
	g := &stubGame{title: game.AoE4, sessions: sessions, users: noUsers{}}
	rr := postLogin(t, LoginWithCustomID, g, `{"CustomId":"12345"}`)
	var resp struct {
		Code int32 `json:"code"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v body=%s", err, rr.Body.String())
	}
	if resp.Code != 400 {
		t.Fatalf("unknown CustomID = code %d, want 400 (body %s)", resp.Code, rr.Body.String())
	}
	if strings.Contains(rr.Body.String(), "SessionTicket") {
		t.Fatalf("unknown CustomID got a login payload with (empty) ids: %s", rr.Body.String())
	}
}

// TestLoginWithCustomIDSuccessKeepsIds is the regression counterpart: a known
// user still gets a 200 whose SessionTicket, PlayFabId and EntityToken are
// non-empty and agree with each other.
func TestLoginWithCustomIDSuccessKeepsIds(t *testing.T) {
	store := &mapStore{values: map[string]models.StoredValue{}}
	persistentMap, err := models.NewPersistentStringMap(store)
	if err != nil {
		t.Fatalf("NewPersistentStringMap: %v", err)
	}
	mu := &models.MainUsers{}
	mu.Initialize()
	u := mu.Generate(game.AoE4, persistentMap, nil, nil, "/steam/2", false, 76561198000000002, "aoe4Player")
	users := &singleUserUsers{Users: mu, u: u}
	sessions := &playfab.MainSessions{}
	sessions.Initialize()
	g := &stubGame{title: game.AoE4, sessions: sessions, users: users}

	body, err := json.Marshal(map[string]string{"CustomId": strconv.FormatInt(int64(u.GetId()), 10)})
	if err != nil {
		t.Fatal(err)
	}
	rr := postLogin(t, LoginWithCustomID, g, string(body))
	var resp struct {
		Code int32 `json:"code"`
		Data struct {
			SessionTicket string `json:"SessionTicket"`
			PlayFabId     string `json:"PlayFabId"`
			EntityToken   struct {
				EntityToken string `json:"EntityToken"`
			} `json:"EntityToken"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v body=%s", err, rr.Body.String())
	}
	if resp.Code != 200 {
		t.Fatalf("known user = code %d, want 200 (body %s)", resp.Code, rr.Body.String())
	}
	if resp.Data.SessionTicket == "" || resp.Data.PlayFabId == "" || resp.Data.EntityToken.EntityToken == "" {
		t.Fatalf("known user got empty ids: %+v (body %s)", resp.Data, rr.Body.String())
	}
}

// TestLoginContractLanDeviations pins the intentional LAN login contract
// (issue #765, maintainer decision): the identity quirks are a documented
// design deviation from the official captures, not an oversight. If any of
// these assertions change, the api_spec.yml deviations sections must change
// with them.
func TestLoginContractLanDeviations(t *testing.T) {
	store := &mapStore{values: map[string]models.StoredValue{}}
	persistentMap, err := models.NewPersistentStringMap(store)
	if err != nil {
		t.Fatalf("NewPersistentStringMap: %v", err)
	}
	mu := &models.MainUsers{}
	mu.Initialize()
	u := mu.Generate(game.AoE4, persistentMap, nil, nil, "/steam/2", false, 76561198000000002, "aoe4Player")
	users := &singleUserUsers{Users: mu, u: u}
	sessions := &playfab.MainSessions{}
	sessions.Initialize()
	g := &stubGame{title: game.AoE4, sessions: sessions, users: users}

	body, err := json.Marshal(map[string]string{"CustomId": strconv.FormatInt(int64(u.GetId()), 10)})
	if err != nil {
		t.Fatal(err)
	}
	rr := postLogin(t, LoginWithCustomID, g, string(body))
	var resp struct {
		Code int32 `json:"code"`
		Data struct {
			SessionTicket string `json:"SessionTicket"`
			PlayFabId     string `json:"PlayFabId"`
			NewlyCreated  bool   `json:"NewlyCreated"`
			LastLoginTime string `json:"LastLoginTime"`
			EntityToken   struct {
				EntityToken     string `json:"EntityToken"`
				TokenExpiration string `json:"TokenExpiration"`
				Entity          struct {
					Id string `json:"Id"`
				} `json:"Entity"`
			} `json:"EntityToken"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v body=%s", err, rr.Body.String())
	}
	if resp.Code != 200 {
		t.Fatalf("code = %d, want 200 (body %s)", resp.Code, rr.Body.String())
	}
	if !resp.Data.NewlyCreated {
		t.Error("NewlyCreated must stay true (LAN contract, issue #765)")
	}
	if resp.Data.SessionTicket != resp.Data.PlayFabId || resp.Data.SessionTicket != resp.Data.EntityToken.EntityToken {
		t.Errorf("SessionTicket, PlayFabId and EntityToken must carry the same local id (LAN contract): %q / %q / %q",
			resp.Data.SessionTicket, resp.Data.PlayFabId, resp.Data.EntityToken.EntityToken)
	}
	if len(resp.Data.EntityToken.Entity.Id) != 36 {
		t.Errorf("Entity.Id = %q, want a 36-character UUID (LAN contract)", resp.Data.EntityToken.Entity.Id)
	}
	if resp.Data.LastLoginTime != "2025-11-12T03:34:00.000Z" {
		t.Errorf("LastLoginTime = %q, want the constant (LAN contract)", resp.Data.LastLoginTime)
	}
	if _, err := time.Parse("2006-01-02T15:04:05.000Z", resp.Data.EntityToken.TokenExpiration); err != nil {
		t.Errorf("TokenExpiration = %q, want the fixed millisecond format (LAN contract): %v",
			resp.Data.EntityToken.TokenExpiration, err)
	}
}
