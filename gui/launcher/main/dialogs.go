package main

import (
	"fmt"
	"io"
	"net/netip"
	"strings"
	"sync"

	"github.com/luskaner/ageServer/launcher-common/launcher"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// Prompt kinds: the session's two questions, which the window draws on the page
// of the step that asks them.
const (
	promptSelectServer = "selectServer"
	promptConfirmStart = "confirmStartServer"
)

// The actions of the server question, besides picking a row.
const (
	actionOwnServer = "own"
	actionEnterHost = "host"
)

// serverActions is what a person can answer when no row is right: the search
// never stops, so a launch that finds nothing answering must still be able to go
// on with a server of its own or with an address typed by hand.
var serverActions = []promptAction{
	{ID: actionOwnServer, Label: "Start my own server"},
	{ID: actionEnterHost, Label: "Use another host"},
}

// promptAction is one button of a question: the label a person reads, and the id
// the answer carries back.
type promptAction struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// promptRequest is what the interface receives when a question is waiting. The
// answer travels back through Answer(promptID, answer).
type promptRequest struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Text string `json:"text"`
	// Servers are the rows of the server question: the servers the search has
	// found, fastest first. It is empty until one answers, which is why the
	// search keeps running instead of ending the question.
	Servers []launcher.ServerCandidate `json:"servers"`
	// Searching says the rows may still grow: the window keeps looking while the
	// question is open.
	Searching bool `json:"searching"`
	// Actions are the buttons under the rows, and NeedsHost is the host field
	// that goes with the one that asks for an address.
	Actions   []promptAction `json:"actions"`
	NeedsHost bool           `json:"needsHost"`
}

// Answer is the typed reply to a prompt. Only the fields the question asked for
// are read: Accept for the yes/no one, Key for a row of the server list, and
// Action (with Text, when the action asks for one) for a button.
type Answer struct {
	// Key names the chosen server: its id (what a row answers with) or its
	// address. The hub turns either into the address the run will connect to,
	// because the best address can change between passes.
	Key string `json:"key"`
	// Action is the id of the button that was pressed instead of a row.
	Action string `json:"action"`
	// Text is what a question that asks for a host was given.
	Text string `json:"text"`
	// Accept is the yes of a question that asks for one.
	Accept bool `json:"accept"`
}

// AnswerResult is what the window gets back for an answer: whether the question
// took it, and why not when it did not. A refusal leaves the question open with
// the field as the person left it, so the reason is painted next to that field
// instead of only in the terminal, which is collapsed while the question waits.
type AnswerResult struct {
	Accepted bool   `json:"accepted"`
	Reason   string `json:"reason"`
}

// cancellation is what an abandoned prompt replies: no row, no action, and no
// yes. It is what a Stop, or the closing of the window, means to a run that is
// still asking, and every question reads it as "do not go ahead".
var cancellation = Answer{}

// pendingPrompt is one question waiting for its answer.
type pendingPrompt struct {
	answer chan Answer
	// mu guards the request and open: the search that feeds the rows reads and
	// writes the request while the answer closes the question, so the two must
	// not race.
	mu      sync.Mutex
	request promptRequest
	open    bool
}

// id is the prompt's own id, which is what the interface answers with.
func (p *pendingPrompt) id() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.request.ID
}

// settle closes the question and reports whether this call is the one that did
// it, so an answer that arrives twice is delivered once.
func (p *pendingPrompt) settle() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.open {
		return false
	}
	p.open = false
	return true
}

// stopped reports whether the question is over, which is how the search that
// feeds its rows knows to stop.
func (p *pendingPrompt) stopped() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.open
}

// setServers replaces the rows of the question and returns it, so the caller can
// announce the new list without holding the lock while it emits.
func (p *pendingPrompt) setServers(servers []launcher.ServerCandidate) promptRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.request.Servers = servers
	return p.request
}

// accepts reports whether an answer is one the question offered.
func (p *pendingPrompt) accepts(answer Answer) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.request.accepts(answer)
}

// promptHub serialises the questions of one run: one prompt at a time, a
// mutex-protected slot for it, and an abandoned mode that answers everything
// after a Stop by itself. It exists because the run's dialogs are called from
// the session goroutine while answers arrive from the interface's goroutine.
type promptHub struct {
	mu        sync.Mutex
	pending   *pendingPrompt
	abandoned bool
	counter   int
}

// hubEvents is how the hub tells the window about a question. It is a variable so
// a test can read what the window would have been told without a window.
var hubEvents = emit

// reset clears the abandoned mode and drops any prompt left from a previous run,
// so "Launch again" asks again instead of answering by itself.
func (h *promptHub) reset() {
	h.mu.Lock()
	h.abandoned = false
	pending := h.pending
	h.pending = nil
	h.mu.Unlock()
	if pending != nil {
		if pending.settle() {
			pending.answer <- cancellation
		}
		h.closeDialog(pending)
	}
}

// closeDialog tells the window that the question it is showing no longer has a
// run behind it. Without it a Stop, or the close of the window, would answer the
// question and leave it on screen over a run that is over.
func (h *promptHub) closeDialog(pending *pendingPrompt) {
	hubEvents("dialog-closed", map[string]any{"id": pending.id()})
}

// abandon answers the pending prompt with its default and makes every following
// one answer itself: after a Stop there may be another question (the server
// confirmation follows the picker), and the run cannot wait for a window that
// is no longer listening.
func (h *promptHub) abandon() {
	h.mu.Lock()
	h.abandoned = true
	pending := h.pending
	h.pending = nil
	h.mu.Unlock()
	if pending != nil {
		if pending.settle() {
			pending.answer <- cancellation
		}
		h.closeDialog(pending)
	}
}

// open publishes a question and returns it, before waiting for its answer.
//
// The server question needs the two halves apart: its rows arrive from a search
// that runs while the question is open, and they are addressed through the
// returned prompt. ok is false when the hub is abandoned or already asking
// something, in which case the caller answers itself.
func (h *promptHub) open(request promptRequest) (*pendingPrompt, bool) {
	h.mu.Lock()
	if h.abandoned {
		h.mu.Unlock()
		return nil, false
	}
	if h.pending != nil {
		// One at a time: a second question is a programming error, and answering
		// it with the default is better than deadlocking the run.
		h.mu.Unlock()
		emitLog("fault", "A second dialog was requested while one was still open; it was answered with its default.")
		return nil, false
	}
	h.counter++
	request.ID = fmt.Sprintf("prompt-%d", h.counter)
	pending := &pendingPrompt{request: request, answer: make(chan Answer, 1), open: true}
	h.pending = pending
	h.mu.Unlock()

	hubEvents("dialog-request", request)
	return pending, true
}

// ask publishes a question and waits for its answer.
func (h *promptHub) ask(request promptRequest) Answer {
	pending, ok := h.open(request)
	if !ok {
		return cancellation
	}
	return <-pending.answer
}

// updateServers replaces the rows of a server question that is still waiting, and
// re-announces it under the same id so the window repaints the table instead of
// opening a second question. It does nothing once the question is over, which is
// how a search that outlives it stays harmless.
func (h *promptHub) updateServers(pending *pendingPrompt, servers []launcher.ServerCandidate) {
	h.mu.Lock()
	current := h.pending
	h.mu.Unlock()
	if current != pending {
		return
	}
	if pending.stopped() {
		return
	}
	hubEvents("dialog-request", pending.setServers(servers))
}

// answer closes a pending prompt. It reports whether the id named one and, when
// the answer was refused, why, so the interface can ignore a late answer from a
// prompt that was already abandoned and paint the reason of a refusal next to
// the field it is about.
func (h *promptHub) answer(id string, answer Answer) AnswerResult {
	h.mu.Lock()
	pending := h.pending
	if pending == nil || pending.id() != id {
		h.mu.Unlock()
		return AnswerResult{}
	}
	h.mu.Unlock()

	// What the rows and the buttons mean is validated here, before the run sees
	// it: a backend that answers an address no longer on the list, or an action
	// the question never offered, would otherwise send the run after a server
	// that was never shown. The search repaints the table while it waits, so the
	// answer names a server and not a position.
	resolved, problem := pending.resolveAnswer(answer)
	if problem != "" {
		// The question stays open, with the field the person filled as they left
		// it. The reason goes to the terminal and back to the window, which paints
		// it under that field: the terminal is collapsed while the question waits.
		emitLog("warn", problem)
		return AnswerResult{Reason: problem}
	}
	answer = resolved
	h.mu.Lock()
	if h.pending == pending {
		h.pending = nil
	}
	h.mu.Unlock()
	if pending.settle() {
		pending.answer <- answer
		h.closeDialog(pending)
	}
	return AnswerResult{Accepted: true}
}

// drop closes a question whose run is over without answering it: nothing waits
// for that answer any more, and the window must not keep a question that has no
// run behind it.
func (h *promptHub) drop(pending *pendingPrompt) {
	h.mu.Lock()
	if h.pending == pending {
		h.pending = nil
	}
	h.mu.Unlock()
	if pending.settle() {
		h.closeDialog(pending)
	}
}

// resolve answers a question from the backend itself, for the answers that are
// not a click: it is how a search that finds a single server uses it without
// asking.
func (h *promptHub) resolve(pending *pendingPrompt, answer Answer) bool {
	h.mu.Lock()
	if h.pending != pending {
		h.mu.Unlock()
		return false
	}
	h.pending = nil
	h.mu.Unlock()
	if !pending.settle() {
		return false
	}
	pending.answer <- answer
	h.closeDialog(pending)
	return true
}

// resolveAnswer says what is wrong with an answer before the run sees it, or ""
// when the question can act on it, and returns the answer with a row answer
// naming the address the run will use.
//
// A row may be answered by the server's id, which survives its best address
// changing between passes, or by an address the table is showing. Either one is
// turned into the address of that server in the list of this moment, so the run
// never connects to an address that is no longer the chosen server's.
//
// A refusal leaves the question open on purpose: closing it and asking again
// would wipe the field the person is still editing, and a table that disappears
// and comes back for a typo reads as a malfunction.
func (p *pendingPrompt) resolveAnswer(answer Answer) (Answer, string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.request.accepts(answer) {
		return answer, "The server question answered something it is not offering."
	}
	if answer.Action == actionEnterHost {
		return answer, hostProblem(answer.Text)
	}
	if answer.Action == "" && answer.Key != "" {
		for _, server := range p.request.Servers {
			if server.Id == answer.Key || server.Ip == answer.Key {
				answer.Key = server.Ip
				break
			}
		}
	}
	return answer, ""
}

// hostProblem is what is wrong with an address typed by hand, or "" when it can
// be used.
func hostProblem(text string) string {
	host := strings.TrimSpace(text)
	if host == "" {
		return "The server host is empty."
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		if addr.Is6() {
			return "Only a host or an IPv4 address is supported, not an IPv6 address."
		}
		return ""
	}
	if !validHostname(host) {
		return "That is not a host name or an IPv4 address."
	}
	return ""
}

// validHostname reports whether host is a name a resolver can be asked about:
// dot-separated labels of letters, digits and hyphens, each label at most 63
// characters and neither starting nor ending with a hyphen, and the whole name at
// most 253. A trailing dot is the root and is allowed.
//
// Accepting anything else let a typo such as "not a valid host!" close the
// question and fail the run minutes later with "Failed to resolve serverHost";
// this is only the syntax, because whether the name resolves is the run's answer
// to give.
func validHostname(host string) bool {
	if len(host) > 253 {
		return false
	}
	name := strings.TrimSuffix(host, ".")
	if name == "" {
		return false
	}
	for label := range strings.SplitSeq(name, ".") {
		if label == "" || len(label) > 63 {
			return false
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			letter := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
			digit := r >= '0' && r <= '9'
			if !letter && !digit && r != '-' {
				return false
			}
		}
	}
	return true
}

// accepts reports whether an answer is one this question offered. Only the server
// question has answers to check: the others ask one thing and read one field.
func (r promptRequest) accepts(answer Answer) bool {
	if r.Kind != promptSelectServer {
		return true
	}
	if answer.Action != "" {
		for _, action := range r.Actions {
			if action.ID == answer.Action {
				return true
			}
		}
		return false
	}
	for _, server := range r.Servers {
		if answer.Key != "" && (server.Id == answer.Key || server.Ip == answer.Key) {
			return true
		}
	}
	return false
}

// pendingID is the id of the question waiting, or "". It exists for the tests
// that have to know which prompt to answer without reading the private slot.
func (h *promptHub) pendingID() string {
	h.mu.Lock()
	pending := h.pending
	h.mu.Unlock()
	if pending == nil {
		return ""
	}
	return pending.id()
}

// windowDialog is the Dialog the session asks when the window is the frontend.
//
// The server question of a launch is asked by the window itself, before the run
// starts (see resolveServerBeforeRun), because it offers more than picking a row
// and its rows keep arriving while it waits. What is left here is the picker a
// run asks for on its own: the same table, without the extra answers.
type windowDialog struct {
	hub *promptHub
}

func (d windowDialog) Name() string { return "window" }

func (d windowDialog) SelectServer(servers []launcher.ServerCandidate, _ io.Reader) (int, bool) {
	answer := d.hub.ask(promptRequest{
		Kind:    promptSelectServer,
		Text:    "Select the server to use",
		Servers: servers,
	})
	for index, server := range servers {
		if answer.Key != "" && (server.Id == answer.Key || server.Ip == answer.Key) {
			return index, true
		}
	}
	return 0, false
}

func (d windowDialog) ListCandidates([]launcher.ServerCandidate) {}

func (d windowDialog) ConfirmStartServer(text string, _ io.Reader) bool {
	return d.hub.ask(promptRequest{
		Kind:    promptConfirmStart,
		Text:    text,
		Actions: []promptAction{{ID: "start", Label: "Start it"}},
	}).Accept
}

// emit sends one event to the interface. The application is fetched rather than
// held because a bound service has no application of its own; a test that builds
// the service without one gets no events instead of a nil dereference.
func emit(name string, payload any) {
	if app := application.Get(); app != nil {
		app.Event.Emit(name, payload)
	}
}
