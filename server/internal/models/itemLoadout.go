package models

import (
	"iter"
	"maps"

	mapset "github.com/deckarep/golang-set/v3"
	i "github.com/luskaner/ageServer/server/internal"
)

const (
	// MaxItemLoadouts is the largest number of loadouts one profile can keep.
	MaxItemLoadouts = 32
	// MaxItemOrLocIDsPerLoadout bounds the entries stored in one loadout.
	MaxItemOrLocIDsPerLoadout = 256
)

type ItemLoadout interface {
	Encode(profileID int32) i.A
	Update(loadoutName string, loadoutType int32, itemOrLocIds mapset.Set[int32])
}

type ItemLoadouts interface {
	Get(id int32) ItemLoadout
	NewItemLoadout(loadoutName string, loadoutType int32, itemOrLocIds mapset.Set[int32], profileID int32) i.A
	Iter() iter.Seq[ItemLoadout]
}

type MainItemLoadout struct {
	LoadoutID    int32
	LoadoutName  string
	ItemOrLocIDs mapset.Set[int32]
	LoadoutType  int32
	// TODO: Implement fields
	// AtributeKeys  []any
	// RecurseLevels []int32
}

func (l *MainItemLoadout) Encode(profileID int32) i.A {
	return i.A{
		l.LoadoutID,
		profileID,
		l.LoadoutName,
		l.LoadoutType,
		// FIXME: Change to appropriate data
		"[]", // attributes (empty JSON array)
	}
}

// NewMainItemLoadoutFromRaw decodes one loadout row of the official
// getItemLoadouts answer ([loadoutID, profileID, name, type, attributes]).
func NewMainItemLoadoutFromRaw(row i.A) (*MainItemLoadout, bool) {
	if len(row) < 4 {
		return nil, false
	}
	id, ok := i.NumberToInt64(row[0])
	if !ok {
		return nil, false
	}
	name, _ := row[2].(string)
	loadoutType, ok := i.NumberToInt64(row[3])
	if !ok {
		return nil, false
	}
	return &MainItemLoadout{
		LoadoutID:    int32(id),
		LoadoutName:  name,
		ItemOrLocIDs: mapset.NewThreadUnsafeSet[int32](),
		LoadoutType:  int32(loadoutType),
	}, true
}

func (l *MainItemLoadout) Update(loadoutName string, loadoutType int32, itemOrLocIds mapset.Set[int32]) {
	if itemOrLocIds != nil && itemOrLocIds.Cardinality() > MaxItemOrLocIDsPerLoadout {
		return
	}
	l.LoadoutName = loadoutName
	l.LoadoutType = loadoutType
	l.ItemOrLocIDs = itemOrLocIds
}

type MainItemLoadouts struct {
	ItemLoadouts map[int32]ItemLoadout `json:"itemLoadouts"`
}

func (l *MainItemLoadouts) Get(id int32) ItemLoadout {
	itemLoadout, ok := l.ItemLoadouts[id]
	if !ok {
		return nil
	}
	return itemLoadout
}

func (l *MainItemLoadouts) NewItemLoadout(loadoutName string, loadoutType int32, itemOrLocIds mapset.Set[int32], profileID int32) i.A {
	if l == nil || len(l.ItemLoadouts) >= MaxItemLoadouts ||
		(itemOrLocIds != nil && itemOrLocIds.Cardinality() > MaxItemOrLocIDsPerLoadout) {
		return nil
	}
	if l.ItemLoadouts == nil {
		l.ItemLoadouts = make(map[int32]ItemLoadout)
	}
	var loadoutID int32
	i.WithRng(func(rand *i.RandReader) {
		for loadoutID = rand.Int32(); ; {
			if _, exists := l.ItemLoadouts[loadoutID]; !exists {
				break
			}
		}
	})
	itemLoadout := &MainItemLoadout{
		LoadoutID:    loadoutID,
		LoadoutName:  loadoutName,
		ItemOrLocIDs: itemOrLocIds,
		LoadoutType:  loadoutType,
	}
	l.ItemLoadouts[loadoutID] = itemLoadout
	return itemLoadout.Encode(profileID)
}

func (l *MainItemLoadouts) Iter() iter.Seq[ItemLoadout] {
	return maps.Values(l.ItemLoadouts)
}

type ItemLoadoutsUpgradableDefaultData struct {
	InitialUpgradableDefaultData[*MainItemLoadouts]
}

func NewItemLoadoutsUpgradableDefaultData() *ItemLoadoutsUpgradableDefaultData {
	return &ItemLoadoutsUpgradableDefaultData{
		InitialUpgradableDefaultData: InitialUpgradableDefaultData[*MainItemLoadouts]{},
	}
}

func (i *ItemLoadoutsUpgradableDefaultData) Default() *MainItemLoadouts {
	return &MainItemLoadouts{
		ItemLoadouts: make(map[int32]ItemLoadout),
	}
}
