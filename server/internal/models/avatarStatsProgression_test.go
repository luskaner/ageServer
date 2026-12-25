package models

import (
	"encoding/json"
	"iter"
	"maps"
	"math"
	"testing"

	"github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/server/internal"
)

type testAvatarDefinitions struct {
	names map[string]int32
}

func newTestAvatarDefinitions(entries map[string]int32) *testAvatarDefinitions {
	return &testAvatarDefinitions{names: entries}
}

func (d *testAvatarDefinitions) GetIdByName(name string) (int32, bool) {
	id, ok := d.names[name]
	return id, ok
}

func (d *testAvatarDefinitions) GetNameById(id int32) (string, bool) {
	for name, candidate := range d.names {
		if candidate == id {
			return name, true
		}
	}
	return "", false
}

func (d *testAvatarDefinitions) Names() iter.Seq[string] {
	return maps.Keys(d.names)
}

func setProgressionForTest(t *testing.T, p internal.Progression) {
	t.Helper()
	old := internal.ProgressionConfigRuntime
	t.Cleanup(func() { internal.ProgressionConfigRuntime = old })
	internal.ProgressionConfigRuntime = p
}

func statValue(t *testing.T, stats *AvatarStats, id int32) (int64, bool) {
	t.Helper()
	stat, ok := stats.GetStat(id)
	return stat.Value, ok
}

func TestAvatarStatsApplyUpdatesModesAndClamping(t *testing.T) {
	stats := newAvatarStats(map[int32]int64{1: 100, 2: 250, 10: 5})
	updates := []AvatarStatUpdate{
		{StatID: 1, Value: 50, Mode: AvatarStatUpdateDelta},
		{StatID: 2, Value: 10, Mode: AvatarStatUpdateDelta},
		{StatID: 3, Value: -5, Mode: AvatarStatUpdateAbsolute},
		{StatID: 4, Value: math.MaxInt64, Mode: AvatarStatUpdateAbsolute},
		{StatID: 5, Value: math.MaxInt64, Mode: AvatarStatUpdateDelta},
		{StatID: 6, Value: 300, Mode: AvatarStatUpdateMaximum},
		{StatID: 6, Value: 200, Mode: AvatarStatUpdateMaximum},
		{StatID: 10, Value: -100, Mode: AvatarStatUpdateDelta},
	}
	changes, applied := stats.ApplyUpdates(77, updates, nil)
	if !applied {
		t.Fatal("first application was not recorded")
	}
	want := map[int32]int64{
		1:  150,
		2:  260,
		3:  0,
		4:  MaxAvatarStatValue,
		5:  MaxAvatarStatValue,
		6:  300,
		10: 0,
	}
	for id, expected := range want {
		got, ok := statValue(t, stats, id)
		if !ok || got != expected {
			t.Errorf("stat %d = %d (exists=%v), want %d", id, got, ok, expected)
		}
	}
	if len(changes) != len(want) {
		t.Fatalf("changes = %d, want %d (one per changed stat)", len(changes), len(want))
	}
	if !stats.HasAppliedMatch(77) {
		t.Fatal("match 77 was not recorded in the ledger")
	}
	encoded, err := json.Marshal(stats)
	if err != nil {
		t.Fatalf("marshal with ledger: %v", err)
	}
	var reloaded AvatarStats
	if err := json.Unmarshal(encoded, &reloaded); err != nil {
		t.Fatalf("reload with ledger: %v", err)
	}
	if !reloaded.HasAppliedMatch(77) {
		t.Fatal("applied-match ledger did not survive persistence")
	}
	if got, _ := statValue(t, &reloaded, 1); got != 150 {
		t.Fatalf("reloaded stat 1 = %d, want 150", got)
	}

	// Repeating the same match id is a no-op, even with different updates.
	changes, applied = stats.ApplyUpdates(77, []AvatarStatUpdate{{StatID: 1, Value: 1, Mode: AvatarStatUpdateDelta}}, nil)
	if applied || len(changes) != 0 {
		t.Fatalf("repeated match applied=%v changes=%v", applied, changes)
	}
	if got, _ := statValue(t, stats, 1); got != 150 {
		t.Fatalf("stat 1 changed on repeated match: %d", got)
	}

	// Independent absolute, delta and maximum updates in another match.
	changes, applied = stats.ApplyUpdates(78, []AvatarStatUpdate{
		{StatID: 1, Value: 999, Mode: AvatarStatUpdateAbsolute},
		{StatID: 6, Value: 100, Mode: AvatarStatUpdateMaximum},
		{StatID: 10, Value: 2, Mode: AvatarStatUpdateDelta},
	}, nil)
	if !applied {
		t.Fatal("match 78 was not applied")
	}
	if len(changes) != 2 {
		t.Fatalf("changes = %d, want 2 (maximum did not lower stat 6)", len(changes))
	}
	if got, _ := statValue(t, stats, 1); got != 999 {
		t.Fatalf("absolute stat 1 = %d, want 999", got)
	}
	if got, _ := statValue(t, stats, 6); got != 300 {
		t.Fatalf("maximum stat 6 = %d, want 300", got)
	}
	if got, _ := statValue(t, stats, 10); got != 2 {
		t.Fatalf("delta stat 10 = %d, want 2", got)
	}

	// Unknown ids are filtered out and do not record a match or change values.
	changes, applied = stats.ApplyUpdates(79, []AvatarStatUpdate{{StatID: 99, Value: 1, Mode: AvatarStatUpdateDelta}}, func(id int32) bool {
		_, ok := want[id]
		return ok
	})
	if applied || len(changes) != 0 {
		t.Fatalf("unknown stat applied=%v changes=%v", applied, changes)
	}
	if stats.HasAppliedMatch(79) {
		t.Fatal("a filtered-only update recorded the match")
	}
}

func TestAvatarStatsLegacyDocumentUpgradeAndRoundTrip(t *testing.T) {
	setProgressionForTest(t, internal.Progression{Enabled: true, AvatarStats: true})
	legacy := []byte(`{"5":{"Value":2000,"LastUpdated":"2025-01-02T03:04:05Z"},"6":{"Value":100,"Metadata":"meta","LastUpdated":"2025-01-02T03:04:05Z"}}`)
	var stats AvatarStats
	if err := json.Unmarshal(legacy, &stats); err != nil {
		t.Fatalf("unmarshal legacy: %v", err)
	}
	if got, _ := statValue(t, &stats, 5); got != 2000 {
		t.Fatalf("legacy value = %d, want 2000", got)
	}
	upgraded := (&AvatarStatsUpgradableDefaultData{}).UpgradeToNextVersion(0, &stats)
	if got, _ := statValue(t, upgraded, 5); got != 2000 {
		t.Fatalf("upgraded value = %d, want 2000", got)
	}
	if got, _ := statValue(t, upgraded, 6); got != 100 {
		t.Fatalf("upgraded second value = %d, want 100", got)
	}
	encoded, err := json.Marshal(upgraded)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var reloaded AvatarStats
	if err := json.Unmarshal(encoded, &reloaded); err != nil {
		t.Fatalf("reload: %v", err)
	}
	if got, _ := statValue(t, &reloaded, 5); got != 2000 {
		t.Fatalf("reloaded value = %d, want 2000", got)
	}
	stat, _ := reloaded.GetStat(6)
	row := stat.Encode(42)
	rawMetadata, ok := row[3].(json.RawMessage)
	if !ok || string(rawMetadata) != `"meta"` {
		t.Fatalf("nonempty metadata = %#v, want preserved", row[3])
	}
	emptyStat := NewAvatarStat(7, 1)
	empty := emptyStat.Encode(42)
	if empty[3] != "" {
		t.Fatalf("absent metadata = %#v, want empty string", empty[3])
	}
}

func TestAvatarStatsProgressiveAndLegacyDefaults(t *testing.T) {
	defs := newTestAvatarDefinitions(map[string]int32{
		"STAT_GAMES_PLAYED_OFFLINE":   1,
		"STAT_VICTORY_BRITONS":        2,
		"STAT_GAUNTLET_REWARD_XP":     3,
		"STAT_GAUNTLET_REWARD_FAVOUR": 4,
		"STAT_TOTAL_GAMES":            5,
		"STAT_NUM_WINS":               6,
		"STAT_RANKED_TOTAL_GAMES":     7,
	})

	// Legacy mode (Enabled=false) keeps the 2.1.0 seeds even when the category
	// key is set, because the master switch overrides every category.
	setProgressionForTest(t, internal.Progression{Enabled: false, AvatarStats: true})
	legacyAoE2 := NewAvatarStatsUpgradableDefaultData(game.AoE2, defs).Default()
	if got, _ := statValue(t, legacyAoE2, 1); got != 2000 {
		t.Fatalf("legacy offline games = %d, want 2000", got)
	}
	if got, _ := statValue(t, legacyAoE2, 2); got != 100 {
		t.Fatalf("legacy victory = %d, want 100", got)
	}
	legacyAoM := NewAvatarStatsUpgradableDefaultData(game.AoM, defs).Default()
	if got, _ := statValue(t, legacyAoM, 3); got != math.MaxInt32 {
		t.Fatalf("legacy gauntlet xp = %d, want max int32", got)
	}
	if got, _ := statValue(t, legacyAoM, 4); got != 19_500 {
		t.Fatalf("legacy gauntlet favour = %d, want 19500", got)
	}

	// Progressive mode starts from an empty/evidence-based state: no seeded
	// victory, offline or maximum Gauntlet values.
	setProgressionForTest(t, internal.Progression{Enabled: true, AvatarStats: true})
	for _, gameID := range []string{game.AoE2, game.AoE3, game.AoE4, game.AoM} {
		stats := NewAvatarStatsUpgradableDefaultData(gameID, defs).Default()
		if len(stats.Encode(1)) != 0 {
			t.Fatalf("%s progressive initial stats = %v, want empty", gameID, stats.Encode(1))
		}
	}
}

func TestDeriveMatchAvatarStatUpdates(t *testing.T) {
	aoe2Defs := newTestAvatarDefinitions(map[string]int32{
		"STAT_TOTAL_GAMES":              1,
		"STAT_GAMES_PLAYED_ONLINE":      2,
		"STAT_NUM_WINS":                 3,
		"STAT_CAREER_UNITS_KILLED":      4,
		"STAT_CAREER_BUILDINGS_RAZED":   5,
		"STAT_HIGHEST_SCORE_TOTAL":      6,
		"STAT_HIGHEST_SCORE_ECONOMIC":   7,
		"STAT_HIGHEST_SCORE_TECHNOLOGY": 8,
	})
	match := MatchResult{
		MatchID: 500,
		Players: []int32{10, 20},
		Results: []int32{1, 0},
		Counters: []string{
			`{"UnitsKilled":10,"BuildingsRazed":2,"score":500,"unitsLost":"ignored","unknownCounter":9}`,
			`{"unitsKilled":7,"score":300,"scoreEconomic":120}`,
		},
	}
	updates := DeriveMatchAvatarStatUpdates(game.AoE2, aoe2Defs, match)
	byStat := func(profile int32) map[int32]AvatarStatUpdate {
		result := make(map[int32]AvatarStatUpdate)
		for _, update := range updates[profile] {
			result[update.StatID] = update
		}
		return result
	}
	winner := byStat(10)
	if len(winner) != 6 {
		t.Fatalf("winner updates = %v, want 6 supported stats", updates[10])
	}
	checks := []struct {
		id    int32
		mode  AvatarStatUpdateMode
		value int64
	}{
		{1, AvatarStatUpdateDelta, 1},
		{2, AvatarStatUpdateDelta, 1},
		{3, AvatarStatUpdateDelta, 1},
		{4, AvatarStatUpdateDelta, 10},
		{5, AvatarStatUpdateDelta, 2},
		{6, AvatarStatUpdateMaximum, 500},
	}
	for _, check := range checks {
		got, ok := winner[check.id]
		if !ok || got.Mode != check.mode || got.Value != check.value {
			t.Errorf("winner stat %d = %+v (ok=%v), want mode=%d value=%d", check.id, got, ok, check.mode, check.value)
		}
	}
	loser := byStat(20)
	if _, ok := loser[3]; ok {
		t.Fatal("loser received a win increment")
	}
	if loser[4].Value != 7 || loser[6].Value != 300 || loser[7].Value != 120 {
		t.Fatalf("loser updates = %+v", loser)
	}
	if _, ok := loser[8]; ok {
		t.Fatal("unknown counter created stat 8")
	}

	// Pending/incomplete matches are not trusted.
	for _, results := range [][]int32{{-1}, {3}, {1, 3}} {
		invalid := MatchResult{MatchID: 501, Players: []int32{10, 20}[:min(len(results), 2)], Results: results}
		if got := DeriveMatchAvatarStatUpdates(game.AoE2, aoe2Defs, invalid); got != nil {
			t.Fatalf("results %v derived %v, want nil", results, got)
		}
	}

	// AoE3 ranked stats only count ranked matches.
	aoe3Defs := newTestAvatarDefinitions(map[string]int32{
		"STAT_RANKED_TOTAL_GAMES":        1,
		"STAT_RANKED_TOTAL_WINS":         2,
		"STAT_RANKED_TOTAL_UNITS_KILLED": 3,
	})
	unrated := MatchResult{MatchID: 502, Players: []int32{10}, Results: []int32{1}, Rated: false, Counters: []string{`{"unitsKilled":50}`}}
	if got := DeriveMatchAvatarStatUpdates(game.AoE3, aoe3Defs, unrated); len(got) != 0 {
		t.Fatalf("unrated AoE3 derived %v, want none", got)
	}
	ranked := MatchResult{MatchID: 503, Players: []int32{10}, Results: []int32{1}, Rated: true, Counters: []string{`{"unitsKilled":50}`}}
	got := DeriveMatchAvatarStatUpdates(game.AoE3, aoe3Defs, ranked)
	if len(got[10]) != 3 {
		t.Fatalf("ranked AoE3 updates = %v, want 3", got[10])
	}

	// AoM Gauntlet reward stats are owned elsewhere and never derived here.
	aomDefs := newTestAvatarDefinitions(map[string]int32{
		"STAT_GAUNTLET_REWARD_XP":     1,
		"STAT_GAUNTLET_REWARD_FAVOUR": 2,
	})
	aom := MatchResult{MatchID: 504, Players: []int32{10}, Results: []int32{1}, Counters: []string{`{"STAT_GAUNTLET_REWARD_XP":100}`}}
	if got := DeriveMatchAvatarStatUpdates(game.AoM, aomDefs, aom); len(got) != 0 {
		t.Fatalf("AoM derived reserved stats: %v", got)
	}
}

func TestAvatarStatClientUpdateTypesRemainDisabled(t *testing.T) {
	for _, gameID := range []string{game.AoE1, game.AoE2, game.AoE3, game.AoE4, game.AoM} {
		for _, updateType := range []int32{-1, 0, 1, 2, 3, math.MaxInt32} {
			if _, ok := AvatarStatClientUpdateMode(gameID, updateType); ok {
				t.Fatalf("%s updateType %d is enabled without correlated evidence", gameID, updateType)
			}
		}
	}
}

func TestParseMatchCounters(t *testing.T) {
	got := parseMatchCounters(`{"Units_Killed":12,"score":500,"bad":"x","negative":-3}`)
	if got["unitskilled"] != 12 || got["score"] != 500 || got["negative"] != -3 {
		t.Fatalf("parseMatchCounters = %v", got)
	}
	if _, ok := got["bad"]; ok {
		t.Fatalf("non-numeric counter accepted: %v", got)
	}
	if parseMatchCounters("not json") != nil || parseMatchCounters("{}") != nil {
		t.Fatal("malformed or empty counters must yield nil")
	}
	wrapped := parseMatchCounters(`"{\"unitsKilled\":4}"`)
	if wrapped["unitskilled"] != 4 {
		t.Fatalf("wrapped counters = %v", wrapped)
	}
}
