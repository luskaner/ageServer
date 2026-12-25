package achievement

import (
	"net/http"
	"strconv"
	"time"

	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/models"
)

func GrantAchievement(w http.ResponseWriter, r *http.Request) {
	if !i.ProgressionMasterEnabled() {
		// Legacy 2.1.0 behavior: DO NOT ALLOW THE CLIENT TO CLAIM ACHIEVEMENTS.
		i.JSON(&w,
			i.A{
				2,
				time.Now().UTC().Unix(),
			},
		)
		return
	}
	rawID := r.FormValue("achievementID")
	if rawID == "" {
		rawID = r.URL.Query().Get("achievementID")
	}
	achievementID, err := strconv.ParseInt(rawID, 10, 32)
	if err != nil {
		i.JSON(&w, i.A{2, time.Now().UTC().Unix()})
		return
	}
	game := models.G(r)
	sess := models.SessionOrPanic(r)
	user, ok := game.Users().GetUserById(sess.GetUserId())
	if !ok || user == nil {
		i.JSON(&w, i.A{2, time.Now().UTC().Unix()})
		return
	}
	row, granted := models.GrantAchievementForUser(game, user, int32(achievementID))
	if !granted {
		i.JSON(&w, i.A{2, time.Now().UTC().Unix()})
		return
	}
	i.JSON(&w, i.A{0, row.AchievedDate})
}
