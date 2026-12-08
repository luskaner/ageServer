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
	stepRequirements = "requirements"
	stepGame         = "game"
	stepLauncher     = "launcher"
	stepBehavior     = "behavior"
	stepUser         = "user"
	stepDLCs         = "dlcs"
	stepApply        = "apply"
	stepSummary      = "summary"
)

// stepCatalog is the whole ordered vocabulary of the wizard.
var stepCatalog = []struct{ id, label, hint string }{
	{stepWelcome, "Welcome", "what the assistant does"},
	{stepGame, "Game", "the installation, the emulator folder and the userData"},
	{stepRequirements, "Requirements", "the runtime, the signed archive and the emulator"},
	{stepLauncher, "Launcher", "the installation whose config will be edited"},
	{stepBehavior, "Launch behavior", "the server, this PC, the network and the optional battle server"},
	{stepUser, "Account", "the [user::general] values the emulator reads"},
	{stepDLCs, "DLCs", "the DLCs you own, by hand or from Steam"},
	{stepApply, "Apply", "write the emulator, the launcher and the battle-server-manager"},
	{stepSummary, "Summary", "what changed, and what to run now"},
}
