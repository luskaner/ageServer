package tomledit

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// WriteFile replaces an existing document through a temporary file in the same
// directory. The original is kept as a backup while the rename happens and is
// restored if the rename fails; its permissions are preserved.
func WriteFile(path string, content []byte) error {
	fileInfo, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("stat configuration file: %w", err)
	}
	temporaryPath, err := createTemporary(directoryOf(path), content, fileInfo.Mode().Perm())
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(temporaryPath) }()

	return replaceFile(path, temporaryPath)
}

// WriteNewFile creates a document without replacing an existing destination.
func WriteNewFile(path string, content []byte) error {
	directory := filepath.Dir(path)
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return fmt.Errorf("create configuration directory: %w", err)
	}
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("create configuration file: destination %q already exists", path)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("check configuration destination: %w", err)
	}
	temporaryPath, err := createTemporary(directory, content, 0o644)
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(temporaryPath) }()
	if err := os.Rename(temporaryPath, path); err != nil {
		return fmt.Errorf("create configuration file: %w", err)
	}
	return nil
}

// createTemporary writes content to a temporary file with the given permissions.
func createTemporary(directory string, content []byte, permissions os.FileMode) (string, error) {
	temporary, err := os.CreateTemp(directory, ".config.toml-*")
	if err != nil {
		return "", fmt.Errorf("create temporary configuration file: %w", err)
	}
	temporaryPath := temporary.Name()

	if err := temporary.Chmod(permissions); err != nil {
		_ = temporary.Close()
		_ = os.Remove(temporaryPath)
		return "", fmt.Errorf("set temporary configuration permissions: %w", err)
	}
	if _, err := temporary.Write(content); err != nil {
		_ = temporary.Close()
		_ = os.Remove(temporaryPath)
		return "", fmt.Errorf("write temporary configuration file: %w", err)
	}
	if err := temporary.Close(); err != nil {
		_ = os.Remove(temporaryPath)
		return "", fmt.Errorf("close temporary configuration file: %w", err)
	}
	return temporaryPath, nil
}

// replaceFile swaps the original with the temporary file and rolls back on failure.
func replaceFile(path string, temporaryPath string) error {
	backup, err := os.CreateTemp(directoryOf(path), ".config.toml-backup-*")
	if err != nil {
		return fmt.Errorf("create configuration backup: %w", err)
	}
	backupPath := backup.Name()
	if err := backup.Close(); err != nil {
		_ = os.Remove(backupPath)
		return fmt.Errorf("close configuration backup: %w", err)
	}
	if err := os.Remove(backupPath); err != nil {
		return fmt.Errorf("prepare configuration backup: %w", err)
	}
	defer func() { _ = os.Remove(backupPath) }()

	if err := os.Rename(path, backupPath); err != nil {
		return fmt.Errorf("create configuration backup: %w", err)
	}
	if err := os.Rename(temporaryPath, path); err != nil {
		if restoreErr := os.Rename(backupPath, path); restoreErr != nil {
			return fmt.Errorf("replace configuration file: %w; restore failed: %v", err, restoreErr)
		}
		return fmt.Errorf("replace configuration file: %w", err)
	}
	return nil
}

func directoryOf(path string) string {
	return filepath.Dir(path)
}
