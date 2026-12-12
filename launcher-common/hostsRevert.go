package launcher_common

import (
	"fmt"
	"os"
	"slices"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/common/hosts"
	commonLogger "github.com/luskaner/ageServer/common/logger"
	"github.com/luskaner/ageServer/launcher-common/cmd/config"
	"github.com/luskaner/ageServer/launcher-common/journal"
)

// systemHostsPathFn is the file the check below reads as "the system hosts
// file".
//
// It is a package variable, the same pattern the rest of the package uses for
// its process effects, so a test can point the check at a file of its own
// instead of the machine's hosts file.
var systemHostsPathFn = hosts.Path

// systemHostsHoldsGameDomainsFn is the real check a revert makes about a hosts
// journal entry: whether the mapping that entry describes is still in the system
// hosts file.
//
// It is a package variable so it can be replaced on its own, without stopping to
// read the machine's hosts file.
var systemHostsHoldsGameDomainsFn = SystemHostsHoldsGameDomains

// SystemHostsHoldsGameDomains reports whether the system hosts file holds an
// active mapping for any of the domains of gameId.
//
// The journal records that a setup asked for the mapping, not whether the
// mapping is still there: the user can undo it by hand and a later run can
// rewrite the file. Reading the file is the only thing that tells "there is
// nothing to undo" from "there is a change nobody ever undoes", so this is a
// check and not an assumption.
//
// It reports an error when the file cannot be read and when the game has no
// domains to look for: in both cases the answer is unknown, and the caller must
// keep the record.
func SystemHostsHoldsGameDomains(gameId string) (holds bool, err error) {
	// Both halves of the domain split are searched: a mapping of the API pass and
	// one of the root pass are the same change for the journal.
	domains := slices.Concat(common.AllHosts(gameId, false), common.AllHosts(gameId, true))
	if len(domains) == 0 {
		return false, fmt.Errorf("the game %q has no known domains to look for in the system hosts", gameId)
	}
	var file *os.File
	if file, err = os.Open(systemHostsPathFn()); err != nil {
		return false, err
	}
	defer func() {
		_ = file.Close()
	}()
	// GetAllLines parses the file with the encodings hosts files come in and only
	// returns the lines that map something: a commented out mapping is not a
	// change a revert would have to undo.
	var lines []hosts.Line
	if err, _, lines = hosts.GetAllLines(file); err != nil {
		return false, err
	}
	for _, line := range lines {
		for _, host := range line.Hosts() {
			if slices.Contains(domains, host.String()) {
				return true, nil
			}
		}
	}
	return false, nil
}

// UndoableWithoutElevation splits the journal kinds of the admin step into the
// ones a run that was skipped by the elevation gate provably has nothing to undo,
// and the ones it must keep recorded.
//
// The gate skips the elevated removal when the run was given its own custom hosts
// or certificate file, because it is the system hosts file and the machine's
// trusted root store that need elevation and such a run works on neither. Keeping
// those records is the safe direction for a change that is really applied, but a
// journal written by a version that recorded a hosts entry for a custom-file run
// leaves an entry nothing ever removes: the launcher then announces a revert on
// every start and no revert can ever finish it.
//
// The distinction is a real check, not an assumption: the system hosts file is
// read and searched for the game's domains, and only a hosts record whose mapping
// is provably not there is safe to drop. Every other kind stays recorded, and so
// does a hosts record whose answer is unknown (the file cannot be read, the game
// has no known domains, or a domain is still mapped).
//
// It only decides: the kinds it is given are the ones the caller's FLAGS ask for,
// not necessarily the ones the journal records, and a function that cannot tell a
// record from a kind must not narrate what it is doing to the log. The drop of a
// record is explained by the caller that knows the journal (see
// announceHostsRecordNothingToUndo).
func UndoableWithoutElevation(values *config.RevertValues, kinds []journal.Kind) (undoable, kept []journal.Kind) {
	for _, kind := range kinds {
		if kind != journal.KindHosts || values.HostFilePath == "" {
			// A certificate record always needs the elevated removal, and a run
			// that was given no custom hosts file is a run whose host mappings
			// (if any) live in the system hosts file.
			kept = append(kept, kind)
			continue
		}
		// Any answer that is not a proven absence of the mapping keeps the
		// record: an unreadable system hosts file (the domains cannot be
		// searched), a game without known domains, and a domain that is still
		// mapped are all "not known to have nothing to undo".
		if holds, err := systemHostsHoldsGameDomainsFn(values.GameId); err != nil || holds {
			kept = append(kept, kind)
			continue
		}
		undoable = append(undoable, kind)
	}
	return
}

// announceHostsRecordNothingToUndo explains the one decision of
// UndoableWithoutElevation a user has to be able to read: the hosts record of
// values.GameId is dropped, without elevation, because none of the game's domains
// is in the system hosts file any more.
//
// It is the narration of that decision and it lives with the callers, because the
// decision cannot tell a record from a kind: the kinds it receives come from the
// flags of the run. records are therefore the kinds the journal really holds for
// the game and undoable what the decision answered about them, and the line is
// printed only when both name the hosts kind. A run whose journal records no hosts
// change (a setup that only wrote a custom hosts file, reverted with --ip: the
// evidence of this fix) prints nothing, and a revert prints the explanation once
// per dropped record because there is one decision per record.
func announceHostsRecordNothingToUndo(values *config.RevertValues, undoable, records []journal.Kind) {
	if !slices.Contains(undoable, journal.KindHosts) || !slices.Contains(records, journal.KindHosts) {
		return
	}
	commonLogger.Printf("Removing the %v record: it has nothing to undo, the domains of %s are not in the system hosts\n", journal.KindHosts, values.GameId)
}
