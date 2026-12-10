package launcher_common

import (
	"path/filepath"
	"sync"
	"testing"
)

// assertNoTempFiles fails the test when any "*.tmp" file is left in dir.
// Store and Replace must publish their result with an atomic rename of a
// temporary file living in the same directory, and the temporary file must
// never survive the call.
func assertNoTempFiles(t *testing.T, dir string) {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, "*.tmp"))
	if err != nil {
		t.Fatalf("glob tmp files in %q: %v", dir, err)
	}
	if len(matches) != 0 {
		t.Fatalf("leftover temporary files in %q: %v", dir, matches)
	}
}

// Replace must overwrite the whole content: flags stored earlier by Store must
// not survive (no union).
func TestArgsStoreReplaceDropsPreviouslyStoredFlags(t *testing.T) {
	store, _ := newTempStore(t)
	if err := store.Store([]string{"--a", "--b"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Replace([]string{"--c", "--d"}); err != nil {
		t.Fatal(err)
	}
	err, flags := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"--c": true, "--d": true}
	if len(flags) != len(want) {
		t.Fatalf("flags after Replace = %v, want exactly %v", flags, want)
	}
	for _, f := range flags {
		if !want[f] {
			t.Fatalf("unexpected flag %q after Replace in %v", f, flags)
		}
	}
}

// Two consecutive Replace calls must leave only the second call's content
// recoverable.
func TestArgsStoreReplaceTwiceOnlyLastRecoverable(t *testing.T) {
	store, _ := newTempStore(t)
	if err := store.Replace([]string{"--first", "--shared"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Replace([]string{"--second"}); err != nil {
		t.Fatal(err)
	}
	err, flags := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(flags) != 1 || flags[0] != "--second" {
		t.Fatalf("flags after two Replace calls = %v, want [--second]", flags)
	}
}

// Replace over a missing file behaves like a plain write of its flags.
func TestArgsStoreReplaceOnMissingFile(t *testing.T) {
	store, _ := newTempStore(t)
	if err := store.Replace([]string{"--fresh"}); err != nil {
		t.Fatal(err)
	}
	err, flags := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(flags) != 1 || flags[0] != "--fresh" {
		t.Fatalf("flags = %v, want [--fresh]", flags)
	}
}

// Replacing with no flags must leave no recoverable content: the previous
// content disappears even when the replacement is empty.
func TestArgsStoreReplaceEmptyClearsPreviousContent(t *testing.T) {
	store, _ := newTempStore(t)
	if err := store.Store([]string{"--a"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Replace(nil); err != nil {
		t.Fatal(err)
	}
	err, flags := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(flags) != 0 {
		t.Fatalf("flags after Replace(nil) = %v, want none", flags)
	}
}

// After Store the directory must hold no leftover "*.tmp" file.
func TestArgsStoreNoTmpFilesAfterStore(t *testing.T) {
	store, path := newTempStore(t)
	if err := store.Store([]string{"--a", "--b"}); err != nil {
		t.Fatal(err)
	}
	assertNoTempFiles(t, filepath.Dir(path))
}

// After Replace the directory must hold no leftover "*.tmp" file.
func TestArgsStoreNoTmpFilesAfterReplace(t *testing.T) {
	store, path := newTempStore(t)
	if err := store.Store([]string{"--a"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Replace([]string{"--b"}); err != nil {
		t.Fatal(err)
	}
	assertNoTempFiles(t, filepath.Dir(path))
}

// Two independent instances over the same path must not lose flags when they
// Store concurrently: the lock must cover the whole read-modify-write cycle, so
// both flags survive and the file still parses with Load.
func TestArgsStoreConcurrentStoreTwoInstancesNoLostFlags(t *testing.T) {
	path := filepath.Join(t.TempDir(), "args.txt")
	storeA := NewArgsStore(path)
	storeB := NewArgsStore(path)
	const iterations = 10
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for range iterations {
			if err := storeA.Store([]string{"--from-a"}); err != nil {
				t.Errorf("storeA: %v", err)
				return
			}
		}
	}()
	go func() {
		defer wg.Done()
		for range iterations {
			if err := storeB.Store([]string{"--from-b"}); err != nil {
				t.Errorf("storeB: %v", err)
				return
			}
		}
	}()
	wg.Wait()
	err, flags := storeA.Load()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"--from-a": true, "--from-b": true}
	if len(flags) != len(want) {
		t.Fatalf("concurrent stores lost flags: %v, want exactly %v", flags, want)
	}
	for _, f := range flags {
		if !want[f] {
			t.Fatalf("unexpected flag %q in %v", f, flags)
		}
	}
	assertNoTempFiles(t, filepath.Dir(path))
}
