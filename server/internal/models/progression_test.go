package models

import (
	"encoding/json"
	"testing"

	"github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/server/internal"
)

func TestProgressionLevelForXPThresholds(t *testing.T) {
	cases := []struct {
		xp    uint32
		level uint16
	}{
		{0, 1},
		{99, 1},
		{100, 2},
		{399, 2},
		{400, 3},
		{900, 4},
		{10000, 11},
	}
	for _, tc := range cases {
		if got := ProgressionLevelForXP(tc.xp); got != tc.level {
			t.Errorf("ProgressionLevelForXP(%d) = %d, want %d", tc.xp, got, tc.level)
		}
	}
}

func TestProgressionMatchXPTrustedResult(t *testing.T) {
	match := MatchResult{
		Results:  []int32{1, 0, 3},
		Counters: []string{`{"score":250}`, `{}`, `{}`},
	}
	if got := ProgressionMatchXP(match, 0); got != 152 {
		t.Fatalf("winner XP = %d, want 152", got)
	}
	if got := ProgressionMatchXP(match, 1); got != 100 {
		t.Fatalf("loser XP = %d, want 100", got)
	}
	if got := ProgressionMatchXP(match, 2); got != 0 {
		t.Fatalf("incomplete XP = %d, want 0", got)
	}
	if got := ProgressionMatchXP(match, 9); got != 0 {
		t.Fatalf("out-of-range XP = %d, want 0", got)
	}
}

func TestProgressionStateLedgerAndPersistence(t *testing.T) {
	state := newEmptyProgressionState()
	state.AddXP(250)
	if state.XP != 250 || state.Level != 2 {
		t.Fatalf("state XP/level = %d/%d, want 250/2", state.XP, state.Level)
	}
	if state.HasApplied("match:1", internal.ProgressionXP) {
		t.Fatal("fresh state reported an applied match")
	}
	state.MarkApplied("match:1", internal.ProgressionXP)
	if !state.HasApplied("match:1", internal.ProgressionXP) {
		t.Fatal("ledger did not record the applied match")
	}
	if state.HasApplied("match:1", internal.ProgressionItems) {
		t.Fatal("ledger leaked one category into another")
	}
	encoded, err := json.Marshal(state)
	if err != nil {
		t.Fatalf("marshal progression state: %v", err)
	}
	var reloaded ProgressionState
	if err := json.Unmarshal(encoded, &reloaded); err != nil {
		t.Fatalf("unmarshal progression state: %v", err)
	}
	if reloaded.XP != 250 || reloaded.Level != 2 || !reloaded.HasApplied("match:1", internal.ProgressionXP) {
		t.Fatalf("reloaded state = %+v", reloaded)
	}
}

func TestProgressionChallengeDefaultsAndReconcile(t *testing.T) {
	challenges := []byte(`[0,[],[[1,"name","",2,null,null,-1,3]]]`)
	upgrader := NewChallengeProgressUpgradableDefaultData(challenges, FormatAoE4)

	setProgressionForTest(t, internal.Progression{Enabled: true, Challenges: true})
	progressive := upgrader.Default()
	if len(*progressive) != 1 {
		t.Fatalf("progressive defaults = %d records, want 1", len(*progressive))
	}
	entry := (*progressive)[0]
	if ChallengeProgressCompleted(entry) {
		t.Fatal("progressive default challenge must start pending")
	}
	if progress, _ := challengeInt64(entry[ChallengeProgressFieldProgress]); progress != 0 {
		t.Fatalf("progressive default progress = %d, want 0", progress)
	}
	if entry[ChallengeProgressFieldLastCompletedTime] != nil {
		t.Fatal("progressive default challenge must not have a completion time")
	}
	reconciled := reconcileChallengeProgress(*progressive, upgrader)
	if ChallengeProgressCompleted(reconciled[0]) {
		t.Fatal("reconcile relocked/unlocked a progressive pending challenge")
	}

	setProgressionForTest(t, internal.Progression{})
	legacy := upgrader.Default()
	if !ChallengeProgressCompleted((*legacy)[0]) {
		t.Fatal("legacy default challenge must stay completed")
	}
}

func TestProgressionItemsDefaultEmptyOnlyInProgressiveMode(t *testing.T) {
	internal.InitializeRng(1)
	definitions := []byte(`{"itemCategories":[{"categoryID":1,"name":"Special","categoryGroup":"SystemItemCategory"}],"itemDefinitions":[{"id":10,"name":"item","imageData":"","metaData":"","available":1,"version":1,"level":1,"categoryIDs":[1]}]}`)
	items := &MainItems{}
	items.Initialize(definitions, internal.A{})
	upgrader := NewItemsUpgradableDefaultData(game.AoE2, items)

	setProgressionForTest(t, internal.Progression{Enabled: true, Items: true})
	progressive := upgrader.Default()
	if len(*progressive) != 0 {
		t.Fatalf("progressive default inventory = %d items, want 0", len(*progressive))
	}

	setProgressionForTest(t, internal.Progression{})
	legacy := upgrader.Default()
	if len(*legacy) != 1 {
		t.Fatalf("legacy default inventory = %d items, want 1", len(*legacy))
	}
}

func TestProgressionRatingsGateKeepsMatchHistory(t *testing.T) {
	setProgressionForTest(t, internal.Progression{Enabled: true, Ratings: false})
	store := newTestStore(t)
	match := MatchResult{
		MatchID:       501,
		LeaderboardID: SoloRMRanked,
		Players:       []int32{100, 200},
		Teams:         []int32{0, 1},
		Results:       []int32{0, 1},
	}
	ratings, rated := store.ApplyResult(match)
	if rated {
		t.Fatal("ratings were applied while Progression.Ratings is false")
	}
	if !store.HasMatch(501) {
		t.Fatal("match history was dropped while ratings were disabled")
	}
	if ratings[100].Rating != DefaultRating || ratings[200].Rating != DefaultRating {
		t.Fatalf("ratings changed while disabled: %+v %+v", ratings[100], ratings[200])
	}

	setProgressionForTest(t, internal.Progression{Enabled: true, Ratings: true})
	ratings, rated = store.ApplyResult(MatchResult{
		MatchID:       502,
		LeaderboardID: SoloRMRanked,
		Players:       []int32{100, 200},
		Teams:         []int32{0, 1},
		Results:       []int32{0, 1},
	})
	if !rated {
		t.Fatal("ratings were not applied while Progression.Ratings is true")
	}
	if ratings[200].Rating <= DefaultRating {
		t.Fatalf("winner rating = %d, want above default", ratings[200].Rating)
	}
}

func TestAchievementEligibleFromName(t *testing.T) {
	if !AchievementEligibleFromName("BRITONS_VICTORY", true, true) {
		t.Fatal("victory achievement should be eligible after a win")
	}
	if AchievementEligibleFromName("BRITONS_VICTORY", false, true) {
		t.Fatal("victory achievement must not be eligible after a loss")
	}
	if !AchievementEligibleFromName("ACHIEVEMENT_AND_SO_IT_BEGINS", false, true) {
		t.Fatal("first-match achievement should be eligible after a completed match")
	}
	if AchievementEligibleFromName("ACHIEVEMENT_AND_SO_IT_BEGINS", false, false) {
		t.Fatal("first-match achievement must not be eligible without a completed match")
	}
	if AchievementEligibleFromName("SOME_UNPROVEN_ACHIEVEMENT", true, true) {
		t.Fatal("unproven achievement rule must stay locked")
	}
}
