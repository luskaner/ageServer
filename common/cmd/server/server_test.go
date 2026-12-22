package server

import (
	"strings"
	"testing"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/common/cmd"
	"github.com/spf13/pflag"
)

func noopRun(*pflag.FlagSet) (err error, exitCode int) { return }

func TestSingleFlagSetRegistrations(t *testing.T) {
	values, singleFs := SingleFlagSet("v-test", []string{"cfgdir"}, noopRun)
	if singleFs == nil {
		t.Fatal("SingleFlagSet returned nil")
	}
	for _, name := range []string{
		"config", "announce", "announcePort", "announceMulticast",
		"announceBroadcast",
		"announceMulticastGroup", "log", "flatLog", "deterministic",
		"games", "logRoot", "generatePlatformUserId", "id", "help", "version",
		"internet",
	} {
		if singleFs.Fs().Lookup(name) == nil {
			t.Errorf("flag %q not registered", name)
		}
	}
	if got := singleFs.Fs().Lookup("announcePort").DefValue; got != itoa(common.AnnouncePort) {
		t.Errorf("announcePort default = %q, want %q", got, itoa(common.AnnouncePort))
	}
	if values.Announce != "true" || values.AnnounceMulticast != "true" {
		t.Errorf("announce defaults = %q/%q, want true/true", values.Announce, values.AnnounceMulticast)
	}
	if values.AnnounceBroadcast != "true" {
		t.Errorf("announceBroadcast default = %q, want true", values.AnnounceBroadcast)
	}
	announceBroadcast := singleFs.Fs().Lookup("announceBroadcast")
	if announceBroadcast == nil {
		t.Fatal(`flag "announceBroadcast" not registered`)
	}
	if got := announceBroadcast.DefValue; got != "true" {
		t.Errorf("announceBroadcast DefValue = %q, want %q", got, "true")
	}
	if got := announceBroadcast.Shorthand; got != "b" {
		t.Errorf("announceBroadcast shorthand = %q, want %q", got, "b")
	}
	if !strings.Contains(strings.ToLower(announceBroadcast.Usage), "broadcast") {
		t.Errorf("announceBroadcast help should mention that it gates the directed broadcast emission, got %q", announceBroadcast.Usage)
	}
	if !values.CanUseInternet {
		t.Error("CanUseInternet should default to true")
	}
}

func TestSingleFlagSetInternetOffEmitsFlag(t *testing.T) {
	values, singleFs := SingleFlagSet("v-test", nil, noopRun)
	values.CanUseInternet = false
	args := cmd.FlagSetToArgs(singleFs.Fs(), false)
	found := false
	for _, a := range args {
		if a == "--internet=false" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected --internet=false in args, got %v", args)
	}
}

func TestSingleFlagSetInternetDefaultOmitted(t *testing.T) {
	_, singleFs := SingleFlagSet("v-test", nil, noopRun)
	args := cmd.FlagSetToArgs(singleFs.Fs(), false)
	for _, a := range args {
		if a == "--internet=false" || a == "--internet" {
			t.Fatalf("internet-enabled default should not be emitted, got %v", args)
		}
	}
}

func TestSingleFlagSetParse(t *testing.T) {
	values, singleFs := SingleFlagSet("v-test", nil, noopRun)
	if err := singleFs.Fs().Parse([]string{
		"--announce=false", "--deterministic", "--id=my-id",
	}); err != nil {
		t.Fatal(err)
	}
	if values.Announce != "false" || !values.Deterministic || values.Id != "my-id" {
		t.Fatalf("values = %+v", values)
	}
}

// TestSingleFlagSetParseAnnounceBroadcast covers the criteria "el struct de
// valores gana el campo AnnounceBroadcast con el mismo tipo que
// AnnounceMulticast" and "se declara el flag announceBroadcast ... con valor
// por defecto \"true\" (StringVarP, como announce/announceMulticast) y
// shorthand -b": the value must be a string flag reachable through both
// spellings, so parsing --announceBroadcast=false and -b=false must leave the
// field at "false".
func TestSingleFlagSetParseAnnounceBroadcast(t *testing.T) {
	values, singleFs := SingleFlagSet("v-test", nil, noopRun)
	if err := singleFs.Fs().Parse([]string{"--announceBroadcast=false"}); err != nil {
		t.Fatal(err)
	}
	if values.AnnounceBroadcast != "false" {
		t.Fatalf("values.AnnounceBroadcast after --announceBroadcast=false = %q, want %q", values.AnnounceBroadcast, "false")
	}

	values, singleFs = SingleFlagSet("v-test", nil, noopRun)
	if err := singleFs.Fs().Parse([]string{"-b=false"}); err != nil {
		t.Fatal(err)
	}
	if values.AnnounceBroadcast != "false" {
		t.Fatalf("values.AnnounceBroadcast after -b=false = %q, want %q", values.AnnounceBroadcast, "false")
	}

	values, singleFs = SingleFlagSet("v-test", nil, noopRun)
	if err := singleFs.Fs().Parse(nil); err != nil {
		t.Fatal(err)
	}
	if values.AnnounceBroadcast != "true" {
		t.Fatalf("values.AnnounceBroadcast without args = %q, want %q", values.AnnounceBroadcast, "true")
	}
}

// TestSingleFlagSetExistingFlagsUnchanged covers the criterion "Ningún otro
// flag cambia de nombre, shorthand o default": it pins the shorthands and
// defaults the announcement-related flags (and their no-shorthand neighbours)
// had before the new flag was added.
func TestSingleFlagSetExistingFlagsUnchanged(t *testing.T) {
	_, singleFs := SingleFlagSet("v-test", nil, noopRun)
	fs := singleFs.Fs()

	wantShorthands := map[string]string{
		"announce":               "a",
		"announcePort":           "p",
		"announceMulticast":      "m",
		"announceMulticastGroup": "i",
		"generatePlatformUserId": "g",
		"games":                  "e",
		"help":                   "h",
		"version":                "v",
	}
	for name, want := range wantShorthands {
		f := fs.Lookup(name)
		if f == nil {
			t.Errorf("flag %q not registered", name)
			continue
		}
		if f.Shorthand != want {
			t.Errorf("flag %q shorthand = %q, want %q", name, f.Shorthand, want)
		}
	}

	for _, name := range []string{
		"config", "internet", "log", "flatLog", "deterministic",
		"logRoot", "id", "startBsIfMissing", "gameConfig", "assumeQueue",
	} {
		f := fs.Lookup(name)
		if f == nil {
			t.Errorf("flag %q not registered", name)
			continue
		}
		if f.Shorthand != "" {
			t.Errorf("flag %q shorthand = %q, want no shorthand", name, f.Shorthand)
		}
	}

	wantDefaults := map[string]string{
		"announce":               "true",
		"announcePort":           itoa(common.AnnouncePort),
		"announceMulticast":      "true",
		"announceMulticastGroup": common.AnnounceMulticastGroup,
		"internet":               "true",
		"log":                    "false",
		"flatLog":                "false",
		"deterministic":          "false",
		"generatePlatformUserId": "false",
		"id":                     "",
	}
	for name, want := range wantDefaults {
		f := fs.Lookup(name)
		if f == nil {
			t.Errorf("flag %q not registered", name)
			continue
		}
		if f.DefValue != want {
			t.Errorf("flag %q default = %q, want %q", name, f.DefValue, want)
		}
	}
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	neg := i < 0
	if neg {
		i = -i
	}
	var b [20]byte
	pos := len(b)
	for i > 0 {
		pos--
		b[pos] = byte('0' + i%10)
		i /= 10
	}
	if neg {
		pos--
		b[pos] = '-'
	}
	return string(b[pos:])
}
