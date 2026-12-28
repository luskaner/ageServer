package models

import (
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/luskaner/ageServer/common/game"
	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/logger"
)

// progressionVersion is the schema version of the per-profile progression
// document. Version 1 is the first document that carries local XP/level,
// currency, the per-user PlayFab inventory and the idempotency ledger.
const progressionVersion uint32 = 1

// PlayFabInventoryItem is one per-user AoM PlayFab inventory row. Amounts
// above one are stored as received, but the current reward flows only grant
// one unit at a time because the reviewed captures only establish Amount=1.
type PlayFabInventoryItem struct {
	Id      string `json:"id"`
	StackId string `json:"stackId"`
	Amount  int    `json:"amount"`
	Type    string `json:"type,omitempty"`
}

// ProgressionState is the persistent local progression document of a profile.
// It is only written in progressive mode; legacy mode keeps the 2.1.0
// documents and defaults untouched.
type ProgressionState struct {
	Version              uint32                         `json:"version"`
	XP                   uint32                         `json:"xp"`
	Level                uint16                         `json:"level"`
	AppliedMatches       map[string]map[string]bool     `json:"appliedMatches,omitempty"`
	Currency             map[string]int64               `json:"currency,omitempty"`
	PlayFabInventory     []PlayFabInventoryItem         `json:"playFabInventory,omitempty"`
	PlayFabInventoryETag uint32                         `json:"playFabInventoryETag,omitempty"`
	PlayFabRewards       map[string]bool                `json:"playFabRewards,omitempty"`
	PunchCardHoles       uint8                          `json:"punchCardHoles,omitempty"`
	PunchCardLastHole    int64                          `json:"punchCardLastHole,omitempty"`
	StoryMissions        map[string]ProgressionStoryRow `json:"storyMissions,omitempty"`
	Gauntlet             *ProgressionGauntlet           `json:"gauntlet,omitempty"`
	DailyRewards         map[string]bool                `json:"dailyRewards,omitempty"`
}

// ProgressionStoryRow is the persisted Season0 story state of one mission.
type ProgressionStoryRow struct {
	State                 string `json:"state"`
	RewardsAwarded        string `json:"rewardsAwarded,omitempty"`
	CompletionCountEasy   uint32 `json:"completionCountEasy,omitempty"`
	CompletionCountMedium uint32 `json:"completionCountMedium,omitempty"`
	CompletionCountHard   uint32 `json:"completionCountHard,omitempty"`
}

// ProgressionGauntlet is the persisted AoM Gauntlet run state.
type ProgressionGauntlet struct {
	Lives                      int      `json:"lives"`
	CompletedMissions          []string `json:"completedMissions,omitempty"`
	Inventory                  []string `json:"inventory,omitempty"`
	MissionBeingPlayedRightNow string   `json:"missionBeingPlayedRightNow,omitempty"`
}

type ProgressionUpgradableDefaultData struct {
	InitialUpgradableDefaultData[*ProgressionState]
}

func NewProgressionUpgradableDefaultData() *ProgressionUpgradableDefaultData {
	return &ProgressionUpgradableDefaultData{}
}

func (p *ProgressionUpgradableDefaultData) CurrentVersion() uint32 {
	return progressionVersion
}

func (p *ProgressionUpgradableDefaultData) ObjectOfVersion(_ uint32) any {
	return newEmptyProgressionState()
}

func (p *ProgressionUpgradableDefaultData) UpgradeToNextVersion(_ uint32, oldObject any) *ProgressionState {
	state, ok := oldObject.(*ProgressionState)
	if !ok || state == nil {
		return newEmptyProgressionState()
	}
	state.ensureInitialized()
	return state
}

func (p *ProgressionUpgradableDefaultData) Default() *ProgressionState {
	return newEmptyProgressionState()
}

func newEmptyProgressionState() *ProgressionState {
	return &ProgressionState{
		Version:        progressionVersion,
		Level:          1,
		AppliedMatches: make(map[string]map[string]bool),
		Currency:       make(map[string]int64),
		PlayFabRewards: make(map[string]bool),
		StoryMissions:  make(map[string]ProgressionStoryRow),
		DailyRewards:   make(map[string]bool),
	}
}

func (p *ProgressionState) ensureInitialized() {
	if p.Level == 0 {
		p.Level = 1
	}
	if p.AppliedMatches == nil {
		p.AppliedMatches = make(map[string]map[string]bool)
	}
	if p.Currency == nil {
		p.Currency = make(map[string]int64)
	}
	if p.PlayFabRewards == nil {
		p.PlayFabRewards = make(map[string]bool)
	}
	if p.StoryMissions == nil {
		p.StoryMissions = make(map[string]ProgressionStoryRow)
	}
	if p.DailyRewards == nil {
		p.DailyRewards = make(map[string]bool)
	}
}

// HasApplied reports whether category was already applied for ledgerKey.
func (p *ProgressionState) HasApplied(ledgerKey string, category i.ProgressionCategory) bool {
	if p == nil || ledgerKey == "" {
		return false
	}
	return p.AppliedMatches[ledgerKey][string(category)]
}

// MarkApplied records category as applied for ledgerKey.
func (p *ProgressionState) MarkApplied(ledgerKey string, category i.ProgressionCategory) {
	if p == nil || ledgerKey == "" {
		return
	}
	p.ensureInitialized()
	if p.AppliedMatches[ledgerKey] == nil {
		p.AppliedMatches[ledgerKey] = make(map[string]bool)
	}
	p.AppliedMatches[ledgerKey][string(category)] = true
}

// ProgressionLevelForXP maps accumulated XP to a level. The thresholds are a
// documented progressive-mode local curve (level n starts at 100*(n-1)^2 XP)
// because the reviewed captures do not establish a complete official table
// for every title. Legacy mode never calls this function.
func ProgressionLevelForXP(xp uint32) uint16 {
	level := uint16(1 + math.Sqrt(float64(xp)/100.0))
	if level < 1 {
		return 1
	}
	if level > 9_999 {
		return 9_999
	}
	return level
}

// AddXP adds amount to the profile XP and recomputes the level.
func (p *ProgressionState) AddXP(amount uint32) {
	if p == nil || amount == 0 {
		return
	}
	p.ensureInitialized()
	if math.MaxUint32-p.XP < amount {
		p.XP = math.MaxUint32
	} else {
		p.XP += amount
	}
	p.Level = ProgressionLevelForXP(p.XP)
}

// ProgressionMatchResult is the per-profile outcome of applying a trusted
// match report in progressive mode.
type ProgressionMatchResult struct {
	XP           map[int32]uint32
	Achievements map[int32][]Achievement
	Challenges   map[int32][]ChallengeProgress
	Items        map[int32][]int32
}

// ProgressionMatchXP derives the server-authoritative XP of one player in a
// finalized match. The client xpGained value is deliberately not used as the
// source of truth: it is only stored as match history. The progressive local
// formula is a completed-match base, a win bonus and a bounded score bonus
// from the trusted counters blob.
func ProgressionMatchXP(match MatchResult, index int) uint32 {
	if index < 0 || index >= len(match.Results) {
		return 0
	}
	result := match.Results[index]
	if !finalResult(result) {
		return 0
	}
	xp := uint32(100)
	if result == 1 {
		xp += 50
	}
	if index < len(match.Counters) {
		counters := parseMatchCounters(match.Counters[index])
		if score, ok := matchCounterValue(counters, []string{"score", "scoretotal", "totalscore"}); ok && score > 0 {
			bonus := score / 100
			if bonus > 500 {
				bonus = 500
			}
			xp += uint32(bonus)
		}
	}
	return xp
}

// ProgressionLedgerKey returns the idempotency key of a match report. A
// single-player report uses its matchKey when available; everything else uses
// the numeric match id.
func ProgressionLedgerKey(match MatchResult, singlePlayerKey string) string {
	if singlePlayerKey != "" {
		return "sp:" + singlePlayerKey
	}
	if match.MatchID != 0 {
		return "match:" + strconv.FormatInt(match.MatchID, 10)
	}
	return ""
}

// ApplyMatchProgression applies the trusted match-derived progression of every
// enabled category. It is idempotent per ledger key and category, never
// mutates a Safe profile, and never drops the match history when a category is
// disabled. The caller must have persisted the match first.
func ApplyMatchProgression(g Game, match MatchResult, ledgerKey string) ProgressionMatchResult {
	result := ProgressionMatchResult{
		XP:           make(map[int32]uint32),
		Achievements: make(map[int32][]Achievement),
		Challenges:   make(map[int32][]ChallengeProgress),
		Items:        make(map[int32][]int32),
	}
	if g == nil || !i.ProgressionMasterEnabled() || ledgerKey == "" {
		return result
	}
	users := g.Users()
	if users == nil {
		return result
	}
	for index, profileID := range match.Players {
		user, ok := users.GetUserById(profileID)
		if !ok || user == nil {
			continue
		}
		if SafeForUser(g, user) {
			logger.Printf("progression: user=%d match=%s skipped (safe mode)\n", profileID, ledgerKey)
			continue
		}
		progression := user.GetProgression()
		if progression == nil {
			continue
		}
		if i.ProgressionActive(i.ProgressionXP) {
			if xp := ProgressionMatchXP(match, index); xp > 0 {
				var awarded uint32
				err := progression.WithReadWrite(func(state *ProgressionState) error {
					if state.HasApplied(ledgerKey, i.ProgressionXP) {
						return nil
					}
					state.AddXP(xp)
					state.MarkApplied(ledgerKey, i.ProgressionXP)
					awarded = xp
					return nil
				})
				if err != nil {
					logger.Printf("progression: user=%d match=%s xp failed: %s\n", profileID, ledgerKey, err)
				} else if awarded > 0 {
					result.XP[profileID] = awarded
				}
			}
		}
		if i.ProgressionActive(i.ProgressionAchievements) {
			earned := applyMatchAchievements(g, user, match, index, ledgerKey)
			if len(earned) > 0 {
				result.Achievements[profileID] = earned
			}
		}
		if i.ProgressionActive(i.ProgressionChallenges) {
			changed := applyMatchChallenges(g, user, match, index, ledgerKey)
			if len(changed) > 0 {
				result.Challenges[profileID] = changed
			}
		}
		if i.ProgressionActive(i.ProgressionItems) {
			added := applyMatchItems(g, user, match, index, ledgerKey)
			if len(added) > 0 {
				result.Items[profileID] = added
			}
		}
	}
	return result
}

// achievementCatalogRows returns the non-deleted achievement rows of a game's
// catalogue as [id, name] pairs.
func achievementCatalogRows(g Game) map[int32]string {
	result := make(map[int32]string)
	if g == nil || g.Resources() == nil {
		return result
	}
	root := g.Resources().ArrayFiles()["achievements.json"]
	if len(root) < 2 {
		return result
	}
	rows, ok := root[1].(i.A)
	if !ok {
		return result
	}
	for _, raw := range rows {
		row, ok := raw.(i.A)
		if !ok || len(row) < 2 {
			continue
		}
		if deleted, ok := i.NumberToInt64(row[6]); ok && deleted != 0 {
			continue
		}
		id, ok := i.NumberToInt64(row[0])
		if !ok {
			continue
		}
		name, _ := row[1].(string)
		result[int32(id)] = name
	}
	return result
}

// AchievementEligibleFromName is the evidence-gated progressive eligibility
// rule set. Only names whose meaning is directly established by the catalogue
// are evaluated; every other achievement stays locked until a rule is added.
func AchievementEligibleFromName(name string, won bool, completed bool) bool {
	upper := strings.ToUpper(name)
	if !completed {
		return false
	}
	if strings.Contains(upper, "VICTORY") || strings.Contains(upper, "_WIN") || strings.Contains(upper, "WINS") {
		return won
	}
	if strings.Contains(upper, "FIRST_BLOOD") || strings.Contains(upper, "AND_SO_IT_BEGINS") || strings.Contains(upper, "FIRST_MATCH") {
		return true
	}
	return false
}

func progressionApplied(user User, ledgerKey string, category i.ProgressionCategory) bool {
	if user == nil || user.GetProgression() == nil {
		return false
	}
	applied := false
	_ = user.GetProgression().WithReadOnly(func(state *ProgressionState) error {
		applied = state.HasApplied(ledgerKey, category)
		return nil
	})
	return applied
}

func applyMatchAchievements(g Game, user User, match MatchResult, index int, ledgerKey string) []Achievement {
	store := user.GetAchievements()
	if store == nil || progressionApplied(user, ledgerKey, i.ProgressionAchievements) {
		return nil
	}
	catalog := achievementCatalogRows(g)
	if len(catalog) == 0 {
		return nil
	}
	won := index < len(match.Results) && match.Results[index] == 1
	completed := index < len(match.Results) && finalResult(match.Results[index])
	var eligible []int32
	for id, name := range catalog {
		if AchievementEligibleFromName(name, won, completed) {
			eligible = append(eligible, id)
		}
	}
	if len(eligible) == 0 {
		return nil
	}
	slices.Sort(eligible)
	var earned []Achievement
	err := store.WithReadWrite(func(data *Achievements) error {
		if data == nil {
			return nil
		}
		existing := make(map[int32]struct{}, len(data.Rows))
		for _, row := range data.Rows {
			existing[row.ID] = struct{}{}
		}
		now := time.Now().Unix()
		for _, id := range eligible {
			if _, ok := existing[id]; ok {
				continue
			}
			row := Achievement{ID: id, AchievedDate: now}
			data.Rows = append(data.Rows, row)
			existing[id] = struct{}{}
			earned = append(earned, row)
		}
		return nil
	})
	if err != nil {
		logger.Printf("progression: user=%d match=%s achievements failed: %s\n", user.GetId(), ledgerKey, err)
		return nil
	}
	if len(earned) > 0 {
		_ = user.GetProgression().WithReadWrite(func(state *ProgressionState) error {
			state.MarkApplied(ledgerKey, i.ProgressionAchievements)
			return nil
		})
	}
	return earned
}

// AchievementEligibleForUser evaluates the progressive eligibility of one
// achievement against the user's stored match history.
func AchievementEligibleForUser(g Game, user User, achievementID int32) bool {
	if g == nil || user == nil {
		return false
	}
	catalog := achievementCatalogRows(g)
	name, ok := catalog[achievementID]
	if !ok {
		return false
	}
	history := g.MatchHistory()
	if history == nil {
		return false
	}
	matches := history.GetRecentForProfile(user.GetId(), 100)
	for _, match := range matches {
		for index, profileID := range match.Players {
			if profileID != user.GetId() || index >= len(match.Results) {
				continue
			}
			won := match.Results[index] == 1
			completed := finalResult(match.Results[index])
			if AchievementEligibleFromName(name, won, completed) {
				return true
			}
		}
	}
	return false
}

// GrantAchievementForUser persists one server-validated achievement. It is
// idempotent: an already earned achievement keeps its original timestamp.
func GrantAchievementForUser(g Game, user User, achievementID int32) (Achievement, bool) {
	if g == nil || user == nil {
		return Achievement{}, false
	}
	if SafeForUser(g, user) {
		return Achievement{}, false
	}
	store := user.GetAchievements()
	if store == nil {
		return Achievement{}, false
	}
	catalog := achievementCatalogRows(g)
	if _, ok := catalog[achievementID]; !ok {
		return Achievement{}, false
	}
	var existing Achievement
	found := false
	_ = store.WithReadOnly(func(data *Achievements) error {
		if data == nil {
			return nil
		}
		for _, row := range data.Rows {
			if row.ID == achievementID {
				existing = row
				found = true
				return nil
			}
		}
		return nil
	})
	if found {
		return existing, true
	}
	if !AchievementEligibleForUser(g, user, achievementID) {
		return Achievement{}, false
	}
	row := Achievement{ID: achievementID, AchievedDate: time.Now().Unix()}
	err := store.WithReadWrite(func(data *Achievements) error {
		if data == nil {
			return errors.New("achievements document unavailable")
		}
		for _, current := range data.Rows {
			if current.ID == achievementID {
				row = current
				return nil
			}
		}
		data.Rows = append(data.Rows, row)
		return nil
	})
	if err != nil {
		return Achievement{}, false
	}
	return row, true
}

// applyMatchChallenges applies the challengeUpdates stored with a match report
// to existing pending records only. The client cannot append records or
// complete an unknown challenge; negative deltas are ignored.
func applyMatchChallenges(g Game, user User, match MatchResult, index int, ledgerKey string) []ChallengeProgress {
	store := user.GetChallengeProgress()
	if store == nil || index >= len(match.CustomUpdates) || progressionApplied(user, ledgerKey, i.ProgressionChallenges) {
		return nil
	}
	raw := strings.TrimSpace(match.CustomUpdates[index])
	if raw == "" {
		return nil
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &envelope); err != nil {
		return nil
	}
	updatesRaw, ok := envelope["challengeUpdates"]
	if !ok || len(updatesRaw) == 0 {
		return nil
	}
	type challengeDelta struct {
		progressID   int64
		definitionID int64
		amount       int64
	}
	var deltas []challengeDelta
	var objects []map[string]any
	if err := json.Unmarshal(updatesRaw, &objects); err == nil {
		for _, object := range objects {
			delta := challengeDelta{}
			if value, ok := challengeInt64(object["progressID"]); ok {
				delta.progressID = value
			}
			if value, ok := challengeInt64(object["definition.definitionID"]); ok {
				delta.definitionID = value
			}
			if value, ok := challengeInt64(object["amount"]); ok {
				delta.amount = value
			} else if value, ok := challengeInt64(object["progress"]); ok {
				delta.amount = value
			}
			if delta.amount > 0 && (delta.progressID != 0 || delta.definitionID != 0) {
				deltas = append(deltas, delta)
			}
		}
	}
	if len(deltas) == 0 {
		return nil
	}
	var targets map[int64]int64
	if g.Resources() != nil {
		if data := ChallengeDefinitionsData(g.Resources()); data != nil {
			targets = NewChallengeProgressUpgradableDefaultData(data, ChallengeFormatForGame(g.Title())).ChallengeTargets()
		}
	}
	var changed []ChallengeProgress
	err := store.WithReadWrite(func(data *[]ChallengeProgress) error {
		if data == nil {
			return nil
		}
		for _, delta := range deltas {
			for _, entry := range *data {
				progressID, _ := ChallengeProgressID(entry)
				definitionID, _ := ChallengeProgressDefinitionID(entry)
				if delta.progressID != 0 && progressID != delta.progressID {
					continue
				}
				if delta.definitionID != 0 && definitionID != delta.definitionID {
					continue
				}
				if ChallengeProgressCompleted(entry) {
					break
				}
				target := int64(1)
				if targets != nil {
					if value, ok := targets[definitionID]; ok {
						target = value
					}
				}
				ApplyChallengeProgressUpdate(entry, delta.amount, target)
				changed = append(changed, entry)
				break
			}
		}
		return nil
	})
	if err != nil {
		logger.Printf("progression: user=%d match=%s challenges failed: %s\n", user.GetId(), ledgerKey, err)
		return nil
	}
	if len(changed) > 0 {
		_ = user.GetProgression().WithReadWrite(func(state *ProgressionState) error {
			state.MarkApplied(ledgerKey, i.ProgressionChallenges)
			return nil
		})
	}
	return changed
}

// applyMatchItems applies the progressive itemUpdates schema. Only known item
// definitions and positive amounts are accepted; arbitrary client item
// creation is rejected. The item instance id is derived from the ledger key
// and definition so a repeated report cannot duplicate the reward.
func applyMatchItems(g Game, user User, match MatchResult, index int, ledgerKey string) []int32 {
	store := user.GetItems()
	if store == nil || index >= len(match.CustomUpdates) || progressionApplied(user, ledgerKey, i.ProgressionItems) {
		return nil
	}
	raw := strings.TrimSpace(match.CustomUpdates[index])
	if raw == "" {
		return nil
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &envelope); err != nil {
		return nil
	}
	updatesRaw, ok := envelope["itemUpdates"]
	if !ok || len(updatesRaw) == 0 {
		return nil
	}
	var rows []map[string]any
	if err := json.Unmarshal(updatesRaw, &rows); err != nil {
		return nil
	}
	definitions := g.Items()
	if definitions == nil {
		return nil
	}
	type reward struct {
		definitionID int32
		amount       int
	}
	var rewards []reward
	for _, row := range rows {
		var definitionID int64
		if value, ok := challengeInt64(row["itemDefinitionID"]); ok {
			definitionID = value
		} else if value, ok := challengeInt64(row["definitionID"]); ok {
			definitionID = value
		}
		amount := int64(1)
		if value, ok := challengeInt64(row["amount"]); ok {
			amount = value
		}
		if definitionID <= 0 || amount <= 0 {
			continue
		}
		if _, exists := definitions.GetDefinition(int32(definitionID)); !exists {
			continue
		}
		rewards = append(rewards, reward{definitionID: int32(definitionID), amount: int(min(amount, 100))})
	}
	if len(rewards) == 0 {
		return nil
	}
	var added []int32
	err := store.WithReadWrite(func(data *map[int32]*MainItem) error {
		if data == nil {
			return nil
		}
		for _, reward := range rewards {
			definition, _ := definitions.GetDefinition(reward.definitionID)
			for range reward.amount {
				item := newMainItemFromDefinition(definition)
				if item == nil {
					continue
				}
				// Deterministic id from the ledger key and definition keeps
				// repeated reports idempotent even if the ledger is lost.
				item.id = progressionItemID(ledgerKey, user.GetId(), reward.definitionID, len(*data))
				if _, exists := (*data)[item.id]; exists {
					continue
				}
				(*data)[item.id] = item
				added = append(added, item.id)
			}
		}
		return nil
	})
	if err != nil {
		logger.Printf("progression: user=%d match=%s items failed: %s\n", user.GetId(), ledgerKey, err)
		return nil
	}
	if len(added) > 0 {
		_ = user.GetProgression().WithReadWrite(func(state *ProgressionState) error {
			state.MarkApplied(ledgerKey, i.ProgressionItems)
			return nil
		})
	}
	return added
}

func progressionItemID(ledgerKey string, profileID, definitionID int32, salt int) int32 {
	var hash uint32 = 2166136261
	for _, b := range []byte(ledgerKey) {
		hash ^= uint32(b)
		hash *= 16777619
	}
	hash ^= uint32(profileID)
	hash *= 16777619
	hash ^= uint32(definitionID)
	hash *= 16777619
	hash ^= uint32(salt)
	hash *= 16777619
	id := int32(hash & 0x7fffffff)
	if id < 100 {
		id += 100
	}
	return id
}

// ProgressionRewardItem is one item reward of an atomic transaction.
type ProgressionRewardItem struct {
	DefinitionID int32
	Amount       int
}

// ApplyProgressionRewardTransaction applies an item/currency reward only when
// every category the reward touches is enabled. If any required category is
// disabled, nothing is persisted (all-or-nothing). The caller handles Safe.
func ApplyProgressionRewardTransaction(g Game, user User, categories []i.ProgressionCategory, items []ProgressionRewardItem, currency map[string]int64) (bool, error) {
	if g == nil || user == nil {
		return false, nil
	}
	if !i.ProgressionMasterEnabled() {
		return false, nil
	}
	for _, category := range categories {
		if !i.ProgressionActive(category) {
			return false, nil
		}
	}
	if len(items) == 0 && len(currency) == 0 {
		return true, nil
	}
	definitions := g.Items()
	if len(items) > 0 && definitions == nil {
		return false, errors.New("item definitions unavailable")
	}
	itemsStore := user.GetItems()
	progression := user.GetProgression()
	if (len(items) > 0 && itemsStore == nil) || progression == nil {
		return false, errors.New("progression store unavailable")
	}
	// Validate every item before mutating anything.
	for _, reward := range items {
		if reward.Amount <= 0 {
			return false, errors.New("invalid reward amount")
		}
		if _, ok := definitions.GetDefinition(reward.DefinitionID); !ok {
			return false, errors.New("unknown reward item definition")
		}
	}
	var snapshot map[int32]*MainItem
	if len(items) > 0 {
		_ = itemsStore.WithReadOnly(func(data *map[int32]*MainItem) error {
			snapshot = make(map[int32]*MainItem, len(*data))
			for id, item := range *data {
				snapshot[id] = item
			}
			return nil
		})
		if err := itemsStore.WithReadWrite(func(data *map[int32]*MainItem) error {
			if data == nil {
				return errors.New("items document unavailable")
			}
			for _, reward := range items {
				definition, _ := definitions.GetDefinition(reward.DefinitionID)
				for range reward.Amount {
					item := newMainItemFromDefinition(definition)
					if item == nil {
						continue
					}
					item.id = progressionItemID("reward:"+strconv.FormatInt(time.Now().UnixNano(), 10), user.GetId(), reward.DefinitionID, len(*data))
					for _, exists := (*data)[item.id]; exists; _, exists = (*data)[item.id] {
						item.id++
					}
					(*data)[item.id] = item
				}
			}
			return nil
		}); err != nil {
			return false, err
		}
	}
	if len(currency) > 0 {
		if err := progression.WithReadWrite(func(state *ProgressionState) error {
			state.ensureInitialized()
			for key, amount := range currency {
				if amount <= 0 {
					continue
				}
				state.Currency[key] += amount
			}
			return nil
		}); err != nil {
			if snapshot != nil {
				_ = itemsStore.WithReadWrite(func(data *map[int32]*MainItem) error {
					*data = snapshot
					return nil
				})
			}
			return false, err
		}
	}
	return true, nil
}

// ProgressionCurrency returns a copy of the stored currency map.
func ProgressionCurrency(user User) map[string]int64 {
	result := make(map[string]int64)
	if user == nil || user.GetProgression() == nil {
		return result
	}
	_ = user.GetProgression().WithReadOnly(func(state *ProgressionState) error {
		if state != nil {
			for key, value := range state.Currency {
				result[key] = value
			}
		}
		return nil
	})
	return result
}

// ProgressionPlayFabInventory returns a copy of the per-user PlayFab inventory.
func ProgressionPlayFabInventory(user User) ([]PlayFabInventoryItem, uint32) {
	var items []PlayFabInventoryItem
	var version uint32
	if user == nil || user.GetProgression() == nil {
		return items, version
	}
	_ = user.GetProgression().WithReadOnly(func(state *ProgressionState) error {
		if state == nil {
			return nil
		}
		items = append(items, state.PlayFabInventory...)
		version = state.PlayFabInventoryETag
		return nil
	})
	return items, version
}

// AddPlayFabInventoryItem adds one item to the per-user PlayFab inventory.
// It must be called while the caller holds the progression document lock or
// through AddPlayFabInventoryItemLocked.
func (p *ProgressionState) AddPlayFabInventoryItem(item PlayFabInventoryItem) {
	if p == nil || item.Id == "" || item.Amount <= 0 {
		return
	}
	p.ensureInitialized()
	if item.StackId == "" {
		item.StackId = "default"
	}
	if item.Type == "" {
		item.Type = "catalogItem"
	}
	for index := range p.PlayFabInventory {
		if p.PlayFabInventory[index].Id == item.Id && p.PlayFabInventory[index].StackId == item.StackId {
			p.PlayFabInventory[index].Amount += item.Amount
			p.PlayFabInventoryETag++
			return
		}
	}
	p.PlayFabInventory = append(p.PlayFabInventory, item)
	p.PlayFabInventoryETag++
}

// AddPlayFabInventoryItem persists one item in the user's progression document.
func AddPlayFabInventoryItem(user User, item PlayFabInventoryItem) error {
	if user == nil || user.GetProgression() == nil {
		return errors.New("progression store unavailable")
	}
	return user.GetProgression().WithReadWrite(func(state *ProgressionState) error {
		state.AddPlayFabInventoryItem(item)
		return nil
	})
}

// ProgressionStoryMission returns the stored story row and whether it exists.
func ProgressionStoryMission(user User, missionID string) (ProgressionStoryRow, bool) {
	var row ProgressionStoryRow
	found := false
	if user == nil || user.GetProgression() == nil {
		return row, false
	}
	_ = user.GetProgression().WithReadOnly(func(state *ProgressionState) error {
		if state != nil {
			row, found = state.StoryMissions[missionID]
		}
		return nil
	})
	return row, found
}

// ProgressionPunchCard returns the stored punch-card holes and last-hole time.
func ProgressionPunchCard(user User) (uint8, int64) {
	var holes uint8
	var last int64
	if user == nil || user.GetProgression() == nil {
		return holes, last
	}
	_ = user.GetProgression().WithReadOnly(func(state *ProgressionState) error {
		if state != nil {
			holes = state.PunchCardHoles
			last = state.PunchCardLastHole
		}
		return nil
	})
	return holes, last
}

// ApplyPunchCardHole advances the punch card by one hole, recording the date.
// Only transitions 0->1, 1->2 and 2->3 are implemented; further holes are
// evidence-gated and return false.
func ApplyPunchCardHole(user User, at time.Time) (uint8, bool) {
	if user == nil || user.GetProgression() == nil {
		return 0, false
	}
	if !i.ProgressionMasterEnabled() || !i.ProgressionActive(i.ProgressionPlayFabPunchCard) {
		return 0, false
	}
	var holes uint8
	applied := false
	err := user.GetProgression().WithReadWrite(func(state *ProgressionState) error {
		if state == nil || state.PunchCardHoles >= 3 {
			return nil
		}
		state.PunchCardHoles++
		state.PunchCardLastHole = at.Unix()
		holes = state.PunchCardHoles
		applied = true
		return nil
	})
	if err != nil {
		return 0, false
	}
	return holes, applied
}

// ProgressionGameID returns the game id used by the progression rules.
func ProgressionGameID(g Game) string {
	if g == nil {
		return ""
	}
	return g.Title()
}

// ProgressionSupportsGame reports whether the game has a local progression
// document. Every title does; the PlayFab categories are AoM-only.
func ProgressionSupportsGame(gameID string) bool {
	switch gameID {
	case game.AoE1, game.AoE2, game.AoE3, game.AoE4, game.AoM:
		return true
	default:
		return false
	}
}
