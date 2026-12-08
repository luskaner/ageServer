package templates

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	agegame "github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/config-assistant/internal/companion"
)

// TestReadmeMatchesTemplates guards the generation: the templates are the
// source and the companion README is their published copy.
func TestReadmeMatchesTemplates(t *testing.T) {
	path := filepath.Join(companion.Checkout(), "README.md")
	content, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		t.Skipf("%s does not exist; the companion checkout is not beside this repository", path)
	}
	if err != nil {
		t.Fatalf("read the companion README: %v", err)
	}
	rendered, err := RenderReadme(string(content))
	if err != nil {
		t.Fatalf("render the README: %v", err)
	}
	if rendered != string(content) {
		t.Fatal("the README is out of date with the templates; run `go generate ./...` from config-assistant")
	}
}

func TestNewerThanSealed(t *testing.T) {
	if NewerThanSealed("2026-11-30T10:00:00Z") {
		t.Fatal("an older release is not newer than the templates")
	}
	if NewerThanSealed("2026-12-02T10:00:00Z") {
		t.Fatal("the sealed day itself is not newer")
	}
	if !NewerThanSealed("2026-12-03T00:00:00Z") {
		t.Fatal("a later release has to be reported")
	}
	for _, invalid := range []string{"", "not a date", "2026-12-03"} {
		if NewerThanSealed(invalid) {
			t.Fatalf("%q was accepted as a release date", invalid)
		}
	}
}

func TestLanguageCounts(t *testing.T) {
	want := map[string]int{agegame.AoE1: 13, agegame.AoE2: 17, agegame.AoE3: 13, agegame.AoE4: 26, agegame.AoM: 26}
	for gameID, count := range want {
		game, err := For(gameID)
		if err != nil {
			t.Fatal(err)
		}
		if len(game.Languages) != count {
			t.Fatalf("%s has %d languages, want %d", gameID, len(game.Languages), count)
		}
	}
}

// TestAoE4BackslashesAreVerbatim keeps the JSON escapes as the README writes
// them: the emulator reads a JSON string, so `\\` is one backslash in the
// achievement's name and must not be decoded here.
func TestAoE4BackslashesAreVerbatim(t *testing.T) {
	game, err := For(agegame.AoE4)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(game.Achievements, []byte(`"Achievement\\A008_Cpg_Complete_All"`)) {
		t.Fatal("the AoE IV achievements lost their JSON escapes")
	}
}

func TestDLCsFollowTheTemplate(t *testing.T) {
	entries, err := DLCs(agegame.AoE2)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) < 10 {
		t.Fatalf("AoE II has %d DLCs", len(entries))
	}
	first := entries[0]
	if first.ID != "1389240" || !strings.Contains(first.Name, "Lords of the West") {
		t.Fatalf("first DLC %+v", first)
	}
	groups := make(map[string]bool)
	for _, entry := range entries {
		groups[entry.Group] = true
	}
	if !groups["Expansions"] {
		t.Fatalf("groups %v", groups)
	}
}

func TestHasDLCsAndMainINI(t *testing.T) {
	if HasDLCs(agegame.AoE1) {
		t.Fatal("AoE: DE has no configs.app.ini step")
	}
	for _, gameID := range []string{agegame.AoE2, agegame.AoE3, agegame.AoE4, agegame.AoM} {
		if !HasDLCs(gameID) {
			t.Fatalf("%s has DLCs", gameID)
		}
	}
	for _, gameID := range []string{agegame.AoE4, agegame.AoM} {
		if !HasMainINI(gameID) {
			t.Fatalf("%s needs disable_lan_only", gameID)
		}
	}
	if HasMainINI(agegame.AoE2) {
		t.Fatal("AoE II does not need configs.main.ini")
	}
}

func TestRenderAppINI(t *testing.T) {
	rendered, err := RenderAppINI(agegame.AoE2, map[string]bool{"2141580": true}, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	text := string(rendered)
	if !strings.Contains(text, "unlock_all=1") {
		t.Fatalf("unlock_all:\n%s", text)
	}
	if !strings.Contains(text, "\n2141580=") {
		t.Fatalf("the unlocked DLC is commented:\n%s", text)
	}
	if !strings.Contains(text, "\n#2555420=") {
		t.Fatalf("an unselected DLC is uncommented:\n%s", text)
	}
	if _, err := RenderAppINI(agegame.AoE1, nil, false, nil); err == nil {
		t.Fatal("AoE: DE has no DLC file")
	}
}
