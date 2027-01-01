package communityEvent

import (
	"testing"
	"time"

	"github.com/luskaner/ageServer/server/internal/models/athens/routes/game/communityEvent"
)

// TestAoMCommunityEvents_TypedEventsMatchTheEncoding checks that the typed event
// list the public API consumes stays in step with the positional encoding the game
// client consumes. They are built from the same generators, so a new event kind
// must reach both.
func TestAoMCommunityEvents_TypedEventsMatchTheEncoding(t *testing.T) {
	communityEvent.Initialize()
	typed := communityEvent.Events()
	if len(typed) == 0 {
		t.Fatal("Events() returned nothing")
	}
	encoded := communityEvent.CommunityEventsEncoded()
	blocks := len(encoded)
	if blocks < 6 {
		t.Fatalf("CommunityEventsEncoded has %d blocks, want at least 6", blocks)
	}
	rawEvents, ok := encoded[1].([]any)
	if !ok {
		t.Fatalf("block 1 is %T, want an array", encoded[1])
	}
	if len(rawEvents) != len(typed) {
		t.Fatalf("encoded %d events, typed %d", len(rawEvents), len(typed))
	}

	// Every event must carry an eventtype: the public API would otherwise report
	// 0, which is not a value the official AoM catalogue uses. AoM uses 2, 3 and 5.
	allowed := map[int]bool{2: true, 3: true, 5: true}
	for _, event := range typed {
		if event.EventType == 0 {
			t.Errorf("event %q has no eventtype", event.Name)
			continue
		}
		if !allowed[event.EventType] {
			t.Errorf("event %q has eventtype %d, outside the AoM catalogue {2,3,5}",
				event.Name, event.EventType)
		}
		if event.Name == "" {
			t.Error("event has no name")
		}
		if event.Start.IsZero() || event.End.IsZero() {
			t.Errorf("event %q has an empty window", event.Name)
		}
		if !event.End.After(event.Start) {
			t.Errorf("event %q ends at %v, not after its start %v", event.Name, event.End, event.Start)
		}
		if event.ExpiryTime.Before(event.End) {
			t.Errorf("event %q expires at %v, before its end %v", event.Name, event.ExpiryTime, event.End)
		}
	}

	// The leaderboard and map blocks the public API forwards must exist whenever
	// the events declare leaderboards.
	leaderboards, _ := encoded[4].([]any)
	maps, _ := encoded[5].([]any)
	if len(leaderboards) == 0 {
		t.Error("no encoded leaderboards for the AoM events")
	}
	if len(maps) == 0 {
		t.Error("no encoded leaderboard maps for the AoM events")
	}

	// The encoding and the typed list agree on the window of each event, which is
	// what proves they come from the same source.
	for index, raw := range rawEvents {
		entry, ok := raw.([]any)
		if !ok || len(entry) < 6 {
			t.Fatalf("encoded event %d has an unexpected shape: %v", index, raw)
		}
		if id, _ := entry[4].(uint64); id != typed[index].Id {
			t.Errorf("event %d id mismatch: encoded %v, typed %d", index, entry[4], typed[index].Id)
		}
		if start, _ := entry[1].(int64); start != typed[index].Start.Unix() {
			t.Errorf("event %d start mismatch: encoded %v, typed %d", index, entry[1], typed[index].Start.Unix())
		}
		// Slot 5 is the wire event type, not the event state.
		if eventType, ok := entry[5].(int); !ok || eventType != typed[index].EventType {
			t.Errorf("event %d slot 5 = %v, want the eventtype %d", index, entry[5], typed[index].EventType)
		}
	}
}

// TestAoMCommunityEvents_EncodeWritesTheEventTypeInSlot5 reproduces the defect of
// issue #744: a monthly event typed EventType=3 with EventState=2 was encoded
// with slot 5 equal to 2.
func TestAoMCommunityEvents_EncodeWritesTheEventTypeInSlot5(t *testing.T) {
	event := communityEvent.CommunityEvent{Name: "january_pantheon_pinup", EventState: 2, EventType: 3}
	for _, marshalCustomData := range []bool{false, true} {
		entry := event.Encode(marshalCustomData)
		if len(entry) != 8 {
			t.Fatalf("encoded event has %d fields, want 8", len(entry))
		}
		if eventType, ok := entry[5].(int); !ok || eventType != 3 {
			t.Errorf("slot 5 = %v, want the eventtype 3", entry[5])
		}
		if entry[6] != nil {
			t.Errorf("slot 6 = %v, want nil", entry[6])
		}
	}
}

// TestAoMCommunityEvents_Windows checks the window of every generated event at
// fixed clocks, including month ends, a leap February, a year change, both
// daylight-saving changes of America/Los_Angeles and a clock in another zone.
func TestAoMCommunityEvents_Windows(t *testing.T) {
	communityEvent.Initialize()
	loc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatalf("load location: %v", err)
	}
	tests := []struct {
		name string
		now  time.Time
	}{
		{"31 January", time.Date(2026, time.January, 31, 12, 0, 0, 0, loc)},
		{"28 February", time.Date(2026, time.February, 28, 12, 0, 0, 0, loc)},
		{"leap 29 February", time.Date(2028, time.February, 29, 12, 0, 0, 0, loc)},
		{"spring daylight-saving change", time.Date(2026, time.March, 15, 12, 0, 0, 0, loc)},
		// The October window ends after the change of 1 November at 02:00.
		{"autumn daylight-saving change", time.Date(2026, time.October, 15, 12, 0, 0, 0, loc)},
		{"31 December", time.Date(2026, time.December, 31, 23, 59, 59, 0, loc)},
		{"31 January there, 1 February in UTC", time.Date(2026, time.February, 1, 3, 0, 0, 0, time.UTC)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var monthly []communityEvent.CommunityEvent
			for _, event := range communityEvent.EventsAt(test.now) {
				if !event.End.After(event.Start) {
					t.Errorf("event %q ends at %v, not after its start %v", event.Name, event.End, event.Start)
				}
				if event.ExpiryTime.Before(event.End) {
					t.Errorf("event %q expires at %v, before its end %v", event.Name, event.ExpiryTime, event.End)
				}
				if eventType, ok := event.Encode(false)[5].(int); !ok || eventType != event.EventType {
					t.Errorf("event %q slot 5 = %v, want the eventtype %d", event.Name, eventType, event.EventType)
				}
				switch event.EventType {
				case 2:
					// The daily window and expiry match the official rows and must not move.
					if window := event.End.Sub(event.Start); window != 86399*time.Second {
						t.Errorf("daily event %q lasts %v, want 86399s", event.Name, window)
					}
					if expiry := event.ExpiryTime.Sub(event.End); expiry != 604800*time.Second {
						t.Errorf("daily event %q expires %v after its end, want 604800s", event.Name, expiry)
					}
				case 3:
					monthly = append(monthly, event)
				}
			}
			if len(monthly) != 2 {
				t.Fatalf("monthly events = %d, want 2", len(monthly))
			}
			// The month is the one of America/Los_Angeles, whatever zone the clock has.
			local := test.now.In(loc)
			// The fixed 07:55 / 06:55 offset is provisional: the official monthly
			// windows vary (#744), so these expectations change with the real schedule.
			for index, event := range monthly {
				month := local.Month() + time.Month(index)
				wantStart := time.Date(local.Year(), month, 1, 7, 55, 0, 0, loc)
				wantEnd := time.Date(local.Year(), month+1, 1, 6, 55, 0, 0, loc)
				if !event.Start.Equal(wantStart) {
					t.Errorf("monthly event %q starts at %v, want %v", event.Name, event.Start, wantStart)
				}
				if !event.End.Equal(wantEnd) {
					t.Errorf("monthly event %q ends at %v, want %v", event.Name, event.End, wantEnd)
				}
				if wantExpiry := wantStart.AddDate(1, 0, 0); !event.ExpiryTime.Equal(wantExpiry) {
					t.Errorf("monthly event %q expires at %v, want %v", event.Name, event.ExpiryTime, wantExpiry)
				}
			}
			// The next window opens one hour after the previous one closes, as the
			// second window already did before the fix.
			if gap := monthly[1].Start.Sub(monthly[0].End); gap != time.Hour {
				t.Errorf("monthly windows are %v apart, want 1h", gap)
			}
		})
	}
}

// TestAoMCommunityEvents_PreviousMonthlyWindow checks that the previous month's
// event stays listed, after the two current ones, until its window closes on the
// 1st at 06:55.
func TestAoMCommunityEvents_PreviousMonthlyWindow(t *testing.T) {
	communityEvent.Initialize()
	loc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatalf("load location: %v", err)
	}
	tests := []struct {
		name string
		now  time.Time
		want []string
	}{
		{
			"1 January at 03:00, December still open",
			time.Date(2027, time.January, 1, 3, 0, 0, 0, loc),
			[]string{"january_pantheon_pinup", "february_pantheon_pinup", "december_pantheon_pinup"},
		},
		{
			"1 January at 06:55, December closed",
			time.Date(2027, time.January, 1, 6, 55, 0, 0, loc),
			[]string{"january_pantheon_pinup", "february_pantheon_pinup"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var monthly []communityEvent.CommunityEvent
			for _, event := range communityEvent.EventsAt(test.now) {
				if event.EventType == 3 {
					monthly = append(monthly, event)
				}
			}
			if len(monthly) != len(test.want) {
				t.Fatalf("monthly events = %d, want %d", len(monthly), len(test.want))
			}
			for index, event := range monthly {
				if event.Name != test.want[index] || event.Id != uint64(index) {
					t.Errorf("monthly event %d = %q with id %d, want %q with id %d",
						index, event.Name, event.Id, test.want[index], index)
				}
			}
			if len(monthly) == 3 {
				previous := monthly[2]
				wantStart := time.Date(2026, time.December, 1, 7, 55, 0, 0, loc)
				wantEnd := time.Date(2027, time.January, 1, 6, 55, 0, 0, loc)
				if !previous.Start.Equal(wantStart) || !previous.End.Equal(wantEnd) {
					t.Errorf("previous monthly event runs from %v to %v, want %v to %v",
						previous.Start, previous.End, wantStart, wantEnd)
				}
				if !previous.End.After(test.now) {
					t.Errorf("previous monthly event ended at %v, not after %v", previous.End, test.now)
				}
			}
		})
	}
}
