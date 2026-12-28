package advertisement

import (
	"strconv"
	"testing"

	"github.com/luskaner/ageServer/common/game"
	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/models"
	challengeShared "github.com/luskaner/ageServer/server/internal/routes/game/challenge/shared"
)

// TestMatchStartProgress checks the issue #719 trim of the challenge progress
// element of the AoE IV match start message: with three or more AoE IV peers
// each recipient keeps their own list complete and gets the remote lists
// trimmed to the cap; any other title or player count keeps every list as
// passed.
func TestMatchStartProgress(t *testing.T) {
	makeProgress := func(players, records int) []i.A {
		progress := make([]i.A, players)
		for p := range players {
			list := make(i.A, records)
			for r := range list {
				list[r] = []any{r}
			}
			progress[p] = i.A{strconv.Itoa(p + 1), list}
		}
		return progress
	}
	listLen := func(t *testing.T, entry i.A) int {
		t.Helper()
		list, ok := entry[1].(i.A)
		if !ok {
			t.Fatalf("entry %v has no list", entry)
		}
		return len(list)
	}

	const records = 1063 // what the unlock-all grant leaves on an AoE IV profile

	// Two players: the message goes out exactly as passed, like before.
	two := makeProgress(2, records)
	if got := matchStartProgress(game.AoE4, 0, two); len(got) != 2 || listLen(t, got[0]) != records || listLen(t, got[1]) != records {
		t.Errorf("2-player AoE4 progress was trimmed: %v", got)
	}

	// Three AoE IV players: every recipient keeps their own full list and gets
	// the remote lists trimmed to the cap.
	three := makeProgress(3, records)
	for recipient := range 3 {
		got := matchStartProgress(game.AoE4, recipient, three)
		if len(got) != 3 {
			t.Fatalf("recipient %d got %d entries, want 3", recipient, len(got))
		}
		for j := range got {
			want := challengeShared.MatchStartRemoteProgressCap
			if j == recipient {
				want = records
			}
			if listLen(t, got[j]) != want {
				t.Errorf("recipient %d entry %d has %d records, want %d", recipient, j, listLen(t, got[j]), want)
			}
			if got[j][0] != three[j][0] {
				t.Errorf("recipient %d entry %d lost its user ID: %v", recipient, j, got[j][0])
			}
		}
	}
	// The passed lists are not modified by building a recipient's message.
	for j := range three {
		if listLen(t, three[j]) != records {
			t.Errorf("stored list %d was modified: %d records", j, listLen(t, three[j]))
		}
	}

	// Other titles keep every list as passed, even with many players.
	eight := makeProgress(8, records)
	if got := matchStartProgress(game.AoE2, 0, eight); len(got) != 8 || listLen(t, got[7]) != records {
		t.Errorf("AoE2 progress was trimmed: %v", got)
	}

	// Lists already within the cap pass through untouched.
	small := makeProgress(3, 10)
	if got := matchStartProgress(game.AoE4, 1, small); listLen(t, got[0]) != 10 || listLen(t, got[2]) != 10 {
		t.Errorf("short lists were trimmed: %v", got)
	}
}

type stubMatchStartUser struct {
	models.User
	progress *models.PersistentJsonData[*[]models.ChallengeProgress]
}

func (u stubMatchStartUser) GetChallengeProgress() *models.PersistentJsonData[*[]models.ChallengeProgress] {
	return u.progress
}

func (u stubMatchStartUser) GetOfficialData() *models.PersistentJsonData[*models.OfficialData] {
	return nil
}

type memMatchStartStore struct{}

func (memMatchStartStore) Load() (map[string]models.StoredValue, error) {
	return map[string]models.StoredValue{}, nil
}
func (memMatchStartStore) Put(string, models.StoredValue) error { return nil }

type stubMatchStartProgressUpgrader struct {
	models.InitialUpgradableDefaultData[*[]models.ChallengeProgress]
	entries []models.ChallengeProgress
}

func (u stubMatchStartProgressUpgrader) Default() *[]models.ChallengeProgress {
	cp := make([]models.ChallengeProgress, len(u.entries))
	copy(cp, u.entries)
	return &cp
}

func newMatchStartTestUser(t *testing.T, count int) models.User {
	t.Helper()
	entries := make([]models.ChallengeProgress, count)
	for idx := range count {
		entries[idx] = models.ChallengeProgress{
			"progressID": int64(idx + 1),
			models.ChallengeProgressFieldDefinitionID:      int64(100 + idx),
			models.ChallengeProgressFieldCompletionCount:   int64(1),
			models.ChallengeProgressFieldProgress:          int64(0),
			models.ChallengeProgressFieldExpiryTime:        nil,
			models.ChallengeProgressFieldLastCompletedTime: int64(1700000100),
			models.ChallengeProgressFieldAssignedTime:      int64(1700000000),
		}
	}
	store, err := models.NewPersistentStringMap(memMatchStartStore{})
	if err != nil {
		t.Fatalf("NewPersistentStringMap: %v", err)
	}
	data, err := models.NewPersistentJsonData[*[]models.ChallengeProgress](store, "challengeProgress", &stubMatchStartProgressUpgrader{entries: entries})
	if err != nil {
		t.Fatalf("NewPersistentJsonData: %v", err)
	}
	return stubMatchStartUser{progress: data}
}

func TestMatchStartProgressForRecipientMixedLibraryLobby(t *testing.T) {
	owner := newMatchStartTestUser(t, 2)
	peer := newMatchStartTestUser(t, 2)
	userIDs := []string{"10", "20"}
	users := []models.User{owner, peer}

	// Recipient 0 is AoE3 lib162: every peer's progress must be 6-field rows.
	forLib162 := matchStartProgressForRecipient(game.AoE3, 0, 162, false, userIDs, users)
	// Recipient 1 is AoE3 lib194: the same progress owner must be 7-field rows.
	forLib194 := matchStartProgressForRecipient(game.AoE3, 1, 194, false, userIDs, users)

	assertRowWidth := func(t *testing.T, payload []i.A, wantWidth int) {
		t.Helper()
		if len(payload) != 2 {
			t.Fatalf("got %d peer entries, want 2", len(payload))
		}
		for peerIdx, entry := range payload {
			rows, ok := entry[1].(i.A)
			if !ok || len(rows) != 2 {
				t.Fatalf("peer %d rows = %#v, want 2 rows", peerIdx, entry[1])
			}
			for rowIdx, raw := range rows {
				fields, ok := raw.([]any)
				if !ok || len(fields) != wantWidth {
					t.Fatalf("peer %d row %d has %d fields, want %d: %#v", peerIdx, rowIdx, len(fields), wantWidth, raw)
				}
			}
		}
	}

	assertRowWidth(t, forLib162, 6)
	assertRowWidth(t, forLib194, 7)

	// A safe AoE3 lib162 recipient gets pending 6-field rows.
	safeLib162 := matchStartProgressForRecipient(game.AoE3, 0, 162, true, userIDs, users)
	safeRow := safeLib162[0][1].(i.A)[0].([]any)
	if len(safeRow) != 6 || safeRow[2] != int64(0) || safeRow[3] != int64(0) || safeRow[5] != nil {
		t.Fatalf("safe AoE3 lib162 row = %#v, want pending 6-field row", safeRow)
	}

	// AoE4 3-player lobby still trims remote lists to MatchStartRemoteProgressCap (#719)
	// and preserves 7-field rows.
	u1 := newMatchStartTestUser(t, challengeShared.MatchStartRemoteProgressCap+10)
	u2 := newMatchStartTestUser(t, challengeShared.MatchStartRemoteProgressCap+10)
	u3 := newMatchStartTestUser(t, challengeShared.MatchStartRemoteProgressCap+10)
	aoe4 := matchStartProgressForRecipient(game.AoE4, 0, 197, false, []string{"1", "2", "3"}, []models.User{u1, u2, u3})
	ownRows := aoe4[0][1].(i.A)
	remoteRows := aoe4[1][1].(i.A)
	if len(ownRows) != challengeShared.MatchStartRemoteProgressCap+10 {
		t.Fatalf("own AoE4 list trimmed: got %d", len(ownRows))
	}
	if len(remoteRows) != challengeShared.MatchStartRemoteProgressCap {
		t.Fatalf("remote AoE4 list not trimmed: got %d, want %d", len(remoteRows), challengeShared.MatchStartRemoteProgressCap)
	}
	if fields := remoteRows[0].([]any); len(fields) != 7 {
		t.Fatalf("AoE4 remote row width = %d, want 7", len(fields))
	}
}
