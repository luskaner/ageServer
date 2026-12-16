package launcher

import (
	"fmt"
	"net/netip"
	"os"
	"runtime"
	"slices"
	"strings"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/common/game/cert"
)

// Severity says whether a validation issue blocks a save.
type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
)

const modeRequired = "required"

// ValidationError is one issue found in a configuration document. Field is the
// configuration key the issue belongs to (for example Server.Host).
type ValidationError struct {
	Field    string   `json:"field"`
	Message  string   `json:"message"`
	Severity Severity `json:"severity"`
}

// ValidationContext is what a document cannot say about itself: which game it
// belongs to, which platform it is validated for, and whether a global [Client]
// table exists.
type ValidationContext struct {
	GameID       string `json:"gameId"`
	GOOS         string `json:"goos"`
	GlobalClient bool   `json:"globalClient"`
}

// ValidateMain validates the keys owned by config.toml. Per-game settings are
// checked by ValidateGame.
func ValidateMain(configuration Configuration, context ValidationContext) []ValidationError {
	goos := validationGOOS(context.GOOS)
	var issues []ValidationError
	addError := func(field string, format string, args ...any) {
		issues = append(issues, ValidationError{Field: field, Message: fmt.Sprintf(format, args...), Severity: SeverityError})
	}
	addWarning := func(field string, format string, args ...any) {
		issues = append(issues, ValidationError{Field: field, Message: fmt.Sprintf(format, args...), Severity: SeverityWarning})
	}
	enum := func(field string, value string, allowed ...string) {
		if !slices.Contains(allowed, value) {
			addError(field, "Invalid value %q; accepted values are %s.", value, strings.Join(allowed, "/"))
		}
	}

	enum("Config.CanBroadcastBattleServer", configuration.Config.CanBroadcastBattleServer, ModeAuto, ModeFalse)
	if !canTrustCertificateValues(goos).Contains(configuration.Config.Certificate.CanTrustInPc) {
		addError("Config.Certificate.CanTrustInPc", "Invalid value %q; accepted values are %s.", configuration.Config.Certificate.CanTrustInPc, list(canTrustCertificateValues(goos)))
	}
	if configuration.Config.Certificate.CanTrustInPc == "local" {
		addWarning("Config.Certificate.CanTrustInPc", "Trusting a certificate in the local store may require administrator rights.")
	}

	enum("Server.Start", configuration.Server.Start, ModeAuto, ModeTrue, ModeFalse)
	enum("Server.Stop", configuration.Server.Stop, ModeAuto, ModeTrue, ModeFalse)
	if configuration.Server.Start == ModeFalse && configuration.Server.Stop == ModeTrue {
		addWarning("Server.Stop", "Server.Stop = true is ignored when Server.Start = false.")
	}
	if goos != "windows" && configuration.Server.Stop == ModeFalse {
		addWarning("Server.Stop", "Stopping an elevated server with Server.Stop = false is rejected at runtime when the launcher is elevated.")
	}

	host := strings.TrimSpace(configuration.Server.Host)
	if isIPv6(host) {
		addError("Server.Host", "Server.Host must be a host name or an IPv4 address, not IPv6 (%q).", host)
	}
	if configuration.Server.Start == ModeFalse {
		if host == "" {
			addError("Server.Host", "Server.Host is required when Server.Start = false.")
		} else if host == netip.IPv4Unspecified().String() {
			addWarning("Server.Host", "Server.Host = 0.0.0.0 probes every local interface, so a remote server will not be found.")
		}
	}
	apiHost := strings.TrimSpace(configuration.Server.Api.Host)
	if isIPv6(apiHost) {
		addError("Server.Api.Host", "Server.Api.Host must be a host name or an IPv4 address, not IPv6 (%q).", apiHost)
	}

	if err := ValidateGameArgs(configuration.Server.Executable.Args); err != nil {
		// ValidateGameArgs already names the key for the run's stderr; the
		// editor adds the field itself and should not repeat it.
		addError("Server.ExecutableArgs", "%s", strings.TrimPrefix(err.Error(), "Server.ExecutableArgs: "))
	}

	validatePorts(&issues, configuration.Server.AnnouncePorts)
	validateMulticastGroups(&issues, configuration.Server.AnnounceMulticastGroups)

	seenGames := make(map[string]bool, len(configuration.Server.Games))
	for _, id := range configuration.Server.Games {
		trimmed := strings.TrimSpace(id)
		if !game.SupportedGames.ContainsOne(trimmed) {
			addError("Server.Games", "Unsupported game %q.", trimmed)
			continue
		}
		if seenGames[trimmed] {
			addError("Server.Games", "Duplicated game %q.", trimmed)
		}
		seenGames[trimmed] = true
	}
	if len(configuration.Server.Games) > 0 && len(configuration.Server.Games) < len(game.Catalog) {
		addWarning("Server.Games", "Server.Games is shared by every game; leave it empty to serve only the game being launched.")
	}

	enum("Server.BattleServerManager.Run", configuration.Server.BattleServerManager.Run, modeRequired, ModeTrue, ModeFalse)
	if configuration.Server.BattleServerManager.Run == ModeFalse {
		executable := configuration.Server.BattleServerManager.Executable.Path
		if (executable != "" && executable != ModeAuto) || len(configuration.Server.BattleServerManager.Executable.Args) > 0 {
			addWarning("Server.BattleServerManager.Executable", "The battle-server-manager executable and arguments are unused while Run = false.")
		}
	}

	if context.GlobalClient {
		addWarning("Client", "A global [Client] table is accepted but the official placement is the per-game document; every game inherits it.")
	}
	warnMissingPath(&issues, "Server.Executable", configuration.Server.Executable.Path)
	warnMissingPath(&issues, "Server.BattleServerManager.Executable", configuration.Server.BattleServerManager.Executable.Path)
	return issues
}

// ValidateGame validates the keys owned by a per-game document against the
// combined main + game configuration. Global-only issues are not returned, so a
// bad global value does not block saving a game file.
func ValidateGame(configuration Configuration, context ValidationContext) []ValidationError {
	goos := validationGOOS(context.GOOS)
	var issues []ValidationError
	addError := func(field string, format string, args ...any) {
		issues = append(issues, ValidationError{Field: field, Message: fmt.Sprintf(format, args...), Severity: SeverityError})
	}
	addWarning := func(field string, format string, args ...any) {
		issues = append(issues, ValidationError{Field: field, Message: fmt.Sprintf(format, args...), Severity: SeverityWarning})
	}
	enum := func(field string, value string, allowed ...string) {
		if !slices.Contains(allowed, value) {
			addError(field, "Invalid value %q; accepted values are %s.", value, strings.Join(allowed, "/"))
		}
	}

	gameID := context.GameID
	if _, ok := game.InfoFor(gameID); !ok {
		addError("Game", "Unsupported game %q.", gameID)
		return issues
	}
	if len(configuration.Server.Games) > 0 && !slices.Contains(configuration.Server.Games, gameID) {
		addError("Server.Games", "Server.Games must include the game being configured (%q).", gameID)
	}

	validateCommandList(&issues, "Config.SetupCommand", configuration.Config.SetupCommand)
	validateCommandList(&issues, "Config.RevertCommand", configuration.Config.RevertCommand)
	hasMetadata := gameID != game.AoE1 && gameID != game.DoW
	if hasMetadata {
		enum("Client.Isolation.Metadata", configuration.Client.Isolation.Metadata, modeRequired, ModeTrue, ModeFalse)
	}
	enum("Client.Isolation.Profiles", configuration.Client.Isolation.Profiles, modeRequired, ModeTrue, ModeFalse)

	executable := configuration.Client.Executable.Path
	switch {
	case executable == "":
		addError("Client.Executable", "Client.Executable is required; use 'auto', an official launcher keyword or a path.")
	case executable == "msstore" && goos != "windows":
		addError("Client.Executable", "The Microsoft Store launcher is only available on Windows.")
	case executable == "msstore" && gameID == game.AoM:
		addError("Client.Executable", "The Microsoft Store launcher is not supported for Age of Mythology: Retold.")
	case executable == "msstore" && gameID == game.DoW:
		addError("Client.Executable", "The Microsoft Store launcher is not supported for Dawn of War: DE.")
	case (executable == "steam_crossover" || executable == "steam_wine") && goos == "windows":
		addError("Client.Executable", "Steam with CrossOver or Wine is only available on Linux and macOS.")
	case executable == "steam" && goos == "darwin" && gameID != game.AoE2:
		addError("Client.Executable", "Only AoE II: DE is supported with 'steam' on macOS; use 'steam_crossover' or 'steam_wine'.")
	}

	official := officialClientLauncher(executable, goos)
	if official {
		if hasMetadata && configuration.Client.Isolation.Metadata != modeRequired && configuration.Client.Isolation.Metadata != ModeTrue {
			addError("Client.Isolation.Metadata", "An official launcher requires Client.Isolation.Metadata to be 'required' or 'true'.")
		}
		if configuration.Client.Isolation.Profiles != modeRequired && configuration.Client.Isolation.Profiles != ModeTrue {
			addError("Client.Isolation.Profiles", "An official launcher requires Client.Isolation.Profiles to be 'required' or 'true'.")
		}
	} else {
		metadataEnabled := hasMetadata && configuration.Client.Isolation.Metadata == ModeTrue
		profilesEnabled := configuration.Client.Isolation.Profiles == ModeTrue
		if (metadataEnabled || profilesEnabled) && (configuration.Client.Isolation.Path == ModeAuto || configuration.Client.Isolation.Path == "") && goos != "windows" {
			addError("Client.Isolation.Path", "A custom launcher with isolation on Unix-like systems requires Client.Isolation.Path.")
		}
		if cert.HasCA(gameID) && configuration.Client.Path == ModeAuto {
			addError("Client.Path", "A custom launcher for this game requires Client.Path; 'auto' can only be derived from an official launcher.")
		}
		if cert.HasCA(gameID) && configuration.Client.Path == "" {
			addError("Client.Path", "A custom launcher for this game requires Client.Path.")
		}
		warnMissingPath(&issues, "Client.Executable", executable)
	}
	for _, argument := range configuration.Client.Executable.Args {
		switch {
		case strings.Contains(argument, "{HostFilePath}"):
			addWarning("Client.ExecutableArgs", "{HostFilePath} makes Config.CanAddHost irrelevant for this game.")
		case strings.Contains(argument, "{CertFilePath}"):
			addWarning("Client.ExecutableArgs", "{CertFilePath} makes Config.Certificate.CanTrustInPc irrelevant for this game.")
		case strings.Contains(argument, "{ApiCertFilePath}"):
			addWarning("Client.ExecutableArgs", "{ApiCertFilePath} makes the automatic API certificate trust irrelevant for this game.")
		}
	}
	if cert.HasCA(gameID) {
		warnMissingPath(&issues, "Client.Path", configuration.Client.Path)
	}
	warnMissingPath(&issues, "Client.Isolation.Path", configuration.Client.Isolation.Path)
	return issues
}

// validatePorts appends the announce-port issues shared by the editor and the
// run. Duplicates and the missing default port are warnings; an out-of-range
// port is an error because the run stores ports as uint16.
func validatePorts(issues *[]ValidationError, ports []int) {
	seen := make(map[int]bool, len(ports))
	hasDefault := false
	for _, port := range ports {
		if port < 1 || port > 65535 {
			*issues = append(*issues, ValidationError{
				Field:    "Server.AnnouncePorts",
				Message:  fmt.Sprintf("Announce port %d is outside 1-65535.", port),
				Severity: SeverityError,
			})
			continue
		}
		if seen[port] {
			*issues = append(*issues, ValidationError{
				Field:    "Server.AnnouncePorts",
				Message:  fmt.Sprintf("Announce port %d is duplicated; the run ignores the duplicate.", port),
				Severity: SeverityWarning,
			})
		}
		seen[port] = true
		if port == common.AnnouncePort {
			hasDefault = true
		}
	}
	if !hasDefault {
		*issues = append(*issues, ValidationError{
			Field:    "Server.AnnouncePorts",
			Message:  fmt.Sprintf("Without port %d, servers configured with the default announce port will not be discovered.", common.AnnouncePort),
			Severity: SeverityWarning,
		})
	}
}

func validateMulticastGroups(issues *[]ValidationError, groups []string) {
	seen := make(map[string]bool, len(groups))
	hasDefault := false
	for _, group := range groups {
		trimmed := strings.TrimSpace(group)
		address, err := netip.ParseAddr(trimmed)
		if err != nil || !address.Is4() || !address.IsMulticast() {
			*issues = append(*issues, ValidationError{
				Field:    "Server.AnnounceMulticastGroups",
				Message:  fmt.Sprintf("%q is not an IPv4 multicast address.", trimmed),
				Severity: SeverityError,
			})
			continue
		}
		if seen[trimmed] {
			*issues = append(*issues, ValidationError{
				Field:    "Server.AnnounceMulticastGroups",
				Message:  fmt.Sprintf("Multicast group %q is duplicated; the run deduplicates it.", trimmed),
				Severity: SeverityWarning,
			})
		}
		seen[trimmed] = true
		if trimmed == common.AnnounceMulticastGroup {
			hasDefault = true
		}
	}
	if !hasDefault {
		*issues = append(*issues, ValidationError{
			Field:    "Server.AnnounceMulticastGroups",
			Message:  fmt.Sprintf("Without group %s, servers configured with the default multicast group will not be discovered.", common.AnnounceMulticastGroup),
			Severity: SeverityWarning,
		})
	}
}

func validateCommandList(issues *[]ValidationError, field string, arguments []string) {
	for index, argument := range arguments {
		if strings.TrimSpace(argument) == "" {
			*issues = append(*issues, ValidationError{
				Field:    field,
				Message:  fmt.Sprintf("Argument %d is empty.", index+1),
				Severity: SeverityError,
			})
		}
	}
}

func warnMissingPath(issues *[]ValidationError, field string, path string) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" || trimmed == ModeAuto || strings.ContainsAny(trimmed, "%$") {
		return
	}
	if _, err := os.Stat(trimmed); err != nil {
		*issues = append(*issues, ValidationError{
			Field:    field,
			Message:  fmt.Sprintf("Path %q does not exist on this machine; it may be intended for another one.", trimmed),
			Severity: SeverityWarning,
		})
	}
}

func officialClientLauncher(executable string, goos string) bool {
	switch executable {
	case ModeAuto, "steam", "steam_wine", "steam_crossover":
		return true
	}
	return goos == "windows" && executable == "msstore"
}

func isIPv6(host string) bool {
	if host == "" {
		return false
	}
	if address, err := netip.ParseAddr(host); err == nil {
		return address.Is6()
	}
	return strings.Count(host, ":") >= 2
}

func validationGOOS(goos string) string {
	if goos == "" {
		return runtime.GOOS
	}
	return goos
}

// ValidateAnnouncePorts is the run-side half of the announce-port rule: the
// session stores each value as a uint16, so an out-of-range port would otherwise
// wrap silently.
func ValidateAnnouncePorts(r Reporter, ports []int) int {
	for _, port := range ports {
		if port < 1 || port > 65535 {
			r.Fail("Invalid announce port %d: must be between 1 and 65535.", port)
			return ErrInvalidAnnouncePorts
		}
	}
	return common.ErrSuccess
}

// ValidateAnnounceMulticastGroups is the run-side half of the multicast rule.
func ValidateAnnounceMulticastGroups(r Reporter, groups []string) int {
	for _, group := range groups {
		trimmed := strings.TrimSpace(group)
		address, err := netip.ParseAddr(trimmed)
		if err != nil || !address.Is4() || !address.IsMulticast() {
			r.Fail("Invalid multicast group %q", trimmed)
			return ErrAnnouncementMulticastGroup
		}
	}
	return common.ErrSuccess
}
