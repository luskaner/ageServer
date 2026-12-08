package main

import (
	"net/url"
	"strings"
	"testing"
)

func TestSteamLoginUsesANormalRedirectPage(t *testing.T) {
	parsed, err := url.Parse(steamLoginURL)
	if err != nil {
		t.Fatalf("parse steamLoginURL: %v", err)
	}
	if got := parsed.Query().Get("redir"); got != "account/" {
		t.Errorf("Steam redirect = %q, want account/", got)
	}
	if strings.Contains(steamLoginURL, "dynamicstore") {
		t.Error("the sign-in window must not navigate to the dynamicstore JSON document")
	}
	if !strings.Contains(steamLookupScript, "dynamicstore/userdata") {
		t.Error("the injected page must still fetch the owned apps from dynamicstore")
	}
	if !strings.Contains(steamLookupScript, "hide: true") {
		t.Error("the injected page must hide the window before the account fetch")
	}
}
