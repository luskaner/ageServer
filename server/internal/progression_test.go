package internal

import "testing"

func TestProgressionMasterAndCategories(t *testing.T) {
	all := Progression{
		Enabled:          true,
		XP:               true,
		Ratings:          true,
		Achievements:     true,
		Challenges:       true,
		Items:            true,
		Currency:         true,
		AvatarStats:      true,
		PlayFabStory:     true,
		PlayFabDaily:     true,
		PlayFabGauntlet:  true,
		PlayFabInventory: true,
		PlayFabPunchCard: true,
	}
	categories := []ProgressionCategory{
		ProgressionXP, ProgressionRatings, ProgressionAchievements,
		ProgressionChallenges, ProgressionItems, ProgressionCurrency,
		ProgressionAvatarStats, ProgressionPlayFabStory, ProgressionPlayFabDaily,
		ProgressionPlayFabGauntlet, ProgressionPlayFabInventory, ProgressionPlayFabPunchCard,
	}
	for _, category := range categories {
		if !all.ProgressionActive(category) {
			t.Errorf("%s inactive with Enabled=true", category)
		}
	}
	if all.ProgressionActive(ProgressionCategory("Unknown")) {
		t.Error("unknown category must be inactive")
	}
	masterOff := all
	masterOff.Enabled = false
	for _, category := range categories {
		if masterOff.ProgressionActive(category) {
			t.Errorf("%s active with master Enabled=false", category)
		}
	}
	if masterOff.ProgressionEnabled() {
		t.Error("master should report disabled")
	}
}
