package userData

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"time"

	commonLogger "github.com/luskaner/ageServer/common/logger"
	commonUi "github.com/luskaner/ageServer/launcher-common/ui"
	commonUserData "github.com/luskaner/ageServer/launcher-common/userData"
)

type Data struct {
	Path string
}

func (d Data) isolatedPath() string {
	if ok, transformedPath := commonUserData.TransformPath(d.Path, commonUserData.TypeActive, commonUserData.TypeServer); ok {
		return transformedPath
	}
	return ""
}

func (d Data) originalPath() string {
	if ok, transformedPath := commonUserData.TransformPath(d.Path, commonUserData.TypeActive, commonUserData.TypeBackup); ok {
		return transformedPath
	}
	return ""
}

// concretePaths holds the three concrete paths TransformPath derives from the
// active one: the active path itself, its backup sibling (.bak) and its
// isolated sibling (.lan).
type concretePaths struct {
	active   string
	backup   string
	isolated string
}

// paths resolves the three paths of d, reporting false when d is not an active
// user data path (a .bak or .lan path has no meaningful switch).
func (d Data) paths() (concretePaths, bool) {
	backupPath := d.originalPath()
	isolatedPath := d.isolatedPath()
	if d.Path == "" || backupPath == "" || isolatedPath == "" {
		return concretePaths{}, false
	}
	return concretePaths{active: d.Path, backup: backupPath, isolated: isolatedPath}, true
}

// pathSet says which of the three concrete paths exist. Both state tables are
// written over these three booleans, so every combination has one explicit
// answer instead of depending on the order of the statements that happen to
// create or rename the paths.
type pathSet struct {
	active   bool
	backup   bool
	isolated bool
}

// pathExists reports whether path exists, keeping "it is not there" apart from
// "it cannot be told" (a permission error must not be read as absence).
func pathExists(path string) (bool, error) {
	_, err := os.Stat(path)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return false, err
}

func (p concretePaths) state() (state pathSet, err error) {
	if state.active, err = pathExists(p.active); err != nil {
		return state, fmt.Errorf("stat %s: %w", p.active, err)
	}
	if state.backup, err = pathExists(p.backup); err != nil {
		return state, fmt.Errorf("stat %s: %w", p.backup, err)
	}
	if state.isolated, err = pathExists(p.isolated); err != nil {
		return state, fmt.Errorf("stat %s: %w", p.isolated, err)
	}
	return state, nil
}

// switchRow is one row of a state table: the combinations of existing paths
// the row answers and the renames it performs for them. Rows are evaluated in
// order and the first match wins, so a row may cover more than one combination.
//
// apply answers the Result of the row: ResultDone when it renamed something,
// ResultNothingToDo for the states that are already the state the operation
// produces, and ResultFailed when a rename could not happen.
type switchRow struct {
	name    string
	matches func(state pathSet) bool
	apply   func(paths concretePaths, state pathSet) Result
}

// switchPlan is the state table of one operation together with the pair of
// paths its entry is about, which is what the "Switching x <-> y" line names.
type switchPlan struct {
	entry  func(paths concretePaths) (from string, to string)
	states []switchRow
}

// renameWithRetry renames from to to, retrying a few times with a growing
// backoff. A directory can be transiently held right after the game exits (the
// indexer or the antivirus still scanning it) and a single attempt turns that
// into a failed revert. A persistent lock, such as a process that keeps a
// handle open on the folder, still fails, but the caller now logs the reason.
func renameWithRetry(from string, to string) error {
	const attempts = 5
	var err error
	for attempt := range attempts {
		if err = os.Rename(from, to); err == nil {
			return nil
		}
		if attempt < attempts-1 {
			time.Sleep(time.Duration(attempt+1) * 200 * time.Millisecond)
		}
	}
	return err
}

// logSwitchFailure reports why a path could not be switched. Without it the log
// shows the "Renaming/Moving" line and then nothing, which reads as a hang and
// hides the actual cause: a locked folder, a missing parent or a denied rename.
func logSwitchFailure(action string, path string, err error) {
	commonLogger.Println(commonUi.Fail("Failed to %s %s", action, path))
	commonLogger.Println(commonUi.Detail("%s", err))
}

// movePath renames from to to, logging the reason when it is not possible.
func movePath(from string, to string) bool {
	commonLogger.Println(commonUi.Detail("Renaming/Moving %s to %s", from, to))
	if err := renameWithRetry(from, to); err != nil {
		logSwitchFailure("rename", from, err)
		return false
	}
	return true
}

// ensurePathExists creates path, and the hierarchy above it that is missing,
// with the mode of the closest existing parent. MkdirAll needs an existing
// parent both to take the permissions from and to bound the walk, so the walk
// stops (and fails) when it runs out of parents.
func ensurePathExists(path string) bool {
	exists, err := pathExists(path)
	if err != nil {
		logSwitchFailure("stat", path, err)
		return false
	}
	if exists {
		return true
	}
	oldParent := path
	newParent := filepath.Dir(oldParent)
	for {
		if runtime.GOOS != "windows" {
			if oldParent == newParent {
				logSwitchFailure("find an existing parent of", path, fs.ErrNotExist)
				return false
			}
		} else if newParent == "." {
			logSwitchFailure("find an existing parent of", path, fs.ErrNotExist)
			return false
		}
		var info os.FileInfo
		info, err = os.Stat(newParent)
		if err == nil {
			commonLogger.Println(commonUi.Detail("Creating all path hierarchy: %s", path))
			if err = os.MkdirAll(path, info.Mode()); err != nil {
				logSwitchFailure("create", path, err)
				return false
			}
			return true
		} else if !errors.Is(err, fs.ErrNotExist) {
			logSwitchFailure("stat", newParent, err)
			return false
		}
		oldParent = newParent
		newParent = filepath.Dir(newParent)
	}
}

// makeEmptyDir creates the empty directory path with the mode of modeSource, so
// the freshly made active path has the permissions of the data it replaces.
func makeEmptyDir(path string, modeSource string) bool {
	info, err := os.Stat(modeSource)
	if err != nil {
		logSwitchFailure("stat", modeSource, err)
		return false
	}
	commonLogger.Println(commonUi.Detail("Making directory %s", path))
	if err = os.Mkdir(path, info.Mode()); err != nil {
		logSwitchFailure("create", path, err)
		return false
	}
	return true
}

// refuseBackupOverExistingBackup keeps the original data safe: renaming the
// active path over an existing .bak would destroy the only copy there is, so
// the switch is refused and the reason is logged instead of failing silently.
//
// The refusal is also the only place that knows the .bak is not the one this
// run would have created, so it names the path and how to get the data back: a
// .bak nobody restores is a backup stranded outside the game's folder, and
// "failed to back up" alone said nothing about what to do with it.
func refuseBackupOverExistingBackup(paths concretePaths, _ pathSet) Result {
	commonLogger.Println(commonUi.Fail("Failed to back up %s: %s already exists", paths.active, paths.backup))
	commonLogger.Println(commonUi.Detail("Run the revert to restore the data kept in %s, or delete it by hand once you have checked it, before backing the data up again.", paths.backup))
	return ResultFailed
}

// backupWithNoBak performs the Backup cases without a .bak yet: the active path
// (its hierarchy created empty when missing) moves to .bak and .lan -- or a
// freshly created empty directory -- becomes the active path. A failure after
// the first rename rolls it back, so the next run starts from the same state
// instead of leaving the data in a path no case expects.
func backupWithNoBak(paths concretePaths, state pathSet) Result {
	if !ensurePathExists(paths.active) {
		return ResultFailed
	}
	if !movePath(paths.active, paths.backup) {
		return ResultFailed
	}

	var revertMethods []func() bool
	defer func() {
		for _, revertMethod := range slices.Backward(revertMethods) {
			if !revertMethod() {
				break
			}
		}
	}()

	revertMethods = append(revertMethods, func() bool {
		return movePath(paths.backup, paths.active)
	})

	if state.isolated {
		if !movePath(paths.isolated, paths.active) {
			return ResultFailed
		}
	} else if !makeEmptyDir(paths.active, paths.backup) {
		return ResultFailed
	}

	revertMethods = nil
	return ResultDone
}

// nothingToDo is the answer of every Restore case that has nothing to restore:
// a success that touches nothing, so a --all revert is not derailed by a
// profile that never got backed up. It is NOT ResultDone: a restore that moved
// nothing has not restored anything.
func nothingToDo(_ concretePaths, _ pathSet) Result {
	return ResultNothingToDo
}

// promoteBackupToActive finishes a restore whose first half already happened
// (there is no active path, so the .bak is the only data there is).
func promoteBackupToActive(paths concretePaths, _ pathSet) Result {
	return doneOrFailed(movePath(paths.backup, paths.active))
}

// restoreWithNoIsolated performs the Restore case with a .bak and no .lan yet:
// the active path moves to .lan (kept for the next Backup) and .bak becomes the
// active path. The first rename is rolled back when the second one fails.
func restoreWithNoIsolated(paths concretePaths, _ pathSet) Result {
	if !movePath(paths.active, paths.isolated) {
		return ResultFailed
	}
	if !movePath(paths.backup, paths.active) {
		if !movePath(paths.isolated, paths.active) {
			commonLogger.Println(commonUi.Detail("The active data is left in %s", paths.isolated))
		}
		return ResultFailed
	}
	return ResultDone
}

// backupStates is Backup's state table: "the active path moves to .bak and .lan
// (or a freshly created empty one) becomes the active path". It is defined over
// (active exists, .bak exists, .lan exists).
var backupStates = []switchRow{
	{
		name:    "refuse, .bak already holds a backup",
		matches: func(state pathSet) bool { return state.backup },
		apply:   refuseBackupOverExistingBackup,
	},
	{
		name:    "active -> .bak, fresh empty active",
		matches: func(state pathSet) bool { return state.active && !state.isolated },
		apply:   backupWithNoBak,
	},
	{
		name:    "active -> .bak, existing .lan promoted to active",
		matches: func(state pathSet) bool { return state.active && state.isolated },
		apply:   backupWithNoBak,
	},
	{
		name:    "create the active hierarchy, active -> .bak, fresh empty active",
		matches: func(state pathSet) bool { return !state.active && !state.isolated },
		apply:   backupWithNoBak,
	},
	{
		name:    "create the active hierarchy, active -> .bak, existing .lan promoted to active",
		matches: func(state pathSet) bool { return !state.active && state.isolated },
		apply:   backupWithNoBak,
	},
}

// restoreStates is Restore's state table: "the active path moves to .lan and
// .bak becomes the active path". It is idempotent: a state with nothing to
// restore succeeds without touching anything, so real data is never moved to
// .lan just to leave an empty active path behind. It is defined over
// (active exists, .bak exists, .lan exists).
var restoreStates = []switchRow{
	{
		name:    "already restored, active and .lan present",
		matches: func(state pathSet) bool { return state.active && state.isolated },
		apply:   nothingToDo,
	},
	{
		name:    "finished an interrupted restore, .bak -> active",
		matches: func(state pathSet) bool { return !state.active && state.backup && state.isolated },
		apply:   promoteBackupToActive,
	},
	{
		name:    "already restored, only .lan present",
		matches: func(state pathSet) bool { return !state.active && !state.backup && state.isolated },
		apply:   nothingToDo,
	},
	{
		name:    "nothing was backed up, active left alone",
		matches: func(state pathSet) bool { return state.active && !state.backup },
		apply:   nothingToDo,
	},
	{
		name:    "nothing to restore",
		matches: func(state pathSet) bool { return !state.active && !state.backup && !state.isolated },
		apply:   nothingToDo,
	},
	{
		name:    "active -> .lan, .bak -> active",
		matches: func(state pathSet) bool { return state.active && state.backup && !state.isolated },
		apply:   restoreWithNoIsolated,
	},
	{
		name:    ".bak -> active, no active data to isolate",
		matches: func(state pathSet) bool { return !state.active && state.backup && !state.isolated },
		apply:   promoteBackupToActive,
	},
}

var backupPlan = switchPlan{
	entry:  func(paths concretePaths) (from string, to string) { return paths.isolated, paths.backup },
	states: backupStates,
}

var restorePlan = switchPlan{
	entry:  func(paths concretePaths) (from string, to string) { return paths.backup, paths.isolated },
	states: restoreStates,
}

// switchPaths applies the state table of one operation: it reads which of the
// three paths exist, logs that state and dispatches to the single row that
// answers it.
func (d Data) switchPaths(plan switchPlan) Result {
	paths, ok := d.paths()
	if !ok {
		logSwitchFailure("switch the user data paths of", d.Path, fmt.Errorf("%q is not an active user data path", d.Path))
		return ResultFailed
	}
	state, err := paths.state()
	if err != nil {
		logSwitchFailure("stat", d.Path, err)
		return ResultFailed
	}
	from, to := plan.entry(paths)
	commonLogger.Println(commonUi.Detail("Switching %s <-> %s", from, to))
	commonLogger.Println(commonUi.Detail("Path state of %s: active=%t, backup=%t, isolated=%t", d.Path, state.active, state.backup, state.isolated))
	for _, row := range plan.states {
		if !row.matches(state) {
			continue
		}
		commonLogger.Println(commonUi.Detail("Switch case: %s", row.name))
		return row.apply(paths, state)
	}
	// Unreachable: each table answers the eight combinations of the three paths.
	logSwitchFailure("switch", d.Path, fmt.Errorf(
		"no case for the path state active=%t backup=%t isolated=%t",
		state.active,
		state.backup,
		state.isolated,
	))
	return ResultFailed
}

func (d Data) Backup() Result {
	return d.switchPaths(backupPlan)
}

func (d Data) Restore() Result {
	return d.switchPaths(restorePlan)
}
