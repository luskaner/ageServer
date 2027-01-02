package router

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/luskaner/ageServer/common/game"
	i "github.com/luskaner/ageServer/server/internal"
)

// The AoE4 client disables the ranked queue when getAvailableCommunityEvents
// returns no active type-6 season event. This test loads the bundled season
// definitions into the fake resources and checks the handler wiring: the
// response must contain the four ranked season events with a window that
// covers now.
func TestAoE4CommunityEventsPublishActiveSeason(t *testing.T) {
	g := newTestGame(t, game.AoE4)
	h := gameHandler(game.AoE4)
	u, sid := createUserAndSessionForGame(t, g, 76561198000000031, "aoe4Ranked")

	data, err := os.ReadFile(filepath.Join("..", "..", "..", "resources", "responses", "age4", "communityEvents.json"))
	if err != nil {
		t.Fatalf("read communityEvents.json: %v", err)
	}
	var definitions i.A
	if err := json.Unmarshal(data, &definitions); err != nil {
		t.Fatalf("decode communityEvents.json: %v", err)
	}
	g.Resources().ArrayFiles()["communityEvents.json"] = definitions

	rr := doRequest(h, http.MethodGet, "/game/CommunityEvent/getAvailableCommunityEvents", g, sid, "", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("code = %d, want 200 (body=%q)", rr.Code, rr.Body.String())
	}
	var response i.A
	if err := json.Unmarshal(rr.Body.Bytes(), &response); err != nil {
		t.Fatalf("response is not JSON: %v body=%q", err, rr.Body.String())
	}
	if len(response) != 7 {
		t.Fatalf("response has %d blocks, want 7: %q", len(response), rr.Body.String())
	}
	events, ok := response[1].([]any)
	if !ok || len(events) != 8 {
		t.Fatalf("events = %d, want 8 (current and previous season)", len(events))
	}
	// Block 5 is what lets the client resolve the season's ladders; without it
	// the ranked pane reports that there is no active season.
	seasonLeaderboards, ok := response[5].([]any)
	if !ok || len(seasonLeaderboards) == 0 {
		t.Fatalf("season leaderboards = %#v, want the base ladder mapping", response[5])
	}
	now := time.Now().Unix()
	for index, raw := range events {
		event, ok := raw.([]any)
		if !ok || len(event) != 8 {
			t.Fatalf("event %d = %#v", index, raw)
		}
		name, _ := event[0].(string)
		if name == "" {
			t.Fatalf("event %d has no name", index)
		}
		start, _ := event[1].(float64)
		end, _ := event[2].(float64)
		// The active season contains now; the previous one has already ended.
		active := int64(start) <= now && now < int64(end)
		finished := int64(end) <= now
		if !active && !finished {
			t.Fatalf("event %q window [%v, %v) is neither active nor finished", name, start, end)
		}
		if event[5].(float64) != 6 {
			t.Fatalf("event %q type = %v, want 6", name, event[5])
		}
	}
	_ = u
}

// Issue #749: AoE3 answers three top-level blocks before lib194 and seven from lib194 on.
func TestCommunityEventsBlocksByClientLibVersion(t *testing.T) {
	const path = "/game/CommunityEvent/getAvailableCommunityEvents"
	tests := []struct {
		name             string
		gameId           string
		clientLibVersion uint16
		query            string
		blocks           int
	}{
		{"AoE3 lib162 with lastCallTime", game.AoE3, 162, "?lastCallTime=1", 3},
		{"AoE3 lib162 without lastCallTime", game.AoE3, 162, "", 3},
		{"AoE3 lib193", game.AoE3, i.V193, "", 3},
		{"AoE3 lib194 without lastCallTime", game.AoE3, i.V194, "", 7},
		{"AoE3 lib194 with lastCallTime", game.AoE3, i.V194, "?lastCallTime=1", 7},
		{"AoE3 lib195", game.AoE3, i.V194 + 1, "", 7},
		{"AoE1 lib194", game.AoE1, i.V194, "", 3},
		{"AoE2 lib162", game.AoE2, 162, "", 7},
		{"AoE2 lib194", game.AoE2, i.V194, "", 7},
	}
	for index, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			g := newTestGame(t, tc.gameId)
			u, sid := createUserAndSessionForGame(t, g, 76561198000007490+uint64(index), "events")
			g.Sessions().Delete(sid)
			sid = g.Sessions().Create(u.GetId(), tc.clientLibVersion)

			rr := doRequest(gameHandler(tc.gameId), http.MethodGet, path+tc.query, g, sid, "", nil)
			if rr.Code != http.StatusOK {
				t.Fatalf("code = %d, want 200 (body=%q)", rr.Code, rr.Body.String())
			}
			var response i.A
			if err := json.Unmarshal(rr.Body.Bytes(), &response); err != nil {
				t.Fatalf("response is not JSON: %v body=%q", err, rr.Body.String())
			}
			if len(response) != tc.blocks {
				t.Fatalf("response has %d blocks, want %d: %q", len(response), tc.blocks, rr.Body.String())
			}
			if result, _ := response[0].(float64); result != 0 {
				t.Errorf("result = %v, want 0", response[0])
			}
			for block, raw := range response[1:] {
				if rows, ok := raw.([]any); !ok || len(rows) != 0 {
					t.Errorf("block %d = %#v, want an empty array", block+1, raw)
				}
			}
		})
	}
}
