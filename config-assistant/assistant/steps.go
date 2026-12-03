package assistant

// Step is one row of the wizard's rail.
//
// The states follow the ageServer launcher's own rail: pending for a step not
// reached, active for the one in progress, done for one that happened, skipped
// for one that does not apply (VC++ on a Unix target, DLCs on AoE: DE, a
// launcher the user chose not to configure) and failed for the one that
// stopped the run.
type Step struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// Hint is the sentence under the label.
	Hint string `json:"hint"`
	// State is one of the five above.
	State string `json:"state"`
	// Note is what the step did, in the run's words.
	Note string `json:"note"`
}

const (
	stepPending = "pending"
	stepActive  = "active"
	stepDone    = "done"
	stepSkipped = "skipped"
	stepFailed  = "failed"
)

// Step identifiers, in order.
const (
	stepWelcome      = "welcome"
	stepTarget       = "target"
	stepRequirements = "requirements"
	stepGame         = "game"
	stepLauncher     = "launcher"
	stepUser         = "user"
	stepDLCs         = "dlcs"
	stepApply        = "apply"
	stepSummary      = "summary"
)

// stepCatalog is the whole ordered vocabulary of the wizard.
var stepCatalog = []struct{ id, label, hint string }{
	{stepWelcome, "Welcome", "what the assistant does and the terms it is used under"},
	{stepTarget, "Target system", "the operating system the game will run on"},
	{stepRequirements, "Requirements", "the runtime, the signed archive and the emulator"},
	{stepGame, "Game and folders", "the installation, the emulator folder and the userData"},
	{stepLauncher, "ageServer launcher", "the installation whose config will be edited"},
	{stepUser, "Account", "the [user::general] values the emulator reads"},
	{stepDLCs, "DLCs", "the DLCs you own and have installed"},
	{stepApply, "Apply", "write the emulator and the launcher configuration"},
	{stepSummary, "Summary", "what changed, and what to run now"},
}
