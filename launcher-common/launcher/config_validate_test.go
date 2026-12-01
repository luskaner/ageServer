package launcher

import (
	"testing"

	"github.com/luskaner/ageServer/common/game"
)

func validMainConfiguration() Configuration {
	configuration := Configuration{}
	configuration.Config.CanBroadcastBattleServer = ModeAuto
	configuration.Config.Certificate.CanTrustInPc = "auto"
	configuration.Server.Start = ModeAuto
	configuration.Server.Stop = ModeAuto
	configuration.Server.Executable.Path = ModeAuto
	configuration.Server.Executable.Args = []string{"-e", "{Game}", "--id", "{Id}"}
	configuration.Server.Host = "0.0.0.0"
	configuration.Server.AnnouncePorts = []int{31978}
	configuration.Server.AnnounceMulticastGroups = []string{"239.31.97.8"}
	configuration.Server.Api.Host = "0.0.0.0"
	configuration.Server.BattleServerManager.Run = ModeFalse
	configuration.Server.BattleServerManager.Executable.Path = ModeAuto
	configuration.Server.BattleServerManager.Executable.Args = []string{"-e", "{Game}", "-r"}
	return configuration
}

func validGameConfiguration() Configuration {
	configuration := validMainConfiguration()
	configuration.Client.Executable.Path = ModeAuto
	configuration.Client.Isolation.Metadata = modeRequired
	configuration.Client.Isolation.Profiles = modeRequired
	configuration.Client.Isolation.Path = ModeAuto
	configuration.Client.Path = ModeAuto
	return configuration
}

func hasIssue(issues []ValidationError, field string, severity Severity) bool {
	for _, issue := range issues {
		if issue.Field == field && issue.Severity == severity {
			return true
		}
	}
	return false
}

func TestValidateMainAcceptsDefaults(t *testing.T) {
	issues := ValidateMain(validMainConfiguration(), ValidationContext{GOOS: "windows"})
	if hasIssue(issues, "Server.ExecutableArgs", SeverityError) {
		t.Fatalf("ValidateMain() rejected the default arguments: %+v", issues)
	}
}

func TestValidateMainRejectsOutOfRangePort(t *testing.T) {
	configuration := validMainConfiguration()
	configuration.Server.AnnouncePorts = []int{70000}
	issues := ValidateMain(configuration, ValidationContext{GOOS: "windows"})
	if !hasIssue(issues, "Server.AnnouncePorts", SeverityError) {
		t.Fatalf("ValidateMain() accepted 70000: %+v", issues)
	}
}

func TestValidateMainRequiresHostWhenNotStarting(t *testing.T) {
	configuration := validMainConfiguration()
	configuration.Server.Start = ModeFalse
	configuration.Server.Host = ""
	issues := ValidateMain(configuration, ValidationContext{GOOS: "windows"})
	if !hasIssue(issues, "Server.Host", SeverityError) {
		t.Fatalf("ValidateMain() accepted an empty host: %+v", issues)
	}
}

func TestValidateMainRejectsIPv6Hosts(t *testing.T) {
	configuration := validMainConfiguration()
	configuration.Server.Api.Host = "::1"
	issues := ValidateMain(configuration, ValidationContext{GOOS: "windows"})
	if !hasIssue(issues, "Server.Api.Host", SeverityError) {
		t.Fatalf("ValidateMain() accepted an IPv6 API host: %+v", issues)
	}
}

func TestValidateMainRejectsUnknownGameAndDuplicates(t *testing.T) {
	configuration := validMainConfiguration()
	configuration.Server.Games = []string{"age2", "age2", "unknown"}
	issues := ValidateMain(configuration, ValidationContext{GOOS: "windows"})
	if !hasIssue(issues, "Server.Games", SeverityError) {
		t.Fatalf("ValidateMain() accepted invalid games: %+v", issues)
	}
}

func TestValidateGameOfficialLauncherRules(t *testing.T) {
	configuration := validGameConfiguration()
	configuration.Client.Executable.Path = "msstore"
	if issues := ValidateGame(configuration, ValidationContext{GameID: game.AoE2, GOOS: "linux"}); !hasIssue(issues, "Client.Executable", SeverityError) {
		t.Fatalf("ValidateGame() accepted msstore on Linux: %+v", issues)
	}
	if issues := ValidateGame(configuration, ValidationContext{GameID: game.AoM, GOOS: "windows"}); !hasIssue(issues, "Client.Executable", SeverityError) {
		t.Fatalf("ValidateGame() accepted msstore for AoM: %+v", issues)
	}
	configuration.Client.Executable.Path = "steam"
	if issues := ValidateGame(configuration, ValidationContext{GameID: game.AoE3, GOOS: "darwin"}); !hasIssue(issues, "Client.Executable", SeverityError) {
		t.Fatalf("ValidateGame() accepted steam for AoE3 on macOS: %+v", issues)
	}
}

func TestValidateGameOfficialLauncherRequiresIsolation(t *testing.T) {
	configuration := validGameConfiguration()
	configuration.Client.Isolation.Profiles = ModeFalse
	issues := ValidateGame(configuration, ValidationContext{GameID: game.AoE2, GOOS: "windows"})
	if !hasIssue(issues, "Client.Isolation.Profiles", SeverityError) {
		t.Fatalf("ValidateGame() accepted a disabled isolation with an official launcher: %+v", issues)
	}
}

func TestValidateGameCustomLauncherRequiresIsolationPath(t *testing.T) {
	configuration := validGameConfiguration()
	configuration.Client.Executable.Path = "/opt/game/launcher"
	configuration.Client.Path = "/opt/game"
	configuration.Client.Isolation.Metadata = ModeTrue
	configuration.Client.Isolation.Profiles = ModeFalse
	issues := ValidateGame(configuration, ValidationContext{GameID: game.AoE3, GOOS: "linux"})
	if !hasIssue(issues, "Client.Isolation.Path", SeverityError) {
		t.Fatalf("ValidateGame() accepted auto isolation path on Linux: %+v", issues)
	}
	configuration.Client.Isolation.Path = ""
	issues = ValidateGame(configuration, ValidationContext{GameID: game.AoE3, GOOS: "linux"})
	if !hasIssue(issues, "Client.Isolation.Path", SeverityError) {
		t.Fatalf("ValidateGame() accepted an empty isolation path on Linux: %+v", issues)
	}
}

func TestValidateGameCustomLauncherNeedsClientPathForCA(t *testing.T) {
	configuration := validGameConfiguration()
	configuration.Client.Executable.Path = "/opt/game/launcher"
	configuration.Client.Path = ModeAuto
	configuration.Client.Isolation.Metadata = ModeFalse
	configuration.Client.Isolation.Profiles = ModeFalse
	issues := ValidateGame(configuration, ValidationContext{GameID: game.AoE2, GOOS: "windows"})
	if !hasIssue(issues, "Client.Path", SeverityError) {
		t.Fatalf("ValidateGame() accepted an auto client path for a custom launcher: %+v", issues)
	}
}

func TestValidateGameWithoutCertificateStoreDoesNotRequireClientPath(t *testing.T) {
	configuration := validGameConfiguration()
	configuration.Client.Executable.Path = "/opt/game/launcher"
	configuration.Client.Path = ModeAuto
	configuration.Client.Isolation.Metadata = ModeFalse
	configuration.Client.Isolation.Profiles = ModeFalse
	issues := ValidateGame(configuration, ValidationContext{GameID: game.AoE4, GOOS: "windows"})
	if hasIssue(issues, "Client.Path", SeverityError) {
		t.Fatalf("ValidateGame() required a client path for a game without a certificate store: %+v", issues)
	}
}

func TestValidateGameWithoutMetadataIgnoresIt(t *testing.T) {
	for _, metadata := range []string{"nonsense", ModeTrue} {
		configuration := validGameConfiguration()
		configuration.Client.Executable.Path = "/opt/game/launcher"
		configuration.Client.Path = ModeAuto
		configuration.Client.Isolation.Metadata = metadata
		configuration.Client.Isolation.Profiles = ModeFalse
		configuration.Client.Isolation.Path = ModeAuto
		issues := ValidateGame(configuration, ValidationContext{GameID: game.AoE1, GOOS: "linux"})
		if hasIssue(issues, "Client.Isolation.Metadata", SeverityError) {
			t.Errorf("ValidateGame() validated metadata %q for a game that has none: %+v", metadata, issues)
		}
		if hasIssue(issues, "Client.Isolation.Path", SeverityError) {
			t.Errorf("ValidateGame() required an isolation path for ignored metadata %q: %+v", metadata, issues)
		}
	}
}

func TestValidateGameEmptyCommandArgument(t *testing.T) {
	configuration := validGameConfiguration()
	configuration.Config.SetupCommand = []string{"cmd", ""}
	issues := ValidateGame(configuration, ValidationContext{GameID: game.AoE2, GOOS: "windows"})
	if !hasIssue(issues, "Config.SetupCommand", SeverityError) {
		t.Fatalf("ValidateGame() accepted an empty command argument: %+v", issues)
	}
}

func TestValidateGameRejectsGamesMissingTheGame(t *testing.T) {
	configuration := validGameConfiguration()
	configuration.Server.Games = []string{game.AoE2}
	issues := ValidateGame(configuration, ValidationContext{GameID: game.AoE3, GOOS: "windows"})
	if !hasIssue(issues, "Server.Games", SeverityError) {
		t.Fatalf("ValidateGame() accepted Server.Games without the game: %+v", issues)
	}
}

func TestValidateAnnouncePortsRunSide(t *testing.T) {
	reporter := &recordingReporter{}
	if code := ValidateAnnouncePorts(reporter, []int{31978}); code != 0 {
		t.Fatalf("ValidateAnnouncePorts() = %d, want success", code)
	}
	if code := ValidateAnnouncePorts(reporter, []int{70000}); code != ErrInvalidAnnouncePorts {
		t.Fatalf("ValidateAnnouncePorts() = %d, want %d", code, ErrInvalidAnnouncePorts)
	}
}
