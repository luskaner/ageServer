package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	mapset "github.com/deckarep/golang-set/v3"
	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/common/game"
	gameExecutor "github.com/luskaner/ageServer/common/game/executor"
	"github.com/luskaner/ageServer/launcher-common/launcher"
	"github.com/luskaner/ageServer/launcher-common/launcher/ops"
	"github.com/luskaner/ageServer/launcher-common/launcher/server"
	"github.com/luskaner/ageServer/launcher-common/launcher/session"
	"github.com/spf13/pflag"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// GameView is one game as the first screen paints it: the catalog entry and the
// configuration files that exist for it, so the screen names the file it found
// instead of only saying that it found one.
type GameView struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Code           string `json:"code"`
	MainConfigPath string `json:"mainConfigPath"`
	GameConfigPath string `json:"gameConfigPath"`
}

// RunOptions carries what this run decides, from the answer of a missing-server
// question or from the recovery of a missing path: every non-empty field becomes
// a flag of that run, and nothing is written to config.toml. Empty leaves the
// flag untouched, so the file decides.
type RunOptions struct {
	ServerStart   string `json:"serverStart"`
	ServerStop    string `json:"serverStop"`
	ServerHost    string `json:"serverHost"`
	ClientExe     string `json:"clientExe"`
	ClientPath    string `json:"clientPath"`
	IsolationPath string `json:"isolationPath"`
}

// chose reports whether this window set the option that decides one setting. It
// is what tells a value picked here from one that came with the invocation: both
// arrive as flags, and only the second can be found in a shortcut or a script.
func (o RunOptions) chose(key string) bool {
	switch key {
	case "Server.Start":
		return o.ServerStart != ""
	case "Server.Stop":
		return o.ServerStop != ""
	case "Server.Host":
		return o.ServerHost != ""
	case "Client.Executable":
		return o.ClientExe != ""
	case "Client.Path":
		return o.ClientPath != ""
	case "Client.Isolation.Path":
		return o.IsolationPath != ""
	}
	return false
}

// MissingKind names what a run could not find, so the window offers its answers
// without parsing a message.
type MissingKind string

const (
	MissingClientExecutable MissingKind = "clientExecutable"
	MissingClientPath       MissingKind = "clientPath"
	MissingIsolationPath    MissingKind = "isolationPath"
	// MissingServer is a run that could not reach, secure or certify the server
	// it was going to use, and whose own server is the answer: it is offered only
	// where the configuration was not already going to start one.
	MissingServer MissingKind = "server"
	// MissingServerHost is the same failure with a host the configuration pins:
	// the answer there is to stop using it and search again, because a run told
	// to use a host does not start a server of its own.
	MissingServerHost MissingKind = "serverHost"
)

// Missing is one thing a run could not find.
type Missing struct {
	Kind MissingKind `json:"kind"`
	// Keyword reports that the value came from auto/steam/…, so "search again"
	// has something to do; a path that does not exist has nothing to search.
	Keyword bool   `json:"keyword"`
	Value   string `json:"value"`
	Message string `json:"message"`
	// Ephemeral is the sentence of the answer this offers. Every answer here is a
	// decision for this run only — a flag of this invocation — so it names the
	// value the configuration keeps and where that value lives, which is the
	// difference between a window that fixed a launch and one that fixed a file.
	Ephemeral string `json:"ephemeral"`
}

// PlanRow is one fact of the session plan: what the option decides, the value
// the run will act on, and the layer that value came from. Every option is a
// row, defaults included, because what a launch does is the whole configuration
// and a person reading it has to see the one line that is not what they expect.
type PlanRow struct {
	Label string `json:"label"`
	Value string `json:"value"`
	// Tone is how the value reads at a glance: "yes" for what will happen, "no"
	// for what will not, "auto" for a decision the launch has not taken yet, and
	// empty for a value that is simply a fact (a path, a port, a name).
	Tone string `json:"tone"`
	// Source is the layer the value came from: "default", "env", "file" or
	// "flag". It is empty for a row that is not a configuration setting.
	Source string `json:"source"`
}

// PlanSection groups rows under a heading. Icon names the picture the window
// draws before the heading; it is an id, not the heading, so rewording a section
// does not lose its icon.
type PlanSection struct {
	Title string    `json:"title"`
	Icon  string    `json:"icon"`
	Rows  []PlanRow `json:"rows"`
}

// SessionPlan is what "Session" paints: the game, and the whole effective
// configuration — the files that were read merged with the process arguments,
// each value with the layer that decided it. Server says in one sentence what
// the launch will do about the server, which is the part a list of rows cannot
// say.
type SessionPlan struct {
	Game     GameView      `json:"game"`
	Server   string        `json:"server"`
	Sections []PlanSection `json:"sections"`
	Warnings []string      `json:"warnings"`
}

// ConfigurationTarget is the document and setting a failure asks a person to
// fix. Document is "main" for config.toml and "game" for the selected game's
// document; Field is the configuration key, or empty when the document itself
// is what has to be opened.
type ConfigurationTarget struct {
	Document string `json:"document"`
	Field    string `json:"field"`
}

// StartOutcome is a normal return value, not an error: Wails turns a Go error
// into a rejected RuntimeError whose code and path do not survive, and a
// validation failure happens before the run's goroutine, so there is no
// run-finished event to paint either.
type StartOutcome struct {
	OK       bool      `json:"ok"`
	ExitCode int       `json:"exitCode"`
	Message  string    `json:"message"`
	Game     bool      `json:"game"`
	Path     string    `json:"path"`
	Canceled bool      `json:"canceled"`
	Missing  []Missing `json:"missing"`
	// Configuration is where this failure can be corrected, when it is a
	// configuration failure. The result screen offers the editor only then: an
	// error about the machine has no setting to point at.
	Configuration *ConfigurationTarget `json:"configuration"`
	// Recovery is what a person can undo from the result screen for this failure,
	// in the order the screen offers it. A failure with nothing to undo leaves it
	// empty and the terminal is the whole answer.
	Recovery []RevertKind `json:"recovery"`
}

// UIState is what the window shows before its first screen: a normal start, the
// help the flags produce, or a command line that could not be parsed.
//
// Game names the game a ready command line already chose. A window started with
// --game has answered the first screen's question, so it goes straight to the
// session of that game instead of asking again.
type UIState struct {
	Kind    string `json:"kind"` // "ready" | "help" | "syntax"
	Message string `json:"message"`
	Usage   string `json:"usage"`
	Game    string `json:"game"`
	// Version is the launcher's own version, which the window shows so a bug
	// report says which build produced it.
	Version string `json:"version"`
}

// RunService is the object the frontend is bound to. It owns the one run this
// window may have at a time, the prompts it is waiting on, and the storage each
// run's flags write into.
type RunService struct {
	mu      sync.Mutex
	cliArgs []string
	version string
	report  *windowReporter
	hub     *promptHub
	startup UIState

	running bool
	// starting covers the part of a launch that happens before the run's own
	// goroutine: reading the configuration and asking the discovery, which is
	// where the missing-server question waits for an answer. Without it, closing
	// the window with that question open would find nothing to cancel and leave
	// the launch waiting for a window that is gone.
	starting    bool
	cancel      context.CancelFunc
	done        chan struct{}
	lastOutcome StartOutcome
	// searchWg registers every goroutine of the launch's server search, so the
	// answer that starts this run's own server can wait for the passes to
	// return before the server starts. It is a pointer — a WaitGroup must never
	// be copied — created with the service and recreated by every Start: each
	// launch waits on its own group, and a pass that outlives its launch
	// reports Done on the group it captured, never on the next launch's.
	searchWg *sync.WaitGroup
	// reverting covers the revert a failed launch is answered with, so a click on
	// Launch while it runs never races the helper it starts.
	reverting bool
	// alertAck is the dialog a retry is waiting on. The failure of a server
	// choice is read before the question is asked again, so the page under the
	// dialog does not move while it is on screen. It is nil when no dialog holds
	// a retry.
	alertAck chan struct{}
	// lastGame and lastConfig are what a revert addresses: the game whose
	// configuration is put back, and the isolation folder this run's metadata and
	// profiles were taken from.
	lastGame   string
	lastConfig *launcher.Configuration
}

func newRunService(version string, cliArgs []string, startup UIState) *RunService {
	startup.Version = version
	return &RunService{
		cliArgs: cliArgs,
		version: version,
		report:  &windowReporter{},
		hub:     &promptHub{},
		startup: startup,
		// The callers that drive resolveServerBeforeRun directly never pass
		// through Start, so the group of the first launch exists here already:
		// without it they would Add on a nil group.
		searchWg: &sync.WaitGroup{},
	}
}

// Startup returns how the window was invoked, which the interface shows before
// anything else.
func (s *RunService) Startup() UIState { return s.startup }

// Games returns the catalog with the configuration files that exist for each
// game. It deliberately does not call LoadConfig: that writes the resolved game
// file back into the storage, which would leave the storage of the last game
// looked at for the next one to read.
func (s *RunService) Games() []GameView {
	views := make([]GameView, 0, len(game.Catalog))
	for _, info := range game.Catalog {
		views = append(views, GameView{
			ID:             info.ID,
			Name:           info.Name,
			Code:           info.Code,
			MainConfigPath: firstExisting(launcher.ConfigPaths2File("config.toml", "")),
			GameConfigPath: firstExisting(launcher.ConfigPaths2File("config."+info.ID+".toml", "")),
		})
	}
	return views
}

// firstExisting returns the first candidate that exists, or "" when none does.
// The screen needs the path, not a boolean: it has to tell config.toml from
// resources/config.toml.
func firstExisting(candidates []string) string {
	for _, candidate := range candidates {
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return ""
}

// Resolve loads the configuration for a game and returns the plan "Session"
// paints: the files this run will read merged with the process arguments, which
// is what the run itself will use. Nothing here is the raw file and nothing is
// only the command line.
func (s *RunService) Resolve(gameID string) (SessionPlan, error) {
	var plan SessionPlan
	if !game.SupportedGames.ContainsOne(gameID) {
		return plan, fmt.Errorf("unknown game %q", gameID)
	}
	fs, values, err := s.newFlagSet(gameID, RunOptions{})
	if err != nil {
		return plan, err
	}
	reporter := &collectingReporter{}
	cfg, loaded, err := launcher.LoadConfig(fs, values, reporter)
	if err != nil {
		return plan, err
	}
	info, _ := game.InfoFor(gameID)
	return SessionPlan{
		Game: GameView{
			ID:             info.ID,
			Name:           info.Name,
			Code:           info.Code,
			MainConfigPath: loaded.MainFile,
			GameConfigPath: loaded.GameFile,
		},
		Server:   serverSentence(cfg),
		Sections: settingsSections(gameID, cfg, loaded, launcher.SettingSources(fs, loaded)),
		Warnings: reporter.warnings(),
	}, nil
}

// ConfigurationTargetFor reports where a game whose Resolve failed has to be
// corrected. Resolve returns the error itself, which Wails cannot carry fields
// through, so the picker asks this after a failure. It returns nil when the
// failure is not about the configuration.
func (s *RunService) ConfigurationTargetFor(gameID string) *ConfigurationTarget {
	if !game.SupportedGames.ContainsOne(gameID) {
		return nil
	}
	fs, values, err := s.newFlagSet(gameID, RunOptions{})
	if err != nil {
		return nil
	}
	*values.GameConfigFile = ""
	_, _, loadErr := launcher.LoadConfig(fs, values, &collectingReporter{})
	if loadErr == nil {
		return nil
	}
	out := outcomeFromLoadError(loadErr)
	return out.Configuration
}

// Defaults this screen compares against, mirroring the built-in layers of
// launcher/flags.go: a row is only worth showing when the configuration moved
// away from them.
const (
	isolationRequired = "required"
)

// serverSentence says in words what this launch will do about the server, which
// is the one thing a screen of deviations cannot express when Start is the
// default: auto is both a search and a decision that comes after it.
func serverSentence(cfg *launcher.Configuration) string {
	switch cfg.Server.Start {
	case launcher.ModeTrue:
		if len(cfg.Server.Games) > 1 {
			return "Start a server for " + strings.Join(cfg.Server.Games, ", ") + "."
		}
		return "Start a server for this game."
	case launcher.ModeFalse:
		return "Use the server at " + cfg.Server.Host + "."
	default:
		return "Search the LAN and ask which server to use; start one for this game on request."
	}
}

// Start validates the run and, when it can, performs it in the background. A
// validation failure comes back in the outcome and no run is performed; a run
// that starts returns OK and reports its result through run-finished.
//
// The launch is claimed here, before the configuration is read and the
// discovery is asked, so a second Start is refused and closing the window has
// something to cancel even while the missing-server question is open. done is
// closed when the whole launch is over, whichever of the two finishes first.
func (s *RunService) Start(gameID string, opts RunOptions) StartOutcome {
	s.mu.Lock()
	if s.running || s.starting || s.reverting {
		reverting := s.reverting
		s.mu.Unlock()
		message := "A launch is already in progress."
		if reverting {
			message = "The configuration is being put back. Try again when it ends."
		}
		return StartOutcome{
			ExitCode: common.ErrPidLock,
			Message:  message,
		}
	}
	s.starting = true
	s.lastOutcome = StartOutcome{}
	done := make(chan struct{})
	s.done = done
	// Every launch searches on a wait group of its own: a pass that outlives
	// its launch must never report Done on the group of the next one.
	s.searchWg = &sync.WaitGroup{}
	s.mu.Unlock()

	launched := false
	defer func() {
		s.mu.Lock()
		s.starting = false
		s.mu.Unlock()
		if !launched {
			s.finish(done)
		}
	}()

	if !game.SupportedGames.ContainsOne(gameID) {
		return StartOutcome{
			ExitCode: common.ErrSyntax,
			Message:  fmt.Sprintf("Unknown game %q.", gameID),
		}
	}
	// The abandoned mode and any prompt left from a previous run are this run's
	// to clear: otherwise "Launch again" would answer its first question by
	// itself.
	s.hub.reset()
	s.report.reset()
	clearTaskbarOutcome()
	// A launch that fails before it lays out its plan (a configuration that does
	// not load) still starts from a plain icon, not from the bar of the last run.
	clearTaskbarProgress()

	fs, values, err := s.newFlagSet(gameID, opts)
	if err != nil {
		return StartOutcome{ExitCode: common.ErrSyntax, Message: err.Error()}
	}
	// LoadConfig writes the game file it resolved back into the storage, so the
	// validation of this run clears it first: the previous game's file must not
	// become this game's only candidate. The resolved path is shown from this
	// call's Loaded, not re-injected as if the user had typed it.
	*values.GameConfigFile = ""
	cfg, loaded, err := launcher.LoadConfig(fs, values, &collectingReporter{})
	if err != nil {
		return outcomeFromLoadError(err)
	}
	// What a revert would address is recorded from the configuration this run
	// really used, not from the files, so the result screen can name the folder
	// the isolation was taken from.
	s.mu.Lock()
	s.lastGame = gameID
	s.lastConfig = cfg
	s.mu.Unlock()

	// The steps of the "Launch" screen are the potential work of this
	// configuration, laid out before anything runs: the discovery below is
	// already one of them.
	trackedSteps.reset(planLaunchSteps(gameID, cfg))

	// The game is found before the server is asked about, which is the order the
	// rail shows: a machine without the game is not worth a question about a
	// server. The run searches it again (that search belongs to the session), and
	// this pass is only what decides the order. A game that cannot be found here
	// is left to the run, whose failure carries the exit code the result screen
	// recovers from, and no server is asked about for a launch that cannot happen.
	askServer := true
	if cfg.Server.Start == launcher.ModeAuto {
		if where, found := locateGameFn(gameID, cfg); found {
			trackedSteps.done("game", fmt.Sprintf("Game found on %s.", where))
		} else {
			askServer = false
		}
	}

	// The server decides two things before Run: whether there is a discovery to
	// do at all, and whether "start my own" also stops it. Finding the server
	// here is what makes the missing-server question possible: with
	// serverStart=auto and nothing discovered, Run starts its own in silence.
	//
	// Whether the question was asked is what lets a failure of the answer come
	// back to it: a configuration whose server was never asked about has no
	// question to keep open, and a single-auto-select search would answer itself
	// again the moment it reopened.
	askedServer := askServer && cfg.Server.Start == launcher.ModeAuto && !cfg.Server.SingleAutoSelect
	var canceled bool
	var outcome StartOutcome
	if askServer {
		opts, canceled, outcome = s.resolveServerBeforeRun(gameID, cfg, opts, nil)
	}
	if canceled {
		// No run follows, so no step repaints the taskbar: the bar of the
		// server search under the question is taken away here.
		clearTaskbarProgress()
		return outcome
	}
	// "Start my own server" has to carry serverStop by itself: with
	// serverStart=true the run does not resolve serverStop, so the flag is what
	// reaches StartServer. It is forced only for a single-game server whose
	// configured stop is auto, which is the console's auto behaviour; forcing it
	// on a multi-game server would stop a server other games are using.
	if opts.ServerStart == launcher.ModeTrue && opts.ServerStop == "" &&
		cfg.Server.Stop == launcher.ModeAuto && len(cfg.Server.Games) <= 1 {
		opts.ServerStop = launcher.ModeTrue
	}
	fs, values, err = s.newFlagSet(gameID, opts)
	if err != nil {
		return StartOutcome{ExitCode: common.ErrSyntax, Message: err.Error()}
	}
	*values.GameConfigFile = ""

	s.mu.Lock()
	s.running = true
	s.mu.Unlock()

	ctx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	s.cancel = cancel
	s.mu.Unlock()

	launched = true
	go s.perform(ctx, cancel, done, gameID, fs, values, cfg, loaded, opts, askedServer)
	return StartOutcome{OK: true}
}

// finish closes the launch's done channel once. Both Start (a launch that never
// reached its goroutine) and the run itself end here, and the second caller is a
// no-op.
func (s *RunService) finish(done chan struct{}) {
	s.mu.Lock()
	if s.done != done {
		s.mu.Unlock()
		return
	}
	s.done = nil
	close(done)
	s.mu.Unlock()
}

// locateGameFn is the game search the window does before it asks about the server,
// so the launch finds the game first. It is a variable so a test can answer it
// without the machine's game installations.
var locateGameFn = locateGame

// locateGame finds the game the way the run will, so the launch can put the game
// search before the server question without the two disagreeing. The path is
// resolved exactly as the session resolves it: an official launcher is a keyword,
// and anything else is a path the loader expands.
func locateGame(gameID string, cfg *launcher.Configuration) (string, bool) {
	clientExecutable := cfg.Client.Executable.Path
	if !ops.OfficialClientLauncher(clientExecutable) {
		if file, resolved, err := common.ParsePath(common.EnhancedViperStringToStringSlice(clientExecutable), nil); err == nil && file != nil && !file.IsDir() {
			clientExecutable = resolved
		}
	}
	executer := gameExecutor.MakeExec(gameID, clientExecutable)
	if executer == nil {
		return "", false
	}
	return executer.String(), true
}

// searchFn is one pass of discovery under the context of the question it
// answers: the signature of ops.SearchServersWithProgress.
type searchFn func(context.Context, string, mapset.Set[netip.Addr], mapset.Set[uint16], server.Progress) []launcher.ServerCandidate

// searchServers is one pass of discovery, reporting the rounds it goes through.
// It is a variable so a test can answer it without searching a network it does
// not have. Its context is the one of the question the pass is answering: the
// answer cancels it, and a pass inside the announce window of the fallback
// returns with it instead of outliving the question. Each question captures it
// once, in resolveServerBeforeRun, and hands it to its loop: the tests swap the
// variable when a question ends, and a loop that read it per pass could read it
// concurrently with that swap.
var searchServers searchFn = ops.SearchServersWithProgress

// announceSets turns the configured announcement into what a search takes: the
// same pair session.Run builds for its own discovery.
func announceSets(cfg *launcher.Configuration) (mapset.Set[netip.Addr], mapset.Set[uint16]) {
	ports := mapset.NewThreadUnsafeSet[uint16]()
	for _, port := range cfg.Server.AnnouncePorts {
		ports.Add(uint16(port))
	}
	groups := mapset.NewThreadUnsafeSet[netip.Addr]()
	for _, group := range cfg.Server.AnnounceMulticastGroups {
		if addr, err := netip.ParseAddr(group); err == nil && addr.Is4() && addr.IsMulticast() {
			groups.Add(addr)
		}
	}
	return groups, ports
}

// knownServer is one server the search has seen, with how many rounds in a row it
// has missed: a datagram gets lost often enough that one silent round is not an
// absent server.
type knownServer struct {
	candidate launcher.ServerCandidate
	missed    int
}

// candidateKey names the server a row is about: its own id when it has one, and
// its address otherwise. An address is not an identity: a server with several
// interfaces can answer from a different one on the next pass, and keying the
// rows by address turned that into a second row for the same server.
func candidateKey(server launcher.ServerCandidate) string {
	if server.Id != "" {
		return server.Id
	}
	return server.Ip
}

// hasServerAddress reports whether the server answered from ip in a round.
func hasServerAddress(addresses []launcher.ServerAddress, ip string) bool {
	return slices.ContainsFunc(addresses, func(address launcher.ServerAddress) bool {
		return address.Ip == ip
	})
}

// preferredAddressFirst puts the address the table is already showing first: the
// list is read from the top, and the preferred address has to be that line.
func preferredAddressFirst(addresses []launcher.ServerAddress, ip string) []launcher.ServerAddress {
	for index, address := range addresses {
		if address.Ip != ip {
			continue
		}
		if index == 0 {
			return addresses
		}
		ordered := make([]launcher.ServerAddress, 0, len(addresses))
		ordered = append(ordered, address)
		ordered = append(ordered, addresses[:index]...)
		ordered = append(ordered, addresses[index+1:]...)
		return ordered
	}
	return addresses
}

// hostsOf returns the hostnames of ip in the list, so the preferred Hosts and
// the line the table paints cannot disagree.
func hostsOf(addresses []launcher.ServerAddress, ip string) []string {
	for _, address := range addresses {
		if address.Ip == ip {
			return address.Hosts
		}
	}
	return nil
}

// mergeServers folds one round into what the question has shown so far: the newest
// measurement of each server, the address it is already showing kept while that
// address still answers, the ones that have missed two rounds in a row dropped,
// and the whole thing ordered by latency.
func mergeServers(known map[string]*knownServer, round []launcher.ServerCandidate) []launcher.ServerCandidate {
	seen := make(map[string]bool, len(round))
	for _, server := range round {
		key := candidateKey(server)
		if previous, ok := known[key]; ok && previous.candidate.Ip != "" &&
			hasServerAddress(server.Addresses, previous.candidate.Ip) {
			// The interface the table is showing still answers: keep it first, so
			// the same server does not look like a new one every time another
			// interface wins by a millisecond. Only when that address stops
			// answering does the newest best take over.
			server.Ip = previous.candidate.Ip
			server.Addresses = preferredAddressFirst(server.Addresses, server.Ip)
			server.Hosts = hostsOf(server.Addresses, server.Ip)
		}
		known[key] = &knownServer{candidate: server}
		seen[key] = true
	}
	servers := make([]launcher.ServerCandidate, 0, len(known))
	for key, entry := range known {
		if !seen[key] {
			entry.missed++
			if entry.missed > 1 {
				delete(known, key)
				continue
			}
		}
		servers = append(servers, entry.candidate)
	}
	slices.SortStableFunc(servers, func(a, b launcher.ServerCandidate) int {
		return int(a.LatencyMs - b.LatencyMs)
	})
	return servers
}

// searchProgress is the bar of the server search. The search runs under the
// question, and the pass in flight when the question is answered can outlive it
// by seconds: every report goes through this gate, so a round that is still
// measuring can no longer paint a bar over the run that follows. The stop is
// ordered after the last report it lets through, which is why the flag and the
// reports share one lock.
type searchProgress struct {
	mu      sync.Mutex
	bar     windowProgress
	pass    int
	stopped bool
}

// beginPass counts the pass that is about to report its rounds. The search under
// the question repeats until it is answered, so the bar counts the passes done
// instead of restarting for each one: a new pass continues where the last one
// stopped.
func (p *searchProgress) beginPass() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.stopped {
		p.pass++
	}
}

// set is one round of the search. Each pass covers half of what is left, so the
// bar moves on every round, never starts over, and never claims a search with no
// known end is finished.
func (p *searchProgress) set(round, rounds, _ int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopped || p.pass == 0 {
		return
	}
	p.bar.Set(searchPercent(p.pass, round, rounds))
}

// searchPercent is what the bar shows after round of rounds in pass: the passes
// already done over one more. The first pass ends at 50, the second at 67, the
// third at 75, and so on: always forward, always short of a search that has not
// ended.
func searchPercent(pass, round, rounds int) int {
	done := float64(pass-1) + float64(round)/float64(max(rounds, 1))
	return int(math.Round(100 * done / (done + 1)))
}

// stop closes the gate and takes the bar away, so none is left on the launch
// page for a phase that is over.
func (p *searchProgress) stop() {
	p.mu.Lock()
	p.stopped = true
	p.mu.Unlock()
	p.bar.Set(-1)
}

// searchServersWhileAsking keeps looking for servers under an open question.
//
// A round takes a few seconds and finds what it finds, so the question is never
// "is there a server?" but "which of these?", with the list growing while the
// person looks at it: a server that starts after the window opened still becomes
// a row. Nothing here ends the question except the configuration that says a
// single server needs no asking; a Stop, an answer or the close of the window
// ends it from the other side. Every pass runs under the context of the question
// it is answering, so the round in flight when the answer arrives — above all
// one inside the announce window of the fallback — is canceled and returns
// instead of finishing unused. The discovery itself arrives captured, not read
// from the variable per pass: the variable is swappable by a test, and the read
// of the question that captured it is ordered before the answer the test waits
// for, where a read inside this loop could be concurrent with the swap.
func (s *RunService) searchServersWhileAsking(ctx context.Context, search searchFn, pending *pendingPrompt, gameID string, cfg *launcher.Configuration, groups mapset.Set[netip.Addr], ports mapset.Set[uint16], progress *searchProgress) {
	known := map[string]*knownServer{}
	said := ""
	// The bar of this phase is the search's effort, not a share of the launch:
	// each pass reports its rounds and continues the bar where the last pass
	// stopped. It is the same window progress the run reports, so the window and
	// the taskbar show one bar at a time.
	for !pending.stopped() {
		progress.beginPass()
		servers := mergeServers(known, search(ctx, gameID, groups, ports, progress.set))
		if pending.stopped() {
			return
		}
		if sentence := foundSentence(servers); sentence != said {
			said = sentence
			emitLog("info", sentence)
		}
		s.hub.updateServers(pending, servers)
		if cfg.Server.SingleAutoSelect && len(servers) == 1 {
			// The configuration asked for a search that does not ask: the only
			// server that answers is used as soon as it answers.
			if s.hub.resolve(pending, Answer{Key: servers[0].Ip}) {
				emitLog("info", "Using the only server found, without asking.")
			}
			return
		}
	}
}

// ownServerSearchWaitBound is how long the answer that starts this run's own
// server waits for the passes of the launch's search to return. Two seconds
// cover the tail of a pass that heard the cancelation — the announce window of
// the fallback closes in about one — and a pass that ignores it cannot hold
// the launch forever.
const ownServerSearchWaitBound = 2 * time.Second

// waitForSearchPasses blocks until every pass the launch registered on wg has
// returned, or ownServerSearchWaitBound elapses, whichever comes first. The wait
// is a courtesy, not an invariant: the port the own server will bind is not held
// by a pass in its query or its post-processing, so an expired wait costs
// nothing but the moment.
func waitForSearchPasses(wg *sync.WaitGroup) {
	if wg == nil {
		return
	}
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		wg.Wait()
	}()
	select {
	case <-drained:
	case <-time.After(ownServerSearchWaitBound):
	}
}

// searchingLabel is the line the search shows while it runs; it is also what the
// steps read as the phase they belong to.
const searchingLabel = "Looking for servers..."

// foundSentence says how the search is going, in one sentence that changes only
// when the answer does: the latency of a server is in its row, not in a line that
// would then be rewritten every round.
func foundSentence(servers []launcher.ServerCandidate) string {
	if len(servers) == 0 {
		return "No server is answering the search yet."
	}
	if len(servers) == 1 {
		return "Found 1 server on the network."
	}
	return fmt.Sprintf("Found %d servers on the network.", len(servers))
}

// resolveServerBeforeRun asks which server to use while the network is searched.
//
// The question is the window's, not the run's: it offers the servers that answer
// as a table that keeps growing, and the three answers that end a dead end — a
// row, a server of this run's own, or a host typed by hand. It returns the options
// with the answer applied, or canceled when there is no answer to apply (a Stop,
// the close of the window).
//
// opened, when it is not nil, runs with the question already on screen and before
// its search starts: a retry puts the failure in front of it there, so the page
// holds still while the dialog is read. A false answer ends the question, which is
// what a Stop or a closing window looks like.
func (s *RunService) resolveServerBeforeRun(gameID string, cfg *launcher.Configuration, opts RunOptions, opened func() bool) (RunOptions, bool, StartOutcome) {
	// Every call searches under a context of its own, canceled on every way out
	// of this function — the answer to the question, a question that never
	// opened, a dialog that was not acknowledged — so a pass in flight never
	// outlives the question it was answering.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Only an effective "discover" attempt has a question. "Use the configured
	// server" and "start my own" do not discover.
	if cfg.Server.Start != launcher.ModeAuto {
		return opts, false, StartOutcome{}
	}

	// The discovery draws: install the presenter and the dialog first, as Run
	// does for its own.
	session.Configure(session.Setup{
		Version:   s.version,
		Report:    s.report,
		NewDialog: s.newDialog,
		Presenter: windowPresenter{},
	})
	launcher.SetDialog(windowDialog{hub: s.hub})
	defer launcher.ResetDialog()

	groups, ports := announceSets(cfg)
	// The search draws its own line before the question exists. Announcing it from
	// the goroutine that searches would race the answer: a round that had not
	// started yet would arm the spinner after the launch had moved on, and the
	// page would say it was still looking for a server it had already chosen.
	emitSpinner(searchingLabel, "start")
	pending, ok := s.hub.open(promptRequest{
		Kind:      promptSelectServer,
		Text:      "Select the server to use",
		Searching: true,
		Actions:   serverActions,
		NeedsHost: true,
	})
	if !ok {
		emitSpinner(searchingLabel, "stop")
		return opts, true, StartOutcome{Canceled: true, Message: "Canceled: no server was selected."}
	}
	if opened != nil && !opened() {
		s.hub.drop(pending)
		emitSpinner(searchingLabel, "stop")
		return opts, true, StartOutcome{Canceled: true, Message: "Canceled: no server was selected."}
	}
	progress := &searchProgress{}
	// The discovery of this question is captured here, in the goroutine that
	// waits for its answer, and handed to the loop: the read of the swappable
	// variable is then ordered before the answer this function returns — and
	// before the done of the launch — so the swap a test does when the question
	// ends can never be concurrent with it.
	search := searchServers
	// The passes of the search are registered on the wait group of this launch,
	// captured in a local before the go: a Start that recreates the field while
	// a pass of an earlier launch is still in flight must not move that pass's
	// Done onto the new group.
	s.mu.Lock()
	wg := s.searchWg
	s.mu.Unlock()
	wg.Go(func() {
		s.searchServersWhileAsking(ctx, search, pending, gameID, cfg, groups, ports, progress)
	})
	answer := <-pending.answer
	// The answer ends the question, and with it the search of this question:
	// the pass in flight sees the cancelation and returns. The defer above
	// covers every other way out of this function.
	cancel()
	// The phase is over: the search stops reporting and the bar goes with it.
	// The run that follows reports its own if it has one.
	progress.stop()
	emitSpinner(searchingLabel, "stop")
	switch {
	case answer.Action == actionOwnServer:
		// Starting this run's own server is the one answer that waits for the
		// search: the passes of the launch — this question's and any earlier
		// question's of the same launch — get a moment to return, so the own
		// server does not start while a pass is still inside the announce
		// window of the fallback. The wait is bounded and a courtesy: a pass
		// that ignores the cancelation cannot hold the launch, and no port
		// invariant depends on it.
		waitForSearchPasses(wg)
		opts.ServerStart = launcher.ModeTrue
		opts.ServerStop = ""
		opts.ServerHost = ""
		trackedSteps.note(stepServer, "No server answered the search, so this run starts its own.")
		return opts, false, StartOutcome{}
	case answer.Action == actionEnterHost:
		// The address is validated where it is answered, so what arrives here is
		// one the run can use.
		opts.ServerStart = launcher.ModeFalse
		opts.ServerStop = launcher.ModeFalse
		opts.ServerHost = strings.TrimSpace(answer.Text)
		trackedSteps.note(stepServer, fmt.Sprintf("Using the host %s.", opts.ServerHost))
		return opts, false, StartOutcome{}
	case answer.Key != "":
		opts.ServerStart = launcher.ModeFalse
		opts.ServerStop = launcher.ModeFalse
		opts.ServerHost = answer.Key
		trackedSteps.note(stepServer, fmt.Sprintf("Using the server at %s.", answer.Key))
		return opts, false, StartOutcome{}
	default:
		// No row, no action: the question was answered by the backend itself,
		// which is what a Stop or a closed window looks like from here.
		return opts, true, StartOutcome{Canceled: true, Message: "Canceled: no server was selected."}
	}
}

// perform runs the session and turns its code into the outcome the result
// screen paints.
//
// A failure of the server the window chose is not the end of the launch: the
// page is the question, and the question stays. The failure is announced as a
// dialog (`run-alert`) over the question that is opened again, and its search
// starts only once the dialog is acknowledged, so the page does not move while
// the failure is read. The next answer is a new run of the same launch instead
// of a failure page the person has to leave. Everything that is not about that
// choice, a Stop, or a question that would answer itself ends the launch as it
// always did.
func (s *RunService) perform(ctx context.Context, cancel context.CancelFunc, done chan struct{}, gameID string, fs *pflag.FlagSet, values launcher.Values, cfg *launcher.Configuration, loaded launcher.Loaded, opts RunOptions, askedServer bool) {
	defer func() {
		cancel()
		s.mu.Lock()
		s.running = false
		s.cancel = nil
		s.alertAck = nil
		s.mu.Unlock()
		s.finish(done)
	}()

	for {
		// Configure is global and per run: the storage installed here is the one
		// this run reads, and the dialog is the window's, without a Reason because
		// there is no other frontend left to fall back to.
		session.Configure(session.Setup{
			Version:   s.version,
			Values:    &values,
			Report:    s.report,
			NewDialog: s.newDialog,
			Presenter: windowPresenter{},
		})
		_, exitCode := session.Run(ctx, fs)
		outcome := s.outcomeFor(exitCode, cfg, loaded, fs, opts)
		if !askedServer || ctx.Err() != nil || !asksServerAgain(outcome, opts) {
			s.endLaunch(outcome)
			return
		}

		// The choice failed, not the launch: the failure is a dialog over the
		// question, and the question is what the retry opens again. The search
		// waits for the dialog to be read, so the page under it holds still.
		trackedSteps.retryServer()
		s.report.reset()

		// The question is the pre-run one, with the same ways out of an empty
		// search. The configuration is asked about the server as it was before an
		// answer replaced it, not as the failed answer left it.
		askCfg := *cfg
		askCfg.Server.Start = launcher.ModeAuto
		askCfg.Server.SingleAutoSelect = false
		next, canceled, _ := s.resolveServerBeforeRun(gameID, &askCfg, opts, func() bool {
			return s.announceServerFailure(ctx, outcome)
		})
		if canceled {
			// A Stop, or the window closing, while the question is open ends the
			// launch on the failure that made it ask: the answer is what was
			// canceled, not a run that never happened.
			s.endLaunch(outcome)
			return
		}
		opts = next
		// "Start my own server" carries serverStop by itself, exactly as the
		// first answer did in Start.
		if opts.ServerStart == launcher.ModeTrue && opts.ServerStop == "" &&
			cfg.Server.Stop == launcher.ModeAuto && len(cfg.Server.Games) <= 1 {
			opts.ServerStop = launcher.ModeTrue
		}
		retryFs, retryValues, err := s.newFlagSet(gameID, opts)
		if err != nil {
			s.endLaunch(StartOutcome{ExitCode: common.ErrSyntax, Message: err.Error()})
			return
		}
		*retryValues.GameConfigFile = ""
		retryCfg, retryLoaded, err := launcher.LoadConfig(retryFs, retryValues, &collectingReporter{})
		if err != nil {
			s.endLaunch(outcomeFromLoadError(err))
			return
		}
		fs, values, cfg, loaded = retryFs, retryValues, retryCfg, retryLoaded
		s.mu.Lock()
		s.lastConfig = cfg
		s.mu.Unlock()
	}
}

// endLaunch closes the launch: the steps settle on how it ended, the icon keeps
// its verdict, and the window reads the result of the run that was the launch.
func (s *RunService) endLaunch(outcome StartOutcome) {
	trackedSteps.finish(outcome.OK, outcome.Canceled)
	// The icon keeps the verdict of the launch: the result screen closes itself
	// after a success, and the taskbar button is what is left to look at.
	setTaskbarOutcome(outcome.OK)
	s.mu.Lock()
	s.lastOutcome = outcome
	s.mu.Unlock()
	emit("run-finished", map[string]any{
		"exitCode": outcome.ExitCode,
		"canceled": outcome.Canceled,
	})
}

func (s *RunService) newDialog() launcher.Dialog {
	return windowDialog{hub: s.hub}
}

// LastOutcome is the typed result of the last run. The run-finished event only
// says how it ended; the interface reads the details here, because an event
// payload and a bound return value cannot drift apart this way.
func (s *RunService) LastOutcome() StartOutcome {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastOutcome
}

// announceServerFailure puts the failed server choice in front of the question
// that is open again and waits for the window to close the dialog. It reports
// whether the retry may go on: a Stop or a closed window ends the wait through
// the context, and the launch ends on the failure that raised the dialog.
func (s *RunService) announceServerFailure(ctx context.Context, outcome StartOutcome) bool {
	ack := make(chan struct{}, 1)
	s.mu.Lock()
	s.alertAck = ack
	s.mu.Unlock()
	emit("run-alert", map[string]any{
		"message":  outcome.Message,
		"exitCode": outcome.ExitCode,
	})
	// The gate goes with the dialog, whether it was read or the run ended under
	// it: the next retry opens its own.
	defer s.clearAlert(ack)
	return waitForAlert(ctx, ack)
}

// AcknowledgeAlert is the window closing a failure dialog. The retry it holds
// waits for this, so the question under the dialog does not start its search
// while the failure is being read. The dialog of a run that already ended has
// nothing to release, so a late close is not an acknowledgement of the next one.
func (s *RunService) AcknowledgeAlert() {
	s.mu.Lock()
	ack := s.alertAck
	s.mu.Unlock()
	if ack == nil {
		return
	}
	// Buffered and non-blocking: a click that arrives twice, or after the wait
	// is over, is answered once and not by a later dialog.
	select {
	case ack <- struct{}{}:
	default:
	}
}

// waitForAlert waits for the acknowledgement of a failure dialog, and gives up
// with the run: a Stop or a closed window ends the launch on that failure.
func waitForAlert(ctx context.Context, ack <-chan struct{}) bool {
	select {
	case <-ack:
		return true
	case <-ctx.Done():
		return false
	}
}

// clearAlert drops the gate of a dialog that is no longer on screen, and only
// when it is still the one that opened it.
func (s *RunService) clearAlert(ack chan struct{}) {
	s.mu.Lock()
	if s.alertAck == ack {
		s.alertAck = nil
	}
	s.mu.Unlock()
}

// outcomeFromLoadError turns the loader's ExitError into the result screen's
// vocabulary without running anything.
func outcomeFromLoadError(err error) StartOutcome {
	out := StartOutcome{ExitCode: common.ErrConfigParse}
	if err == nil {
		return out
	}
	out.Message = err.Error()
	if exit, ok := errors.AsType[*launcher.ExitError](err); ok {
		out.ExitCode = exit.Code
		if exit.Err != nil {
			out.Message = exit.Err.Error()
		}
		out.Game = exit.Game
		out.Path = exit.Path
	}
	// A file that does not parse has no setting to highlight, but the document
	// itself is still the thing to open. The game flag says which one the loader
	// was reading when it failed.
	if out.ExitCode == common.ErrConfigParse {
		document := "main"
		if out.Game {
			document = "game"
		}
		out.Configuration = &ConfigurationTarget{Document: document}
	} else {
		out.Configuration = configurationTargetFor(out.ExitCode, nil)
	}
	return out
}

// outcomeFor is the result screen's mapping. The exit code alone does not
// identify the client-path failures: ErrInvalidClientPath is shared by three
// different failures, so the sentence the run wrote and that is recorded here
// decides which recovery is offered.
// serverFailureCodes are the failures an answer about the server can still fix:
// these are the runs where the server they were going to use could not be
// reached, secured, certified or even named. A server that failed to start is
// not one of them — asking for another start would repeat the same wait — and
// neither is a code about the machine, which the reverts answer.
var serverFailureCodes = []int{
	launcher.ErrServerUnreachable,
	launcher.ErrServerConnectSecure,
	launcher.ErrServerCertMissingExpired,
	launcher.ErrServerCertDirectory,
	launcher.ErrInvalidServerHost,
}

// ownServerFailureCodes are the failures of a server this launch started for
// itself. A discovered server or a host typed by hand is still an answer worth
// offering, so one of these sends the launch back to its question instead of
// closing it on a failure page.
var ownServerFailureCodes = []int{
	launcher.ErrServerExecutable,
	launcher.ErrServerCertCreate,
	launcher.ErrServerStart,
	launcher.ErrInvalidServerPath,
	launcher.ErrInvalidServerArgs,
}

// asksServerAgain reports whether the server question can still answer a failed
// run: the failure has to be about the server this window chose — a row of the
// table or a host typed by hand, or the server of this run's own — and not about
// the machine around it, which is what the reverts are for.
func asksServerAgain(outcome StartOutcome, opts RunOptions) bool {
	if outcome.OK || outcome.Canceled {
		return false
	}
	if opts.ServerHost != "" {
		return slices.Contains(serverFailureCodes, outcome.ExitCode)
	}
	if opts.ServerStart == launcher.ModeTrue {
		return slices.Contains(ownServerFailureCodes, outcome.ExitCode)
	}
	return false
}

// outcomeFor is the result screen's mapping. The exit code alone does not
// identify the client-path failures: ErrInvalidClientPath is shared by three
// different failures, so the sentence the run wrote and that is recorded here
// decides which recovery is offered.
//
// Every answer it offers is a flag of this run, so each one carries the sentence
// of what the configuration keeps instead (Missing.Ephemeral). loaded, fs and
// opts are what that sentence needs: the layer and the place behind the value,
// and whether this window is the one that chose it.
func (s *RunService) outcomeFor(code int, cfg *launcher.Configuration, loaded launcher.Loaded, fs *pflag.FlagSet, opts RunOptions) StartOutcome {
	text, canceled := textFor(code)
	out := StartOutcome{
		OK:       code == common.ErrSuccess,
		ExitCode: code,
		Message:  text,
		Canceled: canceled,
	}
	fail := s.report.failure()
	if fail != "" && (canceled || code != common.ErrSuccess) {
		out.Message = fail
	}
	// A canceled or successful run has nothing to put back: the recovery is for
	// the part of the machine a failure names.
	if !out.OK && !canceled {
		out.Recovery = recoveries[code]
	}
	if cfg == nil {
		out.Configuration = configurationTargetFor(code, nil)
		return out
	}
	where := originFinder{loaded: loaded, fs: fs, opts: opts}
	switch code {
	case launcher.ErrGameLauncherNotFound:
		out.Missing = []Missing{missingClientExecutable(out.Message, cfg, where)}
	case launcher.ErrInvalidIsolationPath:
		out.Missing = []Missing{missingPath(
			MissingIsolationPath,
			cfg.Client.Isolation.Path == launcher.ModeAuto,
			"Client.Isolation.Path",
			cfg.Client.Isolation.Path,
			out.Message,
			where,
		)}
	case launcher.ErrInvalidClientPath:
		switch {
		case strings.Contains(strings.ToLower(fail), "battle-server-manager"):
			// A bad battle server manager is an ordinary failure: there is no
			// per-run flag that would fix it, and §4.4 leaves it out.
		case strings.Contains(strings.ToLower(fail), "client path"):
			out.Missing = []Missing{missingPath(
				MissingClientPath,
				false, // there is no derivation behind Client.Path to retry
				"Client.Path",
				cfg.Client.Path,
				out.Message,
				where,
			)}
		default:
			out.Missing = []Missing{missingClientExecutable(out.Message, cfg, where)}
		}
	default:
		out.Missing = serverMissing(code, cfg, out.Message, where)
	}
	if len(out.Missing) > 0 {
		out.OK = false
		out.Canceled = false
	}
	out.Configuration = configurationTargetFor(code, out.Missing)
	return out
}

// configurationTargetFor maps a failure to the setting that can correct it. A
// missing value is the most precise answer the run has, so it wins over the
// exit code; the code covers the failures whose setting is known even when
// nothing was missing.
func configurationTargetFor(code int, missing []Missing) *ConfigurationTarget {
	target := func(document, field string) *ConfigurationTarget {
		return &ConfigurationTarget{Document: document, Field: field}
	}
	if len(missing) > 0 {
		switch missing[0].Kind {
		case MissingClientExecutable:
			return target("game", "Client.Executable")
		case MissingClientPath:
			return target("game", "Client.Path")
		case MissingIsolationPath:
			return target("game", "Client.Isolation.Path")
		case MissingServerHost:
			return target("main", "Server.Host")
		case MissingServer:
			return target("main", "Server.Start")
		}
	}
	switch code {
	case launcher.ErrInvalidCanTrustCertificate:
		return target("main", "Config.Certificate.CanTrustInPc")
	case launcher.ErrInvalidCanBroadcastBattleServer:
		return target("main", "Config.CanBroadcastBattleServer")
	case launcher.ErrInvalidServerStart:
		return target("main", "Server.Start")
	case launcher.ErrInvalidServerStop:
		return target("main", "Server.Stop")
	case launcher.ErrServerExecutable, launcher.ErrServerStart, launcher.ErrInvalidServerPath:
		return target("main", "Server.Executable")
	case launcher.ErrInvalidServerArgs:
		return target("main", "Server.ExecutableArgs")
	case launcher.ErrAnnouncementMulticastGroup:
		return target("main", "Server.AnnounceMulticastGroups")
	case launcher.ErrInvalidServerApiHost, launcher.ErrApiServerUnreachable, launcher.ErrReadApiCACert:
		return target("main", "Server.Api.Host")
	case launcher.ErrInvalidServerBattleServerManagerRun:
		return target("main", "Server.BattleServerManager.Run")
	case launcher.ErrInvalidServerBattleServerManagerArgs:
		return target("main", "Server.BattleServerManager.ExecutableArgs")
	case launcher.ErrBattleServerManagerRun:
		return target("main", "Server.BattleServerManager.Executable")
	case launcher.ErrConfigIpMap, launcher.ErrConfigIpMapAdd:
		return target("main", "Config.CanAddHost")
	case launcher.ErrConfigCertAdd, launcher.ErrConfigCACertAdd, launcher.ErrConfigCert,
		launcher.ErrReadCert, launcher.ErrTrustCert, launcher.ErrCertMismatch,
		launcher.ErrServerConnectSecure, launcher.ErrServerCertMissingExpired:
		return target("main", "Config.Certificate.CanTrustInPc")
	case launcher.ErrServerCertDirectory, launcher.ErrServerCertCreate:
		return target("main", "Server.Executable")
	case launcher.ErrGameLauncherStart, launcher.ErrGameUnsupportedLauncherCombo,
		launcher.ErrRequiredIsolation:
		return target("game", "Client.Executable")
	case launcher.ErrInvalidClientArgs:
		return target("game", "Client.ExecutableArgs")
	case launcher.ErrInvalidClientPath:
		// The one client-path failure with no missing path is the battle server
		// manager, whose executable is a global setting.
		return target("main", "Server.BattleServerManager.Executable")
	case launcher.ErrInvalidSetupCommand, launcher.ErrSetupCommand:
		return target("game", "Config.SetupCommand")
	case launcher.ErrInvalidRevertCommand:
		return target("game", "Config.RevertCommand")
	case launcher.ErrInvalidIsolateMetadata:
		return target("game", "Client.Isolation.Metadata")
	case launcher.ErrInvalidIsolateProfiles, launcher.ErrMetadataProfilesSetup:
		return target("game", "Client.Isolation.Profiles")
	case launcher.ErrGameConfigParse:
		return target("game", "")
	case common.ErrConfigParse:
		return target("main", "")
	}
	return nil
}

// missingClientExecutable is the recovery of a game launcher that could not be
// found: the keyword is what tells "search again" whether there is a derivation
// left to retry.
func missingClientExecutable(message string, cfg *launcher.Configuration, where originFinder) Missing {
	return missingPath(
		MissingClientExecutable,
		isClientKeyword(cfg.Client.Executable.Path),
		"Client.Executable",
		cfg.Client.Executable.Path,
		message,
		where,
	)
}

// missingPath is one path the run could not use, with the sentence of the pick
// that answers it: the pick is a flag of this run, and the configuration keeps
// the value it has. Saying so here is what keeps a window from reading like one
// that corrected a file.
func missingPath(kind MissingKind, keyword bool, key, value, message string, where originFinder) Missing {
	return Missing{
		Kind:      kind,
		Keyword:   keyword,
		Value:     value,
		Message:   message,
		Ephemeral: "The path you pick applies to this run only: " + where.keeps(value, key) + ".",
	}
}

// serverMissing is the recovery of a failure about the server, which is one of
// two decisions and not a path: the configuration either pins a host, and the
// answer is to search instead of using it, or it leaves the server to the
// launch, and the answer is a server of this run's own. A run that is already
// starting a server has neither.
func serverMissing(code int, cfg *launcher.Configuration, message string, where originFinder) []Missing {
	if !slices.Contains(serverFailureCodes, code) {
		return nil
	}
	host := cfg.Server.Host
	if host != "" && host != launcher.ModeAuto {
		return []Missing{{
			Kind:    MissingServerHost,
			Value:   host,
			Message: message,
			Ephemeral: "This run searches for a server instead of using " + host + ": " +
				where.keeps(host, "Server.Host") + ".",
		}}
	}
	if cfg.Server.Start == launcher.ModeTrue {
		return nil
	}
	return []Missing{{
		Kind:    MissingServer,
		Value:   cfg.Server.Start,
		Message: message,
		Ephemeral: "This run starts a server of its own: " +
			where.keeps(cfg.Server.Start, "Server.Start") + ".",
	}}
}

// originFinder answers where one setting's effective value lives, for the
// sentences of the result screen.
type originFinder struct {
	loaded launcher.Loaded
	fs     *pflag.FlagSet
	opts   RunOptions
}

// keeps is the configuration's half of an ephemeral sentence: the value it keeps
// and where that value lives, so a person knows both what is not changing and
// where it would have to change. A value this window chose has no configuration
// value left to name — the flag already replaced it — so that sentence names the
// choice instead of inventing one.
func (o originFinder) keeps(value, key string) string {
	if o.opts.chose(key) {
		return "it uses the choice made in this window, and the configuration is not changed"
	}
	origin := launcher.SettingOrigin(key, o.fs, o.loaded)
	if origin == "" {
		return "the configuration keeps " + spoken(value) + " and is not changed"
	}
	return "the configuration keeps " + spoken(value) + " (" + origin + ") and is not changed"
}

// spoken is a configuration value as a sentence names it: a quoted word, or the
// fact that there is no value at all.
func spoken(value string) string {
	if value == "" {
		return "no value for it"
	}
	return fmt.Sprintf("%q", value)
}

// isClientKeyword reports whether a client executable is one of the keywords the
// launcher resolves itself, which is the only case where "search again" has
// something to do.
func isClientKeyword(value string) bool {
	switch value {
	case launcher.ModeAuto, "steam", "msstore", "steam_wine", "steam_crossover":
		return true
	}
	return false
}

// Cancel stops the run in flight, if any, and leaves the backend answering its
// remaining questions by itself. After a picker there can be a server
// confirmation, so closing the one pending prompt is not enough.
func (s *RunService) Cancel() {
	s.hub.abandon()
	s.mu.Lock()
	cancel := s.cancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// cancelRunning cancels a run and reports whether one was in flight, which is
// what the window-closing handler decides on.
func (s *RunService) cancelRunning() bool {
	s.mu.Lock()
	active := s.running || s.starting
	s.mu.Unlock()
	if active {
		// Cancel also abandons the pending prompt, which is what ends a launch
		// still waiting for an answer about the server.
		s.Cancel()
	}
	return active
}

// doneChan is closed when the run in flight finishes. With no run it is already
// closed, so a waiter never blocks forever.
func (s *RunService) doneChan() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.done == nil {
		done := make(chan struct{})
		close(done)
		return done
	}
	return s.done
}

// Answer replies to a prompt and reports whether the question took it, with the
// reason when it did not. An answer the question cannot act on is refused, and
// refused here means the question is still open: the window keeps what the person
// filled in, paints the reason under that field, and the terminal keeps its own
// copy of it, instead of the page closing and asking again.
func (s *RunService) Answer(promptID string, answer Answer) AnswerResult {
	return s.hub.answer(promptID, answer)
}

// PickClientExecutable opens the native picker for the game launcher. Closing it
// returns "" and the window changes nothing.
func (s *RunService) PickClientExecutable() string {
	dialog := application.Get().Dialog.OpenFile().
		SetTitle("Select the game launcher").
		CanChooseFiles(true).
		CanChooseDirectories(false)
	if runtime.GOOS == "windows" {
		dialog = dialog.AddFilter("Executables", "*.exe")
	}
	path, err := dialog.PromptForSingleSelection()
	if err != nil {
		return ""
	}
	return path
}

// PickFolder opens the native folder picker for the two client paths.
func (s *RunService) PickFolder(kind MissingKind) string {
	if kind != MissingClientPath && kind != MissingIsolationPath {
		return ""
	}
	title := "Select the client folder"
	if kind == MissingIsolationPath {
		title = "Select the isolation folder"
	}
	path, err := application.Get().Dialog.OpenFile().
		SetTitle(title).
		CanChooseFiles(false).
		CanChooseDirectories(true).
		PromptForSingleSelection()
	if err != nil {
		return ""
	}
	return path
}

// newFlagSet builds a flag set of its own for one call, over storage of its own.
//
// pflag keeps both the value and the Changed mark, so reusing a set would make
// the next run inherit the previous one's choices (after "start my own", "use a
// discovered one" would still start the server). The process arguments are
// re-applied first, so a script's --log/--internet survive, and this run's
// choices are set afterwards because they have the last word.
func (s *RunService) newFlagSet(gameID string, opts RunOptions) (*pflag.FlagSet, launcher.Values, error) {
	var configFile, gameConfigFile, id, output string
	values := launcher.Values{
		ConfigFile:     &configFile,
		GameConfigFile: &gameConfigFile,
		GameID:         &id,
		Output:         &output,
	}
	fs := pflag.NewFlagSet("launcher-gui", pflag.ContinueOnError)
	// defaultUsage writes to stderr, which a window does not have.
	fs.Usage = func() {}
	if err := launcher.BindFlags(fs, values); err != nil {
		return nil, values, err
	}
	if err := fs.Parse(s.cliArgs); err != nil {
		return nil, values, err
	}
	_ = fs.Set("game", gameID)
	if opts.ServerStart != "" {
		_ = fs.Set("serverStart", opts.ServerStart)
	}
	if opts.ServerStop != "" {
		_ = fs.Set("serverStop", opts.ServerStop)
	}
	if opts.ClientExe != "" {
		_ = fs.Set("clientExe", opts.ClientExe)
	}
	if opts.ClientPath != "" {
		_ = fs.Set("clientPath", opts.ClientPath)
	}
	if opts.IsolationPath != "" {
		_ = fs.Set("isolationPath", opts.IsolationPath)
	}
	// A host means "use this one": the run's own server must not start and the
	// server it finds is not ours to stop. Applied last because it overrides
	// whatever serverStart the caller had chosen. "auto" is the one host that
	// means the opposite — it is the run searching again instead of connecting to
	// what the configuration pins — so it leaves start and stop as the
	// configuration decided them.
	if opts.ServerHost != "" {
		_ = fs.Set("server", opts.ServerHost)
		if opts.ServerHost != launcher.ModeAuto {
			_ = fs.Set("serverStart", launcher.ModeFalse)
			_ = fs.Set("serverStop", launcher.ModeFalse)
		}
	}
	return fs, values, nil
}
