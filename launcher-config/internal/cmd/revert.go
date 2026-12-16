package cmd

import (
	"errors"
	"io/fs"
	"os"
	"runtime"
	"slices"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/common/logger"
	launcherCommon "github.com/luskaner/ageServer/launcher-common"
	launcherCommonCmd "github.com/luskaner/ageServer/launcher-common/cmd/config"
	"github.com/luskaner/ageServer/launcher-common/journal"
	commonUi "github.com/luskaner/ageServer/launcher-common/ui"
	commonUserData "github.com/luskaner/ageServer/launcher-common/userData"
	"github.com/luskaner/ageServer/launcher-config/internal"
	"github.com/luskaner/ageServer/launcher-config/internal/userData"
	"github.com/spf13/pflag"
)

var revertValues *launcherCommonCmd.RevertValues

// revertStepResult is what one step of runRevert produced.
type revertStepResult struct {
	// err is the underlying error to report (nil when the step only reports an
	// exit code).
	err error
	// code is the exit code of the step: common.ErrSuccess means the step undid
	// its change.
	code int
	// kinds are the journal kinds the step undid and therefore the only ones the
	// run removes from the journal. A step that could not undo everything it was
	// asked for (the admin step skipped by the elevation gate) reports the subset
	// it did undo, so the rest stays recorded.
	kinds []journal.Kind
}

// revertStep is one unit of work of runRevert. Unlike a setup step it records
// nothing: the entries of a revert are the ones the setup left behind, and a
// step that succeeded deletes its own. A step that failed keeps them, so the next
// revert retries it idempotently, and every requested step runs even when an
// earlier one failed.
type revertStep struct {
	// requested are the journal kinds the step undoes. An empty list means this
	// run does not ask for the step.
	requested []journal.Kind
	// run executes the step.
	run func() revertStepResult
}

// revertFlagsToKinds maps the revert flags to the journal kinds they undo, in the
// order of the steps of the run: userCert, metadata, profiles, gameCACert, hosts,
// localCert, hostFile, certFile, apiCertFile, sigKeyFile.
//
// It is a pure function so the table can be tested on its own. It receives the
// values the run uses, that is, AFTER --all has been expanded into the other
// flags and after the per-game disables (AoE I: DE has neither metadata nor a
// game store; AoE IV: AE has no game store); --all itself is NOT expanded here.
// A boolean flag contributes its kind when it is set and a path flag when its
// path is not empty, and nil means the run asked for nothing.
func revertFlagsToKinds(values *launcherCommonCmd.RevertValues) []journal.Kind {
	var kinds []journal.Kind
	if values.RemoveUserCert {
		kinds = append(kinds, journal.KindUserCert)
	}
	if values.Metadata {
		kinds = append(kinds, journal.KindMetadata)
	}
	if values.Profiles {
		kinds = append(kinds, journal.KindProfiles)
	}
	if values.RestoreCAStoreCert {
		kinds = append(kinds, journal.KindGameCACert)
	}
	if values.IPs {
		kinds = append(kinds, journal.KindHosts)
	}
	if values.Certs {
		kinds = append(kinds, journal.KindLocalCert)
	}
	if values.HostFilePath != "" {
		kinds = append(kinds, journal.KindHostFile)
	}
	if values.CertFilePath != "" {
		kinds = append(kinds, journal.KindCertFile)
	}
	if values.ApiCertFilePath != "" {
		kinds = append(kinds, journal.KindApiCertFile)
	}
	if values.SigKeyFilePath != "" {
		kinds = append(kinds, journal.KindSigKeyFile)
	}
	return kinds
}

// asked reports whether the run asked for any of the kinds. A step only runs when
// the flags of the run map to one of its kinds, so the flags -> kinds table is the
// single source of truth of what a revert does.
func asked(requested []journal.Kind, kinds ...journal.Kind) bool {
	return slices.ContainsFunc(kinds, func(kind journal.Kind) bool {
		return slices.Contains(requested, kind)
	})
}

// contentGameSupported reports whether the game of the run is one whose user data
// the metadata and profiles steps know how to restore. An unsupported game is a
// failure of those steps only: the rest of the revert still runs.
func contentGameSupported() bool {
	if supportedGamesContainsFn(revertValues.GameId) {
		return true
	}
	commonLogger.Println(commonUi.Fail("Invalid game type"))
	return false
}

// contentDataPath resolves the data path the metadata and profiles steps restore
// under into path, and reports whether the step is a successful no-op instead.
//
// The four outcomes a revert has to tell apart:
//   - there is no data path at all: a configuration error. An empty path is what
//     a run that never got its flags (or a journal without a dataPath) looks
//     like, and resolving it against the working directory is exactly how the
//     isolated data ended up next to the binaries. It is reported as
//     ErrInvalidDataPath and the journal entry is conserved.
//   - the data path does not exist: nothing is isolated under it, so the step is
//     a successful no-op and its journal entry can go;
//   - the data path cannot be used: it exists but is not a directory, it cannot
//     be inspected at all (permissions, I/O), it is not anchored (a relative path
//     names no folder: the binaries resolve user data against their own
//     directory), or it IS the directory of the executables. All of them are
//     configuration errors, so the step fails with ErrInvalidDataPath and
//     conserves its entry (a path we cannot rule out is not an already reverted
//     state, so it must not be reported as done: the data isolated under it would
//     lose its record).
//   - the data path is a directory to restore under: path is resolved and the
//     step runs.
func contentDataPath() (noOp bool, code int) {
	if revertValues.DataPath == "" {
		commonLogger.Println(commonUi.Fail("No data path to restore under"))
		commonLogger.Println(commonUi.Detail("Set --dataPath to the game user data folder the setup isolated."))
		return false, internal.ErrInvalidDataPath
	}
	fileInfo, statErr := statFn(revertValues.DataPath)
	if statErr != nil {
		if !errors.Is(statErr, fs.ErrNotExist) {
			// Only a path that provably holds nothing is a no-op. A stat that
			// fails for another reason (permissions, I/O) may be hiding isolated
			// data, so it takes the failure path and keeps the journal entries.
			commonLogger.Println(commonUi.Warn("Cannot inspect %s: %s", revertValues.DataPath, statErr))
			return false, internal.ErrInvalidDataPath
		}
		commonLogger.Println(commonUi.Warn("Nothing to restore under %s: %s", revertValues.DataPath, statErr))
		return true, common.ErrSuccess
	}
	if fileInfo == nil || !fileInfo.IsDir() {
		commonLogger.Println(commonUi.Fail("The data path %s is not a directory", revertValues.DataPath))
		return false, internal.ErrInvalidDataPath
	}
	if rejectDataPathAtTheBinaries(revertValues.DataPath) {
		return false, internal.ErrInvalidDataPath
	}
	path = commonUserData.NewPath(revertValues.DataPath, revertValues.GameId)
	if path == nil {
		// The data path exists and is a directory, but it is not anchored:
		// commonUserData.NewPath refuses to resolve one against the working
		// directory, which the binaries set to the directory of their own
		// executables, so there is no folder to name and the restore cannot be
		// done. The steps keep their journal entries.
		commonLogger.Println(commonUi.Fail("The data path %s is not absolute: the isolated user data cannot be located under it", revertValues.DataPath))
		return false, internal.ErrInvalidDataPath
	}
	return false, common.ErrSuccess
}

// revertUserCertStep removes the certificate from the user's trusted root store. The
// store is a single primitive (the whole set or nothing), so the step cannot leave
// it half changed.
func revertUserCertStep(active bool) revertStep {
	step := revertStep{}
	if active {
		step.requested = []journal.Kind{journal.KindUserCert}
	}
	step.run = func() revertStepResult {
		commonLogger.Println(commonUi.Step("Removing user certificates, authorize it if needed..."))
		removedCerts, removeErr := removeUserCertsFn()
		if removedCerts == nil {
			commonLogger.Println(commonUi.Fail("Failed to remove user certificates"))
			if removeErr != nil {
				commonLogger.Println(commonUi.Fault("Error message: %s", removeErr))
			}
			return revertStepResult{err: removeErr, code: internal.ErrUserCertRemove}
		}
		commonLogger.Println(commonUi.Ok("Successfully removed user certificates"))
		return revertStepResult{code: common.ErrSuccess, kinds: []journal.Kind{journal.KindUserCert}}
	}
	return step
}

// revertMetadataStep restores the metadata the setup isolated. It is idempotent: with
// nothing isolated under the data path there is nothing to restore and the step
// succeeds (a data path the run cannot use is a failure, see contentDataPath).
//
// The success line is only printed for a real restore (ResultDone): a restore
// that reports it had nothing to do has not given the user their data back, and
// saying otherwise is what hid the stranded .bak folders.
//
// Unlike the profiles step, a ResultNothingToDo here does remove the entry: the
// metadata is one folder, and userData.MetadataForRestore names it explicitly
// without creating it (a folder with only metadata.bak answers ResultDone, not
// "nothing to do"; the three variants missing is genuinely empty), so
// ResultNothingToDo means the folder was inspected in full and there is nothing
// isolated under it. Keeping the record would leave the journal dirty forever,
// which is what makes the launcher announce a revert on every exit.
func revertMetadataStep(active bool) revertStep {
	step := revertStep{}
	if active {
		step.requested = []journal.Kind{journal.KindMetadata}
	}
	step.run = func() revertStepResult {
		commonLogger.Println(commonUi.Step("Restoring metadata"))
		if !contentGameSupported() {
			return revertStepResult{code: launcherCommon.ErrInvalidGame}
		}
		noOp, code := contentDataPath()
		if code != common.ErrSuccess {
			commonLogger.Println(commonUi.Fail("Invalid data path"))
			return revertStepResult{code: code}
		}
		if noOp {
			// The run itself proved there is nothing under the data path.
			commonLogger.Println(commonUi.Ok("Successfully restored metadata"))
			return revertStepResult{code: common.ErrSuccess, kinds: []journal.Kind{journal.KindMetadata}}
		}
		switch metadataRestoreFn(path) {
		case userData.ResultFailed:
			commonLogger.Println(commonUi.Fail("Failed to restore metadata"))
			return revertStepResult{code: internal.ErrMetadataRestore}
		case userData.ResultNothingToDo:
			commonLogger.Println(commonUi.Ok("Nothing to restore in the metadata folder of %s", revertValues.DataPath))
			return revertStepResult{code: common.ErrSuccess, kinds: []journal.Kind{journal.KindMetadata}}
		default:
			commonLogger.Println(commonUi.Ok("Successfully restored metadata"))
			return revertStepResult{code: common.ErrSuccess, kinds: []journal.Kind{journal.KindMetadata}}
		}
	}
	return step
}

// gameDataFolderAbsent reports whether the folder the game's user data lives in
// under the resolved data path is provably not there.
//
// It is the same proven absence the profiles enumeration tells apart (fs.ErrNotExist
// of a data path that was already validated and resolved into path), asked once in
// the run too, because the journal record has to go with it: a revert of a game
// that was never played on this machine has nothing to restore and nothing that
// could be hidden behind the absence, so it is a successful no-op. Anything else
// (the folder is there, or it cannot be inspected at all) is not an absence and
// keeps the conservative answer of the step.
func gameDataFolderAbsent() bool {
	if path == nil {
		return false
	}
	_, err := statFn(path.String())
	return err != nil && errors.Is(err, fs.ErrNotExist)
}

// revertProfilesStep restores the profiles the setup isolated. Like the metadata step it
// is an idempotent no-op when there is nothing isolated under the data path.
//
// The decided contract for a restore that reports ResultNothingToDo under an
// existing data path: the run succeeds, it does NOT print "Successfully restored
// profiles" (nothing was restored) and the KindProfiles entry is CONSERVED.
// NothingToDo is what a stranded .bak save looks like when the enumeration cannot
// see it, so deleting the record would leave it stranded forever.
//
// The entry is deleted when the run itself proved there is nothing under the data
// path, which is the absence of the data path and the absence of the game's own
// folder inside it: a game that was never played on this machine has no data to
// restore and nothing that could be hiding, so failing it (exit 13) and keeping
// the record forever was wrong on every machine where that game is not installed.
func revertProfilesStep(active bool) revertStep {
	step := revertStep{}
	if active {
		step.requested = []journal.Kind{journal.KindProfiles}
	}
	step.run = func() revertStepResult {
		commonLogger.Println(commonUi.Step("Restoring profiles"))
		if !contentGameSupported() {
			return revertStepResult{code: launcherCommon.ErrInvalidGame}
		}
		noOp, code := contentDataPath()
		if code != common.ErrSuccess {
			commonLogger.Println(commonUi.Fail("Invalid data path"))
			return revertStepResult{code: code}
		}
		if noOp {
			// The run itself proved there is nothing under the data path.
			commonLogger.Println(commonUi.Ok("Successfully restored profiles"))
			return revertStepResult{code: common.ErrSuccess, kinds: []journal.Kind{journal.KindProfiles}}
		}
		if gameDataFolderAbsent() {
			// Proven absence, the same one the enumeration distinguishes: there is
			// no folder for this game, so there is nothing to restore and nothing
			// hidden behind the absence.
			commonLogger.Println(commonUi.Ok("Nothing to restore under %s: there is no data folder for the game there", revertValues.DataPath))
			return revertStepResult{code: common.ErrSuccess, kinds: []journal.Kind{journal.KindProfiles}}
		}
		// reverseFailed is the "not everything is going away" hint the profiles
		// restore has always used: --all is the only case where it is false.
		switch restoreProfilesFn(path, !revertValues.RemoveAll) {
		case userData.ResultFailed:
			commonLogger.Println(commonUi.Fail("Failed to restore profiles"))
			return revertStepResult{code: internal.ErrProfilesRestore}
		case userData.ResultNothingToDo:
			commonLogger.Println(commonUi.Warn("The profiles restore had nothing to restore under %s: keeping the %s entry so the backup is not forgotten", revertValues.DataPath, journal.KindProfiles))
			return revertStepResult{code: common.ErrSuccess}
		default:
			commonLogger.Println(commonUi.Ok("Successfully restored profiles"))
			return revertStepResult{code: common.ErrSuccess, kinds: []journal.Kind{journal.KindProfiles}}
		}
	}
	return step
}

// revertGameCACertStep restores the game's trusted root store from the backup the setup
// left. It is the only step that needs the game path.
func revertGameCACertStep(active bool) revertStep {
	step := revertStep{}
	if active {
		step.requested = []journal.Kind{journal.KindGameCACert}
	}
	step.run = func() revertStepResult {
		commonLogger.Println(commonUi.Step("Restoring original certificate game's store..."))
		if revertValues.GamePath == "" {
			commonLogger.Println(commonUi.Fail("Game path is required to restore the original game's store"))
			return revertStepResult{code: internal.ErrGamePathMissing}
		}
		restoreErr, _ := newCACertFn(revertValues.GameId, revertValues.GamePath).Restore()
		if restoreErr != nil {
			commonLogger.Println(commonUi.Fail("Failed to restore original game's store."))
			commonLogger.Println(commonUi.Fault("Received error:"))
			commonLogger.Println(commonUi.Detail("%s", restoreErr))
			return revertStepResult{err: restoreErr, code: internal.ErrGameCertRestore}
		}
		commonLogger.Println(commonUi.Ok("Successfully restored original game's store."))
		return revertStepResult{code: common.ErrSuccess, kinds: []journal.Kind{journal.KindGameCACert}}
	}
	return step
}

// revertAdminStep removes the local certificate from the machine's trusted root store
// and/or the game's host mappings through the elevated config-admin (or the
// config-admin-agent).
//
// Its only report is a raw exit code and the elevated run may have applied any
// subset of what was asked for, so a failure conserves every requested entry and
// reports ErrAdminRevert. When the elevation gate skips the run (a custom hosts or
// certificate file was given) the records it skipped stay for a revert that does
// need elevation, which is the conservative direction (a lost entry is a change
// nobody ever undoes) -- except for a hosts record whose mapping is provably not
// in the system hosts file: such a record has nothing to undo, and keeping it is
// what left the launcher announcing a revert it could never finish on every start
// (see launcherCommon.UndoableWithoutElevation).
func revertAdminStep(hostsRequested bool, localCertRequested bool, agentPresent *bool) revertStep {
	requested := requestedAdminKinds(hostsRequested, localCertRequested)
	step := revertStep{requested: requested}
	step.run = func() revertStepResult {
		if !launcherCommon.RevertRequiresAdminElevationValues(revertValues) {
			undoable, kept := systemHostsUndoableWithoutElevationFn(revertValues, requested)
			if len(kept) > 0 {
				commonLogger.Println(commonUi.Warn("Keeping the %v records: removing them from the system needs elevation and a custom hosts or certificate file was given", kept))
			}
			return revertStepResult{code: common.ErrSuccess, kinds: undoable}
		}
		agentConnected := connectAgentFn() == nil
		if agentConnected {
			// The agent is live and answering, so make sure the defer stops it.
			*agentPresent = true
			commonLogger.Println(commonUi.Step("Communicating with config-admin-agent to remove local cert and/or host mappings..."))
		} else {
			str := "Running config-admin to remove local cert and/or host mappings"
			if !isAdminFn() {
				str += ", authorize it if needed"
			}
			commonLogger.Println(commonUi.Step("%s", str+"..."))
		}
		adminErr, rawCode := runRevertAdminFn(revertValues.LogRoot, revertValues.IPs, revertValues.Certs, !revertValues.RemoveAll)
		if adminErr == nil && rawCode == common.ErrSuccess {
			if agentConnected {
				commonLogger.Println(commonUi.Ok("Successfully communicated with config-admin-agent"))
			} else {
				commonLogger.Println(commonUi.Ok("Successfully ran config-admin"))
			}
			return revertStepResult{code: common.ErrSuccess, kinds: requested}
		}
		if adminErr != nil {
			commonLogger.Println(commonUi.Fault("Received error:"))
			commonLogger.Println(commonUi.Detail("%s", adminErr))
		}
		if rawCode != common.ErrSuccess {
			commonLogger.Println(commonUi.Fault("Received exit code:"))
			commonLogger.Println(commonUi.Detail("%d", rawCode))
		}
		if agentConnected {
			commonLogger.Println(commonUi.Fail("Failed to communicate with config-admin-agent"))
		} else {
			commonLogger.Println(commonUi.Fail("Failed to run config-admin"))
		}
		return revertStepResult{err: adminErr, code: internal.ErrAdminRevert}
	}
	return step
}

// revertFileStep deletes a file the setup wrote for the game (a custom hosts file or one
// of the certificate/key files). Deleting a file that is already gone is a
// successful no-op, which is what makes the step retryable forever.
func revertFileStep(kind journal.Kind, filePath string) revertStep {
	step := revertStep{}
	if filePath != "" {
		step.requested = []journal.Kind{kind}
	}
	step.run = func() revertStepResult {
		commonLogger.Println(commonUi.Step("Removing file %s...", filePath))
		removeErr := removeFileFn(filePath)
		if removeErr != nil && !os.IsNotExist(removeErr) {
			commonLogger.Println(commonUi.Fail("Failed to remove file %s", filePath))
			commonLogger.Println(commonUi.Fault("Error message: %s", removeErr))
			return revertStepResult{err: removeErr, code: internal.ErrFileRemove}
		}
		if removeErr != nil {
			commonLogger.Println(commonUi.Warn("File %s was already gone", filePath))
		}
		commonLogger.Println(commonUi.Ok("Successfully removed file %s", filePath))
		return revertStepResult{code: common.ErrSuccess, kinds: []journal.Kind{kind}}
	}
	return step
}

// revertSteps is the ordered list of steps of a revert run, the same order the
// revert has always had: a step assumes the previous ones undid their change or
// left the machine as they found it. requested is the flags -> kinds table of the
// run: a step whose kinds were not asked for is skipped by the loop.
func revertSteps(requested []journal.Kind, agentPresent *bool) []revertStep {
	return []revertStep{
		revertUserCertStep(asked(requested, journal.KindUserCert)),
		revertMetadataStep(asked(requested, journal.KindMetadata)),
		revertProfilesStep(asked(requested, journal.KindProfiles)),
		revertGameCACertStep(asked(requested, journal.KindGameCACert)),
		revertAdminStep(asked(requested, journal.KindHosts), asked(requested, journal.KindLocalCert), agentPresent),
		revertFileStep(journal.KindHostFile, revertValues.HostFilePath),
		revertFileStep(journal.KindCertFile, revertValues.CertFilePath),
		revertFileStep(journal.KindApiCertFile, revertValues.ApiCertFilePath),
		revertFileStep(journal.KindSigKeyFile, revertValues.SigKeyFilePath),
	}
}

// runRevertStep runs one step and settles its journal entries. It returns the exit
// code of the step: common.ErrSuccess means the change was undone and the run may
// continue with the next one.
func runRevertStep(j *journal.Journal, journalOpenErr error, step *revertStep) (err error, exitCode int) {
	result := step.run()
	if result.code != common.ErrSuccess {
		// Nothing is removed: the entries of the step describe what the machine
		// still holds, so the next revert retries it idempotently.
		return result.err, result.code
	}
	if len(result.kinds) == 0 {
		return nil, common.ErrSuccess
	}
	if journalOpenErr != nil {
		commonLogger.Println(commonUi.Warn("Keeping the %v entries: the configuration journal could not be opened (%s)", result.kinds, journalOpenErr))
		return nil, common.ErrSuccess
	}
	if removeErr := journalRemoveFn(j, revertValues.GameId, result.kinds...); removeErr != nil {
		// A journal that cannot forget an undone change must not turn the step
		// into a failure: the entry stays and the next revert retries an
		// idempotent no-op.
		commonLogger.Println(commonUi.Warn("Failed to remove the %v entries from the configuration journal: %s", result.kinds, removeErr))
	}
	return nil, common.ErrSuccess
}

func runRevert(args []string) (err error, exitCode int) {
	// Reset state so a previous invocation in the same process cannot leak into
	// this one. The journal is the only durable state of a revert, so there is
	// nothing else to reset.
	revertValues = nil
	path = nil

	// config-admin-agent is an elevated daemon that must never outlive this
	// command. Whether there is one to stop is decided here, once, and the
	// shutdown runs from a defer: it used to be the last statement of the happy
	// path, so every early return below (invalid game or data path, user cert /
	// metadata / profile / game cert failures, ErrAdminRevert, signals) left an
	// elevated process running that only the user could kill.
	//
	// The gate is deliberately ConfigAdminAgentRunning and not
	// RevertRequiresAdminElevationValues: whether the revert needs elevation
	// says nothing about whether an agent is alive, so keying the shutdown off
	// it skipped the stop entirely for custom hosts/cert files.
	agentPresent := configAdminAgentRunningFn()
	defer func() {
		if !agentPresent {
			return
		}
		if !stopAgentIfNeededFn() && exitCode == common.ErrSuccess {
			exitCode = internal.ErrRevertStopAgent
		}
	}()

	var flags *pflag.FlagSet
	revertValues, flags = launcherCommonCmd.RevertFlagSet()
	if err = flags.Parse(args); err != nil {
		exitCode = common.ErrSyntax
		return
	}
	if revertValues.GameId == "" {
		return errors.New("required flag 'game' not set"), common.ErrSyntax
	}

	// A termination signal only stops the run at a step boundary: the entries of
	// the steps that did not run are still in the journal, so there is nothing to
	// compensate and no goroutine writes the exit code of the run.
	watcher, stopWatching := watchSignals()
	defer stopWatching()

	if revertValues.LogRoot != "" {
		if initErr := initializeFn(revertValues.LogRoot); initErr != nil {
			commonLogger.Println(commonUi.Fail("Failed to initialize file logging: %s", initErr))
		}
	}
	if revertValues.RemoveAll {
		// --all only asks for every step: it no longer forces the run to report
		// success, so a step that fails is reported honestly.
		revertValues.IPs = true
		revertValues.Certs = true
		if runtime.GOOS != "linux" {
			revertValues.RemoveUserCert = true
		}
		revertValues.Metadata = true
		revertValues.Profiles = true
		revertValues.RestoreCAStoreCert = true
	}
	if revertValues.GameId == game.AoE1 || revertValues.GameId == game.DoW {
		revertValues.Metadata = false
		revertValues.RestoreCAStoreCert = false
	} else if revertValues.GameId == game.AoE4 {
		revertValues.RestoreCAStoreCert = false
	}
	commonLogger.Println(commonUi.Step("Reverting configuration for %s...", revertValues.GameId))

	// The journal a revert needs is the one the setup wrote through this same
	// seam. A journal that cannot be opened does not stop the undo (the machine
	// still holds the changes): the entries are simply kept.
	journalFile, journalOpenErr := journalOpenFn()
	if journalOpenErr != nil {
		commonLogger.Println(commonUi.Fail("Failed to open the configuration journal: %s", journalOpenErr))
	}

	steps := revertSteps(revertFlagsToKinds(revertValues), &agentPresent)
	for i := range steps {
		step := &steps[i]
		if len(step.requested) == 0 {
			continue
		}
		if watcher.triggered() {
			commonLogger.Println(commonUi.Fail("Termination signal received: not running %s", step.requested[0]))
			// A failure that already happened is the honest report of the run: the
			// signal only explains why the remaining steps did not run, so it must
			// not mask the code of the first failed step.
			if exitCode == common.ErrSuccess {
				return nil, common.ErrSignal
			}
			return
		}
		stepErr, stepCode := runRevertStep(journalFile, journalOpenErr, step)
		if stepCode == common.ErrSuccess {
			continue
		}
		// Every requested step runs, so a failure only settles the exit code:
		// the first failure is the one reported, like a run that stops there
		// would report it.
		if exitCode == common.ErrSuccess {
			exitCode = stepCode
			err = stepErr
		}
	}
	if watcher.triggered() {
		commonLogger.Println(commonUi.Fail("Termination signal received: cancelling the run"))
		// Same precedence as the boundary inside the loop: a signal that arrives
		// after a failed step only narrates, it does not replace that step's code.
		if exitCode == common.ErrSuccess {
			return nil, common.ErrSignal
		}
	}
	return
}
