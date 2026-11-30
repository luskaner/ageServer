package main

import (
	"fmt"
	"io"
	"strings"

	commonLogger "github.com/luskaner/ageServer/common/logger"
	launcherCommon "github.com/luskaner/ageServer/launcher-common"
	"github.com/luskaner/ageServer/launcher-common/launcher"
	"github.com/luskaner/ageServer/launcher-common/launcher/executor"
	"github.com/luskaner/ageServer/launcher-common/ui"
)

// RevertKind names one part of the machine that a run configures and that can
// be put back on its own. The result screen offers it for the failures a
// leftover of that part explains, because the sentence of the failure is not
// something a person can act on and the revert is.
type RevertKind string

const (
	RevertHosts        RevertKind = "hosts"
	RevertCertificates RevertKind = "certificates"
	RevertMetadata     RevertKind = "metadata"
	RevertProfiles     RevertKind = "profiles"
)

// RevertOutcome is what the result screen says after it asked for a revert: the
// run's own log carries the details, this is the sentence for the screen.
type RevertOutcome struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

// revertHostsCodes and revertCertificateCodes are the failures that a mapping or
// a trusted certificate explains. Either list offers both reverts, because the
// two travel together: the hosts entry is what makes the official domain resolve
// to the server whose certificate the client then has to trust.
var (
	revertHostsCodes = []int{
		launcher.ErrConfigIpMap,
		launcher.ErrConfigIpMapAdd,
		launcher.ErrServerUnreachable,
	}
	revertCertificateCodes = []int{
		launcher.ErrConfigCert,
		launcher.ErrConfigCertAdd,
		launcher.ErrConfigCACertAdd,
		launcher.ErrReadCert,
		launcher.ErrTrustCert,
		launcher.ErrCertMismatch,
		launcher.ErrServerConnectSecure,
	}
)

// recoveries is the result screen's second half: for a code, the reverts worth
// offering. A code that is not here has nothing a person can undo from that
// screen, and the terminal is the whole answer.
var recoveries = buildRecoveries()

func buildRecoveries() map[int][]RevertKind {
	out := make(map[int][]RevertKind, len(revertHostsCodes)+len(revertCertificateCodes)+3)
	for _, code := range revertHostsCodes {
		out[code] = []RevertKind{RevertHosts, RevertCertificates}
	}
	for _, code := range revertCertificateCodes {
		out[code] = []RevertKind{RevertCertificates, RevertHosts}
	}
	out[launcher.ErrInvalidIsolateMetadata] = []RevertKind{RevertMetadata}
	out[launcher.ErrInvalidIsolateProfiles] = []RevertKind{RevertProfiles}
	out[launcher.ErrMetadataProfilesSetup] = []RevertKind{RevertMetadata, RevertProfiles}
	return out
}

// revertLabel is the name of the part in the sentences of the revert itself. The
// result screen has its own labels for its buttons; these are for the log.
func revertLabel(kind RevertKind) string {
	switch kind {
	case RevertHosts:
		return "hosts mappings"
	case RevertCertificates:
		return "certificates"
	case RevertMetadata:
		return "metadata"
	case RevertProfiles:
		return "profiles"
	}
	return string(kind)
}

// revertFlags is the subset of the shared revert flag set that puts one part
// back. It is the flag set the config binary already understands, so a revert
// from this window can never do something the console could not.
func revertFlags(kind RevertKind, gameID string, logRoot string, cfg *launcher.Configuration) ([]string, error) {
	options := launcherCommon.NewConfigRevertFlagOptions()
	options.GameId = gameID
	options.LogRoot = logRoot
	switch kind {
	case RevertHosts:
		options.IPs = true
	case RevertCertificates:
		// The user store flag is registered on every platform but Linux, and the
		// flag set only emits what it registered, so setting it here is safe.
		options.Certs = true
		options.RemoveUserCert = true
	case RevertMetadata:
		options.Metadata = true
	case RevertProfiles:
		options.Profiles = true
	default:
		return nil, fmt.Errorf("Unknown revert %q.", kind)
	}
	if kind == RevertMetadata || kind == RevertProfiles {
		// Restoring the isolated data is addressed by the folder it was taken from,
		// which is the client isolation path of the configuration this run used.
		if cfg == nil || cfg.Client.Isolation.Path == "" {
			return nil, fmt.Errorf("This run did not isolate its data, so there is nothing to restore.")
		}
		options.DataPath = cfg.Client.Isolation.Path
	}
	return options.Flags(), nil
}

// Revert puts back the part a failed launch named, with the same helper the
// run's own teardown uses. It is not a second implementation of the revert: the
// subset is chosen with the shared flag set, and the elevation the operation
// needs is the one the config binary already asks for.
//
// The game's own certificate store is left out of a certificate revert: it needs
// the game folder, which the session resolves and this window does not duplicate
// (the next launch's teardown does it with the configuration in hand).
func (s *RunService) Revert(kind RevertKind) RevertOutcome {
	s.mu.Lock()
	busy := s.running || s.starting || s.reverting
	gameID := s.lastGame
	cfg := s.lastConfig
	s.mu.Unlock()
	if busy {
		return RevertOutcome{Message: "A launch is in progress. Try again when it ends."}
	}
	if gameID == "" {
		return RevertOutcome{Message: "No launch has run yet, so there is nothing to put back."}
	}

	flags, err := revertFlags(kind, gameID, commonLogger.FileLogger.Folder(), cfg)
	if err != nil {
		return RevertOutcome{Message: err.Error()}
	}

	s.mu.Lock()
	s.reverting = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.reverting = false
		s.mu.Unlock()
	}()

	lines := &logWriter{}
	emitLog("step", "Reverting "+revertLabel(kind)+"...")
	result := executor.RunRevert(flags, false, lines, nil)
	lines.flush()
	if result == nil || !result.Success() {
		message := "Reverting " + revertLabel(kind) + " failed."
		if result != nil && result.Err != nil {
			message += " " + result.Err.Error()
		}
		emitLog("fail", message)
		return RevertOutcome{Message: message}
	}
	message := "Reverted " + revertLabel(kind) + "."
	emitLog("ok", message)
	return RevertOutcome{OK: true, Message: message}
}

// logWriter is the revert helper's output as the run's own narration: the helper
// is a separate process writing steps and verdicts, and the terminal is where
// this window shows what happened. Lines are what the terminal paints, so a
// partial line waits for its newline and the colours the helper adds are
// stripped here rather than in the view.
type logWriter struct {
	pending string
	// sink is where a line goes. Nil means the window, which is the only caller
	// in production; tests install their own to read the lines.
	sink func(level, text string)
}

func (w *logWriter) Write(p []byte) (int, error) {
	w.pending += string(p)
	for {
		line, rest, found := strings.Cut(w.pending, "\n")
		if !found {
			break
		}
		w.emit(line)
		w.pending = rest
	}
	return len(p), nil
}

func (w *logWriter) emit(line string) {
	line = strings.TrimSpace(ui.StripANSI(line))
	if line == "" {
		return
	}
	sink := w.sink
	if sink == nil {
		sink = emitLog
	}
	sink("info", line)
}

func (w *logWriter) flush() {
	if w.pending != "" {
		w.emit(w.pending)
		w.pending = ""
	}
}

var _ io.Writer = (*logWriter)(nil)
