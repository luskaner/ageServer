package achievement

import (
	"net/http"

	i "github.com/luskaner/ageServer/server/internal"
)

func SyncStats(w http.ResponseWriter, _ *http.Request) {
	if i.ProgressionMasterEnabled() {
		// Progressive mode acknowledges the sync without inventing side
		// effects or achievement pushes; eligibility is evaluated from trusted
		// match results instead.
		i.JSON(&w, i.A{0})
		return
	}
	// Legacy 2.1.0 behavior.
	i.JSON(&w,
		i.A{2},
	)
}
