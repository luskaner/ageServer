package main

import (
	"sync"
	"unsafe"
)

// taskbarUpdateKind is what the taskbar button should show: nothing, an
// indeterminate animation while the run only knows that something is happening,
// a measured percentage, or the overlay that says how the run ended.
type taskbarUpdateKind uint8

const (
	taskbarClear taskbarUpdateKind = iota
	taskbarIndeterminate
	taskbarValue
	taskbarResult
)

// taskbarOutcome is the small badge a taskbar icon carries once a run has ended:
// none, a check for success, or a cross for a failure.
type taskbarOutcome uint8

const (
	overlayNone taskbarOutcome = iota
	overlaySuccess
	overlayFailure
)

type taskbarUpdate struct {
	kind    taskbarUpdateKind
	percent int
	overlay taskbarOutcome
}

// taskbarProgress bridges the run's progress events to the taskbar icon. On
// Windows the COM object behind it is apartment-threaded, so runTaskbarLoop owns
// a locked OS thread; on macOS the dock is main-thread work and on Linux it is a
// D-Bus signal. Callers only post the latest state.
//
// Updates are coalesced: discovery can report hundreds of percentages, and the
// taskbar only needs the newest one. A buffered channel of one plus a drain keeps
// the sequence without blocking a run goroutine.
type taskbarProgress struct {
	mu      sync.Mutex
	started bool
	updates chan taskbarUpdate
	done    chan struct{}
	stopped chan struct{}
}

var taskbar = &taskbarProgress{}

func startTaskbarProgress(hwnd unsafe.Pointer) { taskbar.start(hwnd) }
func stopTaskbarProgress()                     { taskbar.stop() }
func clearTaskbarProgress()                    { taskbar.post(taskbarUpdate{kind: taskbarClear}) }

// setTaskbarOutcome leaves the badge of how the launch ended on the taskbar
// icon, so a window that is no longer in front still says whether it worked.
func setTaskbarOutcome(success bool) {
	overlay := overlayFailure
	if success {
		overlay = overlaySuccess
	}
	taskbar.post(taskbarUpdate{kind: taskbarResult, overlay: overlay})
}

// clearTaskbarOutcome removes the badge a previous launch left, so a new run
// starts from a plain icon.
func clearTaskbarOutcome() { taskbar.post(taskbarUpdate{kind: taskbarResult, overlay: overlayNone}) }

// taskbarUpdateFor maps the window progress value to the taskbar state. A
// negative value is the presenter's "no progress" marker; values above 100 are
// clamped so the taskbar cannot overflow its own range.
func taskbarUpdateFor(percent int) taskbarUpdate {
	if percent < 0 {
		return taskbarUpdate{kind: taskbarClear}
	}
	if percent > 100 {
		percent = 100
	}
	return taskbarUpdate{kind: taskbarValue, percent: percent}
}

func (t *taskbarProgress) start(hwnd unsafe.Pointer) {
	// A window whose native handle does not exist yet is started again on show;
	// each platform's loop decides whether the handle matters to it.
	if hwnd == nil && !taskbarHandleOptional {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.started {
		return
	}
	t.started = true
	t.updates = make(chan taskbarUpdate, 1)
	t.done = make(chan struct{})
	t.stopped = make(chan struct{})
	go runTaskbarLoop(hwnd, t.updates, t.done, t.stopped)
}

func (t *taskbarProgress) post(update taskbarUpdate) {
	t.mu.Lock()
	if !t.started {
		t.mu.Unlock()
		return
	}
	updates := t.updates
	t.mu.Unlock()

	select {
	case updates <- update:
	default:
		// Keep the newest value: drop the stale one, then retry once.
		select {
		case <-updates:
		default:
		}
		select {
		case updates <- update:
		default:
		}
	}
}

func (t *taskbarProgress) stop() {
	t.mu.Lock()
	if !t.started {
		t.mu.Unlock()
		return
	}
	t.started = false
	done, stopped := t.done, t.stopped
	t.mu.Unlock()

	close(done)
	<-stopped
}

// launcherState is what a dock that is not the Windows taskbar can show: a
// fraction of the work and one emblem that says how the run ended. The two
// emblems are freedesktop icon names, so a dock that knows them paints a green
// check or a red cross over the launcher's icon.
type launcherState struct {
	progress        float64
	progressVisible bool
	emblem          string
	emblemVisible   bool
}

const (
	launcherEmblemSuccess = "emblem-ok-symbolic"
	launcherEmblemFailure = "dialog-error-symbolic"
)

// launcherStateFor maps one taskbar update to what a dock shows. The state the
// dock had before is an input because a failure keeps it: the bar stays where the
// run stopped, which is what tells how far it got, while a success takes the bar
// away because the work is over and only the verdict is left.
func launcherStateFor(update taskbarUpdate, previous launcherState) launcherState {
	switch update.kind {
	case taskbarIndeterminate:
		return launcherState{}
	case taskbarValue:
		return launcherState{
			progress:        float64(update.percent) / 100,
			progressVisible: true,
		}
	case taskbarClear:
		return launcherState{}
	case taskbarResult:
		switch update.overlay {
		case overlaySuccess:
			return launcherState{emblem: launcherEmblemSuccess, emblemVisible: true}
		case overlayFailure:
			return launcherState{
				progress:        previous.progress,
				progressVisible: previous.progressVisible,
				emblem:          launcherEmblemFailure,
				emblemVisible:   true,
			}
		}
	}
	return launcherState{}
}
