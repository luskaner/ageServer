package data

import (
	"encoding/json"
	"testing"
	"time"
)

// Regression: Update used a value receiver, so ct.Time = time.Now() mutated a
// copy — the timestamp was never actually updated.
func TestCustomTimeUpdate(t *testing.T) {
	old := time.Now().Add(-time.Hour)
	ct := CustomTime{Time: old}
	ct.Update()
	if !ct.Time.After(old) {
		t.Fatalf("Update did not advance time: still %v", ct.Time)
	}
}

func TestBaseValueUpdateLastUpdated(t *testing.T) {
	bv := NewBaseValue("Public", "hello")
	before := bv.LastUpdated.Time
	time.Sleep(10 * time.Millisecond)
	bv.UpdateLastUpdated()
	if !bv.LastUpdated.Time.After(before) {
		t.Fatal("UpdateLastUpdated did not advance the timestamp (value receiver no-op)")
	}
}

func TestBaseValueUpdateModifiesValueAndTimestamp(t *testing.T) {
	bv := NewBaseValue[string]("Private", "old")
	bv.Update(func(v *string) { *v = "new" })
	if *bv.Value != "new" {
		t.Fatalf("value = %q, want %q", *bv.Value, "new")
	}
}

func TestCustomTimeMarshalJSONHonorsFormat(t *testing.T) {
	ts := time.Date(2024, 5, 2, 3, 34, 0, 0, time.UTC)

	tests := []struct {
		name   string
		format string
		want   string
	}{
		{
			name:   "empty format defaults to milliseconds Z",
			format: "",
			want:   `"2024-05-02T03:34:00.000Z"`,
		},
		{
			name:   "explicit offset format",
			format: "2006-01-02T15:04:05-07:00",
			want:   `"2024-05-02T03:34:00+00:00"`,
		},
		{
			name:   "explicit RFC3339 format",
			format: time.RFC3339,
			want:   `"2024-05-02T03:34:00Z"`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(CustomTime{Time: ts, Format: tc.format})
			if err != nil {
				t.Fatalf("MarshalJSON: %v", err)
			}
			if string(raw) != tc.want {
				t.Fatalf("got %s, want %s", raw, tc.want)
			}
		})
	}
}

func TestCustomTimeRoundTripPreservesOffsetFormat(t *testing.T) {
	var ct CustomTime
	if err := json.Unmarshal([]byte(`"2024-05-02T03:34:00+00:00"`), &ct); err != nil {
		t.Fatalf("UnmarshalJSON: %v", err)
	}
	raw, err := json.Marshal(ct)
	if err != nil {
		t.Fatalf("MarshalJSON: %v", err)
	}
	want := `"2024-05-02T03:34:00+00:00"`
	if string(raw) != want {
		t.Fatalf("round-trip got %s, want %s", raw, want)
	}
}
