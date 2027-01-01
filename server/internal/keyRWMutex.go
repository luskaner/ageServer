package internal

import "sync"

// keyLock is one per-key mutex plus the number of goroutines that hold it or
// are waiting on it. The reference count lets KeyRWMutex evict entries that
// are no longer in use (GHSA-gvf5-63fm-9mhw: the map previously retained every
// key ever locked, so client-supplied keys grew it without bound).
type keyLock struct {
	mu   sync.RWMutex
	refs int
}

type KeyRWMutex[K comparable] struct {
	mu      sync.Mutex
	mutexes map[K]*keyLock
}

func NewKeyRWMutex[K comparable]() *KeyRWMutex[K] {
	return &KeyRWMutex[K]{
		mutexes: make(map[K]*keyLock),
	}
}

// acquire returns the per-key lock with its reference count already
// incremented, so the entry cannot be evicted while the caller uses it.
func (kl *KeyRWMutex[K]) acquire(key K) *keyLock {
	kl.mu.Lock()
	defer kl.mu.Unlock()
	entry, ok := kl.mutexes[key]
	if !ok {
		entry = &keyLock{}
		kl.mutexes[key] = entry
	}
	entry.refs++
	return entry
}

// release drops one reference and evicts the entry when none remain. The
// pointer check keeps the delete honest if the map ever holds a newer entry
// for the same key.
func (kl *KeyRWMutex[K]) release(key K, entry *keyLock) {
	kl.mu.Lock()
	defer kl.mu.Unlock()
	entry.refs--
	if entry.refs == 0 && kl.mutexes[key] == entry {
		delete(kl.mutexes, key)
	}
}

// lookup returns the entry for key, if present. Callers must already hold a
// reference on it (from acquire), which guarantees it cannot be evicted
// between this lookup and their release.
func (kl *KeyRWMutex[K]) lookup(key K) (*keyLock, bool) {
	kl.mu.Lock()
	defer kl.mu.Unlock()
	entry, ok := kl.mutexes[key]
	return entry, ok
}

func (kl *KeyRWMutex[K]) Lock(key K) {
	entry := kl.acquire(key)
	entry.mu.Lock()
}

func (kl *KeyRWMutex[K]) RLock(key K) {
	entry := kl.acquire(key)
	entry.mu.RLock()
}

func (kl *KeyRWMutex[K]) Unlock(key K) {
	entry, ok := kl.lookup(key)
	if !ok {
		return
	}
	entry.mu.Unlock()
	kl.release(key, entry)
}

func (kl *KeyRWMutex[K]) RUnlock(key K) {
	entry, ok := kl.lookup(key)
	if !ok {
		return
	}
	entry.mu.RUnlock()
	kl.release(key, entry)
}
