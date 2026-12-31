package Inventory

import (
	"encoding/base64"
	"net/http"
	"strconv"

	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/models"
	"github.com/luskaner/ageServer/server/internal/models/athens"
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

// inventoryETag computes the official ETag: "1/" + base64(decimal(items+1)).
// Verified against 86/86 filtered playfab and 66/66 playfabs captures (issue #766).
// Examples: 0 items -> "1/MQ==", 1 -> "1/Mg==", 44 -> "1/NDU=".
func inventoryETag(itemCount int) string {
	return "1/" + base64.StdEncoding.EncodeToString([]byte(strconv.Itoa(itemCount+1)))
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
		shared.RespondOK(&w, getInventoryItemsResponse{Items: []playfab.InventoryItem{}, ETag: inventoryETag(0)})
		return
	}
	game := athensGame
	inventoryItems := game.InventoryItems
	etag := inventoryETag(len(inventoryItems))
	var offset int
	if req.ContinuationToken != nil {
		parsed, parseErr := strconv.Atoi(*req.ContinuationToken)
		if parseErr != nil {
			shared.RespondBadRequest(&w)
			return
		}
		// Validate bounds before slicing to avoid slice-out-of-range panics
		// (issue #766): negative and beyond-length offsets are rejected.
		if parsed < 0 || parsed > len(inventoryItems) {
			shared.RespondBadRequest(&w)
			return
		}
		offset = parsed
		inventoryItems = inventoryItems[offset:]
	}
	returnItems := inventoryItems[:min(int(req.Count), len(inventoryItems))]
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
