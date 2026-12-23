package router

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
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

// A single-player report with result 3 (left/aborted match) must not push a
// result notification: the client compares the submitted 3 with the loss it
// derives from the empty winning-team list and reports a desync. Completed
// reports keep receiving it. The official capture 214605253, results=[3],
// does not emit the notification either.
func TestReportMatchNotificationSkipsIncompleteSinglePlayer(t *testing.T) {
	g := newTestGame(t, game.AoE4)
	h := gameHandler(game.AoE4)
	sid := createSession(t, g)
	sess, ok := g.Sessions().GetById(sid)
	if !ok {
		t.Fatal("session not found")
	}
	profileID := sess.GetUserId()

	report := func(matchID int64, result int) {
		t.Helper()
		form := fmt.Sprintf(
			"match_id=%d&profile_ids=[%d]&results=[%d]&teamIDs=[0]&race_ids=[1]&xpGained=[0]",
			matchID, profileID, result,
		)
		rr := doRequest(h, "POST", "/game/party/reportMatch", g, sid, form, nil)
		if code := reportMatchResultCode(t, rr); code != 0 {
			t.Fatalf("result code = %v, want 0", code)
		}
	}
	queuedActions := func() []string {
		t.Helper()
		sess.AddMessage(i.A{0, "TestSentinel", profileID, i.A{}})
		_, messages := sess.WaitForMessages(0)
		actions := make([]string, 0, len(messages))
		for _, message := range messages {
			if len(message) < 2 {
				t.Fatalf("queued message = %#v, want at least two fields", message)
			}
			action, _ := message[1].(string)
			actions = append(actions, action)
		}
		return actions
	}
	hasAction := func(actions []string, want string) bool {
		return slices.Contains(actions, want)
	}

	report(1920000300, 3)
	if actions := queuedActions(); hasAction(actions, "GameResultNotificationMessage") {
		t.Fatalf("incomplete single-player report queued actions %v, want no result notification", actions)
	}

	report(1920000301, 0)
	if actions := queuedActions(); !hasAction(actions, "GameResultNotificationMessage") {
		t.Fatalf("completed report queued actions %v, want a result notification", actions)
	}
}

// A late incomplete report (all results 3) that arrives after a final result
// was stored must keep the stored result and must not send another result
// notification. The official service answers it with code 0.
func TestReportMatchIgnoresLateIncompleteReportAfterFinalResult(t *testing.T) {
	const matchID = 1920000400
	g := newTestGame(t, game.AoE2)
	h := gameHandler(game.AoE2)
	host, hostSid := createUserAndSessionForGame(t, g, 76561198000000021, "host")
	guest, guestSid := createUserAndSessionForGame(t, g, 76561198000000022, "guest")

	report := func(sid string, results [2]int) {
		t.Helper()
		form := fmt.Sprintf(
			"match_id=%d&profile_ids=[%d,%d]&results=[%d,%d]&teamIDs=[0,1]&race_ids=[1,2]&xpGained=[0,0]",
			matchID, host.GetId(), guest.GetId(), results[0], results[1],
		)
		rr := doRequest(h, "POST", "/game/party/reportMatch", g, sid, form, nil)
		if code := reportMatchResultCode(t, rr); code != 0 {
			t.Fatalf("result code = %v, want 0", code)
		}
	}
	queuedActions := func(sid string) []string {
		t.Helper()
		sess, ok := g.Sessions().GetById(sid)
		if !ok {
			t.Fatal("session not found")
		}
		sess.AddMessage(i.A{0, "TestSentinel", 0, i.A{}})
		_, messages := sess.WaitForMessages(0)
		actions := make([]string, 0, len(messages))
		for _, message := range messages {
			action, _ := message[1].(string)
			actions = append(actions, action)
		}
		return actions
	}
	countNotifications := func(sid string, actions []string) int {
		count := 0
		for _, action := range actions {
			if action == "GameResultNotificationMessage" {
				count++
			}
		}
		return count
	}

	report(hostSid, [2]int{0, 1})
	for _, sid := range []string{hostSid, guestSid} {
		if n := countNotifications(sid, queuedActions(sid)); n != 1 {
			t.Fatalf("final report queued %d notifications for session %s, want 1", n, sid)
		}
	}

	report(guestSid, [2]int{3, 3})
	for _, sid := range []string{hostSid, guestSid} {
		if n := countNotifications(sid, queuedActions(sid)); n != 0 {
			t.Fatalf("late incomplete report queued %d notifications for session %s, want 0", n, sid)
		}
	}
	stored, ok := g.MatchHistory().GetMatchWithPlayers(matchID)
	if !ok {
		t.Fatal("stored match not found")
	}
	if len(stored.Results) != 2 || stored.Results[0] != 0 || stored.Results[1] != 1 {
		t.Fatalf("stored results = %v, want [0 1]", stored.Results)
	}
	if stored.WinnerTeam != 1 {
		t.Fatalf("stored winner team = %d, want 1", stored.WinnerTeam)
	}

	// A complete duplicate report keeps the existing behavior: it is accepted
	// and still sends the result notification.
	report(hostSid, [2]int{0, 1})
	for _, sid := range []string{hostSid, guestSid} {
		if n := countNotifications(sid, queuedActions(sid)); n != 1 {
			t.Fatalf("duplicate complete report queued %d notifications for session %s, want 1", n, sid)
		}
	}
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
