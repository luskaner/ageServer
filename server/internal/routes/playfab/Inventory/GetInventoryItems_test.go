package Inventory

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

func newTestAthensGameWithInventory(items []playfab.InventoryItem) *athens.Game {
	return &athens.Game{InventoryItems: items}
}

func inventoryRequest(t *testing.T, game models.Game, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/Inventory/GetInventoryItems", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	ctx := context.WithValue(req.Context(), models.GameContextKey, game)
	req = req.WithContext(ctx)
	w := httptest.NewRecorder()
	GetInventoryItems(w, req)
	return w
}

func parseInventoryResponse(t *testing.T, w *httptest.ResponseRecorder) getInventoryItemsResponse {
	t.Helper()
	var envelope struct {
		Data getInventoryItemsResponse `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("response is not JSON: %v (%q)", err, w.Body.String())
	}
	return envelope.Data
}

func makeItems(n int) []playfab.InventoryItem {
	items := make([]playfab.InventoryItem, n)
	for j := range n {
		items[j] = playfab.InventoryItem{Id: "item-guid", StackId: "default", Amount: 1, Type: "catalogItem"}
	}
	return items
}

func TestInventoryETagFormula(t *testing.T) {
	// Issue #766: ETag = "1/" + base64(decimal(items + 1)).
	cases := []struct {
		count int
		want  string
	}{
		{0, "1/MQ=="},  // base64("1")
		{1, "1/Mg=="},  // base64("2")
		{44, "1/NDU="}, // base64("45")
		{9, "1/MTA="},  // base64("10")
		{99, "1/MTAw"}, // base64("100")
	}
	for _, tc := range cases {
		got := inventoryETag(tc.count)
		if got != tc.want {
			t.Errorf("inventoryETag(%d) = %q, want %q", tc.count, got, tc.want)
		}
	}
}

func TestGetInventoryItemsETagVariesWithCount(t *testing.T) {
	// ETag must reflect the total inventory size, not a hardcoded literal.
	game := newTestAthensGameWithInventory(makeItems(3))
	w := inventoryRequest(t, game, `{"Count":50}`)
	data := parseInventoryResponse(t, w)
	want := inventoryETag(3)
	if data.ETag != want {
		t.Fatalf("ETag = %q, want %q", data.ETag, want)
	}
	// Verify it's NOT the old hardcoded value with spurious quote.
	if data.ETag == `1/MQ=="` {
		t.Fatal("ETag is the old hardcoded literal with spurious quote")
	}
}

func TestGetInventoryItemsZeroItemsETag(t *testing.T) {
	game := newTestAthensGameWithInventory(makeItems(0))
	w := inventoryRequest(t, game, `{"Count":50}`)
	data := parseInventoryResponse(t, w)
	if data.ETag != "1/MQ==" {
		t.Fatalf("ETag = %q, want %q", data.ETag, "1/MQ==")
	}
	if data.Items == nil {
		t.Fatal("Items is nil, want empty array")
	}
}

func TestGetInventoryItemsNegativeContinuationTokenRejected(t *testing.T) {
	// Issue #766: negative offset must not panic with slice bounds out of range.
	game := newTestAthensGameWithInventory(makeItems(2))
	w := inventoryRequest(t, game, `{"Count":50,"ContinuationToken":"-1"}`)
	var envelope struct {
		ErrorCode int32 `json:"errorCode"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("response is not JSON: %v (%q)", err, w.Body.String())
	}
	if envelope.ErrorCode == 0 {
		t.Fatal("expected error response for negative ContinuationToken")
	}
}

func TestGetInventoryItemsOutOfRangeContinuationTokenRejected(t *testing.T) {
	// Issue #766: offset beyond length must not panic.
	game := newTestAthensGameWithInventory(makeItems(2))
	w := inventoryRequest(t, game, `{"Count":50,"ContinuationToken":"99"}`)
	var envelope struct {
		ErrorCode int32 `json:"errorCode"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("response is not JSON: %v (%q)", err, w.Body.String())
	}
	if envelope.ErrorCode == 0 {
		t.Fatal("expected error response for out-of-range ContinuationToken")
	}
}

func TestGetInventoryItemsMalformedContinuationTokenRejected(t *testing.T) {
	game := newTestAthensGameWithInventory(makeItems(2))
	w := inventoryRequest(t, game, `{"Count":50,"ContinuationToken":"abc"}`)
	var envelope struct {
		ErrorCode int32 `json:"errorCode"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("response is not JSON: %v (%q)", err, w.Body.String())
	}
	if envelope.ErrorCode == 0 {
		t.Fatal("expected error response for malformed ContinuationToken")
	}
}

func TestGetInventoryItemsExactLengthOffsetReturnsEmpty(t *testing.T) {
	// Offset exactly at length is valid and returns an empty page.
	game := newTestAthensGameWithInventory(makeItems(2))
	w := inventoryRequest(t, game, `{"Count":50,"ContinuationToken":"2"}`)
	data := parseInventoryResponse(t, w)
	if len(data.Items) != 0 {
		t.Fatalf("Items count = %d, want 0", len(data.Items))
	}
}

func TestGetInventoryItemsValidPagination(t *testing.T) {
	game := newTestAthensGameWithInventory(makeItems(5))
	// First page: 2 items.
	w := inventoryRequest(t, game, `{"Count":2}`)
	data := parseInventoryResponse(t, w)
	if len(data.Items) != 2 {
		t.Fatalf("page 1: Items count = %d, want 2", len(data.Items))
	}
	if data.ContinuationToken != "2" {
		t.Fatalf("page 1: ContinuationToken = %q, want %q", data.ContinuationToken, "2")
	}
	// Second page: offset 2, 2 items.
	w = inventoryRequest(t, game, `{"Count":2,"ContinuationToken":"2"}`)
	data = parseInventoryResponse(t, w)
	if len(data.Items) != 2 {
		t.Fatalf("page 2: Items count = %d, want 2", len(data.Items))
	}
	if data.ContinuationToken != "4" {
		t.Fatalf("page 2: ContinuationToken = %q, want %q", data.ContinuationToken, "4")
	}
	// Third page: offset 4, 1 item, no continuation.
	w = inventoryRequest(t, game, `{"Count":2,"ContinuationToken":"4"}`)
	data = parseInventoryResponse(t, w)
	if len(data.Items) != 1 {
		t.Fatalf("page 3: Items count = %d, want 1", len(data.Items))
	}
	if data.ContinuationToken != "" {
		t.Fatalf("page 3: ContinuationToken = %q, want empty", data.ContinuationToken)
	}
}

func TestGetInventoryItemsNonAthensGameFallback(t *testing.T) {
	game := &models.MainGame{}
	w := inventoryRequest(t, game, `{"Count":50}`)
	data := parseInventoryResponse(t, w)
	if data.ETag != "1/MQ==" {
		t.Fatalf("fallback ETag = %q, want %q", data.ETag, "1/MQ==")
	}
	if data.Items == nil {
		t.Fatal("fallback Items is nil, want empty array")
	}
}
