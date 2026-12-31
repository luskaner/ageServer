package playfab

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"time"

	"github.com/luskaner/ageServer/server/internal/models/playfab"
)

// itemGUID returns a stable, deterministic GUID for an item name.
// Official AoM Catalog/GetItems requests supply item GUIDs in Ids and
// expect the same GUID back in Id (issue #766). Deriving the GUID from
// the name via SHA-256 keeps it stable across restarts without storing
// any additional state.
func itemGUID(name string) string {
	sum := sha256.Sum256([]byte(name))
	hex := fmt.Sprintf("%x", sum[:16])
	return fmt.Sprintf(
		"%s-%s-%s-%s-%s",
		hex[0:8],
		hex[8:12],
		hex[12:16],
		hex[16:20],
		hex[20:32],
	)
}

func addItem(name string, catalogItems map[string]playfab.CatalogItem, inventoryItems *[]playfab.InventoryItem) {
	guid := itemGUID(name)
	*inventoryItems = append(
		*inventoryItems,
		playfab.InventoryItem{
			Id:      guid,
			StackId: "default",
			Amount:  1,
			Type:    "catalogItem",
		},
	)
	dateFormatted := time.Date(2024, 5, 2, 3, 34, 0, 0, time.UTC).Format(playfab.Iso8601Layout)
	catalogItems[guid] =
		playfab.CatalogItem{
			Id:   guid,
			Type: "catalogItem",
			AlternateIds: []playfab.CatalogItemAlternativeId{
				{
					Type:  "FriendlyId",
					Value: name,
				},
			},
			FriendlyId:       name,
			Title:            playfab.CatalogItemTitle{NEUTRAL: name},
			CreatorEntity:    playfab.CatalogItemCreatorEntity{Id: "C15F9", Type: "title", TypeString: "title"},
			Platforms:        []any{},
			Tags:             []any{},
			CreationDate:     dateFormatted,
			LastModifiedDate: dateFormatted,
			StartDate:        dateFormatted,
			Contents:         []any{},
			Images:           []any{},
			ItemReferences:   []any{},
			DeepLinks:        []any{},
		}
}

func ItemName(category string, effectName string, rarity int) string {
	return fmt.Sprintf("Item_%s_%s_%d", category, effectName, rarity)
}

func Items(blessings []Blessings) (catalogItems map[string]playfab.CatalogItem, inventoryItems []playfab.InventoryItem) {
	catalogItems = make(map[string]playfab.CatalogItem)
	for _, b := range blessings {
		for _, r := range b.KnownRarities {
			if r > -1 {
				addItem(ItemName("Season0", b.EffectName, r), catalogItems, &inventoryItems)
				if strings.HasPrefix(b.EffectName, "GrantLegend") {
					addItem(ItemName("", b.EffectName, r), catalogItems, &inventoryItems)
				}
			}
		}
	}
	return
}
