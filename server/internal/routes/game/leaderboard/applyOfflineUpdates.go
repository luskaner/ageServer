package leaderboard

import (
	"net/http"

	i "github.com/luskaner/ageServer/server/internal"
)

// ApplyOfflineUpdates is a stub. It intentionally does not log the request
// body: it can be up to the global body cap (1 MiB) per request, which would
// amplify logs and allow log injection.
func ApplyOfflineUpdates(w http.ResponseWriter, r *http.Request) {
	i.JSON(&w, i.A{0, i.A{}, i.A{}})
}
