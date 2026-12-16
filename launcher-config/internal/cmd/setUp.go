package cmd

import (
	"crypto/x509"
	"errors"
	"net"
	"os"
	"slices"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/common/hosts"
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

var setupValues *launcherCommonCmd.SetupValues

// setupStepResult is what one step of runSetUp produced.
type setupStepResult struct {
	// err is the underlying error to report (nil when the step only reports an
	// exit code).
	err error
	// code is the exit code of the run: common.ErrSuccess means the step was
	// applied.
	code int
	// conserve lists the kinds whose pending journal entry must stay recorded
	// after a failure because the machine may be half changed. An empty list
	// means the step guarantees its own atomicity, so the pending entry of the
	// run is dropped again.
	conserve []journal.Kind
}

// setupStep is one unit of work of runSetUp. The run records it in the journal
// as pending BEFORE executing it and promotes it to applied afterwards, so an
// interrupted run always leaves a record the revert can undo.
type setupStep struct {
	// entries are the journal entries the step applies, in the order they are
	// recorded, with their kind and their params (the run fills in the game and
	// the pending state). An empty list means this run does not ask for the
	// step.
	entries []journal.Entry
	// code is the exit code of the run when the step cannot run at all because
	// its journal entries cannot be recorded: nothing is applied without a
	// record.
	code int
	// run executes the step.
	run func() setupStepResult
}

// adminResultToKinds maps the raw exit code of the admin step to the journal
// entries that may have been applied.
//
// It is a pure function so the table can be tested on its own: the admin step is
// an elevated subprocess whose only report is its exit code, and guessing wrong
// either loses an undo (a change nobody ever undoes) or undoes something that
// was never applied (an idempotent no-op, which is the safe direction).
func adminResultToKinds(adminCode int, hostsRequested bool, localCertRequested bool) []journal.Kind {
	switch adminCode {
	case common.ErrSuccess:
		return requestedAdminKinds(hostsRequested, localCertRequested)
	case adminErrLocalCertAdd, adminErrLocalCertAddParse:
		// The local certificate failed, so the hosts were never attempted.
		return nil
	case adminErrIpMapAdd:
		// The hosts failed but the certificate they were paired with stayed
		// applied.
		if localCertRequested {
			return []journal.Kind{journal.KindLocalCert}
		}
		return nil
	default:
		// A signal, a crash or an agent that never reported: record everything
		// that was asked for, which is the conservative direction.
		return requestedAdminKinds(hostsRequested, localCertRequested)
	}
}

// requestedAdminKinds is the set of entries an admin step applies when it
// succeeds (or when its outcome is unknown).
func requestedAdminKinds(hostsRequested bool, localCertRequested bool) []journal.Kind {
	var kinds []journal.Kind
	if hostsRequested {
		kinds = append(kinds, journal.KindHosts)
	}
	if localCertRequested {
		kinds = append(kinds, journal.KindLocalCert)
	}
	return kinds
}

// userCertStep adds the certificate to the user's trusted root store. The store
// is a single primitive (the whole set or nothing), so a failure leaves it as it
// was and the pending entry can be dropped.
func userCertStep() setupStep {
	step := setupStep{code: internal.ErrUserCertAdd}
	if setupValues.AddUserCertData != nil {
		step.entries = []journal.Entry{{Kind: journal.KindUserCert}}
	}
	step.run = func() setupStepResult {
		commonLogger.Println(commonUi.Step("Adding user certificate, authorize it if needed..."))
		crt := bytesToCertFn(setupValues.AddUserCertData)
		if crt == nil {
			commonLogger.Println(commonUi.Fail("Failed to parse certificate"))
			return setupStepResult{code: internal.ErrUserCertAddParse}
		}
		if addErr := addUserCertsFn([]*x509.Certificate{crt}); addErr != nil {
			commonLogger.Println(commonUi.Fail("Failed to add user certificate"))
			commonLogger.Println(commonUi.Fault("Error message: %s", addErr.Error()))
			return setupStepResult{err: addErr, code: internal.ErrUserCertAdd}
		}
		commonLogger.Println(commonUi.Ok("Successfully added user certificate"))
		return setupStepResult{code: common.ErrSuccess}
	}
	return step
}

// metadataStep backs up the game's metadata.
//
// The backup is NOT atomic: it is fail-fast, so a failure may leave the folder
// already moved to .bak and the active one missing or half created. That is why
// a ResultFailed keeps its pending journal entry (conserve) instead of dropping
// it: the record is the only thing that makes the revert ask for the data again.
// ResultNothingToDo is not a failure -- there was nothing to isolate, which is
// the steady state of a repeated setup -- so the step applies and the entry is
// promoted to applied like any other.
func metadataStep() setupStep {
	step := setupStep{code: internal.ErrMetadataBackup}
	if setupValues.Metadata {
		step.entries = []journal.Entry{{
			Kind:   journal.KindMetadata,
			Params: map[string]string{journal.ParamDataPath: setupValues.DataPath},
		}}
	}
	step.run = func() setupStepResult {
		commonLogger.Println(commonUi.Step("Backing up metadata"))
		switch metadataBackupFn(path) {
		case userData.ResultFailed:
			commonLogger.Println(commonUi.Fail("Failed to back up metadata"))
			return setupStepResult{
				code:     internal.ErrMetadataBackup,
				conserve: []journal.Kind{journal.KindMetadata},
			}
		case userData.ResultNothingToDo:
			commonLogger.Println(commonUi.Ok("Nothing to back up in the metadata folder"))
			return setupStepResult{code: common.ErrSuccess}
		default:
			commonLogger.Println(commonUi.Ok("Successfully backed up metadata"))
			return setupStepResult{code: common.ErrSuccess}
		}
	}
	return step
}

// profilesStep backs up the profiles. It has the same non-atomicity as the
// metadata step (fail fast: the profiles already moved stay moved), so a
// ResultFailed conserves its pending entry for the revert, and a
// ResultNothingToDo -- no profile holds data yet -- applies the step.
func profilesStep() setupStep {
	step := setupStep{code: internal.ErrProfilesBackup}
	if setupValues.Profiles {
		step.entries = []journal.Entry{{
			Kind:   journal.KindProfiles,
			Params: map[string]string{journal.ParamDataPath: setupValues.DataPath},
		}}
	}
	step.run = func() setupStepResult {
		commonLogger.Println(commonUi.Step("Backing up profiles"))
		switch backupProfilesFn(path) {
		case userData.ResultFailed:
			commonLogger.Println(commonUi.Fail("Failed to back up profiles"))
			return setupStepResult{
				code:     internal.ErrProfilesBackup,
				conserve: []journal.Kind{journal.KindProfiles},
			}
		case userData.ResultNothingToDo:
			commonLogger.Println(commonUi.Ok("Nothing to back up in the profiles folder"))
			return setupStepResult{code: common.ErrSuccess}
		default:
			commonLogger.Println(commonUi.Ok("Successfully backed up profiles"))
			return setupStepResult{code: common.ErrSuccess}
		}
	}
	return step
}

// restoreGameStore restores the backup gameCACertStep took before touching the
// game's certificate store. That restore IS the atomicity of the step: while it
// succeeds nothing was applied and the pending entry can be dropped; when it
// fails the store may be half changed, so the entry is conserved for the revert.
func restoreGameStore(gameCert caCertifier) []journal.Kind {
	restoreErr, _ := gameCert.Restore()
	if restoreErr == nil {
		commonLogger.Println(commonUi.Ok("Successfully restored game's certificate store."))
		return nil
	}
	commonLogger.Println(commonUi.Fail("Failed to restore game's certificate store."))
	commonLogger.Println(commonUi.Fault("Error message: %s", restoreErr.Error()))
	return []journal.Kind{journal.KindGameCACert}
}

// gameCACertStep adds the certificate to the game's certificate store after
// backing it up, and restores that backup itself if the append fails.
func gameCACertStep() setupStep {
	step := setupStep{code: internal.ErrGameCertAdd}
	if setupValues.AddCACertData != nil {
		step.entries = []journal.Entry{{
			Kind:   journal.KindGameCACert,
			Params: map[string]string{journal.ParamGamePath: setupValues.GamePath},
		}}
	}
	step.run = func() setupStepResult {
		commonLogger.Println(commonUi.Step("Adding certificate to game's store..."))
		if setupValues.GamePath == "" {
			commonLogger.Println(commonUi.Fail("Game path is required to add certificate to game's store"))
			return setupStepResult{code: internal.ErrGamePathMissing}
		}
		crt := bytesToCertFn(setupValues.AddCACertData)
		if crt == nil {
			commonLogger.Println(commonUi.Fail("Failed to parse certificate"))
			return setupStepResult{code: internal.ErrGameCertAddParse}
		}
		gameCert := newCACertFn(setupValues.GameId, setupValues.GamePath)
		if backupErr := gameCert.Backup(); backupErr != nil {
			commonLogger.Println(commonUi.Fail("Failed to add certificate to game's store."))
			commonLogger.Println(commonUi.Fault("Error message: %s", backupErr.Error()))
			return setupStepResult{err: backupErr, code: internal.ErrGameCertBackup}
		}
		commonLogger.Println(commonUi.Ok("Successfully backed up game's store."))
		if appendErr := gameCert.Append([]*x509.Certificate{crt}); appendErr != nil {
			commonLogger.Println(commonUi.Fail("Failed to add certificate to game's store."))
			commonLogger.Println(commonUi.Fault("Error message: %s", appendErr.Error()))
			return setupStepResult{
				err:      appendErr,
				code:     internal.ErrGameCertAdd,
				conserve: restoreGameStore(gameCert),
			}
		}
		commonLogger.Println(commonUi.Ok("Successfully added certificate to game's store."))
		return setupStepResult{code: common.ErrSuccess}
	}
	return step
}

// hostsCustomStep maps the game's domains into the custom hosts file the run was
// given. The file is rewritten in place, so a failed write may leave it half
// applied: its pending entry is conserved for the revert.
//
// The step records the custom hosts file and NOTHING else: the mapping lives
// inside that file, so the file is the whole change. A hosts entry describes a
// change of the SYSTEM hosts file, which a run with --hostFilePath never asks for
// (the elevated admin step is not even asked to map anything in that case), and
// recording it left the revert with a record it could never undo: nothing removes
// a system hosts mapping that was never written, so the launcher announced a
// revert on every start.
func hostsCustomStep() setupStep {
	step := setupStep{code: internal.ErrHostsAdd}
	if setupValues.HostFilePath != "" && len(setupValues.MapIp) > 0 {
		step.entries = []journal.Entry{
			{Kind: journal.KindHostFile, Params: map[string]string{journal.ParamPath: setupValues.HostFilePath}},
		}
	}
	step.run = func() setupStepResult {
		mapHostsFn := addHostsFn
		if setupValues.Api {
			mapHostsFn = addApiHostsFn
		} else if setupValues.RootOnly {
			// The server's half of a split mapping: writing the whole set
			// here would put the API domains back at the root server's
			// address and undo the pass that ran before this one.
			mapHostsFn = addRootHostsFn
		}
		ok, addHostsErr := mapHostsFn(setupValues.MapIp, setupValues.GameId, setupValues.HostFilePath, hosts.WindowsLineEnding, setupValues.MacOsExclusiveMappings, nil)
		if ok {
			commonLogger.Println(commonUi.Ok("Successfully added host mappings"))
			return setupStepResult{code: common.ErrSuccess}
		}
		commonLogger.Println(commonUi.Fail("Failed to add host mappings with IP %s to custom hosts file %s", setupValues.MapIp.String(), setupValues.HostFilePath))
		if addHostsErr != nil {
			commonLogger.Println(commonUi.Fault("Error message: %s", addHostsErr))
		} else {
			commonLogger.Println(commonUi.Fault("Error message: unknown (AddHosts returned ok=false with nil error)"))
		}
		// common/hosts opens the custom file with O_RDWR|O_CREATE and truncates
		// the real hosts while swapping, so a failure can leave the mapping half
		// applied AND the file created or half written. The one record stays: the
		// revert deletes a file that does not exist as an idempotent no-op, so
		// conserving a record too many is safe while a lost one is not.
		commonLogger.Println(commonUi.Warn("Keeping the custom hosts file record: the mapping may be half applied"))
		return setupStepResult{
			err:      addHostsErr,
			code:     internal.ErrHostsAdd,
			conserve: []journal.Kind{journal.KindHostFile},
		}
	}
	return step
}

// discardHalfWrittenFile removes the file a failed file step left behind and
// returns the kinds whose pending entry must then be conserved for this run.
//
// A half written file that cannot be deleted survives the step, so the step is
// no longer internally atomic and its record has to stay: the revert removes the
// leftover, and deleting a file that no longer exists is an idempotent no-op, so
// conserving the record is safe while dropping it would leave a file on disk
// that nothing ever cleans.
func discardHalfWrittenFile(filePath string, kind journal.Kind) []journal.Kind {
	removeErr := removeFileFn(filePath)
	if removeErr == nil {
		return nil
	}
	commonLogger.Println(commonUi.Warn("Keeping the pending %s entry: the half written file %q could not be removed (%s), so the revert has to delete it", kind, filePath, removeErr))
	return []journal.Kind{kind}
}

// certFileStep writes the local certificate to the file the configuration asks
// for. It deletes its own half written file before reporting a failure, so a
// failed step has nothing left to undo.
func certFileStep(kind journal.Kind, filePath string) setupStep {
	step := setupStep{code: internal.ErrUserCertAdd}
	if filePath != "" {
		step.entries = []journal.Entry{{Kind: kind, Params: map[string]string{journal.ParamPath: filePath}}}
	}
	step.run = func() setupStepResult {
		certFile, writeErr := createFileFn(filePath)
		created := writeErr == nil
		if created {
			writeErr = writeAsPemFn(setupValues.AddLocalCertData, certFile)
			_ = certFile.Close()
		}
		if writeErr != nil {
			commonLogger.Println(commonUi.Fail("Error saving certificate file: %s", writeErr))
			var conserve []journal.Kind
			if created {
				// A file that failed to be written is not a configuration the
				// game (or the revert) can use: the step removes it before
				// reporting, so a failing step leaves nothing behind.
				conserve = discardHalfWrittenFile(filePath, kind)
			}
			return setupStepResult{err: writeErr, code: internal.ErrUserCertAdd, conserve: conserve}
		}
		return setupStepResult{code: common.ErrSuccess}
	}
	return step
}

// sigKeyFileStep writes the server's public signing key. Like the certificate
// files it removes its own half written file before reporting a failure.
func sigKeyFileStep() setupStep {
	filePath := setupValues.SigKeyFilePath
	step := setupStep{code: internal.ErrSigKeyFileAdd}
	if filePath != "" {
		step.entries = []journal.Entry{{
			Kind:   journal.KindSigKeyFile,
			Params: map[string]string{journal.ParamPath: filePath},
		}}
	}
	step.run = func() setupStepResult {
		sigKeyFile, writeErr := createFileFn(filePath)
		created := writeErr == nil
		if created {
			_, writeErr = sigKeyFile.Write(setupValues.AddSigKeyData)
			_ = sigKeyFile.Close()
		}
		if writeErr != nil {
			commonLogger.Println(commonUi.Fail("Error saving signing key file: %s", writeErr))
			var conserve []journal.Kind
			if created {
				// The key file is the step's only change, so it deletes it
				// before reporting and keeps its record when it cannot.
				conserve = discardHalfWrittenFile(filePath, journal.KindSigKeyFile)
			}
			return setupStepResult{err: writeErr, code: internal.ErrSigKeyFileAdd, conserve: conserve}
		}
		return setupStepResult{code: common.ErrSuccess}
	}
	return step
}

// adminStep adds the local certificate to the machine's trusted root store and/or
// maps the game's domains in the system hosts file through the elevated
// config-admin (or the config-admin-agent). Its result is only an exit code, so
// what may have been applied comes from adminResultToKinds.
func adminStep(ipToMap net.IP, addLocalCertData []byte) setupStep {
	hostsRequested := len(ipToMap) > 0
	localCertRequested := addLocalCertData != nil
	step := setupStep{code: internal.ErrAdminSetup}
	for _, kind := range requestedAdminKinds(hostsRequested, localCertRequested) {
		step.entries = append(step.entries, journal.Entry{Kind: kind})
	}
	step.run = func() setupStepResult {
		agentStarted := connectAgentFn() == nil
		if agentStarted {
			commonLogger.Println(commonUi.Step("Communicating with config-admin-agent to add local cert and/or host mappings..."))
		} else {
			str := "Running config-admin to add local cert and/or host mappings"
			if !isAdminFn() {
				str += ", authorize it if needed"
			}
			commonLogger.Println(commonUi.Step("%s", str+"..."))
		}
		adminErr, rawCode := runSetUpAdminFn(setupValues.GameId, setupValues.LogRoot, ipToMap, setupValues.MacOsExclusiveMappings, addLocalCertData, setupValues.CanUseInternet, setupValues.SetupBaseValues.Api, setupValues.SetupBaseValues.RootOnly)
		if adminErr == nil && rawCode == common.ErrSuccess {
			if agentStarted {
				commonLogger.Println(commonUi.Ok("Successfully communicated with config-admin-agent"))
			} else {
				commonLogger.Println(commonUi.Ok("Successfully ran config-admin"))
			}
			return setupStepResult{code: common.ErrSuccess}
		}
		commonLogger.Println(commonUi.Fail("Failed admin setup with IP %s (via agent=%v)", ipToMap.String(), agentStarted))
		if adminErr != nil {
			commonLogger.Println(commonUi.Fault("Received error:"))
			commonLogger.Println(commonUi.Detail("%s", adminErr))
		} else {
			commonLogger.Println(commonUi.Fault("Received error: none (exit code only)"))
		}
		if rawCode != common.ErrSuccess {
			commonLogger.Println(commonUi.Fault("Received exit code:"))
			commonLogger.Println(commonUi.Detail("%d", rawCode))
		}
		if !agentStarted {
			commonLogger.Println(commonUi.Detail("Check the config-admin_setup_hosts log file for the underlying config-admin output."))
		}
		if agentStarted {
			commonLogger.Println(commonUi.Fail("Failed to communicate with config-admin-agent. Communicating with it to shutdown..."))
			if setupValues.AgentEndOnError {
				_ = stopAgentIfNeededFn()
			}
		}
		return setupStepResult{
			err:      adminErr,
			code:     internal.ErrAdminSetup,
			conserve: adminResultToKinds(rawCode, hostsRequested, localCertRequested),
		}
	}
	return step
}

// setUpSteps is the ordered list of steps of a setup run. The order is the one
// the setup has always had: a step assumes the previous ones applied their
// change or left the machine as they found it.
func setUpSteps(ipToMap net.IP, addLocalCertData []byte) []setupStep {
	return []setupStep{
		userCertStep(),
		metadataStep(),
		profilesStep(),
		gameCACertStep(),
		hostsCustomStep(),
		certFileStep(journal.KindCertFile, setupValues.CertFilePath),
		certFileStep(journal.KindApiCertFile, setupValues.ApiCertFilePath),
		sigKeyFileStep(),
		adminStep(ipToMap, addLocalCertData),
	}
}

// undoableEntries is what the journal already recorded for gameId, read as the
// snapshot of "what existed before the step in progress".
func undoableEntries(j *journal.Journal, journalOpenErr error, gameId string) ([]journal.Entry, error) {
	if journalOpenErr != nil {
		return nil, journalOpenErr
	}
	return j.Undoable(gameId)
}

// keepBackupRecordHint explains, for a backup step whose pending entry is
// conserved, what the .bak that stopped it is.
//
// The two cases need different advice and the journal is the only thing that
// tells them apart:
//   - the journal already records this kind for the game, so the data in the
//     .bak is the backup of a session that is still pending: running the revert
//     restores it and the setup is re-executable afterwards;
//   - it records nothing, so the .bak is an orphan (a backup left by an
//     installation or a session this journal never knew about): it has to be
//     checked and removed by hand, or restored by a revert, before a new backup
//     can be taken.
//
// The message is only a diagnosis: the entry stays conserved either way, which
// is the conservative direction (undoing a pending entry is an idempotent
// no-op, a lost entry is a change nobody ever undoes).
func keepBackupRecordHint(previous []journal.Entry, previousErr error, entry journal.Entry) {
	switch entry.Kind {
	case journal.KindMetadata, journal.KindProfiles:
	default:
		return
	}
	if previousErr != nil {
		commonLogger.Println(commonUi.Warn("Keeping the pending %s entry: the configuration journal could not be read, so it is not known whether the backup that stopped the step belongs to a pending session. Run the revert to restore it.", entry.Kind))
		return
	}
	if slices.ContainsFunc(previous, func(old journal.Entry) bool { return old.Kind == entry.Kind }) {
		commonLogger.Println(commonUi.Detail("The journal already records a %s backup for this game: the existing .bak belongs to that pending session. Run the revert to restore it; the setup can be run again once it is restored.", entry.Kind))
		return
	}
	commonLogger.Println(commonUi.Detail("The journal records no previous %s backup: an existing .bak is an orphan. Check it and delete the .bak by hand, or run the revert to restore it, before running the setup again.", entry.Kind))
}

// dropPendingEntry removes the pending entry a failed step left behind, but only
// when that is provably safe.
//
// journal.Remove deletes every entry of a kind for a game, any state and any
// params, while Append never downgrades an applied entry (it only promotes
// pending to applied). So when a previous run already recorded this kind, or
// this very entry, the failed step's record is not the only one of its kind and
// removing it by kind would erase the record of a change that is still applied.
// The safe direction is to keep a pending entry: an undo of a pending entry is
// an idempotent no-op, while a lost entry is a change nobody ever undoes.
func dropPendingEntry(j *journal.Journal, previous []journal.Entry, previousErr error, entry journal.Entry) {
	if previousErr != nil {
		commonLogger.Println(commonUi.Warn("Keeping the pending %s entry: the configuration journal could not be read to prove the entry is new (%s)", entry.Kind, previousErr))
		return
	}
	key := entry.Key()
	for _, old := range previous {
		if old.Kind != entry.Kind {
			continue
		}
		if old.Key() == key {
			commonLogger.Println(commonUi.Warn("Keeping the pending %s entry: it was already recorded before this run", entry.Kind))
		} else {
			commonLogger.Println(commonUi.Warn("Keeping the pending %s entry: another %s entry of this game is already recorded and removing by kind would drop it", entry.Kind, entry.Kind))
		}
		return
	}
	// The step guarantees the machine is as it was and this is the only record of
	// its kind, so it goes. A failure here is tolerable (the undo of a no-op is
	// safe).
	if removeErr := journalRemoveFn(j, setupValues.GameId, entry.Kind); removeErr != nil {
		commonLogger.Println(commonUi.Warn("Failed to drop the pending %s entry from the configuration journal: %s", entry.Kind, removeErr))
	}
}

// runSetupStep records the step as pending, runs it and settles its journal
// entries. It returns the exit code the run must stop with: common.ErrSuccess
// means the step applied and the run may continue.
func runSetupStep(j *journal.Journal, journalOpenErr error, step *setupStep) (err error, exitCode int) {
	// Snapshot taken BEFORE the step records itself: what the journal already
	// held for this game, which decides whether a failing step may drop its own
	// pending entry (see dropPendingEntry).
	previous, previousErr := undoableEntries(j, journalOpenErr, setupValues.GameId)
	pending := make([]journal.Entry, 0, len(step.entries))
	for _, entry := range step.entries {
		entry.GameId = setupValues.GameId
		entry.State = journal.StatePending
		appendErr := journalOpenErr
		if appendErr == nil {
			appendErr = journalAppendFn(j, entry)
		}
		if appendErr != nil {
			// Nothing is applied without a record: the step does not run and the
			// run ends with the step's own code.
			commonLogger.Println(commonUi.Fail("Failed to record %s in the configuration journal: %s", entry.Kind, appendErr))
			commonLogger.Println(commonUi.Detail("Not applying %s without a record of it.", entry.Kind))
			return nil, step.code
		}
		pending = append(pending, entry)
	}

	result := step.run()
	if result.code == common.ErrSuccess {
		for _, entry := range pending {
			if markErr := journalMarkAppliedFn(j, entry.Key()); markErr != nil {
				// The entry stays pending, which the revert treats as applied:
				// the run goes on.
				commonLogger.Println(commonUi.Warn("Failed to mark %s as applied in the configuration journal: %s", entry.Kind, markErr))
			}
		}
		return nil, common.ErrSuccess
	}
	for _, entry := range pending {
		if slices.Contains(result.conserve, entry.Kind) {
			keepBackupRecordHint(previous, previousErr, entry)
			continue
		}
		dropPendingEntry(j, previous, previousErr, entry)
	}
	return result.err, result.code
}

func runSetUp(args []string) (err error, exitCode int) {
	// Reset state so a previous (failed or partial) invocation in the same
	// process cannot leak into this run. The journal is the only durable state
	// of a setup, so there is nothing else to reset.
	setupValues = nil
	path = nil

	var flags *pflag.FlagSet
	setupValues, flags = launcherCommonCmd.SetUpFlagSet()
	if err = flags.Parse(args); err != nil {
		exitCode = common.ErrSyntax
		return
	}
	if err = launcherCommonCmd.ValidateSetupHostSet(setupValues.SetupBaseValues); err != nil {
		return
	}

	if setupValues.GameId == "" {
		return errors.New("required flag 'game' not set"), common.ErrSyntax
	}
	common.SetUseInternet(setupValues.CanUseInternet)

	// A termination signal only stops the run at a step boundary: the steps
	// already applied are journaled and the pending entry of the step in
	// progress is enough for the revert, so nothing is compensated.
	watcher, stopWatching := watchSignals()
	defer stopWatching()

	if setupValues.LogRoot != "" {
		if initErr := initializeFn(setupValues.LogRoot); initErr != nil {
			commonLogger.Println(commonUi.Fail("Failed to initialize file logging: %s", initErr))
		}
	}
	if setupValues.GameId == game.AoE1 || setupValues.GameId == game.DoW {
		setupValues.Metadata = false
		setupValues.AddCACertData = nil
	} else if setupValues.GameId == game.AoE4 {
		setupValues.AddCACertData = nil
	}
	if setupValues.Metadata || setupValues.Profiles {
		if !supportedGamesContainsFn(setupValues.GameId) {
			commonLogger.Println(commonUi.Fail("Invalid game type"))
			exitCode = launcherCommon.ErrInvalidGame
			return
		}
		var fileInfo os.FileInfo
		if fileInfo, err = statFn(setupValues.DataPath); err != nil || !fileInfo.IsDir() {
			commonLogger.Println(commonUi.Fail("Invalid data path"))
			exitCode = internal.ErrInvalidDataPath
			return
		}
		// The same guard the revert applies, and for the same reason: a data path
		// that IS the folder the process runs from (the binaries chdir to the
		// directory of their own executables) would create "Games\<game>" next to
		// them. Nothing runs: the steps are what writes, so the guard has to be
		// here, before the first one.
		if rejectDataPathAtTheBinaries(setupValues.DataPath) {
			exitCode = internal.ErrInvalidDataPath
			return
		}
		path = commonUserData.NewPath(setupValues.DataPath, setupValues.GameId)
		if path == nil {
			// There is a data path and it is a directory, but it is not anchored:
			// commonUserData.NewPath refuses to resolve one against the working
			// directory, which the binaries set to the directory of their own
			// executables, so the isolated user data has no folder here. The
			// steps that need it fail on their own with the nil path (see
			// userData.Metadata and userData.BackupProfiles); this says why.
			commonLogger.Println(commonUi.Warn("The data path %s is not absolute: the isolated user data cannot be located under it", setupValues.DataPath))
		}
	}

	var addLocalCertData []byte = nil
	if setupValues.CertFilePath != "" || setupValues.ApiCertFilePath != "" {
		if len(setupValues.AddLocalCertData) == 0 {
			commonLogger.Println(commonUi.Fail("Certificate file path is set but no local certificate data is provided"))
			exitCode = internal.ErrMissingLocalCertData
			return
		}
	} else {
		addLocalCertData = setupValues.AddLocalCertData
	}
	if setupValues.SigKeyFilePath != "" {
		if len(setupValues.AddSigKeyData) == 0 {
			commonLogger.Println(commonUi.Fail("Signing key file path is set but no signing key data is provided"))
			exitCode = internal.ErrMissingSigKeyData
			return
		}
	}
	commonLogger.Println(commonUi.Step("Setting up configuration for %s...", setupValues.GameId))

	var ipToMap net.IP
	if setupValues.HostFilePath == "" && len(setupValues.MapIp) > 0 {
		ipToMap = setupValues.MapIp
	}

	journalFile, journalOpenErr := journalOpenFn()
	if journalOpenErr != nil {
		commonLogger.Println(commonUi.Fail("Failed to open the configuration journal: %s", journalOpenErr))
	}

	steps := setUpSteps(ipToMap, addLocalCertData)
	for i := range steps {
		step := &steps[i]
		if len(step.entries) == 0 {
			continue
		}
		if watcher.triggered() {
			commonLogger.Println(commonUi.Fail("Termination signal received: not running %s", step.entries[0].Kind))
			return nil, common.ErrSignal
		}
		if err, exitCode = runSetupStep(journalFile, journalOpenErr, step); exitCode != common.ErrSuccess {
			return
		}
	}
	if watcher.triggered() {
		commonLogger.Println(commonUi.Fail("Termination signal received: cancelling the run"))
		return nil, common.ErrSignal
	}
	return
}
