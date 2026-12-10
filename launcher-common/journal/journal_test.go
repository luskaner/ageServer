package journal

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

// openOK opens a journal at path (which must live under t.TempDir()) and
// fails the test on error.
func openOK(t *testing.T, path string) *Journal {
	t.Helper()
	j, err := OpenAt(path)
	if err != nil {
		t.Fatalf("OpenAt(%q): %v", path, err)
	}
	return j
}

// appendOK appends entry to the journal at path using a fresh instance
// (each mutation must survive re-opening and leaving no temp files behind).
func appendOK(t *testing.T, path string, entry Entry) {
	t.Helper()
	if err := openOK(t, path).Append(entry); err != nil {
		t.Fatalf("Append(%+v): %v", entry, err)
	}
}

// undoOK returns all entries of the journal at path using a fresh instance.
func undoOK(t *testing.T, path string) []Entry {
	t.Helper()
	entries, err := openOK(t, path).Undoable("")
	if err != nil {
		t.Fatalf("Undoable(): %v", err)
	}
	return entries
}

// assertNoTempFiles fails the test if any *.tmp file remains in dir.
func assertNoTempFiles(t *testing.T, dir string) {
	t.Helper()
	tmpFiles, err := filepath.Glob(filepath.Join(dir, "*.tmp"))
	if err != nil {
		t.Fatalf("Glob(%q): %v", dir, err)
	}
	if len(tmpFiles) != 0 {
		t.Fatalf("temporary files left behind after mutation: %v", tmpFiles)
	}
}

func TestKindAndStateConstants(t *testing.T) {
	for kind, want := range map[Kind]string{
		KindHosts:       "hosts",
		KindLocalCert:   "localCert",
		KindUserCert:    "userCert",
		KindMetadata:    "metadata",
		KindProfiles:    "profiles",
		KindGameCACert:  "gameCACert",
		KindHostFile:    "hostFile",
		KindCertFile:    "certFile",
		KindApiCertFile: "apiCertFile",
		KindSigKeyFile:  "sigKeyFile",
	} {
		if string(kind) != want {
			t.Errorf("Kind constant %q, want %q", kind, want)
		}
	}
	if StatePending != "pending" {
		t.Errorf("StatePending = %q, want %q", StatePending, "pending")
	}
	if StateApplied != "applied" {
		t.Errorf("StateApplied = %q, want %q", StateApplied, "applied")
	}
}

func TestAppendRoundTripListsPendingAndApplied(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config-journal.json")

	first := Entry{
		Kind:      KindHosts,
		GameId:    "age2",
		Params:    map[string]string{"ip": "127.0.0.1"},
		State:     StatePending,
		UpdatedAt: time.Now(),
	}
	second := Entry{
		Kind:      KindCertFile,
		GameId:    "age2",
		Params:    map[string]string{"target": "game"},
		State:     StateApplied,
		UpdatedAt: time.Now(),
	}
	appendOK(t, path, first)
	appendOK(t, path, second)

	for _, reopen := range []bool{false, true} {
		j := openOK(t, path)
		entries, err := j.Undoable("")
		if err != nil {
			t.Fatalf("Undoable (reopen=%v): %v", reopen, err)
		}
		if len(entries) != 2 {
			t.Fatalf("Undoable (reopen=%v): %d entries (%v), want 2", reopen, len(entries), entries)
		}
		states := map[string]State{}
		for _, e := range entries {
			states[e.Key()] = e.State
		}
		if states[first.Key()] != StatePending {
			t.Errorf("first entry state = %q, want %q", states[first.Key()], StatePending)
		}
		if states[second.Key()] != StateApplied {
			t.Errorf("second entry state = %q, want %q", states[second.Key()], StateApplied)
		}
		any, err := j.Any()
		if err != nil {
			t.Fatalf("Any(): %v", err)
		}
		if !any {
			t.Errorf("Any() = false, want true")
		}
	}
	assertNoTempFiles(t, dir)
}

func TestAppendSameKeyDoesNotDuplicate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config-journal.json")

	entry := Entry{Kind: KindHosts, GameId: "age2", Params: map[string]string{"ip": "127.0.0.1"}, State: StatePending}
	appendOK(t, path, entry)
	// Same key (same kind, game and params): must not duplicate.
	appendOK(t, path, entry)

	entries := undoOK(t, path)
	if len(entries) != 1 {
		t.Fatalf("got %d entries (%v), want 1", len(entries), entries)
	}
	assertNoTempFiles(t, dir)
}

func TestAppendSameKeyAppliedPromotesPending(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config-journal.json")

	pending := Entry{Kind: KindHosts, GameId: "age2", Params: map[string]string{"ip": "127.0.0.1"}, State: StatePending}
	applied := Entry{Kind: KindHosts, GameId: "age2", Params: map[string]string{"ip": "127.0.0.1"}, State: StateApplied}
	appendOK(t, path, pending)
	// Re-appending the same key with StateApplied must promote the pending
	// entry instead of duplicating it.
	appendOK(t, path, applied)

	entries := undoOK(t, path)
	if len(entries) != 1 {
		t.Fatalf("got %d entries (%v), want 1", len(entries), entries)
	}
	if entries[0].State != StateApplied {
		t.Fatalf("entry state = %q, want %q", entries[0].State, StateApplied)
	}
	if entries[0].Key() != pending.Key() {
		t.Fatalf("entry key = %q, want %q", entries[0].Key(), pending.Key())
	}
	assertNoTempFiles(t, dir)
}

func TestAppendDistinctParamsAccumulate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config-journal.json")

	first := Entry{Kind: KindHosts, GameId: "age2", Params: map[string]string{"ip": "127.0.0.1"}, State: StatePending}
	second := Entry{Kind: KindHosts, GameId: "age2", Params: map[string]string{"ip": "127.0.0.2"}, State: StatePending}
	appendOK(t, path, first)
	appendOK(t, path, second)

	entries := undoOK(t, path)
	if len(entries) != 2 {
		t.Fatalf("got %d entries (%v), want 2", len(entries), entries)
	}
	keys := map[string]bool{}
	for _, e := range entries {
		keys[e.Key()] = true
	}
	if len(keys) != 2 {
		t.Fatalf("expected 2 distinct keys, got %v", keys)
	}
	assertNoTempFiles(t, dir)
}

func TestMarkAppliedPromotesPending(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config-journal.json")

	entry := Entry{Kind: KindMetadata, GameId: "age2", State: StatePending}
	appendOK(t, path, entry)
	if err := openOK(t, path).MarkApplied(entry.Key()); err != nil {
		t.Fatalf("MarkApplied(%q): %v", entry.Key(), err)
	}

	entries := undoOK(t, path)
	if len(entries) != 1 {
		t.Fatalf("got %d entries (%v), want 1", len(entries), entries)
	}
	if entries[0].State != StateApplied {
		t.Fatalf("entry state = %q, want %q", entries[0].State, StateApplied)
	}
	if entries[0].Key() != entry.Key() {
		t.Fatalf("entry key = %q, want %q", entries[0].Key(), entry.Key())
	}
	assertNoTempFiles(t, dir)
}

func TestRemoveOnlyRequestedKindsOfRequestedGame(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config-journal.json")

	appendOK(t, path, Entry{Kind: KindHosts, GameId: "age2", State: StateApplied})
	appendOK(t, path, Entry{Kind: KindMetadata, GameId: "age2", State: StateApplied})
	appendOK(t, path, Entry{Kind: KindHosts, GameId: "other", State: StateApplied})

	if err := openOK(t, path).Remove("age2", KindHosts); err != nil {
		t.Fatalf("Remove: %v", err)
	}

	entries := undoOK(t, path)
	if len(entries) != 2 {
		t.Fatalf("got %d entries (%v), want 2", len(entries), entries)
	}
	for _, e := range entries {
		if e.GameId == "age2" && e.Kind == KindHosts {
			t.Errorf("entry %+v should have been removed", e)
		}
	}
	assertNoTempFiles(t, dir)
}

func TestRemoveEmptyGameIdDoesNothing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config-journal.json")

	appendOK(t, path, Entry{Kind: KindHosts, GameId: "age2", State: StateApplied})

	if err := openOK(t, path).Remove(""); err != nil {
		t.Fatalf("Remove(\"\"): %v", err)
	}

	entries := undoOK(t, path)
	if len(entries) != 1 {
		t.Fatalf("got %d entries (%v), want 1", len(entries), entries)
	}
	assertNoTempFiles(t, dir)
}

func TestUndoableEmptyGameIdReturnsAllGames(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config-journal.json")

	appendOK(t, path, Entry{Kind: KindHosts, GameId: "age2", State: StatePending})
	appendOK(t, path, Entry{Kind: KindProfiles, GameId: "other", State: StateApplied})

	entries := undoOK(t, path)
	if len(entries) != 2 {
		t.Fatalf("got %d entries (%v), want 2", len(entries), entries)
	}
}

func TestMissingOrEmptyFileYieldsNoEntries(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config-journal.json")

	// Missing file: no error, zero entries.
	entries, err := openOK(t, path).Undoable("")
	if err != nil {
		t.Fatalf("Undoable on missing file: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("got %d entries (%v), want 0", len(entries), entries)
	}
	any, err := openOK(t, path).Any()
	if err != nil {
		t.Fatalf("Any on missing file: %v", err)
	}
	if any {
		t.Fatalf("Any() = true on missing file, want false")
	}

	// Empty file: no error, zero entries.
	if err := os.WriteFile(path, []byte{}, 0644); err != nil {
		t.Fatal(err)
	}
	entries, err = openOK(t, path).Undoable("")
	if err != nil {
		t.Fatalf("Undoable on empty file: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("got %d entries (%v), want 0", len(entries), entries)
	}
}

func TestCorruptJSONIsErrCorrupt(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config-journal.json")

	if err := os.WriteFile(path, []byte("{not json"), 0644); err != nil {
		t.Fatal(err)
	}
	_, err := openOK(t, path).Undoable("")
	if !errors.Is(err, ErrCorrupt) {
		t.Fatalf("Undoable on corrupt JSON: got %v, want ErrCorrupt", err)
	}
}

func TestWrongVersionIsErrCorrupt(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config-journal.json")

	if err := os.WriteFile(path, []byte(`{"version":2,"entries":[]}`), 0644); err != nil {
		t.Fatal(err)
	}
	_, err := openOK(t, path).Undoable("")
	if !errors.Is(err, ErrCorrupt) {
		t.Fatalf("Undoable on version 2: got %v, want ErrCorrupt", err)
	}
}

func TestMutationsLeaveNoTempFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config-journal.json")

	entry := Entry{Kind: KindHosts, GameId: "age2", State: StatePending}
	appendOK(t, path, entry)
	if err := openOK(t, path).MarkApplied(entry.Key()); err != nil {
		t.Fatalf("MarkApplied: %v", err)
	}
	if err := openOK(t, path).Remove("age2", KindHosts); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	assertNoTempFiles(t, dir)
}

func TestConcurrentAppendsPersistBothEntries(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config-journal.json")

	// Two independent instances (separate handles) over the same file.
	first := openOK(t, path)
	second := openOK(t, path)

	errs := make(chan error, 2)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		errs <- first.Append(Entry{Kind: KindHosts, GameId: "age2", Params: map[string]string{"ip": "127.0.0.1"}, State: StatePending})
	}()
	go func() {
		defer wg.Done()
		errs <- second.Append(Entry{Kind: KindHosts, GameId: "other", Params: map[string]string{"ip": "127.0.0.2"}, State: StatePending})
	}()
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent Append: %v", err)
		}
	}

	entries := undoOK(t, path)
	if len(entries) != 2 {
		t.Fatalf("got %d entries (%v), want 2", len(entries), entries)
	}
	keys := map[string]bool{}
	for _, e := range entries {
		keys[e.Key()] = true
	}
	if len(keys) != 2 {
		t.Fatalf("expected 2 distinct keys, got %v", keys)
	}
	assertNoTempFiles(t, dir)
}

func TestDefaultPathUsesConfigDir(t *testing.T) {
	original := userConfigDirFn
	t.Cleanup(func() { userConfigDirFn = original })

	fakeHome := filepath.Join(t.TempDir(), "home")
	userConfigDirFn = func() (string, error) {
		return fakeHome, nil
	}
	if got, want := DefaultPath(), filepath.Join(fakeHome, "ageServer", "config-journal.json"); got != want {
		t.Errorf("DefaultPath() = %q, want %q", got, want)
	}
}

func TestDefaultPathFallsBackToTempDir(t *testing.T) {
	original := userConfigDirFn
	t.Cleanup(func() { userConfigDirFn = original })

	userConfigDirFn = func() (string, error) {
		return "", errors.New("no user config dir")
	}
	want := filepath.Join(os.TempDir(), "ageServer-config-journal.json")
	if got := DefaultPath(); got != want {
		t.Errorf("DefaultPath() fallback = %q, want %q", got, want)
	}
}

// tempPathOf is the temporary file the atomic write of the journal at path uses.
func tempPathOf(path string) string {
	return filepath.Join(filepath.Dir(path), tempFilePrefix+filepath.Base(path)+tempFileSuffix)
}

// assertOwnerOnly checks that a file this package wrote asks for no group or
// other permission.
//
// Windows derives the permission bits of a file from its read-only attribute, so
// a file created 0o600 is reported as 0o666 there and the request cannot be
// observed after the fact. It still matters on that platform (the mode becomes
// the default ACL inherited by the file rather than one every user may read), so
// the check is skipped rather than asserted there.
func assertOwnerOnly(t *testing.T, path string, perm fs.FileMode) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Logf("%q: permission bits are not observable on %s (reported %04o)", path, runtime.GOOS, perm)
		return
	}
	if perm&0o077 != 0 {
		t.Errorf("%q permissions = %04o, want none for group or others", path, perm)
	}
}

// The journal names every change applied to the machine, so neither it nor its
// lock file may be readable by the rest of the users. The mode has to survive a
// rewrite as well: the rename keeps the mode of the temporary file, so a journal
// left at 0o644 by an older version is tightened on the first write.
func TestJournalFilesAreOwnerOnly(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config-journal.json")

	// Pre-existing journal and lock file of the previous version (world
	// readable): the write has to tighten both.
	if err := os.WriteFile(path, []byte("{\"version\":1,\"entries\":[]}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+lockFileSuffix, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	appendOK(t, path, Entry{Kind: KindHosts, GameId: "age2", State: StatePending})

	for _, file := range []string{path, path + lockFileSuffix} {
		info, err := os.Stat(file)
		if err != nil {
			t.Fatalf("Stat(%q): %v", file, err)
		}
		if !info.Mode().IsRegular() {
			t.Errorf("%q is not a regular file", file)
		}
		assertOwnerOnly(t, file, info.Mode().Perm())
	}
}

// A partial write of a crashed run must not stop the next one: the orphan
// temporary file is removed and the journal is written normally.
func TestStaleTemporaryFileDoesNotBlockWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config-journal.json")
	staleTmp := tempPathOf(path)
	if err := os.WriteFile(staleTmp, []byte("{\"version\":1,\"entries\":[{\"kind\":"), 0o600); err != nil {
		t.Fatal(err)
	}

	entry := Entry{Kind: KindHosts, GameId: "age2", State: StatePending}
	appendOK(t, path, entry)

	entries := undoOK(t, path)
	if len(entries) != 1 {
		t.Fatalf("got %d entries (%v), want 1", len(entries), entries)
	}
	if _, err := os.Stat(staleTmp); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("stale temporary file %q survived the write (err %v)", staleTmp, err)
	}
}

// The only file the write may remove is its own temporary file: anything else
// under that name is somebody else's and is reported instead of clobbered.
func TestNonRegularTemporaryPathIsNotClobbered(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config-journal.json")
	squatter := tempPathOf(path)
	if err := os.Mkdir(squatter, 0o755); err != nil {
		t.Fatal(err)
	}

	err := openOK(t, path).Append(Entry{Kind: KindHosts, GameId: "age2", State: StatePending})
	if err == nil {
		t.Fatal("Append wrote over a temporary path that is not a regular file")
	}
	info, statErr := os.Stat(squatter)
	if statErr != nil || !info.IsDir() {
		t.Fatalf("the foreign path %q was removed (stat: %v, %v)", squatter, info, statErr)
	}
	if _, statErr = os.Stat(path); !errors.Is(statErr, fs.ErrNotExist) {
		t.Errorf("the journal %q was written although the write failed (err %v)", path, statErr)
	}
}

// A file bigger than the cap is not a journal, so it is refused as corrupt
// without being parsed, however well formed its first bytes look.
func TestOversizedJournalIsErrCorrupt(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config-journal.json")

	data := make([]byte, maxJournalSize+1)
	copy(data, "{\"version\":1,\"entries\":[]}\n")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := openOK(t, path).Undoable(""); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("Undoable on an oversized journal: got %v, want ErrCorrupt", err)
	}
	if _, err := openOK(t, path).Any(); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("Any on an oversized journal: got %v, want ErrCorrupt", err)
	}
}

// The cap is a ceiling, not a margin: a journal of exactly the maximum size is
// still a journal and still loads.
func TestJournalOfExactlyMaxSizeLoads(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config-journal.json")

	content := []byte("{\"version\":1,\"entries\":[]}\n")
	content = append(content, bytes.Repeat([]byte(" "), maxJournalSize-len(content))...)
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}

	entries, err := openOK(t, path).Undoable("")
	if err != nil {
		t.Fatalf("Undoable on a journal of the maximum size: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("got %d entries (%v), want 0", len(entries), entries)
	}
}

// writeEntriesOK publishes entries as the journal file at path, bypassing the
// package, so a test can describe a file it would never write itself.
func writeEntriesOK(t *testing.T, path string, entries []Entry) {
	t.Helper()
	data, err := json.Marshal(diskFile{Version: currentVersion, Entries: entries})
	if err != nil {
		t.Fatalf("marshalling %d entries: %v", len(entries), err)
	}
	if err = os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// entriesFor builds n distinct entries, which is what makes them worth counting.
func entriesFor(n int) []Entry {
	entries := make([]Entry, 0, n)
	for i := range n {
		entries = append(entries, Entry{
			Kind:   KindHosts,
			GameId: "age2",
			Params: map[string]string{"ip": fmt.Sprintf("10.0.%d.%d", i/256, i%256)},
			State:  StatePending,
		})
	}
	return entries
}

// A journal with more entries than the cap is refused as corrupt: no operation
// of this package would do anything with them but walk them.
func TestTooManyEntriesIsErrCorrupt(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config-journal.json")
	writeEntriesOK(t, path, entriesFor(maxJournalEntries+1))

	if _, err := openOK(t, path).Undoable(""); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("Undoable on %d entries: got %v, want ErrCorrupt", maxJournalEntries+1, err)
	}
	// Any() reads the same file through load(), so it refuses it for the same
	// reason (the symmetry the size cap asserts too).
	if _, err := openOK(t, path).Any(); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("Any on %d entries: got %v, want ErrCorrupt", maxJournalEntries+1, err)
	}
}

// The entry cap is a ceiling too: a journal holding exactly the maximum loads.
func TestMaxEntriesJournalLoads(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config-journal.json")
	writeEntriesOK(t, path, entriesFor(maxJournalEntries))

	entries, err := openOK(t, path).Undoable("")
	if err != nil {
		t.Fatalf("Undoable on %d entries: %v", maxJournalEntries, err)
	}
	if len(entries) != maxJournalEntries {
		t.Fatalf("got %d entries, want %d", len(entries), maxJournalEntries)
	}
}

// The exported param keys are the on-disk format: the launcher-config side
// writes them and this side reads them, so their values may not drift.
func TestParamKeys(t *testing.T) {
	for got, want := range map[string]string{
		ParamDataPath: "dataPath",
		ParamGamePath: "gamePath",
		ParamPath:     "path",
	} {
		if got != want {
			t.Errorf("param key = %q, want %q", got, want)
		}
	}
}
