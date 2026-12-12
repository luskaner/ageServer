package launcher_common

import (
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/luskaner/ageServer/common"
	commonCmd "github.com/luskaner/ageServer/common/cmd"
	"github.com/luskaner/ageServer/common/executables"
	"github.com/luskaner/ageServer/common/executor"
	"github.com/luskaner/ageServer/common/executor/exec"
	"github.com/luskaner/ageServer/common/game"
	commonLogger "github.com/luskaner/ageServer/common/logger"
	commonProcess "github.com/luskaner/ageServer/common/process"
	"github.com/luskaner/ageServer/launcher-common/cmd/config"
	"github.com/luskaner/ageServer/launcher-common/journal"
	"github.com/spf13/pflag"
)

// RevertConfigStore is the store a pre-journal setup left the flags to undo in.
//
// It is legacy: the journal is the source of truth of a revert since the setup
// records what it applies there. The store is still read (an upgrade can happen
// in the middle of a session of the previous version) and cleared as soon as its
// flags have been reverted, so it disappears on the first successful revert.
var RevertConfigStore = NewArgsStore(filepath.Join(os.TempDir(), common.Name+"_config_revert.txt"))

// deps groups the process-effect points used by the revert operations so tests
// can inject fakes via newReverter instead of mutating package globals (which
// would break t.Parallel and risk data races).
type deps struct {
	isAdmin      func() bool
	agentRunning func(bin bool) bool
	exec         func(options exec.Options) *exec.Result
	// journalOpen opens the journal that records what the setup applied: it is
	// what a revert undoes, so it is read before anything else.
	journalOpen func() (*journal.Journal, error)
	// journalUndoable and journalRemove are the two journal operations a revert
	// needs, injectable on their own so a test can describe a journal without
	// writing one.
	journalUndoable func(j *journal.Journal, gameId string) ([]journal.Entry, error)
	journalRemove   func(j *journal.Journal, gameId string, kinds ...journal.Kind) error
}

func defaultDeps() deps {
	return deps{
		isAdmin:         executor.IsAdmin,
		agentRunning:    ConfigAdminAgentRunning,
		exec:            func(o exec.Options) *exec.Result { return o.Exec() },
		journalOpen:     journal.Open,
		journalUndoable: (*journal.Journal).Undoable,
		journalRemove:   (*journal.Journal).Remove,
	}
}

// Reverter is the injectable entry point for the revert operations. Tests build
// their own via newReverter; the package-level functions delegate to Default.
type Reverter struct {
	deps deps
}

// newReverter returns a Reverter using the supplied deps. Any nil function is
// filled in with the production default, so callers may pass a zero deps or
// override only the fields they need.
func newReverter(d deps) *Reverter {
	def := defaultDeps()
	if d.isAdmin == nil {
		d.isAdmin = def.isAdmin
	}
	if d.agentRunning == nil {
		d.agentRunning = def.agentRunning
	}
	if d.exec == nil {
		d.exec = def.exec
	}
	if d.journalOpen == nil {
		d.journalOpen = def.journalOpen
	}
	if d.journalUndoable == nil {
		d.journalUndoable = def.journalUndoable
	}
	if d.journalRemove == nil {
		d.journalRemove = def.journalRemove
	}
	return &Reverter{deps: d}
}

// Default is the process-wide Reverter used by the package-level wrappers.
var Default = newReverter(deps{})

type ConfigRevertFlagOptions struct {
	*config.RevertValues
	flags *pflag.FlagSet
}

func NewConfigRevertFlagOptions() *ConfigRevertFlagOptions {
	values, flags := config.RevertFlagSet()
	return &ConfigRevertFlagOptions{
		RevertValues: values,
		flags:        flags,
	}
}

func (c *ConfigRevertFlagOptions) Flags() []string {
	if c.RemoveAll {
		// Save originals and restore after FlagSetToArgs so callers don't see
		// surprise mutation if they reuse the options object. The FlagSet
		// values are read by FlagSetToArgs, which checks each flag's current
		// value vs default; clearing here ensures individual flags aren't
		// emitted alongside --all.
		origIPs, origCerts, origMeta, origProfiles, origUser, origCA := c.IPs, c.Certs, c.Metadata, c.Profiles, c.RemoveUserCert, c.RestoreCAStoreCert
		c.IPs = false
		c.RemoveUserCert = false
		c.Certs = false
		c.Metadata = false
		c.Profiles = false
		c.RestoreCAStoreCert = false
		defer func() {
			c.IPs = origIPs
			c.Certs = origCerts
			c.Metadata = origMeta
			c.Profiles = origProfiles
			c.RemoveUserCert = origUser
			c.RestoreCAStoreCert = origCA
		}()
	}
	return commonCmd.FlagSetToArgs(c.flags, false)
}

func allRevertFlags(gameId string, logRoot string) []string {
	options := NewConfigRevertFlagOptions()
	options.GameId = gameId
	options.LogRoot = logRoot
	options.RemoveAll = true
	return options.Flags()
}

// revertRun is one reversal a ConfigRevert performs.
//
// A revert is not a single command any more: the journal records what each game
// changed, so every game with entries gets its own reversal, and the flags a
// pre-journal setup left in the legacy store are one more. Each one is undone and
// forgotten on its own, so a game that fails keeps its entries and only what was
// really reverted stops being recorded.
type revertRun struct {
	// flags are the flags of the reversal: what the run is asked to undo.
	flags []string
	// legacy marks the reversal of the legacy store, whose success clears it.
	legacy bool
	// gameId is the game the reversal undoes, empty when it undoes no journal
	// entry.
	gameId string
	// kinds are the journal kinds the reversal undoes, hence the entries that
	// are forgotten once it succeeds. Empty when it undoes no journal entry.
	kinds []journal.Kind
}

// revertOptionsFromEntries builds the revert options that undo the entries of one
// game.
//
// It is the inverse table of the setup: every journal kind asks for the flag that
// reverses it and the params of the entry give the value of that flag, which is
// why the setup records the paths it was asked to write. Two entries of the same
// kind with different paths (leftovers of older sessions) end up as one flag, the
// value of the last one: the revert of a file kind only removes one path, and the
// orphan the other one names is a change nobody tracks any more.
//
// The params are the ones launcher-config's internal/cmd/setUp.go writes (the
// only writer of the journal), named from the journal package so both sides share
// one definition:
//
//	metadata, profiles  -> journal.ParamDataPath
//	gameCACert          -> journal.ParamGamePath
//	hostFile, certFile, apiCertFile, sigKeyFile -> journal.ParamPath
//
// The four file kinds share one key on purpose: what they record is "this run
// wrote this file", so the path is the whole fact. A key that does not match
// reads as an empty value, which silently drops the flag that deletes the file
// and leaves its entry claiming the change was undone.
func revertOptionsFromEntries(gameId string, logRoot string, entries []journal.Entry) *ConfigRevertFlagOptions {
	options := NewConfigRevertFlagOptions()
	options.GameId = gameId
	options.LogRoot = logRoot
	for _, entry := range entries {
		switch entry.Kind {
		case journal.KindHosts:
			options.IPs = true
		case journal.KindLocalCert:
			options.Certs = true
		case journal.KindUserCert:
			options.RemoveUserCert = true
		case journal.KindMetadata:
			options.Metadata = true
			options.DataPath = entry.Params[journal.ParamDataPath]
		case journal.KindProfiles:
			options.Profiles = true
			options.DataPath = entry.Params[journal.ParamDataPath]
		case journal.KindGameCACert:
			options.RestoreCAStoreCert = true
			options.GamePath = entry.Params[journal.ParamGamePath]
		case journal.KindHostFile:
			options.HostFilePath = entry.Params[journal.ParamPath]
		case journal.KindCertFile:
			options.CertFilePath = entry.Params[journal.ParamPath]
		case journal.KindApiCertFile:
			options.ApiCertFilePath = entry.Params[journal.ParamPath]
		case journal.KindSigKeyFile:
			options.SigKeyFilePath = entry.Params[journal.ParamPath]
		}
	}
	return options
}

// filePath returns the path the run derived for a file kind, and whether kind is
// one of the file kinds the run deletes. An empty path means the entry named a
// file the options do not ask the revert to remove.
func (c *ConfigRevertFlagOptions) filePath(kind journal.Kind) (filePath string, isFile bool) {
	switch kind {
	case journal.KindHostFile:
		return c.HostFilePath, true
	case journal.KindCertFile:
		return c.CertFilePath, true
	case journal.KindApiCertFile:
		return c.ApiCertFilePath, true
	case journal.KindSigKeyFile:
		return c.SigKeyFilePath, true
	}
	return "", false
}

// entryKinds returns the kinds of entries without duplicates, in the order they
// appear: two entries of the same kind share one kind, which is what the journal
// removal takes (it removes every entry of the kind for the game).
func entryKinds(entries []journal.Entry) []journal.Kind {
	kinds := make([]journal.Kind, 0, len(entries))
	for _, entry := range entries {
		if !slices.Contains(kinds, entry.Kind) {
			kinds = append(kinds, entry.Kind)
		}
	}
	return kinds
}

// undoneKinds returns the kinds a successful run of options really undoes.
//
// A kind stays in the journal when the run was not even asked to undo it, which
// is the conservative direction of a revert: keeping a record only costs a retry,
// losing it leaves the machine changed forever. There are two such cases.
//
// The elevated removal of the host mappings and the local certificate is gated on
// the same condition the revert itself uses: a custom hosts file or a custom
// certificate file makes it keep those records instead of removing them, and it
// reports success for the rest. The one exception is a hosts record of a run that
// was given its own custom hosts file whose mapping is provably not in the system
// hosts file: such a record has nothing to undo, and keeping it would leave the
// journal dirty forever (see UndoableWithoutElevation).
//
// The other one is a file kind whose path could not be derived from the entry: the
// revert deletes files by path, so without one the step is not requested at all and
// the file survives. The entry has to survive with it, because dropping it would
// report as undone a file that is still on disk and that nothing would ever clean.
func undoneKinds(options *ConfigRevertFlagOptions, entries []journal.Entry) []journal.Kind {
	adminGatePasses := RevertRequiresAdminElevationValues(options.RevertValues)
	requested := entryKinds(entries)
	// The admin kinds the gate skipped that provably hold no change at all, which
	// is the only case where a gated record may be dropped instead of kept. The
	// check reads the system hosts file, so it only runs when a hosts record is
	// really there.
	var undoableAnyway []journal.Kind
	if !adminGatePasses && slices.Contains(requested, journal.KindHosts) {
		undoableAnyway, _ = UndoableWithoutElevation(options.RevertValues, []journal.Kind{journal.KindHosts, journal.KindLocalCert})
		// The drop is explained here and not by the decision, and only for a
		// record the journal really holds (which is what requested is): the
		// flags of a run ask for kinds, not for records, and announcing the
		// removal of one nobody wrote is the noise this explanation replaces.
		announceHostsRecordNothingToUndo(options.RevertValues, undoableAnyway, requested)
	}
	var keptAdmin, keptPath []journal.Kind
	kinds := slices.DeleteFunc(requested, func(kind journal.Kind) bool {
		if !adminGatePasses && (kind == journal.KindHosts || kind == journal.KindLocalCert) {
			if slices.Contains(undoableAnyway, kind) {
				return false
			}
			keptAdmin = append(keptAdmin, kind)
			return true
		}
		if filePath, isFile := options.filePath(kind); isFile && filePath == "" {
			keptPath = append(keptPath, kind)
			return true
		}
		return false
	})
	if len(keptAdmin) > 0 {
		commonLogger.Printf("Keeping the %v entries: removing them from the system needs elevation and a custom hosts or certificate file was given\n", keptAdmin)
	}
	if len(keptPath) > 0 {
		commonLogger.Printf("Keeping the %v entries: their %q param is missing, so the revert was not asked to delete the file\n", keptPath, journal.ParamPath)
	}
	return kinds
}

// journalReverts builds one reversal per game with undoable entries, in game
// order: the same journal is reverted game by game so a failure of one game does
// not cost the others their reversal.
func journalReverts(entries []journal.Entry, logRoot string) []revertRun {
	byGame := make(map[string][]journal.Entry, len(entries))
	gameIds := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.GameId == "" {
			continue
		}
		if _, seen := byGame[entry.GameId]; !seen {
			gameIds = append(gameIds, entry.GameId)
		}
		byGame[entry.GameId] = append(byGame[entry.GameId], entry)
	}
	slices.Sort(gameIds)
	runs := make([]revertRun, 0, len(gameIds))
	for _, gameId := range gameIds {
		gameEntries := byGame[gameId]
		options := revertOptionsFromEntries(gameId, logRoot, gameEntries)
		runs = append(runs, revertRun{
			flags:  options.Flags(),
			gameId: gameId,
			kinds:  undoneKinds(options, gameEntries),
		})
	}
	return runs
}

// undoableEntries opens the journal and returns the entries that still need
// undoing of gameId (an empty gameId means every game).
func (r *Reverter) undoableEntries(gameId string) (j *journal.Journal, entries []journal.Entry, err error) {
	if j, err = r.deps.journalOpen(); err != nil {
		return
	}
	entries, err = r.deps.journalUndoable(j, gameId)
	return
}

func (r *Reverter) ConfigRevert(
	gameId string,
	logRoot string,
	headless bool,
	out io.Writer,
	optionsFn func(options *exec.Options),
	runRevertFn func(flags []string, bin bool, out io.Writer, optionsFn func(options *exec.Options)) (result *exec.Result),
) (success bool) {
	if runRevertFn == nil {
		runRevertFn = r.RunRevert
	}
	var games []string
	if gameId == "" {
		games = game.SupportedGames.ToSlice()
	} else {
		games = []string{gameId}
	}
	// The journal is the source of truth: it records, per game, every change a
	// setup applied. A journal that cannot be read says nothing about what is
	// applied, and the safe request when the recorded state is unknown is still
	// everything: the same fallback an illegible store has always had. The
	// journal is left untouched, because unknown is not the same as "nothing
	// applied".
	j, entries, journalErr := r.undoableEntries(gameId)
	if journalErr != nil {
		commonLogger.Printf("Failed to read the configuration journal: %v\n", journalErr)
		return r.revertEveryGame(games, logRoot, headless, out, optionsFn, runRevertFn)
	}
	// The legacy store is read next. A store that cannot be read or parsed says
	// nothing either, and keeps its historical fallback as well: one --all per
	// supported game, without trusting anything the journal says.
	var legacyFlags []string
	err, stored := RevertConfigStore.Load()
	if err == nil && len(stored) > 0 {
		_, flags := config.RevertFlagSet()
		if err = flags.Parse(stored); err != nil {
			commonLogger.Printf("Failed to parse revert flags: %v\n", err)
		} else {
			legacyFlags = commonCmd.FlagSetToArgs(flags, false)
		}
	}
	if err != nil {
		if len(games) == 1 {
			commonLogger.Printf("Failed to get revert flags: %v, will revert for game %s\n", err, games[0])
		} else {
			commonLogger.Printf("Failed to get revert flags: %v, will revert for all games\n", err)
		}
		return r.revertEveryGame(games, logRoot, headless, out, optionsFn, runRevertFn)
	}
	// A non-empty legacy store always gets its own reversal, whatever the journal
	// holds: it can only come from a setup of the previous version (an upgrade in
	// the middle of a session), and the journal knows nothing about what it did.
	var runs []revertRun
	if len(legacyFlags) > 0 {
		runs = append(runs, revertRun{flags: legacyFlags, legacy: true})
	}
	runs = append(runs, journalReverts(entries, logRoot)...)
	if len(runs) == 0 {
		return true
	}
	_, success = r.runReverts(j, runs, headless, out, optionsFn, runRevertFn)
	return success
}

// revertEveryGame is the fallback of a journal or a legacy store that cannot be
// read: ask for every change of every game, once per game, because nothing is
// known about what is applied.
//
// It keeps the historical outcome of that fallback: it succeeds when at least one
// game reverted, and it only clears the store when it does, so the flags of a
// store nobody could read are not thrown away by a revert that failed too.
func (r *Reverter) revertEveryGame(
	games []string,
	logRoot string,
	headless bool,
	out io.Writer,
	optionsFn func(options *exec.Options),
	runRevertFn func(flags []string, bin bool, out io.Writer, optionsFn func(options *exec.Options)) (result *exec.Result),
) (success bool) {
	runs := make([]revertRun, len(games))
	for i, g := range games {
		runs[i] = revertRun{flags: allRevertFlags(g, logRoot)}
	}
	success, _ = r.runReverts(nil, runs, headless, out, optionsFn, runRevertFn)
	if success {
		if err := RevertConfigStore.Delete(); err != nil {
			commonLogger.Println("Failed to clear revert flags: ", err)
		}
	}
	return success
}

// runReverts runs every reversal in order and reports whether one and whether all
// of them reverted.
//
// anySuccess is what the fallback of an illegible state has always answered ("at
// least something was undone"); everySuccess is the criterion of a revert that
// knows what it has to undo: the legacy store, if it existed, and every game with
// entries. A reversal skipped because it needs elevation on a headless run is a
// reversal that did not happen: it keeps its state and the run is not a success.
func (r *Reverter) runReverts(
	j *journal.Journal,
	runs []revertRun,
	headless bool,
	out io.Writer,
	optionsFn func(options *exec.Options),
	runRevertFn func(flags []string, bin bool, out io.Writer, optionsFn func(options *exec.Options)) (result *exec.Result),
) (anySuccess, everySuccess bool) {
	everySuccess = true
	for _, run := range runs {
		requiresRevertAdminElevation := r.RevertRequiresAdminElevation(run.flags, headless)
		if headless && requiresRevertAdminElevation {
			commonLogger.Println("Revert requires admin elevation while headless, this should not happen, skipping...")
			everySuccess = false
			continue
		}
		var revertEnd string
		if requiresRevertAdminElevation {
			revertEnd += ", authorize config-admin if needed"
		}
		commonLogger.Println("Reverting configuration" + revertEnd + `...`)
		if revertResult := runRevertFn(run.flags, headless, out, optionsFn); revertResult.Success() {
			anySuccess = true
			// Each reversal forgets what it undid, as soon as it undid it: a
			// later failure must not cost this one its record, and a crash
			// before the next one must not lose what was already reverted.
			r.forgetUndone(j, run)
		} else {
			if r.deps.agentRunning(headless) {
				commonLogger.Println("\tconfig-admin-agent process is still executing. Kill it using the task manager with admin rights.")
			} else {
				commonLogger.Println("\tFailed to cleanup configuration, try to do it manually.")
			}
			everySuccess = false
		}
	}
	return anySuccess, everySuccess
}

// forgetUndone stops recording a reversal that reverted: it clears the flags of
// the legacy store, or removes the journal entries of the game.
//
// A failure to write only warns. The change is undone either way, and both
// sources are keyed so that the next revert retries an idempotent no-op: turning
// a successful revert into a failure would report work that is already done.
func (r *Reverter) forgetUndone(j *journal.Journal, run revertRun) {
	if run.legacy {
		if err := RevertConfigStore.Delete(); err != nil {
			commonLogger.Println("Failed to clear revert flags: ", err)
		}
	}
	if j == nil || run.gameId == "" || len(run.kinds) == 0 {
		return
	}
	if err := r.deps.journalRemove(j, run.gameId, run.kinds...); err != nil {
		commonLogger.Printf("Failed to remove the %v entries of %s from the configuration journal: %v\n", run.kinds, run.gameId, err)
	}
}

func ConfigAdminAgentRunning(bin bool) bool {
	if _, proc, err := commonProcess.Process(executables.NativeFileName(bin, executables.LauncherConfigAdminAgent)); err == nil && proc != nil {
		return true
	}
	return false
}

func (r *Reverter) RequiresAdminElevation(bin bool) bool {
	return !r.deps.isAdmin() && !r.deps.agentRunning(bin)
}

func (r *Reverter) RevertRequiresAdminElevation(args []string, bin bool) bool {
	if !r.RequiresAdminElevation(bin) {
		return false
	}
	values, flags := config.RevertFlagSet()
	// If there is an error parsing the args assume worst-case scenario, admin is needed.
	if err := flags.Parse(args); err != nil {
		commonLogger.Println("Failed to parse revert flags: ", err, ", assuming admin elevation is needed")
		return true
	}
	return RevertRequiresAdminElevationValues(values)
}

func RevertRequiresAdminElevationValues(values *config.RevertValues) bool {
	return (values.Certs && values.CertFilePath == "") ||
		(values.IPs && values.HostFilePath == "")
}

// consoleWriter is where the output of a revert goes when its caller had no
// writer to give it, and it is the process's stdout because that is where the
// agent's own narration already ends up: the launcher starts it with both streams
// pointing at agent.txt, so a revert failure keeps its reason in the same place as
// the run that caused it.
//
// It wraps os.Stdout instead of being os.Stdout on purpose. os/exec hands an
// *os.File straight to the child as its handle, and the launcher is a windowed
// process on Windows with no console, so there is no valid stdout handle to
// inherit: CreateProcess fails with it. A writer of any other type makes os/exec
// allocate a pipe, so the child always gets a working handle and a run with no
// console only loses the copy on this side.
type consoleWriter struct{}

func (consoleWriter) Write(p []byte) (int, error) {
	// A console that cannot be written to is not a reason to fail the revert that
	// produced the output: the copy sits between the child and a log nobody asked
	// for, so it reports success and lets the exit code speak. The error would
	// otherwise reach Cmd.Wait and turn a successful revert into a failed one.
	if os.Stdout != nil {
		_, _ = os.Stdout.Write(p)
	}
	return len(p), nil
}

// revertWriter is the destination of a revert's output: the caller's writer when
// there is one, and the console when there is not.
//
// "Not" used to mean the whole thing was thrown away: both streams stayed unset
// and an os/exec.Cmd with a nil stream sends the child's output to the null
// device, so the agent's log had the revert's command line and none of its
// reasons. The agent is the caller that reaches this: it gets no writer when it
// was started without a log root, which is the default configuration (no user data
// isolation, hence no base data path), and that is exactly the run whose log
// matters most.
func revertWriter(out io.Writer) io.Writer {
	if out != nil {
		return out
	}
	return consoleWriter{}
}

func (r *Reverter) RunRevert(flags []string, bin bool, out io.Writer, optionsFn func(options *exec.Options)) (result *exec.Result) {
	args := []string{ConfigRevertCmd}
	args = append(args, flags...)
	options := exec.Options{File: executables.NativeFileName(bin, executables.LauncherConfig), Wait: true, Args: args, ExitCode: true}
	if optionsFn != nil {
		optionsFn(&options)
	}
	out = revertWriter(out)
	options.Stdout = out
	options.Stderr = out
	result = r.deps.exec(options)
	return
}

// Package-level wrappers for backward compatibility. They delegate to Default.

func ConfigRevert(gameId string, logRoot string, headless bool, out io.Writer, optionsFn func(options *exec.Options), runRevertFn func(flags []string, bin bool, out io.Writer, optionsFn func(options *exec.Options)) (result *exec.Result)) bool {
	return Default.ConfigRevert(gameId, logRoot, headless, out, optionsFn, runRevertFn)
}

func RunRevert(flags []string, bin bool, out io.Writer, optionsFn func(options *exec.Options)) (result *exec.Result) {
	return Default.RunRevert(flags, bin, out, optionsFn)
}
