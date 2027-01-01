package Client

import (
	"io"
	"net/http"
	"time"

	"github.com/luskaner/ageServer/common/uuid"
	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/models"
	"github.com/luskaner/ageServer/server/internal/models/playfab"
	"github.com/luskaner/ageServer/server/internal/routes/playfab/Client/shared"
)

type entityResponse struct {
	Id         string
	Type       string
	TypeString string
}

type treatmentAssignmentResponse struct {
	Variants  []any
	Variables []any
}

type entityTokenResponse struct {
	EntityToken     string
	TokenExpiration string
	entityResponse  `json:"Entity"`
}

type settingsForUserResponse struct {
	NeedsAttribution bool
	GatherDeviceInfo bool
	GatherFocusInfo  bool
}

type loginWithSteamRequest struct {
	SteamTicket string
}

type loginWithSteamResponse struct {
	SessionTicket               string
	PlayFabId                   string
	NewlyCreated                bool
	settingsForUserResponse     `json:"SettingsForUser"`
	LastLoginTime               string
	entityTokenResponse         `json:"EntityToken"`
	treatmentAssignmentResponse `json:"TreatmentAssignment"`
}

func login[R any](w http.ResponseWriter, r *http.Request, reqToPlayfabID func(req R, game playfab.Game) *playfab.SessionKey) *loginWithSteamResponse {
	var req R
	err := i.Bind(r, &req)
	defer func(Body io.ReadCloser) {
		_ = Body.Close()
	}(r.Body)
	if err != nil {
		shared.RespondBadRequest(&w)
		return nil
	}
	now := time.Now().UTC()
	genericG := models.G(r)
	playfabGame, ok := genericG.(playfab.Game)
	if !ok {
		shared.RespondBadRequest(&w)
		return nil
	}
	id := reqToPlayfabID(req, playfabGame)
	if id == nil {
		// Issue #765: the closure owns the error response (invalid ticket,
		// unknown user). Answering again here would write a second body, and
		// treating an empty creation result as success produced a 200 with
		// empty ids.
		return nil
	}
	return &loginWithSteamResponse{
		SessionTicket:    *id,
		PlayFabId:        *id,
		NewlyCreated:     true,
		NeedsAttribution: false,
		GatherDeviceInfo: true,
		GatherFocusInfo:  true,
		LastLoginTime:    shared.FormatDate(time.Date(2025, 11, 12, 3, 34, 0, 0, time.UTC)),
		EntityToken:      *id,
		TokenExpiration:  shared.FormatDate(now.AddDate(0, 0, 1)),
		Id:               uuid.New().String(),
		Type:             "title_player_account",
		TypeString:       "title_player_account",
		Variants:         []any{},
		Variables:        []any{},
	}
}

func LoginWithSteam(w http.ResponseWriter, r *http.Request) {
	if response := login(w, r, func(req loginWithSteamRequest, game playfab.Game) *playfab.SessionKey {
		steamId, err := playfab.ParseSteamIDHex(req.SteamTicket)
		if err != nil {
			// Issue #765: the official invalid-ticket answer is HTTP 400 with
			// errorCode 1010, not the generic body-parse error.
			shared.RespondInvalidSteamTicket(&w)
			return nil
		}
		users := game.Users()
		plaintext := playfab.IsPlaintextSteamTicket(req.SteamTicket)
		if u, found := users.GetUserByPlatformUserId(false, steamId); found {
			// Remember the ticket shape for the next platform login and fix
			// the current session too: the game normally calls platformlogin
			// before it sends the Steam ticket here, so the session already
			// exists and must be corrected now. A plaintext ticket cannot
			// come from Valve, so that session is not official.
			u.SetSteamTicketPlaintext(plaintext)
			if sess, ok := game.Sessions().GetByUserId(u.GetId()); ok {
				sess.SetOfficial(u.GetXbox() || !plaintext)
			}
		}
		sessions := game.PlayfabSessions()
		key := sessions.CreateWithSteamUserId(users, steamId)
		if key == "" {
			// Issue #765: unknown user. The official response was not
			// captured; the generic bad request stands in until one exists.
			// What must not happen is a 200 with empty ids.
			shared.RespondBadRequest(&w)
			return nil
		}
		return &key
	}); response != nil {
		shared.RespondOK(&w, response)
	}
}
