package main

import (
	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/launcher-common/launcher"
)

// exitText is what the result screen says about a run that ended on a code.
//
// Every code the shared launcher can produce has an entry, including the ones
// this window does not normally see: a code without text would reach the user as
// a number. TestExitTableCoversEveryCode fails when a code is added to
// launcher-common and not given a sentence here, which is what keeps the table
// complete instead of merely tidy.
var exitText = map[int]string{
	common.ErrSuccess:     "Done.",
	common.ErrGeneral:     "The launcher stopped on an unexpected error.",
	common.ErrSyntax:      "The command line could not be understood.",
	common.ErrSignal:      "Stopped by a signal.",
	common.ErrPidLock:     "Another launch is already running.",
	common.ErrFileLog:     "The launcher could not open its log file.",
	common.ErrConfigParse: "The configuration could not be loaded.",

	launcher.ErrInvalidCanTrustCertificate:           "The certificate trust setting is not valid.",
	launcher.ErrInvalidCanBroadcastBattleServer:      "The battle server broadcast setting is not valid.",
	launcher.ErrInvalidServerStart:                   "The server start setting is not valid.",
	launcher.ErrInvalidServerStop:                    "The server stop setting is not valid.",
	launcher.ErrInvalidServerHost:                    "The server host is not valid or cannot be reached.",
	launcher.ErrGameAlreadyRunning:                   "The game is already running.",
	launcher.ErrGameLauncherNotFound:                 "The game launcher could not be found.",
	launcher.ErrGameLauncherStart:                    "The game launcher could not be started.",
	launcher.ErrServerExecutable:                     "The server executable could not be found.",
	launcher.ErrServerConnectSecure:                  "The server could not be reached securely.",
	launcher.ErrServerUnreachable:                    "The server could not be reached.",
	launcher.ErrServerCertMissingExpired:             "The server certificate is missing or about to expire.",
	launcher.ErrServerCertDirectory:                  "The server certificate folder could not be found.",
	launcher.ErrServerCertCreate:                     "The server certificate pair could not be generated.",
	launcher.ErrServerStart:                          "The server could not be started.",
	launcher.ErrConfigIpMap:                          "The hosts file could not be updated.",
	launcher.ErrGameUnsupportedLauncherCombo:         "That combination of game and launcher is not supported.",
	launcher.ErrConfigIpMapAdd:                       "The hosts entry could not be added.",
	launcher.ErrConfigCertAdd:                        "The certificate could not be added.",
	launcher.ErrConfigCACertAdd:                      "The CA certificate could not be added.",
	launcher.ErrConfigCert:                           "The certificate could not be set up.",
	launcher.ErrReadCert:                             "The certificate could not be read from the server.",
	launcher.ErrTrustCert:                            "The certificate could not be trusted.",
	launcher.ErrMetadataProfilesSetup:                "The metadata or profile isolation could not be set up.",
	launcher.ErrAgentStart:                           "The privileged helper could not be started.",
	launcher.ErrInvalidClientPath:                    "A client path is not valid.",
	launcher.ErrInvalidServerArgs:                    "The server arguments are not valid.",
	launcher.ErrInvalidServerPath:                    "The server path is not valid.",
	launcher.ErrInvalidClientArgs:                    "The client arguments are not valid.",
	launcher.ErrInvalidSetupCommand:                  "The setup command is not valid.",
	launcher.ErrInvalidRevertCommand:                 "The revert command is not valid.",
	launcher.ErrInvalidIsolationPath:                 "The isolation path is not valid.",
	launcher.ErrSetupCommand:                         "The setup command failed.",
	launcher.ErrAnnouncementMulticastGroup:           "A multicast group is not valid.",
	launcher.ErrCertMismatch:                         "The certificate does not match the server.",
	launcher.ErrInvalidServerBattleServerManagerRun:  "The battle server manager setting is not valid.",
	launcher.ErrInvalidServerBattleServerManagerArgs: "The battle server manager arguments are not valid.",
	launcher.ErrBattleServerManagerRun:               "The battle server manager could not be run.",
	launcher.ErrInvalidIsolateMetadata:               "The metadata isolation setting is not valid.",
	launcher.ErrInvalidIsolateProfiles:               "The profile isolation setting is not valid.",
	launcher.ErrRequiredIsolation:                    "Profiles and metadata must be isolated with an official launcher.",
	launcher.ErrGameConfigParse:                      "The game configuration could not be loaded.",
	launcher.ErrFlushCache:                           "The cache could not be flushed.",
	launcher.ErrInvalidDialog:                        "The dialog setting is not valid.",
	launcher.ErrServerStartCanceled:                  "Canceled: the server start was not confirmed.",
	launcher.ErrCanceled:                             "Canceled.",
	launcher.ErrReadSigKey:                           "The server signing key could not be read.",
	launcher.ErrConfigSigKeyAdd:                      "The signing key could not be left for the client.",
	launcher.ErrInvalidServerApiHost:                 "The API server host is not valid.",
	launcher.ErrApiServerUnreachable:                 "The API server could not be reached.",
	launcher.ErrReadApiCACert:                        "The API server certificate could not be read.",
}

// cancelations are the codes that mean the run did not happen because it was
// stopped, not because something broke. The result screen says "canceled", not
// "failed", and a run that started its own server is not one of these.
var cancelations = map[int]bool{
	launcher.ErrCanceled:            true,
	common.ErrSignal:                true,
	launcher.ErrServerStartCanceled: true,
}

// textFor returns the sentence for a code and whether it is a cancelation. A
// code without an entry is still shown as its number rather than swallowed, and
// the test above is what keeps that from happening.
func textFor(code int) (string, bool) {
	if text, ok := exitText[code]; ok {
		return text, cancelations[code]
	}
	return "The launch ended with an unknown exit code.", cancelations[code]
}
