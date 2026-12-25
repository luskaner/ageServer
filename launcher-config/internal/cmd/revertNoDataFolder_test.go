package cmd

// The revert of a game that was never played on this machine: the data path is a
// valid, existing, absolute directory, but the game's own folder under it is not
// there. That is what `revert --all` finds on most machines, and the run has to
// succeed and leave the journal clean: nothing was restored because there was
// nothing, and nothing can be hiding behind a folder that is provably not there.
//
// It used to exit 13 (ErrProfilesRestore) and keep the KindProfiles entry forever,
// which made the launcher announce a revert on every exit. The absence has to come
// from the disk in these tests, so the stat is the real one (the other tests of
// this package stub it) and the userData seams stay the real ones.

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/launcher-common/journal"
	commonUserData "github.com/luskaner/ageServer/launcher-common/userData"
	"github.com/luskaner/ageServer/launcher-config/internal/userData"
)

// absentGameDataPath is an absolute, existing data path with no folder for age2
// under it, plus the real seams a revert needs to look at the disk.
func absentGameDataPath(t *testing.T) string {
	t.Helper()
	successfulRevertDeps(t)
	statFn = os.Stat
	metadataRestoreFn = func(p *commonUserData.Path) userData.Result {
		return userData.MetadataForRestore(p).Restore()
	}
	restoreProfilesFn = func(p *commonUserData.Path, reverseFailed bool) userData.Result {
		return userData.RestoreProfiles(p, reverseFailed)
	}
	dataPath := t.TempDir()
	gameFolder := commonUserData.FolderUnder(dataPath, "age2")
	if _, err := os.Stat(gameFolder); !os.IsNotExist(err) {
		t.Fatalf("the fixture must start without the game folder %q: %v", gameFolder, err)
	}
	return dataPath
}

// assertNothingCreated fails when the data path is not exactly as empty as it was.
func assertDataPathStillEmpty(t *testing.T, dataPath string) {
	t.Helper()
	entries, err := os.ReadDir(dataPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("the revert created something under %s: %v", dataPath, entries)
	}
}

// Criterio: `--metadata --profiles` sobre un data path valido sin la carpeta del
// juego -> exit 0, sin fallo en el log y con las entradas del journal borradas.
func TestRunRevertWithoutTheGameDataFolderSucceedsAndClearsTheJournal(t *testing.T) {
	dataPath := absentGameDataPath(t)
	seedJournal(t, "age2", journal.KindMetadata, journal.KindProfiles)
	logBuffer := captureRevertLog(t)

	_, exitCode := runRevert([]string{"--game", "age2", "--metadata", "--profiles", "--dataPath", dataPath})

	if exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0: a game without a data folder is nothing to restore, not a failure", exitCode)
	}
	assertJournalKinds(t, "age2")
	logs := logBuffer.String()
	for _, failure := range []string{"Failed to restore profiles", "Failed to restore metadata", "Failed to enumerate"} {
		if strings.Contains(logs, failure) {
			t.Fatalf("the run reported %q for a game that has no data folder: %s", failure, logs)
		}
	}
	if strings.Contains(logs, "Successfully restored profiles") {
		t.Fatalf("a restore that restored nothing must not claim success: %s", logs)
	}
	// The metadata line says the folder has nothing isolated, which is the honest
	// answer for the folder that does not have to exist.
	if !strings.Contains(logs, "Nothing to restore in the metadata folder") {
		t.Fatalf("the metadata step must report having nothing to restore: %s", logs)
	}
	assertDataPathStillEmpty(t, dataPath)
}

// Criterio: `--all` sobre el mismo data path devuelve 0 (y tampoco crea nada).
func TestRunRevertAllWithoutTheGameDataFolderSucceeds(t *testing.T) {
	dataPath := absentGameDataPath(t)
	forbidRevertCompensation(t)
	kinds := []journal.Kind{
		journal.KindMetadata, journal.KindProfiles, journal.KindGameCACert,
		journal.KindHosts, journal.KindLocalCert,
	}
	if runtime.GOOS != "linux" {
		kinds = append([]journal.Kind{journal.KindUserCert}, kinds...)
	}
	seedJournal(t, "age2", kinds...)
	dir := t.TempDir()

	_, exitCode := runRevert([]string{
		"--game", "age2", "--all",
		"--dataPath", dataPath,
		"--gamePath", filepath.Join(dir, "game"),
	})

	if exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0: --all on a machine without that game's data folder is a clean no-op", exitCode)
	}
	assertJournalKinds(t, "age2")
	assertDataPathStillEmpty(t, dataPath)
}

// The other side of the contract, pinned so the fix cannot be widened into "the
// revert always clears the journal": with the game's folder there and a restore
// that reports ResultNothingToDo, the KindProfiles entry is CONSERVED (NothingToDo
// is what a stranded .bak looks like, so forgetting it would strand it forever).
// The folder is real here, which is what tells this test apart from the two above.
func TestRunRevertWithTheGameFolderKeepsTheEntryOnNothingToDo(t *testing.T) {
	dataPath := absentGameDataPath(t)
	gameFolder := commonUserData.FolderUnder(dataPath, "age2")
	if err := os.MkdirAll(filepath.Join(gameFolder, "Users"), 0o755); err != nil {
		t.Fatal(err)
	}
	restoreProfilesFn = func(*commonUserData.Path, bool) userData.Result { return userData.ResultNothingToDo }
	seedJournal(t, "age2", journal.KindProfiles)
	logBuffer := captureRevertLog(t)

	_, exitCode := runRevert([]string{"--game", "age2", "--profiles", "--dataPath", dataPath})

	if exitCode != common.ErrSuccess {
		t.Fatalf("exitCode = %d, want 0: NothingToDo under an existing folder is not a failure", exitCode)
	}
	if !strings.Contains(logBuffer.String(), "keeping the") {
		t.Fatalf("the step must say why the entry stays: %s", logBuffer.String())
	}
	assertJournalKinds(t, "age2", journal.KindProfiles)
}
