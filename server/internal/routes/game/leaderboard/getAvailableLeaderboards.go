package leaderboard

import (
	"net/http"
	"slices"

	"github.com/luskaner/ageServer/common/game"
	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/models"
)

type leaderboardLayout struct {
	blocks, block1Width, block3Width int
}

// Only captured game/library pairs have a known layout.
var leaderboardLayouts = map[string]map[uint16]leaderboardLayout{
	game.AoE2: {185: {9, 4, 9}, 190: {9, 4, 9}, 192: {10, 5, 9}, 193: {10, 5, 10}, 194: {10, 5, 10}},
	game.AoE3: {162: {9, 4, 7}, 194: {10, 5, 10}},
	game.AoE4: {190: {9, 4, 9}, 191: {9, 4, 9}, 195: {10, 5, 10}, 197: {10, 5, 10}},
	game.AoM:  {187: {9, 4, 9}, 191: {9, 4, 9}, 193: {10, 5, 10}},
}

func GetAvailableLeaderboards(w http.ResponseWriter, r *http.Request) {
	g := models.G(r)
	catalog := g.Resources().ArrayFiles()["leaderboards.json"]
	layout, known := leaderboardLayouts[g.Title()][models.SessionOrPanic(r).GetClientLibVersion()]
	if known && layout.block3Width < 10 && len(catalog) >= layout.blocks {
		catalog = slices.Clone(catalog[:layout.blocks])
		if layout.block1Width < 5 {
			catalog[1] = leaderboardRowPrefixes(catalog[1].(i.A), layout.block1Width)
		}
		catalog[3] = leaderboardRowPrefixes(catalog[3].(i.A), layout.block3Width)
	}
	i.JSON(&w, catalog)
}

func leaderboardRowPrefixes(rows i.A, width int) i.A {
	result := make(i.A, len(rows))
	for index, row := range rows {
		result[index] = row.(i.A)[:width]
	}
	return result
}
