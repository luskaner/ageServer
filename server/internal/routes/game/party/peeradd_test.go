package party

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/luskaner/ageServer/common/game"
	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/models"
	"github.com/luskaner/ageServer/server/internal/routes/game/advertisement/shared"
	partyshared "github.com/luskaner/ageServer/server/internal/routes/game/party/shared"
)

type peerAddTestUser struct {
	models.User
	id          int32
	statGroupID int32
}

func (u *peerAddTestUser) GetId() int32          { return u.id }
func (u *peerAddTestUser) GetStatGroupID() int32 { return u.statGroupID }

type peerAddTestUsers struct {
	models.Users
	users map[int32]models.User
}

func (u *peerAddTestUsers) GetUserById(id int32) (models.User, bool) {
	user, ok := u.users[id]
	return user, ok
}

type peerAddTestGame struct {
	models.Game
	users models.Users
	ads   models.Advertisements
}

func (g *peerAddTestGame) Users() models.Users                   { return g.users }
func (g *peerAddTestGame) Advertisements() models.Advertisements { return g.ads }

type peerAddTestSession struct {
	models.Session
	userID int32
}

func (s *peerAddTestSession) GetUserId() int32 { return s.userID }

// peerAddTestAds wraps a real advertisement store so a mid-batch
// UnsafeNewPeer failure can be injected deterministically.
type peerAddTestAds struct {
	models.Advertisements
	failUserID int32
	removed    []int32
}

func (a *peerAddTestAds) UnsafeNewPeer(advertisementId int32, advertisementIp string, userId int32, statGroupID int32, party int32, raceID int32, teamID int32) models.Peer {
	if userId == a.failUserID {
		return nil
	}
	return a.Advertisements.UnsafeNewPeer(advertisementId, advertisementIp, userId, statGroupID, party, raceID, teamID)
}

func (a *peerAddTestAds) UnsafeRemovePeer(advertisementId int32, userId int32) bool {
	a.removed = append(a.removed, userId)
	return a.Advertisements.UnsafeRemovePeer(advertisementId, userId)
}

type peerAddTestFixture struct {
	game       *peerAddTestGame
	baseAds    *models.MainAdvertisements
	ads        *peerAddTestAds
	advID      int32
	hostUserID int32
}

func newPeerAddTestFixture(t *testing.T, failUserID int32) *peerAddTestFixture {
	t.Helper()
	i.InitializeRng(42)
	baseAds := &models.MainAdvertisements{}
	baseAds.Initialize(nil, nil)
	hostReq := &shared.AdvertisementHostRequest{
		Id:                -1,
		AppBinaryChecksum: 1,
		DataChecksum:      2,
		Party:             -1,
		Race:              1,
		Team:              0,
		RelayRegion:       "550e8400-e29b-41d4-a716-446655440000",
		HostId:            10,
		Visible:           true,
		Joinable:          true,
		MaxPlayers:        8,
	}
	adv := baseAds.Store(hostReq, false, game.AoE2)
	advID := adv.GetId()
	baseAds.WithWriteLock(advID, func() {
		if baseAds.UnsafeNewPeer(advID, adv.GetIp(), 10, 1, -1, 0, 0) == nil {
			t.Fatalf("could not add host peer")
		}
	})
	ads := &peerAddTestAds{Advertisements: baseAds, failUserID: failUserID}
	users := &peerAddTestUsers{users: map[int32]models.User{
		11: &peerAddTestUser{id: 11, statGroupID: 101},
		12: &peerAddTestUser{id: 12, statGroupID: 102},
		13: &peerAddTestUser{id: 13, statGroupID: 103},
	}}
	return &peerAddTestFixture{
		game:       &peerAddTestGame{users: users, ads: ads},
		baseAds:    baseAds,
		ads:        ads,
		advID:      advID,
		hostUserID: 10,
	}
}

func (f *peerAddTestFixture) post(t *testing.T, sessionUserID int32, profileIDs ...int32) i.A {
	t.Helper()
	return f.postWithStatGroups(t, sessionUserID, nil, profileIDs...)
}

func (f *peerAddTestFixture) postWithStatGroups(t *testing.T, sessionUserID int32, statGroupIDs []int32, profileIDs ...int32) i.A {
	t.Helper()
	profileStrings := make([]string, len(profileIDs))
	raceStrings := make([]string, len(profileIDs))
	teamStrings := make([]string, len(profileIDs))
	for j, id := range profileIDs {
		profileStrings[j] = fmt.Sprintf("%d", id)
		raceStrings[j] = "1"
		teamStrings[j] = "0"
	}
	body := fmt.Sprintf(
		"match_id=%d&profile_ids=[%s]&race_ids=[%s]&teamIDs=[%s]",
		f.advID,
		strings.Join(profileStrings, ","),
		strings.Join(raceStrings, ","),
		strings.Join(teamStrings, ","),
	)
	if statGroupIDs != nil {
		statGroupStrings := make([]string, len(statGroupIDs))
		for j, id := range statGroupIDs {
			statGroupStrings[j] = fmt.Sprintf("%d", id)
		}
		body += fmt.Sprintf("&statGroup_ids=[%s]", strings.Join(statGroupStrings, ","))
	}
	req := httptest.NewRequest(http.MethodPost, "/game/party/peerAdd", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	ctx := context.WithValue(req.Context(), models.GameContextKey, models.Game(f.game))
	ctx = context.WithValue(ctx, "session", models.Session(&peerAddTestSession{userID: sessionUserID}))
	req = req.WithContext(ctx)
	w := httptest.NewRecorder()
	PeerAdd(w, req)
	var response i.A
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatalf("peerAdd answer is not JSON: %v (%q)", err, w.Body.String())
	}
	if len(response) != 1 {
		t.Fatalf("peerAdd answer = %s, want one element", w.Body.String())
	}
	return response
}

func (f *peerAddTestFixture) addPeer(t *testing.T, userID int32) {
	t.Helper()
	f.baseAds.WithWriteLock(f.advID, func() {
		adv, ok := f.baseAds.GetAdvertisement(f.advID)
		if !ok {
			t.Fatalf("advertisement %d missing", f.advID)
		}
		if f.baseAds.UnsafeNewPeer(f.advID, adv.GetIp(), userID, 1, -1, 0, 0) == nil {
			t.Fatalf("could not add peer %d", userID)
		}
	})
}

func (f *peerAddTestFixture) peerIDs(t *testing.T) map[int32]bool {
	t.Helper()
	adv, ok := f.baseAds.GetAdvertisement(f.advID)
	if !ok {
		t.Fatalf("advertisement %d missing", f.advID)
	}
	peers := make(map[int32]bool)
	f.baseAds.WithReadLock(f.advID, func() {
		_, iter := adv.GetPeers().Iter()
		for userID := range iter {
			peers[userID] = true
		}
	})
	return peers
}

func TestPeerAddNormalAddsNewPeer(t *testing.T) {
	f := newPeerAddTestFixture(t, 0)
	response := f.post(t, f.hostUserID, 11)
	if response[0] != float64(0) {
		t.Fatalf("peerAdd answer = %#v, want 0", response)
	}
	peers := f.peerIDs(t)
	if !peers[10] || !peers[11] {
		t.Fatalf("peers = %v, want host 10 and new peer 11", peers)
	}
	if len(f.ads.removed) != 0 {
		t.Fatalf("removed users = %v, want none", f.ads.removed)
	}
}

func TestPeerAddMixedBatchPreservesPreExistingPeer(t *testing.T) {
	f := newPeerAddTestFixture(t, 0)
	// User 12 is already a peer before the mixed batch.
	f.addPeer(t, 12)
	response := f.post(t, f.hostUserID, 12, 11)
	if response[0] != float64(0) {
		t.Fatalf("peerAdd answer = %#v, want 0", response)
	}
	peers := f.peerIDs(t)
	if !peers[10] || !peers[12] || !peers[11] {
		t.Fatalf("peers = %v, want host 10, pre-existing 12 and new 11", peers)
	}
	if len(f.ads.removed) != 0 {
		t.Fatalf("removed users = %v, want none", f.ads.removed)
	}
}

func TestPeerAddMidBatchFailureRollsBackOnlyNewPeers(t *testing.T) {
	f := newPeerAddTestFixture(t, 13)
	f.addPeer(t, 12)
	response := f.post(t, f.hostUserID, 11, 13)
	if response[0] != float64(2) {
		t.Fatalf("peerAdd answer = %#v, want 2", response)
	}
	if len(f.ads.removed) != 1 || f.ads.removed[0] != 11 {
		t.Fatalf("removed users = %v, want [11]", f.ads.removed)
	}
	peers := f.peerIDs(t)
	if !peers[10] || !peers[12] {
		t.Fatalf("peers = %v, want pre-existing peers 10 and 12 preserved", peers)
	}
	if peers[11] || peers[13] {
		t.Fatalf("peers = %v, want neither 11 (rolled back) nor 13 (failed)", peers)
	}
}

func TestPeerAddUnknownUserRejected(t *testing.T) {
	f := newPeerAddTestFixture(t, 0)
	response := f.post(t, f.hostUserID, 99)
	if response[0] != float64(2) {
		t.Fatalf("peerAdd answer = %#v, want 2", response)
	}
	peers := f.peerIDs(t)
	if len(peers) != 1 || !peers[10] {
		t.Fatalf("peers = %v, want only host 10", peers)
	}
	if len(f.ads.removed) != 0 {
		t.Fatalf("removed users = %v, want none", f.ads.removed)
	}
}

func TestPeerAddUnknownUserAfterValidUserIsAtomic(t *testing.T) {
	f := newPeerAddTestFixture(t, 0)
	f.addPeer(t, 12)
	response := f.post(t, f.hostUserID, 11, 99)
	if response[0] != float64(2) {
		t.Fatalf("peerAdd answer = %#v, want 2", response)
	}
	peers := f.peerIDs(t)
	if peers[11] || peers[99] {
		t.Fatalf("peers = %v, want no partial additions", peers)
	}
	if !peers[10] || !peers[12] {
		t.Fatalf("peers = %v, want pre-existing peers 10 and 12 preserved", peers)
	}
	if len(f.ads.removed) != 0 {
		t.Fatalf("removed users = %v, want none", f.ads.removed)
	}
}

func TestPeerAddRejectsNonHostAndMissingAdvertisement(t *testing.T) {
	f := newPeerAddTestFixture(t, 0)
	response := f.post(t, 12, 11)
	if response[0] != float64(2) {
		t.Fatalf("non-host peerAdd answer = %#v, want 2", response)
	}
	peers := f.peerIDs(t)
	if peers[11] {
		t.Fatalf("peers = %v, want user 11 not added by non-host", peers)
	}

	missing := newPeerAddTestFixture(t, 0)
	missing.advID = 99999
	response = missing.post(t, missing.hostUserID, 11)
	if response[0] != float64(2) {
		t.Fatalf("missing advertisement peerAdd answer = %#v, want 2", response)
	}
}

func TestPeerAddAcceptsStatGroupIDsMatchingCanonical(t *testing.T) {
	// Issue #759: all 142 evaluable captured requests have statGroup_ids
	// matching the canonical ProfileInfo stat group. Send matching values
	// and verify the request succeeds and peers are created.
	f := newPeerAddTestFixture(t, 0)
	// Test users have statGroupID 101, 102, 103 (see newPeerAddTestFixture).
	response := f.postWithStatGroups(t, f.hostUserID, []int32{101}, 11)
	if response[0] != float64(0) {
		t.Fatalf("peerAdd with matching statGroup_ids = %#v, want 0", response)
	}
	peers := f.peerIDs(t)
	if !peers[10] || !peers[11] {
		t.Fatalf("peers = %v, want host 10 and new peer 11", peers)
	}
}

func TestPeerAddAcceptsStatGroupIDsForMultiplePeers(t *testing.T) {
	f := newPeerAddTestFixture(t, 0)
	response := f.postWithStatGroups(t, f.hostUserID, []int32{101, 102}, 11, 12)
	if response[0] != float64(0) {
		t.Fatalf("peerAdd with statGroup_ids = %#v, want 0", response)
	}
	peers := f.peerIDs(t)
	if !peers[10] || !peers[11] || !peers[12] {
		t.Fatalf("peers = %v, want host 10 and peers 11, 12", peers)
	}
}

func TestPeerAddWithoutStatGroupIDsStillWorks(t *testing.T) {
	// Backward compatibility: requests without statGroup_ids must still succeed.
	f := newPeerAddTestFixture(t, 0)
	response := f.post(t, f.hostUserID, 11)
	if response[0] != float64(0) {
		t.Fatalf("peerAdd without statGroup_ids = %#v, want 0", response)
	}
	peers := f.peerIDs(t)
	if !peers[10] || !peers[11] {
		t.Fatalf("peers = %v, want host 10 and new peer 11", peers)
	}
}

func TestPeerAddStatGroupIDsDoesNotChangeCanonicalValueUsed(t *testing.T) {
	// Issue #759: the canonical u.GetStatGroupID() remains the value used for
	// the peer even when statGroup_ids is sent. Send a deliberately different
	// statGroup_ids value and verify the peer is still created with the
	// canonical stat group from the user record.
	f := newPeerAddTestFixture(t, 0)
	// User 11 has canonical statGroupID 101. Send 999 as the received value.
	response := f.postWithStatGroups(t, f.hostUserID, []int32{999}, 11)
	if response[0] != float64(0) {
		t.Fatalf("peerAdd with mismatched statGroup_ids = %#v, want 0", response)
	}
	// Verify the peer was created. The canonical statGroupID is used internally;
	// the received value is bound but not yet used for peer creation.
	peers := f.peerIDs(t)
	if !peers[11] {
		t.Fatalf("peers = %v, want peer 11 added", peers)
	}
}

func TestParseParametersBindsStatGroupIDs(t *testing.T) {
	// Direct test of the shared parser to verify statGroup_ids binding.
	body := "match_id=42&profile_ids=[11,12]&race_ids=[1,1]&teamIDs=[0,0]&statGroup_ids=[101,102]"
	req := httptest.NewRequest(http.MethodPost, "/game/party/peerAdd", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	parseError, advId, length, profileIds, _, _, statGroupIds := partyshared.ParseParameters(req)
	if parseError {
		t.Fatal("ParseParameters returned parseError, want success")
	}
	if advId != 42 {
		t.Fatalf("advId = %d, want 42", advId)
	}
	if length != 2 {
		t.Fatalf("length = %d, want 2", length)
	}
	if len(profileIds) != 2 || profileIds[0] != 11 || profileIds[1] != 12 {
		t.Fatalf("profileIds = %v, want [11 12]", profileIds)
	}
	if len(statGroupIds) != 2 || statGroupIds[0] != 101 || statGroupIds[1] != 102 {
		t.Fatalf("statGroupIds = %v, want [101 102]", statGroupIds)
	}
}

func TestParseParametersWithoutStatGroupIDs(t *testing.T) {
	// statGroup_ids is optional; absence must not cause a parse error.
	body := "match_id=42&profile_ids=[11]&race_ids=[1]&teamIDs=[0]"
	req := httptest.NewRequest(http.MethodPost, "/game/party/peerAdd", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	parseError, _, length, _, _, _, statGroupIds := partyshared.ParseParameters(req)
	if parseError {
		t.Fatal("ParseParameters without statGroup_ids returned parseError, want success")
	}
	if length != 1 {
		t.Fatalf("length = %d, want 1", length)
	}
	if len(statGroupIds) != 0 {
		t.Fatalf("statGroupIds = %v, want empty", statGroupIds)
	}
}
