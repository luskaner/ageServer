package Client

import (
	"net/http"
	"strconv"

	"github.com/luskaner/ageServer/server/internal/models/playfab"
	"github.com/luskaner/ageServer/server/internal/routes/playfab/Client/shared"
)

// loginInfoResultPayload is the InfoResultPayload shape returned by
// LoginWithCustomID. Official AoE4 captures nest it under InfoResultPayload
// and contain exactly UserInventory, UserDataVersion, UserReadOnlyDataVersion
// and CharacterInventories - no UserReadOnlyData and no UserData
// (issue #765). This is intentionally separate from the GetPlayerCombinedInfo
// payload, which has a different field set.
type loginInfoResultPayload struct {
	UserInventory           []any
	UserDataVersion         uint32
	UserReadOnlyDataVersion uint32
	CharacterInventories    []any
}

type loginWithCustomIDResponse struct {
	loginWithSteamResponse
	InfoResultPayload loginInfoResultPayload `json:"InfoResultPayload"`
}

type loginWithCustomIDRequest struct {
	CustomId string
}

func LoginWithCustomID(w http.ResponseWriter, r *http.Request) {
	if response := login(w, r, func(req loginWithCustomIDRequest, game playfab.Game) *playfab.SessionKey {
		userId, err := strconv.ParseInt(req.CustomId, 10, 32)
		if err != nil {
			shared.RespondBadRequest(&w)
			return nil
		}
		sessions := game.PlayfabSessions()
		key := sessions.CreateWithUserId(game.Users(), int32(userId))
		if key == "" {
			// Issue #765: unknown user. No official capture yet; answer the
			// generic bad request instead of a 200 with empty ids.
			shared.RespondBadRequest(&w)
			return nil
		}
		return &key
	}); response != nil {
		shared.RespondOK(&w, loginWithCustomIDResponse{
			loginWithSteamResponse: *response,
			InfoResultPayload: loginInfoResultPayload{
				UserInventory:           []any{},
				UserDataVersion:         0,
				UserReadOnlyDataVersion: 0,
				CharacterInventories:    []any{},
			},
		})
	}
}
