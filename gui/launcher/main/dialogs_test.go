package main

import (
	"strings"
	"testing"
)

// TestHostProblemRejectsWhatNoResolverCanUse pins the syntax check: any non-empty
// text that was not IPv6 used to be accepted, the question closed, and the launch
// failed with "Failed to resolve serverHost" long after there was a field to fix.
func TestHostProblemRejectsWhatNoResolverCanUse(t *testing.T) {
	for _, host := range []string{"192.168.1.10", "server.local", "a", "A-1.example", "example.com.", "host-1.lan"} {
		if problem := hostProblem(host); problem != "" {
			t.Errorf("hostProblem(%q) = %q, want accepted", host, problem)
		}
	}
	for _, host := range []string{
		"",
		"   ",
		"not a valid host!",
		"::1",
		"fd00::1",
		"bad_host",
		"-bad.example",
		"bad-.example",
		"a..b",
		strings.Repeat("a", 64) + ".local",
	} {
		if problem := hostProblem(host); problem == "" {
			t.Errorf("hostProblem(%q) = accepted, want a reason", host)
		}
	}
}

// TestRefusedAnswerCarriesItsReason: the window paints the reason under the field,
// so a refusal has to say why as well as that it was one, and it has to leave the
// question open with the text the person typed.
func TestRefusedAnswerCarriesItsReason(t *testing.T) {
	hub := &promptHub{}
	pending, ok := hub.open(promptRequest{
		Kind:      promptSelectServer,
		Text:      "Select the server to use",
		Actions:   serverActions,
		NeedsHost: true,
	})
	if !ok {
		t.Fatal("the hub refused to open a question")
	}
	result := hub.answer(pending.id(), Answer{Action: actionEnterHost, Text: ""})
	if result.Accepted {
		t.Error("an empty host was accepted")
	}
	if !strings.Contains(result.Reason, "empty") {
		t.Errorf("reason = %q, want the empty host sentence", result.Reason)
	}
	if hub.pendingID() != pending.id() {
		t.Error("a refused answer closed the question")
	}
	if result := hub.answer(pending.id(), Answer{Action: actionEnterHost, Text: "not a valid host!"}); result.Accepted || result.Reason == "" {
		t.Errorf("answer = %+v, want a refusal with a reason", result)
	}
	if result := hub.answer(pending.id(), Answer{Action: actionEnterHost, Text: "server.local"}); !result.Accepted || result.Reason != "" {
		t.Errorf("answer = %+v, want accepted without a reason", result)
	}
	if id := hub.pendingID(); id != "" {
		t.Errorf("an accepted answer left the question %q open", id)
	}
}
