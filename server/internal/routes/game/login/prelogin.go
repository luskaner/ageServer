package login

import (
	"net/http"

	i "github.com/luskaner/ageServer/server/internal"
)

// Prelogin answers the check the client sends before platformlogin. The
// official service replied [0,[],[]] to every probe captured so far
// (F:\aoeApi\logs\aoe4\_game_login_prelogin.log, 2026-12-01) and the client
// only needs that acknowledgement: the LAN server has no pre-login data to
// advertise, so all supported titles receive the same empty lists.
func Prelogin(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, max-age=0")
	i.RawJSON(&w, []byte("[0,[],[]]"))
}
