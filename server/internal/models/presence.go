package models

import (
	"strings"

	"github.com/luskaner/ageServer/common/game"
	i "github.com/luskaner/ageServer/server/internal"
)

type PresenceDefinitions interface {
	Initialize(presence i.A)
	Get(id int32) *PresenceDefinition
}

type PresenceDefinition interface {
	GetId() int32
	GetLabel() *string
}

type MainPresenceDefinitions struct {
	data map[int32]PresenceDefinition
}

func (pd *MainPresenceDefinitions) Initialize(presence i.A) {
	if len(presence) > 0 {
		rawData := presence[1].(i.A) // presence definitions
		pd.data = make(map[int32]PresenceDefinition, len(rawData))
		for _, rawPresence := range rawData {
			rawPresenceArr := rawPresence.(i.A)
			id := int32(rawPresenceArr[0].(float64)) // id
			var label *string
			if rawPresenceArr[2] != nil { // label
				label = new(rawPresenceArr[2].(string))
			}
			pd.data[id] = &MainPresenceDefinition{
				id:    id,
				label: label,
			}
		}
	} else {
		pd.data = map[int32]PresenceDefinition{
			// Offline
			0: &MainPresenceDefinition{
				id:    0,
				label: nil,
			},
			// Online
			1: &MainPresenceDefinition{
				id:    1,
				label: nil,
			},
		}
	}
}

func (pd *MainPresenceDefinitions) Get(id int32) *PresenceDefinition {
	presenceDefinition, ok := pd.data[id]
	if !ok {
		return nil
	}
	return &presenceDefinition
}

type MainPresenceDefinition struct {
	id    int32
	label *string
}

func (pd *MainPresenceDefinition) GetId() int32 {
	return pd.id
}

func (pd *MainPresenceDefinition) GetLabel() *string {
	return pd.label
}

const (
	aoe4PresencePropertyID     int32 = 1409823
	aomPresencePropertyID      int32 = 1
	aomDefaultPresenceProperty       = "RP_In_The_Main_Menu"
)

// PresencePropertiesUpgradableDefaultData defines the new-user presence
// property defaults per title. Official captures do not prove whether an
// initial property is a new-user default or retained state, so these are the
// documented LAN-server defaults; later updates are persisted per user.
type PresencePropertiesUpgradableDefaultData struct {
	InitialUpgradableDefaultData[*map[int32]string]
	gameId string
}

func NewPresencePropertiesUpgradableDefaultData(gameId string) *PresencePropertiesUpgradableDefaultData {
	return &PresencePropertiesUpgradableDefaultData{
		InitialUpgradableDefaultData: InitialUpgradableDefaultData[*map[int32]string]{},
		gameId:                       gameId,
	}
}

func (p *PresencePropertiesUpgradableDefaultData) Default() *map[int32]string {
	properties := map[int32]string{}
	switch p.gameId {
	case game.AoE4:
		// AoE4 captures show property 1409823 with an empty-string value in
		// 18 of 30 initial pushes; empty strings are valid state for AoE4.
		properties[aoe4PresencePropertyID] = ""
	case game.AoM:
		// AoM captures show property 1 in every initial push, with
		// RP_In_The_Main_Menu in 65 of 66.
		properties[aomPresencePropertyID] = aomDefaultPresenceProperty
	}
	return &properties
}

func baseLanguage(language string) string {
	language = strings.ToLower(strings.TrimSpace(language))
	if idx := strings.IndexAny(language, "-_"); idx >= 0 {
		language = language[:idx]
	}
	return language
}

// localizePresenceLabel resolves the label for the title and login language.
// Only the labels observed localized in the captures are translated: AoE4's
// online label is "En línea" for Spanish sessions and stays "Online" for
// English and other languages. Null labels stay null for titles whose
// captures use null.
func localizePresenceLabel(gameID, language string, label *string) *string {
	if label == nil {
		return nil
	}
	switch gameID {
	case game.AoE2, game.AoE3, game.AoM:
		return nil
	}
	if gameID == game.AoE4 && baseLanguage(language) == "es" && *label == "Online" {
		translated := "En línea"
		return &translated
	}
	return label
}
