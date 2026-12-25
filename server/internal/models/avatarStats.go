package models

import (
	"bytes"
	"encoding/json"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/luskaner/ageServer/common/game"
	i "github.com/luskaner/ageServer/server/internal"
)

// MaxAvatarStatValue is the upper bound of one stored avatar stat. Avatar stat
// values travel as signed 32-bit integers in the client protocol; the store
// keeps int64 for history compatibility and clamps every progression update to
// this range. Negative values clamp to zero as well: lifetime counters and
// highest scores have no meaningful negative state.
const MaxAvatarStatValue int64 = math.MaxInt32

// avatarStatsVersion is the version of the persisted avatar stats document.
//
// Version 0 was a bare map of stat id to AvatarStat. Version 1 wraps the same
// map together with the ids of the match reports already applied to it, so a
// repeated report cannot increment lifetime stats twice and the stats plus the
// ledger are persisted in one document write. Existing version 0 documents are
// upgraded in place without changing any stored stat.
const avatarStatsVersion uint32 = 1

type AvatarStat struct {
	StatID int32 `json:"-"`
	// Read Value with AvatarStats.WithReadLock
	Value int64
	// Read Metadata with AvatarStats.WithReadLock
	Metadata json.RawMessage `json:",omitempty"`
	// Read Metadata with AvatarStats.WithReadLock
	LastUpdated time.Time
}

func NewAvatarStat(statID int32, value int64) AvatarStat {
	return AvatarStat{
		StatID:      statID,
		Value:       value,
		LastUpdated: time.Now().UTC(),
	}
}

func (as *AvatarStat) SetValue(value int64) {
	as.Value = value
	as.LastUpdated = time.Now().UTC()
}

// Encode renders the five-field row the client parses. Absent metadata is the
// empty string the official service sends, never JSON null; genuinely present
// metadata is preserved as received. See issue #650.
func (as *AvatarStat) Encode(profileID int32) i.A {
	metadata := any("")
	if len(as.Metadata) > 0 && !bytes.Equal(bytes.TrimSpace(as.Metadata), []byte("null")) {
		metadata = as.Metadata
	}
	return i.A{
		as.StatID,
		profileID,
		as.Value,
		metadata,
		as.LastUpdated.Unix(),
	}
}

type AvatarStats struct {
	values *i.SafeMap[int32, AvatarStat]
	locks  *i.KeyRWMutex[int32]
	// appliedMatches holds the match ids whose trusted updates were already
	// applied to this profile. It is persisted with the stats document.
	appliedMatches map[int64]struct{}
}

func newEmptyAvatarStats() *AvatarStats {
	return &AvatarStats{
		values:         i.NewSafeMap[int32, AvatarStat](),
		locks:          i.NewKeyRWMutex[int32](),
		appliedMatches: make(map[int64]struct{}),
	}
}

func (as *AvatarStats) ensureInitialized() {
	if as.values == nil {
		as.values = i.NewSafeMap[int32, AvatarStat]()
	}
	if as.locks == nil {
		as.locks = i.NewKeyRWMutex[int32]()
	}
	if as.appliedMatches == nil {
		as.appliedMatches = make(map[int64]struct{})
	}
}

type persistedAvatarStats struct {
	Stats          map[int32]AvatarStat `json:"stats"`
	AppliedMatches []int64              `json:"appliedMatches,omitempty"`
}

func (as *AvatarStats) MarshalJSON() ([]byte, error) {
	as.ensureInitialized()
	data := make(map[int32]AvatarStat, as.values.Len())
	for stat := range as.values.Values() {
		data[stat.StatID] = stat
	}
	applied := slices.Sorted(maps.Keys(as.appliedMatches))
	return json.Marshal(persistedAvatarStats{
		Stats:          data,
		AppliedMatches: applied,
	})
}

func (as *AvatarStats) UnmarshalJSON(b []byte) error {
	as.values = i.NewSafeMap[int32, AvatarStat]()
	as.locks = i.NewKeyRWMutex[int32]()
	as.appliedMatches = make(map[int64]struct{})
	trimmed := bytes.TrimSpace(b)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &envelope); err != nil {
		return err
	}
	var data map[int32]AvatarStat
	if rawStats, ok := envelope["stats"]; ok {
		if err := json.Unmarshal(rawStats, &data); err != nil {
			return err
		}
		if rawApplied, ok := envelope["appliedMatches"]; ok {
			var applied []int64
			if err := json.Unmarshal(rawApplied, &applied); err != nil {
				return err
			}
			for _, matchID := range applied {
				as.appliedMatches[matchID] = struct{}{}
			}
		}
	} else {
		// Version 0: the document is the bare map statID -> AvatarStat.
		if err := json.Unmarshal(trimmed, &data); err != nil {
			return err
		}
	}
	for id, stat := range data {
		stat.StatID = id
		as.values.Store(stat.StatID, stat, func(stored AvatarStat) bool {
			return true
		})
	}
	return nil
}

func (as *AvatarStats) GetStat(id int32) (AvatarStat, bool) {
	as.ensureInitialized()
	return as.values.Load(id)
}

// AddStat Must be ensured that the stat does not already exist
func (as *AvatarStats) AddStat(avatarStat AvatarStat) {
	as.ensureInitialized()
	as.values.Store(avatarStat.StatID, avatarStat, func(stored AvatarStat) bool {
		return false
	})
}

// Replace swaps every stored stat for the provided list. Callers hold the
// AvatarStats lock through PersistentJsonData.WithReadWrite. The applied-match
// ledger is kept so an official refresh does not let an old local report be
// applied a second time.
func (as *AvatarStats) Replace(stats []AvatarStat) {
	as.ensureInitialized()
	as.values = i.NewSafeMap[int32, AvatarStat]()
	as.locks = i.NewKeyRWMutex[int32]()
	for _, stat := range stats {
		as.values.Store(stat.StatID, stat, func(AvatarStat) bool {
			return true
		})
	}
}

// HasAppliedMatch reports whether the trusted updates of matchID were already
// applied to this profile.
func (as *AvatarStats) HasAppliedMatch(matchID int64) bool {
	if as == nil || matchID == 0 || as.appliedMatches == nil {
		return false
	}
	_, ok := as.appliedMatches[matchID]
	return ok
}

func (as *AvatarStats) markAppliedMatch(matchID int64) {
	if matchID == 0 {
		return
	}
	if as.appliedMatches == nil {
		as.appliedMatches = make(map[int64]struct{})
	}
	as.appliedMatches[matchID] = struct{}{}
}

// AvatarStatUpdateMode selects how a trusted update combines with the stored
// value.
type AvatarStatUpdateMode int

const (
	// AvatarStatUpdateAbsolute replaces the stored value with Value (clamped).
	AvatarStatUpdateAbsolute AvatarStatUpdateMode = iota
	// AvatarStatUpdateDelta adds Value to the stored value (clamped).
	AvatarStatUpdateDelta
	// AvatarStatUpdateMaximum keeps the larger of the stored value and Value
	// (clamped).
	AvatarStatUpdateMaximum
)

// AvatarStatUpdate is one absolute, delta or maximum update to a stat.
type AvatarStatUpdate struct {
	StatID int32
	Value  int64
	Mode   AvatarStatUpdateMode
}

// ClampAvatarStatValue brings a value into the valid avatar-stat range.
func ClampAvatarStatValue(value int64) int64 {
	if value < 0 {
		return 0
	}
	if value > MaxAvatarStatValue {
		return MaxAvatarStatValue
	}
	return value
}

// AddAvatarStatValue adds delta to current and clamps the result, saturating
// instead of overflowing.
func AddAvatarStatValue(current, delta int64) int64 {
	current = ClampAvatarStatValue(current)
	if delta > 0 {
		if current >= MaxAvatarStatValue || delta > MaxAvatarStatValue-current {
			return MaxAvatarStatValue
		}
		return current + delta
	}
	if delta < 0 {
		if current <= 0 || delta <= -current {
			return 0
		}
		return current + delta
	}
	return current
}

// ApplyUpdates applies trusted updates atomically to the in-memory document
// and records matchID in the same document. Callers hold the AvatarStats lock
// through PersistentJsonData.WithReadWrite, so the stats and the applied-match
// ledger are persisted together by one document write.
//
// Updates for stat ids rejected by allowed are ignored (nil accepts every id).
// Unknown modes and no-op updates are ignored. When matchID was already
// applied, nothing changes and applied is false. The returned changes are one
// entry per changed stat, in first-update order, so callers can emit one push
// per stat.
func (as *AvatarStats) ApplyUpdates(matchID int64, updates []AvatarStatUpdate, allowed func(statID int32) bool) (changes []AvatarStat, applied bool) {
	as.ensureInitialized()
	if as.HasAppliedMatch(matchID) {
		return nil, false
	}
	changed := make(map[int32]AvatarStat)
	var order []int32
	for _, update := range updates {
		if allowed != nil && !allowed(update.StatID) {
			continue
		}
		existing, exists := as.GetStat(update.StatID)
		current := int64(0)
		if exists {
			current = ClampAvatarStatValue(existing.Value)
		}
		var next int64
		var changedValue bool
		switch update.Mode {
		case AvatarStatUpdateAbsolute:
			next = ClampAvatarStatValue(update.Value)
			changedValue = !exists || existing.Value != next
		case AvatarStatUpdateDelta:
			next = AddAvatarStatValue(current, update.Value)
			changedValue = !exists || existing.Value != next
		case AvatarStatUpdateMaximum:
			candidate := ClampAvatarStatValue(update.Value)
			if exists && candidate <= current {
				continue
			}
			next = candidate
			changedValue = true
		default:
			continue
		}
		if !changedValue {
			continue
		}
		var updated AvatarStat
		if exists {
			updated = existing
			updated.SetValue(next)
		} else {
			updated = NewAvatarStat(update.StatID, next)
		}
		as.values.Store(update.StatID, updated, func(AvatarStat) bool {
			return true
		})
		if _, seen := changed[update.StatID]; !seen {
			order = append(order, update.StatID)
		}
		changed[update.StatID] = updated
	}
	if len(order) == 0 {
		return nil, false
	}
	if matchID != 0 {
		as.markAppliedMatch(matchID)
		applied = true
	}
	changes = make([]AvatarStat, 0, len(order))
	for _, statID := range order {
		changes = append(changes, changed[statID])
	}
	return changes, applied
}

func (as *AvatarStats) Encode(profileId int32) i.A {
	result := i.A{}
	for val := range as.values.Values() {
		result = append(result, val.Encode(profileId))
	}
	return result
}

// EncodeCommunity returns the avatar statistics as the objects the public
// /community API uses: {profile_id, avatarstat_id, value, lastupdated}.
//
// It is a separate encoder on purpose. Encode is the positional 5-field row the
// game client parses, and it includes the metadata blob, which the official
// public API does not return (§2.c, C2). Keeping both in this type is what lets
// the encoder reach the unexported values without exposing the map.
// CommunityAvatarStat is one entry of the public API's avatarStatsForProfile
// array. It lives here, next to the stored stat, because the public route cannot
// be referenced from this package; the json tags are the wire contract.
//
// AvatarStatID and LastUpdated are spelled the way the live service spells them
// (C2), and the metadata blob the stored stat carries is deliberately absent.
type CommunityAvatarStat struct {
	ProfileID    int32 `json:"profile_id"`
	AvatarStatID int32 `json:"avatarstat_id"`
	Value        int64 `json:"value"`
	LastUpdated  int64 `json:"lastupdated"`
}

// EncodeCommunity renders the stats of one profile for the public API.
func (as *AvatarStats) EncodeCommunity(profileID int32) []CommunityAvatarStat {
	result := make([]CommunityAvatarStat, 0, as.values.Len())
	for val := range as.values.Values() {
		result = append(result, CommunityAvatarStat{
			ProfileID:    profileID,
			AvatarStatID: val.StatID,
			Value:        val.Value,
			LastUpdated:  val.LastUpdated.Unix(),
		})
	}
	return result
}

func newAvatarStats(values map[int32]int64) *AvatarStats {
	avatarStats := newEmptyAvatarStats()
	for id, value := range values {
		avatarStats.values.Store(id, AvatarStat{
			StatID:      id,
			Value:       value,
			LastUpdated: time.Now().UTC(),
		}, func(stored AvatarStat) bool {
			return true
		})
	}
	return avatarStats
}

type AvatarStatsUpgradableDefaultData struct {
	InitialUpgradableDefaultData[*AvatarStats]
	gameId                 string
	avatarStatsDefinitions AvatarStatDefinitions
}

func NewAvatarStatsUpgradableDefaultData(gameId string, definitions AvatarStatDefinitions) *AvatarStatsUpgradableDefaultData {
	return &AvatarStatsUpgradableDefaultData{
		InitialUpgradableDefaultData: InitialUpgradableDefaultData[*AvatarStats]{},
		gameId:                       gameId,
		avatarStatsDefinitions:       definitions,
	}
}

// CurrentVersion reports the version of the documents Default builds.
func (a *AvatarStatsUpgradableDefaultData) CurrentVersion() uint32 {
	return avatarStatsVersion
}

// ObjectOfVersion returns the stored document ready to be upgraded. Version 0
// and version 1 both decode through AvatarStats.UnmarshalJSON.
func (a *AvatarStatsUpgradableDefaultData) ObjectOfVersion(_ uint32) any {
	return newEmptyAvatarStats()
}

// UpgradeToNextVersion keeps every stored stat and only ensures the ledger
// structure exists. Enabling progression therefore never resets a profile.
func (a *AvatarStatsUpgradableDefaultData) UpgradeToNextVersion(_ uint32, oldObject any) *AvatarStats {
	stats, ok := oldObject.(*AvatarStats)
	if !ok || stats == nil {
		return newEmptyAvatarStats()
	}
	stats.ensureInitialized()
	return stats
}

// Default returns the initial avatar stats of a new profile.
//
// With [Progression] Enabled=false (the default) the legacy 2.1.0 seeded
// values are preserved exactly. In progressive mode new profiles start empty:
// no seeded victories, offline games or maximum Gauntlet rewards. Existing
// profiles never go through Default and are upgraded without changes.
func (a *AvatarStatsUpgradableDefaultData) Default() *AvatarStats {
	if i.ProgressionMasterEnabled() {
		return newEmptyAvatarStats()
	}
	var values map[string]int64
	switch a.gameId {
	case game.AoE2:
		// TODO: Remove the ones not needed
		values = map[string]int64{
			"STAT_NUM_MVP_AWARDS":           0,
			"STAT_HIGHEST_SCORE_TOTAL":      0,
			"STAT_HIGHEST_SCORE_ECONOMIC":   0,
			"STAT_HIGHEST_SCORE_TECHNOLOGY": 0,
			"STAT_CAREER_UNITS_KILLED":      0,
			"STAT_CAREER_UNITS_LOST":        0,
			"STAT_CAREER_UNITS_CONVERTED":   0,
			"STAT_CAREER_BUILDINGS_RAZED":   0,
			"STAT_CAREER_BUILDINGS_LOST":    0,
			"STAT_CAREER_NUM_CASTLES":       0,
			"STAT_GAMES_PLAYED_ONLINE":      0,
			"STAT_ELO_XRM_WINS":             0,
			"STAT_POP_CAP_200_MP":           0,
			"STAT_POP_PEAK_200_MP":          0,
			"STAT_TOTAL_GAMES":              0,
			"STAT_GAMES_PLAYED_OFFLINE":     2000,
		}
		for stat := range a.avatarStatsDefinitions.Names() {
			if strings.HasPrefix(stat, "STAT_VICTORY_") {
				values[stat] = 100
			}
		}
	case game.AoM:
		values = map[string]int64{
			"STAT_GAUNTLET_REWARD_XP":     2_147_483_647,
			"STAT_GAUNTLET_REWARD_FAVOUR": 19_500,
		}
	default:
		values = map[string]int64{}
	}
	intValues := make(map[int32]int64, len(values))
	for k, v := range values {
		if id, ok := a.avatarStatsDefinitions.GetIdByName(k); ok {
			intValues[id] = v
		}
	}
	return newAvatarStats(intValues)
}
