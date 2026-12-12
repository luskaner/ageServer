package commonLogger

import (
	"bytes"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Bug (b) of build/launcher/logs/age2/<stamp>/agent.txt: common/logger wrote
// its stamps with time.Now().UTC(), so every line ran the machine's UTC offset
// behind the journal (2026-12-12T03:47:04+01:00 said 02:47:07) and behind the
// file system, and the log folder got its name from the same wrong clock. The
// stamp of a line and the folder name of date()/LogRootDate have to use the
// LOCAL wall clock.
//
// Caveat: on a machine set to UTC the local and the UTC wall clock are the same
// and this file cannot tell them apart; there the tests pass against the old
// UTC implementation too. Everywhere else they are red until the UTC is gone.
const folderStampLayout = "2006-01-02T15-04-05"

// lineStampRe matches the leading stamp log.Logger prints with
// Ltime|Lmicroseconds: "HH:MM:SS.ffffff ".
var lineStampRe = regexp.MustCompile(`^(\d{2}:\d{2}:\d{2}\.\d{6}) `)

// skipOnUTCMachine records the one case the test cannot cover: a machine whose
// local time is UTC.
func skipOnUTCMachine(t *testing.T) {
	t.Helper()
	if _, offset := time.Now().Zone(); offset == 0 {
		t.Logf("machine runs in UTC: a UTC stamp and a local stamp are indistinguishable here")
	}
}

// assertLocalClockInRange takes a parsed wall clock (any date) and requires it,
// rebuilt on the day the measurement was taken, to fall between before and
// after with a small tolerance for the second the two calls straddle. A stamp
// written in UTC on a machine that is not UTC is off by the whole offset and
// lands outside the window.
func assertLocalClockInRange(t *testing.T, what string, parsed time.Time, before time.Time, after time.Time) {
	t.Helper()
	stamped := time.Date(before.Year(), before.Month(), before.Day(), parsed.Hour(), parsed.Minute(), parsed.Second(), parsed.Nanosecond(), time.Local)
	// A run across midnight folds one day either way, so a 12 hour check is
	// never fooled by the fold itself.
	if stamped.Sub(before) > 12*time.Hour {
		stamped = stamped.AddDate(0, 0, -1)
	} else if before.Sub(stamped) > 12*time.Hour {
		stamped = stamped.AddDate(0, 0, 1)
	}
	const tolerance = 2 * time.Second
	if stamped.Before(before.Add(-tolerance)) || stamped.After(after.Add(tolerance)) {
		t.Fatalf(
			"%s = %s (raw %q), want a local wall-clock time between %s and %s (±%s); a UTC stamp is off by the machine's UTC offset",
			what, stamped.Format(time.RFC3339), parsed.Format(folderStampLayout),
			before.Format(time.RFC3339), after.Format(time.RFC3339), tolerance,
		)
	}
}

// Criterion 1, the line: the stamp of a logged line is the local wall clock.
// With the current LUTC implementation the parsed stamp, read as local time, is
// a whole offset away from [before, after] and the test fails.
func TestLogLineTimestampUsesLocalTime(t *testing.T) {
	skipOnUTCMachine(t)

	var buf bytes.Buffer
	Initialize(&buf)
	t.Cleanup(func() { Initialize(nil) })

	const marker = "local-time-line-marker"
	before := time.Now()
	Printf("%s", marker)
	after := time.Now()

	line := buf.String()
	if !strings.Contains(line, marker) {
		t.Fatalf("line %q does not contain %q", line, marker)
	}
	m := lineStampRe.FindStringSubmatch(line)
	if m == nil {
		t.Fatalf("line %q does not start with an HH:MM:SS.ffffff stamp", line)
	}
	parsed, err := time.ParseInLocation("15:04:05.000000", m[1], time.Local)
	if err != nil {
		t.Fatalf("stamp %q does not parse: %v", m[1], err)
	}
	assertLocalClockInRange(t, "the line's timestamp", parsed, before, after)
}

// Criterion 1, the folder: date() names the log folder after the local wall
// clock. The real bug renamed the folder to an hour earlier than the journal
// and the file system said.
func TestDateUsesLocalTime(t *testing.T) {
	skipOnUTCMachine(t)

	before := time.Now()
	got := date()
	after := time.Now()

	parsed, err := time.ParseInLocation(folderStampLayout, got, time.Local)
	if err != nil {
		t.Fatalf("date() = %q does not parse as %s: %v", got, folderStampLayout, err)
	}
	assertLocalClockInRange(t, "date()", parsed, before, after)
}

// Criterion 1, the folder as the caller sees it: LogRootDate puts the local
// stamp under <root>/logs.
func TestLogRootDateUsesLocalTime(t *testing.T) {
	skipOnUTCMachine(t)

	root := t.TempDir()
	before := time.Now()
	got := LogRootDate(root)
	after := time.Now()

	if dir := filepath.Dir(got); dir != filepath.Join(root, "logs") {
		t.Errorf("LogRootDate(%q) = %q, want it under %q", root, got, filepath.Join(root, "logs"))
	}
	parsed, err := time.ParseInLocation(folderStampLayout, filepath.Base(got), time.Local)
	if err != nil {
		t.Fatalf("folder name %q does not parse as %s: %v", filepath.Base(got), folderStampLayout, err)
	}
	assertLocalClockInRange(t, "LogRootDate's folder stamp", parsed, before, after)
}

// Criterion 1, the folder that is actually created: NewFile(finalRoot=false)
// must create logs/<game>/<local stamp>, not a UTC one.
func TestNewFileCreatesTheFolderWithLocalTime(t *testing.T) {
	skipOnUTCMachine(t)

	root := t.TempDir()
	before := time.Now()
	err, l := NewFile(root, "age2", false)
	after := time.Now()
	if err != nil {
		t.Fatal(err)
	}

	folder := l.Folder()
	if dir := filepath.Dir(folder); dir != filepath.Join(root, "logs", "age2") {
		t.Errorf("folder = %q, want it directly under %q", folder, filepath.Join(root, "logs", "age2"))
	}
	parsed, err := time.ParseInLocation(folderStampLayout, filepath.Base(folder), time.Local)
	if err != nil {
		t.Fatalf("folder name %q does not parse as %s: %v", filepath.Base(folder), folderStampLayout, err)
	}
	assertLocalClockInRange(t, "the created folder's stamp", parsed, before, after)
}
