package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/launcher-common/launcher"
)

// TestRecoveriesMatchTheFailuresTheyUndo pins the table: the codes whose
// sentence names the hosts file, a certificate, the metadata or the profiles
// must offer the revert of that part, and a run that worked or was stopped must
// offer none.
func TestRecoveriesMatchTheFailuresTheyUndo(t *testing.T) {
	cases := []struct {
		code int
		want []RevertKind
	}{
		{launcher.ErrConfigIpMap, []RevertKind{RevertHosts, RevertCertificates}},
		{launcher.ErrConfigIpMapAdd, []RevertKind{RevertHosts, RevertCertificates}},
		{launcher.ErrConfigCert, []RevertKind{RevertCertificates, RevertHosts}},
		{launcher.ErrConfigCACertAdd, []RevertKind{RevertCertificates, RevertHosts}},
		{launcher.ErrTrustCert, []RevertKind{RevertCertificates, RevertHosts}},
		{launcher.ErrInvalidIsolateMetadata, []RevertKind{RevertMetadata}},
		{launcher.ErrInvalidIsolateProfiles, []RevertKind{RevertProfiles}},
		{launcher.ErrMetadataProfilesSetup, []RevertKind{RevertMetadata, RevertProfiles}},
		{common.ErrSuccess, nil},
		{common.ErrSyntax, nil},
		{launcher.ErrCanceled, nil},
		{launcher.ErrGameAlreadyRunning, nil},
		{launcher.ErrInvalidClientPath, nil},
	}
	for _, c := range cases {
		if got := recoveries[c.code]; !slices.Equal(got, c.want) {
			t.Errorf("recoveries[%d] = %v, want %v", c.code, got, c.want)
		}
	}
}

// TestEveryRevertKindIsReachable keeps a kind from becoming dead weight: each
// one is offered by some failure.
func TestEveryRevertKindIsReachable(t *testing.T) {
	offered := make(map[RevertKind]bool)
	for _, kinds := range recoveries {
		for _, kind := range kinds {
			offered[kind] = true
		}
	}
	for _, kind := range []RevertKind{RevertHosts, RevertCertificates, RevertMetadata, RevertProfiles} {
		if !offered[kind] {
			t.Errorf("no failure offers the revert %q", kind)
		}
	}
}

// TestOutcomeOffersNoRecoveryForACanceledRun checks the screen's side of it: a
// stopped run is not a broken machine.
func TestOutcomeOffersNoRecoveryForACanceledRun(t *testing.T) {
	service := newRunService("test", nil, UIState{Kind: "ready"})
	for _, code := range []int{common.ErrSuccess, launcher.ErrCanceled, common.ErrSignal} {
		outcome := service.outcomeFor(code, nil, launcher.Loaded{}, nil, RunOptions{})
		if len(outcome.Recovery) != 0 {
			t.Errorf("outcomeFor(%d).Recovery = %v, want none", code, outcome.Recovery)
		}
	}
	outcome := service.outcomeFor(launcher.ErrConfigIpMap, nil, launcher.Loaded{}, nil, RunOptions{})
	if !slices.Equal(outcome.Recovery, []RevertKind{RevertHosts, RevertCertificates}) {
		t.Errorf("outcomeFor(ErrConfigIpMap).Recovery = %v", outcome.Recovery)
	}
}

// TestLogWriterSplitsLinesAndStripsColours covers the continuation of a line
// across writes and the escape sequences the helper writes: the terminal paints
// text, so a colour code would read as noise.
func TestLogWriterSplitsLinesAndStripsColours(t *testing.T) {
	var lines []string
	writer := &logWriter{sink: func(level, text string) {
		if level != "info" {
			t.Errorf("sink level = %q, want info", level)
		}
		lines = append(lines, text)
	}}
	if _, err := writer.Write([]byte("Reverting configuration for age2...\n\x1b[32mSuccessfully removed")); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := writer.Write([]byte(" certificates\x1b[0m\n\n  \n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	writer.flush()
	want := []string{"Reverting configuration for age2...", "Successfully removed certificates"}
	if !slices.Equal(lines, want) {
		t.Errorf("lines = %q, want %q", lines, want)
	}
}

// TestRevertRefusesWhatItCannotAddress covers the three answers that come before
// any helper runs: a launch in flight, no launch at all, and a kind this window
// does not know.
func TestRevertRefusesWhatItCannotAddress(t *testing.T) {
	service := newRunService("test", nil, UIState{Kind: "ready"})
	if outcome := service.Revert(RevertHosts); outcome.OK || !strings.Contains(outcome.Message, "nothing to put back") {
		t.Errorf("Revert without a launch = %+v", outcome)
	}

	service.lastGame = "age2"
	if outcome := service.Revert("nonsense"); outcome.OK || !strings.Contains(outcome.Message, "Unknown revert") {
		t.Errorf("Revert of an unknown kind = %+v", outcome)
	}

	// The isolated data is restored from the folder it was taken from, so a run
	// without isolation has nothing for these two to address.
	for _, kind := range []RevertKind{RevertMetadata, RevertProfiles} {
		if outcome := service.Revert(kind); outcome.OK || !strings.Contains(outcome.Message, "did not isolate") {
			t.Errorf("Revert(%q) without isolation = %+v", kind, outcome)
		}
	}

	service.running = true
	if outcome := service.Revert(RevertHosts); outcome.OK || !strings.Contains(outcome.Message, "in progress") {
		t.Errorf("Revert during a launch = %+v", outcome)
	}
}

// TestRevertFlagsNameOnePart: the flag set is the shared one, so what the button
// does is exactly what `config revert` would do with these words. The shared set
// writes a value as --flag=value, so the assertions are on the flag's name.
func TestRevertFlagsNameOnePart(t *testing.T) {
	cfg := &launcher.Configuration{}
	cfg.Client.Isolation.Path = "/home/someone/AppData"

	has := func(flags []string, name string) bool {
		return slices.ContainsFunc(flags, func(flag string) bool {
			return flag == name || strings.HasPrefix(flag, name+"=")
		})
	}

	cases := []struct {
		kind      RevertKind
		want      []string
		notWanted []string
	}{
		{RevertHosts, []string{"--ip", "--game"}, []string{"--localCert", "--userCert", "--metadata", "--profiles"}},
		{RevertCertificates, []string{"--localCert", "--game"}, []string{"--ip", "--metadata", "--profiles"}},
		{
			RevertMetadata,
			[]string{"--metadata", "--dataPath", "--game"},
			[]string{"--ip", "--localCert", "--profiles"},
		},
		{
			RevertProfiles,
			[]string{"--profiles", "--dataPath", "--game"},
			[]string{"--ip", "--localCert", "--metadata"},
		},
	}
	for _, c := range cases {
		flags, err := revertFlags(c.kind, "age2", "logs", cfg)
		if err != nil {
			t.Fatalf("revertFlags(%q): %v", c.kind, err)
		}
		for _, want := range c.want {
			if !has(flags, want) {
				t.Errorf("revertFlags(%q) = %q, missing %q", c.kind, flags, want)
			}
		}
		for _, unwanted := range c.notWanted {
			if has(flags, unwanted) {
				t.Errorf("revertFlags(%q) = %q, must not carry %q", c.kind, flags, unwanted)
			}
		}
	}

	// The isolated data is restored from the folder it was taken from.
	flags, err := revertFlags(RevertMetadata, "age2", "", cfg)
	if err != nil {
		t.Fatalf("revertFlags(metadata): %v", err)
	}
	if !slices.Contains(flags, "--dataPath="+cfg.Client.Isolation.Path) {
		t.Errorf("revertFlags(metadata) = %q, missing the isolation folder", flags)
	}

	if _, err := revertFlags("nonsense", "age2", "", cfg); err == nil {
		t.Error("revertFlags accepted an unknown kind")
	}
	if _, err := revertFlags(RevertMetadata, "age2", "", nil); err == nil {
		t.Error("revertFlags accepted a metadata revert without a configuration")
	}
}

// TestStartRefusesWhileARevertRuns is the other half of the same guard: the two
// operations change the same files, so they may not overlap.
func TestStartRefusesWhileARevertRuns(t *testing.T) {
	service := newRunService("test", nil, UIState{Kind: "ready"})
	service.reverting = true
	outcome := service.Start("age2", RunOptions{})
	if outcome.OK || !strings.Contains(outcome.Message, "being put back") {
		t.Errorf("Start during a revert = %+v", outcome)
	}
	if service.starting {
		t.Error("Start claimed the launch while a revert was running")
	}
}
