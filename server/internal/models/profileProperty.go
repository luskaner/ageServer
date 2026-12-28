package models

const (
	// MaxProfileProperties is the largest number of profile properties one
	// profile can store.
	MaxProfileProperties = 64
	// MaxProfilePropertyKeyLength bounds one property name in bytes.
	MaxProfilePropertyKeyLength = 128
	// MaxProfilePropertiesBytes bounds the serialized size of the whole
	// profile-properties document.
	MaxProfilePropertiesBytes = 64 * 1024
)

type ProfilePropertiesUpgradableDefaultData struct {
	InitialUpgradableDefaultData[*map[string]string]
}

func NewProfilePropertiesUpgradableDefaultData() *ProfilePropertiesUpgradableDefaultData {
	return &ProfilePropertiesUpgradableDefaultData{
		InitialUpgradableDefaultData: InitialUpgradableDefaultData[*map[string]string]{},
	}
}

func (p *ProfilePropertiesUpgradableDefaultData) Default() *map[string]string {
	return &map[string]string{}
}
