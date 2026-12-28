package challenge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/luskaner/ageServer/common/game"
	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/models"
)

type stubChallengeGame struct {
	models.Game
	title string
	users models.Users
}

func (g stubChallengeGame) Title() string       { return g.title }
func (g stubChallengeGame) Users() models.Users { return g.users }

type stubChallengeUsers struct {
	models.Users
	byUserID    map[int32]models.User
	byProfileID map[int32]models.User
}

func (u stubChallengeUsers) GetUserById(id int32) (models.User, bool) {
	user, ok := u.byUserID[id]
	return user, ok
}

func (u stubChallengeUsers) GetUserByProfileId(id int32) (models.User, bool) {
	user, ok := u.byProfileID[id]
	return user, ok
}

type stubChallengeUser struct {
	models.User
	progress *models.PersistentJsonData[*[]models.ChallengeProgress]
}

func (u stubChallengeUser) GetChallengeProgress() *models.PersistentJsonData[*[]models.ChallengeProgress] {
	return u.progress
}

func (u stubChallengeUser) GetOfficialData() *models.PersistentJsonData[*models.OfficialData] {
	return nil
}

func (u stubChallengeUser) GetPlatformUserID() uint64 { return 0 }

type stubChallengeSession struct {
	models.Session
	userID           int32
	clientLibVersion uint16
	official         bool
}

func (s stubChallengeSession) GetUserId() int32            { return s.userID }
func (s stubChallengeSession) GetClientLibVersion() uint16 { return s.clientLibVersion }
func (s stubChallengeSession) Official() bool              { return s.official }
func (s stubChallengeSession) SetOfficial(official bool)   {}

type memUserStore struct{}

func (memUserStore) Load() (map[string]models.StoredValue, error) {
	return map[string]models.StoredValue{}, nil
}
func (memUserStore) Put(string, models.StoredValue) error { return nil }

type staticProgressUpgrader struct {
	models.InitialUpgradableDefaultData[*[]models.ChallengeProgress]
	entries []models.ChallengeProgress
}

func (u staticProgressUpgrader) Default() *[]models.ChallengeProgress {
	cp := make([]models.ChallengeProgress, len(u.entries))
	copy(cp, u.entries)
	return &cp
}

func newTestChallengeProgress(t *testing.T, entries []models.ChallengeProgress) *models.PersistentJsonData[*[]models.ChallengeProgress] {
	t.Helper()
	store, err := models.NewPersistentStringMap(memUserStore{})
	if err != nil {
		t.Fatalf("NewPersistentStringMap: %v", err)
	}
	data, err := models.NewPersistentJsonData[*[]models.ChallengeProgress](store, "challengeProgress", &staticProgressUpgrader{entries: entries})
	if err != nil {
		t.Fatalf("NewPersistentJsonData: %v", err)
	}
	return data
}

func decodeChallengeResponseRows(t *testing.T, body []byte) [][]any {
	t.Helper()
	var resp []any
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatalf("unmarshal response %q: %v", string(body), err)
	}
	if len(resp) != 2 || resp[0] != float64(0) {
		t.Fatalf("unexpected response envelope: %#v", resp)
	}
	rawRows, ok := resp[1].([]any)
	if !ok {
		t.Fatalf("rows element is %T, want []any", resp[1])
	}
	rows := make([][]any, len(rawRows))
	for idx, raw := range rawRows {
		row, ok := raw.([]any)
		if !ok {
			t.Fatalf("row %d is %T, want []any", idx, raw)
		}
		rows[idx] = row
	}
	return rows
}

func TestGetChallengeProgressAoE3LayoutByClientLib(t *testing.T) {
	previousSafe := i.SafeConfigRuntime.Enabled
	previousAuth := i.Authentication
	i.SafeConfigRuntime.Enabled = i.SafeFalse
	i.Authentication = "disabled"
	t.Cleanup(func() {
		i.SafeConfigRuntime.Enabled = previousSafe
		i.Authentication = previousAuth
	})

	progress := newTestChallengeProgress(t, []models.ChallengeProgress{
		{
			"progressID": int64(7),
			models.ChallengeProgressFieldDefinitionID:      int64(561),
			models.ChallengeProgressFieldCompletionCount:   int64(1),
			models.ChallengeProgressFieldProgress:          int64(0),
			models.ChallengeProgressFieldExpiryTime:        nil,
			models.ChallengeProgressFieldLastCompletedTime: int64(1700000100),
			models.ChallengeProgressFieldAssignedTime:      int64(1700000000),
		},
	})
	user := stubChallengeUser{progress: progress}
	g := stubChallengeGame{
		title: game.AoE3,
		users: stubChallengeUsers{
			byUserID: map[int32]models.User{10: user},
		},
	}

	for _, tc := range []struct {
		name     string
		lib      uint16
		wantCols int
	}{
		{"lib162", 162, 6},
		{"lib194", 194, 7},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/game/challenge/getChallengeProgress", nil)
			ctx := context.WithValue(req.Context(), models.GameContextKey, models.Game(g))
			ctx = context.WithValue(ctx, "session", models.Session(stubChallengeSession{userID: 10, clientLibVersion: tc.lib}))
			req = req.WithContext(ctx)

			w := httptest.NewRecorder()
			GetChallengeProgress(w, req)

			rows := decodeChallengeResponseRows(t, w.Body.Bytes())
			if len(rows) != 1 || len(rows[0]) != tc.wantCols {
				t.Fatalf("AoE3 %s: got %d rows with %d cols, want 1 row with %d cols: %#v", tc.name, len(rows), len(rows[0]), tc.wantCols, rows)
			}
			if rows[0][2] != float64(1) {
				t.Fatalf("AoE3 %s: completionCount = %v, want 1", tc.name, rows[0][2])
			}
		})
	}
}

func TestGetChallengeProgressSafeAoE3Lib162UsesSixFields(t *testing.T) {
	previousSafe := i.SafeConfigRuntime.Enabled
	previousAuth := i.Authentication
	i.SafeConfigRuntime.Enabled = i.SafeTrue
	i.Authentication = "disabled"
	t.Cleanup(func() {
		i.SafeConfigRuntime.Enabled = previousSafe
		i.Authentication = previousAuth
	})

	progress := newTestChallengeProgress(t, []models.ChallengeProgress{
		{
			"progressID": int64(7),
			models.ChallengeProgressFieldDefinitionID:      int64(561),
			models.ChallengeProgressFieldCompletionCount:   int64(1),
			models.ChallengeProgressFieldProgress:          int64(0),
			models.ChallengeProgressFieldExpiryTime:        nil,
			models.ChallengeProgressFieldLastCompletedTime: int64(1700000100),
			models.ChallengeProgressFieldAssignedTime:      int64(1700000000),
		},
	})
	user := stubChallengeUser{progress: progress}
	g := stubChallengeGame{
		title: game.AoE3,
		users: stubChallengeUsers{
			byUserID: map[int32]models.User{10: user},
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/game/challenge/getChallengeProgress", nil)
	ctx := context.WithValue(req.Context(), models.GameContextKey, models.Game(g))
	ctx = context.WithValue(ctx, "session", models.Session(stubChallengeSession{userID: 10, clientLibVersion: 162}))
	req = req.WithContext(ctx)

	w := httptest.NewRecorder()
	GetChallengeProgress(w, req)

	rows := decodeChallengeResponseRows(t, w.Body.Bytes())
	if len(rows) != 1 || len(rows[0]) != 6 {
		t.Fatalf("safe AoE3 lib162: got %#v, want 1 row with 6 cols", rows)
	}
	if rows[0][2] != float64(0) || rows[0][3] != float64(0) || rows[0][5] != nil {
		t.Fatalf("safe AoE3 lib162 row is not pending: %#v", rows[0])
	}
}

func TestGetChallengeProgressByProfileIDRejectsAccountNamespace(t *testing.T) {
	progress := newTestChallengeProgress(t, []models.ChallengeProgress{{
		"progressID": int64(99),
		models.ChallengeProgressFieldDefinitionID:    int64(888),
		models.ChallengeProgressFieldCompletionCount: int64(1),
		models.ChallengeProgressFieldProgress:        int64(0),
		models.ChallengeProgressFieldAssignedTime:    int64(1700000050),
	}})
	const (
		profileNamespaceID int32 = 2002
		accountNamespaceID int32 = 4004
		statGroupID        int32 = 6006
	)
	// Deliberately distinct namespaces: only the profile namespace resolves.
	targetUser := stubChallengeUser{progress: progress}
	g := stubChallengeGame{
		title: game.AoE4,
		users: stubChallengeUsers{
			byUserID:    map[int32]models.User{profileNamespaceID: targetUser},
			byProfileID: map[int32]models.User{accountNamespaceID: targetUser},
		},
	}
	for _, tc := range []struct {
		name string
		id   int32
		want int
	}{
		{"profile namespace resolves", profileNamespaceID, 1},
		{"account namespace is rejected", accountNamespaceID, 0},
		{"stat group namespace is rejected", statGroupID, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet,
				"/game/challenge/getChallengeProgressByProfileID?profile_id="+strconv.FormatInt(int64(tc.id), 10), nil)
			ctx := context.WithValue(req.Context(), models.GameContextKey, models.Game(g))
			ctx = context.WithValue(ctx, "session", models.Session(stubChallengeSession{userID: 10, clientLibVersion: 200}))
			req = req.WithContext(ctx)
			w := httptest.NewRecorder()
			GetChallengeProgressByProfileID(w, req)
			rows := decodeChallengeResponseRows(t, w.Body.Bytes())
			if len(rows) != tc.want {
				t.Fatalf("profile_id=%d answered %d rows, want %d: %#v", tc.id, len(rows), tc.want, rows)
			}
		})
	}
}

func TestGetChallengeProgressByProfileIDUsesCallerLibraryAndPreservesProfileResolution(t *testing.T) {
	targetProgress := newTestChallengeProgress(t, []models.ChallengeProgress{
		{
			"progressID": int64(99),
			models.ChallengeProgressFieldDefinitionID:      int64(888),
			models.ChallengeProgressFieldCompletionCount:   int64(0),
			models.ChallengeProgressFieldProgress:          int64(2),
			models.ChallengeProgressFieldExpiryTime:        nil,
			models.ChallengeProgressFieldLastCompletedTime: nil,
			models.ChallengeProgressFieldAssignedTime:      int64(1700000050),
		},
	})
	targetUser := stubChallengeUser{progress: targetProgress}
	g := stubChallengeGame{
		title: game.AoE3,
		users: stubChallengeUsers{
			byUserID: map[int32]models.User{2002: targetUser},
		},
	}

	for _, tc := range []struct {
		name     string
		lib      uint16
		wantCols int
	}{
		{"caller_lib162", 162, 6},
		{"caller_lib194", 194, 7},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/game/challenge/getChallengeProgressByProfileID?profile_id=2002", nil)
			ctx := context.WithValue(req.Context(), models.GameContextKey, models.Game(g))
			ctx = context.WithValue(ctx, "session", models.Session(stubChallengeSession{userID: 10, clientLibVersion: tc.lib}))
			req = req.WithContext(ctx)

			w := httptest.NewRecorder()
			GetChallengeProgressByProfileID(w, req)

			rows := decodeChallengeResponseRows(t, w.Body.Bytes())
			if len(rows) != 1 || len(rows[0]) != tc.wantCols {
				t.Fatalf("AoE3 %s: got %#v, want 1 row with %d cols", tc.name, rows, tc.wantCols)
			}
			if rows[0][0] != float64(99) || rows[0][1] != float64(888) {
				t.Fatalf("profile resolution returned wrong progress record: %#v", rows[0])
			}
		})
	}
}
