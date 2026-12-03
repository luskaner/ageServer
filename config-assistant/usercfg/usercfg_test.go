package usercfg

import (
	"strings"
	"testing"
)

var languages = []string{"english", "french", "spanish"}

func TestValidateAccountName(t *testing.T) {
	if issues := Validate(Values{AccountName: "  player  "}, languages); len(issues) != 0 {
		t.Fatalf("a normal name is valid: %v", issues)
	}
	if issues := Validate(Values{AccountName: ""}, languages); len(issues) == 0 {
		t.Fatal("an empty name is required")
	}
	if issues := Validate(Values{AccountName: strings.Repeat("a", MaxAccountName+1)}, languages); len(issues) == 0 {
		t.Fatal("a name longer than 64 characters is invalid")
	}
	if issues := Validate(Values{AccountName: "a\nb"}, languages); len(issues) == 0 {
		t.Fatal("a control character is invalid")
	}
}

func TestValidateSteamID(t *testing.T) {
	valid := []string{
		"",
		"1",
		"4294967295",
		"76561197960265728",
		"76561198000000000",
		"76561202255233023",
	}
	for _, value := range valid {
		if issues := Validate(Values{AccountName: "p", AccountSteamID: value}, languages); len(issues) != 0 {
			t.Fatalf("%q should be valid: %v", value, issues)
		}
	}
	invalid := []string{
		"abc",
		"4294967296",            // above 32 bits, below the 64-bit account base
		"76561197960265727",     // one below the account base
		"76561202255233024",     // one above the highest individual account
		"765611980000000000000", // does not fit in 64 bits
		"-1",
	}
	for _, value := range invalid {
		if issues := Validate(Values{AccountName: "p", AccountSteamID: value}, languages); len(issues) == 0 {
			t.Fatalf("%q should be invalid", value)
		}
	}
}

func TestValidateLanguageAndCountry(t *testing.T) {
	if issues := Validate(Values{AccountName: "p", Language: "klingon"}, languages); len(issues) == 0 {
		t.Fatal("an unknown language is invalid")
	}
	if issues := Validate(Values{AccountName: "p", Language: "FRENCH"}, languages); len(issues) != 0 {
		t.Fatalf("the language is case-insensitive: %v", issues)
	}
	if issues := Validate(Values{AccountName: "p", IPCountry: "us"}, languages); len(issues) != 0 {
		t.Fatalf("the country is normalised: %v", issues)
	}
	if issues := Validate(Values{AccountName: "p", IPCountry: "USA"}, languages); len(issues) == 0 {
		t.Fatal("a three-letter country is invalid")
	}
	if issues := Validate(Values{AccountName: "p", IPCountry: "ZZ"}, languages); len(issues) == 0 {
		t.Fatal("an unknown alpha-2 code is invalid")
	}
}

func TestRenderKeepsCommentsAndOtherKeys(t *testing.T) {
	template := []byte("[user::general]\r\n# the name\r\naccount_name=\r\n# the id\r\naccount_steamid=\r\nlanguage=\r\nip_country=\r\n\r\n[user::saves]\r\nlocal_save_path=saves\r\n")
	rendered := string(Render(template, nil, Values{AccountName: "player", AccountSteamID: "76561198000000000", Language: "french", IPCountry: "ES"}))
	for _, want := range []string{
		"# the name",
		"account_name=player",
		"account_steamid=76561198000000000",
		"language=french",
		"ip_country=ES",
		"local_save_path=saves",
	} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("missing %q in:\n%s", want, rendered)
		}
	}
	if !strings.Contains(rendered, "\r\n") {
		t.Fatal("CRLF was not preserved")
	}
}

func TestRenderAddsMissingKeysAndSection(t *testing.T) {
	existing := []byte("[user::general]\naccount_name=old\n; a key the emulator added\nsome_key=1\n")
	rendered := string(Render(nil, existing, Values{AccountName: "new", Language: "english"}))
	if !strings.Contains(rendered, "account_name=new") {
		t.Fatalf("the value was not replaced:\n%s", rendered)
	}
	if !strings.Contains(rendered, "some_key=1") {
		t.Fatal("an unknown key was dropped")
	}
	if !strings.Contains(rendered, "ip_country=") {
		t.Fatal("a missing key was not added")
	}
	if !strings.Contains(rendered, "[user::saves]") {
		t.Fatal("the saves section was not added")
	}
}

func TestParseAndMerge(t *testing.T) {
	document := []byte("[user::general]\naccount_name=Alice\naccount_steamid=123\nlanguage=german\nip_country=DE\n")
	values := Parse(document)
	if values.AccountName != "Alice" || values.AccountSteamID != "123" || values.Language != "german" || values.IPCountry != "DE" {
		t.Fatalf("parsed %+v", values)
	}
	merged := Merge(values, Values{AccountName: "Bob"})
	if merged.AccountName != "Bob" || merged.AccountSteamID != "123" || merged.Language != "german" || merged.IPCountry != "DE" {
		t.Fatalf("merged %+v", merged)
	}
}

func TestEffectiveDefaults(t *testing.T) {
	values := Effective(Values{AccountName: "p"})
	if values.Language != DefaultLanguage || values.IPCountry != DefaultCountry {
		t.Fatalf("defaults %+v", values)
	}
}

func TestCountriesAreAlpha2AndUnique(t *testing.T) {
	seen := make(map[string]bool)
	for _, country := range CountriesList() {
		if len(country.Code) != 2 {
			t.Fatalf("%q is not alpha-2", country.Code)
		}
		if country.Name == "" {
			t.Fatalf("%q has no name", country.Code)
		}
		if seen[country.Code] {
			t.Fatalf("%q is duplicated", country.Code)
		}
		seen[country.Code] = true
	}
	for _, required := range []string{"US", "GB", "ES", "DE", "FR", "JP", "BR"} {
		if !seen[required] {
			t.Fatalf("%q is missing", required)
		}
	}
}
