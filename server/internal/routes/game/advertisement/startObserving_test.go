package advertisement

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/luskaner/ageServer/common/game"
	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/models"
	"github.com/luskaner/ageServer/server/internal/routes/game/advertisement/shared"
)

type observeTestSession struct {
	models.Session
	userID int32
}

func (s *observeTestSession) GetUserId() int32 { return s.userID }

type observeTestGame struct {
	models.Game
	ads models.Advertisements
	bs  models.BattleServers
}

func (g *observeTestGame) Advertisements() models.Advertisements { return g.ads }
func (g *observeTestGame) BattleServers() models.BattleServers   { return g.bs }
func (g *observeTestGame) Title() string                         { return game.AoE2 }

// observeTestBattleServers returns the battle server while Get succeeds.
// results holds one entry per Get call and repeats its last entry.
type observeTestBattleServers struct {
	models.BattleServers
	server  models.BattleServer
	results []bool
	calls   int
}

func (b *observeTestBattleServers) Get(string) (models.BattleServer, bool) {
	ok := true
	if len(b.results) > 0 {
		idx := b.calls
		if idx >= len(b.results) {
			idx = len(b.results) - 1
		}
		ok = b.results[idx]
	}
	b.calls++
	if !ok {
		return nil, false
	}
	return b.server, true
}

func (b *observeTestBattleServers) NewBattleServer(region string) models.BattleServer {
	server := (&models.MainBattleServers{}).NewBattleServer(region)
	server.SetIPv4("127.0.0.1")
	server.SetBsPort(27012)
	server.SetWebSocketPort(27112)
	return server
}

func newObserveTestBattleServer(region string) models.BattleServer {
	server := (&models.MainBattleServers{}).NewBattleServer(region)
	server.SetIPv4("127.0.0.1")
	server.SetBsPort(27012)
	server.SetWebSocketPort(27112)
	return server
}

type observeTestFixture struct {
	game models.Game
	adv  models.Advertisement
	bs   *observeTestBattleServers
}

func newObserveTestFixture(t *testing.T, bs *observeTestBattleServers, mutate func(*shared.AdvertisementHostRequest)) observeTestFixture {
	t.Helper()
	i.InitializeRng(42)
	if bs == nil {
		bs = &observeTestBattleServers{server: newObserveTestBattleServer("region-1")}
	}
	if bs.server == nil {
		bs.server = newObserveTestBattleServer("region-1")
	}
	ads := &models.MainAdvertisements{}
	ads.Initialize(nil, bs)
	hostReq := &shared.AdvertisementHostRequest{
		Id:                -1,
		AppBinaryChecksum: 101,
		DataChecksum:      202,
		ModName:           "mod",
		ModVersion:        "1.0",
		VersionFlags:      404,
		Party:             -1,
		Race:              1,
		Team:              0,
		ModDllFile:        "mod.dll",
		ModDllChecksum:    303,
		RelayRegion:       "region-1",
		HostId:            7,
		Observable:        true,
		MatchType:         5,
		State:             1,
	}
	if mutate != nil {
		mutate(hostReq)
	}
	adv := ads.Store(hostReq, false, game.AoE2)
	return observeTestFixture{
		game: &observeTestGame{ads: ads, bs: bs},
		adv:  adv,
		bs:   bs,
	}
}

func observeTestRequest(t *testing.T, g models.Game, advID int32, userID int32, overrides map[string]string) (*httptest.ResponseRecorder, i.A) {
	t.Helper()
	values := url.Values{}
	values.Set("advertisementid", strconv.FormatInt(int64(advID), 10))
	values.Set("appBinaryChecksum", "101")
	values.Set("dataChecksum", "202")
	values.Set("matchType_id", "5")
	values.Set("modDLLFile", "mod.dll")
	values.Set("modDLLChecksum", "303")
	values.Set("modName", "mod")
	values.Set("modVersion", "1.0")
	values.Set("versionFlags", "404")
	for key, value := range overrides {
		values.Set(key, value)
	}
	req := httptest.NewRequest(http.MethodPost, "/game/advertisement/startObserving", strings.NewReader(values.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	ctx := context.WithValue(req.Context(), models.GameContextKey, g)
	ctx = context.WithValue(ctx, "session", models.Session(&observeTestSession{userID: userID}))
	req = req.WithContext(ctx)
	w := httptest.NewRecorder()
	StartObserving(w, req)
	var response i.A
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatalf("startObserving must write exactly one JSON document: %v (%q)", err, w.Body.String())
	}
	if len(response) == 0 {
		t.Fatalf("startObserving answer is empty: %q", w.Body.String())
	}
	return w, response
}

func observeTestObserverCount(t *testing.T, f observeTestFixture) int {
	t.Helper()
	var count int
	f.game.Advertisements().WithReadLock(f.adv.GetId(), func() {
		community, _ := f.adv.EncodeCommunity()
		count = community.ObserverNum
	})
	return count
}

func assertObserveTestRejected(t *testing.T, f observeTestFixture, response i.A, wantCalls int) {
	t.Helper()
	if response[0] != float64(2) {
		t.Fatalf("startObserving answer = %#v, want error code 2", response)
	}
	if count := observeTestObserverCount(t, f); count != 0 {
		t.Fatalf("observer count = %d, want 0 after rejection", count)
	}
	if f.bs.calls != wantCalls {
		t.Fatalf("battle server Get calls = %d, want %d", f.bs.calls, wantCalls)
	}
}

func TestStartObservingAcceptsCompatibleMatch(t *testing.T) {
	f := newObserveTestFixture(t, nil, nil)
	_, response := observeTestRequest(t, f.game, f.adv.GetId(), 42, nil)
	if response[0] != float64(0) {
		t.Fatalf("startObserving answer = %#v, want 0", response)
	}
	if count := observeTestObserverCount(t, f); count != 1 {
		t.Fatalf("observer count = %d, want 1", count)
	}
	if f.bs.calls != 2 {
		t.Fatalf("battle server Get calls = %d, want 2", f.bs.calls)
	}
}

func TestStartObservingAcceptsMissingMatchType(t *testing.T) {
	// AoE3 does not send the match type; a nil value must not reject.
	f := newObserveTestFixture(t, nil, nil)
	values := url.Values{}
	values.Set("advertisementid", strconv.FormatInt(int64(f.adv.GetId()), 10))
	values.Set("appBinaryChecksum", "101")
	values.Set("dataChecksum", "202")
	values.Set("modDLLFile", "mod.dll")
	values.Set("modDLLChecksum", "303")
	values.Set("modName", "mod")
	values.Set("modVersion", "1.0")
	values.Set("versionFlags", "404")
	req := httptest.NewRequest(http.MethodPost, "/game/advertisement/startObserving", strings.NewReader(values.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	ctx := context.WithValue(req.Context(), models.GameContextKey, f.game)
	ctx = context.WithValue(ctx, "session", models.Session(&observeTestSession{userID: 42}))
	req = req.WithContext(ctx)
	w := httptest.NewRecorder()
	StartObserving(w, req)
	var response i.A
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatalf("startObserving must write exactly one JSON document: %v (%q)", err, w.Body.String())
	}
	if len(response) == 0 || response[0] != float64(0) {
		t.Fatalf("startObserving answer = %#v, want 0", response)
	}
	if count := observeTestObserverCount(t, f); count != 1 {
		t.Fatalf("observer count = %d, want 1", count)
	}
}

func TestStartObservingRejectsEachSingleCompatibilityMismatch(t *testing.T) {
	cases := []struct {
		name      string
		overrides map[string]string
	}{
		{"app binary checksum", map[string]string{"appBinaryChecksum": "999"}},
		{"data checksum", map[string]string{"dataChecksum": "999"}},
		{"match type", map[string]string{"matchType_id": "999"}},
		{"mod dll file", map[string]string{"modDLLFile": "other.dll"}},
		{"mod dll checksum", map[string]string{"modDLLChecksum": "999"}},
		{"mod name", map[string]string{"modName": "other"}},
		{"mod version", map[string]string{"modVersion": "2.0"}},
		{"version flags", map[string]string{"versionFlags": "999"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newObserveTestFixture(t, nil, nil)
			_, response := observeTestRequest(t, f.game, f.adv.GetId(), 42, tc.overrides)
			assertObserveTestRejected(t, f, response, 1)
		})
	}
}

func TestStartObservingRejectsMultipleCompatibilityMismatchesOnce(t *testing.T) {
	f := newObserveTestFixture(t, nil, nil)
	_, response := observeTestRequest(t, f.game, f.adv.GetId(), 42, map[string]string{
		"appBinaryChecksum": "999",
		"dataChecksum":      "998",
		"matchType_id":      "997",
		"modDLLFile":        "other.dll",
		"modDLLChecksum":    "996",
		"modName":           "other",
		"modVersion":        "2.0",
		"versionFlags":      "995",
	})
	assertObserveTestRejected(t, f, response, 1)
}

func TestStartObservingRejectsUnobservableOrLobbyState(t *testing.T) {
	t.Run("observers disabled", func(t *testing.T) {
		f := newObserveTestFixture(t, nil, func(req *shared.AdvertisementHostRequest) {
			req.Observable = false
		})
		_, response := observeTestRequest(t, f.game, f.adv.GetId(), 42, nil)
		assertObserveTestRejected(t, f, response, 1)
	})
	t.Run("joinable lobby", func(t *testing.T) {
		f := newObserveTestFixture(t, nil, func(req *shared.AdvertisementHostRequest) {
			req.State = 0
			req.Joinable = true
			req.Visible = false
		})
		_, response := observeTestRequest(t, f.game, f.adv.GetId(), 42, nil)
		assertObserveTestRejected(t, f, response, 1)
	})
	t.Run("visible lobby", func(t *testing.T) {
		f := newObserveTestFixture(t, nil, func(req *shared.AdvertisementHostRequest) {
			req.State = 0
			req.Joinable = false
			req.Visible = true
		})
		_, response := observeTestRequest(t, f.game, f.adv.GetId(), 42, nil)
		assertObserveTestRejected(t, f, response, 1)
	})
	t.Run("requester is a peer", func(t *testing.T) {
		f := newObserveTestFixture(t, nil, nil)
		f.game.Advertisements().WithWriteLock(f.adv.GetId(), func() {
			if peer := f.game.Advertisements().UnsafeNewPeer(f.adv.GetId(), f.adv.GetIp(), 42, 9, -1, 1, 0); peer == nil {
				t.Fatalf("could not add peer")
			}
		})
		_, response := observeTestRequest(t, f.game, f.adv.GetId(), 42, nil)
		assertObserveTestRejected(t, f, response, 1)
	})
}

func TestStartObservingRejectsMissingBattleServer(t *testing.T) {
	t.Run("missing before first lock", func(t *testing.T) {
		bs := &observeTestBattleServers{
			server:  newObserveTestBattleServer("region-1"),
			results: []bool{false},
		}
		f := newObserveTestFixture(t, bs, nil)
		_, response := observeTestRequest(t, f.game, f.adv.GetId(), 42, nil)
		assertObserveTestRejected(t, f, response, 1)
	})
	t.Run("disappears before second lock", func(t *testing.T) {
		bs := &observeTestBattleServers{
			server:  newObserveTestBattleServer("region-1"),
			results: []bool{true, false},
		}
		f := newObserveTestFixture(t, bs, nil)
		_, response := observeTestRequest(t, f.game, f.adv.GetId(), 42, nil)
		assertObserveTestRejected(t, f, response, 2)
	})
}

func TestStartObservingBindsWithPartySessionIDSentinel(t *testing.T) {
	// Issue #759: 16/17 captured requests carry the sentinel value -1.
	// The field must be bound without affecting the accept/reject decision.
	f := newObserveTestFixture(t, nil, nil)
	_, response := observeTestRequest(t, f.game, f.adv.GetId(), 42, map[string]string{
		"withPartySessionID": "-1",
	})
	if response[0] != float64(0) {
		t.Fatalf("startObserving with sentinel withPartySessionID = %#v, want 0", response)
	}
	if count := observeTestObserverCount(t, f); count != 1 {
		t.Fatalf("observer count = %d, want 1", count)
	}
}

func TestStartObservingBindsWithPartySessionIDNonSentinel(t *testing.T) {
	// Issue #759: one AoE4 capture carries a non-sentinel party session ID
	// and still returns 0. The value is bound but not yet used for filtering
	// or authorization; that requires an ID-linked party flow.
	f := newObserveTestFixture(t, nil, nil)
	_, response := observeTestRequest(t, f.game, f.adv.GetId(), 42, map[string]string{
		"withPartySessionID": "12345678901234567",
	})
	if response[0] != float64(0) {
		t.Fatalf("startObserving with non-sentinel withPartySessionID = %#v, want 0", response)
	}
	if count := observeTestObserverCount(t, f); count != 1 {
		t.Fatalf("observer count = %d, want 1", count)
	}
}

func TestStartObservingWithoutWithPartySessionID(t *testing.T) {
	// Backward compatibility: requests without withPartySessionID must still succeed.
	f := newObserveTestFixture(t, nil, nil)
	_, response := observeTestRequest(t, f.game, f.adv.GetId(), 42, nil)
	if response[0] != float64(0) {
		t.Fatalf("startObserving without withPartySessionID = %#v, want 0", response)
	}
	if count := observeTestObserverCount(t, f); count != 1 {
		t.Fatalf("observer count = %d, want 1", count)
	}
}

func TestStartObservingWithPartySessionIDDoesNotOverrideRejection(t *testing.T) {
	// withPartySessionID is bound but must not bypass compatibility checks.
	f := newObserveTestFixture(t, nil, nil)
	_, response := observeTestRequest(t, f.game, f.adv.GetId(), 42, map[string]string{
		"withPartySessionID": "12345678901234567",
		"appBinaryChecksum":  "999",
	})
	assertObserveTestRejected(t, f, response, 1)
}
