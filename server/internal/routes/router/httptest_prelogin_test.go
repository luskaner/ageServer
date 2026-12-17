package router

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/luskaner/ageServer/common/game"
)

// The AoE4 capture (F:\aoeApi\logs\aoe4\_game_login_prelogin.log, 2026-12-01)
// shows the client asking for /game/login/prelogin before platformlogin,
// without a session, and the official service answering [0,[],[]]. The route is
// registered for every title, so each supported game is exercised here.
func TestPreloginAllGames(t *testing.T) {
	for _, gameId := range []string{game.AoE1, game.AoE2, game.AoE3, game.AoE4, game.AoM, game.DoW} {
		t.Run(gameId, func(t *testing.T) {
			g := newTestGame(t, gameId)
			h := gameHandler(gameId)
			body := "callNum=0&clientLibVersion=197&connect_id=&language=en&title=" + gameId
			// No session: the client sends this probe before logging in.
			rr := doRequest(h, http.MethodPost, "/game/login/prelogin", g, "", body, nil)
			if rr.Code != http.StatusOK {
				t.Fatalf("prelogin code = %d, want 200 (body=%q)", rr.Code, rr.Body.String())
			}
			if got := rr.Header().Get("Content-Type"); got != "application/json;charset=utf-8" {
				t.Fatalf("prelogin content-type = %q", got)
			}
			var response []any
			if err := json.Unmarshal(rr.Body.Bytes(), &response); err != nil {
				t.Fatalf("prelogin response is not JSON: %v body=%q", err, rr.Body.String())
			}
			if len(response) != 3 {
				t.Fatalf("prelogin has %d fields, want 3: %#v", len(response), response)
			}
			if result, _ := response[0].(float64); result != 0 {
				t.Fatalf("prelogin result = %#v, want 0", response[0])
			}
			for index, field := range response[1:] {
				if list, ok := field.([]any); !ok || len(list) != 0 {
					t.Fatalf("prelogin field %d = %#v, want an empty array", index+1, field)
				}
			}
		})
	}
}
