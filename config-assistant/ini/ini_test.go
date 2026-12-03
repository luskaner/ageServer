package ini

import "testing"

func TestSetReplacesValueAndKeepsComments(t *testing.T) {
	document := []byte("[SteamClient]\r\n; the game\r\nExe=old.exe\r\nAppId=1\r\n\r\n[Injection]\r\nDllsToInjectFolder=.\r\n")
	updated := string(Set(document, "SteamClient", "Exe", `C:\game\game.exe`))
	if !contains(updated, "Exe=C:\\game\\game.exe") {
		t.Fatalf("value not replaced:\n%s", updated)
	}
	if !contains(updated, "; the game") || !contains(updated, "AppId=1") {
		t.Fatalf("a comment or sibling key was lost:\n%s", updated)
	}
	if !contains(updated, "\r\n") {
		t.Fatal("CRLF was not preserved")
	}
}

func TestSetAddsMissingKeyInsideSection(t *testing.T) {
	document := []byte("[SteamClient]\nExe=a.exe\n\n[Injection]\nDllsToInjectFolder=.\n")
	updated := string(Set(document, "SteamClient", "AppId", "813780"))
	want := "[SteamClient]\nExe=a.exe\nAppId=813780\n\n[Injection]"
	if !contains(updated, want) {
		t.Fatalf("got:\n%s", updated)
	}
}

func TestSetAddsMissingSection(t *testing.T) {
	updated := string(Set([]byte("[SteamClient]\nExe=a.exe\n"), "Injection", "DllsToInjectFolder", "dlls"))
	if !contains(updated, "[Injection]") || !contains(updated, "DllsToInjectFolder=dlls") {
		t.Fatalf("got:\n%s", updated)
	}
}

func TestGet(t *testing.T) {
	document := []byte("[A]\nkey = value \n")
	value, ok := Get(document, "a", "KEY")
	if !ok || value != "value" {
		t.Fatalf("Get = %q, %v", value, ok)
	}
	if _, ok := Get(document, "B", "key"); ok {
		t.Fatal("a key of another section must not be found")
	}
}

func contains(haystack string, needle string) bool {
	return len(haystack) >= len(needle) && (func() bool {
		for index := 0; index+len(needle) <= len(haystack); index++ {
			if haystack[index:index+len(needle)] == needle {
				return true
			}
		}
		return false
	})()
}
