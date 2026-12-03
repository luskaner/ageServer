// Package fsutil writes the assistant's files without leaving half-written
// state behind.
//
// Every file is written to a sibling temporary and renamed into place, so an
// interrupted run leaves either the old file or the new one. Files that are
// about to be replaced are first copied to a timestamped backup: a single
// `.bak` would be overwritten by the next run and lose the original.
package fsutil

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// BackupSuffix is the timestamp layout appended to a backed-up file.
const BackupSuffix = "20060102-150405"

// Timestamp returns the stamp a backup name uses.
func Timestamp(now time.Time) string {
	return now.Format(BackupSuffix)
}

// WriteFileAtomic writes content to path through a temporary file.
func WriteFileAtomic(path string, content []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(path), err)
	}
	temp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp*")
	if err != nil {
		return fmt.Errorf("create temporary for %s: %w", path, err)
	}
	name := temp.Name()
	cleanup := func() { _ = os.Remove(name) }
	if _, err := temp.Write(content); err != nil {
		_ = temp.Close()
		cleanup()
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := temp.Chmod(perm); err != nil {
		_ = temp.Close()
		cleanup()
		return fmt.Errorf("set permissions on %s: %w", path, err)
	}
	if err := temp.Close(); err != nil {
		cleanup()
		return fmt.Errorf("close %s: %w", path, err)
	}
	if err := os.Rename(name, path); err != nil {
		cleanup()
		return fmt.Errorf("replace %s: %w", path, err)
	}
	return nil
}

// CopyFileAtomic copies src to dst through a temporary file.
func CopyFileAtomic(src string, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("open %s: %w", src, err)
	}
	defer func() { _ = in.Close() }()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(dst), err)
	}
	temp, err := os.CreateTemp(filepath.Dir(dst), "."+filepath.Base(dst)+".tmp*")
	if err != nil {
		return fmt.Errorf("create temporary for %s: %w", dst, err)
	}
	name := temp.Name()
	cleanup := func() { _ = os.Remove(name) }
	if _, err := io.Copy(temp, in); err != nil {
		_ = temp.Close()
		cleanup()
		return fmt.Errorf("copy %s to %s: %w", src, dst, err)
	}
	if err := temp.Close(); err != nil {
		cleanup()
		return fmt.Errorf("close %s: %w", dst, err)
	}
	if err := os.Rename(name, dst); err != nil {
		cleanup()
		return fmt.Errorf("replace %s: %w", dst, err)
	}
	return nil
}

// Backup copies an existing file to `<path>.<stamp>.bak` and returns the
// backup's path. A path that does not exist is not an error: there is nothing
// to lose.
func Backup(path string, stamp string) (string, error) {
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", fmt.Errorf("stat %s: %w", path, err)
	}
	target := path + "." + stamp + ".bak"
	if err := CopyFileAtomic(path, target); err != nil {
		return "", err
	}
	return target, nil
}
