package cmd

import (
	"os"
	"testing"

	"github.com/luskaner/ageServer/common/game"
	commonUserData "github.com/luskaner/ageServer/launcher-common/userData"
)

func TestRunSetUpDoWDisablesIsolationAndCACert(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)

	statCalled := false
	statFn = func(name string) (os.FileInfo, error) {
		statCalled = true
		return nil, os.ErrNotExist
	}
	metadataBackupFn = func(*commonUserData.Path) bool {
		t.Error("metadataBackupFn must not be called for game.DoW")
		return true
	}
	backupProfilesFn = func(*commonUserData.Path) bool {
		t.Error("backupProfilesFn must not be called for game.DoW")
		return true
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
	if setupValues.Profiles {
		t.Error("setupValues.Profiles = true, want false for game.DoW")
	}
	if setupValues.AddCACertData != nil {
		t.Error("setupValues.AddCACertData != nil, want nil for game.DoW")
	}
	if statCalled {
		t.Error("statFn should not be called when Metadata and Profiles are forced false for game.DoW")
	}
}

func TestRunRevertDoWDisablesIsolationAndCACert(t *testing.T) {
	resetCmdState(t)
	saveCmdDeps(t)

	statCalled := false
	statFn = func(name string) (os.FileInfo, error) {
		statCalled = true
		return nil, os.ErrNotExist
	}
	metadataRestoreFn = func(*commonUserData.Path) bool {
		t.Error("metadataRestoreFn must not be called for game.DoW")
		return true
	}
	restoreProfilesFn = func(*commonUserData.Path, bool) bool {
		t.Error("restoreProfilesFn must not be called for game.DoW")
		return true
	}
	newCACertFn = func(string, string) caCertifier {
		t.Error("newCACertFn must not be called for game.DoW")
		return &mockCACert{}
	}

	err, exitCode := runRevert([]string{
		"--game", game.DoW,
		"--dataPath", t.TempDir(),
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
	if revertValues.Profiles {
		t.Error("revertValues.Profiles = true, want false for game.DoW")
	}
	if revertValues.RestoreCAStoreCert {
		t.Error("revertValues.RestoreCAStoreCert = true, want false for game.DoW")
	}
	if statCalled {
		t.Error("statFn should not be called when Metadata and Profiles are forced false for game.DoW")
	}
}
