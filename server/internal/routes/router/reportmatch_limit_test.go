package router

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/luskaner/ageServer/common/game"
	i "github.com/luskaner/ageServer/server/internal"
)

func reportMatchForm(matchID int64, players, results int) string {
	var body strings.Builder
	body.WriteString("match_id=")
	body.WriteString(strconv.FormatInt(matchID, 10))
	body.WriteString("&profile_ids=[")
	for idx := range players {
		if idx > 0 {
			body.WriteByte(',')
		}
		body.WriteString(strconv.Itoa(idx + 1))
	}
	body.WriteByte(']')
	if results > 0 {
		body.WriteString("&results=[")
		for idx := range results {
			if idx > 0 {
				body.WriteByte(',')
			}
			body.WriteString("1")
		}
		body.WriteByte(']')
	}
	return body.String()
}

func reportMatchResultCode(t *testing.T, rr *httptest.ResponseRecorder) float64 {
	t.Helper()
	if rr.Code != http.StatusOK {
		t.Fatalf("reportMatch got %d body=%q", rr.Code, rr.Body.String())
	}
	var response i.A
	if err := json.Unmarshal(rr.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response) != 16 {
		t.Fatalf("response has %d fields, want 16", len(response))
	}
	code, ok := response[0].(float64)
	if !ok {
		t.Fatalf("result code = %#v", response[0])
	}
	return code
}

// The Age titles support 8 players and Age of Mythology: Retold supports 12.
// AoE IV's 16-slot advertisement override is lobby display metadata, not a
// match size.
func TestReportMatchLimitsByGame(t *testing.T) {
	cases := []struct {
		name   string
		gameID string
		limit  int
	}{
		{name: "AgeOfEmpires", gameID: game.AoE2, limit: 8},
		{name: "AgeOfMythology", gameID: game.AoM, limit: 12},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := newTestGame(t, tc.gameID)
			sid := createSession(t, g)
			h := MaxBodySizeMiddleware(1<<20, NewLoggingMiddleware(gameHandler(tc.gameID)))

			acceptedID := int64(1920000000 + tc.limit)
			rr := doRequest(h, "POST", "/game/party/reportMatch", g, sid,
				reportMatchForm(acceptedID, tc.limit, tc.limit), nil)
			if code := reportMatchResultCode(t, rr); code != 0 {
				t.Fatalf("result code = %v, want 0 for %d players", code, tc.limit)
			}
			if !g.MatchHistory().HasMatch(acceptedID) {
				t.Fatalf("maximum-size report for match %d was not persisted", acceptedID)
			}

			rejectedID := acceptedID + 1
			rr = doRequest(h, "POST", "/game/party/reportMatch", g, sid,
				reportMatchForm(rejectedID, tc.limit+1, tc.limit+1), nil)
			if code := reportMatchResultCode(t, rr); code != 2 {
				t.Fatalf("result code = %v, want 2 for %d players", code, tc.limit+1)
			}
			if g.MatchHistory().HasMatch(rejectedID) {
				t.Fatalf("oversized report for match %d was persisted", rejectedID)
			}
		})
	}
}

func TestReportMatchRejectsOversizedResultsList(t *testing.T) {
	const (
		matchID = 1920000100
		limit   = 8
	)
	g := newTestGame(t, game.AoE2)
	sid := createSession(t, g)
	h := MaxBodySizeMiddleware(1<<20, NewLoggingMiddleware(gameHandler(game.AoE2)))

	rr := doRequest(h, "POST", "/game/party/reportMatch", g, sid,
		reportMatchForm(matchID, limit, limit+1), nil)
	if code := reportMatchResultCode(t, rr); code != 2 {
		t.Fatalf("result code = %v, want 2 for an oversized results list", code)
	}
	if g.MatchHistory().HasMatch(matchID) {
		t.Fatalf("report with an oversized results list for match %d was persisted", matchID)
	}
}

// The advisory PoC uses 165,659 profile ids and stays below the global 1 MiB
// body cap. The handler must reject it without touching the database.
func TestReportMatchRejectsAdvisoryPoCSizedList(t *testing.T) {
	const (
		matchID = 1920000200
		players = 165659
	)
	g := newTestGame(t, game.AoE2)
	sid := createSession(t, g)
	h := MaxBodySizeMiddleware(1<<20, NewLoggingMiddleware(gameHandler(game.AoE2)))

	body := reportMatchForm(matchID, players, 0)
	if len(body) >= 1<<20 {
		t.Fatalf("PoC body is %d bytes, want under the 1 MiB cap", len(body))
	}
	rr := doRequest(h, "POST", "/game/party/reportMatch", g, sid, body, nil)
	if code := reportMatchResultCode(t, rr); code != 2 {
		t.Fatalf("result code = %v, want 2 for a PoC-sized profile_ids", code)
	}
	if g.MatchHistory().HasMatch(matchID) {
		t.Fatalf("PoC-sized report for match %d was persisted", matchID)
	}
}
