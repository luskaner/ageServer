package targetos

import (
	"runtime"
	"testing"
)

func TestParse(t *testing.T) {
	for _, value := range []string{"windows", "unix"} {
		got, err := Parse(value)
		if err != nil {
			t.Fatalf("Parse(%q): %v", value, err)
		}
		if string(got) != value {
			t.Fatalf("Parse(%q) = %q", value, got)
		}
	}
	if _, err := Parse("linux"); err == nil {
		t.Fatal(`Parse("linux") should fail: Unix is a single option`)
	}
	if _, err := Parse(""); err == nil {
		t.Fatal("Parse(\"\") should fail")
	}
}

func TestCurrentMatchesRuntime(t *testing.T) {
	want := Unix
	if runtime.GOOS == "windows" {
		want = Windows
	}
	if got := Current(); got != want {
		t.Fatalf("Current() = %q, want %q (GOOS=%s)", got, want, runtime.GOOS)
	}
}

func TestValidationModes(t *testing.T) {
	windows, _ := Parse("windows")
	unix, _ := Parse("unix")
	host := Current()
	if host == Windows {
		if !windows.RealValidation() {
			t.Fatal("a Windows target on Windows has to validate the filesystem")
		}
		if unix.RealValidation() {
			t.Fatal("a Unix target prepared from Windows cannot validate the filesystem")
		}
	} else {
		if windows.RealValidation() {
			t.Fatal("a Windows target prepared from Unix cannot validate the filesystem")
		}
		if !unix.RealValidation() {
			t.Fatal("a Unix target on Unix has to validate the filesystem")
		}
	}
	if windows.ValidationGOOS() != "windows" {
		t.Fatalf("Windows.ValidationGOOS() = %q", windows.ValidationGOOS())
	}
	if unix.ValidationGOOS() != "linux" {
		t.Fatalf("Unix.ValidationGOOS() = %q, want linux (the stricter of the two)", unix.ValidationGOOS())
	}
	if windows.Wine() || !unix.Wine() {
		t.Fatal("only Unix targets run inside a Wine prefix")
	}
}
