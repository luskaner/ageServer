// Package journal implements the durable record of the configuration changes
// applied by the launcher.
//
// The journal is a single JSON file per user holding one entry per change.
// Callers append an entry as StatePending BEFORE executing the change and
// promote it to StateApplied afterwards, so an interrupted run leaves a
// pending entry behind that the next revert (which treats pending and applied
// entries alike) can undo.
//
// Every mutation is a read-modify-write cycle performed under a cross-process
// lock (common/fileLock, the same primitive common/hosts uses for the hosts
// file) and published with an atomic rename, so a crash can never leave a
// half-written journal behind and concurrent writers never lose entries.
//
// The journal file itself is never held open by this package: on Windows a file
// that is open (or locked) cannot be replaced by os.Rename, so the lock is
// taken on a sibling ".<name>.lock" file and both the read and the rename are
// retried a bounded number of times to ride out another writer.
//
// # Corrupt and oversized journals
//
// A journal that is not a journal (invalid JSON, an unknown version) and one
// that is over the limits of this package (maxJournalSize bytes,
// maxJournalEntries entries) are both reported as ErrCorrupt. Those limits are
// a deliberate fail-safe and they only protect the read side: a journal this
// package wrote stays far below them, so a file that exceeds them was not
// written by this package (or was tampered with) and nothing in it can be
// trusted. The consequence is on purpose that, until the file is dealt with,
// the journal stays unreadable: every operation reports the corruption, Append
// refuses to add to it, the setup applies no step ("nothing is applied without
// a record") and RequiresConfigRevert reports false, so nothing is silently
// applied on top of an unknown state.
//
// Nothing is lost by that, because both recovery paths work without the
// journal:
//
//   - Reverting keeps working. A journal that cannot be read makes
//     launcher-common's ConfigRevert fall back to its historical behaviour: one
//     --all revert per supported game, which asks for every change to be undone
//     rather than trusting what the journal says.
//   - Getting a journal back is a single file deletion: close the launcher and
//     remove the file returned by DefaultPath() (the one a Journal opened with
//     OpenAt holds). The next run starts a fresh, empty journal.
//
// The error returned when a limit is exceeded names the file and the limit it
// broke, and says so ("remove it to start a new journal"), so the message
// reaching the setup log is the instruction the user needs.
package journal

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/common/fileLock"
)

const (
	// currentVersion is the only on-disk format version this package understands.
	currentVersion = 1
	// defaultLockRetries and defaultLockRetryDelay bound every retry loop (lock
	// acquisition, read and rename): 5 attempts, 200ms apart.
	defaultLockRetries    = 5
	defaultLockRetryDelay = 200 * time.Millisecond
	// journalFileName is the file name DefaultPath uses.
	journalFileName = "config-journal.json"
	// lockFileSuffix is appended to the journal path to get the lock file.
	lockFileSuffix = ".lock"
	// tempFilePrefix and tempFileSuffix wrap the journal name to get the
	// temporary file used by the atomic write (".<name>.tmp").
	tempFilePrefix = "."
	tempFileSuffix = ".tmp"
	// journalFileMode is the mode of the files this package writes: the
	// temporary file of the atomic write and the lock file. It is owner-only
	// because the journal names every change applied to the machine (hosts
	// entries, certificates and the paths of the files written), which is
	// nobody else's business. The rename that publishes the journal keeps the
	// mode of the temporary file, so the journal ends up with the same one.
	journalFileMode = 0o600
	// dirMode is the mode of the directory holding the journal.
	dirMode = 0o755
	// maxJournalSize caps the size of the journal file this package accepts.
	// A journal is a few dozen small entries; a megabyte of them means the file
	// was not written by this package, so it is refused before being parsed
	// (and, more to the point, before being read into memory).
	//
	// The cap only protects the read side, and that is on purpose: a file over
	// it is reported as ErrCorrupt by every operation (Append included), the
	// setup then applies no step and RequiresConfigRevert reports false, so
	// nothing is applied on top of a state nobody can read. Recovery needs no
	// code path of its own, because launcher-common's ConfigRevert falls back to
	// one --all revert per supported game when the journal is unreadable, and a
	// journal is restored by deleting the file (DefaultPath(), or the one OpenAt
	// was given) with the launcher closed.
	maxJournalSize = 1 << 20 // 1 MiB
	// maxJournalEntries caps the number of entries a journal may hold, which
	// bounds the work of every operation that walks them.
	//
	// Like maxJournalSize it only guards the read side: a journal over it is
	// ErrCorrupt for every operation, the setup applies nothing ("nothing is
	// applied without a record") and RequiresConfigRevert reports false, which is
	// the safe direction. The revert still works through ConfigRevert's --all
	// fallback per supported game, and a new journal starts by deleting the file
	// (DefaultPath(), or the one OpenAt was given) with the launcher closed.
	maxJournalEntries = 1000
)

// Param keys of a journal entry, as the setup writes them.
//
// They are written by launcher-config (internal/cmd/setUp.go, the only writer of
// the journal) and read by launcher-common (configRevert.go), so both sides have
// to name the same key for the same thing:
//
//	ParamDataPath (metadata, profiles)
//	ParamGamePath (gameCACert)
//	ParamPath     (hostFile, certFile, apiCertFile, sigKeyFile)
//
// The four file kinds share one key on purpose: what they record is "this run
// wrote this file", so the path is the whole fact. Sharing the constants rather
// than repeating the literals is what keeps the two sides in step: a key that
// does not match reads as an empty value, which silently drops the flag that
// deletes the file and leaves its entry claiming the change was undone.
//
// The values are part of the on-disk format: changing one invalidates the
// journals already written.
const (
	// ParamDataPath is the param holding a game's data path.
	ParamDataPath = "dataPath"
	// ParamGamePath is the param holding a game's installation path.
	ParamGamePath = "gamePath"
	// ParamPath is the param holding the path of a file the run wrote.
	ParamPath = "path"
)

// ErrCorrupt is returned (wrapped, so errors.Is works) when the journal file
// exists but cannot be understood: invalid JSON, an unknown version, or a file
// over maxJournalSize/maxJournalEntries. The wrap names the offending file and,
// when a cap was exceeded, the cap and what to do about it; undo it by deleting
// that file with the launcher closed (see the package doc for why that is safe).
var ErrCorrupt = errors.New("journal: corrupt journal file")

// userConfigDirFn is the seam tests use to avoid the real user directory.
// DefaultPath calls it on every invocation.
var userConfigDirFn = os.UserConfigDir

// Kind identifies the configuration change an entry tracks.
type Kind string

const (
	KindHosts       Kind = "hosts"
	KindLocalCert   Kind = "localCert"
	KindUserCert    Kind = "userCert"
	KindMetadata    Kind = "metadata"
	KindProfiles    Kind = "profiles"
	KindGameCACert  Kind = "gameCACert"
	KindHostFile    Kind = "hostFile"
	KindCertFile    Kind = "certFile"
	KindApiCertFile Kind = "apiCertFile"
	KindSigKeyFile  Kind = "sigKeyFile"
)

// State is how far a change got: pending means "maybe applied" (it is treated
// as applied when undoing), applied means it definitely was.
type State string

const (
	StatePending State = "pending"
	StateApplied State = "applied"
)

// Entry is one journaled change.
type Entry struct {
	Kind      Kind              `json:"kind"`
	GameId    string            `json:"gameId"`
	Params    map[string]string `json:"params,omitempty"`
	State     State             `json:"state"`
	UpdatedAt time.Time         `json:"updatedAt"`
}

// Key identifies an entry: kind, game and params with the param names sorted
// alphabetically, so two entries with the same params map in a different
// insertion order share the key.
func (e Entry) Key() string {
	params := make([]string, 0, len(e.Params))
	for _, name := range slices.Sorted(maps.Keys(e.Params)) {
		params = append(params, name+"="+e.Params[name])
	}
	return string(e.Kind) + "|" + e.GameId + "|" + strings.Join(params, ",")
}

// diskFile is the on-disk representation: {"version":1,"entries":[...]}.
type diskFile struct {
	Version int     `json:"version"`
	Entries []Entry `json:"entries"`
}

// Journal is a handle on one journal file. It caches nothing: the file is
// loaded (and validated) on every operation, so a corrupt journal is reported
// by whichever call reads it and concurrent processes never see stale state.
type Journal struct {
	path           string
	lockRetries    int
	lockRetryDelay time.Duration
}

// DefaultPath returns the journal path of the current user, falling back to the
// temporary directory when the user config directory cannot be determined.
func DefaultPath() string {
	if dir, err := userConfigDirFn(); err == nil && dir != "" {
		return filepath.Join(dir, common.Name, journalFileName)
	}
	return filepath.Join(os.TempDir(), common.Name+"-"+journalFileName)
}

// Open opens the journal of the current user (see DefaultPath).
func Open() (*Journal, error) {
	return OpenAt(DefaultPath())
}

// OpenAt opens the journal stored at path. A missing file is not an error: it
// simply has no entries.
func OpenAt(path string) (*Journal, error) {
	if path == "" {
		return nil, errors.New("journal: empty journal path")
	}
	return &Journal{
		path:           path,
		lockRetries:    defaultLockRetries,
		lockRetryDelay: defaultLockRetryDelay,
	}, nil
}

// Append records entry. Entries are deduplicated by Entry.Key: re-appending the
// same key does not duplicate it, and re-appending it with StateApplied
// promotes an existing StatePending entry (a pending entry never downgrades an
// applied one). Distinct keys accumulate.
func (j *Journal) Append(entry Entry) error {
	if entry.UpdatedAt.IsZero() {
		entry.UpdatedAt = time.Now()
	}
	key := entry.Key()
	return j.withLock(func() error {
		entries, err := j.load()
		if err != nil {
			return err
		}
		changed := false
		found := false
		for i := range entries {
			if entries[i].Key() != key {
				continue
			}
			found = true
			if entry.State == StateApplied && entries[i].State != StateApplied {
				entries[i].State = StateApplied
				entries[i].UpdatedAt = entry.UpdatedAt
				changed = true
			}
			break
		}
		if !found {
			entries = append(entries, entry)
			changed = true
		}
		if !changed {
			return nil
		}
		return j.write(entries)
	})
}

// MarkApplied promotes the entry with the given key to StateApplied. An unknown
// key is a no-op.
func (j *Journal) MarkApplied(key string) error {
	return j.withLock(func() error {
		entries, err := j.load()
		if err != nil {
			return err
		}
		for i := range entries {
			if entries[i].Key() != key {
				continue
			}
			if entries[i].State == StateApplied {
				return nil
			}
			entries[i].State = StateApplied
			entries[i].UpdatedAt = time.Now()
			return j.write(entries)
		}
		return nil
	})
}

// Remove deletes the entries of gameId whose kind is one of kinds. An empty
// gameId (or an empty kinds list) removes nothing.
func (j *Journal) Remove(gameId string, kinds ...Kind) error {
	if gameId == "" || len(kinds) == 0 {
		return nil
	}
	return j.withLock(func() error {
		entries, err := j.load()
		if err != nil {
			return err
		}
		kept := make([]Entry, 0, len(entries))
		removed := false
		for _, entry := range entries {
			if entry.GameId == gameId && slices.Contains(kinds, entry.Kind) {
				removed = true
				continue
			}
			kept = append(kept, entry)
		}
		if !removed {
			return nil
		}
		return j.write(kept)
	})
}

// Undoable returns the entries that may still need undoing (both pending and
// applied ones). An empty gameId returns the entries of every game.
func (j *Journal) Undoable(gameId string) ([]Entry, error) {
	entries, err := j.load()
	if err != nil {
		return nil, err
	}
	undoable := make([]Entry, 0, len(entries))
	for _, entry := range entries {
		if gameId != "" && entry.GameId != gameId {
			continue
		}
		undoable = append(undoable, entry)
	}
	return undoable, nil
}

// Any reports whether the journal holds any entry.
func (j *Journal) Any() (bool, error) {
	entries, err := j.load()
	if err != nil {
		return false, err
	}
	return len(entries) > 0, nil
}

// load reads and validates the journal. A missing or empty file yields no
// entries and no error; anything unparsable, of an unknown version, larger than
// maxJournalSize or holding more than maxJournalEntries entries yields an error
// wrapping ErrCorrupt.
//
// Going over a cap is not recoverable from inside this package on purpose: the
// journal then stays unreadable for every operation instead of being trimmed or
// ignored, so nothing is applied on top of a state that cannot be read. The
// error names the file and the cap, and the recovery is the documented one: the
// revert falls back to one --all per supported game when the journal cannot be
// read, and deleting the file (DefaultPath(), or the one OpenAt was given) with
// the launcher closed starts a new journal.
func (j *Journal) load() ([]Entry, error) {
	data, err := j.read()
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return []Entry{}, nil
	}
	var disk diskFile
	if err = json.Unmarshal(data, &disk); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrCorrupt, err)
	}
	if disk.Version != currentVersion {
		return nil, fmt.Errorf("%w: unsupported version %d", ErrCorrupt, disk.Version)
	}
	if disk.Entries == nil {
		return []Entry{}, nil
	}
	if len(disk.Entries) > maxJournalEntries {
		return nil, fmt.Errorf("%w: %q holds more than %d entries, the limit of this journal; remove it to start a new journal", ErrCorrupt, j.path, maxJournalEntries)
	}
	return disk.Entries, nil
}

// read returns the journal contents, retrying while another process replaces
// the file (on Windows an open file cannot be replaced, so a reader can make a
// concurrent rename fail with a sharing violation, and vice versa).
func (j *Journal) read() ([]byte, error) {
	var err error
	for attempt := range j.retries() {
		if attempt > 0 {
			j.wait()
		}
		var data []byte
		data, err = readCapped(j.path)
		if err == nil {
			return data, nil
		}
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		if errors.Is(err, ErrCorrupt) {
			// Nothing to retry: the file is there and it is not a journal.
			return nil, err
		}
	}
	return nil, fmt.Errorf("journal: failed to read %q: %w", j.path, err)
}

// readCapped returns the contents of path, refusing a file over maxJournalSize.
//
// The size is checked twice: before reading, so a file that grew to something
// absurd is not read into memory at all, and after, so a file that grew past the
// limit between the two calls is still refused. Either way the answer is
// ErrCorrupt: a journal that big was not written by this package. Both messages
// name the file, the limit and the way out (remove it to start a new journal),
// because the cap leaves the journal unreadable until the file is deleted.
func readCapped(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Size() > maxJournalSize {
		return nil, fmt.Errorf("%w: %q holds %d bytes, over the limit of %d bytes; remove it to start a new journal", ErrCorrupt, path, info.Size(), maxJournalSize)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) > maxJournalSize {
		return nil, fmt.Errorf("%w: %q grew over the limit of %d bytes while reading it; remove it to start a new journal", ErrCorrupt, path, maxJournalSize)
	}
	return data, nil
}

// write publishes entries atomically: a temporary ".<name>.tmp" file in the same
// directory is written, synced and renamed over the journal. The temporary file
// never survives the call.
func (j *Journal) write(entries []Entry) error {
	dir := filepath.Dir(j.path)
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return fmt.Errorf("journal: failed to create directory %q: %w", dir, err)
	}
	if entries == nil {
		entries = []Entry{}
	}
	data, err := json.MarshalIndent(diskFile{Version: currentVersion, Entries: entries}, "", "  ")
	if err != nil {
		return fmt.Errorf("journal: failed to encode entries: %w", err)
	}
	data = append(data, '\n')
	tmpPath := filepath.Join(dir, tempFilePrefix+filepath.Base(j.path)+tempFileSuffix)
	if err = writeFileSync(tmpPath, data); err != nil {
		return err
	}
	if err = j.replace(tmpPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

// writeFileSync creates path with data and flushes it to disk, removing the file
// again on failure.
//
// The file is created exclusively and owner-only. Exclusively, so an existing
// file is never silently truncated and overwritten by content meant for a new
// one; the only file that may be in the way is the one a crashed run left behind,
// and it is removed beforehand by removeStaleTemp (which checks that it really is
// our temporary file). Owner-only, so the journal - which names the changes
// applied to the machine - is not readable by every user of the machine; the
// rename that publishes it keeps this mode.
func writeFileSync(path string, data []byte) error {
	if err := removeStaleTemp(path); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, journalFileMode)
	if err != nil {
		return fmt.Errorf("journal: failed to create temporary file %q: %w", path, err)
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(path)
		return fmt.Errorf("journal: failed to write temporary file %q: %w", path, err)
	}
	return nil
}

// removeStaleTemp deletes the temporary file a crashed run may have left at path.
//
// Only a regular file is removed: anything else (a directory, a symbolic link,
// a device) is not something this package wrote, so it is reported instead of
// deleted, which is what keeps the exclusive creation from being turned into an
// "overwrite whatever is there".
func removeStaleTemp(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("journal: failed to inspect temporary file %q: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("journal: refusing to reuse %q: it is not a regular file", path)
	}
	if err = os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("journal: failed to remove stale temporary file %q: %w", path, err)
	}
	return nil
}

// replace renames tmpPath over the journal path, retrying a bounded number of
// times because another process reading the journal can make the rename fail on
// Windows.
func (j *Journal) replace(tmpPath string) error {
	var err error
	for attempt := range j.retries() {
		if attempt > 0 {
			j.wait()
		}
		if err = os.Rename(tmpPath, j.path); err == nil {
			return nil
		}
	}
	return fmt.Errorf("journal: failed to replace %q: %w", j.path, err)
}

// withLock runs fn holding the in-process mutex and the cross-process lock.
func (j *Journal) withLock(fn func() error) error {
	unlock, err := j.lock()
	if err != nil {
		return err
	}
	defer unlock()
	return fn()
}

// lock acquires the per-path in-process mutex and then the cross-process lock.
// The returned function releases both.
func (j *Journal) lock() (func(), error) {
	dir := filepath.Dir(j.path)
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return nil, fmt.Errorf("journal: failed to create directory %q: %w", dir, err)
	}
	// Goroutines of this process are serialized first: on Windows the OS file
	// locks are process scoped, so two handles of the same process do not
	// exclude each other there.
	mutex := mutexForPath(j.path)
	mutex.Lock()
	lockPath := j.path + lockFileSuffix
	var err error
	for attempt := range j.retries() {
		if attempt > 0 {
			j.wait()
		}
		var f *os.File
		// The lock file is created owner-only as well: it carries no data, but
		// it lives next to the journal and is nobody else's to write either.
		f, err = os.OpenFile(lockPath, os.O_RDWR|os.O_CREATE, journalFileMode)
		if err != nil {
			// Opening failed for a reason retrying will not fix.
			break
		}
		// An existing lock file keeps the mode it was created with, so a file
		// left at 0o644 by an older version is tightened here. Failing to do so
		// is not a reason to fail the operation: the lock is what matters.
		_ = f.Chmod(journalFileMode)
		lock := &fileLock.Lock{}
		if err = lock.Lock(f); err == nil {
			return func() {
				_ = lock.Unlock()
				mutex.Unlock()
			}, nil
		}
		// fileLock closes the file itself when locking fails.
	}
	mutex.Unlock()
	if err == nil {
		err = errors.New("no lock attempt was made")
	}
	return nil, fmt.Errorf("journal: failed to lock %q: %w", lockPath, err)
}

// retries is the number of attempts of the retry loops (at least one).
func (j *Journal) retries() int {
	if j.lockRetries < 1 {
		return 1
	}
	return j.lockRetries
}

// wait sleeps between two attempts.
func (j *Journal) wait() {
	if j.lockRetryDelay > 0 {
		time.Sleep(j.lockRetryDelay)
	}
}

// pathMutexes holds one mutex per journal path, shared by every Journal of this
// process so two instances over the same file cannot interleave their
// read-modify-write cycles.
var pathMutexes = struct {
	mutex  sync.Mutex
	byPath map[string]*sync.Mutex
}{byPath: map[string]*sync.Mutex{}}

// mutexForPath returns the process-wide mutex of path.
func mutexForPath(path string) *sync.Mutex {
	key := filepath.Clean(path)
	pathMutexes.mutex.Lock()
	defer pathMutexes.mutex.Unlock()
	if mutex, ok := pathMutexes.byPath[key]; ok {
		return mutex
	}
	mutex := &sync.Mutex{}
	pathMutexes.byPath[key] = mutex
	return mutex
}
