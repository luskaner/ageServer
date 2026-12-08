package assistant

import (
	"errors"
	"testing"
)

func TestDefenderBlocksDownload(t *testing.T) {
	tests := []struct {
		name string
		info DefenderInfo
		want bool
	}{
		{name: "active and not excluded", info: DefenderInfo{Supported: true, Active: true}, want: true},
		{name: "active and excluded", info: DefenderInfo{Supported: true, Active: true, Excluded: true}},
		{name: "inactive", info: DefenderInfo{Supported: true}},
		{name: "unsupported", info: DefenderInfo{Active: true}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := defenderBlocksDownload(test.info); got != test.want {
				t.Fatalf("defenderBlocksDownload(%+v) = %v, want %v", test.info, got, test.want)
			}
		})
	}
}

func TestDefenderNeedsExclusion(t *testing.T) {
	tests := []struct {
		name string
		info DefenderInfo
		want bool
	}{
		{name: "active and visible", info: DefenderInfo{Supported: true, Active: true}, want: true},
		{name: "active and excluded", info: DefenderInfo{Supported: true, Active: true, Excluded: true}},
		{name: "active but the list is hidden", info: DefenderInfo{Supported: true, Active: true, Restricted: true}},
		{name: "inactive", info: DefenderInfo{Supported: true}},
		{name: "unsupported", info: DefenderInfo{Active: true}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := defenderNeedsExclusion(test.info); got != test.want {
				t.Fatalf("defenderNeedsExclusion(%+v) = %v, want %v", test.info, got, test.want)
			}
		})
	}
}

func TestDefenderAddResult(t *testing.T) {
	addFailure := errors.New("elevation was cancelled")
	tests := []struct {
		name         string
		info         DefenderInfo
		addErr       error
		wantExcluded bool
		wantErr      bool
	}{
		{
			name:         "successful add with a hidden exclusion list",
			info:         DefenderInfo{Supported: true, Active: true, Restricted: true},
			wantExcluded: true,
		},
		{
			name:         "successful add with a visible exclusion",
			info:         DefenderInfo{Supported: true, Active: true, Excluded: true},
			wantExcluded: true,
		},
		{
			name:    "failed add",
			info:    DefenderInfo{Supported: true, Active: true, Restricted: true},
			addErr:  addFailure,
			wantErr: true,
		},
		{
			name:         "failed add but the exclusion is already present",
			info:         DefenderInfo{Supported: true, Active: true, Excluded: true},
			addErr:       addFailure,
			wantExcluded: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			info, err := defenderAddResult(test.info, test.addErr)
			if (err != nil) != test.wantErr {
				t.Fatalf("defenderAddResult() error = %v, want error %v", err, test.wantErr)
			}
			if info.Excluded != test.wantExcluded {
				t.Errorf("defenderAddResult() excluded = %v, want %v", info.Excluded, test.wantExcluded)
			}
		})
	}
}
