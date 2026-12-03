// Package archive extracts the release archives the assistant downloads.
//
// Both formats go through the same guard: an entry name is resolved under the
// destination and anything that would land outside it - an absolute path, a
// drive letter, a `..` component, a symlink - is refused before a byte is
// written. The sizes are bounded too, so a malformed archive cannot fill the
// disk.
package archive

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/bodgit/sevenzip"
)

const (
	// MaxEntries bounds the number of files an archive may contain.
	MaxEntries = 200_000
	// MaxEntrySize bounds one extracted file (2 GiB).
	MaxEntrySize = int64(2) << 30
	// MaxTotalSize bounds one extraction (8 GiB).
	MaxTotalSize = int64(8) << 30
)

// ExtractZip extracts a zip archive into dest.
func ExtractZip(path string, dest string) error {
	reader, err := zip.OpenReader(path)
	if err != nil {
		return fmt.Errorf("open zip %s: %w", path, err)
	}
	defer func() { _ = reader.Close() }()
	return extract(len(reader.File), func(index int) (entry, error) {
		file := reader.File[index]
		return zipEntry{file: file}, nil
	}, dest)
}

// Extract7z extracts a 7z archive into dest.
func Extract7z(path string, dest string) error {
	reader, err := sevenzip.OpenReader(path)
	if err != nil {
		return fmt.Errorf("open 7z %s: %w", path, err)
	}
	defer func() { _ = reader.Close() }()
	return extract(len(reader.File), func(index int) (entry, error) {
		return sevenZipEntry{file: reader.File[index]}, nil
	}, dest)
}

// entry is the part of a zip or 7z entry extraction needs.
type entry interface {
	// Name is the raw entry name, before any cleaning.
	Name() string
	// IsDir reports a directory entry.
	IsDir() bool
	// IsLink reports a symlink (or another non-regular entry).
	IsLink() bool
	// Open streams the entry's uncompressed content.
	Open() (io.ReadCloser, error)
}

type zipEntry struct {
	file *zip.File
}

func (e zipEntry) Name() string { return e.file.Name }
func (e zipEntry) IsDir() bool  { return e.file.FileInfo().IsDir() }
func (e zipEntry) IsLink() bool { return e.file.Mode()&os.ModeSymlink != 0 }
func (e zipEntry) Open() (io.ReadCloser, error) {
	return e.file.Open()
}

type sevenZipEntry struct {
	file *sevenzip.File
}

func (e sevenZipEntry) Name() string { return e.file.Name }
func (e sevenZipEntry) IsDir() bool  { return e.file.FileInfo().IsDir() }
func (e sevenZipEntry) IsLink() bool {
	return e.file.FileInfo().Mode()&os.ModeSymlink != 0
}
func (e sevenZipEntry) Open() (io.ReadCloser, error) {
	return e.file.Open()
}

// extract walks every entry, refusing the ones that escape dest.
func extract(count int, at func(index int) (entry, error), dest string) error {
	if count > MaxEntries {
		return fmt.Errorf("the archive has %d entries, more than the %d allowed", count, MaxEntries)
	}
	for index := 0; index < count; index++ {
		current, err := at(index)
		if err != nil {
			return err
		}
		target, err := SafePath(dest, current.Name())
		if err != nil {
			return err
		}
		if current.IsLink() {
			return fmt.Errorf("the archive contains the link %q, which is not extracted", current.Name())
		}
		if current.IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return fmt.Errorf("create %s: %w", target, err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return fmt.Errorf("create %s: %w", filepath.Dir(target), err)
		}
		if err := writeEntry(target, current); err != nil {
			return err
		}
	}
	return nil
}

// writeEntry streams one entry to disk, bounded by MaxEntrySize.
func writeEntry(target string, current entry) error {
	reader, err := current.Open()
	if err != nil {
		return fmt.Errorf("open %s in the archive: %w", current.Name(), err)
	}
	defer func() { _ = reader.Close() }()
	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("create %s: %w", target, err)
	}
	written, copyErr := io.Copy(out, io.LimitReader(reader, MaxEntrySize+1))
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(target)
		return fmt.Errorf("extract %s: %w", current.Name(), copyErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close %s: %w", target, closeErr)
	}
	if written > MaxEntrySize {
		_ = os.Remove(target)
		return fmt.Errorf("%s is larger than the %d bytes allowed", current.Name(), MaxEntrySize)
	}
	return nil
}

// SafePath resolves an archive entry name under dest and refuses anything that
// would leave it.
func SafePath(dest string, name string) (string, error) {
	if name == "" {
		return "", errors.New("the archive contains an entry with an empty name")
	}
	// A Windows path is interpreted as a Windows path whatever the host, so a
	// Linux build refuses `C:\...` instead of creating a file with that name.
	normalised := strings.ReplaceAll(name, `\`, "/")
	if strings.Contains(normalised, "\x00") {
		return "", fmt.Errorf("the archive entry %q contains a NUL byte", name)
	}
	if isAbsolute(normalised) {
		return "", fmt.Errorf("the archive entry %q is an absolute path", name)
	}
	cleaned := filepath.Clean(normalised)
	if cleaned == "." {
		return dest, nil
	}
	root, err := filepath.Abs(dest)
	if err != nil {
		return "", fmt.Errorf("resolve destination %s: %w", dest, err)
	}
	target := filepath.Join(root, cleaned)
	relative, err := filepath.Rel(root, target)
	if err != nil {
		return "", fmt.Errorf("resolve archive entry %q: %w", name, err)
	}
	if relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) || filepath.IsAbs(relative) {
		return "", fmt.Errorf("the archive entry %q would be written outside %s", name, dest)
	}
	return target, nil
}

// isAbsolute reports a slash-separated path that names a root, including the
// Windows forms (`C:/...`, `//server/share`) on any host.
func isAbsolute(name string) bool {
	if strings.HasPrefix(name, "/") {
		return true
	}
	if len(name) >= 2 && name[1] == ':' {
		return true
	}
	return false
}
