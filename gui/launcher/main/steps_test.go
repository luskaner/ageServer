package main

import (
	"testing"

	"github.com/luskaner/ageServer/launcher-common/launcher"
)

// noteOf is the sentence of one step, or "" when it has none.
func noteOf(steps []LaunchStep, id string) string {
	for _, step := range steps {
		if step.ID == id {
			return step.Note
		}
	}
	return ""
}

func statesOf(steps []LaunchStep) map[string]string {
	states := make(map[string]string, len(steps))
	for _, step := range steps {
		states[step.ID] = step.State
	}
	return states
}

// Every step has hints and every hint points at its own step: the table is how
// the run's sentences become steps, so a hint under the wrong entry would move
// the wrong step, and a step without hints would never move at all.
func TestLaunchStepHintsCoverTheCatalog(t *testing.T) {
	hinted := map[string]bool{}
	for _, entry := range launchStepHints {
		if indexOfStep(entry.step) < 0 {
			t.Errorf("hint group %q names a step that is not in the catalog", entry.step)
			continue
		}
		if len(entry.hints) == 0 {
			t.Errorf("step %q has no hints", entry.step)
		}
		hinted[entry.step] = true
		for _, hint := range entry.hints {
			if got := stepFor(hint); got != indexOfStep(entry.step) {
				t.Errorf("hint %q moves step %q, want %q", hint, launchStepCatalog[got].id, entry.step)
			}
		}
	}
	for _, entry := range launchStepCatalog {
		if !hinted[entry.id] {
			t.Errorf("step %q has no hints", entry.id)
		}
	}
}

// The order of the table is the order of the run: a step that speaks finishes
// everything before it, which is only right if the two orders agree. The server
// is the one page spoken twice (the question, then the start of this launch's own
// server), so it never moves the run back.
func TestLaunchStepOrderMatchesTheRun(t *testing.T) {
	run := []string{
		"Game found on Steam.",
		"Looking for servers...",
		"Setting up...",
		"Starting server, authorize it in firewall if needed...",
		"Adding hosts to hosts file with IP 192.168.1.7...",
		"Adding CA certificate to game if needed...",
		"Backing up profiles and metadata.",
		"Starting game, authorize it if needed...",
	}
	last := -1
	for _, text := range run {
		idx := stepFor(text)
		if idx < 0 {
			t.Fatalf("no step for %q", text)
		}
		if idx <= last {
			if launchStepCatalog[idx].id != stepServer {
				t.Errorf("%q moves step %q, which is not after the previous one", text, launchStepCatalog[idx].id)
			}
			continue
		}
		last = idx
	}
}

// The steps go forward as the run speaks, and a phase the run never mentions is
// left behind as skipped rather than as work still to come.
func TestStepsAdvanceWithTheNarration(t *testing.T) {
	steps := &launchSteps{}
	steps.reset(planLaunchSteps("age2", &launcher.Configuration{
		Config: launcher.Config{CanAddHost: true},
		Client: launcher.Client{
			Executable: launcher.Executable{Path: launcher.ModeAuto},
			Isolation:  launcher.ClientIsolation{Metadata: "required", Profiles: "required"},
		},
		Server: launcher.Server{
			Start:               launcher.ModeAuto,
			BattleServerManager: launcher.BattleServerManager{Run: launcher.ModeFalse},
		},
	}))

	// The order of the catalog is the order of the run: the game is found before
	// the server question asks the network for one.
	steps.observe("step", "Looking for the game...")
	if got := statesOf(steps.steps)["game"]; got != stepActive {
		t.Errorf("game = %q, want active", got)
	}
	steps.observe("ok", "Game found on Steam.")
	steps.observe("step", "Looking for servers...")
	states := statesOf(steps.steps)
	if states["game"] != stepDone {
		t.Errorf("game = %q, want done", states["game"])
	}
	if states["server"] != stepActive {
		t.Errorf("server = %q, want active", states["server"])
	}
	// A phase that never spoke keeps waiting: the two orders are not the same
	// one, and turning it yellow would claim the run decided something it has
	// not reached.
	steps.observe("step", "Backing up profiles and metadata.")
	states = statesOf(steps.steps)
	if states["game"] != stepDone {
		t.Errorf("game = %q, want done", states["game"])
	}
	if states["server"] != stepDone {
		t.Errorf("server = %q, want done once a later phase spoke", states["server"])
	}
	for _, id := range []string{"revert", "hosts", "certs"} {
		if states[id] != stepPending {
			t.Errorf("%s = %q, want pending", id, states[id])
		}
	}
	if states["isolate"] != stepActive {
		t.Errorf("isolate = %q, want active", states["isolate"])
	}
}

// A step keeps the sentence that says what it did, and only the most decisive one:
// a phase announces itself before it reports, so the announcement must not come
// back over the outcome when the run is read a second time.
func TestStepsKeepTheSentenceOfAPhase(t *testing.T) {
	steps := &launchSteps{}
	steps.reset(planLaunchSteps("age2", &launcher.Configuration{
		Config: launcher.Config{CanAddHost: true},
		Client: launcher.Client{
			Executable: launcher.Executable{Path: launcher.ModeAuto},
			Isolation:  launcher.ClientIsolation{Metadata: "required", Profiles: "required"},
		},
		Server: launcher.Server{Start: launcher.ModeAuto},
	}))

	steps.observe("step", "Looking for the game...")
	if got := noteOf(steps.steps, "game"); got != "Looking for the game" {
		t.Errorf("note = %q, want the announcement without its ellipsis", got)
	}
	steps.observe("info", "The launcher found two copies.")
	steps.observe("ok", "Game found on Steam.")
	// A later remark is not the outcome: the sentence stays.
	steps.observe("info", "Cloud saves must be off.")
	if got := noteOf(steps.steps, "game"); got != "Game found on Steam." {
		t.Errorf("note = %q, want the outcome sentence", got)
	}
	// A detail is not a sentence of the step at all.
	steps.observe("detail", "Exit code: 0.")
	if got := noteOf(steps.steps, "game"); got != "Game found on Steam." {
		t.Errorf("note = %q after a detail, want the outcome sentence", got)
	}
	// Something said inside a step that is already behind the run does not
	// rewrite it either.
	steps.observe("step", "Looking for the game again...")
	if got := noteOf(steps.steps, "game"); got != "Game found on Steam." {
		t.Errorf("note = %q after a late line, want the outcome sentence", got)
	}
}

// What the window decides is a sentence of a step too: the server question is
// asked by the window, so the run never narrates it, and its page would otherwise
// have nothing to say about the choice it made.
func TestStepsTakeTheWindowsDecisionAsASentence(t *testing.T) {
	steps := &launchSteps{}
	steps.reset(planLaunchSteps("age2", &launcher.Configuration{
		Config: launcher.Config{CanAddHost: true},
		Client: launcher.Client{
			Executable: launcher.Executable{Path: launcher.ModeAuto},
			Isolation:  launcher.ClientIsolation{Metadata: "required", Profiles: "required"},
		},
		Server: launcher.Server{Start: launcher.ModeAuto},
	}))
	steps.observe("step", "Looking for servers...")
	steps.note("server", "No server answered the search, so this run starts its own.")
	if got := noteOf(steps.steps, "server"); got != "No server answered the search, so this run starts its own." {
		t.Errorf("note = %q, want the window's decision", got)
	}
	// A later remark is not a better sentence: the decision stands.
	steps.observe("info", "Found 2 servers on the network.")
	if got := noteOf(steps.steps, "server"); got != "No server answered the search, so this run starts its own." {
		t.Errorf("note = %q after a remark, want the window's decision", got)
	}
}

// The window finds the game before it asks about the server, so that page is
// already finished when the run starts; the run's own search, spoken later, must
// not reopen a page the rail has left behind.
func TestStepsTakeTheGameTheWindowFoundFirst(t *testing.T) {
	steps := &launchSteps{}
	steps.reset(planLaunchSteps("age2", &launcher.Configuration{
		Config: launcher.Config{CanAddHost: true},
		Client: launcher.Client{
			Executable: launcher.Executable{Path: launcher.ModeAuto},
			Isolation:  launcher.ClientIsolation{Metadata: "required", Profiles: "required"},
		},
		Server: launcher.Server{Start: launcher.ModeAuto},
	}))
	steps.done("game", "Game found on Steam.")
	if got := statesOf(steps.steps)["game"]; got != stepDone {
		t.Errorf("game = %q, want done before the question", got)
	}
	steps.observe("step", "Looking for servers...")
	steps.observe("step", "Looking for the game...")
	steps.observe("ok", "Game found on Steam.")
	states := statesOf(steps.steps)
	if states["game"] != stepDone {
		t.Errorf("game = %q after the run spoke, want done", states["game"])
	}
	if states["server"] != stepActive {
		t.Errorf("server = %q, want active", states["server"])
	}
	if got := noteOf(steps.steps, "game"); got != "Game found on Steam." {
		t.Errorf("game note = %q, want the window's sentence", got)
	}
}

// A failure is the sentence of the step it stopped, and nothing replaces it.
func TestStepsKeepTheFailureSentence(t *testing.T) {
	steps := &launchSteps{}
	steps.reset(planLaunchSteps("age2", &launcher.Configuration{
		Config: launcher.Config{CanAddHost: true},
		Client: launcher.Client{
			Executable: launcher.Executable{Path: launcher.ModeAuto},
			Isolation:  launcher.ClientIsolation{Metadata: "required", Profiles: "required"},
		},
	}))
	steps.observe("step", "Backing up profiles and metadata.")
	steps.fail("Failed to backup profiles.")
	steps.observe("ok", "Profiles backed up.")
	if got := noteOf(steps.steps, "isolate"); got != "Failed to backup profiles." {
		t.Errorf("isolate note = %q, want the failure", got)
	}
}

// The configured server is verified in the search line, so its failure is that
// page's: there is one server page, and the step that was in progress is
// finished, not blamed.
func TestStepsBlameTheServerVerificationOnTheServerPage(t *testing.T) {
	steps := &launchSteps{}
	steps.reset(planLaunchSteps("age2", &launcher.Configuration{
		Config: launcher.Config{CanAddHost: true},
		Client: launcher.Client{
			Executable: launcher.Executable{Path: launcher.ModeAuto},
			Isolation:  launcher.ClientIsolation{Metadata: "required", Profiles: "required"},
		},
		Server: launcher.Server{Start: launcher.ModeAuto},
	}))
	steps.observe("ok", "Game found on Steam.")
	steps.observe("step", "Looking for servers...")
	steps.fail("serverStart is false. Failed to resolve serverHost to a valid and reachable IP.")
	states := statesOf(steps.steps)
	if states["server"] != stepFailed {
		t.Errorf("server = %q, want failed", states["server"])
	}
	if states["game"] != stepDone {
		t.Errorf("game = %q, want done: the game search was not what failed", states["game"])
	}
	if got := noteOf(steps.steps, "server"); got != "serverStart is false. Failed to resolve serverHost to a valid and reachable IP." {
		t.Errorf("server note = %q, want the failure sentence", got)
	}
}

// A launch that connects to a server keeps the same page for the decision and
// for the failure of the connection: there is no second server step to drop.
func TestStepsKeepOneServerPageForTheConnection(t *testing.T) {
	steps := &launchSteps{}
	steps.reset(planLaunchSteps("age2", &launcher.Configuration{
		Config: launcher.Config{CanAddHost: true},
		Client: launcher.Client{
			Executable: launcher.Executable{Path: launcher.ModeAuto},
			Isolation:  launcher.ClientIsolation{Metadata: "required", Profiles: "required"},
		},
		Server: launcher.Server{Start: launcher.ModeAuto},
	}))
	steps.done("game", "Game found on Steam.")
	steps.observe("step", "Looking for servers...")
	steps.note("server", "Using the host 10.0.0.7.")
	steps.fail("serverStart is false. Failed to resolve serverHost to a valid and reachable IP.")
	states := statesOf(steps.steps)
	if states["server"] != stepFailed {
		t.Errorf("server = %q, want failed: the failure is the connection's", states["server"])
	}
	if got := noteOf(steps.steps, "server"); got != "serverStart is false. Failed to resolve serverHost to a valid and reachable IP." {
		t.Errorf("server note = %q, want the failure sentence", got)
	}
}

// After a server choice fails and the question is asked again, its page goes
// back to being the question: the step is in progress and the failure sentence
// is gone, because the launch is not ending there.
func TestRetryServerPutsTheQuestionPageBack(t *testing.T) {
	trackedSteps.reset(planLaunchSteps("age2", &launcher.Configuration{Server: launcher.Server{Start: launcher.ModeAuto}}))
	t.Cleanup(func() { trackedSteps.reset(nil) })
	trackedSteps.observe("step", "Looking for servers...")
	trackedSteps.note("server", "Using the server at 192.168.1.5.")
	trackedSteps.fail("serverStart is false. Failed to resolve serverHost to a valid and reachable IP.")
	if got := statesOf(trackedSteps.steps)["server"]; got != stepFailed {
		t.Fatalf("server = %q before the retry, want failed", got)
	}

	trackedSteps.retryServer()

	if got := statesOf(trackedSteps.steps)["server"]; got != stepActive {
		t.Fatalf("server = %q after the retry, want the question in progress", got)
	}
	if note := noteOf(trackedSteps.steps, "server"); note != "" {
		t.Fatalf("server note = %q after the retry, want the question without a verdict", note)
	}
}

// The start of this launch's own server is said after the run has already passed
// the server page in the list, and it still belongs to that page: one server
// step covers the question and the start.
func TestStepsTakeTheLateServerStart(t *testing.T) {
	steps := &launchSteps{}
	steps.reset(planLaunchSteps("age2", &launcher.Configuration{
		Config: launcher.Config{CanAddHost: true},
		Client: launcher.Client{
			Executable: launcher.Executable{Path: launcher.ModeAuto},
			Isolation:  launcher.ClientIsolation{Metadata: "required", Profiles: "required"},
		},
		Server: launcher.Server{Start: launcher.ModeTrue},
	}))
	steps.observe("ok", "Game found on Steam.")
	steps.observe("section", "Initial teardown")
	steps.observe("step", "Cleaning up (if needed)...")
	steps.observe("section", "Execution")
	steps.observe("step", "Setting up...")
	steps.observe("step", "Starting server, authorize it in firewall if needed...")
	if got := noteOf(steps.steps, "server"); got != "Starting server, authorize it in firewall if needed" {
		t.Errorf("server note = %q, want the start of this launch's own server", got)
	}
	steps.observe("ok", "Server started.")
	states := statesOf(steps.steps)
	if states["server"] != stepDone {
		t.Errorf("server = %q, want done", states["server"])
	}
	if got := noteOf(steps.steps, "server"); got != "Server started." {
		t.Errorf("server note = %q, want the outcome", got)
	}
}

// The initial teardown of a previous run is a page of its own, before the work of
// this launch, and a failure in it is that page's failure.
func TestStepsGiveTheInitialTeardownItsOwnPage(t *testing.T) {
	steps := &launchSteps{}
	steps.reset(planLaunchSteps("age2", &launcher.Configuration{
		Config: launcher.Config{CanAddHost: true},
		Client: launcher.Client{
			Executable: launcher.Executable{Path: launcher.ModeAuto},
			Isolation:  launcher.ClientIsolation{Metadata: "required", Profiles: "required"},
		},
		Server: launcher.Server{Start: launcher.ModeAuto},
	}))
	steps.done("game", "Game found on Steam.")
	steps.observe("step", "Looking for servers...")
	steps.observe("section", "Initial teardown")
	states := statesOf(steps.steps)
	if states["revert"] != stepActive {
		t.Errorf("revert = %q, want active with the initial teardown", states["revert"])
	}
	if states["server"] != stepDone {
		t.Errorf("server = %q, want done: the teardown is a later phase", states["server"])
	}
	steps.fail("Failed to clean up.")
	states = statesOf(steps.steps)
	if states["revert"] != stepFailed {
		t.Errorf("revert = %q, want failed", states["revert"])
	}
	if states["restore"] != stepPending {
		t.Errorf("restore = %q, want untouched by the initial teardown", states["restore"])
	}
	if got := noteOf(steps.steps, "revert"); got != "Failed to clean up." {
		t.Errorf("revert note = %q, want the failure sentence", got)
	}
}

// A run that ends well did everything it needed: whatever never spoke did not
// apply, and turns yellow rather than staying as work to come.
func TestStepsFinishMarksTheUnusedAsSkipped(t *testing.T) {
	steps := &launchSteps{}
	steps.reset(planLaunchSteps("age2", &launcher.Configuration{
		Config: launcher.Config{CanAddHost: true},
		Client: launcher.Client{
			Executable: launcher.Executable{Path: launcher.ModeAuto},
			Isolation:  launcher.ClientIsolation{Metadata: "required", Profiles: "required"},
		},
		Server: launcher.Server{Start: launcher.ModeAuto},
	}))
	steps.observe("step", "Looking for the game...")
	steps.observe("step", "Starting game...")
	steps.finish(true, false)

	states := statesOf(steps.steps)
	if states["game"] != stepDone || states["launch"] != stepDone {
		t.Errorf("game = %q, launch = %q, want both done", states["game"], states["launch"])
	}
	for _, id := range []string{"server", "hosts", "certs", "isolate", "wait", "restore"} {
		if states[id] != stepSkipped {
			t.Errorf("%s = %q, want skipped", id, states[id])
		}
	}
}

// A failure stops the run where it happened, and nothing after it is left
// promising work.
func TestStepsStopAtTheFailure(t *testing.T) {
	steps := &launchSteps{}
	steps.reset(planLaunchSteps("age2", &launcher.Configuration{
		Config: launcher.Config{CanAddHost: true},
		Client: launcher.Client{
			Executable: launcher.Executable{Path: launcher.ModeAuto},
			Isolation:  launcher.ClientIsolation{Metadata: "required", Profiles: "required"},
		},
	}))

	steps.observe("step", "Looking for the game...")
	steps.observe("step", "Looking for servers...")
	steps.fail("Failed to backup profiles.")
	states := statesOf(steps.steps)
	if states["isolate"] != stepFailed {
		t.Errorf("isolate = %q, want failed", states["isolate"])
	}
	if states["launch"] != stepPending {
		t.Errorf("launch = %q, want pending", states["launch"])
	}
}

// Every page that ran says what happened on it: the launch is read back step by
// step afterwards, and a page whose only sentence is "Done" tells a reader
// nothing about what the run decided or found there.
func TestEveryStepThatRanSaysWhatHappened(t *testing.T) {
	steps := &launchSteps{}
	steps.reset(planLaunchSteps("age2", &launcher.Configuration{
		Config: launcher.Config{CanAddHost: true, SetupCommand: []string{"prep"}},
		Client: launcher.Client{
			Executable: launcher.Executable{Path: launcher.ModeAuto},
			Isolation:  launcher.ClientIsolation{Metadata: "required", Profiles: "required"},
		},
		Server: launcher.Server{
			Start:               launcher.ModeAuto,
			BattleServerManager: launcher.BattleServerManager{Run: launcher.ModeTrue},
		},
	}))

	// The narration of a whole launch, phase by phase, in the run's own words,
	// sections included: they are how the tracker knows that the "Cleaning up"
	// before the game search is a previous run's leftovers and not this one's.
	for _, line := range []struct{ level, text string }{
		{"section", "Configuration"},
		{"detail", "main config file: resources/config.toml"},
		{"step", "Looking for the game..."},
		{"ok", "Game found on Steam."},
		{"step", "Looking for servers..."},
		{"section", "Initial teardown"},
		{"step", "Cleaning up (if needed)..."},
		{"step", "Some Age game is already running, waiting up to 1 minute for the game to exit."},
		{"section", "Execution"},
		{"step", "Setting up..."},
		{"step", "Starting battle server manager..."},
		{"step", "Starting server, authorize it in firewall if needed..."},
		{"ok", "Server started."},
		{"step", "Adding hosts to hosts file with IP 192.168.1.5..."},
		{"step", "Adding server certificate to the local store..."},
		{"step", "Backing up profiles and metadata."},
		{"step", "Starting game, authorize it if needed..."},
		{"ok", "Game started."},
	} {
		steps.observe(line.level, line.text)
	}
	steps.note("server", "Using the server at 192.168.1.5.")
	steps.finish(true, false)

	states := statesOf(steps.steps)
	notes := map[string]string{}
	for _, step := range steps.steps {
		notes[step.ID] = step.Note
	}
	want := map[string]string{
		"game":    "Game found on Steam.",
		"revert":  "Cleaning up (if needed)",
		"setup":   "Setting up",
		"battle":  "Starting battle server manager",
		"server":  "Using the server at 192.168.1.5.",
		"hosts":   "Adding hosts to hosts file with IP 192.168.1.5",
		"certs":   "Adding server certificate to the local store",
		"isolate": "Backing up profiles and metadata.",
		"launch":  "Game started.",
	}
	for id, sentence := range want {
		if states[id] != stepDone {
			t.Errorf("%s = %q, want done", id, states[id])
		}
		if notes[id] != sentence {
			t.Errorf("%s note = %q, want %q", id, notes[id], sentence)
		}
	}
	for _, step := range steps.steps {
		if step.State == stepDone && step.Note == "" {
			t.Errorf("%s ended without a sentence", step.ID)
		}
	}
	// The teardown that clears a previous run's leftovers has its own page, and a
	// line of another phase said inside it ("already running, waiting") does not
	// take it over: the pages after it keep their place too.
	if states["restore"] != stepSkipped {
		t.Errorf("restore = %q, want it untouched by the initial teardown", states["restore"])
	}
	if states["wait"] != stepSkipped {
		t.Errorf("wait = %q, want it untouched by the initial teardown", states["wait"])
	}
}

// A line that names no step still belongs to the step it was said in: the run
// announces a phase and then reports the data of it in sentences no hint knows.
func TestStepsTakeTheDataOfThePhaseItIsIn(t *testing.T) {
	steps := &launchSteps{}
	steps.reset(planLaunchSteps("age2", &launcher.Configuration{
		Config: launcher.Config{CanAddHost: true},
		Client: launcher.Client{
			Executable: launcher.Executable{Path: launcher.ModeAuto},
			Isolation:  launcher.ClientIsolation{Metadata: "required", Profiles: "required"},
		},
		Server: launcher.Server{Start: launcher.ModeAuto},
	}))
	steps.observe("step", "Starting server, authorize it in firewall if needed...")
	steps.observe("detail", "Server executable path: C:/age/server.exe")
	if got := noteOf(steps.steps, "server"); got != "Server executable path: C:/age/server.exe" {
		t.Errorf("note = %q, want the data the phase reported", got)
	}
	// An outcome still wins over the data behind it, and the data over the
	// announcement the phase opened with.
	steps.observe("ok", "Server started.")
	steps.observe("detail", "Listening on 31978.")
	if got := noteOf(steps.steps, "server"); got != "Server started." {
		t.Errorf("note = %q, want the outcome", got)
	}
}

// The configuration rules steps out before the run: a setup command that is not
// configured, a hosts file that is not touched, a game with no battle server.
func TestPlanLaunchStepsSkipsWhatTheConfigurationRulesOut(t *testing.T) {
	cfg := &launcher.Configuration{
		Config: launcher.Config{CanAddHost: false},
		Client: launcher.Client{
			Executable: launcher.Executable{Path: launcher.ModeAuto},
			Isolation:  launcher.ClientIsolation{Metadata: launcher.ModeFalse, Profiles: launcher.ModeFalse},
		},
		Server: launcher.Server{Start: launcher.ModeTrue, BattleServerManager: launcher.BattleServerManager{Run: launcher.ModeFalse}},
	}
	states := statesOf(planLaunchSteps("age2", cfg))
	for _, id := range []string{"setup", "battle", "hosts", "isolate"} {
		if states[id] != stepSkipped {
			t.Errorf("%s = %q, want skipped", id, states[id])
		}
	}
	for _, id := range []string{"game", "server", "revert", "certs", "launch", "wait", "restore"} {
		if states[id] != stepPending {
			t.Errorf("%s = %q, want pending", id, states[id])
		}
	}

	// A launch that uses a configured server reaches it through the same page as
	// one that starts its own: there is no second server step to rule out.
	connecting := *cfg
	connecting.Server.Start = launcher.ModeFalse
	states = statesOf(planLaunchSteps("age2", &connecting))
	if states["server"] != stepPending {
		t.Errorf("server = %q for a configured server, want pending", states["server"])
	}
}

// A launch that ends well closes whatever was in progress; a canceled one does
// not blame it.
func TestStepsFinishClosesTheActiveOne(t *testing.T) {
	steps := &launchSteps{}
	steps.reset(planLaunchSteps("age2", &launcher.Configuration{
		Config: launcher.Config{CanAddHost: true},
		Client: launcher.Client{
			Executable: launcher.Executable{Path: launcher.ModeAuto},
			Isolation:  launcher.ClientIsolation{Metadata: "required", Profiles: "required"},
		},
		Server: launcher.Server{Start: launcher.ModeAuto},
	}))
	steps.observe("step", "Starting game...")

	steps.finish(true, false)
	if got := statesOf(steps.steps)["launch"]; got != stepDone {
		t.Errorf("launch = %q, want done", got)
	}

	steps.observe("step", "Waiting for the game...")
	steps.finish(false, true)
	if got := statesOf(steps.steps)["wait"]; got != stepSkipped {
		t.Errorf("wait after a cancel = %q, want skipped", got)
	}
}
