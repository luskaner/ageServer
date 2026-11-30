package tomledit_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/luskaner/ageServer/common/tomledit"
)

func mustParse(t *testing.T, content string) *tomledit.Document {
	t.Helper()
	document, err := tomledit.Parse([]byte(content))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	return document
}

func TestSetKeepsCommentsAndOrder(t *testing.T) {
	original := "# top\n[Announcement]\n# port used for discovery\nPort = 31978 # inline\nMulticast = true\n\n[Other]\nUnknown = 'stay'\n"
	document := mustParse(t, original)
	if err := document.Set("Announcement", "Port", "32000"); err != nil {
		t.Fatalf("Set() error = %v", err)
	}
	want := "# top\n[Announcement]\n# port used for discovery\nPort = 32000 # inline\nMulticast = true\n\n[Other]\nUnknown = 'stay'\n"
	if got := string(document.Bytes()); got != want {
		t.Fatalf("Set() content =\n%s\nwant\n%s", got, want)
	}
}

func TestSetMissingKey(t *testing.T) {
	document := mustParse(t, "[Server]\nStart = 'auto'\n")
	if err := document.Set("Server", "Stop", "true"); err == nil {
		t.Fatal("Set() of a missing key returned no error")
	}
	if got := string(document.Bytes()); got != "[Server]\nStart = 'auto'\n" {
		t.Fatalf("Set() changed the document after failing: %q", got)
	}
}

func TestEnsureAddsKeyAtEndOfTable(t *testing.T) {
	original := "[Server]\nStart = 'auto'\n# next section\n\n[Server.Api]\nHost = 'auto'\n"
	document := mustParse(t, original)
	if err := document.Ensure("Server", "Stop", "'auto'"); err != nil {
		t.Fatalf("Ensure() error = %v", err)
	}
	want := "[Server]\nStart = 'auto'\nStop = 'auto'\n# next section\n\n[Server.Api]\nHost = 'auto'\n"
	if got := string(document.Bytes()); got != want {
		t.Fatalf("Ensure() content =\n%q\nwant\n%q", got, want)
	}
}

func TestEnsureAddsMissingSiblingTable(t *testing.T) {
	original := "[Server]\nStart = 'auto'\n\n[Games.age1]\n# keep\n\n[Announcement]\nPort = 31978\n"
	document := mustParse(t, original)
	if err := document.Ensure("Server.Api", "Host", "'auto'"); err != nil {
		t.Fatalf("Ensure() error = %v", err)
	}
	got := string(document.Bytes())
	if !strings.Contains(got, "[Server.Api]\nHost = 'auto'\n") {
		t.Fatalf("Ensure() did not add the table next to its sibling:\n%s", got)
	}
	if strings.Index(got, "[Server.Api]") > strings.Index(got, "[Games.age1]") {
		t.Fatalf("Ensure() placed the table after the wrong sibling:\n%s", got)
	}
	if !strings.Contains(got, "[Games.age1]\n# keep\n") {
		t.Fatalf("Ensure() lost a comment:\n%s", got)
	}
}

func TestEnsureIsANoOpWhenTheValueIsAlreadyThere(t *testing.T) {
	original := "# c\n[Server]\nStop = 'auto' # inline\n"
	document := mustParse(t, original)
	if err := document.Ensure("Server", "Stop", "'auto'"); err != nil {
		t.Fatalf("Ensure() error = %v", err)
	}
	if got := string(document.Bytes()); got != original {
		t.Fatalf("Ensure() rewrote an unchanged document:\n%q", got)
	}
}

func TestDelete(t *testing.T) {
	original := "[Server]\nStart = 'auto'\nStop = 'auto' # gone\nLog = true\n"
	document := mustParse(t, original)
	removed, err := document.Delete("Server", "Stop")
	if err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if !removed {
		t.Fatal("Delete() did not report the key")
	}
	want := "[Server]\nStart = 'auto'\nLog = true\n"
	if got := string(document.Bytes()); got != want {
		t.Fatalf("Delete() content =\n%q\nwant\n%q", got, want)
	}
	removed, err = document.Delete("Server", "Stop")
	if err != nil || removed {
		t.Fatalf("Delete() of a missing key = (%v, %v)", removed, err)
	}
}

func TestCRLFDocumentKeepsItsLineEnding(t *testing.T) {
	original := "[Server]\r\nStart = 'auto'\r\n"
	document := mustParse(t, original)
	if err := document.Ensure("Server", "Stop", "'auto'"); err != nil {
		t.Fatalf("Ensure() error = %v", err)
	}
	want := "[Server]\r\nStart = 'auto'\r\nStop = 'auto'\r\n"
	if got := string(document.Bytes()); got != want {
		t.Fatalf("Ensure() content =\n%q\nwant\n%q", got, want)
	}
}

func TestParseRejectsInvalidTOML(t *testing.T) {
	if _, err := tomledit.Parse([]byte("[Server\n")); err == nil {
		t.Fatal("Parse() accepted invalid TOML")
	}
}

func TestTablesListsRepeatedArrayTables(t *testing.T) {
	content := "[Server]\n[[Games.age2.BattleServers]]\nRegion = 'a'\n[[Games.age2.BattleServers]]\nRegion = 'b'\n"
	tables, err := tomledit.Tables([]byte(content))
	if err != nil {
		t.Fatalf("Tables() error = %v", err)
	}
	if len(tables) != 3 {
		t.Fatalf("Tables() returned %d tables, want 3", len(tables))
	}
	if tables[1].ArrayTable != true || tables[1].Path != "Games.age2.BattleServers" {
		t.Fatalf("Tables()[1] = %+v", tables[1])
	}
	if tables[2].Offset <= tables[1].Offset {
		t.Fatalf("Tables() offsets are not in document order: %+v", tables)
	}
}

func TestWriteFileKeepsPermissionsAndContent(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "config.toml")
	if err := os.WriteFile(path, []byte("old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := tomledit.WriteFile(path, []byte("new\n")); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "new\n" {
		t.Fatalf("WriteFile() content = %q", content)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != before.Mode().Perm() {
		t.Fatalf("WriteFile() permissions = %o, want %o", info.Mode().Perm(), before.Mode().Perm())
	}
}

func TestWriteNewFileRefusesAnExistingDestination(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "config.toml")
	if err := tomledit.WriteNewFile(path, []byte("new\n")); err != nil {
		t.Fatalf("WriteNewFile() error = %v", err)
	}
	if err := tomledit.WriteNewFile(path, []byte("other\n")); err == nil {
		t.Fatal("WriteNewFile() overwrote an existing file")
	}
}
