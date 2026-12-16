package router

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/knadh/koanf/parsers/toml/v2"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/v2"
	"github.com/luskaner/ageServer/common/game"
	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/models"
	"github.com/luskaner/ageServer/server/internal/models/dow"
)

func createDoWV196UserAndSession(t *testing.T, g models.Game, platformID uint64, alias string) (models.User, string) {
	t.Helper()
	var avatarDefs models.AvatarStatDefinitions
	if g.LeaderboardDefinitions() != nil {
		avatarDefs = g.LeaderboardDefinitions().AvatarStatDefinitions()
	}
	u := g.Users().GetOrCreateUser(g.Title(), g.Items(), avatarDefs, "127.0.0.2:1234", "AA:BB:CC:DD:EE:FF", false, platformID, alias)
	sid := g.Sessions().Create(u.GetId(), 196)
	return u, sid
}

var dowTestBattleServerOpts = &models.BattleServerOpts{
	OobPort:        true,
	Name:           "null",
	ExtendedFields: true,
	SimPeriodMs:    125,
}

func TestDoWPlatformLogin(t *testing.T) {
	g := newTestGame(t, game.DoW)
	bs := &models.MainBattleServer{}
	bs.Base.Region = "dow-embedded"
	bs.SetIPv4("127.0.0.1")
	bs.SetBsPort(27012)
	bs.SetWebSocketPort(27112)
	bs.SetOutOfBandPort(27212)
	g.BattleServers().Initialize([]models.BattleServer{bs}, dowTestBattleServerOpts)
	h := gameHandler(game.DoW)

	body := "alias=TestCommander&appBinaryChecksum=1597647077&clientLibVersion=196&dataChecksum=2109424529&platformUserID=76561198000000001&title=dow1-de"
	rr := doRequest(h, http.MethodPost, "/game/login/platformlogin", g, "", body, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("platformlogin status = %d, want 200; body=%s", rr.Code, rr.Body.String())
	}

	var resp []any
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid JSON: %v; body=%s", err, rr.Body.String())
	}
	if len(resp) != 15 {
		t.Fatalf("platformlogin response len = %d, want 15; resp=%v", len(resp), resp)
	}
	if int(resp[0].(float64)) != 0 {
		t.Fatalf("platformlogin result = %v, want 0", resp[0])
	}

	// selectProfile for DoW DE at clientLibVersion=196 omits the trailing -1 (len 10 vs 11).
	selectProfile, ok := resp[10].([]any)
	if !ok || len(selectProfile) != 10 {
		t.Fatalf("selectProfile = %v (len %d), want 10-element array (no trailing -1)", resp[10], len(selectProfile))
	}
	profileInfo, ok := selectProfile[1].([]any)
	if !ok || len(profileInfo) != 15 {
		t.Fatalf("profileInfo = %v (len %d), want 15 elements", selectProfile[1], len(profileInfo))
	}
	// DoW DE ProfileInfo omits sanitizedAlias and places country ("us") at index 9.
	if profileInfo[9] != "us" {
		t.Errorf("profileInfo[9] (country) = %v, want \"us\"; full=%v", profileInfo[9], profileInfo)
	}

	// relayServers is at resp[13], followed by relayServerSimPeriodsPerRegion ([] at resp[14]).
	relayServers, ok := resp[13].([]any)
	if !ok || len(relayServers) == 0 {
		t.Fatalf("relayServers = %v, want non-empty slice", resp[13])
	}
	bs0, ok := relayServers[0].([]any)
	if !ok {
		t.Fatalf("relayServers[0] = %T, want slice", relayServers[0])
	}
	// DoW DE relayServer ends with connectURL(""), pingURL(""), regionPingURL(""), simPeriodMs(125).
	n := len(bs0)
	if n < 10 {
		t.Fatalf("relayServers[0] len = %d, want >= 10; bs0=%v", n, bs0)
	}
	if bs0[n-4] != "" || bs0[n-3] != "" || bs0[n-2] != "" || int(bs0[n-1].(float64)) != 125 {
		t.Errorf("relayServers[0] tail = %v, want [\"\" \"\" \"\" 125]", bs0[n-4:])
	}

	simPeriods, ok := resp[14].([]any)
	if !ok || len(simPeriods) != 0 {
		t.Errorf("resp[14] (relayServerSimPeriodsPerRegion) = %v, want []", resp[14])
	}
}

func TestDoWHostFindAndJoinFlow(t *testing.T) {
	g := newTestGame(t, game.DoW)
	h := gameHandler(game.DoW)

	hostUser, hostSID := createDoWV196UserAndSession(t, g, 76561198000000001, "HostPlayer")
	_, joinSID := createDoWV196UserAndSession(t, g, 76561198000000002, "JoinPlayer")
	hostUID := hostUser.GetId()

	// Register a BattleServer so relayRegion="" exercises DoW DE's fallback to the first registered BattleServer.
	bs := &models.MainBattleServer{}
	bs.Base.Region = "dow-embedded"
	bs.SetIPv4("127.0.0.1")
	bs.SetBsPort(27012)
	bs.SetWebSocketPort(27112)
	bs.SetOutOfBandPort(27212)
	g.BattleServers().Initialize([]models.BattleServer{bs}, dowTestBattleServerOpts)

	// 1. Host with empty relayRegion="" (DoW DE omits relayRegion on host).
	hostBody := fmt.Sprintf(
		"advertisementid=-1&hostid=%d&description=HostPlayer&mapname=Abandon+All+Hope&maxplayers=2&matchtype=0&appBinaryChecksum=1597647077&dataChecksum=2109424529&modDLLFile=DXP3Mod.dll&modDLLChecksum=268784109&modName=Soulstorm&modVersion=1.0&versionFlags=0&visible=1&joinable=1&party=-1&race=0&team=0&relayRegion=",
		hostUID,
	)
	hostRR := doRequest(h, http.MethodPost, "/game/advertisement/host", g, hostSID, hostBody, nil)
	if hostRR.Code != http.StatusOK {
		t.Fatalf("host status = %d, want 200; body=%s", hostRR.Code, hostRR.Body.String())
	}
	var hostResp []any
	if err := json.Unmarshal(hostRR.Body.Bytes(), &hostResp); err != nil {
		t.Fatalf("host invalid JSON: %v", err)
	}
	if int(hostResp[0].(float64)) != 0 {
		t.Fatalf("host result = %v, want 0; resp=%v", hostResp[0], hostResp)
	}
	advID := int32(hostResp[1].(float64))
	// hostResp[3..9]: ip, bsPort, wsPort, oobPort, connectURL(""), pingURL(""), regionPingURL("")
	if hostResp[7] != "" || hostResp[8] != "" || hostResp[9] != "" {
		t.Errorf("host relay URLs = %v, want [\"\" \"\" \"\"]", hostResp[7:10])
	}
	// hostResp[11] is encodedPeers; each peer in DoW DE has trailing rating (0).
	hostPeers, ok := hostResp[11].([]any)
	if !ok || len(hostPeers) != 1 {
		t.Fatalf("host peers = %v, want 1 peer", hostResp[11])
	}
	hostPeer0 := hostPeers[0].([]any)
	if len(hostPeer0) != 8 || int(hostPeer0[7].(float64)) != 0 {
		t.Errorf("host peer[0] = %v (len %d), want len 8 with trailing rating 0", hostPeer0, len(hostPeer0))
	}

	// hostResp[16] is xboxSessionId ("0" for non-Xbox DoW lobbies).
	if hostResp[16] != "0" {
		t.Errorf("host xboxSessionId = %v, want \"0\"", hostResp[16])
	}
	// 2. Find advertisements as joiner.
	findPath := "/game/advertisement/findAdvertisements?appBinaryChecksum=1597647077&dataChecksum=2109424529&matchType_id=0&modDLLChecksum=268784109&modDLLFile=DXP3Mod.dll&modName=Soulstorm&modVersion=1.0&versionFlags=0"
	findRR := doRequest(h, http.MethodGet, findPath, g, joinSID, "", nil)
	if findRR.Code != http.StatusOK {
		t.Fatalf("findAdvertisements status = %d, want 200; body=%s", findRR.Code, findRR.Body.String())
	}
	var findResp []any
	if err := json.Unmarshal(findRR.Body.Bytes(), &findResp); err != nil {
		t.Fatalf("findAdvertisements invalid JSON: %v", err)
	}
	if int(findResp[0].(float64)) != 0 {
		t.Fatalf("findAdvertisements result = %v, want 0", findResp[0])
	}
	advs := findResp[1].([]any)
	if len(advs) != 1 {
		t.Fatalf("findAdvertisements count = %d, want 1", len(advs))
	}
	// Verify DoW DE UnsafeEncode layout (28 elements, observerPasswordType=0 at [23], 8-element peers at [17]).
	adv0 := advs[0].([]any)
	if len(adv0) != 28 {
		t.Fatalf("findAdvertisements adv[0] len = %d, want 28; adv=%v", len(adv0), adv0)
	}
	if int(adv0[20].(float64)) != 0 || int(adv0[22].(float64)) != 0 || int(adv0[23].(float64)) != 0 {
		t.Errorf("findAdvertisements observer fields = [enabled:%v, pass:%v, passType:%v], want [0, 0, 0]", adv0[20], adv0[22], adv0[23])
	}
	if adv0[26] != "dow-embedded" {
		t.Errorf("findAdvertisements matchRegion = %v, want \"dow-embedded\"", adv0[26])
	}
	advPeers := adv0[17].([]any)
	if len(advPeers) != 1 || len(advPeers[0].([]any)) != 8 {
		t.Errorf("findAdvertisements adv[0] peers = %v, want 1 peer of len 8", advPeers)
	}

	// 2b. Update advertisement with observers enabled (isObservable=1) and an observer password;
	// verify UnsafeEncode reflects observers.enabled=1, isObserverPassworded=1, observerPasswordType=0.
	updateBody := fmt.Sprintf(
		"advertisementid=%d&hostid=%d&description=HostPlayer&mapname=Abandon+All+Hope&maxplayers=2&matchtype=0&appBinaryChecksum=1597647077&dataChecksum=2109424529&modDLLFile=DXP3Mod.dll&modDLLChecksum=268784109&modName=Soulstorm&modVersion=1.0&versionFlags=0&visible=1&joinable=1&isObservable=1&observerPassword=secret&observerDelay=0&options=opt&slotInfo=slots",
		advID, hostUID,
	)
	updateRR := doRequest(h, http.MethodPost, "/game/advertisement/update", g, hostSID, updateBody, nil)
	if updateRR.Code != http.StatusOK {
		t.Fatalf("update status = %d, want 200; body=%s", updateRR.Code, updateRR.Body.String())
	}
	var updateResp []any
	if err := json.Unmarshal(updateRR.Body.Bytes(), &updateResp); err != nil {
		t.Fatalf("update invalid JSON: %v", err)
	}
	if int(updateResp[0].(float64)) != 0 {
		t.Fatalf("update result = %v, want 0; resp=%v", updateResp[0], updateResp)
	}
	updatedAdv := updateResp[1].([]any)
	if len(updatedAdv) != 28 {
		t.Fatalf("update adv len = %d, want 28; adv=%v", len(updatedAdv), updatedAdv)
	}
	if int(updatedAdv[20].(float64)) != 1 || int(updatedAdv[22].(float64)) != 1 || int(updatedAdv[23].(float64)) != 0 {
		t.Errorf("update observer fields = [enabled:%v, pass:%v, passType:%v], want [1, 1, 0]", updatedAdv[20], updatedAdv[22], updatedAdv[23])
	}

	// 3. Join the hosted lobby as Player 2.
	joinBody := fmt.Sprintf(
		"advertisementid=%d&appBinaryChecksum=1597647077&dataChecksum=2109424529&modDLLFile=DXP3Mod.dll&modDLLChecksum=268784109&modName=Soulstorm&modVersion=1.0&versionFlags=0&party=-1&race=0&team=0",
		advID,
	)
	joinRR := doRequest(h, http.MethodPost, "/game/advertisement/join", g, joinSID, joinBody, nil)
	if joinRR.Code != http.StatusOK {
		t.Fatalf("join status = %d, want 200; body=%s", joinRR.Code, joinRR.Body.String())
	}
	var joinResp []any
	if err := json.Unmarshal(joinRR.Body.Bytes(), &joinResp); err != nil {
		t.Fatalf("join invalid JSON: %v", err)
	}
	if int(joinResp[0].(float64)) != 0 {
		t.Fatalf("join result = %v, want 0; resp=%v", joinResp[0], joinResp)
	}
	// DoW DE join response layout:
	// [0]=result, [1]=authToken, [2]=publicIP, [3]=bsPort, [4]=wsPort, [5]=oobPort,
	// [6]=connectURL, [7]=pingURL, [8]=regionPingURL, [9]=yourMatchMembers
	if len(joinResp) != 10 {
		t.Fatalf("joinResp len = %d, want 10; resp=%v", len(joinResp), joinResp)
	}
	if joinResp[6] != "" || joinResp[7] != "" || joinResp[8] != "" {
		t.Errorf("join relay URLs = %v, want [\"\" \"\" \"\"]", joinResp[6:9])
	}
	members, ok := joinResp[9].([]any)
	if !ok || len(members) != 1 {
		t.Fatalf("join yourMatchMembers = %v, want 1 member", joinResp[9])
	}
	member0 := members[0].([]any)
	if len(member0) != 8 || int(member0[7].(float64)) != 0 {
		t.Errorf("join yourMatchMembers[0] = %v (len %d), want len 8 with trailing rating 0", member0, len(member0))
	}

	// 4. StartObserving as Player 3 returns DoW DE's 3 relay URLs after ports.
	_, obsSID := createDoWV196UserAndSession(t, g, 76561198000000003, "Observer")
	obsBody := fmt.Sprintf(
		"advertisementid=%d&appBinaryChecksum=1597647077&dataChecksum=2109424529&modDLLFile=DXP3Mod.dll&modDLLChecksum=268784109&modName=Soulstorm&modVersion=1.0&versionFlags=0&password=secret",
		advID,
	)
	obsRR := doRequest(h, http.MethodPost, "/game/advertisement/startObserving", g, obsSID, obsBody, nil)
	if obsRR.Code != http.StatusOK {
		t.Fatalf("startObserving status = %d, want 200; body=%s", obsRR.Code, obsRR.Body.String())
	}
	var obsResp []any
	if err := json.Unmarshal(obsRR.Body.Bytes(), &obsResp); err != nil {
		t.Fatalf("startObserving invalid JSON: %v", err)
	}
	// [0]=result, [1]=ip, [2]=bsPort, [3]=wsPort, [4]=oobPort, [5..7]=["","",""], [8]=userIdsInt, [9]=startTime, [10]=userIdsStr
	if len(obsResp) != 11 {
		t.Fatalf("startObserving len = %d, want 11; resp=%v", len(obsResp), obsResp)
	}
	if int(obsResp[0].(float64)) != 0 {
		t.Fatalf("startObserving result = %v, want 0", obsResp[0])
	}
	if obsResp[5] != "" || obsResp[6] != "" || obsResp[7] != "" {
		t.Errorf("startObserving relay URLs = %v, want [\"\" \"\" \"\"]", obsResp[5:8])
	}
}

func TestDoWJoinErrorLayout(t *testing.T) {
	g := newTestGame(t, game.DoW)
	g.BattleServers().Initialize(nil, dowTestBattleServerOpts)
	h := gameHandler(game.DoW)
	_, joinSID := createDoWV196UserAndSession(t, g, 76561198000000002, "JoinPlayer")

	// Joining a non-existent advertisement exercises joinReturnError for DoW DE.
	joinBody := "advertisementid=99999&appBinaryChecksum=1597647077&dataChecksum=2109424529&modDLLFile=DXP3Mod.dll&modDLLChecksum=268784109&modName=Soulstorm&modVersion=1.0&versionFlags=0&party=-1&race=0&team=0"
	rr := doRequest(h, http.MethodPost, "/game/advertisement/join", g, joinSID, joinBody, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("join error status = %d, want 200", rr.Code)
	}
	var resp []any
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("join error invalid JSON: %v", err)
	}
	if len(resp) != 10 {
		t.Fatalf("join error len = %d, want 10; resp=%v", len(resp), resp)
	}
	if int(resp[0].(float64)) != 2 {
		t.Errorf("join error resultCode = %v, want 2", resp[0])
	}
	if resp[6] != "" || resp[7] != "" || resp[8] != "" {
		t.Errorf("join error relay URLs = %v, want [\"\" \"\" \"\"]", resp[6:9])
	}
	// Empty peer must stay [[]], without appending a rating 0.
	members, ok := resp[9].([]any)
	if !ok || len(members) != 1 {
		t.Fatalf("join error yourMatchMembers = %v, want [[]]", resp[9])
	}
	if emptyPeer, ok := members[0].([]any); !ok || len(emptyPeer) != 0 {
		t.Errorf("join error yourMatchMembers[0] = %v, want empty []", members[0])
	}
}

func TestDoWHostEmptyRelayRegionEdgeCases(t *testing.T) {
	t.Run("no_battle_servers_returns_error", func(t *testing.T) {
		g := newTestGame(t, game.DoW)
		h := gameHandler(game.DoW)
		hostUser, hostSID := createDoWV196UserAndSession(t, g, 76561198000000001, "HostPlayer")
		g.BattleServers().Initialize(nil, dowTestBattleServerOpts)

		hostBody := fmt.Sprintf(
			"advertisementid=-1&hostid=%d&description=HostPlayer&mapname=Map&maxplayers=2&matchtype=0&appBinaryChecksum=1&dataChecksum=1&modDLLFile=DXP3Mod.dll&modDLLChecksum=1&modName=Soulstorm&modVersion=1.0&versionFlags=0&visible=1&joinable=1&party=-1&race=0&team=0&relayRegion=",
			hostUser.GetId(),
		)
		rr := doRequest(h, http.MethodPost, "/game/advertisement/host", g, hostSID, hostBody, nil)
		if rr.Code != http.StatusOK {
			t.Fatalf("host status = %d, want 200", rr.Code)
		}
		var resp []any
		if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
			t.Fatalf("host invalid JSON: %v", err)
		}
		if int(resp[0].(float64)) == 0 {
			t.Errorf("host result = 0 with zero battle servers, want non-zero error")
		}
	})

	t.Run("multiple_battle_servers_picks_first", func(t *testing.T) {
		g := newTestGame(t, game.DoW)
		h := gameHandler(game.DoW)
		hostUser, hostSID := createDoWV196UserAndSession(t, g, 76561198000000001, "HostPlayer")

		bs1 := &models.MainBattleServer{}
		bs1.Base.Region = "first-region"
		bs1.SetIPv4("10.0.0.1")
		bs1.SetBsPort(27012)
		bs1.SetWebSocketPort(27112)
		bs1.SetOutOfBandPort(27212)

		bs2 := &models.MainBattleServer{}
		bs2.Base.Region = "second-region"
		bs2.SetIPv4("10.0.0.2")
		bs2.SetBsPort(27013)
		bs2.SetWebSocketPort(27113)
		bs2.SetOutOfBandPort(27213)

		g.BattleServers().Initialize([]models.BattleServer{bs1, bs2}, dowTestBattleServerOpts)

		hostBody := fmt.Sprintf(
			"advertisementid=-1&hostid=%d&description=HostPlayer&mapname=Map&maxplayers=2&matchtype=0&appBinaryChecksum=1&dataChecksum=1&modDLLFile=DXP3Mod.dll&modDLLChecksum=1&modName=Soulstorm&modVersion=1.0&versionFlags=0&visible=1&joinable=1&party=-1&race=0&team=0&relayRegion=",
			hostUser.GetId(),
		)
		rr := doRequest(h, http.MethodPost, "/game/advertisement/host", g, hostSID, hostBody, nil)
		var resp []any
		if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
			t.Fatalf("host invalid JSON: %v", err)
		}
		if int(resp[0].(float64)) != 0 {
			t.Fatalf("host result = %v, want 0", resp[0])
		}
		if resp[3] != "10.0.0.1" {
			t.Errorf("host selected IP = %v, want first battle server 10.0.0.1", resp[3])
		}
	})
}

func TestDoWStoredProfileAndBattleServerSafety(t *testing.T) {
	stored := &models.StoredProfile{
		ProfileID:      42,
		StatGroupID:    100,
		Alias:          "Marine",
		PlatformUserID: 76561198000000001,
		Level:          3,
		Region:         7,
	}
	dowProf := models.EncodeStoredProfileInfo(game.DoW, stored, 196)
	if len(dowProf) != 15 {
		t.Fatalf("DoW stored profile len = %d, want 15: %v", len(dowProf), dowProf)
	}
	if dowProf[5] != "" {
		t.Errorf("DoW stored profile[5] (clanName, no sanitizedAlias) = %v, want \"\"", dowProf[5])
	}
	if dowProf[9] != "us" {
		t.Errorf("DoW stored profile[9] (country) = %v, want \"us\"", dowProf[9])
	}
	if dowProf[10] != stored.Region {
		t.Errorf("DoW stored profile[10] (leaderboardRegionID) = %v (%T), want %v", dowProf[10], dowProf[10], stored.Region)
	}

	aoeProf := models.EncodeStoredProfileInfo(game.AoE4, stored, 196)
	if len(aoeProf) != 15 {
		t.Fatalf("AoE4 stored profile len = %d, want 15: %v", len(aoeProf), aoeProf)
	}
	if aoeProf[5] != "Marine" {
		t.Errorf("AoE4 stored profile[5] (sanitizedAlias) = %v, want \"Marine\"", aoeProf[5])
	}
	if aoeProf[9] != stored.Level {
		t.Errorf("AoE4 stored profile[9] (level) = %v (%T), want %v", aoeProf[9], aoeProf[9], stored.Level)
	}
	if aoeProf[10] != stored.Region {
		t.Errorf("AoE4 stored profile[10] (leaderboardRegionID) = %v (%T), want %v", aoeProf[10], aoeProf[10], stored.Region)
	}
}

func TestDoWConfigAndBattleServerLoader(t *testing.T) {
	cfg := i.Configuration{
		Games: i.Games{
			Dow: i.Game{
				Hosts:                []string{"dow-api.reliclink.com"},
				BattleServers:        []i.BattleServer{{}},
				EmbeddedBattleServer: i.EmbeddedBattleServer{StartIfMissing: "required", Region: "LAN"},
			},
		},
	}
	if got := cfg.GetGameHosts(game.DoW); !slices.Equal(got, []string{"dow-api.reliclink.com"}) {
		t.Errorf("GetGameHosts(dow) = %v", got)
	}
	if got := cfg.GetGameBattleServers(game.DoW); len(got) != 1 {
		t.Errorf("GetGameBattleServers(dow) len = %d, want 1", len(got))
	}
	if got := cfg.GetGameEmbeddedBattleServer(game.DoW); got.StartIfMissing != "required" || got.Region != "LAN" {
		t.Errorf("GetGameEmbeddedBattleServer(dow) = %+v", got)
	}

	// Verify koanf TOML decoding maps [Games.dow1-de] into Configuration.Games.Dow via koanf:"dow1-de".
	tomlPath := filepath.Join(t.TempDir(), "config.toml")
	rawToml := []byte(`
[Games]
Enabled = ["dow1-de"]

[Games.dow1-de.EmbeddedBattleServer]
StartIfMissing = "required"
Region = "LAN"
`)
	if err := os.WriteFile(tomlPath, rawToml, 0644); err != nil {
		t.Fatalf("write temp config.toml: %v", err)
	}
	k := koanf.New(".")
	if err := k.Load(file.Provider(tomlPath), toml.Parser()); err != nil {
		t.Fatalf("koanf Load([Games.dow1-de]): %v", err)
	}
	var decoded i.Configuration
	if err := k.Unmarshal("", &decoded); err != nil {
		t.Fatalf("koanf Unmarshal([Games.dow1-de]): %v", err)
	}
	if !slices.Equal(decoded.Games.Enabled, []string{game.DoW}) {
		t.Errorf("decoded Games.Enabled = %v, want [%s]", decoded.Games.Enabled, game.DoW)
	}
	if got := decoded.GetGameEmbeddedBattleServer(game.DoW); got.StartIfMissing != "required" || got.Region != "LAN" {
		t.Errorf("decoded [Games.dow1-de] EmbeddedBattleServer = %+v, want StartIfMissing=required Region=LAN", got)
	}

	// Isolate BattleServer discovery from any local temp directory files.
	isolatedTemp := t.TempDir()
	t.Setenv("TMP", isolatedTemp)
	t.Setenv("TEMP", isolatedTemp)
	t.Setenv("TMPDIR", isolatedTemp)

	// InitializeBattleServers(game.DoW, ...) must fail when no battle servers are available.
	origStore := models.BattleServersStore[game.DoW]
	origEmbedded := models.EmbeddedBattleServersStore[game.DoW]
	t.Cleanup(func() {
		models.BattleServersStore[game.DoW] = origStore
		models.EmbeddedBattleServersStore[game.DoW] = origEmbedded
	})
	delete(models.EmbeddedBattleServersStore, game.DoW)
	if err := models.InitializeBattleServers(game.DoW, nil); err == nil {
		t.Error("InitializeBattleServers(DoW, nil) = nil, want error")
	}
}

func TestDoWShippedResourcesItemRoutesNoPanic(t *testing.T) {
	// Stage a clean temp working directory containing the exact shipped DoW resources
	// so dow.CreateGame() exercises the real resource loader without touching the repo tree.
	tmpRoot := t.TempDir()
	shippedFiles := []struct{ src, dst string }{
		{
			filepath.Join("..", "..", "..", "resources", "config", "dow1-de", "login.json"),
			filepath.Join(tmpRoot, "resources", "config", "dow1-de", "login.json"),
		},
		{
			filepath.Join("..", "..", "..", "resources", "responses", "dow1-de", "leaderboards.json"),
			filepath.Join(tmpRoot, "resources", "responses", "dow1-de", "leaderboards.json"),
		},
		{
			filepath.Join("..", "..", "..", "resources", "responses", "dow1-de", "itemLocations.json"),
			filepath.Join(tmpRoot, "resources", "responses", "dow1-de", "itemLocations.json"),
		},
	}
	for _, f := range shippedFiles {
		raw, err := os.ReadFile(f.src)
		if err != nil {
			t.Fatalf("read %s: %v", f.src, err)
		}
		if err := os.MkdirAll(filepath.Dir(f.dst), 0755); err != nil {
			t.Fatalf("mkdir %s: %v", filepath.Dir(f.dst), err)
		}
		if err := os.WriteFile(f.dst, raw, 0644); err != nil {
			t.Fatalf("write %s: %v", f.dst, err)
		}
	}

	t.Chdir(tmpRoot)
	origAuth := i.Authentication
	i.Authentication = "disabled"
	t.Cleanup(func() { i.Authentication = origAuth })
	i.InitializeRng(42)
	embeddedBS := &models.MainBattleServer{}
	embeddedBS.Base.Region = "Server"
	embeddedBS.SetIPv4("127.0.0.1")
	embeddedBS.SetBsPort(27012)
	embeddedBS.SetWebSocketPort(27112)
	embeddedBS.SetOutOfBandPort(27212)
	origBS := models.BattleServersStore[game.DoW]
	models.BattleServersStore[game.DoW] = []models.BattleServer{embeddedBS}
	t.Cleanup(func() {
		if origBS == nil {
			delete(models.BattleServersStore, game.DoW)
		} else {
			models.BattleServersStore[game.DoW] = origBS
		}
	})
	g := dow.CreateGame()
	t.Cleanup(func() {
		if cf := g.Resources().CloudFiles(); cf != nil {
			cf.Close()
		}
		if mh, ok := g.MatchHistory().(interface{ Close() error }); ok {
			_ = mh.Close()
		}
	})
	h := gameHandler(game.DoW)

	// Verify real dow.CreateGame() platformlogin layout (BattleServerOpts Name="null", OobPort=true, ExtendedFields=true, SimPeriodMs=125).
	loginBody := "alias=HostPlayer&appBinaryChecksum=1597647077&clientLibVersion=196&dataChecksum=2109424529&platformUserID=76561198000000001&title=dow1-de"
	loginRR := doRequest(h, http.MethodPost, "/game/login/platformlogin", g, "", loginBody, nil)
	if loginRR.Code != http.StatusOK {
		t.Fatalf("dow.CreateGame() platformlogin status = %d, want 200; body=%s", loginRR.Code, loginRR.Body.String())
	}
	var loginResp []any
	if err := json.Unmarshal(loginRR.Body.Bytes(), &loginResp); err != nil {
		t.Fatalf("dow.CreateGame() platformlogin invalid JSON: %v", err)
	}
	relayServers := loginResp[13].([]any)
	if len(relayServers) != 1 {
		t.Fatalf("dow.CreateGame() relayServers len = %d, want 1; resp=%v", len(relayServers), relayServers)
	}
	bs0 := relayServers[0].([]any)
	if len(bs0) != 10 || bs0[0] != "Server" || bs0[1] != nil || bs0[2] != "127.0.0.1" || int(bs0[9].(float64)) != 125 {
		t.Errorf("dow.CreateGame() relayServers[0] = %v, want [Server nil 127.0.0.1 27012 27112 27212 \"\" \"\" \"\" 125]", bs0)
	}

	u, sid := createDoWV196UserAndSession(t, g, 76561198000000001, "HostPlayer")

	// Item routes must return 200 using DoW's shipped itemLocations.json.
	invPath := fmt.Sprintf("/game/item/getInventoryByProfileIDs?profileIDs=[%d]", u.GetId())
	invRR := doRequest(h, http.MethodGet, invPath, g, sid, "", nil)
	if invRR.Code != http.StatusOK {
		t.Fatalf("getInventoryByProfileIDs status = %d, want 200; body=%s", invRR.Code, invRR.Body.String())
	}

	loadoutRR := doRequest(h, http.MethodPost, "/game/item/createItemLoadout", g, sid, "itemOrLocIDs=1&name=default&type=0", nil)
	if loadoutRR.Code != http.StatusOK {
		t.Fatalf("createItemLoadout status = %d, want 200; body=%s", loadoutRR.Code, loadoutRR.Body.String())
	}

	// Unshipped signed-asset routes return 404 (not 500) via models/dow's Resources override.
	for _, path := range []string{
		"/game/item/getItemDefinitionsJson",
		"/game/item/getItemBundleItemsJson",
		"/game/item/getLevelRewardsTableJson",
		"/game/Challenge/getChallenges",
		"/game/Achievement/getAvailableAchievements",
		"/game/relationship/getPresenceData",
	} {
		rr := doRequest(h, http.MethodGet, path, g, sid, "", nil)
		if rr.Code != http.StatusNotFound {
			t.Errorf("GET %s status = %d, want 404 for unshipped DoW asset route", path, rr.Code)
		}
	}

	// Presence IDs above 1 (e.g. lobby/in-game) must keep the 18-element profile shape
	// in getRelationships even though DoW does not ship presenceData.json.
	u2, _ := createDoWV196UserAndSession(t, g, 76561198000000002, "FriendPlayer")
	u2.SetPresence(2)
	relRR := doRequest(h, http.MethodGet, "/game/relationship/getRelationships", g, sid, "", nil)
	if relRR.Code != http.StatusOK {
		t.Fatalf("getRelationships status = %d, want 200; body=%s", relRR.Code, relRR.Body.String())
	}
	var relResp []any
	if err := json.Unmarshal(relRR.Body.Bytes(), &relResp); err != nil {
		t.Fatalf("getRelationships invalid JSON: %v", err)
	}
	friends := relResp[1].([]any)
	if len(friends) != 1 {
		t.Fatalf("getRelationships friends len = %d, want 1; resp=%v", len(friends), relResp)
	}
	friend0 := friends[0].([]any)
	if len(friend0) != 18 {
		t.Fatalf("friend profile len = %d, want 18 (15 profile + 3 presence fields); friend=%v", len(friend0), friend0)
	}
	if int(friend0[15].(float64)) != 2 || friend0[16] != nil {
		t.Errorf("friend presence = [%v, %v], want [2, nil]", friend0[15], friend0[16])
	}
}

func TestDoWLeaderboardsResourceSchema(t *testing.T) {
	lbPath := filepath.Join("..", "..", "..", "resources", "responses", "dow1-de", "leaderboards.json")
	raw, err := os.ReadFile(lbPath)
	if err != nil {
		t.Fatalf("read %s: %v", lbPath, err)
	}
	var data i.A
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatalf("unmarshal leaderboards.json: %v", err)
	}
	// DoW DE LeaderboardInfoCache expects exactly 9 top-level elements.
	if len(data) != 9 {
		t.Fatalf("leaderboards.json top-level len = %d, want 9", len(data))
	}
	if int(data[0].(float64)) != 0 {
		t.Errorf("leaderboards.json result = %v, want 0", data[0])
	}
	mappings := data[1].([]any)
	if len(mappings) == 0 {
		t.Fatalf("leaderboards.json mappings is empty")
	}
	for idx, m := range mappings {
		row := m.([]any)
		if len(row) != 4 {
			t.Errorf("mappings[%d] len = %d, want 4 (leaderboardID, matchTypeID, statType, raceID)", idx, len(row))
		}
	}
	matchTypes := data[3].([]any)
	if len(matchTypes) == 0 {
		t.Fatalf("leaderboards.json matchTypes is empty")
	}
	for idx, mt := range matchTypes {
		row := mt.([]any)
		if len(row) != 11 {
			t.Errorf("matchTypes[%d] len = %d, want 11 (including defaultSimPeriodMs and isMixedFactionWithinTeam)", idx, len(row))
		}
	}

	// Ensure MainLeaderboardDefinitions parses it without error.
	var defs models.MainLeaderboardDefinitions
	defs.Initialize(game.DoW, data)
	if !defs.HasLadderDefinitions() {
		t.Errorf("MainLeaderboardDefinitions.HasLadderDefinitions() = false, want true")
	}
}
