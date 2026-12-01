package launcher

import (
	"io"
	"sync/atomic"
)

// Mode is the vocabulary of a setting that may be left to the launch, asked
// for, or refused: "auto", "true" or "false".
const (
	ModeAuto  = "auto"
	ModeTrue  = "true"
	ModeFalse = "false"
)

// ServerAddress is one address a server answered from, with the hostnames that
// resolve to it. It is one line of that server's row: a server with several
// interfaces is still one entry, and this is how a table shows every face of it
// without inventing a second server.
type ServerAddress struct {
	// Ip is the address.
	Ip string `json:"ip"`
	// Hosts are the hostnames that resolve to Ip, sorted.
	Hosts []string `json:"hosts"`
}

// ServerCandidate is one discovered server offered to the user.
type ServerCandidate struct {
	// Description is the full line, with every discovered IP and hostname. The
	// console shows it as is.
	Description string `json:"description"`
	// Label is a compact summary for backends with little horizontal room.
	// Graphical backends use this so the decisive part (address, latency,
	// version) survives instead of being clipped off the end.
	Label string `json:"label"`
	// Id is the server's own id, the one it announces. It names the server: the
	// address below is only the interface the search measured fastest this time,
	// and a server with several interfaces can answer from a different one on the
	// next pass. A backend answers a row with this, so a changed address is still
	// the same server and never becomes a second row.
	Id string `json:"id"`
	// Ip is the address the run will connect to: the best measured one of the
	// server, which is the one Description starts with.
	Ip string `json:"ip"`
	// Addresses are every address the server answered from, the preferred one
	// first, each with its own hostnames. Ip is the one the run will use; the
	// rest are shown so a person can see the loopback or the other interfaces of
	// the same server, which is one row and not one row per address. A repeated
	// search keeps the preferred address while it still answers, so the table
	// does not follow a latency tie to another interface.
	Addresses []ServerAddress `json:"addresses"`
	// Hosts are the hostnames that resolve to Ip, sorted.
	Hosts []string `json:"hosts"`
	// Version is the version the server announced.
	Version string `json:"version"`
	// LatencyMs is the measured round-trip time to Ip, in milliseconds.
	LatencyMs int64 `json:"latencyMs"`
	// Safe is the server's [Safe] mode, empty when it announced none. It is a
	// property of the server, not of the choice, so a backend shows it as a
	// fact.
	Safe string `json:"safe"`
}

// Dialog is the set of interactive prompts the launcher needs.
//
// It lives here, and not with the backends, because the questions are part of
// deciding what to do and every frontend asks the same ones. Only the way they
// are asked differs: the console reads from stdin, a graphical window draws a
// list. A frontend that cannot ask anything implements it by taking the default,
// which is what "auto" already does when no dialog is available.
type Dialog interface {
	// Name returns the backend identifier recorded in the log file.
	Name() string

	// SelectServer asks which of the discovered servers to use. servers
	// holds the candidates already sorted by latency. It returns the 0-based
	// index into servers.
	// ok is false when the user declined to pick one, in which case the
	// caller must fall back to its own default (start its own server).
	// stdin is only read by the console implementation.
	SelectServer(servers []ServerCandidate, stdin io.Reader) (index int, ok bool)

	// ListCandidates shows the candidate list without asking anything. The
	// console backend prints it, exactly as SelectServer does before its
	// prompt, so paths that answer on their own still leave the console user
	// with a trace of what was considered. Backends that render the list in
	// their own window leave it as a no-op.
	ListCandidates(servers []ServerCandidate)

	// ConfirmStartServer asks whether to go ahead and start the server.
	// It returns false only when the user actively declined.
	ConfirmStartServer(text string, stdin io.Reader) bool
}

var (
	activeDialog atomic.Pointer[Dialog]

	// DefaultDialog answers when nothing has been installed.
	//
	// The window installs its own, because what "no dialog" means depends on the
	// frontend. Until one is installed, DefaultsDialog takes every answer on its
	// own.
	DefaultDialog Dialog = DefaultsDialog{}
)

// SetDialog installs the dialog that answers for the rest of the session. A
// frontend calls it once it has decided how it wants to ask.
func SetDialog(d Dialog) { activeDialog.Store(&d) }

// ActiveDialog returns the installed dialog, or DefaultDialog. It never returns
// nil, so the prompts keep working on early call paths.
func ActiveDialog() Dialog {
	if d := activeDialog.Load(); d != nil && *d != nil {
		return *d
	}
	if DefaultDialog != nil {
		return DefaultDialog
	}
	return DefaultsDialog{}
}

// ResetDialog removes the installed dialog, so the run goes back to
// DefaultDialog.
func ResetDialog() { activeDialog.Store(nil) }

// DefaultsDialog is a dialog that asks nothing and takes every default.
//
// It is what a graphical frontend falls back to when it has nothing to show, and
// what the shared logic sees before any frontend has installed a backend. It
// declines both questions on purpose: refusing to pick a server is the signal
// for "start my own", which is the answer that works with no window open.
type DefaultsDialog struct{}

func (DefaultsDialog) Name() string { return "defaults" }

func (DefaultsDialog) SelectServer([]ServerCandidate, io.Reader) (int, bool) {
	return 0, false
}

func (DefaultsDialog) ListCandidates([]ServerCandidate) {}

func (DefaultsDialog) ConfirmStartServer(string, io.Reader) bool { return false }
