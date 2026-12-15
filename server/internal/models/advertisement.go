package models

import (
	"fmt"
	"time"

	"github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/common/uuid"
	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/routes/game/advertisement/shared"
)

type ModDll struct {
	file     string
	checksum int32
}

type Observers struct {
	enabled  bool
	delay    uint32
	password string
	userIds  *i.SafeSet[int32]
}

type Password struct {
	value   string
	enabled bool
}

type Tags struct {
	integer map[string]int32
	text    map[string]string
}

type Advertisement interface {
	GetXboxSessionId() string
	UnsafeGetModDllChecksum() int32
	UnsafeGetModDllFile() string
	UnsafeGetPasswordValue() string
	UnsafeGetStartTime() int64
	UnsafeGetState() int8
	UnsafeGetDescription() string
	UnsafeGetOptions() string
	UnsafeGetSlotInfo() string
	UnsafeGetMaxPlayers() uint8
	UnsafeGetMapName() string
	GetRelayRegion() string
	GetParty() int32
	UnsafeGetVisible() bool
	UnsafeGetJoinable() bool
	UnsafeIsAutomatch() bool
	UnsafeSetAutomatch(automatch bool)
	UnsafeGetAppBinaryChecksum() int32
	UnsafeGetDataChecksum() int32
	UnsafeGetMatchType() uint16
	UnsafeGetModName() string
	UnsafeGetModVersion() string
	UnsafeGetVersionFlags() uint32
	UnsafeGetPlatformSessionId() uint64
	UnsafeGetObserversDelay() uint32
	UnsafeGetObserversEnabled() bool
	UnsafeSetHostId(hostId int32)
	UnsafeUpdateState(state int8)
	UnsafeUpdatePlatformSessionId(sessionId uint64)
	UnsafeUpdateTags(integer map[string]int32, text map[string]string)
	UnsafeMatchesTags(integer map[string]int32, text map[string]string) bool
	UnsafeEncode(gameId string, clientLibVersion uint16, battleServers BattleServers) i.A
	// EncodeCommunity returns the object-shaped lobby of the public /community
	// API, plus the profile ids of its members. It is a separate encoder from
	// UnsafeEncode on purpose: that one is positional and its layout changes per
	// title and client library version, so it has no stable indices to map.
	// Requires advertisement read lock.
	EncodeCommunity() (CommunityMatch, []int32)
	UnsafeUpdate(advFrom *shared.AdvertisementUpdateRequest)
	UnsafeUpdateMatchmaking(advFrom *shared.AdvertisementUpdateRequest)
	GetId() int32
	GetIp() string
	UnsafeGetHostId() int32
	GetPeers() *i.SafeOrderedMap[int32, Peer]
	MakeMessage(broadcast bool, content string, messageType uint8, metadata string, sender User, receivers []User) Message
	StartObserving(userId int32)
	StopObserving(userId int32)
	EncodePeers() []i.A
}

type MainAdvertisement struct {
	id                int32
	gameId            string
	ip                string
	automatchPollId   int32
	relayRegion       string
	appBinaryChecksum int32
	mapName           string
	description       string
	dataChecksum      int32
	hostId            int32
	modDll            ModDll
	modName           string
	modVersion        string
	observers         Observers
	password          Password
	visible           bool
	party             int32
	race              int32
	team              int32
	statGroup         int32
	versionFlags      uint32
	joinable          bool
	automatch         bool
	matchType         uint16
	maxPlayers        uint8
	options           string
	slotInfo          string
	platformSessionId uint64
	state             int8
	lan               bool
	startTime         int64
	peers             *i.SafeOrderedMap[int32, Peer]
	xboxSessionId     string
	tags              Tags
}

func containsFilter[M ~map[K]V, K, V comparable](filter M, tags M) bool {
	for fk, fv := range filter {
		if tv, ok := tags[fk]; !ok || fv != tv {
			return false
		}
	}
	return true
}

type Advertisements interface {
	Initialize(users Users, battleServers BattleServers)
	Store(advFrom *shared.AdvertisementHostRequest, generateMetadata bool, gameId string) Advertisement
	StoreWithId(advFrom *shared.AdvertisementHostRequest, id int32, generateMetadata bool, gameId string) (Advertisement, bool)
	WithReadLock(id int32, action func())
	WithWriteLock(id int32, action func())
	GetAdvertisement(id int32) (Advertisement, bool)
	UnsafeNewPeer(advertisementId int32, advertisementIp string, userId int32, statGroupID int32, party int32, raceID int32, teamID int32) Peer
	UnsafeRemovePeer(advertisementId int32, userId int32) bool
	UnsafeDelete(adv Advertisement)
	UnsafeFirstAdvertisement(matches func(adv Advertisement) bool) Advertisement
	LockedFindAdvertisementsEncoded(gameId string, clientLibVersion uint16, length int, offset int, preMatchesLocking bool, matches func(adv Advertisement) bool) i.A
	// LockedForEach visits every advertisement under its read lock. The public
	// API uses it because it needs the object encoder, not the positional one.
	LockedForEach(fn func(adv Advertisement))
	GetUserAdvertisement(userId int32) Advertisement
}

type MainAdvertisements struct {
	store         *i.SafeOrderedMap[int32, Advertisement]
	locks         *i.KeyRWMutex[int32]
	users         Users
	battleServers BattleServers
}

func (advs *MainAdvertisements) Initialize(users Users, battleServers BattleServers) {
	advs.store = i.NewSafeOrderedMap[int32, Advertisement]()
	advs.locks = i.NewKeyRWMutex[int32]()
	advs.users = users
	advs.battleServers = battleServers
}

func (adv *MainAdvertisement) GetXboxSessionId() string {
	return adv.xboxSessionId
}

// UnsafeGetModDllChecksum requires advertisement read lock
func (adv *MainAdvertisement) UnsafeGetModDllChecksum() int32 {
	return adv.modDll.checksum
}

// UnsafeGetModDllFile requires advertisement read lock
func (adv *MainAdvertisement) UnsafeGetModDllFile() string {
	return adv.modDll.file
}

// UnsafeGetPasswordValue requires advertisement read lock
func (adv *MainAdvertisement) UnsafeGetPasswordValue() string {
	return adv.password.value
}

// UnsafeGetStartTime requires advertisement read lock
func (adv *MainAdvertisement) UnsafeGetStartTime() int64 {
	return adv.startTime
}

// UnsafeGetState requires advertisement read lock
func (adv *MainAdvertisement) UnsafeGetState() int8 {
	return adv.state
}

func (adv *MainAdvertisement) GetId() int32 {
	return adv.id
}

// UnsafeGetDescription requires advertisement read lock
func (adv *MainAdvertisement) UnsafeGetDescription() string {
	return adv.description
}

// UnsafeGetOptions requires advertisement read lock. It returns the opaque
// zlib+base64 options blob the client sent when hosting the lobby, which is the
// same value the official service echoes as encodedOptions in the match history.
func (adv *MainAdvertisement) UnsafeGetOptions() string {
	return adv.options
}

// UnsafeGetSlotInfo requires advertisement read lock. It returns the opaque
// zlib+base64 slot blob the client sent when hosting the lobby, which is the
// same value the official service echoes as encodedSlots in the match history.
func (adv *MainAdvertisement) UnsafeGetSlotInfo() string {
	return adv.slotInfo
}

// UnsafeGetMaxPlayers requires advertisement read lock
func (adv *MainAdvertisement) UnsafeGetMaxPlayers() uint8 {
	return adv.maxPlayers
}

// UnsafeGetMapName requires advertisement read lock
func (adv *MainAdvertisement) UnsafeGetMapName() string {
	return adv.mapName
}

func (adv *MainAdvertisement) GetRelayRegion() string {
	return adv.relayRegion
}

// UnsafeGetJoinable requires advertisement read lock
func (adv *MainAdvertisement) UnsafeGetJoinable() bool {
	return adv.joinable
}

// UnsafeIsAutomatch requires advertisement read lock. It reports whether the
// advertisement is the server-managed lobby created for a paired automatch2
// match. SESSION_MATCH_KEY is also used by ordinary session/party lobbies, so
// the description alone cannot identify a matchmaking advertisement.
func (adv *MainAdvertisement) UnsafeIsAutomatch() bool {
	return adv.automatch
}

// UnsafeSetAutomatch requires advertisement write lock
func (adv *MainAdvertisement) UnsafeSetAutomatch(automatch bool) {
	adv.automatch = automatch
}

// UnsafeGetVisible requires advertisement read lock
func (adv *MainAdvertisement) UnsafeGetVisible() bool {
	return adv.visible
}

// UnsafeGetHostId requires advertisement read lock
func (adv *MainAdvertisement) UnsafeGetHostId() int32 {
	return adv.hostId
}

func (adv *MainAdvertisement) GetParty() int32 {
	return adv.party
}

// UnsafeGetAppBinaryChecksum requires advertisement read lock
func (adv *MainAdvertisement) UnsafeGetAppBinaryChecksum() int32 {
	return adv.appBinaryChecksum
}

// UnsafeGetDataChecksum requires advertisement read lock
func (adv *MainAdvertisement) UnsafeGetDataChecksum() int32 {
	return adv.dataChecksum
}

// UnsafeGetMatchType requires advertisement read lock
func (adv *MainAdvertisement) UnsafeGetMatchType() uint16 {
	return adv.matchType
}

// UnsafeGetModName requires advertisement read lock
func (adv *MainAdvertisement) UnsafeGetModName() string {
	return adv.modName
}

// UnsafeGetModVersion requires advertisement read lock
func (adv *MainAdvertisement) UnsafeGetModVersion() string {
	return adv.modVersion
}

func (adv *MainAdvertisement) GetIp() string {
	return adv.ip
}

// UnsafeGetVersionFlags requires advertisement read lock
func (adv *MainAdvertisement) UnsafeGetVersionFlags() uint32 {
	return adv.versionFlags
}

// UnsafeGetPlatformSessionId requires advertisement read lock
func (adv *MainAdvertisement) UnsafeGetPlatformSessionId() uint64 {
	return adv.platformSessionId
}

// UnsafeGetObserversDelay requires advertisement read lock
func (adv *MainAdvertisement) UnsafeGetObserversDelay() uint32 {
	return adv.observers.delay
}

// UnsafeGetObserversEnabled requires advertisement read lock
func (adv *MainAdvertisement) UnsafeGetObserversEnabled() bool {
	return adv.observers.enabled
}

func (adv *MainAdvertisement) GetPeers() *i.SafeOrderedMap[int32, Peer] {
	return adv.peers
}

func (advs *MainAdvertisements) newAdvertisement(advFrom *shared.AdvertisementHostRequest, generateXboxSessionId bool, gameId string) *MainAdvertisement {
	adv := &MainAdvertisement{gameId: gameId}
	i.WithRng(func(rand *i.RandReader) {
		adv.ip = fmt.Sprintf("/10.0.11.%d", rand.IntN(254)+1)
	})
	adv.relayRegion = advFrom.RelayRegion
	if gameId != game.AoE3 && generateXboxSessionId {
		// FIXME: This might be just slowing things down as the session is not valid
		var scidEnd string
		switch gameId {
		case game.AoM:
			scidEnd = "00006fe8b971"
		case game.AoE4:
			scidEnd = "00007d18f66e"
		default:
			scidEnd = "000068a451d4"
		}
		adv.xboxSessionId = fmt.Sprintf(
			`{"templateName":"GameSession","name":"%s","scid":"00000000-0000-0000-0000-%s"}`,
			uuid.New().String(),
			scidEnd,
		)
	} else {
		adv.xboxSessionId = "0"
	}
	adv.hostId = advFrom.HostId
	adv.party = advFrom.Party
	adv.race = advFrom.Race
	adv.team = advFrom.Team
	adv.statGroup = advFrom.StatGroup
	adv.lan = i.NumberToBool(advFrom.ServiceType)
	adv.tags.text = make(map[string]string)
	adv.tags.integer = make(map[string]int32)
	adv.peers = i.NewSafeOrderedMap[int32, Peer]()
	adv.UnsafeUpdate(&shared.AdvertisementUpdateRequest{
		AppBinaryChecksum: advFrom.AppBinaryChecksum,
		DataChecksum:      advFrom.DataChecksum,
		ModDllChecksum:    advFrom.ModDllChecksum,
		ModDllFile:        advFrom.ModDllFile,
		ModName:           advFrom.ModName,
		ModVersion:        advFrom.ModVersion,
		VersionFlags:      advFrom.VersionFlags,
		Description:       advFrom.Description,
		AutomatchPollId:   advFrom.AutomatchPollId,
		MapName:           advFrom.MapName,
		Observable:        advFrom.Observable,
		ObserverPassword:  advFrom.ObserverPassword,
		ObserverDelay:     advFrom.ObserverDelay,
		Password:          advFrom.Password,
		Passworded:        advFrom.Passworded,
		Visible:           advFrom.Visible,
		Joinable:          advFrom.Joinable,
		MatchType:         advFrom.MatchType,
		MaxPlayers:        advFrom.MaxPlayers,
		Options:           advFrom.Options,
		SlotInfo:          advFrom.SlotInfo,
		State:             advFrom.State,
	})
	return adv
}

func (advs *MainAdvertisements) Store(advFrom *shared.AdvertisementHostRequest, generateXboxSessionId bool, gameId string) Advertisement {
	adv := advs.newAdvertisement(advFrom, generateXboxSessionId, gameId)
	exists := true
	var storedAdv Advertisement
	for exists {
		i.WithRng(func(rand *i.RandReader) {
			adv.id = rand.Int32()
		})
		exists, storedAdv = advs.store.Store(adv.id, adv, func(_ Advertisement) bool {
			return false
		})
	}
	return storedAdv
}

func (adv *MainAdvertisement) MakeMessage(broadcast bool, content string, messageType uint8, metadata string, sender User, receivers []User) Message {
	return &MainMessage{
		advertisementId: adv.GetId(),
		time:            time.Now().UTC().Unix(),
		broadcast:       broadcast,
		content:         content,
		messageType:     messageType,
		sender:          sender,
		receivers:       receivers,
		metadata:        metadata,
	}
}

// StoreWithId stores a new advertisement using an externally allocated ID.
// It returns false when the ID is already in use.
func (advs *MainAdvertisements) StoreWithId(advFrom *shared.AdvertisementHostRequest, id int32, generateXboxSessionId bool, gameId string) (Advertisement, bool) {
	adv := advs.newAdvertisement(advFrom, generateXboxSessionId, gameId)
	adv.id = id
	exists, storedAdv := advs.store.Store(id, adv, func(_ Advertisement) bool {
		return false
	})
	if exists {
		return nil, false
	}
	return storedAdv, true
}

func (advs *MainAdvertisements) WithReadLock(id int32, action func()) {
	advs.locks.RLock(id)
	defer advs.locks.RUnlock(id)
	action()
}

func (advs *MainAdvertisements) WithWriteLock(id int32, action func()) {
	advs.locks.Lock(id)
	defer advs.locks.Unlock(id)
	action()
}

// UnsafeUpdateMatchmaking applies a host update without letting the dummy
// matchmaking values (no_map, 8 players, matchtype 19) erase the settings that
// the matchmaking server assigned to the advertisement.
func (adv *MainAdvertisement) UnsafeUpdateMatchmaking(advFrom *shared.AdvertisementUpdateRequest) {
	description := adv.description
	mapName := adv.mapName
	maxPlayers := adv.maxPlayers
	matchType := adv.matchType
	adv.UnsafeUpdate(advFrom)
	adv.description = description
	adv.mapName = mapName
	adv.maxPlayers = maxPlayers
	adv.matchType = matchType
	adv.automatchPollId = -1
	if adv.state != 1 {
		// The join handshake must remain possible while the match is being
		// set up, even if the client did not send joinable in this update.
		adv.joinable = true
	}
}

// UnsafeUpdate is safe only if adv has not been stored yet
func (adv *MainAdvertisement) UnsafeUpdate(advFrom *shared.AdvertisementUpdateRequest) {
	adv.automatchPollId = advFrom.AutomatchPollId
	adv.appBinaryChecksum = advFrom.AppBinaryChecksum
	adv.mapName = advFrom.MapName
	adv.description = advFrom.Description
	adv.dataChecksum = advFrom.DataChecksum
	adv.modDll.checksum = advFrom.ModDllChecksum
	adv.modDll.file = advFrom.ModDllFile
	adv.modName = advFrom.ModName
	adv.modVersion = advFrom.ModVersion
	adv.observers.delay = advFrom.ObserverDelay
	adv.observers.enabled = advFrom.Observable
	adv.observers.password = advFrom.ObserverPassword
	adv.password.enabled = advFrom.Passworded
	adv.password.value = advFrom.Password
	adv.visible = advFrom.Visible
	adv.versionFlags = advFrom.VersionFlags
	adv.joinable = advFrom.Joinable
	adv.matchType = advFrom.MatchType
	adv.maxPlayers = advFrom.MaxPlayers
	adv.options = advFrom.Options
	adv.slotInfo = advFrom.SlotInfo
	adv.applyStateFromUpdate(advFrom.State)
}

// applyStateFromUpdate folds the state a host sends in /game/advertisement/update
// into the advertisement.
//
// That request keeps reporting the value captured when the lobby was created
// (state=0 in every captured update, including the ones the client sends right
// after announcing the start), so it must not be able to move the advertisement
// out of the started state: the official service ignores it and keeps reporting
// state=1 with the original startTime. A state=1 here is honoured because older
// clients set the start without calling /game/advertisement/updateState.
func (adv *MainAdvertisement) applyStateFromUpdate(state int8) {
	if adv.state == 1 && state != 1 {
		return
	}
	adv.UnsafeUpdateState(state)
}

func (advs *MainAdvertisements) GetAdvertisement(id int32) (Advertisement, bool) {
	return advs.store.Load(id)
}

// UnsafeNewPeer requires advertisement write lock
func (advs *MainAdvertisements) UnsafeNewPeer(advertisementId int32, advertisementIp string, userId int32, statGroupID int32, party int32, raceID int32, teamID int32) Peer {
	adv, exists := advs.GetAdvertisement(advertisementId)
	if !exists {
		return nil
	}
	peer := NewPeer(advertisementId, advertisementIp, userId, statGroupID, party, raceID, teamID)
	_, storedPeer := adv.GetPeers().Store(peer.GetUserId(), peer, func(_ Peer) bool {
		return false
	})
	return storedPeer
}

// UnsafeRemovePeer requires advertisement write lock
func (advs *MainAdvertisements) UnsafeRemovePeer(advertisementId int32, userId int32) bool {
	adv, exists := advs.GetAdvertisement(advertisementId)
	if !exists {
		return false
	}
	if !adv.GetPeers().Delete(userId) {
		return false
	}
	if adv.GetPeers().Len() == 0 {
		advs.UnsafeDelete(adv)
	}
	return true
}

// UnsafeDelete requires advertisement write lock
func (advs *MainAdvertisements) UnsafeDelete(adv Advertisement) {
	advs.store.Delete(adv.GetId())
}

// UnsafeUpdateState is only safe if advertisement has not been added yet
//
// The match state and the reported start time are owned by
// /game/advertisement/updateState alone. The official service sets the state to
// 1 the first time the client announces the match start and never moves it back
// (the state=0 the client keeps sending in /advertisement/update is ignored) and
// never rewrites startTime afterwards: across the captured traffic no
// advertisement ever changed its start time. Keep both rules here so a later
// state=1 cannot silently re-stamp the timer.
func (adv *MainAdvertisement) UnsafeUpdateState(state int8) {
	previousState := adv.state
	adv.state = state
	if adv.state == 1 && previousState != 1 {
		if adv.startTime == 0 {
			adv.startTime = time.Now().UTC().Unix()
		}
		adv.visible = false
		adv.joinable = false
		adv.observers.userIds = i.NewSafeSet[int32]()
	}
}

// UnsafeSetHostId requires advertisement write lock
func (adv *MainAdvertisement) UnsafeSetHostId(hostId int32) {
	adv.hostId = hostId
}

// UnsafeUpdatePlatformSessionId requires advertisement write lock
func (adv *MainAdvertisement) UnsafeUpdatePlatformSessionId(sessionId uint64) {
	adv.platformSessionId = sessionId
}

func (adv *MainAdvertisement) StartObserving(userId int32) {
	if adv.observers.userIds == nil {
		adv.observers.userIds = i.NewSafeSet[int32]()
	}
	adv.observers.userIds.Store(userId)
}

func (adv *MainAdvertisement) StopObserving(userId int32) {
	if adv.observers.userIds == nil {
		adv.observers.userIds = i.NewSafeSet[int32]()
	}
	adv.observers.userIds.Delete(userId)
}

func (adv *MainAdvertisement) EncodePeers() []i.A {
	peersLen, peers := adv.peers.Values()
	encodedPeers := make([]i.A, peersLen)
	j := 0
	for p := range peers {
		ep := p.Encode()
		if adv.gameId == game.DoW {
			// DoW DE (title=dow1-de, clientLibVersion=196) appends a trailing rating
			// field to each peer entry (8 elements instead of 7).
			ep = append(ep, 0) // rating
		}
		encodedPeers[j] = ep
		j++
	}
	return encodedPeers
}

// UnsafeUpdateTags requires advertisement write lock
func (adv *MainAdvertisement) UnsafeUpdateTags(integer map[string]int32, text map[string]string) {
	adv.tags.integer = integer
	adv.tags.text = text
}

// UnsafeMatchesTags requires advertisement read lock
func (adv *MainAdvertisement) UnsafeMatchesTags(integer map[string]int32, text map[string]string) bool {
	return containsFilter(integer, adv.tags.integer) && containsFilter(text, adv.tags.text)
}

// UnsafeEncode requires advertisement read lock
func (adv *MainAdvertisement) UnsafeEncode(gameId string, clientLibVersion uint16, battleServers BattleServers) i.A {
	var startTime *int64
	if i.NumberToBool(adv.startTime) {
		startTime = &adv.startTime
	} else {
		startTime = nil
	}
	response := i.A{
		adv.id,                // advertisement ID
		adv.platformSessionId, // platform session ID
	}
	if gameId == game.AoE2 || i.SinceTheBalticPowers(gameId, clientLibVersion) || gameId == game.AoM || gameId == game.AoE4 || gameId == game.DoW {
		// goodolggameslobbyid (GoG lobby ID), always 0
		if gameId == game.AoE4 {
			response = append(response, 0)
		} else {
			response = append(response, "0")
		}
		response = append(
			response,
			"", // platform session ID (empty)
			"", // platform match ID (empty)
		)
	}
	response = append(
		response,
		adv.GetXboxSessionId(), // xbox session ID
		adv.hostId,             // host profile ID
		adv.state,              // match state
		adv.description,        // filtered description
	)
	if gameId == game.AoE2 || i.SinceTheBalticPowers(gameId, clientLibVersion) || gameId == game.AoM || gameId == game.AoE4 || gameId == game.DoW {
		response = append(response, adv.description) // filtered description (repeated)
	}
	response = append(
		response,
		i.NewBoolMappedNumberFromBool(adv.visible), // visible (bool as 0/1)
		adv.mapName, // map name
		adv.options, // encoded options
		i.NewBoolMappedNumberFromBool(adv.password.enabled), // password enabled (bool as 0/1)
		adv.maxPlayers,              // max player count
		adv.slotInfo,                // encoded slots
		adv.matchType,               // match type ID
		adv.EncodePeers(),           // match members
		adv.observers.userIds.Len(), // observer count
		0,                           // observermax, can it be 0 so it means without limit?
		i.NewBoolMappedNumberFromBool(adv.observers.enabled), // observers enabled (bool as 0/1)
		adv.observers.delay, // observer delay
		i.NewBoolMappedNumberFromBool(adv.observers.password != ""), // observers password set (bool as 0/1)
	)
	if gameId == game.DoW {
		// DoW DE inserts observerPasswordType (0) between isObserverPassworded and service.
		response = append(response, 0) // observerPasswordType
	}
	response = append(
		response,
		i.NewBoolMappedNumberFromBool(adv.lan), // lan (bool as 0/1)
		startTime,                              // match start time (nil if not started)
		adv.relayRegion,                        // match region
	)
	if adv.lan {
		response = append(response, nil) // battle server name (nil for LAN)
	} else {
		if battleServer, ok := battleServers.Get(adv.relayRegion); ok && battleServer != nil {
			battleServer.AppendName(&response) // battle server name
		} else {
			response = append(response, nil) // battle server name (nil if none)
		}
	}
	return response
}

// EncodeCommunity returns the object the public /community/findAdvertisements
// endpoint lists, plus the profile ids of its members. Requires advertisement
// read lock.
//
// The fields are the ones the live service returns (22 of them, C16). Two of them
// are security-relevant:
//
//   - passwordprotected is a boolean, never adv.password.value;
//   - hasobserverpassword is a boolean, never the observer password itself.
//
// The member list comes from EncodePeers and drops position 6 (the internal
// advertisement IP): the official service does not expose the internal topology
// and neither does this encoder, even though the game's positional encoder does.
// CommunityMatchMember is one entry of the public API's matchmembers[] array.
//
// CivilizationID is the renamed RaceID: the public API uses civilization_id
// where the game protocol uses race_id (C16). The peer's IP, which the
// positional encoding carries, is deliberately absent: it is internal topology
// and the official service does not expose it either.
type CommunityMatchMember struct {
	MatchID        int32 `json:"match_id"`
	ProfileID      int32 `json:"profile_id"`
	Ranking        int32 `json:"ranking"`
	StatGroupID    int32 `json:"statgroup_id"`
	CivilizationID int32 `json:"civilization_id"`
	TeamID         int32 `json:"teamid"`
}

// CommunityMatch is one entry of the public API's matches[] array. Its json tags
// are the wire contract, so it lives next to the advertisement it describes and
// the route only wraps it (§4.a).
//
// The four flags are 0/1 numbers, not JSON booleans: that is what the live
// service sends and what the game protocol uses everywhere else.
type CommunityMatch struct {
	ID                  int32 `json:"id"`
	SteamLobbyID        int64 `json:"steamlobbyid"`
	GoodOldGamesLobbyID int64 `json:"goodoldgameslobbyid"`
	// XboxSessionID is "0" for LAN lobbies and a JSON blob for the Xbox session
	// of the titles that have one, so it is a string either way.
	XboxSessionID       string                 `json:"xboxsessionid"`
	HostProfileID       int32                  `json:"host_profile_id"`
	State               int8                   `json:"state"`
	Description         string                 `json:"description"`
	Visible             uint8                  `json:"visible"`
	MapName             string                 `json:"mapname"`
	Options             string                 `json:"options"`
	PasswordProtected   uint8                  `json:"passwordprotected"`
	MaxPlayers          uint8                  `json:"maxplayers"`
	SlotInfo            string                 `json:"slotinfo"`
	MatchTypeID         uint16                 `json:"matchtype_id"`
	MatchMembers        []CommunityMatchMember `json:"matchmembers"`
	ObserverNum         int                    `json:"observernum"`
	ObserverMax         int32                  `json:"observermax"`
	IsObservable        uint8                  `json:"isobservable"`
	ObserverDelay       uint32                 `json:"observerdelay"`
	HasObserverPassword uint8                  `json:"hasobserverpassword"`
	ServiceType         int32                  `json:"servicetype"`
	RelayServerRegion   string                 `json:"relayserver_region"`
}

// EncodeCommunity renders the advertisement for the public API and returns the
// ids of its members so the caller can build the avatars[] lookup in the same
// pass. It needs the advertisement read lock, like every other Unsafe* access.
func (adv *MainAdvertisement) EncodeCommunity() (CommunityMatch, []int32) {
	peersLen, peers := adv.peers.Values()
	members := make([]CommunityMatchMember, 0, peersLen)
	memberIDs := make([]int32, 0, peersLen)
	for peer := range peers {
		mutable := peer.GetMutable()
		members = append(members, CommunityMatchMember{
			MatchID:        adv.id,
			ProfileID:      peer.GetUserId(),
			Ranking:        -1,
			StatGroupID:    peer.GetStatGroupID(),
			CivilizationID: mutable.RaceID,
			TeamID:         mutable.TeamID,
		})
		memberIDs = append(memberIDs, peer.GetUserId())
	}
	return CommunityMatch{
		ID: adv.id,
		// The server has no Steam or GoG lobby: 0 is what the game's own encoder
		// already reserves for those slots.
		SteamLobbyID:        0,
		GoodOldGamesLobbyID: 0,
		XboxSessionID:       adv.GetXboxSessionId(),
		HostProfileID:       adv.hostId,
		State:               adv.state,
		Description:         adv.description,
		Visible:             i.BoolToNumber(adv.visible),
		MapName:             adv.mapName,
		Options:             adv.options,
		PasswordProtected:   i.BoolToNumber(adv.password.enabled),
		MaxPlayers:          adv.maxPlayers,
		SlotInfo:            adv.slotInfo,
		MatchTypeID:         adv.matchType,
		MatchMembers:        members,
		ObserverNum:         adv.observers.userIds.Len(),
		ObserverMax:         0,
		IsObservable:        i.BoolToNumber(adv.observers.enabled),
		ObserverDelay:       adv.observers.delay,
		HasObserverPassword: i.BoolToNumber(adv.observers.password != ""),
		// The official service reports the service type of the lobby; this
		// server only hosts LAN lobbies through the game client, and 0 is the
		// value it sends.
		ServiceType:       0,
		RelayServerRegion: adv.relayRegion,
	}, memberIDs
}

// LockedForEach calls fn with every advertisement under its read lock, in a
// single pass and with no pagination. It exists so the public API can encode
// lobbies without importing the positional encoder used by the game routes.
func (advs *MainAdvertisements) LockedForEach(fn func(adv Advertisement)) {
	_, iter := advs.store.Values()
	for adv := range iter {
		advId := adv.GetId()
		advs.locks.RLock(advId)
		if fn != nil {
			fn(adv)
		}
		advs.locks.RUnlock(advId)
	}
}

// UnsafeFirstAdvertisement requires advertisement read lock unless only safe advertisement properties are checked
func (advs *MainAdvertisements) UnsafeFirstAdvertisement(matches func(adv Advertisement) bool) Advertisement {
	_, iter := advs.store.Values()
	for adv := range iter {
		if matches(adv) {
			return adv
		}
	}
	return nil
}

func (advs *MainAdvertisements) LockedFindAdvertisementsEncoded(gameId string, clientLibVersion uint16, length int, offset int, preMatchesLocking bool, matches func(adv Advertisement) bool) i.A {
	var res i.A
	_, iter := advs.store.Values()
	for adv := range iter {
		advId := adv.GetId()
		if preMatchesLocking {
			func() {
				advs.locks.RLock(advId)
				defer advs.locks.RUnlock(advId)
				if matches(adv) {
					res = append(res, adv.UnsafeEncode(gameId, clientLibVersion, advs.battleServers))
				}
			}()
		} else {
			advs.WithReadLock(adv.GetId(), func() {
				if matches(adv) {
					res = append(res, adv.UnsafeEncode(gameId, clientLibVersion, advs.battleServers))
				}
			})
		}
	}
	if offset >= len(res) {
		return i.A{}
	}
	if length == 0 {
		length = len(res)
	}
	end := min(length+offset, len(res))
	return res[offset:end]
}

func (advs *MainAdvertisements) GetUserAdvertisement(userId int32) Advertisement {
	return advs.UnsafeFirstAdvertisement(func(adv Advertisement) bool {
		_, peerIter := adv.GetPeers().Keys()
		for usId := range peerIter {
			if usId == userId {
				return true
			}
		}
		return false
	})
}
