package userData

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/luskaner/ageServer/common/game"
	commonUserData "github.com/luskaner/ageServer/launcher-common/userData"
)

func TestDoWProfileIsolation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		folder string
	}{
		{"first launch", ""},
		{"existing profile", "Profiles"},
		{"lowercase on Windows", "profiles"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.folder == "profiles" && runtime.GOOS != "windows" {
				t.Skip("Windows folder casing")
			}
			p := commonUserData.NewPath(t.TempDir(), game.DoW)
			active := filepath.Join(p.String(), "Profiles")
			original := dirEmpty
			if tc.folder != "" {
				writeDataDir(t, filepath.Join(p.String(), tc.folder), activeDataMarker)
				original = dirWithData(activeDataMarker)
			}

			// The second launch must pick up the LAN data from the first.
			for session := range 2 {
				if got := BackupProfiles(p); got != ResultDone {
					t.Fatalf("session %d backup = %v, want ResultDone", session, got)
				}
				assertDataDir(t, "original backup", active+".bak", original)
				if session == 0 {
					assertDataDir(t, "fresh LAN folder", active, dirEmpty)
					writeDataDir(t, active, isolatedDataMarker)
				} else {
					assertDataDir(t, "resumed LAN folder", active, dirWithData(isolatedDataMarker))
				}
				if got := RestoreProfiles(p, false); got != ResultDone {
					t.Fatalf("session %d restore = %v, want ResultDone", session, got)
				}
				assertDataDir(t, "original", active, original)
				assertDataDir(t, "saved LAN folder", active+".lan", dirWithData(isolatedDataMarker))
				assertDataDir(t, "consumed backup", active+".bak", dirNone)
			}
		})
	}
}

func TestDoWProfileRecovery(t *testing.T) {
	p := commonUserData.NewPath(t.TempDir(), game.DoW)
	active := filepath.Join(p.String(), "Profiles")
	if got := RestoreProfiles(p, false); got != ResultNothingToDo {
		t.Fatalf("restore before first launch = %v, want ResultNothingToDo", got)
	}
	assertDataDir(t, "untouched game folder", p.String(), dirNone)

	writeDataDir(t, active+".bak", backupDataMarker)
	if got := BackupProfiles(p); got != ResultFailed {
		t.Fatalf("backup over interrupted session = %v, want ResultFailed", got)
	}
	if got := RestoreProfiles(p, false); got != ResultDone {
		t.Fatalf("recover backup = %v, want ResultDone", got)
	}
	assertDataDir(t, "recovered original", active, dirWithData(backupDataMarker))
}

func TestDoWProfileWithOnlyLANData(t *testing.T) {
	p := commonUserData.NewPath(t.TempDir(), game.DoW)
	active := filepath.Join(p.String(), "Profiles")
	writeDataDir(t, active+".lan", isolatedDataMarker)
	if got := BackupProfiles(p); got != ResultDone {
		t.Fatalf("backup with only LAN data = %v, want ResultDone", got)
	}
	assertDataDir(t, "resumed LAN folder", active, dirWithData(isolatedDataMarker))
	if got := RestoreProfiles(p, false); got != ResultDone {
		t.Fatalf("restore = %v, want ResultDone", got)
	}
	assertDataDir(t, "original", active, dirEmpty)
	assertDataDir(t, "saved LAN folder", active+".lan", dirWithData(isolatedDataMarker))
}

func TestDoWProfileRejectsFile(t *testing.T) {
	p := commonUserData.NewPath(t.TempDir(), game.DoW)
	if err := os.MkdirAll(p.String(), 0755); err != nil {
		t.Fatal(err)
	}
	active := filepath.Join(p.String(), "Profiles")
	if err := os.WriteFile(active, []byte("keep"), 0644); err != nil {
		t.Fatal(err)
	}
	if got := BackupProfiles(p); got != ResultFailed {
		t.Fatalf("backup of a file = %v, want ResultFailed", got)
	}
	if data, err := os.ReadFile(active); err != nil || string(data) != "keep" {
		t.Fatalf("original file changed: %q, %v", data, err)
	}
}
