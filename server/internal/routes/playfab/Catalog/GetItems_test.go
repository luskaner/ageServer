package Catalog

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/luskaner/ageServer/server/internal/models"
	"github.com/luskaner/ageServer/server/internal/models/athens"
	"github.com/luskaner/ageServer/server/internal/models/playfab"
)

// newTestAthensGame builds a minimal *athens.Game with only the fields the
// Catalog handler reads. The embedded models.Game interface is left nil
// because the handler accesses CatalogItems directly.
func newTestAthensGame(catalogItems map[string]playfab.CatalogItem) *athens.Game {
	return &athens.Game{CatalogItems: catalogItems}
}

func catalogRequest(t *testing.T, game models.Game, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/Catalog/GetItems", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	ctx := context.WithValue(req.Context(), models.GameContextKey, game)
	req = req.WithContext(ctx)
	w := httptest.NewRecorder()
	GetItems(w, req)
	return w
}

func parseCatalogResponse(t *testing.T, w *httptest.ResponseRecorder) getItemsResponse {
	t.Helper()
	var envelope struct {
		Data getItemsResponse `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("response is not JSON: %v (%q)", err, w.Body.String())
	}
	return envelope.Data
}

func TestGetItemsReturnsEmptyArrayForUnknownGUID(t *testing.T) {
	// Issue #766: unknown GUIDs must return an empty array, not null.
	game := newTestAthensGame(map[string]playfab.CatalogItem{})
	w := catalogRequest(t, game, `{"Ids":["00000000-0000-0000-0000-000000000000"]}`)
	data := parseCatalogResponse(t, w)
	if data.Items == nil {
		t.Fatal("Items is nil, want empty array (JSON null)")
	}
	if len(data.Items) != 0 {
		t.Fatalf("Items = %v, want empty", data.Items)
	}
}

func TestGetItemsFindsItemByGUID(t *testing.T) {
	// Issue #766: catalog is keyed by GUID; lookup by GUID must succeed.
	guid := "a1b2c3d4-e5f6-7890-abcd-ef1234567890"
	game := newTestAthensGame(map[string]playfab.CatalogItem{
		guid: {
			Id:         guid,
			Type:       "catalogItem",
			FriendlyId: "Item_Season0_Effect_0",
			AlternateIds: []playfab.CatalogItemAlternativeId{
				{Type: "FriendlyId", Value: "Item_Season0_Effect_0"},
			},
		},
	})
	w := catalogRequest(t, game, `{"Ids":["`+guid+`"]}`)
	data := parseCatalogResponse(t, w)
	if len(data.Items) != 1 {
		t.Fatalf("Items count = %d, want 1", len(data.Items))
	}
	if data.Items[0].Id != guid {
		t.Fatalf("Item Id = %q, want %q", data.Items[0].Id, guid)
	}
	if data.Items[0].FriendlyId != "Item_Season0_Effect_0" {
		t.Fatalf("FriendlyId = %q, want readable name", data.Items[0].FriendlyId)
	}
}

func TestGetItemsMixedKnownAndUnknownGUIDs(t *testing.T) {
	guid := "a1b2c3d4-e5f6-7890-abcd-ef1234567890"
	game := newTestAthensGame(map[string]playfab.CatalogItem{
		guid: {Id: guid, Type: "catalogItem", FriendlyId: "Item_A"},
	})
	w := catalogRequest(t, game, `{"Ids":["`+guid+`","00000000-0000-0000-0000-000000000000"]}`)
	data := parseCatalogResponse(t, w)
	if len(data.Items) != 1 {
		t.Fatalf("Items count = %d, want 1 (only known GUID)", len(data.Items))
	}
	if data.Items[0].Id != guid {
		t.Fatalf("Item Id = %q, want %q", data.Items[0].Id, guid)
	}
}

func TestGetItemsNonAthensGameReturnsEmptyArray(t *testing.T) {
	// Fallback path: non-athens game returns empty array, not null.
	game := &models.MainGame{}
	w := catalogRequest(t, game, `{"Ids":["some-guid"]}`)
	data := parseCatalogResponse(t, w)
	if data.Items == nil {
		t.Fatal("Items is nil, want empty array")
	}
	if len(data.Items) != 0 {
		t.Fatalf("Items = %v, want empty", data.Items)
	}
}

func TestGetItemsEmptyIdsReturnsBadRequest(t *testing.T) {
	game := newTestAthensGame(map[string]playfab.CatalogItem{})
	w := catalogRequest(t, game, `{"Ids":[]}`)
	if w.Code != http.StatusOK {
		// RespondBadRequest writes a JSON error envelope with HTTP 200;
		// verify the error code in the body instead.
		var envelope struct {
			ErrorCode int32 `json:"errorCode"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
			t.Fatalf("response is not JSON: %v", err)
		}
		if envelope.ErrorCode == 0 {
			t.Fatal("expected error response for empty Ids")
		}
	}
}
