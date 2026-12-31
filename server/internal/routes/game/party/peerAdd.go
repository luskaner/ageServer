package party

import (
	"net/http"

	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/models"
	"github.com/luskaner/ageServer/server/internal/routes/game/party/shared"
)

func PeerAdd(w http.ResponseWriter, r *http.Request) {
	// statGroup_ids is now bound by ParseParameters (issue #759). All 142
	// evaluable captured peerAdd requests match the canonical ProfileInfo stat
	// group with zero mismatches, so the canonical u.GetStatGroupID() remains
	// the value used for the peer. Switching to the received value is deferred
	// until a mismatch is observed.
	parseError, advId, length, profileIds, raceIds, teamIds, _ := shared.ParseParameters(r)
	if parseError {
		i.JSON(&w, i.A{2})
		return
	}
	sess := models.SessionOrPanic(r)
	currentUserId := sess.GetUserId()
	game := models.G(r)
	gameUsers := game.Users()
	advertisements := game.Advertisements()
	ok := false
	advertisements.WithWriteLock(advId, func() {
		adv, exists := advertisements.GetAdvertisement(advId)
		if !exists {
			return
		}
		// Only the host can add peers
		if hostId := adv.UnsafeGetHostId(); hostId != currentUserId {
			return
		}
		users := make([]models.User, length)
		for j := range length {
			u, found := gameUsers.GetUserById(profileIds[j])
			if !found {
				return
			}
			users[j] = u
		}
		advIp := adv.GetIp()
		var addedUserIds []int32
		for j, u := range users {
			// Skip pre-existing peers: they must NOT be included in
			// addedUserIds so the rollback below never evicts them.
			if _, alreadyPeer := adv.GetPeers().Load(u.GetId()); alreadyPeer {
				continue
			}
			if peer := advertisements.UnsafeNewPeer(advId, advIp, u.GetId(), u.GetStatGroupID(), -1, raceIds[j], teamIds[j]); peer == nil {
				for _, userId := range addedUserIds {
					advertisements.UnsafeRemovePeer(advId, userId)
				}
				return
			}
			addedUserIds = append(addedUserIds, u.GetId())
		}
		ok = true
	})
	if ok {
		i.JSON(&w, i.A{0})
	} else {
		i.JSON(&w, i.A{2})
	}
}
