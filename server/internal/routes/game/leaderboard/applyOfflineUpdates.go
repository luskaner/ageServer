package leaderboard

import (
	"net/http"

	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/logger"
)

// ApplyOfflineUpdates implements /game/leaderboard/applyOfflineUpdates. Issue
// #779 assigned this route to avatar-stat progression, but only a local-only
// AoE2 capture exists, so its official payload and side effects remain
// evidence-gated. The handler therefore logs the form and returns the static
// [0, [], []] response without mutating any stat in legacy or progressive mode.
// The response model may later include achievementsGranted, coordinated with
// the achievement progression issue and the atomic reward policy.
func ApplyOfflineUpdates(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err == nil && len(r.PostForm) > 0 {
		logger.Printf("leaderboard.applyOfflineUpdates: form=%s\n", r.PostForm.Encode())
	} else if err != nil {
		logger.Printf("leaderboard.applyOfflineUpdates: parse error: %s\n", err)
	} else {
		logger.Printf("leaderboard.applyOfflineUpdates: no form data\n")
	}
	i.JSON(&w, i.A{0, i.A{}, i.A{}})
}
