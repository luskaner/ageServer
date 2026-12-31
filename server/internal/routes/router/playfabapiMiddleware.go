package router

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/server/internal/models"
	"github.com/luskaner/ageServer/server/internal/models/playfab"
	"github.com/luskaner/ageServer/server/internal/routes/playfab/Client/shared"
)

var playAnonymousPaths = map[string]bool{
	"/Client/LoginWithSteam":                 true,
	"/Client/LoginWithCustomID":              true,
	"/MultiplayerServer/ListPartyQosServers": true,
	"/Event/WriteTelemetryEvents":            true,
}

func PlayfabMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !playAnonymousPaths[r.URL.Path] && !strings.HasPrefix(r.URL.Path, playfab.StaticSuffix) {
			genericG := models.G(r)
			g, ok := genericG.(playfab.Game)
			if !ok {
				shared.RespondError(
					&w,
					401,
					"Unauthorized",
					401,
					"Invalid auth header",
					"",
				)
				return
			}
			var authHeader string
			if g.Title() == game.AoE4 {
				authHeader = "X-Sessionticket"
			} else {
				authHeader = "X-Entitytoken"
			}
			var sess *playfab.SessionData
			token := r.Header.Get(authHeader)
			if token != "" {
				var exists bool
				sessions := g.PlayfabSessions()
				if sess, exists = sessions.GetById(token); exists {
					// Issue #765: the session store is keyed by playfabId
					// (the same value the client sends in the auth header),
					// not by sess.Token() (a separate UUID). ResetExpiry must
					// use the storage key or the renewal silently misses.
					sessions.ResetExpiry(sess.PlayfabId())
					ctx := context.WithValue(r.Context(), "session", sess)
					next.ServeHTTP(w, r.WithContext(ctx))
					return
				}
			}
			if g.Title() == game.AoM {
				shared.RespondError(
					&w,
					401,
					"Unauthorized",
					1335,
					"EntityTokenInvalid",
					"EntityTokenInvalid",
				)
				return
			}
			shared.RespondError(
				&w,
				401,
				"Unauthorized",
				401,
				fmt.Sprintf("Invalid %s header", authHeader),
				"",
			)
			return
		}
		next.ServeHTTP(w, r)
	})
}
