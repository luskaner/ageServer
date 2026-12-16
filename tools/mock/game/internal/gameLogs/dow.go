package gameLogs

import (
	"os"
	"path/filepath"
)

type GameDoW struct{}

func (g GameDoW) CreateLogs(path string) error {
	if err := os.MkdirAll(path, os.ModePerm); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(path, "warnings.log"), []byte("Warnings content"), os.ModePerm)
}
