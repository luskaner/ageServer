package challenge

import (
	"net/http"
	"strconv"

	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/models"
	"github.com/luskaner/ageServer/server/internal/routes/game/challenge/shared"
)

// GetChallengeProgressByProfileID answers with the progress of the requested
// profile instead of the progress of the caller. profile_id is the profile
// namespace (ProfileInfo.id, GetId), not the account namespace (accountInfo.id,
// GetProfileId). A missing profile_id (or an unknown profile) is answered with
// an empty list, as the client does not need it to render its own progress.
func GetChallengeProgressByProfileID(w http.ResponseWriter, r *http.Request) {
	rawProfileID := r.URL.Query().Get("profile_id")
	if rawProfileID == "" {
		rawProfileID = r.FormValue("profile_id")
	}
	profileID, err := strconv.ParseInt(rawProfileID, 10, 32)
	if err != nil {
		i.JSON(&w, i.A{0, i.A{}})
		return
	}
	game := models.G(r)
	user, ok := game.Users().GetUserById(int32(profileID))
	if !ok {
		i.JSON(&w, i.A{0, i.A{}})
		return
	}
	var clientLibVersion uint16
	if sess, hasSess := models.SessionOf(r); hasSess && sess != nil {
		clientLibVersion = sess.GetClientLibVersion()
	}
	i.JSON(&w, i.A{0, shared.GetChallengeProgressDataFor(user, game.Title(), clientLibVersion, models.SafeForRequest(r))})
}
