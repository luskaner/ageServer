package advertisement

import (
	"strconv"
	"testing"

	"github.com/luskaner/ageServer/common/game"
	i "github.com/luskaner/ageServer/server/internal"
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
