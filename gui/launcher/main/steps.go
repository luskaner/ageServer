package main

import (
	"math"
	"strings"
	"sync"

	"github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/launcher-common/launcher"
	"github.com/luskaner/ageServer/launcher-common/launcher/ops"
)

// LaunchStep is one action a launch may take, as the "Launch" screen paints it:
// a line of steps in the order the run would do them.
//
// The list is the potential work, not the work that happened, which is why a
// step can be skipped without being a failure: the configuration decides some of
// them before the run starts (a setup command that is not configured, a hosts
// file that is not touched, the battle server of a game that has none).
type LaunchStep struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// Hint is the sentence under the label: what the step does, for the reader
	// who does not recognise the name of the phase.
	Hint string `json:"hint"`
	// State is "pending" for a step not reached yet, "active" for the one in
	// progress, "done" for one that happened, "skipped" for one that turned out
	// not to apply, and "failed" for the one that stopped the launch.
	State string `json:"state"`
	// Note is what the step did, in the run's own words: the sentence the phase
	// ended on ("Game found on Steam.", "Server started."). A page paints it
	// instead of a generic "Done", and it is empty for a step that has not
	// spoken yet.
	Note string `json:"note"`
}

const (
	stepPending = "pending"
	stepActive  = "active"
	stepDone    = "done"
	stepSkipped = "skipped"
	stepFailed  = "failed"
)

// launchStepCatalog is every step a launch can take, in order. It is the whole
// ordered vocabulary; which of them applies is decided per run.
// The server is one step: looking for one, connecting to one and starting this
// launch's own are decisions of the same page, so they are not a second step the
// rail has to walk through. The revert of a previous run is listed before it
// because undoing what an interrupted run left behind is the first work of the
// launch; the server page is the question asked before the run and the start of
// this launch's own server later in it.
var launchStepCatalog = []struct{ id, label, hint string }{
	{"game", "Find the game", "locates the installed game launcher"},
	{"revert", "Revert the previous run", "puts back what an interrupted run left behind"},
	{"server", "Server", "connects to one or starts this launch's own"},
	{"setup", "Set up the machine", "runs the configured setup command"},
	{"battle", "Battle server", "starts the manager where the game needs one"},
	{"hosts", "Hosts file", "points the official domain at the server"},
	{"certs", "Certificates", "trusts the server's certificate"},
	{"isolate", "Isolate data", "keeps profiles and metadata apart"},
	{"launch", "Launch the game", "starts it with the session it needs"},
	{"wait", "Wait for the game", "until it exits"},
	{"restore", "Put the machine back", "undoes what this run changed"},
}

const (
	stepServer = "server"
	stepRevert = "revert"
)

// launchStepHints is how the run's own narration is read back as steps.
//
// The run speaks in sentences (`Step`, `Ok`, `Info` and the spinner labels), and
// those sentences are its contract with every frontend, so the window matches on
// them instead of asking the shared launcher to speak a second language. A new
// phase means a new entry here; `TestStepsFollowTheNarration` fails when one of
// the phrases disappears from the launcher, so the table cannot rot silently.
var launchStepHints = []struct {
	step  string
	hints []string
}{
	{"game", []string{"looking for the game", "game found", "game not found"}},
	// One page for the three ways to reach a server: the search of a
	// configuration that discovers, the verification of the configured one
	// ("serverStart is false" is the run saying it connects to an existing
	// server) and the start of this launch's own.
	{"server", []string{"looking for servers", "found server", "no servers found", "checking api server", "failed to resolve serverhost", "serverhost must be fulfilled", "usable address of the server", "starting server", "server started"}},
	// The initial teardown is read by stage instead (see enterStage): its
	// heading and the "Cleaning up (if needed)" under it are the only hints the
	// table can carry, because "Stopping config-admin-agent" is also said by the
	// teardown at the end of the run.
	{"revert", []string{"initial teardown", "cleaning up (if needed)"}},
	{"setup", []string{"setting up", "running setup command"}},
	{"battle", []string{"battle-server", "battle server manager"}},
	{"hosts", []string{"hosts file", "hosts entry", "saving hosts to", "api hosts"}},
	{"certs", []string{"certificate", "signing key"}},
	{"isolate", []string{"backing up", "backup", "isolating", "restoring"}},
	{"launch", []string{"starting agent", "agent started", "starting game", "game started"}},
	{"wait", []string{"waiting for the game", "already running, waiting", "game exited"}},
	{"restore", []string{"cleaning up", "stopping server", "revert command", "putting it back"}},
}

// launchSteps is the state of one launch's steps. The run narrates from several
// goroutines, so the whole thing is behind one mutex and every change is sent as
// the complete list: a window that missed an event still paints the truth.
type launchSteps struct {
	mu    sync.Mutex
	steps []LaunchStep
	// settled is the steps the configuration already ruled out. The run still
	// mentions the phase around them ("Setting up..." covers hosts, certificates
	// and isolation at once), so the narration must not revive them.
	settled map[string]bool
	// reached is the furthest step the run has announced: the guard that keeps
	// the pages moving forward.
	reached int
	// stage is the section of the run's narration the window is in, because the
	// initial teardown has a page of its own and its lines must not reach the
	// phases of this launch (see enterStage).
	stage string
	// notes is how decisive the sentence a step carries is, so a remark never
	// replaces the outcome it is about.
	notes map[string]int
}

// planLaunchSteps is the list a launch starts with: every step, with the ones the
// configuration already rules out marked as skipped.
func planLaunchSteps(gameID string, cfg *launcher.Configuration) []LaunchStep {
	officialLauncher := ops.OfficialClientLauncher(cfg.Client.Executable.Path)
	// "required" only isolates with the game's own launcher, so the answer the
	// run will take is the one to plan with.
	isolating := ops.ResolveIsolateValue(cfg.Client.Isolation.Profiles, officialLauncher) ||
		(gameID != game.AoE1 && gameID != game.DoW && ops.ResolveIsolateValue(cfg.Client.Isolation.Metadata, officialLauncher))
	// The server step is never ruled out: whichever way the launch reaches a
	// server (starting its own, connecting to a configured one, picking one from
	// the search) is that same page.
	skipped := map[string]bool{
		"setup":   len(cfg.Config.SetupCommand) == 0,
		"battle":  !battleServerManagerRuns(cfg.Server.BattleServerManager.Run, ops.GameRequiresBattleServer(gameID)),
		"hosts":   !cfg.Config.CanAddHost,
		"isolate": !isolating,
	}

	steps := make([]LaunchStep, 0, len(launchStepCatalog))
	for _, entry := range launchStepCatalog {
		state := stepPending
		if skipped[entry.id] {
			state = stepSkipped
		}
		steps = append(steps, LaunchStep{
			ID:    entry.id,
			Label: entry.label,
			Hint:  entry.hint,
			State: state,
		})
	}
	return steps
}

// reset installs the steps of a launch and tells the window about them.
func (s *launchSteps) reset(steps []LaunchStep) {
	settled := map[string]bool{}
	for _, step := range steps {
		if step.State == stepSkipped {
			settled[step.ID] = true
		}
	}
	s.mu.Lock()
	s.steps = steps
	s.settled = settled
	s.reached = -1
	s.stage = ""
	s.notes = map[string]int{}
	s.mu.Unlock()
	s.publish()
}

// noteRank is how decisive a line is as the sentence of its step: an Ok is the
// outcome, an Info a remark about it, a Detail or a plain line the data behind it,
// and a Step only the phase announcing itself. A warning belongs to the terminal:
// it is about what might go wrong, not about what the step decided.
func noteRank(level string) int {
	switch level {
	case "ok":
		return noteOutcome
	case "info":
		return noteRemark
	case "detail", "plain":
		return noteData
	case "step":
		return noteAnnouncement
	}
	return noteNone
}

const (
	noteNone = iota
	// noteAnnouncement is the phase saying it is starting ("Adding hosts to the
	// hosts file with IP 192.168.1.5"). It is the weakest sentence a step can
	// carry, and it is what a phase that only ever announces itself keeps.
	noteAnnouncement
	// noteData is what the phase said about its own work without saying how it
	// went: a count, a path, an address.
	noteData
	noteRemark
	noteOutcome
	// noteFailure is the sentence of the failure, which nothing replaces.
	noteFailure
)

// observe moves the steps according to something the run just said.
//
// Whatever was in progress is finished when a later step speaks, because the run
// is sequential. A step still pending is left pending: the two orders are not the
// same one (the server discovery of a configuration that asks for it happens
// before the run, the game search inside it), and a step that has not spoken yet
// may still be about to.
func (s *launchSteps) observe(level, text string) {
	if level == "section" {
		s.enterStage(text)
		return
	}
	idx := stepFor(text)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.steps == nil {
		return
	}
	if s.stage == stageInitialTeardown {
		// This run has done nothing yet: what is being undone is what a previous
		// one left behind, and it has a page of its own. A line that belongs to
		// another phase is still not the teardown's ("already running, waiting"
		// is said inside it too), so it is dropped instead of stealing the page.
		if idx >= 0 && s.steps[idx].ID != stepRevert {
			return
		}
		if revert := indexOfStep(stepRevert); revert >= 0 {
			if s.noteLocked(revert, noteRank(level), text) {
				s.publishLocked()
			}
		}
		return
	}
	if idx < 0 {
		// A line that names no step belongs to the one in progress: the run
		// announces a phase and then reports the heart of it in sentences the
		// hints cannot know ("Server executable path: …", "Agent started."), and
		// a page that dropped them would have nothing to say about the step it is
		// the page of.
		if active := s.activeIndex(); active >= 0 && s.noteLocked(active, noteRank(level), text) {
			s.publishLocked()
		}
		return
	}
	if idx < s.reached {
		// The run has already moved past this phase; a late line of it must not
		// drag the screen back to a step it finished. The server is the exception:
		// its page is the question before the run and the start of this launch's
		// own server in the middle of it, so the second moment still belongs to
		// that one page.
		if s.steps[idx].ID != stepServer {
			return
		}
		changed := s.noteLocked(idx, noteRank(level), text)
		if s.steps[idx].State == stepPending && !s.settled[stepServer] {
			s.steps[idx].State = stepDone
			changed = true
		}
		if changed {
			s.publishLocked()
		}
		return
	}
	s.reached = idx
	s.noteLocked(idx, noteRank(level), text)
	// Whatever was in progress is finished. The index is not enough: the pre-run
	// discovery can speak before the step that comes before it in the list, so
	// the run's own order is what closes a step, not its position.
	for i := range s.steps {
		if i != idx && s.steps[i].State == stepActive {
			s.steps[i].State = stepDone
		}
	}
	if s.steps[idx].State == stepPending && !s.settled[s.steps[idx].ID] {
		s.steps[idx].State = stepActive
	}
	s.publishLocked()
}

// stageInitialTeardown is the heading the run prints over the work it does to
// clear a previous run's leftovers.
const stageInitialTeardown = "Initial teardown"

// enterStage remembers the stage of the run's narration the window is in, and
// opens and closes the page of the initial teardown with it. That teardown puts
// back what a previous run left behind, so it is a step of the rail before the
// work of this launch instead of lines the window has to throw away.
func (s *launchSteps) enterStage(title string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	previous := s.stage
	s.stage = title
	if s.steps == nil {
		return
	}
	if title == stageInitialTeardown {
		s.activateLocked(stepRevert)
		return
	}
	if previous == stageInitialTeardown {
		s.closeLocked(stepRevert)
	}
}

// activateLocked puts a step in progress and closes whatever was. The steps are
// sequential, so the step that speaks owns the page the run is on.
func (s *launchSteps) activateLocked(id string) {
	idx := indexOfStep(id)
	if idx < 0 || s.settled[id] || s.steps == nil {
		return
	}
	if idx > s.reached {
		s.reached = idx
	}
	for i := range s.steps {
		if i != idx && s.steps[i].State == stepActive {
			s.steps[i].State = stepDone
		}
	}
	if s.steps[idx].State == stepPending {
		s.steps[idx].State = stepActive
	}
	s.publishLocked()
}

// closeLocked ends a step that was in progress without blaming it: the phase
// that takes the page over is what ended it, not a failure of its own.
func (s *launchSteps) closeLocked(id string) {
	idx := indexOfStep(id)
	if idx < 0 || s.steps == nil || s.steps[idx].State != stepActive {
		return
	}
	s.steps[idx].State = stepDone
	s.publishLocked()
}

// retryServer puts the server page back in progress after a server the window
// chose failed and the question is asked again: the page was not the end of the
// launch, it is the question that is open again. The failure sentence is cleared
// with it, because the next answer replaces it.
func (s *launchSteps) retryServer() {
	idx := indexOfStep(stepServer)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.steps == nil || s.settled[stepServer] {
		return
	}
	for i := range s.steps {
		if i != idx && s.steps[i].State == stepActive {
			s.steps[i].State = stepDone
		}
	}
	s.steps[idx].State = stepActive
	delete(s.notes, stepServer)
	s.steps[idx].Note = ""
	s.publishLocked()
}

// fail marks the step a failure belongs to: the one that spoke, or the one in
// progress when the line does not name a step of its own.
func (s *launchSteps) fail(text string) {
	idx := stepFor(text)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.steps == nil {
		return
	}
	if s.stage == stageInitialTeardown {
		// A teardown that could not put the previous run back is its page's
		// failure, not the failure of a phase of this launch a hint would name.
		idx = indexOfStep(stepRevert)
	}
	if idx < 0 {
		idx = s.activeIndex()
	}
	if idx >= 0 && !s.settled[s.steps[idx].ID] {
		// The run is sequential, so whatever was in progress is finished. It is
		// not "failed": the step that failed is the one the sentence names, and
		// that one can come before the step the run was on (the configured
		// server is verified before the game is even searched).
		for i := range s.steps {
			if i != idx && s.steps[i].State == stepActive {
				s.steps[i].State = stepDone
			}
		}
		s.steps[idx].State = stepFailed
		s.noteLocked(idx, noteFailure, text)
	}
	s.publishLocked()
}

// noteLocked keeps the sentence of a step, and only when it is at least as
// decisive as what the step already had: a phase announces itself before it says
// what it did, and the announcement is the weaker half of the two. It reports
// whether the sentence changed, so a line that loses does not repaint the pages.
func (s *launchSteps) noteLocked(idx int, rank int, text string) bool {
	if rank == noteNone || s.notes == nil || rank < s.notes[s.steps[idx].ID] {
		return false
	}
	if s.steps[idx].Note == sentence(text) {
		return false
	}
	s.notes[s.steps[idx].ID] = rank
	s.steps[idx].Note = sentence(text)
	return true
}

// sentence is a line of the run as the sentence of a step: an announcement trails
// off into an ellipsis that reads as "still going" next to a tick.
func sentence(text string) string {
	return strings.TrimSuffix(strings.TrimSpace(text), "...")
}

// done settles a step from a decision the window took before the run began, with
// the sentence it ends on. The game is found by the window, because the launch
// asks about the server only after it knows the game is there, so that page is
// already finished when the run starts: the run's own search speaks again later
// and must not reopen a step the rail has left behind.
func (s *launchSteps) done(id, text string) {
	idx := indexOfStep(id)
	if idx < 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.steps == nil || s.settled[id] {
		return
	}
	s.steps[idx].State = stepDone
	s.noteLocked(idx, noteOutcome, text)
	if idx > s.reached {
		s.reached = idx
	}
	s.publishLocked()
}

// skip settles a step from a decision the window took before the run began: the
// phase it names is not part of this launch, so its page goes and the run's
// narration cannot bring it back. The server question is answered after the plan
// is laid out, so the launch learns only there that it is not starting a server.
func (s *launchSteps) skip(id string) {
	idx := indexOfStep(id)
	if idx < 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.steps == nil || s.settled[id] {
		return
	}
	s.settled[id] = true
	s.steps[idx].State = stepSkipped
	s.steps[idx].Note = ""
	s.publishLocked()
}

// note sets the sentence of one step from a decision of the window, for the pages
// whose question the run does not narrate. It ranks as an outcome, so a remark the
// run says later cannot replace it.
func (s *launchSteps) note(id, text string) {
	idx := indexOfStep(id)
	if idx < 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.steps == nil {
		return
	}
	s.noteLocked(idx, noteOutcome, text)
	s.publishLocked()
}

// finish closes the steps of a launch: a failed one marks the step that stopped
// it red, a canceled one marks it as neither, and a successful one turns whatever
// never spoke into "not needed" — the run got to the end without it.
func (s *launchSteps) finish(ok bool, canceled bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.steps == nil {
		return
	}
	for i := range s.steps {
		switch s.steps[i].State {
		case stepActive:
			switch {
			case ok:
				s.steps[i].State = stepDone
			case canceled:
				s.steps[i].State = stepSkipped
			default:
				s.steps[i].State = stepFailed
			}
		case stepPending:
			// A step that never spoke did not apply. After a failure or a cancel
			// it simply was not reached, so it keeps the dim of one still to come.
			if ok {
				s.steps[i].State = stepSkipped
			}
		}
	}
	s.publishLocked()
}

// activeIndex is the step in progress, or -1.
func (s *launchSteps) activeIndex() int {
	for i, step := range s.steps {
		if step.State == stepActive {
			return i
		}
	}
	return -1
}

func (s *launchSteps) publish() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.publishLocked()
}

func (s *launchSteps) publishLocked() {
	steps := make([]LaunchStep, len(s.steps))
	copy(steps, s.steps)
	emit("run-steps", map[string]any{"steps": steps})
	// The taskbar button fills with the same plan the window paints: the step the
	// run is on out of the steps this launch takes. It is posted from here because
	// every change of the plan is already published from here.
	if update, ok := taskbarProgressFor(steps); ok {
		taskbar.post(update)
	}
}

// taskbarProgressFor is what the taskbar shows for the plan of a launch: the step
// in progress over the steps this launch will take. A skipped step is not work of
// this launch, so it is not counted in either half.
//
// The server is the exception: looking for one, connecting to one or starting
// this launch's own has no length the window knows, so its share is the
// indeterminate animation instead of a number that would guess. A plan with no
// step left to do (all skipped) has no progress to show.
func taskbarProgressFor(steps []LaunchStep) (taskbarUpdate, bool) {
	total, reached := 0, 0
	active := ""
	for _, step := range steps {
		if step.State == stepSkipped {
			continue
		}
		total++
		if step.State != stepPending {
			reached = total
		}
		if step.State == stepActive {
			active = step.ID
		}
	}
	if total == 0 {
		return taskbarUpdate{}, false
	}
	if active == stepServer {
		return taskbarUpdate{kind: taskbarIndeterminate}, true
	}
	return taskbarUpdateFor(int(math.Round(100 * float64(reached) / float64(total)))), true
}

// stepFor is the step a line of the run belongs to, or -1 when it belongs to
// none: a detail, a warning, the summary of the configuration.
func stepFor(text string) int {
	lower := strings.ToLower(text)
	for _, entry := range launchStepHints {
		for _, hint := range entry.hints {
			if strings.Contains(lower, hint) {
				return indexOfStep(entry.step)
			}
		}
	}
	return -1
}

func indexOfStep(id string) int {
	for i, entry := range launchStepCatalog {
		if entry.id == id {
			return i
		}
	}
	return -1
}

// trackedSteps is the steps of the run in flight, if any. A run is one at a
// time, so one tracker is enough, and an empty one ignores everything.
var trackedSteps = &launchSteps{}

// trackLine feeds one line of the run to the steps, and paints them after.
func trackLine(level, text string) {
	if level == "fail" || level == "fault" {
		trackedSteps.fail(text)
		return
	}
	trackedSteps.observe(level, text)
}
