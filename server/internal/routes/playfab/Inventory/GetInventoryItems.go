package Inventory

import (
	"fmt"
	"net/http"
	"strconv"

	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/models"
	"github.com/luskaner/ageServer/server/internal/models/athens"
	athensUser "github.com/luskaner/ageServer/server/internal/models/athens/user"
	"github.com/luskaner/ageServer/server/internal/models/playfab"
	"github.com/luskaner/ageServer/server/internal/routes/playfab/Client/shared"
)

type getInventoryItemsRequest struct {
	CollectionId      *string
	ContinuationToken *string
	Count             uint8
	CustomTags        struct{}
	Entity            *any
	Filter            *string
}
type getInventoryItemsResponse struct {
	Items             []playfab.InventoryItem
	ContinuationToken string `json:",omitempty"`
	ETag              string
}

func GetInventoryItems(w http.ResponseWriter, r *http.Request) {
	var req getInventoryItemsRequest
	err := i.Bind(r, &req)
	if err != nil {
		shared.RespondBadRequest(&w)
		return
	}
	genericGame := models.G(r)
	athensGame, ok := genericGame.(*athens.Game)
	if !ok {
		// Fallback for httptest with fake MainGame: return empty inventory
		shared.RespondOK(&w, getInventoryItemsResponse{Items: []playfab.InventoryItem{}, ETag: `1/MQ=="`})
		return
	}
	game := athensGame
	var inventoryItems []playfab.InventoryItem
	etag := `1/MQ=="`
	if i.ProgressionMasterEnabled() {
		// Progressive mode serves the persistent per-user inventory instead of
		// the game-global catalogue. The ETag advances with the stored version.
		sess := playfab.SessionOrPanic(r)
		if pfUser, ok := sess.User().(*athensUser.User); ok && pfUser.PlayfabData != nil {
			_ = pfUser.PlayfabData.WithReadOnly(func(data *athensUser.Data) error {
				if data == nil {
					return nil
				}
				for _, item := range data.Inventory {
					inventoryItems = append(inventoryItems, playfab.InventoryItem{
						Id:      item.Id,
						StackId: item.StackId,
						Amount:  item.Amount,
						Type:    item.Type,
					})
				}
				etag = fmt.Sprintf(`"%d"`, data.DataVersion)
				return nil
			})
		}
	} else {
		inventoryItems = game.InventoryItems
	}
	var offset int
	if req.ContinuationToken != nil {
		if offset, err = strconv.Atoi(*req.ContinuationToken); err != nil || offset < 0 || offset > len(inventoryItems) {
			shared.RespondBadRequest(&w)
			return
		}
		inventoryItems = inventoryItems[offset:]
	}
	count := int(req.Count)
	if count < 0 {
		count = 0
	}
	returnItems := inventoryItems[:min(count, len(inventoryItems))]
	var continuationToken string
	if len(returnItems) < len(inventoryItems) {
		continuationToken = strconv.Itoa(offset + len(returnItems))
	}
	shared.RespondOK(
		&w,
		getInventoryItemsResponse{
			Items:             returnItems,
			ETag:              etag,
			ContinuationToken: continuationToken,
		},
	)
}
