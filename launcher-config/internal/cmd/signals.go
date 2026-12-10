package cmd

import (
	"os"
	"os/signal"
	"sync/atomic"
)

// signalWatcher makes a termination signal something the main flow polls at a
// step boundary instead of a handler that unwinds the run: the journal records
// every applied change (and the pending entry of the step in progress covers a
// half applied one), so there is nothing to compensate and the flow only stops
// between steps reporting common.ErrSignal.
//
// There is deliberately NO notification goroutine behind it: the channel is
// buffered (see newSignalChanFn) and signal.Notify never blocks on it, so a
// signal simply stays queued until the main flow drains it. A goroutine would
// take the value out of the channel and flag it a moment later, and a signal
// that landed exactly in that gap - right before a boundary - would go unseen.
// With the main flow as the only receiver nothing can steal the signal from it,
// and no goroutine ever writes the exit code of a run or executes part of the
// flow. Shared by setup, revert, flushCache and stopAgent.
type signalWatcher struct {
	sigs     chan os.Signal
	received atomic.Bool
}

// watchSignals subscribes to the termination signals of the process. The
// returned function stops the subscription, so nothing outlives the run.
func watchSignals() (*signalWatcher, func()) {
	watcher := &signalWatcher{sigs: newSignalChanFn()}
	return watcher, func() {
		if watcher.sigs == nil {
			return
		}
		// Stop is enough: it unsubscribes the channel and guarantees that no
		// more signal is sent to it, so the buffer is released with the run.
		// Closing is neither needed nor wanted now - with no receiver waiting
		// for the close it would only turn a later read of the channel into a
		// receive of the zero value, which triggered() would have to special
		// case for no gain.
		signal.Stop(watcher.sigs)
	}
}

// triggered reports whether a termination signal arrived. The main flow is the
// only receiver of the channel, so a signal sent before this call is guaranteed
// to be either buffered (and drained here) or already flagged: the answer is
// deterministic instead of depending on when a goroutine happens to be
// scheduled.
//
// The flag is sticky: the first signal seen makes every later boundary report
// the same termination, which is what matters because the run only needs one
// signal to stop. A second signal sent while one is still buffered is dropped by
// the signal package (it never blocks on a full channel), which changes nothing:
// the first one already stops the run.
func (w *signalWatcher) triggered() bool {
	if w == nil || w.sigs == nil {
		return false
	}
	if w.received.Load() {
		return true
	}
	select {
	case _, ok := <-w.sigs:
		if !ok {
			return false
		}
		w.received.Store(true)
		return true
	default:
		return false
	}
}
