package main

import (
	"encoding/binary"
	"testing"
)

func TestTaskbarUpdateFor(t *testing.T) {
	tests := []struct {
		percent int
		kind    taskbarUpdateKind
		value   int
	}{
		{percent: -1, kind: taskbarClear},
		{percent: 0, kind: taskbarValue, value: 0},
		{percent: 42, kind: taskbarValue, value: 42},
		{percent: 100, kind: taskbarValue, value: 100},
		{percent: 101, kind: taskbarValue, value: 100},
	}
	for _, test := range tests {
		update := taskbarUpdateFor(test.percent)
		if update.kind != test.kind || update.percent != test.value {
			t.Errorf("taskbarUpdateFor(%d) = {%d, %d}, want {%d, %d}", test.percent, update.kind, update.percent, test.kind, test.value)
		}
	}
}

// The overlay an ended launch leaves says which of the two it was, and that is
// the whole point of it: a success and a failure must not look alike.
func TestSetTaskbarOutcomeAloneIsNotEnough(t *testing.T) {
	success := taskbarUpdate{kind: taskbarResult, overlay: overlaySuccess}
	failure := taskbarUpdate{kind: taskbarResult, overlay: overlayFailure}
	if success == failure {
		t.Fatal("success and failure produce the same taskbar update")
	}
}

// The icon is generated, so its header and its two pixels of interest are what a
// mistake would break: a wrong height draws garbage, a wrong glyph colour draws
// nothing.
func TestResultOverlayBitsHeader(t *testing.T) {
	bits := resultOverlayBits(overlaySuccess)
	const headerSize, xorSize, andSize = 40, overlaySize * overlaySize * 4, overlaySize * overlaySize / 8
	if len(bits) != headerSize+xorSize+andSize {
		t.Fatalf("bits = %d bytes, want %d", len(bits), headerSize+xorSize+andSize)
	}
	if got := binary.LittleEndian.Uint32(bits[0:]); got != headerSize {
		t.Errorf("header size = %d", got)
	}
	if got := binary.LittleEndian.Uint32(bits[4:]); got != overlaySize {
		t.Errorf("width = %d", got)
	}
	if got := binary.LittleEndian.Uint32(bits[8:]); got != 2*overlaySize {
		t.Errorf("height = %d, want %d for the XOR and the AND bitmap", got, 2*overlaySize)
	}
	if got := binary.LittleEndian.Uint16(bits[14:]); got != 32 {
		t.Errorf("bit count = %d, want 32", got)
	}
	// The AND mask is the last quarter: with an alpha channel every pixel is
	// opaque there, so the whole mask must be zero.
	for index, value := range bits[headerSize+xorSize:] {
		if value != 0 {
			t.Fatalf("AND mask byte %d = %d, want 0", index, value)
		}
	}
}

func TestResultOverlayBitsGlyphs(t *testing.T) {
	for _, overlay := range []taskbarOutcome{overlaySuccess, overlayFailure} {
		bits := resultOverlayBits(overlay)
		// The badge is a circle with a white glyph over it, so both colours have
		// to be there: a glyph that missed the centre would leave a plain dot.
		if whites := countPixels(bits, func(pixel rgb) bool { return pixel == (rgb{0xff, 0xff, 0xff}) }); whites == 0 {
			t.Errorf("overlay %d has no glyph pixels", overlay)
		}
		if filled := countPixels(bits, func(pixel rgb) bool { return pixel != (rgb{0xff, 0xff, 0xff}) }); filled == 0 {
			t.Errorf("overlay %d has no fill pixels", overlay)
		}
		if alpha := alphaAt(bits, overlaySize/2, overlaySize/2); alpha != 0xff {
			t.Errorf("overlay %d centre alpha = %d, want opaque", overlay, alpha)
		}
		// The top-left corner is outside the circle, which is what makes the
		// badge round instead of square.
		if alpha := alphaAt(bits, 0, 0); alpha != 0 {
			t.Errorf("overlay %d corner alpha = %d, want 0", overlay, alpha)
		}
	}
	// A success and a failure are the same shape in different colours, so the
	// colour of the fill is what tells them apart.
	successFill := pixelAt(resultOverlayBits(overlaySuccess), 3, overlaySize/2)
	failureFill := pixelAt(resultOverlayBits(overlayFailure), 3, overlaySize/2)
	if successFill == failureFill {
		t.Errorf("both overlays use %v as their fill", successFill)
	}
	if successFill.g <= successFill.r || failureFill.r <= failureFill.g {
		t.Errorf("fills are not green and red: %v, %v", successFill, failureFill)
	}
}

type rgb struct {
	r, g, b byte
}

// countPixels counts the pixels of a generated badge that match.
func countPixels(bits []byte, match func(rgb) bool) int {
	total := 0
	for y := range overlaySize {
		for x := range overlaySize {
			if match(pixelAt(bits, x, y)) {
				total++
			}
		}
	}
	return total
}

// alphaAt reads one pixel's alpha channel, with the row flipped because a DIB is
// written bottom-up.
func alphaAt(bits []byte, x, y int) byte {
	const headerSize = 40
	return bits[headerSize+(overlaySize-1-y)*overlaySize*4+x*4+3]
}

// pixelAt reads one pixel as RGB, with the row flipped because a DIB is written
// bottom-up.
func pixelAt(bits []byte, x, y int) rgb {
	const headerSize = 40
	offset := headerSize + (overlaySize-1-y)*overlaySize*4 + x*4
	return rgb{r: bits[offset+2], g: bits[offset+1], b: bits[offset]}
}

// The taskbar fills with the launch's plan: the step the run is on out of the
// steps this launch takes, counted without the ones the configuration ruled out.
func TestTaskbarProgressFor(t *testing.T) {
	plan := func(states map[string]string) []LaunchStep {
		steps := make([]LaunchStep, len(launchStepCatalog))
		for i, entry := range launchStepCatalog {
			state := stepPending
			if given, ok := states[entry.id]; ok {
				state = given
			}
			steps[i] = LaunchStep{ID: entry.id, State: state}
		}
		return steps
	}
	tests := []struct {
		name   string
		states map[string]string
		kind   taskbarUpdateKind
		value  int
	}{
		{name: "nothing done yet", states: nil, kind: taskbarValue, value: 0},
		{name: "first of eleven", states: map[string]string{"game": stepActive}, kind: taskbarValue, value: 9},
		{name: "third of eleven", states: map[string]string{"game": stepDone, "server": stepDone, "revert": stepActive}, kind: taskbarValue, value: 27},
		// The search of a server, the connection to one and the start of this
		// launch's own are the same step, and none of them knows its length.
		{name: "the server", states: map[string]string{"game": stepDone, "server": stepActive}, kind: taskbarIndeterminate},
		// A skipped step is not work of this launch, so it is in neither half.
		{name: "skipped steps are not counted", states: map[string]string{"game": stepDone, "server": stepDone, "revert": stepActive, "hosts": stepSkipped}, kind: taskbarValue, value: 30},
		{name: "stopped at the failure", states: map[string]string{"game": stepDone, "server": stepFailed}, kind: taskbarValue, value: 18},
		{name: "all of it", states: func() map[string]string {
			states := map[string]string{}
			for _, entry := range launchStepCatalog {
				states[entry.id] = stepDone
			}
			return states
		}(), kind: taskbarValue, value: 100},
	}
	for _, test := range tests {
		update, ok := taskbarProgressFor(plan(test.states))
		if !ok {
			t.Errorf("%s: no update", test.name)
			continue
		}
		if update.kind != test.kind || update.percent != test.value {
			t.Errorf("%s: update = {%d, %d}, want {%d, %d}", test.name, update.kind, update.percent, test.kind, test.value)
		}
	}
}

// A plan with nothing to do has no progress to paint, and no update is the one
// answer that does not overwrite whatever the icon was showing.
func TestTaskbarProgressForEmptyPlan(t *testing.T) {
	if update, ok := taskbarProgressFor(nil); ok {
		t.Errorf("empty plan produced %+v", update)
	}
	allSkipped := make([]LaunchStep, len(launchStepCatalog))
	for i, entry := range launchStepCatalog {
		allSkipped[i] = LaunchStep{ID: entry.id, State: stepSkipped}
	}
	if update, ok := taskbarProgressFor(allSkipped); ok {
		t.Errorf("all-skipped plan produced %+v", update)
	}
}

// A dock without a Windows taskbar gets the fraction and one emblem, and the two
// are never asked for at once: a run that is working has no verdict yet. A
// success takes the bar away; a failure keeps it where the run stopped, which is
// the only thing that says how far it got.
func TestLauncherStateFor(t *testing.T) {
	if state := launcherStateFor(taskbarUpdateFor(40), launcherState{}); !state.progressVisible || state.progress != 0.4 || state.emblemVisible {
		t.Errorf("progress state = %+v", state)
	}
	if state := launcherStateFor(taskbarUpdate{kind: taskbarResult, overlay: overlaySuccess}, launcherState{progress: 0.4, progressVisible: true}); state.emblem != launcherEmblemSuccess || !state.emblemVisible || state.progressVisible {
		t.Errorf("success state = %+v", state)
	}
	previous := launcherState{progress: 0.4, progressVisible: true}
	if state := launcherStateFor(taskbarUpdate{kind: taskbarResult, overlay: overlayFailure}, previous); state.emblem != launcherEmblemFailure || !state.emblemVisible || !state.progressVisible || state.progress != 0.4 {
		t.Errorf("failure state = %+v, want the bar kept at 0.4", state)
	}
	if state := launcherStateFor(taskbarUpdateFor(-1), launcherState{}); state.progressVisible || state.emblemVisible {
		t.Errorf("cleared state = %+v", state)
	}
}
