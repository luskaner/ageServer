package cloudScriptFunction

import (
	"maps"
	"testing"

	"github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/models"
	"github.com/luskaner/ageServer/server/internal/models/athens/user"
)

type mapStore struct {
	values map[string]models.StoredValue
}

func (m *mapStore) Load() (map[string]models.StoredValue, error) {
	loaded := make(map[string]models.StoredValue, len(m.values))
	maps.Copy(loaded, m.values)
	return loaded, nil
}

func (m *mapStore) Put(key string, value models.StoredValue) error {
	m.values[key] = value
	return nil
}

func newTestAthensUser(t *testing.T) *user.User {
	t.Helper()
	persistent, err := models.NewPersistentStringMap(&mapStore{values: map[string]models.StoredValue{}})
	if err != nil {
		t.Fatalf("NewPersistentStringMap: %v", err)
	}
	users := &user.Users{}
	users.Initialize()
	u := users.Generate("", persistent, nil, nil, "/steam/1", false, 1, "player")
	athensUser, ok := u.(*user.User)
	if !ok {
		t.Fatalf("expected *user.User, got %T", u)
	}
	return athensUser
}

func setProgression(t *testing.T, p internal.Progression) {
	t.Helper()
	old := internal.ProgressionConfigRuntime
	t.Cleanup(func() { internal.ProgressionConfigRuntime = old })
	internal.ProgressionConfigRuntime = p
}

func TestAwardMissionRewardsStoryIsIdempotentAndGated(t *testing.T) {
	setProgression(t, internal.Progression{Enabled: true, PlayFabStory: true, PlayFabInventory: true})
	u := newTestAthensUser(t)
	fn := NewAwardMissionRewardsFunction()
	params := &AwardMissionRewardsParameters{
		MissionId:  "Mission_Season0_L0P0C1M1",
		Difficulty: "Easy",
		Won:        true,
	}
	first := fn.RunTyped(nil, u, params)
	if len(first.ItemsAdded) != 1 {
		t.Fatalf("first reward items = %d, want 1", len(first.ItemsAdded))
	}
	second := fn.RunTyped(nil, u, params)
	if len(second.ItemsAdded) != 0 {
		t.Fatalf("duplicate reward items = %d, want 0", len(second.ItemsAdded))
	}
	var data user.Data
	_ = u.PlayfabData.WithReadOnly(func(current *user.Data) error {
		data = *current
		return nil
	})
	if data.DataVersion != 1 {
		t.Fatalf("DataVersion = %d, want 1", data.DataVersion)
	}
	if len(data.Inventory) != 1 {
		t.Fatalf("inventory = %d, want 1", len(data.Inventory))
	}
	row := data.StoryMissions[params.MissionId]
	if row.Value == nil || row.Value.State != "Completed" || row.Value.RewardsAwarded != "Easy" || row.Value.CompletionCountEasy != 1 {
		t.Fatalf("story row = %+v", row.Value)
	}

	// Disabling the story category must not mutate the document.
	setProgression(t, internal.Progression{Enabled: true, PlayFabInventory: true})
	before := data.DataVersion
	other := fn.RunTyped(nil, u, &AwardMissionRewardsParameters{
		MissionId:  "Mission_Season0_L0P0C2M1",
		Difficulty: "Easy",
		Won:        true,
	})
	if len(other.ItemsAdded) != 0 {
		t.Fatalf("disabled story category granted %d items", len(other.ItemsAdded))
	}
	_ = u.PlayfabData.WithReadOnly(func(current *user.Data) error {
		if current.DataVersion != before {
			t.Fatalf("disabled category changed DataVersion to %d", current.DataVersion)
		}
		return nil
	})
}

func TestAwardMissionRewardsMixedCategoryIsAtomic(t *testing.T) {
	// Story is enabled but inventory is not: the mission completion and its
	// item reward must both be withheld.
	setProgression(t, internal.Progression{Enabled: true, PlayFabStory: true})
	u := newTestAthensUser(t)
	fn := NewAwardMissionRewardsFunction()
	result := fn.RunTyped(nil, u, &AwardMissionRewardsParameters{
		MissionId:  "Mission_Season0_L0P0C1M1",
		Difficulty: "Easy",
		Won:        true,
	})
	if len(result.ItemsAdded) != 0 {
		t.Fatalf("mixed-category reward granted %d items", len(result.ItemsAdded))
	}
	_ = u.PlayfabData.WithReadOnly(func(current *user.Data) error {
		if current.DataVersion != 0 || len(current.Inventory) != 0 || len(current.StoryMissions) != 0 {
			t.Fatalf("mixed-category reward persisted partial state: %+v", current)
		}
		return nil
	})
}

func TestAwardMissionRewardsDailyLossStillRewards(t *testing.T) {
	setProgression(t, internal.Progression{Enabled: true, PlayFabDaily: true, PlayFabInventory: true})
	u := newTestAthensUser(t)
	fn := NewAwardMissionRewardsFunction()
	result := fn.RunTyped(nil, u, &AwardMissionRewardsParameters{
		MissionId:  "Mission_DailySkirmishPlus_1",
		Difficulty: "Easy",
		Won:        false,
	})
	if len(result.ItemsAdded) != 1 {
		t.Fatalf("daily loss reward items = %d, want 1", len(result.ItemsAdded))
	}
}
