package router

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/luskaner/ageServer/common/game"
	i "github.com/luskaner/ageServer/server/internal"
)

func TestGetAvailableLeaderboardsLayouts(t *testing.T) {
	type capture struct {
		version                          uint16
		blocks, block1Width, block3Width int
	}
	for title, cases := range map[string][]capture{
		game.AoE2: {{185, 9, 4, 9}, {190, 9, 4, 9}, {192, 10, 5, 9}, {193, 10, 5, 10}, {194, 10, 5, 10}, {191, 10, 5, 10}},
		game.AoE3: {{162, 9, 4, 7}, {194, 10, 5, 10}},
		game.AoE4: {{190, 9, 4, 9}, {191, 9, 4, 9}, {195, 10, 5, 10}, {197, 10, 5, 10}},
		game.AoM:  {{187, 9, 4, 9}, {191, 9, 4, 9}, {193, 10, 5, 10}},
	} {
		t.Run(title, func(t *testing.T) {
			g := newTestGame(t, title)
			h := gameHandler(title)
			data, err := os.ReadFile(filepath.Join("..", "..", "..", "resources", "responses", title, "leaderboards.json"))
			if err != nil {
				t.Fatal(err)
			}
			original := decodeJSONResponse(t, data)
			files := g.Resources().ArrayFiles()
			files["leaderboards.json"] = decodeJSONResponse(t, data)
			for _, tc := range cases {
				t.Run(fmt.Sprint(tc.version), func(t *testing.T) {
					sid := g.Sessions().Create(1, tc.version)
					rr := doRequest(h, http.MethodGet, "/game/Leaderboard/getAvailableLeaderboards", g, sid, "", nil)
					if rr.Code != http.StatusOK {
						t.Fatalf("HTTP %d: %s", rr.Code, rr.Body)
					}
					body := decodeJSONResponse(t, rr.Body.Bytes())
					if len(body) != tc.blocks {
						t.Fatalf("got %d blocks, want %d", len(body), tc.blocks)
					}
					if tc.blocks == 10 && !reflect.DeepEqual(body[9], i.A{}) {
						t.Fatalf("block 9 = %v, want []", body[9])
					}
					for block, width := range map[int]int{1: tc.block1Width, 3: tc.block3Width} {
						rows := body[block].(i.A)
						wantRows := original[block].(i.A)
						if len(rows) != len(wantRows) {
							t.Fatalf("block %d has %d rows, want %d", block, len(rows), len(wantRows))
						}
						for index, entry := range rows {
							row := entry.(i.A)
							if len(row) != width {
								t.Fatalf("block %d row %d has width %d, want %d", block, index, len(row), width)
							}
							if !reflect.DeepEqual(row, wantRows[index].(i.A)[:width]) {
								t.Fatalf("block %d row %d differs from resource prefix", block, index)
							}
						}
					}
					for index, block := range body {
						if index != 1 && index != 3 && !reflect.DeepEqual(block, original[index]) {
							t.Fatalf("block %d differs from resource", index)
						}
					}
					if tc.block3Width == 10 && !reflect.DeepEqual(body, original) {
						t.Fatal("full response differs from resource")
					}
					if !reflect.DeepEqual(files["leaderboards.json"], original) {
						t.Fatal("request modified shared resource")
					}
				})
			}
		})
	}
}
