package shared

import (
	"testing"

	i "github.com/luskaner/ageServer/server/internal"
)

// TestCapChallengeProgressData checks the trim bound of the remote challenge
// lists of the AoE IV match start message (issue #719): lists within the bound
// pass through unchanged, longer lists keep their first records, and the
// result never shares its backing array with the input.
func TestCapChallengeProgressData(t *testing.T) {
	makeList := func(n int) i.A {
		list := make(i.A, n)
		for j := range list {
			list[j] = []any{j}
		}
		return list
	}

	// Within the bound: returned unchanged.
	at := makeList(MatchStartRemoteProgressCap)
	if got := CapChallengeProgressData(at, MatchStartRemoteProgressCap); len(got) != len(at) {
		t.Errorf("list at the cap kept %d records, want %d", len(got), len(at))
	}
	under := makeList(3)
	if got := CapChallengeProgressData(under, MatchStartRemoteProgressCap); len(got) != 3 {
		t.Errorf("short list kept %d records, want 3", len(got))
	}

	// Over the bound: trimmed to the first records, in order.
	over := makeList(MatchStartRemoteProgressCap + 50)
	got := CapChallengeProgressData(over, MatchStartRemoteProgressCap)
	if len(got) != MatchStartRemoteProgressCap {
		t.Fatalf("over-cap list kept %d records, want %d", len(got), MatchStartRemoteProgressCap)
	}
	for j, record := range got {
		if record.([]any)[0] != j {
			t.Fatalf("record %d = %v, want the %d-th record of the input", j, record, j)
		}
	}
	// The input is not modified and shares no backing array with the result.
	if len(over) != MatchStartRemoteProgressCap+50 {
		t.Errorf("input list changed length to %d", len(over))
	}
	got[0] = []any{-1}
	if over[0].([]any)[0] != 0 {
		t.Errorf("result shares its backing array with the input")
	}

	// A non-positive bound disables the trim.
	if got := CapChallengeProgressData(over, 0); len(got) != len(over) {
		t.Errorf("zero bound kept %d records, want %d", len(got), len(over))
	}
}
