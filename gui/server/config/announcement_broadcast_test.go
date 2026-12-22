package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// The editor keeps a mirror of the server configuration, so the recovered
// [Announcement] Broadcast switch has to exist in the model with the TOML name
// the server reads and the JSON name the Wails bindings expose.
func TestAnnouncementConfigHasBroadcastField(t *testing.T) {
	field, found := reflect.TypeOf(AnnouncementConfig{}).FieldByName("Broadcast")
	if !found {
		t.Fatal("AnnouncementConfig has no Broadcast field")
	}
	if field.Type.Kind() != reflect.Bool {
		t.Fatalf("AnnouncementConfig.Broadcast is a %s, want bool", field.Type)
	}
	if tag := field.Tag.Get("toml"); tag != "Broadcast" {
		t.Fatalf("AnnouncementConfig.Broadcast toml tag = %q, want \"Broadcast\"", tag)
	}
	if tag := field.Tag.Get("json"); tag != "Broadcast" {
		t.Fatalf("AnnouncementConfig.Broadcast json tag = %q, want \"Broadcast\"", tag)
	}

	encoded, err := json.Marshal(AnnouncementConfig{Enabled: true, Broadcast: false})
	if err != nil {
		t.Fatalf("marshal the announcement configuration: %v", err)
	}
	if !strings.Contains(string(encoded), `"Broadcast":false`) {
		t.Fatalf("the JSON the frontend receives does not expose Broadcast: %s", encoded)
	}
}

// The server uses true as the default (2.1.0 keeps emitting by directed
// broadcast unless the user turns it off), so the editor has to show that value
// for a document that does not have the key yet.
func TestServerDefaultsEnableAnnouncementBroadcast(t *testing.T) {
	defaults := serverDefaults()
	if !defaults.Announcement.Broadcast {
		t.Fatalf("serverDefaults Announcement.Broadcast = false, want the server default true: %#v", defaults.Announcement)
	}
	if !defaults.Announcement.Enabled || !defaults.Announcement.Multicast ||
		defaults.Announcement.Port != 31978 || defaults.Announcement.MulticastGroup != "239.31.97.8" {
		t.Fatalf("the other announcement defaults changed: %#v", defaults.Announcement)
	}
}

// parseConfiguration decodes over serverDefaults, so an explicit false has to
// survive the defaults and an absent key has to take the default true.
func TestParseConfigurationReadsAnnouncementBroadcast(t *testing.T) {
	testCases := []struct {
		name    string
		content string
		want    bool
	}{
		{"explicit false", "[Announcement]\nEnabled = true\nBroadcast = false\n", false},
		{"explicit true", "[Announcement]\nEnabled = true\nBroadcast = true\n", true},
		{"missing key in the section", "[Announcement]\nEnabled = true\nMulticast = false\n", true},
		{"missing section", "Log = true\n", true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			config, err := parseConfiguration([]byte(testCase.content))
			if err != nil {
				t.Fatalf("parseConfiguration returned an error: %v", err)
			}
			if config.Announcement.Broadcast != testCase.want {
				t.Fatalf("Announcement.Broadcast = %v, want %v", config.Announcement.Broadcast, testCase.want)
			}
		})
	}

	// An explicit false must not be replaced by the default.
	config, err := parseConfiguration([]byte("[Announcement]\nBroadcast = false\n"))
	if err != nil {
		t.Fatalf("parseConfiguration returned an error: %v", err)
	}
	if config.Announcement.Broadcast {
		t.Fatalf("the explicit false was replaced by the default: %#v", config.Announcement)
	}
}

// A document whose only supported key is the new switch must still open: the
// whitelist decides whether the editor calls it unrelated TOML.
func TestContainsConfigurationFieldAcceptsAnnouncementBroadcast(t *testing.T) {
	if !isConfigurationField("Announcement", "Broadcast") {
		t.Fatal("isConfigurationField rejected Announcement.Broadcast")
	}
	for _, key := range []string{"Enabled", "Multicast", "Port", "MulticastGroup"} {
		if !isConfigurationField("Announcement", key) {
			t.Fatalf("the whitelist lost Announcement.%s", key)
		}
	}
	if isConfigurationField("Announcement", "NotASetting") {
		t.Fatal("isConfigurationField accepted an unknown Announcement key")
	}

	hasFields, err := containsConfigurationField([]byte("[Announcement]\nBroadcast = false\n"))
	if err != nil || !hasFields {
		t.Fatalf("a document with only Announcement.Broadcast was not identified as configuration: fields=%v, err=%v", hasFields, err)
	}
}

// Saving writes the key like the other announcement settings: a missing key is
// added (with the value the editor shows), an existing one is replaced, and the
// unknown keys and comments of the document are kept.
func TestConfigurationDocumentWritesAnnouncementBroadcast(t *testing.T) {
	document := []byte("Log = false\n\n[Announcement] # Keep this section comment.\n" +
		"Enabled = true\n" +
		"Multicast = false\n" +
		"Port = 31978\n" +
		"MulticastGroup = '239.31.97.8'\n" +
		"Unknown = 'keep me'\n")

	configuration, err := parseConfiguration(document)
	if err != nil {
		t.Fatalf("parseConfiguration returned an error: %v", err)
	}
	if !configuration.Announcement.Broadcast {
		t.Fatalf("a document without the key did not take the default true: %#v", configuration.Announcement)
	}

	updated, err := configurationDocument(document, *configuration)
	if err != nil {
		t.Fatalf("configurationDocument returned an error: %v", err)
	}
	if !strings.Contains(string(updated), "Broadcast = true") {
		t.Fatalf("the missing Broadcast key was not written:\n%s", updated)
	}
	if strings.Count(string(updated), "Broadcast") != 1 {
		t.Fatalf("the Broadcast key was written more than once:\n%s", updated)
	}
	if !strings.Contains(string(updated), "Unknown = 'keep me'") ||
		!strings.Contains(string(updated), "# Keep this section comment.") {
		t.Fatalf("the unknown key or the comment was lost:\n%s", updated)
	}
	parsed, err := parseConfiguration(updated)
	if err != nil {
		t.Fatalf("the updated document could not be parsed: %v\n%s", err, updated)
	}
	if !parsed.Announcement.Broadcast {
		t.Fatalf("the written Broadcast did not round-trip: %#v", parsed.Announcement)
	}

	// An explicit false is written back as false instead of being dropped.
	configuration.Announcement.Broadcast = false
	updated, err = configurationDocument(updated, *configuration)
	if err != nil {
		t.Fatalf("configurationDocument returned an error: %v", err)
	}
	if !strings.Contains(string(updated), "Broadcast = false") {
		t.Fatalf("the false value was not written:\n%s", updated)
	}
	if strings.Count(string(updated), "Broadcast") != 1 {
		t.Fatalf("the Broadcast key was duplicated:\n%s", updated)
	}
	parsed, err = parseConfiguration(updated)
	if err != nil {
		t.Fatalf("the updated document could not be parsed: %v\n%s", err, updated)
	}
	if parsed.Announcement.Broadcast {
		t.Fatalf("the saved false came back as true: %#v", parsed.Announcement)
	}
}

// announcementBroadcastDocument builds a valid global document whose
// [Announcement] table holds broadcastLine, if any.
func announcementBroadcastDocument(broadcastLine string) string {
	return "Log = false\n\n" +
		"[Hosts]\nModern = ['127.0.0.1']\nLegacy = ['127.0.0.2']\n\n" +
		"[Games]\nEnabled = ['age2']\n\n" +
		"[Announcement]\nEnabled = true\n" + broadcastLine +
		"Multicast = false\nPort = 31978\nMulticastGroup = '239.31.97.8'\n"
}

// Opening and saving a document through the service keeps Broadcast = false,
// and a document without the key gets it written with the default true.
func TestSaveConfigurationRoundTripsAnnouncementBroadcast(t *testing.T) {
	testCases := []struct {
		name    string
		content string
		want    bool
	}{
		{"explicit false is kept", announcementBroadcastDocument("Broadcast = false\n"), false},
		{"missing key is written with the default", announcementBroadcastDocument(""), true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), configFileName)
			if err := os.WriteFile(path, []byte(testCase.content), 0600); err != nil {
				t.Fatalf("create test configuration: %v", err)
			}
			service := &ConfigService{}
			opened, err := service.readConfigFile(path)
			if err != nil {
				t.Fatalf("readConfigFile returned an error: %v", err)
			}
			if opened.Config.Announcement.Broadcast != testCase.want {
				t.Fatalf("opened Announcement.Broadcast = %v, want %v: %#v",
					opened.Config.Announcement.Broadcast, testCase.want, opened.Config.Announcement)
			}

			if err := service.SaveConfiguration(path, *opened.Config); err != nil {
				t.Fatalf("SaveConfiguration returned an error: %v", err)
			}

			saved, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read the saved configuration: %v", err)
			}
			wantKey := "Broadcast = " + strconv.FormatBool(testCase.want)
			if !strings.Contains(string(saved), wantKey) {
				t.Fatalf("the saved document does not contain %q:\n%s", wantKey, saved)
			}

			reopened, err := service.readConfigFile(path)
			if err != nil {
				t.Fatalf("the saved document could not be reopened: %v\n%s", err, saved)
			}
			if reopened.Config.Announcement.Broadcast != testCase.want {
				t.Fatalf("reopened Announcement.Broadcast = %v, want %v: %#v",
					reopened.Config.Announcement.Broadcast, testCase.want, reopened.Config.Announcement)
			}
		})
	}
}

// Turning both emissions off is a choice, not a mistake: the editor warns about
// it (the server still answers queries) but does not block saving.
func TestValidateConfigurationAnnouncementBroadcastIsConditional(t *testing.T) {
	config := Configuration{
		Authentication: "disabled",
		Hosts:          HostsConfiguration{Modern: []string{"127.0.0.1"}, Legacy: []string{"127.0.0.2"}},
		Games:          GamesConfiguration{Enabled: []string{"age2"}},
		Announcement: AnnouncementConfig{
			Enabled:        true,
			Broadcast:      false,
			Multicast:      false,
			Port:           31978,
			MulticastGroup: "239.31.97.8",
		},
	}

	issues := validateConfiguration(&config)
	if len(issues) != 1 || issues[0].Field != "Announcement.Broadcast" || issues[0].Severity != severityWarning {
		t.Fatalf("unexpected announcement issues: %#v", issues)
	}
	if blocking := errorValidationIssues(issues); len(blocking) != 0 {
		t.Fatalf("the broadcast warning blocked saving: %#v", blocking)
	}

	// The warning is about the combination: any emission left enabled silences it.
	config.Announcement.Broadcast = true
	if issues := validateConfiguration(&config); len(issues) != 0 {
		t.Fatalf("enabled broadcast returned issues: %#v", issues)
	}

	config.Announcement.Broadcast = false
	config.Announcement.Multicast = true
	if issues := validateConfiguration(&config); len(issues) != 0 {
		t.Fatalf("enabled multicast returned issues: %#v", issues)
	}

	// With the announcement disabled nothing is emitted, so there is nothing to warn about.
	config.Announcement.Multicast = false
	config.Announcement.Enabled = false
	if issues := validateConfiguration(&config); len(issues) != 0 {
		t.Fatalf("a disabled announcement returned issues: %#v", issues)
	}
}
