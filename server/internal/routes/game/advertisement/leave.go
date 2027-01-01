package advertisement

import (
	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/models"
	"github.com/luskaner/ageServer/server/internal/routes/game/advertisement/shared"

	"net/http"
)

func Leave(w http.ResponseWriter, r *http.Request) {
	var q shared.AdvertisementId
	if err := i.Bind(r, &q); err != nil {
		i.JSON(&w, i.A{2})
		return
	}
	game := models.G(r)
	advertisements := game.Advertisements()
	sess := models.SessionOrPanic(r)
	// GHSA-gvf5-63fm-9mhw: check the advertisement exists before taking the
	// per-ID write lock, so client-supplied IDs of nonexistent lobbies never
	// create lock entries.
	if _, ok := advertisements.GetAdvertisement(q.AdvertisementId); !ok {
		i.JSON(&w, i.A{2})
		return
	}
	var success bool
	advertisements.WithWriteLock(q.AdvertisementId, func() {
		adv, ok := advertisements.GetAdvertisement(q.AdvertisementId)
		if !ok {
			return
		}
		success = advertisements.UnsafeRemovePeer(adv.GetId(), sess.GetUserId())
	})
	game.Matchmaking().RemoveUser(sess.GetUserId())
	if success {
		i.JSON(&w, i.A{0})
	} else {
		i.JSON(&w, i.A{2})
	}
}
