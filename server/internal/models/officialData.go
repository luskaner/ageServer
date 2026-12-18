package models

// OfficialData records which of a user's documents were last refreshed from the
// official service through an authenticated session. It lets the routes tell a
// cached official value apart from a local default.
type OfficialData struct {
	Profile      bool `json:"profile,omitempty"`
	Achievements bool `json:"achievements,omitempty"`
	Challenges   bool `json:"challenges,omitempty"`
	Items        bool `json:"items,omitempty"`
	AvatarStats  bool `json:"avatarStats,omitempty"`
	Loadouts     bool `json:"loadouts,omitempty"`
}

type OfficialDataUpgradableDefaultData struct {
	InitialUpgradableDefaultData[*OfficialData]
}

func NewOfficialDataUpgradableDefaultData() *OfficialDataUpgradableDefaultData {
	return &OfficialDataUpgradableDefaultData{
		InitialUpgradableDefaultData: InitialUpgradableDefaultData[*OfficialData]{},
	}
}

func (o *OfficialDataUpgradableDefaultData) Default() *OfficialData {
	return &OfficialData{}
}

// ProfileInfo is the account progression and region read from the official
// service's GameProfileRow. Before the first sync it carries the local
// defaults: level 9999, no XP and the platform-derived region.
type ProfileInfo struct {
	Synced bool   `json:"synced,omitempty"`
	XP     uint32 `json:"xp"`
	Level  uint16 `json:"level"`
	Region uint8  `json:"region"`
}

type ProfileInfoUpgradableDefaultData struct {
	InitialUpgradableDefaultData[*ProfileInfo]
}

func NewProfileInfoUpgradableDefaultData() *ProfileInfoUpgradableDefaultData {
	return &ProfileInfoUpgradableDefaultData{
		InitialUpgradableDefaultData: InitialUpgradableDefaultData[*ProfileInfo]{},
	}
}

func (p *ProfileInfoUpgradableDefaultData) Default() *ProfileInfo {
	return &ProfileInfo{Level: 9_999}
}

// Achievement is one [achievementID, achievedDate] pair returned by the
// official getAchievements endpoint for the account.
type Achievement struct {
	ID           int32 `json:"id"`
	AchievedDate int64 `json:"achievedDate"`
}

// Achievements is the cached official achievement list of one profile.
type Achievements struct {
	Synced bool          `json:"synced,omitempty"`
	Rows   []Achievement `json:"rows,omitempty"`
}

type AchievementsUpgradableDefaultData struct {
	InitialUpgradableDefaultData[*Achievements]
}

func NewAchievementsUpgradableDefaultData() *AchievementsUpgradableDefaultData {
	return &AchievementsUpgradableDefaultData{
		InitialUpgradableDefaultData: InitialUpgradableDefaultData[*Achievements]{},
	}
}

func (a *AchievementsUpgradableDefaultData) Default() *Achievements {
	return &Achievements{}
}

// UserOfficialData returns a copy of the user's official-data flags. A nil or
// unavailable document yields the zero value (nothing synced yet).
func UserOfficialData(u User) (data OfficialData) {
	if u == nil {
		return
	}
	store := u.GetOfficialData()
	if store == nil {
		return
	}
	_ = store.WithReadOnly(func(current *OfficialData) error {
		if current != nil {
			data = *current
		}
		return nil
	})
	return
}
