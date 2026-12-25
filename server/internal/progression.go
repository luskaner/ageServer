package internal

// ProgressionCategory identifies one independent category of the opt-in
// [Progression] configuration. The zero value is never a category: keeping the
// list explicit avoids treating an unknown key as enabled through the master
// switch.
type ProgressionCategory string

const (
	ProgressionXP               ProgressionCategory = "XP"
	ProgressionRatings          ProgressionCategory = "Ratings"
	ProgressionAchievements     ProgressionCategory = "Achievements"
	ProgressionChallenges       ProgressionCategory = "Challenges"
	ProgressionItems            ProgressionCategory = "Items"
	ProgressionCurrency         ProgressionCategory = "Currency"
	ProgressionAvatarStats      ProgressionCategory = "AvatarStats"
	ProgressionPlayFabStory     ProgressionCategory = "PlayFabStory"
	ProgressionPlayFabDaily     ProgressionCategory = "PlayFabDaily"
	ProgressionPlayFabGauntlet  ProgressionCategory = "PlayFabGauntlet"
	ProgressionPlayFabInventory ProgressionCategory = "PlayFabInventory"
	ProgressionPlayFabPunchCard ProgressionCategory = "PlayFabPunchCard"
)

// ProgressionActive reports whether a category may create local progression.
// Enabled is the master switch: with the master false every category is off,
// preserving the legacy 2.1.0 behavior. An unknown category is always off.
func (p *Progression) ProgressionActive(category ProgressionCategory) bool {
	if p == nil || !p.Enabled {
		return false
	}
	switch category {
	case ProgressionXP:
		return p.XP
	case ProgressionRatings:
		return p.Ratings
	case ProgressionAchievements:
		return p.Achievements
	case ProgressionChallenges:
		return p.Challenges
	case ProgressionItems:
		return p.Items
	case ProgressionCurrency:
		return p.Currency
	case ProgressionAvatarStats:
		return p.AvatarStats
	case ProgressionPlayFabStory:
		return p.PlayFabStory
	case ProgressionPlayFabDaily:
		return p.PlayFabDaily
	case ProgressionPlayFabGauntlet:
		return p.PlayFabGauntlet
	case ProgressionPlayFabInventory:
		return p.PlayFabInventory
	case ProgressionPlayFabPunchCard:
		return p.PlayFabPunchCard
	default:
		return false
	}
}

// ProgressionEnabled reports whether progressive mode is active at all.
func (p *Progression) ProgressionEnabled() bool {
	return p != nil && p.Enabled
}
