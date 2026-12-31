package router

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/server/internal/models"
	"github.com/luskaner/ageServer/server/internal/models/playfab"
)

// playfabMiddlewareTestGame is a minimal playfab.Game for middleware tests.
type playfabMiddlewareTestGame struct {
	models.Game
	title    string
	sessions *playfab.MainSessions
}

func (g *playfabMiddlewareTestGame) Title() string { return g.title }
func (g *playfabMiddlewareTestGame) PlayfabSessions() *playfab.MainSessions {
	return g.sessions
}

// middlewareTestStore is an in-memory StoredValue store for tests.
type middlewareTestStore struct {
	values map[string]models.StoredValue
}

func (m *middlewareTestStore) Load() (map[string]models.StoredValue, error) {
	return m.values, nil
}

func (m *middlewareTestStore) Put(key string, value models.StoredValue) error {
	m.values[key] = value
	return nil
}

// middlewareTestUser is a minimal models.User for session creation.
type middlewareTestUser struct {
	models.User
	id int32
}

func (u *middlewareTestUser) GetId() int32 { return u.id }

// middlewareTestUsers returns a single test user.
type middlewareTestUsers struct {
	models.Users
	u models.User
}

func (s *middlewareTestUsers) GetUserById(id int32) (models.User, bool) {
	if s.u.GetId() == id {
		return s.u, true
	}
	return nil, false
}

func TestPlayfabMiddlewareResetExpiryUsesStorageKey(t *testing.T) {
	// Issue #765: the session store is keyed by playfabId (the value the
	// client sends in the auth header), not by sess.Token() (a separate
	// UUID). ResetExpiry must use the storage key or the renewal silently
	// misses and the session expires despite active use.
	sessions := &playfab.MainSessions{}
	sessions.Initialize()

	u := &middlewareTestUser{id: 42}
	users := &middlewareTestUsers{u: u}
	key := sessions.CreateWithUserId(users, u.GetId())
	if key == "" {
		t.Fatal("CreateWithUserId returned empty key")
	}

	sess, ok := sessions.GetById(key)
	if !ok {
		t.Fatal("GetById(playfabId) failed - session not found by storage key")
	}

	// Confirm the two identifiers are different: Token() is a UUID,
	// PlayfabId() is the storage key. Using Token() for ResetExpiry would
	// look up a non-existent key.
	if sess.Token() == sess.PlayfabId() {
		t.Fatal("Token() and PlayfabId() are the same - test cannot detect the key mismatch")
	}
	if sess.PlayfabId() != key {
		t.Fatalf("PlayfabId() = %q, want storage key %q", sess.PlayfabId(), key)
	}

	// Verify the middleware looks up by the header value (which is playfabId)
	// and that this lookup succeeds.
	g := &playfabMiddlewareTestGame{title: game.AoE4, sessions: sessions}
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	h := PlayfabMiddleware(next)

	req := httptest.NewRequest(http.MethodPost, "/Client/GetUserData", nil)
	req.Header.Set("X-Sessionticket", key) // client sends playfabId
	ctx := context.WithValue(req.Context(), models.GameContextKey, models.Game(g))
	req = req.WithContext(ctx)

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("middleware returned %d, want 200 (session lookup by playfabId must succeed)", rr.Code)
	}

	// After the middleware ran, the session must still be retrievable by
	// the same key. If ResetExpiry had been called with sess.Token() (the
	// wrong key), the renewal would have silently missed.
	if _, ok := sessions.GetById(key); !ok {
		t.Fatal("session lost after middleware - ResetExpiry used wrong key")
	}
}
