package dow

import "github.com/luskaner/ageServer/server/internal/models"

type dowPresenceDefinitions struct {
	models.MainPresenceDefinitions
}

type rawPresenceDefinition int32

func (id rawPresenceDefinition) GetId() int32      { return int32(id) }
func (id rawPresenceDefinition) GetLabel() *string { return nil }

// Get falls back to the raw presence ID with a nil label when DoW does not ship
// presenceData.json, preserving the 18-element friend/profile wire shape.
func (pd *dowPresenceDefinitions) Get(id int32) *models.PresenceDefinition {
	if def := pd.MainPresenceDefinitions.Get(id); def != nil {
		return def
	}
	var fallback models.PresenceDefinition = rawPresenceDefinition(id)
	return &fallback
}
