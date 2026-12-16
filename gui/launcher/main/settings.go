package main

import (
	"runtime"
	"strconv"
	"strings"

	"github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/common/game/cert"
	"github.com/luskaner/ageServer/launcher-common/launcher"
	"github.com/luskaner/ageServer/launcher-common/launcher/ops"
)

// tone is how an answer reads at a glance, and the screen paints it: green for
// what will happen, red for what will not, and yellow for what the launch only
// decides once it is running.
type tone string

const (
	// toneFact is not yes or no: a path, a number, a name. It is painted as it is.
	toneFact tone = ""
	toneYes  tone = "yes"
	toneNo   tone = "no"
	// toneAuto is a decision the launch takes later, so the text is the rule it
	// will follow instead of the word "automatic".
	toneAuto tone = "auto"
)

// answer is what a row says: the value in words, and the tone it is painted in.
type answer struct {
	text string
	tone tone
}

func fact(text string) answer { return answer{text: text} }

func yes() answer { return answer{text: "Yes", tone: toneYes} }

func no() answer { return answer{text: "No", tone: toneNo} }

// none is the empty list: not a "no" to a question, but nothing to run and
// nothing to announce, which is worth a cross of its own.
func none() answer { return answer{text: "None", tone: toneNo} }

// later is an answer the launch has not taken yet, so the text is its rule.
func later(rule string) answer { return answer{text: rule, tone: toneAuto} }

// setting is one configuration option as the "Session" screen shows it.
//
// The screen lists every option, not only the ones that differ from their
// default: what a launch will do is the whole configuration, and a person
// reading it needs to know both what it says and which layer said it. The name
// here is what the option decides, in words; the configuration key is only used
// to look up the layer it came from, and the game is not a row because the
// screen was reached by choosing it.
type setting struct {
	// key is the configuration key, as the loader names it.
	key string
	// label is what the option decides.
	label string
	// value is this run's answer.
	value func(*launcher.Configuration) answer
}

const (
	// The headings are text only: Windows 7 does not ship the colour emoji font,
	// so an emoji there would be a missing glyph instead of a label.
	generalTitle      = "General"
	certificatesTitle = "Certificates"
	serverTitle       = "Server"
	programsTitle     = "Server programs"
	clientTitle       = "Game client"
	filesTitle        = "Files"
)

// A section's icon is an id the window maps to a vector drawing. It is not the
// heading, so rewording a heading does not lose its picture; Windows 7 has no
// colour emoji font, and a font glyph would be a missing character there.
const (
	iconFiles        = "files"
	iconGeneral      = "general"
	iconCertificates = "certificates"
	iconServer       = "server"
	iconPrograms     = "programs"
	iconClient       = "client"
)

// settingsSections is the whole effective configuration, grouped.
//
// The order is the order of the questions a run asks itself: what it may change
// on the machine, what it does about certificates, what it does about the
// server, and how it launches the game.
func settingsSections(gameID string, cfg *launcher.Configuration, loaded launcher.Loaded, sources map[string]launcher.Source) []PlanSection {
	// Three answers the launch takes on its own, and that decide both what a
	// value means and whether a row is worth a line: whether the game's own
	// launcher is the one that will run, whether the game needs a standalone
	// battle server, and whether the battle server is broadcast at all.
	officialLauncher := ops.OfficialClientLauncher(cfg.Client.Executable.Path)
	needsBattleServer := ops.GameRequiresBattleServer(gameID)
	isolateMetadata := gameID != game.AoE1 && gameID != game.DoW && isolateValue(cfg.Client.Isolation.Metadata, officialLauncher)
	isolateProfiles := isolateValue(cfg.Client.Isolation.Profiles, officialLauncher)
	broadcastApplies := runtime.GOOS == "windows" && !needsBattleServer
	managerRuns := battleServerManagerRuns(cfg.Server.BattleServerManager.Run, needsBattleServer)

	var sections []PlanSection
	rowsSection := func(title, icon string, rows []PlanRow) {
		if len(rows) == 0 {
			return
		}
		sections = append(sections, PlanSection{Title: title, Icon: icon, Rows: rows})
	}
	section := func(title, icon string, settings []setting) {
		if len(settings) == 0 {
			return
		}
		rows := make([]PlanRow, 0, len(settings))
		for _, entry := range settings {
			value := entry.value(cfg)
			rows = append(rows, PlanRow{
				Label: entry.label,
				Value: value.text,
				Tone:  string(value.tone),
				// A row whose key no layer set is a default, and it says so.
				Source: string(sourceOf(sources, entry.key)),
			})
		}
		rowsSection(title, icon, rows)
	}

	// The files are not settings: two rows say which file is in charge, and
	// "def" is what is left when there is none to read.
	rowsSection(filesTitle, iconFiles, []PlanRow{
		fileRow("Main configuration", loaded.MainFile),
		fileRow("Game configuration", loaded.GameFile),
	})

	general := []setting{
		{"Config.CanUseInternet", "Reach the internet when needed",
			func(c *launcher.Configuration) answer { return yesNo(c.Config.CanUseInternet) }},
		{"Config.Log", "Write a log file",
			func(c *launcher.Configuration) answer { return yesNo(c.Config.Log) }},
		{"Config.CanAddHost", "Point the official domain to the server",
			func(c *launcher.Configuration) answer { return yesNo(c.Config.CanAddHost) }},
		{"Config.SetupCommand", "Commands run after setup",
			func(c *launcher.Configuration) answer { return orNone(c.Config.SetupCommand) }},
		{"Config.RevertCommand", "Commands run after revert",
			func(c *launcher.Configuration) answer { return orNone(c.Config.RevertCommand) }},
	}
	if broadcastApplies {
		general = append(general, setting{
			"Config.CanBroadcastBattleServer", "Broadcast the battle server",
			func(c *launcher.Configuration) answer { return whenNeeded(c.Config.CanBroadcastBattleServer) },
		})
	}
	section(generalTitle, iconGeneral, general)

	certificates := []setting{
		{"Config.Certificate.CanTrustInPc", "Trust the certificate in the system store",
			func(c *launcher.Configuration) answer { return trustStore(c.Config.Certificate.CanTrustInPc) }},
	}
	// Only a game with its own certificate store has something to trust there;
	// the value may come from the global document or this game's override.
	if cert.HasCA(gameID) {
		certificates = append(certificates, setting{
			"Config.Certificate.CanTrustInGame", "Trust the certificate in the game",
			func(c *launcher.Configuration) answer { return yesNo(c.Config.Certificate.CanTrustInGame) },
		})
	}
	section(certificatesTitle, iconCertificates, certificates)

	section(serverTitle, iconServer, []setting{
		{"Server.Start", "Start a server",
			func(c *launcher.Configuration) answer {
				return onOffAuto(c.Server.Start, "Search the network while you choose a server")
			}},
		{"Server.Stop", "Stop the server on exit",
			func(c *launcher.Configuration) answer {
				return onOffAuto(c.Server.Stop, "When this run started it")
			}},
		{"Server.Host", "Server to connect to",
			func(c *launcher.Configuration) answer { return serverHost(c.Server.Host) }},
		{"Server.Games", "Games served",
			func(c *launcher.Configuration) answer { return servedGames(c.Server.Games, gameID) }},
		{"Server.SingleAutoSelect", "Auto-select the only server found",
			func(c *launcher.Configuration) answer { return yesNo(c.Server.SingleAutoSelect) }},
		{"Server.StartWithoutConfirmation", "Start the server without asking",
			func(c *launcher.Configuration) answer { return yesNo(c.Server.StartWithoutConfirmation) }},
	})

	programs := []setting{
		{"Server.Executable", "Server program",
			func(c *launcher.Configuration) answer { return orAutomatic(c.Server.Executable.Path) }},
		{"Server.ExecutableArgs", "Server arguments",
			func(c *launcher.Configuration) answer { return orNone(c.Server.Args) }},
		{"Server.AnnouncePorts", "Announced ports",
			func(c *launcher.Configuration) answer { return portList(c.Server.AnnouncePorts) }},
		{"Server.AnnounceMulticastGroups", "Multicast groups",
			func(c *launcher.Configuration) answer { return orNone(c.Server.AnnounceMulticastGroups) }},
		{"Server.Api.Host", "External API server",
			func(c *launcher.Configuration) answer { return apiHost(c.Server.Api.Host) }},
		{"Server.BattleServerManager.Run", "Battle server manager",
			func(c *launcher.Configuration) answer {
				return managerMode(c.Server.BattleServerManager.Run, needsBattleServer)
			}},
	}
	if managerRuns {
		programs = append(programs,
			setting{"Server.BattleServerManager.Executable", "Manager program",
				func(c *launcher.Configuration) answer {
					return orAutomatic(c.Server.BattleServerManager.Executable.Path)
				}},
			setting{"Server.BattleServerManager.ExecutableArgs", "Manager arguments",
				func(c *launcher.Configuration) answer { return orNone(c.Server.BattleServerManager.Args) }},
		)
	}
	section(programsTitle, iconPrograms, programs)

	client := []setting{
		{"Client.Executable", "How the game is launched",
			func(c *launcher.Configuration) answer { return orAutomatic(c.Client.Executable.Path) }},
		{"Client.ExecutableArgs", "Game arguments",
			func(c *launcher.Configuration) answer { return orNone(c.Client.Args) }},
		{"Client.Path", "Game folder",
			func(c *launcher.Configuration) answer { return orAutomatic(c.Client.Path) }},
	}
	// "required" is shown resolved rather than as the word, because what it means
	// depends on the launcher this run will use. AoE: DE has no metadata to
	// isolate, so not even a row for it.
	if gameID != game.AoE1 && gameID != game.DoW {
		client = append(client, setting{"Client.Isolation.Metadata", "Isolate the metadata",
			func(c *launcher.Configuration) answer {
				return isolation(c.Client.Isolation.Metadata, officialLauncher)
			}})
	}
	client = append(client, setting{"Client.Isolation.Profiles", "Isolate the profiles",
		func(c *launcher.Configuration) answer {
			return isolation(c.Client.Isolation.Profiles, officialLauncher)
		}})
	// The folder is where the isolated data goes: with nothing isolated there is
	// no folder to name, and the row would only say that.
	if isolateMetadata || isolateProfiles {
		client = append(client, setting{"Client.Isolation.Path", "Isolated data folder",
			func(c *launcher.Configuration) answer { return isolationFolder(c.Client.Isolation.Path) }})
	}
	section(clientTitle, iconClient, client)

	return sections
}

// fileRow is one of the two rows that name a configuration file. A file that was
// read is a fact; a missing one leaves the built-in defaults, which is an answer
// of its own, so it is painted like one.
func fileRow(label string, path string) PlanRow {
	value := fact(path)
	if path == "" {
		value = fact("None found, the defaults are used")
	}
	return PlanRow{
		Label:  label,
		Value:  value.text,
		Tone:   string(value.tone),
		Source: string(fileLayer(path)),
	}
}

// fileLayer is the layer of a file row: a file that was read is what spoke, and
// one that is missing leaves the built-in defaults in charge.
func fileLayer(path string) launcher.Source {
	if path == "" {
		return launcher.SourceDefault
	}
	return launcher.SourceFile
}

// sourceOf is the layer a row came from. A row that is not a configuration
// setting (the files themselves) has no layer, and a key no layer set is the
// built-in default.
func sourceOf(sources map[string]launcher.Source, key string) launcher.Source {
	if key == "" {
		return ""
	}
	if source, ok := sources[key]; ok {
		return source
	}
	return launcher.SourceDefault
}

func yesNo(value bool) answer {
	if value {
		return yes()
	}
	return no()
}

// onOffAuto is a setting whose "auto" is a decision the launch takes on its own,
// so the row says the rule instead of the word.
func onOffAuto(value string, rule string) answer {
	switch value {
	case launcher.ModeAuto:
		return later(rule)
	case launcher.ModeTrue:
		return yes()
	default:
		return no()
	}
}

// whenNeeded is a setting that is either left to the run or never done.
func whenNeeded(value string) answer {
	if value == launcher.ModeAuto {
		return later("When the run needs it")
	}
	return no()
}

// trustStore names the store a certificate goes into, and leaves "auto" as the
// rule that will pick one.
func trustStore(value string) answer {
	switch value {
	case launcher.ModeAuto:
		platformDefault := "This computer"
		if runtime.GOOS == "darwin" {
			platformDefault = "This user"
		}
		return later(platformDefault)
	case "local":
		return fact("This computer")
	case "user":
		return fact("This user")
	default:
		return no()
	}
}

// isolateValue is the run's own reading of "required": it is the game's own
// launcher that needs the isolation, and a custom one does not.
func isolateValue(value string, officialLauncher bool) bool {
	return ops.ResolveIsolateValue(value, officialLauncher)
}

// isolation says what the run will do, and why, because "required" only means
// "with the game's own launcher" and this run may use a custom one.
func isolation(value string, officialLauncher bool) answer {
	if value == isolationRequired {
		if officialLauncher {
			return answer{text: "Yes, the game's own launcher needs it", tone: toneYes}
		}
		return answer{text: "No, only the game's own launcher needs it", tone: toneNo}
	}
	return yesNo(value == launcher.ModeTrue)
}

// orAutomatic is a value the launch finds by itself, so the row says what it
// looks for instead of "automatic".
func orAutomatic(value string) answer {
	if value == launcher.ModeAuto || value == "" {
		return later("Found by the launch")
	}
	return fact(value)
}

func orNone(values []string) answer {
	if len(values) == 0 {
		return none()
	}
	return fact(strings.Join(values, " "))
}

func portList(values []int) answer {
	if len(values) == 0 {
		return none()
	}
	ports := make([]string, 0, len(values))
	for _, port := range values {
		ports = append(ports, strconv.Itoa(port))
	}
	return fact(strings.Join(ports, ", "))
}

// servedGames says what the server will serve. An empty list is the single-game
// behaviour, and it is the game that was chosen, so it says so without repeating
// its name.
func servedGames(values []string, gameID string) answer {
	if len(values) == 0 || (len(values) == 1 && values[0] == gameID) {
		return fact("Only the game being launched")
	}
	return fact(strings.Join(values, ", "))
}

// apiHost: the API is embedded in the server unless a separate one is named.
func apiHost(value string) answer {
	if launcher.ServerApiSeparate(value) {
		return fact(value)
	}
	return fact("Embedded in the server")
}

// serverHost: "0.0.0.0" is the flag's way of saying no host was named, so the
// row says what the launch will do instead of an address nobody typed.
func serverHost(value string) answer {
	if value == "" || value == "0.0.0.0" {
		return later("Looked for when a server is needed")
	}
	return fact(value)
}

// isolationFolder: an empty folder is the working directory, not a decision the
// launch takes later.
func isolationFolder(value string) answer {
	if value == "" {
		return fact("The working directory")
	}
	return orAutomatic(value)
}

// managerMode says whether the battle server manager runs, which is the game's
// question: only some games need a standalone battle server.
func managerMode(value string, needsBattleServer bool) answer {
	switch value {
	case launcher.ModeTrue:
		return answer{text: "Always", tone: toneYes}
	case isolationRequired:
		if needsBattleServer {
			return answer{text: "Yes, this game needs a battle server", tone: toneYes}
		}
		if runtime.GOOS == "darwin" {
			// A Windows build through Wine may need one too, and which build was
			// found is only known during the launch.
			return later("Only when the game needs it")
		}
		return answer{text: "No, this game does not need one", tone: toneNo}
	default:
		return answer{text: "Never", tone: toneNo}
	}
}

// battleServerManagerRuns is the same decision session.Run takes, for the cases
// that do not need the game executable to be found first.
func battleServerManagerRuns(value string, needsBattleServer bool) bool {
	switch value {
	case launcher.ModeTrue:
		return true
	case isolationRequired:
		return needsBattleServer || runtime.GOOS == "darwin"
	default:
		return false
	}
}
