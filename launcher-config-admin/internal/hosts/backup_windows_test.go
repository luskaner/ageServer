package hosts

import (
	"os"
	"strings"
	"testing"
)

func TestRemoveHostsWithStaleBackup(t *testing.T) {
	const clean = "127.0.0.1 localhost\r\n\r\n"
	mapping := "127.0.0.1 " + gameHost(t, "age4") + " #ageServer\r\n"
	for _, tc := range []struct {
		name, current, backup string
	}{
		{"already clean", clean, clean + mapping},
		{"different formatting", clean, "127.0.0.1 localhost\n"},
		{"unrelated backup", clean, "127.0.0.1 unrelated.test\n"},
		{"active on both sides", clean + mapping, clean + mapping},
		{"unrecognized user line", clean + "custom-line\r\n" + mapping, clean + "custom-line\r\n" + mapping},
		{"only owned entries", mapping, mapping},
		{"preserved marker", clean + mapping, clean + "#127.0.0.1 old.test #ageServer-preserved\r\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path, bak := setupHostsEnv(t)
			if err := os.WriteFile(path, []byte(tc.current), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(bak, []byte(tc.backup), 0600); err != nil {
				t.Fatal(err)
			}
			for attempt := range 2 {
				if err := RemoveHosts(); err != nil {
					t.Fatalf("revert %d: %v", attempt, err)
				}
				got, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if tc.current == clean && string(got) != clean {
					t.Fatalf("clean file changed to %q", got)
				}
				if strings.Contains(string(got), "#ageServer") ||
					strings.Contains(string(got), "custom-line") != strings.Contains(tc.current, "custom-line") ||
					strings.Contains(string(got), "localhost") != strings.Contains(tc.current, "localhost") {
					t.Fatalf("unexpected mappings after revert %d: %q", attempt, got)
				}
				if b, err := os.ReadFile(bak); err != nil || string(b) != tc.backup {
					t.Fatalf("unused backup changed to %q (%v)", b, err)
				}
			}
		})
	}
}

func TestRemoveHostsRejectsUnsafeRecovery(t *testing.T) {
	for _, missing := range []bool{false, true} {
		name := "empty"
		if missing {
			name = "missing"
		}
		t.Run(name, func(t *testing.T) {
			path, bak := setupHostsEnv(t)
			if !missing {
				if err := os.WriteFile(path, nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			const stale = "127.0.0.1 localhost\r\n127.0.0.1 old.test #ageServer\r\n"
			if err := os.WriteFile(bak, []byte(stale), 0600); err != nil {
				t.Fatal(err)
			}
			if err := RemoveHosts(); err == nil {
				t.Fatal("reported success with no safe recovery source")
			}
			if b, err := os.ReadFile(bak); err != nil || string(b) != stale {
				t.Fatalf("recovery evidence changed to %q (%v)", b, err)
			}
			if b, err := os.ReadFile(path); (missing && !os.IsNotExist(err)) || (!missing && (err != nil || len(b) != 0)) {
				t.Fatalf("unexpected main file %q (%v)", b, err)
			}
		})
	}
}
