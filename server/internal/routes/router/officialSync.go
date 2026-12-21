package router

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/common/game"
	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/logger"
	"github.com/luskaner/ageServer/server/internal/models"
)

const officialSyncClientTimeout = 10 * time.Second

// officialRequester is the part of the official session the background refresh
// uses. It is an interface so the sync can be tested without TLS or a network.
type officialRequester interface {
	get(path string, query url.Values) (i.A, bool)
}

type officialSession interface {
	officialRequester
	logout()
}

// officialClient carries the authenticated official session. Every request
// advances callNum, and the session is logged out when the refresh ends.
type officialClient struct {
	client    *http.Client
	host      string
	sessionID string
	callNum   int
}

func (c *officialClient) nextCallNum() int {
	n := c.callNum
	c.callNum++
	return n
}

func (c *officialClient) do(method, path string, query, form url.Values) (i.A, bool) {
	if c.client == nil {
		return nil, false
	}
	target := &url.URL{Scheme: "https", Host: c.host, Path: path}
	values := url.Values{}
	values.Set("callNum", strconv.Itoa(c.nextCallNum()))
	values.Set("connect_id", c.sessionID)
	values.Set("sessionID", c.sessionID)
	for key, entries := range query {
		for _, entry := range entries {
			values.Add(key, entry)
		}
	}
	target.RawQuery = values.Encode()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequest(method, target.String(), body)
	if err != nil {
		return nil, false
	}
	req.Header.Set("User-Agent", common.UserAgent())
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Pragma", "no-cache")
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	i.OmitOfficialRequestHeaders(req.Header, i.ProxyServiceMain)
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, false
	}
	defer func() {
		_ = resp.Body.Close()
	}()
	if resp.StatusCode != http.StatusOK {
		return nil, false
	}
	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, false
	}
	var decoded i.A
	if err = json.Unmarshal(payload, &decoded); err != nil || len(decoded) == 0 {
		return nil, false
	}
	code, ok := i.NumberToInt64(decoded[0])
	if !ok || code != common.ErrSuccess {
		return nil, false
	}
	return decoded, true
}

func (c *officialClient) get(path string, query url.Values) (i.A, bool) {
	return c.do(http.MethodGet, path, query, nil)
}

func (c *officialClient) logout() {
	if c.client == nil {
		return
	}
	form := url.Values{}
	form.Set("callNum", strconv.Itoa(c.nextCallNum()))
	form.Set("connect_id", c.sessionID)
	form.Set("sessionID", c.sessionID)
	target := &url.URL{Scheme: "https", Host: c.host, Path: "/game/login/logout"}
	encoded := form.Encode()
	req, err := http.NewRequest(http.MethodPost, target.String(), strings.NewReader(encoded))
	if err != nil {
		return
	}
	req.Header.Set("User-Agent", common.UserAgent())
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	i.OmitOfficialRequestHeaders(req.Header, i.ProxyServiceMain)
	req.ContentLength = int64(len(encoded))
	resp, err := c.client.Do(req)
	if err != nil {
		return
	}
	_ = resp.Body.Close()
}

// officialSync refreshes the personal documents of one user from the official
// service after the local platformlogin has answered.
type officialSync struct {
	upstream       officialSession
	user           models.User
	title          string
	profileID      int32
	authProfileRow i.A
}

func runOfficialBackgroundSync(s officialSync) {
	if s.upstream == nil || s.user == nil {
		return
	}
	if c, ok := s.upstream.(*officialClient); ok && c.client != nil {
		defer c.client.CloseIdleConnections()
	}
	defer s.upstream.logout()
	defer func() {
		if recovered := recover(); recovered != nil {
			logger.Printf("official data sync failed: %v\n", recovered)
		}
	}()
	s.run()
}

func (s officialSync) run() {
	if len(s.authProfileRow) > 0 {
		s.cacheProfileFromRow(s.authProfileRow)
	}
	if s.title != game.AoE1 {
		s.syncPersonalStat()
		s.syncChallenges()
		s.syncItems()
		s.syncLoadouts()
		s.syncProfileProperties()
	}
	s.syncAchievements()
}

func (s officialSync) syncPersonalStat() {
	if s.profileID == 0 {
		return
	}
	resp, ok := s.upstream.get("/game/Leaderboard/getPersonalStat", url.Values{
		"profileids": {fmt.Sprintf("[%d]", s.profileID)},
	})
	if !ok {
		return
	}
	if profiles, ok := resp[2].(i.A); ok {
		if row, found := firstProfileRow(profiles, s.profileID); found {
			s.cacheProfileFromRow(row)
		}
	}
	if statsRows, ok := resp[4].(i.A); ok {
		if stats, ok := parseOfficialAvatarStats(statsRows, s.profileID); ok {
			s.cacheAvatarStats(stats)
		}
	}
}

func (s officialSync) syncAchievements() {
	query := url.Values{}
	if s.profileID != 0 {
		query.Set("profileIDs", fmt.Sprintf("[%d]", s.profileID))
	}
	resp, ok := s.upstream.get("/game/Achievement/getAchievements", query)
	if !ok {
		return
	}
	rows, ok := parseOfficialAchievements(resp, s.profileID)
	if !ok {
		return
	}
	store := s.user.GetAchievements()
	if store == nil {
		return
	}
	if err := store.WithReadWrite(func(data *models.Achievements) error {
		if data == nil {
			return nil
		}
		data.Synced = true
		data.Rows = rows
		return nil
	}); err != nil {
		return
	}
	setOfficialFlag(s.user, func(data *models.OfficialData) {
		data.Achievements = true
	})
}

func (s officialSync) syncChallenges() {
	resp, ok := s.upstream.get("/game/Challenge/getChallengeProgress", nil)
	if !ok {
		return
	}
	rows, ok := parseOfficialChallengeProgress(resp)
	if !ok {
		return
	}
	store := s.user.GetChallengeProgress()
	if store == nil {
		return
	}
	if err := store.WithReadWrite(func(data *[]models.ChallengeProgress) error {
		if data == nil {
			return nil
		}
		*data = rows
		return nil
	}); err != nil {
		return
	}
	setOfficialFlag(s.user, func(data *models.OfficialData) {
		data.Challenges = true
	})
}

func (s officialSync) syncItems() {
	query := url.Values{}
	if s.profileID != 0 {
		query.Set("profileIDs", fmt.Sprintf("[%d]", s.profileID))
	}
	resp, ok := s.upstream.get("/game/item/getInventoryByProfileIDs", query)
	if !ok {
		return
	}
	itemRows, ok := parseOfficialInventoryRows(resp, s.profileID)
	if !ok {
		return
	}
	store := s.user.GetItems()
	if store == nil {
		return
	}
	if err := store.WithReadWrite(func(items *map[int32]*models.MainItem) error {
		if items == nil {
			return nil
		}
		clear(*items)
		for _, row := range itemRows {
			item := models.NewMainItemFromRaw(row)
			if item != nil {
				(*items)[item.GetId()] = item
			}
		}
		return nil
	}); err != nil {
		return
	}
	setOfficialFlag(s.user, func(data *models.OfficialData) {
		data.Items = true
	})
}

func (s officialSync) syncLoadouts() {
	resp, ok := s.upstream.get("/game/item/getItemLoadouts", nil)
	if !ok {
		return
	}
	loadouts, ok := parseOfficialLoadouts(resp)
	if !ok {
		return
	}
	store := s.user.GetItemLoadouts()
	if store == nil {
		return
	}
	if err := store.WithReadWrite(func(data *models.MainItemLoadouts) error {
		if data == nil {
			return nil
		}
		data.ItemLoadouts = loadouts
		return nil
	}); err != nil {
		return
	}
	setOfficialFlag(s.user, func(data *models.OfficialData) {
		data.Loadouts = true
	})
}

// officialProfilePropertyKeys are the profile properties the clients are known
// to read. The official API returns one property per request, so the sync asks
// only for these known keys.
var officialProfilePropertyKeys = []string{
	"appearOffline",
	"PlayFabID",
	"HaveShownNativeCivDisclaimer",
}

func (s officialSync) syncProfileProperties() {
	store := s.user.GetProfileProperties()
	if store == nil || s.profileID == 0 {
		return
	}
	values := make(map[string]string)
	seen := make(map[string]bool)
	for _, key := range officialProfilePropertyKeys {
		query := url.Values{}
		query.Set("profile_id", strconv.FormatInt(int64(s.profileID), 10))
		query.Set("property_id", key)
		resp, ok := s.upstream.get("/game/account/getProfileProperty", query)
		if !ok {
			continue
		}
		seen[key] = true
		if value, ok := parseOfficialProfileProperty(resp); ok {
			values[key] = value
		}
	}
	if len(seen) == 0 {
		return
	}
	_ = store.WithReadWrite(func(data *map[string]string) error {
		if data == nil {
			return nil
		}
		if *data == nil {
			*data = map[string]string{}
		}
		for key := range seen {
			if value, ok := values[key]; ok {
				(*data)[key] = value
			} else {
				delete(*data, key)
			}
		}
		return nil
	})
}

func (s officialSync) cacheProfileFromRow(row i.A) {
	xp, level, region, metadata, ok := parseOfficialProfileRow(row)
	if !ok {
		return
	}
	store := s.user.GetProfileInfo()
	if store != nil {
		if err := store.WithReadWrite(func(data *models.ProfileInfo) error {
			if data == nil {
				return nil
			}
			data.Synced = true
			data.XP = xp
			data.Level = level
			data.Region = region
			return nil
		}); err != nil {
			return
		}
	}
	if metadata != nil {
		if avatarStore := s.user.GetAvatarMetadata(); avatarStore != nil {
			_ = avatarStore.WithReadWrite(func(data *string) error {
				if data != nil {
					*data = *metadata
				}
				return nil
			})
		}
	}
	setOfficialFlag(s.user, func(data *models.OfficialData) {
		data.Profile = true
	})
}

func (s officialSync) cacheAvatarStats(stats []models.AvatarStat) {
	store := s.user.GetAvatarStats()
	if store == nil {
		return
	}
	if err := store.WithReadWrite(func(data *models.AvatarStats) error {
		if data != nil {
			data.Replace(stats)
		}
		return nil
	}); err != nil {
		return
	}
	setOfficialFlag(s.user, func(data *models.OfficialData) {
		data.AvatarStats = true
	})
}

func setOfficialFlag(user models.User, set func(*models.OfficialData)) {
	store := user.GetOfficialData()
	if store == nil {
		return
	}
	_ = store.WithReadWrite(func(data *models.OfficialData) error {
		if data != nil {
			set(data)
		}
		return nil
	})
}

// authProfileRow extracts the logged-in profile row from the official
// platformlogin answer (profiles[0]).
func authProfileRow(authResp i.A) (i.A, bool) {
	profiles, ok := safeNestedArray(authResp, 5)
	if !ok || len(profiles) == 0 {
		return nil, false
	}
	row, ok := profiles[0].(i.A)
	return row, ok
}

func profileRowID(row i.A) (int32, bool) {
	if len(row) < 2 {
		return 0, false
	}
	id, ok := i.NumberToInt64(row[1])
	if !ok {
		return 0, false
	}
	return int32(id), true
}

func firstProfileRow(rows i.A, profileID int32) (i.A, bool) {
	var fallback i.A
	for _, raw := range rows {
		row, ok := raw.(i.A)
		if !ok {
			continue
		}
		if fallback == nil {
			fallback = row
		}
		if id, ok := profileRowID(row); ok && profileID != 0 && id == profileID {
			return row, true
		}
	}
	if fallback != nil {
		return fallback, true
	}
	return nil, false
}

// parseOfficialProfileRow reads the progression and metadata slots of a
// GameProfileRow. Rows of client library 190+ carry sanitizedAlias between
// alias and clanName (15 slots); older rows and AoE1 have 14.
func parseOfficialProfileRow(row i.A) (uint32, uint16, uint8, *string, bool) {
	if len(row) < 14 {
		return 0, 0, 0, nil, false
	}
	offset := 0
	if len(row) >= 15 {
		offset = 1
	}
	xpRaw, ok := i.NumberToInt64(row[7+offset])
	if !ok || xpRaw < 0 {
		return 0, 0, 0, nil, false
	}
	levelRaw, ok := i.NumberToInt64(row[8+offset])
	if !ok || levelRaw < 0 {
		return 0, 0, 0, nil, false
	}
	regionRaw, ok := i.NumberToInt64(row[9+offset])
	if !ok || regionRaw < 0 {
		return 0, 0, 0, nil, false
	}
	var metadata *string
	if value, ok := row[3].(string); ok {
		copied := value
		metadata = &copied
	}
	return uint32(xpRaw), uint16(levelRaw), uint8(regionRaw), metadata, true
}

func parseOfficialAvatarStats(rows i.A, profileID int32) ([]models.AvatarStat, bool) {
	stats := make([]models.AvatarStat, 0, len(rows))
	for _, raw := range rows {
		row, ok := raw.(i.A)
		if !ok || len(row) < 5 {
			continue
		}
		statID, ok := i.NumberToInt64(row[0])
		if !ok {
			continue
		}
		if rowProfileID, ok := i.NumberToInt64(row[1]); ok && profileID != 0 && int32(rowProfileID) != profileID {
			continue
		}
		value, ok := i.NumberToInt64(row[2])
		if !ok {
			continue
		}
		var metadata json.RawMessage
		if row[3] != nil {
			if encoded, err := json.Marshal(row[3]); err == nil {
				metadata = encoded
			}
		}
		lastUpdated := time.Now().UTC()
		if updated, ok := i.NumberToInt64(row[4]); ok && updated > 0 {
			lastUpdated = time.Unix(updated, 0).UTC()
		}
		stats = append(stats, models.AvatarStat{
			StatID:      int32(statID),
			Value:       value,
			Metadata:    metadata,
			LastUpdated: lastUpdated,
		})
	}
	return stats, true
}

func parseOfficialAchievements(resp i.A, profileID int32) ([]models.Achievement, bool) {
	entries, ok := resp[1].(i.A)
	if !ok {
		return nil, false
	}
	var selected i.A
	found := false
	for _, raw := range entries {
		entry, ok := raw.(i.A)
		if !ok || len(entry) < 2 {
			continue
		}
		rows, rowsOk := entry[1].(i.A)
		if !rowsOk {
			continue
		}
		if id, idOk := i.NumberToInt64(entry[0]); idOk && profileID != 0 && int32(id) == profileID {
			selected = rows
			found = true
			break
		}
		if !found {
			selected = rows
			found = true
		}
	}
	if !found {
		return nil, false
	}
	result := make([]models.Achievement, 0, len(selected))
	for _, raw := range selected {
		row, ok := raw.(i.A)
		if !ok || len(row) < 2 {
			continue
		}
		id, ok := i.NumberToInt64(row[0])
		if !ok {
			continue
		}
		date, _ := i.NumberToInt64(row[1])
		result = append(result, models.Achievement{
			ID:           int32(id),
			AchievedDate: date,
		})
	}
	return result, true
}

func parseOfficialChallengeProgress(resp i.A) ([]models.ChallengeProgress, bool) {
	rawRows, ok := resp[1].(i.A)
	if !ok {
		return nil, false
	}
	result := make([]models.ChallengeProgress, 0, len(rawRows))
	for _, raw := range rawRows {
		row, ok := raw.(i.A)
		if !ok || len(row) < 7 {
			continue
		}
		progressID, ok := i.NumberToInt64(row[0])
		if !ok {
			continue
		}
		definitionID, ok := i.NumberToInt64(row[1])
		if !ok {
			continue
		}
		completionCount, _ := i.NumberToInt64(row[2])
		progress, _ := i.NumberToInt64(row[3])
		var expiry any
		if row[4] != nil {
			if value, ok := i.NumberToInt64(row[4]); ok {
				expiry = value
			}
		}
		var lastCompleted any
		if row[5] != nil {
			if value, ok := i.NumberToInt64(row[5]); ok {
				lastCompleted = value
			}
		}
		var assigned any
		if row[6] != nil {
			if value, ok := i.NumberToInt64(row[6]); ok {
				assigned = value
			}
		}
		result = append(result, models.ChallengeProgress{
			"progressID": progressID,
			models.ChallengeProgressFieldDefinitionID:      definitionID,
			models.ChallengeProgressFieldCompletionCount:   completionCount,
			models.ChallengeProgressFieldProgress:          progress,
			models.ChallengeProgressFieldExpiryTime:        expiry,
			models.ChallengeProgressFieldLastCompletedTime: lastCompleted,
			models.ChallengeProgressFieldAssignedTime:      assigned,
		})
	}
	return result, true
}

// parseOfficialInventoryRows accepts both inventory envelope shapes:
// [["<profileID>", [item rows...]], ...] (the documented one) and a bare
// array of item rows.
func parseOfficialInventoryRows(resp i.A, profileID int32) ([]i.A, bool) {
	inventories, ok := resp[1].(i.A)
	if !ok {
		return nil, false
	}
	if len(inventories) == 0 {
		return nil, true
	}
	wrapped := false
	for _, raw := range inventories {
		entry, ok := raw.(i.A)
		if !ok || len(entry) < 2 {
			continue
		}
		if _, ok := entry[1].(i.A); ok {
			wrapped = true
			break
		}
	}
	if !wrapped {
		rows := make([]i.A, 0, len(inventories))
		for _, raw := range inventories {
			if row, ok := raw.(i.A); ok {
				rows = append(rows, row)
			}
		}
		return rows, true
	}
	var fallback []i.A
	for _, raw := range inventories {
		entry, ok := raw.(i.A)
		if !ok || len(entry) < 2 {
			continue
		}
		var rows []i.A
		if entry[1] != nil {
			parsedRows, rowsOk := entry[1].(i.A)
			if !rowsOk {
				continue
			}
			for _, parsed := range parsedRows {
				if row, ok := parsed.(i.A); ok {
					rows = append(rows, row)
				}
			}
		}
		if rows == nil {
			rows = []i.A{}
		}
		if fallback == nil {
			fallback = rows
		}
		if id, ok := queryProfileID(entry[0]); ok && profileID != 0 && id == profileID {
			return rows, true
		}
	}
	if fallback != nil {
		return fallback, true
	}
	return nil, false
}

func queryProfileID(value any) (int32, bool) {
	if id, ok := i.NumberToInt64(value); ok {
		return int32(id), true
	}
	if text, ok := value.(string); ok {
		parsed, err := strconv.ParseInt(strings.Trim(text, `"`), 10, 32)
		if err == nil {
			return int32(parsed), true
		}
	}
	return 0, false
}

func parseOfficialLoadouts(resp i.A) (map[int32]models.ItemLoadout, bool) {
	result := make(map[int32]models.ItemLoadout)
	if resp[1] == nil {
		return result, true
	}
	rawRows, ok := resp[1].(i.A)
	if !ok {
		return nil, false
	}
	for _, raw := range rawRows {
		row, ok := raw.(i.A)
		if !ok {
			continue
		}
		loadout, ok := models.NewMainItemLoadoutFromRaw(row)
		if !ok {
			continue
		}
		result[loadout.LoadoutID] = loadout
	}
	return result, true
}

func parseOfficialProfileProperty(resp i.A) (string, bool) {
	values, ok := resp[1].(i.A)
	if !ok || len(values) == 0 {
		return "", false
	}
	value, ok := values[0].(string)
	return value, ok
}
