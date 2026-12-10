package launcher_common

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	mapset "github.com/deckarep/golang-set/v3"
	"github.com/luskaner/ageServer/common/fileLock"
)

const (
	argsStoreSep = "|"
	// argsStoreLockFileSuffix, argsStoreTempFilePrefix and
	// argsStoreTempFileSuffix build the sibling files of the store: the lock
	// file ("<name>.lock") and the temporary file of the atomic write
	// (".<name>.tmp").
	argsStoreLockFileSuffix = ".lock"
	argsStoreTempFilePrefix = "."
	argsStoreTempFileSuffix = ".tmp"
	// argsStoreRetries and argsStoreRetryDelay bound every retry loop (lock
	// acquisition and rename): 5 attempts, 200ms apart.
	argsStoreRetries    = 5
	argsStoreRetryDelay = 200 * time.Millisecond
)

// argsStoreByteToStringSlice splits stored content, dropping empty entries so
// empty files or leading/trailing separators never produce phantom flags.
func argsStoreByteToStringSlice(s []byte) []string {
	parts := strings.Split(string(s), argsStoreSep)
	flags := make([]string, 0, len(parts))
	for _, part := range parts {
		if part != "" {
			flags = append(flags, part)
		}
	}
	return flags
}

// ArgsStore is a set of argument flags persisted as a "|"-separated list.
//
// Every mutation is a read-modify-write cycle performed under the in-process
// mutex of the file path (so two stores of this process over the same file
// cannot interleave) and under a cross-process lock (common/fileLock, taken on
// a sibling "<name>.lock" file because on Windows a file that is open cannot be
// replaced by os.Rename), and it is published with an atomic rename of a
// temporary file living in the same directory. A crash can therefore never
// leave a half-written store behind and concurrent writers never lose flags.
type ArgsStore struct {
	filePath string
}

func NewArgsStore(filePath string) *ArgsStore {
	return &ArgsStore{
		filePath: filePath,
	}
}

func (s *ArgsStore) Load() (err error, flags []string) {
	var content []byte
	content, err = s.read()
	if err != nil {
		return
	}
	if len(content) == 0 {
		// An empty file (e.g. created but never written) must not yield a
		// phantom empty-string flag.
		return
	}
	flags = argsStoreByteToStringSlice(content)
	return
}

// Store merges flags into the stored ones: flags already present are not
// duplicated and an empty flag is ignored.
func (s *ArgsStore) Store(flags []string) error {
	return s.update(func(existingFlags []string) []string {
		flagsToSave := append(make([]string, 0, len(existingFlags)+len(flags)), existingFlags...)
		existing := mapset.NewSet[string](existingFlags...)
		for _, flag := range flags {
			if flag == "" || existing.ContainsOne(flag) {
				continue
			}
			flagsToSave = append(flagsToSave, flag)
			existing.Add(flag)
		}
		return flagsToSave
	})
}

// Replace overwrites the whole stored content: flags stored before are
// discarded (unlike Store, which merges) and duplicates within flags are
// collapsed. Replacing with no flags leaves the store empty, it is not a no-op.
func (s *ArgsStore) Replace(flags []string) error {
	return s.update(func([]string) []string {
		replacement := make([]string, 0, len(flags))
		existing := mapset.NewSet[string]()
		for _, flag := range flags {
			if flag == "" || existing.ContainsOne(flag) {
				continue
			}
			replacement = append(replacement, flag)
			existing.Add(flag)
		}
		return replacement
	})
}

func (s *ArgsStore) Delete() error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	if err = os.Remove(s.filePath); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// update runs the whole read-modify-write cycle: it loads the current flags,
// lets fn compute the new ones and publishes them atomically, holding the
// in-process mutex and the cross-process lock for the entire cycle.
func (s *ArgsStore) update(fn func(existingFlags []string) []string) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	var content []byte
	content, err = os.ReadFile(s.filePath)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		content = nil
	}
	flags := fn(argsStoreByteToStringSlice(content))
	return s.write(strings.Join(flags, argsStoreSep))
}

// read returns the stored content. A missing file yields no content and no
// error; the read is retried a bounded number of times because another process
// replacing the file can make it fail (on Windows an open file cannot be
// replaced, so a reader and the writer can exclude each other).
func (s *ArgsStore) read() ([]byte, error) {
	mutex := argsStoreMutex(s.filePath)
	mutex.RLock()
	defer mutex.RUnlock()
	var err error
	for attempt := range argsStoreRetries {
		if attempt > 0 {
			time.Sleep(argsStoreRetryDelay)
		}
		var content []byte
		content, err = os.ReadFile(s.filePath)
		if err == nil {
			return content, nil
		}
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
	}
	return nil, err
}

// write publishes content atomically: a temporary ".<name>.tmp" file in the
// same directory is written, synced and renamed over the store. The temporary
// file never survives the call.
func (s *ArgsStore) write(content string) error {
	dir := filepath.Dir(s.filePath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmpPath := filepath.Join(dir, argsStoreTempFilePrefix+filepath.Base(s.filePath)+argsStoreTempFileSuffix)
	if err := argsStoreWriteFileSync(tmpPath, []byte(content)); err != nil {
		return err
	}
	if err := s.rename(tmpPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

// argsStoreWriteFileSync creates path with data and flushes it to disk,
// removing the file again on failure.
func argsStoreWriteFileSync(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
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
	}
	return err
}

// rename renames tmpPath over the store path, retrying a bounded number of
// times because another process reading the store can make the rename fail on
// Windows.
func (s *ArgsStore) rename(tmpPath string) error {
	var err error
	for attempt := range argsStoreRetries {
		if attempt > 0 {
			time.Sleep(argsStoreRetryDelay)
		}
		if err = os.Rename(tmpPath, s.filePath); err == nil {
			return nil
		}
	}
	return err
}

// lock acquires the per-path in-process mutex and then the cross-process lock.
// The returned function releases both.
func (s *ArgsStore) lock() (func(), error) {
	dir := filepath.Dir(s.filePath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	// Goroutines of this process are serialized first: on Windows the OS file
	// locks are process scoped, so two handles of the same process do not
	// exclude each other there.
	mutex := argsStoreMutex(s.filePath)
	mutex.Lock()
	lockPath := s.filePath + argsStoreLockFileSuffix
	var err error
	for attempt := range argsStoreRetries {
		if attempt > 0 {
			time.Sleep(argsStoreRetryDelay)
		}
		var f *os.File
		f, err = os.OpenFile(lockPath, os.O_RDWR|os.O_CREATE, 0o644)
		if err != nil {
			// Opening failed for a reason retrying will not fix.
			break
		}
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
	return nil, err
}

// argsStoreMutexes holds one mutex per store path, shared by every ArgsStore of
// this process so two instances over the same file cannot interleave their
// operations.
var argsStoreMutexes = struct {
	mutex  sync.Mutex
	byPath map[string]*sync.RWMutex
}{byPath: map[string]*sync.RWMutex{}}

// argsStoreMutex returns the process-wide mutex of path.
func argsStoreMutex(path string) *sync.RWMutex {
	key := filepath.Clean(path)
	argsStoreMutexes.mutex.Lock()
	defer argsStoreMutexes.mutex.Unlock()
	if mutex, ok := argsStoreMutexes.byPath[key]; ok {
		return mutex
	}
	mutex := &sync.RWMutex{}
	argsStoreMutexes.byPath[key] = mutex
	return mutex
}
