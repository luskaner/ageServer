package usercfg

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/luskaner/ageServer/config-assistant/ini"
)

// Values is the [user::general] block the form edits.
type Values struct {
	AccountName    string `json:"accountName"`
	AccountSteamID string `json:"accountSteamId"`
	Language       string `json:"language"`
	IPCountry      string `json:"ipCountry"`
}

// Issue is one problem with a field, ready to be shown under it.
type Issue struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

const (
	// MaxAccountName is the longest account name the emulator reads back
	// reliably.
	MaxAccountName = 64
	// SteamID64Base is the offset of an individual account in the 64-bit
	// space; the highest individual id adds 2^32-1.
	SteamID64Base = uint64(76561197960265728)
	// SteamID64Max is the highest individual account id.
	SteamID64Max = SteamID64Base + 1<<32 - 1
	// MaxSteamID32 is the highest 32-bit account id.
	MaxSteamID32 = uint64(1)<<32 - 1
	// DefaultLanguage and DefaultCountry are what the emulator falls back to
	// when the field is empty.
	DefaultLanguage = "english"
	DefaultCountry  = "US"
)

// CountriesList lists the alpha-2 values the country field offers.
func CountriesList() []Country {
	return Countries
}

// Normalize trims the values and applies the case the emulator expects.
func Normalize(values Values) Values {
	return Values{
		AccountName:    strings.TrimSpace(values.AccountName),
		AccountSteamID: strings.TrimSpace(values.AccountSteamID),
		Language:       strings.ToLower(strings.TrimSpace(values.Language)),
		IPCountry:      strings.ToUpper(strings.TrimSpace(values.IPCountry)),
	}
}

// Validate applies the README's rules: the account name is required, the
// SteamID may be empty (the emulator generates one) or a 32/64-bit individual
// account, the language must be one the game ships and the country a known
// alpha-2 code.
func Validate(values Values, languages []string) []Issue {
	values = Normalize(values)
	var issues []Issue
	add := func(field, format string, args ...any) {
		issues = append(issues, Issue{Field: field, Message: fmt.Sprintf(format, args...)})
	}
	switch {
	case values.AccountName == "":
		add("accountName", "An account name is required.")
	case utf8.RuneCountInString(values.AccountName) > MaxAccountName:
		add("accountName", "The account name is longer than %d characters.", MaxAccountName)
	case hasControl(values.AccountName):
		add("accountName", "The account name cannot contain control characters.")
	}
	if values.AccountSteamID != "" {
		if issue := validateSteamID(values.AccountSteamID); issue != "" {
			add("accountSteamId", "%s", issue)
		}
	}
	if values.Language != "" && !containsFold(languages, values.Language) {
		add("language", "%q is not one of the languages this game ships.", values.Language)
	}
	if values.IPCountry != "" {
		if len(values.IPCountry) != 2 || !countryCodes[values.IPCountry] {
			add("ipCountry", "%q is not an ISO 3166-1 alpha-2 country code.", values.IPCountry)
		}
	}
	return issues
}

func validateSteamID(value string) string {
	for _, char := range value {
		if char < '0' || char > '9' {
			return "The SteamID must be only digits."
		}
	}
	id, err := strconv.ParseUint(value, 10, 64)
	if err != nil {
		return "The SteamID does not fit in 64 bits."
	}
	if id <= MaxSteamID32 {
		return ""
	}
	if id >= SteamID64Base && id <= SteamID64Max {
		return ""
	}
	return fmt.Sprintf("A 64-bit SteamID must be an individual account (%d-%d).", SteamID64Base, SteamID64Max)
}

func hasControl(value string) bool {
	for _, char := range value {
		if unicode.IsControl(char) {
			return true
		}
	}
	return false
}

func containsFold(list []string, value string) bool {
	for _, item := range list {
		if strings.EqualFold(item, value) {
			return true
		}
	}
	return false
}

// Effective fills the defaults the emulator applies, for the summary.
func Effective(values Values) Values {
	values = Normalize(values)
	if values.Language == "" {
		values.Language = DefaultLanguage
	}
	if values.IPCountry == "" {
		values.IPCountry = DefaultCountry
	}
	return values
}

// Parse reads the [user::general] block of an existing configs.user.ini.
func Parse(document []byte) Values {
	values := Values{}
	if value, ok := ini.Get(document, "user::general", "account_name"); ok {
		values.AccountName = value
	}
	if value, ok := ini.Get(document, "user::general", "account_steamid"); ok {
		values.AccountSteamID = value
	}
	if value, ok := ini.Get(document, "user::general", "language"); ok {
		values.Language = value
	}
	if value, ok := ini.Get(document, "user::general", "ip_country"); ok {
		values.IPCountry = value
	}
	return values
}

// Merge keeps what an existing file already answers and applies the form's
// values on top: a re-run changes what the user filled in and leaves the rest.
func Merge(existing Values, submitted Values) Values {
	submitted = Normalize(submitted)
	if submitted.AccountName == "" {
		submitted.AccountName = Normalize(existing).AccountName
	}
	if submitted.AccountSteamID == "" {
		submitted.AccountSteamID = Normalize(existing).AccountSteamID
	}
	if submitted.Language == "" {
		submitted.Language = Normalize(existing).Language
	}
	if submitted.IPCountry == "" {
		submitted.IPCountry = Normalize(existing).IPCountry
	}
	return submitted
}

// Render writes the values into a configs.user.ini, keeping the comments and
// any key the emulator added.
//
// existing wins when it has content: a re-run merges into what is already
// there. template is used for a fresh file so its explanatory comments survive.
func Render(template []byte, existing []byte, values Values) []byte {
	values = Normalize(values)
	document := existing
	if len(document) == 0 {
		document = template
	}
	if len(document) == 0 {
		document = []byte("[user::general]\r\n[user::saves]\r\n")
	}
	document = ini.Set(document, "user::general", "account_name", values.AccountName)
	document = ini.Set(document, "user::general", "account_steamid", values.AccountSteamID)
	document = ini.Set(document, "user::general", "language", values.Language)
	document = ini.Set(document, "user::general", "ip_country", values.IPCountry)
	document = ini.Set(document, "user::saves", "local_save_path", "saves")
	return ini.EnsureTrailingNewline(document)
}
