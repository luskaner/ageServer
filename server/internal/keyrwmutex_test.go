package internal

import (
	"sync"
	"testing"
)

// Regression: getOrCreateLock had a TOCTOU race — two goroutines could create
// separate mutexes for the same key, breaking mutual exclusion.
func TestKeyRWMutexConcurrentSameKey(t *testing.T) {
	kl := NewKeyRWMutex[string]()
	const goroutines = 50
	const iterations = 100

	var wg sync.WaitGroup
	var mu sync.Mutex // Protects the counter itself
	counter := 0

	for range goroutines {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range iterations {
				kl.Lock("shared-key")
				mu.Lock()
				counter++
				mu.Unlock()
				kl.Unlock("shared-key")
			}
		}()
	}
	wg.Wait()

	if counter != goroutines*iterations {
		t.Fatalf("counter = %d, want %d (mutual exclusion broken)", counter, goroutines*iterations)
	}
}

func TestKeyRWMutexDifferentKeysIndependent(t *testing.T) {
	kl := NewKeyRWMutex[string]()
	kl.Lock("a")
	kl.Lock("b") // Must not block (different key)
	kl.Unlock("b")
	kl.Unlock("a")
}

func TestKeyRWMutexSequentialLockUnlock(t *testing.T) {
	kl := NewKeyRWMutex[int]()
	kl.Lock(42)
	kl.Unlock(42)
	// Re-lock after unlock must work (not deadlock).
	kl.Lock(42)
	kl.Unlock(42)
}

// GHSA-gvf5-63fm-9mhw: entries are evicted once no goroutine holds or waits
// on them, so client-supplied keys cannot grow the map without bound.
func TestKeyRWMutexEvictsUnusedEntries(t *testing.T) {
	kl := NewKeyRWMutex[int]()
	for i := range 1000 {
		kl.Lock(i)
		kl.Unlock(i)
	}
	kl.mu.Lock()
	remaining := len(kl.mutexes)
	kl.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("mutexes = %d after all unlocks, want 0 (entries not evicted)", remaining)
	}
}

// An entry must survive while a goroutine holds it, even if every other
// goroutine has released: eviction may only happen at zero references.
func TestKeyRWMutexKeepsHeldEntry(t *testing.T) {
	kl := NewKeyRWMutex[string]()
	kl.Lock("held")
	kl.Lock("other")
	kl.Unlock("other")
	kl.mu.Lock()
	_, heldPresent := kl.mutexes["held"]
	_, otherPresent := kl.mutexes["other"]
	kl.mu.Unlock()
	if !heldPresent {
		t.Fatal("held entry was evicted while still locked")
	}
	if otherPresent {
		t.Fatal("released entry was not evicted")
	}
	kl.Unlock("held")
}
