package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/luskaner/ageServer/common/game"
	commonUserData "github.com/luskaner/ageServer/launcher-common/userData"
	"github.com/luskaner/ageServer/launcher-config/internal/userData"
)

func TestRunSetUpDoWDisablesMetadataAndCACertKeepsProfiles(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)

	profilesBackedUp := false
	metadataBackupFn = func(*commonUserData.Path) userData.Result {
		t.Error("metadataBackupFn must not be called for game.DoW")
		return userData.ResultDone
	}
	backupProfilesFn = func(*commonUserData.Path) userData.Result {
		profilesBackedUp = true
		return userData.ResultDone
	}
	newCACertFn = func(string, string) caCertifier {
		t.Error("newCACertFn must not be called for game.DoW")
		return &mockCACert{}
	}

	err, exitCode := runSetUp([]string{
		"--game", game.DoW,
		"--dataPath", t.TempDir(),
		"--metadata",
		"--profiles",
	})
	if err != nil {
		t.Fatalf("runSetUp(dow) err = %v", err)
	}
	if exitCode != 0 {
		t.Fatalf("runSetUp(dow) exitCode = %d, want 0", exitCode)
	}
	if setupValues.Metadata {
		t.Error("setupValues.Metadata = true, want false for game.DoW")
	}
	if !setupValues.Profiles || !profilesBackedUp {
		t.Errorf("setupValues.Profiles=%v profilesBackedUp=%v, want true for game.DoW", setupValues.Profiles, profilesBackedUp)
	}
	if setupValues.AddCACertData != nil {
		t.Error("setupValues.AddCACertData != nil, want nil for game.DoW")
	}
}

func TestRunRevertDoWDisablesMetadataAndCACertKeepsProfiles(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)

	profilesRestored := false
	metadataRestoreFn = func(*commonUserData.Path) userData.Result {
		t.Error("metadataRestoreFn must not be called for game.DoW")
		return userData.ResultDone
	}
	restoreProfilesFn = func(*commonUserData.Path, bool) userData.Result {
		profilesRestored = true
		return userData.ResultDone
	}
	newCACertFn = func(string, string) caCertifier {
		t.Error("newCACertFn must not be called for game.DoW")
		return &mockCACert{}
	}

	dataPath := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dataPath, "AppData", "Roaming", "Relic Entertainment", "Dawn of War"), 0755); err != nil {
		t.Fatal(err)
	}
	err, exitCode := runRevert([]string{
		"--game", game.DoW,
		"--dataPath", dataPath,
		"--metadata",
		"--profiles",
		"--caStoreCert",
	})
	if err != nil {
		t.Fatalf("runRevert(dow) err = %v", err)
	}
	if exitCode != 0 {
		t.Fatalf("runRevert(dow) exitCode = %d, want 0", exitCode)
	}
	if revertValues.Metadata {
		t.Error("revertValues.Metadata = true, want false for game.DoW")
	}
	if !revertValues.Profiles || !profilesRestored {
		t.Errorf("revertValues.Profiles=%v profilesRestored=%v, want true for game.DoW", revertValues.Profiles, profilesRestored)
	}
	if revertValues.RestoreCAStoreCert {
		t.Error("revertValues.RestoreCAStoreCert = true, want false for game.DoW")
	}
}
