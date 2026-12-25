package Client

import (
	"net/http"
	"slices"

	"github.com/luskaner/ageServer/common/game"
	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/models"
	"github.com/luskaner/ageServer/server/internal/models/athens"
	"github.com/luskaner/ageServer/server/internal/models/athens/user"
	"github.com/luskaner/ageServer/server/internal/models/playfab"
	"github.com/luskaner/ageServer/server/internal/models/playfab/data"
	"github.com/luskaner/ageServer/server/internal/routes/playfab/Client/shared"
)

type infoRequestParameters struct {
	GetCharacterInventories bool
	GetCharacterList        bool
	GetPlayerProfile        bool
	GetPlayerStatistics     bool
	GetTitleData            bool
	GetUserAccountInfo      bool
	GetUserData             bool
	GetUserInventory        bool
	GetUserReadOnlyData     bool
	GetUserVirtualCurrency  bool
	PlayerStatisticNames    []string
	TitleDataKeys           []string
	UserDataKeys            []string
	UserReadOnlyDataKeys    []string
}

type getPlayerCombinedInfoRequest struct {
	PlayFabId             string
	InfoRequestParameters infoRequestParameters
}

type infoResultPayload struct {
	UserInventory           []any
	UserData                map[string]any `json:",omitempty"`
	UserDataVersion         uint32
	UserReadOnlyData        map[string]any
	UserReadOnlyDataVersion uint32
	CharacterInventories    []any
}

type getPlayerCombinedInfoResponse struct {
	PlayFabId         string
	infoResultPayload `json:"InfoResultPayload"`
}

func GetPlayerCombinedInfo(w http.ResponseWriter, r *http.Request) {
	var req getPlayerCombinedInfoRequest
	if err := i.Bind(r, &req); err != nil {
		shared.RespondBadRequest(&w)
		return
	}

	sess := playfab.SessionOrPanic(r)
	params := req.InfoRequestParameters
	payload := infoResultPayload{
		UserInventory:        []any{},
		UserReadOnlyData:     map[string]any{},
		CharacterInventories: []any{},
	}

	genericGame := models.G(r)
	if params.GetUserData {
		payload.UserData = map[string]any{}
		if pfGame, ok := genericGame.(playfab.Game); ok && pfGame.Title() == game.AoE4 {
			payload.UserDataVersion = 1
			if len(params.UserDataKeys) == 0 || slices.Contains(params.UserDataKeys, "RLinkProfileID") {
				payload.UserData["RLinkProfileID"] = data.NewBaseValue("Public", sess.User().GetId()).ToValue()
			}
		}
	}

	// No captured GetPlayerCombinedInfo request asks for the inventory; this
	// projects the game-wide item catalogue, not a captured per-user inventory.
	if params.GetUserInventory {
		if athensGame, ok := genericGame.(*athens.Game); ok {
			payload.UserInventory = make([]any, len(athensGame.InventoryItems))
			for idx, item := range athensGame.InventoryItems {
				payload.UserInventory[idx] = item
			}
		}
	}

	if params.GetUserReadOnlyData {
		if athensUser, ok := sess.User().(*user.User); ok {
			_ = athensUser.PlayfabData.WithReadOnly(func(d *user.Data) error {
				payload.UserReadOnlyDataVersion = d.DataVersion
				if len(params.UserReadOnlyDataKeys) > 0 {
					for _, key := range params.UserReadOnlyDataKeys {
						if val := getValue(key, d); val != nil {
							payload.UserReadOnlyData[key] = val
						}
					}
					return nil
				}
				for _, key := range []string{"PunchCardProgress", "CurrentGauntletProgress", "CurrentGauntletLabyrinth"} {
					if val := getValue(key, d); val != nil {
						payload.UserReadOnlyData[key] = val
					}
				}
				for key := range d.StoryMissions {
					if val := getValue(key, d); val != nil {
						payload.UserReadOnlyData[key] = val
					}
				}
				return nil
			})
		}
	}

	shared.RespondOK(
		&w,
		getPlayerCombinedInfoResponse{
			PlayFabId:         sess.PlayfabId(),
			infoResultPayload: payload,
		},
	)
}
