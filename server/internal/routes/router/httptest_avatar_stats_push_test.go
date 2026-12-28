package router

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/luskaner/ageServer/common/game"
	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/models"
)

func avatarStatsPushFrames(sess models.Session) []i.A {
	_, messages := sess.WaitForMessages(0)
	frames := make([]i.A, 0)
	for _, message := range messages {
		if len(message) < 4 {
			continue
		}
		if action, _ := message[1].(string); action == "AvatarStatsUpdatedMessage" {
			frames = append(frames, message)
		}
	}
	return frames
}

func decodeAvatarStatsPushRow(t *testing.T, frame i.A, wantRecipient int32, wantMetadata string) i.A {
	t.Helper()
	if len(frame) != 4 {
		t.Fatalf("frame = %#v, want four fields", frame)
	}
	if action, _ := frame[1].(string); action != "AvatarStatsUpdatedMessage" {
		t.Fatalf("frame action = %#v, want AvatarStatsUpdatedMessage", frame[1])
	}
	recipient, ok := frame[2].(int32)
	if !ok || recipient != wantRecipient {
		t.Fatalf("frame recipient = %#v, want profile %d", frame[2], wantRecipient)
	}
	payload, ok := frame[3].(i.A)
	if !ok || len(payload) != 1 {
		t.Fatalf("payload = %#v, want one array", frame[3])
	}
	rows, ok := payload[0].(i.A)
	if !ok || len(rows) != 1 {
		t.Fatalf("rows = %#v, want one row per frame", payload[0])
	}
	row, ok := rows[0].(i.A)
	if !ok || len(row) != 5 {
		t.Fatalf("row = %#v, want five fields", rows[0])
	}
	if profileID, ok := row[1].(int32); !ok || profileID != wantRecipient {
		t.Fatalf("row profile = %#v, want %d", row[1], wantRecipient)
	}
	encodedMetadata, err := json.Marshal(row[3])
	if err != nil {
		t.Fatalf("marshal row metadata %#v: %v", row[3], err)
	}
	var metadata string
	if err := json.Unmarshal(encodedMetadata, &metadata); err != nil {
		t.Fatalf("row metadata = %s, want JSON string %q", encodedMetadata, wantMetadata)
	}
	if metadata != wantMetadata {
		t.Fatalf("row metadata = %q, want %q", metadata, wantMetadata)
	}
	if _, ok := row[4].(int64); !ok {
		t.Fatalf("row timestamp = %#v, want integer", row[4])
	}
	return row
}

func TestSetAvatarStatValuesEmitsOnePushPerChangedStat(t *testing.T) {
	cases := []struct {
		name        string
		gameID      string
		updateTypes string
	}{
		{"AoE2 updateTypes 2", game.AoE2, "[2,2]"},
		{"AoE4 updateTypes 0", game.AoE4, "[0,0]"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := newTestGame(t, tc.gameID)
			sid := createSession(t, g)
			sess, found := g.Sessions().GetById(sid)
			if !found {
				t.Fatal("session is missing")
			}
			user, found := g.Users().GetUserById(sess.GetUserId())
			if !found {
				t.Fatal("session user is missing")
			}
			if user.GetAvatarStats() == nil {
				t.Skip("this game has no avatar stats store")
			}
			assertDistinctUserNamespaces(t, user)

			form := url.Values{}
			form.Set("avatarStat_ids", "[9101,9102]")
			form.Set("values", "[10,20]")
			form.Set("updateTypes", tc.updateTypes)
			rr := doRequest(gameHandler(tc.gameID), http.MethodPost,
				"/game/leaderboard/setAvatarStatValues", g, sid, form.Encode(), nil)
			if rr.Code != http.StatusOK {
				t.Fatalf("status %d: %s", rr.Code, rr.Body.String())
			}
			answer := decodeJSONResponse(t, rr.Body.Bytes())
			if len(answer) != 1 || answer[0] != float64(0) {
				t.Fatalf("answer = %s, want [0]", rr.Body.String())
			}

			frames := avatarStatsPushFrames(sess)
			if len(frames) != 2 {
				t.Fatalf("got %d AvatarStatsUpdatedMessage frames, want one per changed stat", len(frames))
			}
			got := make(map[int32]int64, 2)
			for _, frame := range frames {
				row := decodeAvatarStatsPushRow(t, frame, user.GetId(), "")
				statID, ok := row[0].(int32)
				if !ok {
					t.Fatalf("row stat id = %#v, want integer", row[0])
				}
				if _, duplicate := got[statID]; duplicate {
					t.Fatalf("duplicate push for stat %d", statID)
				}
				value, ok := row[2].(int64)
				if !ok {
					t.Fatalf("row value = %#v, want integer", row[2])
				}
				got[statID] = value
			}
			if len(got) != 2 || got[9101] != 10 || got[9102] != 20 {
				t.Fatalf("pushed values = %v, want 9101=10 and 9102=20", got)
			}
			if value := avatarStatValue(t, user, 9101); value != 10 {
				t.Fatalf("stored stat 9101 = %d, want 10", value)
			}
			if value := avatarStatValue(t, user, 9102); value != 20 {
				t.Fatalf("stored stat 9102 = %d, want 20", value)
			}
		})
	}
}

func TestSetAvatarStatValuesPreservesNonemptyMetadata(t *testing.T) {
	g := newTestGame(t, game.AoE2)
	sid := createSession(t, g)
	sess, found := g.Sessions().GetById(sid)
	if !found {
		t.Fatal("session is missing")
	}
	user, found := g.Users().GetUserById(sess.GetUserId())
	if !found {
		t.Fatal("session user is missing")
	}
	if user.GetAvatarStats() == nil {
		t.Skip("this game has no avatar stats store")
	}
	const statID int32 = 9105
	if err := user.GetAvatarStats().WithReadWrite(func(stats *models.AvatarStats) error {
		stats.SetStat(models.AvatarStat{
			StatID:      statID,
			Value:       1,
			Metadata:    json.RawMessage(`"kept"`),
			LastUpdated: time.Unix(1_700_000_000, 0).UTC(),
		})
		return nil
	}); err != nil {
		t.Fatalf("seed avatar stats: %v", err)
	}

	form := url.Values{}
	form.Set("avatarStat_ids", "[9105]")
	form.Set("values", "[7]")
	form.Set("updateTypes", "[2]")
	rr := doRequest(gameHandler(game.AoE2), http.MethodPost,
		"/game/leaderboard/setAvatarStatValues", g, sid, form.Encode(), nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rr.Code, rr.Body.String())
	}
	answer := decodeJSONResponse(t, rr.Body.Bytes())
	if len(answer) != 1 || answer[0] != float64(0) {
		t.Fatalf("answer = %s, want [0]", rr.Body.String())
	}
	frames := avatarStatsPushFrames(sess)
	if len(frames) != 1 {
		t.Fatalf("got %d AvatarStatsUpdatedMessage frames, want 1", len(frames))
	}
	row := decodeAvatarStatsPushRow(t, frames[0], user.GetId(), "kept")
	if got := row[0].(int32); got != statID {
		t.Fatalf("pushed stat id = %d, want %d", got, statID)
	}
	if got := row[2].(int64); got != 7 {
		t.Fatalf("pushed value = %d, want 7", got)
	}
	if err := user.GetAvatarStats().WithReadOnly(func(stats *models.AvatarStats) error {
		stat, ok := stats.GetStat(statID)
		if !ok {
			t.Fatalf("stored stat %d is missing", statID)
		}
		if stat.Value != 7 {
			t.Fatalf("stored value = %d, want 7", stat.Value)
		}
		if string(stat.Metadata) != `"kept"` {
			t.Fatalf("stored metadata = %s, want preserved metadata", stat.Metadata)
		}
		return nil
	}); err != nil {
		t.Fatalf("read avatar stats: %v", err)
	}
}
