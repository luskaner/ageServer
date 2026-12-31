package playfab

import (
	"regexp"
	"testing"
)

var guidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func TestItemGUIDFormat(t *testing.T) {
	guid := itemGUID("Item_Season0_Effect_0")
	if !guidPattern.MatchString(guid) {
		t.Fatalf("itemGUID result %q is not a valid GUID format", guid)
	}
}

func TestItemGUIDDeterministic(t *testing.T) {
	// Same name must always produce the same GUID (stable identity).
	name := "Item_Season0_GrantLegend_1"
	first := itemGUID(name)
	second := itemGUID(name)
	if first != second {
		t.Fatalf("itemGUID not deterministic: %q != %q", first, second)
	}
}

func TestItemGUIDDistinctForDistinctNames(t *testing.T) {
	a := itemGUID("Item_Season0_Effect_0")
	b := itemGUID("Item_Season0_Effect_1")
	if a == b {
		t.Fatalf("itemGUID collision: both names produced %q", a)
	}
}

func TestItemsKeyedByGUID(t *testing.T) {
	// Issue #766: catalog map must be keyed by GUID, not readable name.
	blessings := []Blessings{
		{
			EffectName:    "TestEffect",
			KnownRarities: []int{0},
		},
	}
	catalogItems, inventoryItems := Items(blessings)
	if len(catalogItems) != 1 {
		t.Fatalf("catalogItems count = %d, want 1", len(catalogItems))
	}
	if len(inventoryItems) != 1 {
		t.Fatalf("inventoryItems count = %d, want 1", len(inventoryItems))
	}
	// The map key must be a GUID, not the readable name.
	for key, item := range catalogItems {
		if !guidPattern.MatchString(key) {
			t.Fatalf("catalog key %q is not a GUID", key)
		}
		if item.Id != key {
			t.Fatalf("catalog item Id %q does not match map key %q", item.Id, key)
		}
		if item.FriendlyId == key {
			t.Fatal("FriendlyId should be the readable name, not the GUID")
		}
		// Inventory item must reference the same GUID.
		if inventoryItems[0].Id != key {
			t.Fatalf("inventory item Id %q does not match catalog GUID %q", inventoryItems[0].Id, key)
		}
	}
}
