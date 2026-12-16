package gameLogs

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/launcher-common/userData"
)

func TestGameDoWPaths(t *testing.T) {
	dir := t.TempDir()
	logFile := filepath.Join(dir, "warnings.log")
	if err := os.WriteFile(logFile, []byte("test"), 0644); err != nil {
		t.Fatalf("write warnings.log: %v", err)
	}

	got := (GameDoW{}).Paths(dir)
	if !slices.Equal(got, []string{logFile}) {
		t.Errorf("GameDoW.Paths(%q) = %v, want [%s]", dir, got, logFile)
	}
}

func TestGameDoWPathsWithPrefixUserData(t *testing.T) {
	prefixUser := t.TempDir()
	dowDir := userData.NewPath(prefixUser, game.DoW).String()
	if err := os.MkdirAll(dowDir, 0755); err != nil {
		t.Fatalf("mkdir %s: %v", dowDir, err)
	}
	logFile := filepath.Join(dowDir, "warnings.log")
	if err := os.WriteFile(logFile, []byte("proton log"), 0644); err != nil {
		t.Fatalf("write warnings.log: %v", err)
	}

	got := (GameDoW{}).Paths(dowDir)
	if !slices.Equal(got, []string{logFile}) {
		t.Errorf("GameDoW.Paths(%q) = %v, want [%s]", dowDir, got, logFile)
	}
}
