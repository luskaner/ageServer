package main

import (
	"fmt"
	"sync"

	"github.com/luskaner/ageServer/launcher-common/launcher"
	"github.com/luskaner/ageServer/launcher-common/launcher/ops/logger"
)

// windowReporter is the run's narration seen twice: the launcher.txt every
// frontend writes, and the lines the window paints. It wraps logger.Reporter
// instead of replacing it, so a bug report still carries the same file the
// launcher has always written.
//
// It also remembers the last failure, because the recovery of the client paths
// is decided from the exit code plus the sentence the run wrote: three different
// failures share ErrInvalidClientPath, and the message is what tells them apart.
//
// A Fail is the sentence of the failure ("Failed to backup profiles."); a Fault
// is a detail of it ("Exit code: 16."), often the exit code of a privileged
// helper. The sentence is the one a frontend shows, so it wins even when a
// detail is written after it; the detail is only the fallback for a failure
// that never had a sentence of its own.
type windowReporter struct {
	mu        sync.Mutex
	lastFail  string
	lastFault string
}

func (r *windowReporter) log(level, text string) {
	if level == "fail" || level == "fault" {
		r.mu.Lock()
		if level == "fail" {
			r.lastFail = text
		} else {
			r.lastFault = text
		}
		r.mu.Unlock()
	}
	emitLog(level, text)
}

func (r *windowReporter) failure() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.lastFail != "" {
		return r.lastFail
	}
	return r.lastFault
}

func (r *windowReporter) reset() {
	r.mu.Lock()
	r.lastFail = ""
	r.lastFault = ""
	r.mu.Unlock()
}

func (r *windowReporter) Ok(format string, a ...any) {
	logger.Reporter{}.Ok(format, a...)
	r.log("ok", fmt.Sprintf(format, a...))
}

func (r *windowReporter) Fail(format string, a ...any) {
	logger.Reporter{}.Fail(format, a...)
	r.log("fail", fmt.Sprintf(format, a...))
}

func (r *windowReporter) Warn(format string, a ...any) {
	logger.Reporter{}.Warn(format, a...)
	text := fmt.Sprintf(format, a...)
	r.log("warn", text)
	// The server's mode is advisory and the run must not wait for an
	// acknowledgement, so it is announced above the run as a notice instead of
	// being asked as a dialog.
	if text == launcher.SafeModeNotice {
		emit("run-notice", map[string]any{"text": text})
	}
}

func (r *windowReporter) Info(format string, a ...any) {
	logger.Reporter{}.Info(format, a...)
	r.log("info", fmt.Sprintf(format, a...))
}

func (r *windowReporter) Step(format string, a ...any) {
	logger.Reporter{}.Step(format, a...)
	r.log("step", fmt.Sprintf(format, a...))
}

func (r *windowReporter) Detail(format string, a ...any) {
	logger.Reporter{}.Detail(format, a...)
	r.log("detail", fmt.Sprintf(format, a...))
}

func (r *windowReporter) Fault(format string, a ...any) {
	logger.Reporter{}.Fault(format, a...)
	r.log("fault", fmt.Sprintf(format, a...))
}

func (r *windowReporter) Println(a ...any) {
	logger.Reporter{}.Println(a...)
	r.log("plain", fmt.Sprint(a...))
}

func (r *windowReporter) Printf(format string, a ...any) {
	logger.Reporter{}.Printf(format, a...)
	r.log("plain", fmt.Sprintf(format, a...))
}

var _ launcher.Reporter = (*windowReporter)(nil)

// emitLog sends one line of the run to the window. The level is the icon and
// the colour; "section" and "detail" are the presenter's headings and key/value
// pairs, which the window paints as part of the same log rather than as a second
// narration.
func emitLog(level, text string) {
	// The steps are painted from the same narration the terminal keeps: one
	// source of truth, and a window that reconnects still sees the whole list.
	trackLine(level, text)
	emit("run-log", map[string]any{"level": level, "text": text})
}

// collectingReporter gathers the warnings of a configuration resolution: the
// "Session" screen paints them above the plan it is showing.
//
// Only the advisory levels are kept. A resolved plan has nothing to say that is
// not a problem to read about — the files it read are already rows of the plan —
// and a screen that listed every line of a load would present the ordinary ones
// as if something were wrong. Nothing is emitted to the run's log either: this
// is a plan, and the log belongs to the launch that will follow it.
type collectingReporter struct {
	mu      sync.Mutex
	entries []string
}

func (r *collectingReporter) add(level, format string, a ...any) {
	if level != "warn" && level != "fail" {
		return
	}
	text := fmt.Sprintf(format, a...)
	r.mu.Lock()
	r.entries = append(r.entries, text)
	r.mu.Unlock()
}

func (r *collectingReporter) Ok(format string, a ...any)     { r.add("ok", format, a...) }
func (r *collectingReporter) Fail(format string, a ...any)   { r.add("fail", format, a...) }
func (r *collectingReporter) Warn(format string, a ...any)   { r.add("warn", format, a...) }
func (r *collectingReporter) Info(format string, a ...any)   { r.add("info", format, a...) }
func (r *collectingReporter) Step(format string, a ...any)   { r.add("step", format, a...) }
func (r *collectingReporter) Detail(format string, a ...any) { r.add("detail", format, a...) }
func (r *collectingReporter) Fault(format string, a ...any)  { r.add("fault", format, a...) }
func (r *collectingReporter) Println(a ...any)               { r.add("plain", "%s", fmt.Sprint(a...)) }
func (r *collectingReporter) Printf(format string, a ...any) { r.add("plain", format, a...) }

func (r *collectingReporter) warnings() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.entries...)
}

var _ launcher.Reporter = (*collectingReporter)(nil)

// windowPresenter draws where a run is, in the window's terms: the banner, the
// headings and the summary become log lines with their own emphasis, and the
// indicators become the spinner label and the progress bar.
type windowPresenter struct{}

func (windowPresenter) Banner(program, version string) {
	emitLog("info", fmt.Sprintf("%s %s", program, version))
}

func (windowPresenter) Section(title string) { emitLog("section", title) }

func (windowPresenter) KV(_ int, key, value string) {
	emitLog("detail", fmt.Sprintf("%s: %s", key, value))
}

// Hint is about a console that cannot show more; a window has nothing to
// announce, so it says nothing.
func (windowPresenter) Hint() string { return "" }

// ApplyOutput is the console's degradation choice; the window has no terminal to
// degrade.
func (windowPresenter) ApplyOutput(string) {}

// Start is the phase announcing itself. The taskbar is not touched here: its
// progress is the launch's plan (see taskbarProgressFor), which the steps own,
// and a spinner that painted over it would replace the step count with an
// animation for work the plan already places.
func (windowPresenter) Start(label string) launcher.Spinner {
	emitSpinner(label, "start")
	return windowSpinner{label: label}
}

func (windowPresenter) BeginProgress() launcher.Progress { return &windowProgress{} }

// ClearProgress takes the page's phase bar away. The taskbar keeps the launch's
// plan, so it is left to the steps.
func (windowPresenter) ClearProgress() {
	emit("run-progress", map[string]any{"percent": -1})
}

type windowSpinner struct {
	label string
}

func (s windowSpinner) Done(format string, a ...any) {
	emitSpinner(s.label, "done")
	emitLog("ok", fmt.Sprintf(format, a...))
}

func (s windowSpinner) Fail(format string, a ...any) {
	emitSpinner(s.label, "fail")
	emitLog("fail", fmt.Sprintf(format, a...))
}

func (s windowSpinner) Info(format string, a ...any) {
	emitSpinner(s.label, "stop")
	emitLog("info", fmt.Sprintf(format, a...))
}

func (s windowSpinner) Stop() { emitSpinner(s.label, "stop") }

func emitSpinner(label, state string) {
	switch state {
	case "start":
		// A spinner label is the phase announcing itself, which is the weakest
		// sentence a step can carry: what it did replaces it as soon as it ends.
		trackedSteps.observe("step", label)
	case "fail":
		trackedSteps.fail(label)
	}
	emit("run-spinner", map[string]any{"label": label, "state": state})
}

// windowProgress is the progress bar of the window. The discovery calls Set from
// several goroutines at once, so the emission is serialised: one writer, one
// event at a time.
type windowProgress struct {
	mu sync.Mutex
}

// Set is the bar of one phase of the run (the server search). It reaches the
// window only: the taskbar shows the plan's steps, and the server is the step
// whose taskbar progress is indeterminate.
func (p *windowProgress) Set(percent int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	emit("run-progress", map[string]any{"percent": percent})
}

func (p *windowProgress) Done() { p.Set(100) }

func (p *windowProgress) Fail() { p.Set(-1) }
