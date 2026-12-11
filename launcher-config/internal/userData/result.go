package userData

// Result is the outcome of an operation on one user data path (a single Data or
// every profile of a commonUserData.Path).
//
// It exists because a boolean could not tell "the data was switched" apart from
// "there was nothing to switch", and the callers of the restore treat those two
// answers very differently: a revert may only report that it restored the data,
// and only delete the journal entry that records it, when the data really came
// back. "There was nothing to do" is a success (a repeated run must not fail on
// it) but it is not a restore, so it is a distinct value instead of the same
// false the failures answer with.
//
// The order of the values is part of the contract: ResultFailed is the zero
// value, which is what a Result nobody assigned stays as, so a forgotten
// initialisation fails closed instead of claiming success. Append new values at
// the end.
type Result int

const (
	// ResultFailed means the operation could not be completed. Whatever it had
	// already done stays done (an interrupted rename is not compensated), so
	// the caller must keep the record of it.
	ResultFailed Result = iota
	// ResultNothingToDo means the operation was a success that had nothing to
	// change: the state is already the one it would have produced.
	ResultNothingToDo
	// ResultDone means the operation switched the data it was asked to switch.
	ResultDone
)

// Success reports whether the operation went through: either it did the work
// (ResultDone) or there was nothing to do (ResultNothingToDo). ResultFailed is
// the only answer that is not a success.
func (r Result) Success() bool {
	return r == ResultDone || r == ResultNothingToDo
}

// doneOrFailed is the Result of a switch whose only outcomes are "renamed" and
// "could not rename".
func doneOrFailed(ok bool) Result {
	if ok {
		return ResultDone
	}
	return ResultFailed
}
