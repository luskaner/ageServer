package assistant

import (
	"fmt"
	"strings"

	agegame "github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/config-assistant/launchercfg"
)

// decisionSource says whether a value came from the automatic setup, the user,
// or the launcher's default.
func (s *Assistant) decisionSource(user bool) string {
	if user {
		return "user"
	}
	if s.mode == ModeSimple {
		return "automatic"
	}
	return "default"
}

// decisionsLocked is what the summary shows next to the files it wrote: each
// effective value and who decided it, so an automatic run does not look like a
// list of choices the user made.
func (s *Assistant) decisionsLocked(useEmu bool) []Decision {
	decisions := []Decision{
		{Label: "Setup", Value: modeLabel(s.mode), Source: "user"},
		{Label: "Game", Value: gameDecisionValue(s), Source: s.decisionSource(s.userGame)},
		{Label: "Game folder", Value: gameFolderDecisionValue(s), Source: s.decisionSource(s.userGameDir)},
		{Label: "Emulator", Value: emulatorDecisionValue(useEmu), Source: s.decisionSource(s.userGameDir)},
		{Label: "userData", Value: isolationDecisionValue(s), Source: s.decisionSource(s.userIsolation)},
		{Label: "Battle server", Value: battleServerDecisionValue(s), Source: s.decisionSource(s.userBattle)},
	}
	if s.generalLoaded {
		serverArgsSource := s.decisionSource(s.userGeneral)
		if useEmu && !s.userGeneral {
			serverArgsSource = "automatic"
		}
		decisions = append(decisions,
			Decision{Label: "Server", Value: serverDecisionValue(s.general), Source: s.decisionSource(s.userGeneral)},
			Decision{Label: "Server arguments", Value: serverArgsDecisionValue(s, useEmu), Source: serverArgsSource},
			Decision{Label: "Connection", Value: connectionDecisionValue(s.general, s.certificateModeLocked()), Source: s.decisionSource(s.userGeneral)},
		)
	}
	if useEmu {
		decisions = append(decisions,
			Decision{Label: "Account", Value: accountDecisionValue(s), Source: s.decisionSource(s.userAccount)},
			Decision{Label: "DLCs", Value: dlcDecisionValue(s), Source: s.decisionSource(s.userDLCs)},
		)
	}
	if s.mode == ModeSimple {
		// The simple summary shows only what the user actually decided: the
		// rest was filled in by the assistant and would read as a list of
		// choices nobody made.
		chosen := make([]Decision, 0, len(decisions))
		for _, decision := range decisions {
			if decision.Source == "user" {
				chosen = append(chosen, decision)
			}
		}
		return chosen
	}
	return decisions
}

func modeLabel(mode string) string {
	if mode == ModeSimple {
		return "Simple (automatic where possible)"
	}
	return "Advanced"
}

func gameDecisionValue(s *Assistant) string {
	if s.gameID == "" {
		return "Not selected"
	}
	if s.gameName() == "" {
		return s.gameID
	}
	return s.gameName()
}

func (s *Assistant) gameName() string {
	if info, ok := agegame.InfoFor(s.gameID); ok {
		return info.Name
	}
	return ""
}

func gameFolderDecisionValue(s *Assistant) string {
	switch s.gameSource {
	case GameSourceAuto:
		return "Automatic (official launcher)"
	case GameSourceSteamOfficial:
		return "Steam (official launcher)"
	case GameSourceStore:
		if s.gameDir != "" {
			return "Microsoft Store: " + s.gameDir
		}
		return "Microsoft Store (official launcher)"
	case GameSourceSteamWine:
		return "Steam (Wine): official launcher"
	case GameSourceSteamCrossOver:
		return "Steam (CrossOver): official launcher"
	}
	if s.gameDir == "" {
		return "Not selected"
	}
	return s.gameDir
}

func emulatorDecisionValue(useEmu bool) string {
	if useEmu {
		return "Goldberg emulator"
	}
	return "Not used (official launcher)"
}

func isolationDecisionValue(s *Assistant) string {
	if !s.isolation.Isolate {
		return "Shared (the real profile)"
	}
	if s.isolation.Auto {
		return "Isolated (base derived by the launcher)"
	}
	return "Isolated: " + s.isolation.Base
}

func battleServerDecisionValue(s *Assistant) string {
	if !s.battleServer.enabled {
		return "Not configured"
	}
	if strings.EqualFold(s.battleServer.exe, "auto") {
		return "Automatic (the manager finds it)"
	}
	return s.battleServer.exe
}

func serverDecisionValue(general launchercfg.General) string {
	return fmt.Sprintf("Start %s, stop %s", general.Start, general.Stop)
}

func serverArgsDecisionValue(s *Assistant, useEmu bool) string {
	if useEmu {
		return "Automatic with the emulator: " + strings.Join(s.general.ServerArgs, " ")
	}
	return "Left as found in the document"
}

func connectionDecisionValue(general launchercfg.General, certificateMode string) string {
	if certificateMode == CertificateModeEmulator {
		return fmt.Sprintf("Log %s, certificate Emulator (not stored on this PC), internet %s", onOff(general.Log), onOff(general.CanUseInternet))
	}
	return fmt.Sprintf("Log %s, trust %s, internet %s", onOff(general.Log), general.CanTrustInPc, onOff(general.CanUseInternet))
}

func accountDecisionValue(s *Assistant) string {
	name := strings.TrimSpace(s.user.AccountName)
	if name == "" {
		name = "(generated)"
	}
	if strings.TrimSpace(s.user.AccountSteamID) == "" {
		return name + " / random Steam ID"
	}
	return name + " / " + strings.TrimSpace(s.user.AccountSteamID)
}

func dlcDecisionValue(s *Assistant) string {
	if s.unlockAll {
		return "unlock_all"
	}
	return fmt.Sprintf("%d selected", len(s.dlcs))
}

func onOff(value bool) string {
	if value {
		return "on"
	}
	return "off"
}
