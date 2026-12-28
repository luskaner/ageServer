package main

import (
	"strings"
	"testing"
)

func TestProgressionDefaultsAndRoundTrip(t *testing.T) {
	defaults := serverDefaults()
	if defaults.Progression != (ProgressionConfiguration{}) {
		t.Fatalf("Progression defaults = %+v, want every key false", defaults.Progression)
	}

	content := []byte(`# keep me
[Progression]
Enabled = true
XP = true
Ratings = true
Achievements = true
Challenges = true
Items = true
Currency = true
AvatarStats = true
PlayFabStory = true
PlayFabDaily = true
PlayFabGauntlet = true
PlayFabInventory = true
PlayFabPunchCard = true
UnknownKey = 'keep'
`)
	config, err := parseConfiguration(content)
	if err != nil {
		t.Fatalf("parseConfiguration: %v", err)
	}
	if !config.Progression.Enabled || !config.Progression.XP || !config.Progression.Ratings ||
		!config.Progression.Achievements || !config.Progression.Challenges || !config.Progression.Items ||
		!config.Progression.Currency || !config.Progression.AvatarStats || !config.Progression.PlayFabStory ||
		!config.Progression.PlayFabDaily || !config.Progression.PlayFabGauntlet ||
		!config.Progression.PlayFabInventory || !config.Progression.PlayFabPunchCard {
		t.Fatalf("parsed Progression = %+v, want every key true", config.Progression)
	}

	config.Progression.XP = false
	config.Progression.PlayFabGauntlet = false
	updated, err := configurationDocument(content, *config)
	if err != nil {
		t.Fatalf("configurationDocument: %v", err)
	}
	text := string(updated)
	for _, want := range []string{"# keep me", "UnknownKey = 'keep'", "XP = false", "PlayFabGauntlet = false", "Enabled = true"} {
		if !strings.Contains(text, want) {
			t.Errorf("saved document missing %q:\n%s", want, text)
		}
	}
	reloaded, err := parseConfiguration(updated)
	if err != nil {
		t.Fatalf("reparse saved document: %v", err)
	}
	if reloaded.Progression.XP || reloaded.Progression.PlayFabGauntlet || !reloaded.Progression.Enabled {
		t.Fatalf("reloaded Progression = %+v", reloaded.Progression)
	}
}

func TestProgressionRejectsNonBoolean(t *testing.T) {
	if _, err := parseConfiguration([]byte("[Progression]\nXP = 'yes'\n")); err == nil {
		t.Fatal("non-boolean Progression.XP was accepted")
	}
}
