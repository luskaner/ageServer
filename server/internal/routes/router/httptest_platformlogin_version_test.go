package router

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/luskaner/ageServer/common/game"
	i "github.com/luskaner/ageServer/server/internal"
)

// The AoE4 capture of 2026-12-01 (F:\aoeApi\logs\aoe4\_game_login_platformlogin.log)
// shows clientLibVersion 197 receiving four top-level fields after relayServers:
// null, [], 0 and a title localization string. Older clients (190 to 195) end at
// relayServers, so the extra fields must stay behind the version gate.
func TestPlatformLoginVersionedLayout(t *testing.T) {
	cases := []struct {
		name             string
		gameId           string
		clientLibVersion uint16
		wantFields       int
	}{
		{"aoe4_190", game.AoE4, 190, 14},
		{"aoe4_193", game.AoE4, 193, 14},
		{"aoe4_195", game.AoE4, 195, 14},
		{"aoe4_197", game.AoE4, 197, 18},
		{"aoe1_151", game.AoE1, 151, 15},
		{"aoe2_194", game.AoE2, 194, 14},
		{"aoe3_194", game.AoE3, 194, 14},
		{"aom_193", game.AoM, 193, 14},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := newTestGame(t, tc.gameId)
			h := gameHandler(tc.gameId)
			body := fmt.Sprintf(
				"accountType=STEAM&platformUserID=76561198000000001&alias=test&title=%s"+
					"&macAddress=00:11:22:33:44:55&clientLibVersion=%d",
				tc.gameId,
				tc.clientLibVersion,
			)
			rr := doRequest(h, http.MethodPost, "/game/login/platformlogin", g, "", body, nil)
			if rr.Code != http.StatusOK {
				t.Fatalf("platformlogin code = %d, want 200 (body=%q)", rr.Code, rr.Body.String())
			}
			var response i.A
			if err := json.Unmarshal(rr.Body.Bytes(), &response); err != nil {
				t.Fatalf("platformlogin response is not JSON: %v body=%q", err, rr.Body.String())
			}
			if len(response) != tc.wantFields {
				t.Fatalf("platformlogin has %d fields, want %d: %#v", len(response), tc.wantFields, response)
			}
			if tc.clientLibVersion < i.V197 {
				return
			}
			if response[14] != nil {
				t.Fatalf("platformlogin field 14 = %#v, want null", response[14])
			}
			if list, ok := response[15].([]any); !ok || len(list) != 0 {
				t.Fatalf("platformlogin field 15 = %#v, want an empty array", response[15])
			}
			if flag, _ := response[16].(float64); flag != 0 {
				t.Fatalf("platformlogin field 16 = %#v, want 0", response[16])
			}
			if response[17] != "Result title loc string" {
				t.Fatalf("platformlogin field 17 = %#v, want the title loc string", response[17])
			}
		})
	}
}
