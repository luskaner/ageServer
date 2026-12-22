# Launcher window — agent notes

This Wails v3 app is the launcher: it performs a launcher session through
`launcher-common/launcher/session`, and it is what the launcher and full archives
ship (`launcher.exe`, `launcher`). There is no console launcher any more, and
this module owns the launcher's resources: `resources/config.toml`,
`resources/config.game.toml`, the `resources/{windows,unix}/start_*` scripts and
`docs/README.md` (shipped as `docs/README.txt`).

## One run per process, one storage per run

`session.Run` takes the pid lock, so a second run in the same process cannot
start while one is alive. `RunService` says that in words instead of the lock's
message, with two flags: `starting` from the moment `Start` claims the launch and
`running` once `session.Run` is entered. `starting` is what covers the discovery
that happens *before* the run — `Start` asks about a server while no `Run` exists
yet — so `cancelRunning`, the second-`Start` refusal and `doneChan` must all
accept either flag. Without it, closing the window over the server question
closed the window and left the prompt unanswered.

The options are the point where this window and the console launcher it replaced
differed: that one parsed a flag set into package storage once. The window builds
a **new flag set for every `Resolve` and every `Start`**, over `launcher.Values`
storage of its own:

- `pflag` keeps `Changed`, so reusing a set would make "start my own" stick after
  a later run picks a discovered one, and `Resolve` would show the previous run's
  server values.
- The process arguments (`os.Args[1:]`) are re-parsed first in every set, so a
  script's `--log`, `--internet` or `--isolateProfiles` survives. The window's
  own choices are set afterwards and win.
- `LoadConfig` writes the game file it resolved back into the storage. Before
  every `LoadConfig` the value is cleared, or resolving `age2` would leave its
  file as the only candidate for `age3`. Invariant: `Values` is the input of a
  run, never the result of the previous one.
- A `ServerHost` in `RunOptions` implies `serverStart=false` and
  `serverStop=false`; the flag set applies those last because they override the
  caller's choice.

The dialog backend is not a setting: the window is the only frontend, so
`NewDialog` hands the session the window backend and there is no console to fall
back to, no mode to honour and no `Reason` to explain.

## The screens

`Game` → `Session` → `Launch`, one step at a time. A window started with
`--game <id>` skips the first: the command line already answered it.

The rail is navigation, so the steps it can reach are targets and the rest are
not: the step being shown is never clickable, and a step the window cannot open
is drawn dimmed with no pointer or hover. It is the same WinUI rail as the two
configurators: 240 px, `AppBrand` at the top, 40 px items with an 18 px icon and
a 14 px label, and an accent bar on the active item. The header carries the page
title and a one-line subtitle, with no icon tile; the title uses the shared
`.app-page-title` type (20 px, 650) and the window keeps `AppBrand` as its only
brand mark. The game picker names each title and edition, not the configuration
id. From `Session`, `Game` goes back to the
picker and `Launch` starts the run the Launch button would. From `Launch` both
are open at any time, and opening one asks a question instead of moving the
window by itself: while the run is still in flight it is *Do you want to stop
this session?* — No keeps the run and the page, and Yes stops a run still in
flight (like Stop) and moves the window when the launch reports its end, which
is what tears the machine back down; a launch that has already ended has nothing
to stop, so its question is *Do you want to start a new session?* and its Yes
only moves the window. `Session` after a failure is the way back, and there it
is also the cancel of the failed launch.

`Launch` is a group of pages in the rail, one per action the launch planned, in
the order it would take them (`steps.go`). The page shown follows the run while
it goes, and every page stays readable afterwards, so a finished launch is
something to read back instead of a screen that summarised it. A step the
configuration already rules out (a setup command that is not configured, a hosts
file that is not touched, the battle server of a game that has no battle server)
is not shown at all; one the run itself turns out not to need turns into a
"skipped" state and disappears from the pages for good.

The pages move forward only. `steps.reached` is the furthest step the run has
announced, and a line belonging to an earlier phase is dropped: the discovery of
a configuration that asks for a server speaks before the game search and again
while it waits, and a window that followed every line would walk back a page. The
server page is the one exception, because it is spoken twice: the question of the
window before the run and the start of this launch's own server in the middle of
it, so a late line still updates that page's sentence without moving the screen.

There is **one** server step, not one for the search and another for the start:
looking for a server, connecting to a configured one and starting this launch's
own are decisions of the same page (the question is part of it), so the rail
never walks through two server substeps.

The *initial teardown* has a page of its own. It undoes what a previous run left
behind — the revert of the previous execution — so `steps.enterStage` opens the
`revert` page on the "Initial teardown" heading and closes it on "Execution". A
line of that stage that names another phase ("already running, waiting") is
dropped instead of taking the page over, and a failure there is the revert page's
failure. Without a page of its own, its "Cleaning up" opened the last page before
the launch had started, and every page before it was then stuck. The page is
listed before the server step: the teardown is the first work of the launch,
while the server page is the question asked before the run and the start of this
launch's own server inside it.

The window *follows* the page of the step in progress (`App`'s `follow`), which is
what makes the rail show where the run is: a launch that adds hosts and
certificates while the screen still says "Server" is lying about where it stands.
No page opens while the run is in flight: the rail is held on the page the run is
on, so a click cannot pull the reader away from work still happening. A failure
pins the page on the step that stopped, and once the run has ended every page
opens again — opening one by hand stops the following, which nothing moves any
more — so a finished launch is read back at the reader's pace.

While a step runs, its page says so with a spinner and the run's sentence beside
it (`launcher-step-running`). No step has a length to report — the discovery's
fraction is a share of one phase, not of the launch, and the rest measure nothing
at all — so the page draws no bar: a spinner promises only that something is
happening, where a bar would guess. The server page shows neither: its list and
its own search sentence are the progress there.

Every step also carries a `Note`: the sentence of what that step decided or found
(`Game found on Steam.`, `Server started.`, `Adding hosts to hosts file with IP
192.168.1.5`), taken from the run's own narration instead of a generic "Done".
The rule is that no page is left without one: a line that names no step belongs to
the step it was said in — the run announces a phase and then reports the heart of
it in sentences the hints cannot know — and `steps.go` ranks the lines (`ok` the
outcome, `info` a remark, `detail`/`plain` the data behind it, `step` only the
announcement, a `fail` the sentence of the failure, nothing of `warn`) keeping the
most decisive one per step. A page not reached says so instead. The server
question is the one the run never narrates — the window asks it — so
`trackedSteps.note` writes that sentence from the decision itself (`Using the
server at 192.168.1.5.`).

`Session` shows the **whole effective** configuration — what `LoadConfig`
produced from the files merged with the process arguments — with the layer each
value came from (`default`, `file`, `env` or `flag`), so a person can tell what
the launch will do and who decided it. `settings.go` is that catalogue: every
option as a `setting{key, label, value}`, the label describing what the option
decides instead of naming the key, and the sections grouped by what they answer
(files, general, certificates, server, server programs, game client). The game is
not a row, because choosing it is how the screen was reached, and values that
`auto`/`required` leave to the launch are spelled out instead of shown as the
word. The server is read-only there: `Server.Start = auto` is decided during the
launch, and the server question is where that decision is taken.

The plan follows the game and the launcher, because most of the configuration
only means something for some of them: a row a game never reads is not a row
(metadata isolation on AoE: DE, the game certificate trust on AoE I: DE and
AoE IV: AE, the battle server broadcast outside Windows and on AoE IV and AoM,
the manager's program when the manager will not run) and a
setting whose "auto" the game already answers is shown as the answer
(`Client.Isolation.*` from `required` to yes or no, `Server.BattleServerManager.Run`
to yes or no per game). Those rules are not restated here: they are the answers
`launcher-common` gives the run itself — `ops.GameRequiresBattleServer`,
`ops.OfficialClientLauncher` and `ops.ResolveIsolateValue` — so a rule cannot
say one thing to the window and another to the launch.

The plan is laid out by width, not by breakpoint: `.launcher-plan` repeats a
300 px card with CSS columns, so the default window shows two, a wide one three
and the minimum size one, and the browser balances them. The rows are
`.launcher-plan-row`: the description owns a quiet line of its own (11 px,
dimmed) and the value the one under it (12 px, medium), with the source badge at
the end of that second line. Side by side they fit only in a wide card, and what
does not fit gets cut, so the pair is stacked instead and no word is ever broken.
Every value carries a tone, and the tone is what makes the screen readable at a
glance: `yes` is a green tick, `no` a red cross, `auto` a yellow hourglass for a
decision the launch has not taken yet, and no tone at all for a value that is
only a fact (a path, a port, a name). "automatic" is never printed: the row says
the rule the launch will follow (`Search the network while you choose a server`),
and an answer that needs a reason carries it (`Yes, the game's own launcher
needs it`). The words of an answer start with a capital (`Yes`, `No`, `None`,
`Always`); a value that is only a literal (a path, a command, an argument) is
printed as it is. The shades live in `launcher.css`, darker in the light scheme because a mid
tone on white does not read at 12 px. Sources are three letters (`def`, `cfg`,
`env`, `arg`) with the whole word in the tooltip, and the badge never gives way:
`flex: 0 0 auto`. The two file rows carry
a layer too — `cfg` when there is a file to read, `def` when the defaults are all
there is. Measured on the shipped configuration: 1 672 px of content in one
column, 961 px in two, and 745 px in three.

The step
launches by itself after ten seconds, with the countdown drawn inside its one
button, so an untouched window does not wait forever. While the wait runs the
button is its Stop: it says how many seconds are left, and pressing it stops the
wait for good (`autoLaunch`) and leaves the button as Launch, to decide by hand.
Nothing else on the screen cancels it — reading the session is not a decision
about it — and the countdown is only armed again when the session comes from the
picker. When the wait runs out the window launches as it always did.

A successful launch closes the window after ten seconds. The wait lives inside
its own button, exactly as the session's wait does: `Stay` carries the seconds it
has left and the bar emptying behind them, and pressing it stops the wait
(`autoClose`), so a result somebody stopped to read is a window that stays until
it is closed by hand. A failure stays, with its terminal
already open, and offers what can still be done from there: the recovery of a
path the run could not find (`Missing`) and the revert of the part of the machine
the failure names (`Recovery`). Those actions belong to the failure and not to the
page that happens to be anchored: every failure paints them, because a phase no
planned step owns (the initial teardown, a `Setting up...` with nothing
configured) has no step in state `failed` to carry them, and leaving Esc or
closing the window as the only exits is a dead end. The way back to `Session` is
not one of them: it sits in the header, top right, in the same place and shape as
the session's own "Change game" — and it is there for every launch that has
ended, well or not, so any of the substeps is left through the same corner of
the window. `recovery.go` owns that second list: the exit code says which reverts
are worth offering, and a code that is not there leaves the terminal as the whole
answer.

Every answer of that screen is a flag of the next run — a path picked here, a
server started for this run, a search instead of the configured host — so none of
them is a change to the configuration, and `Missing.Ephemeral` is what says so:
the value the configuration keeps, the layer it comes from and the file, variable
or argument behind it (`launcher.SettingOrigin`). That last part is the one that
matters for a value the environment or the invocation decided, because no edit to
a configuration file changes it. The sentence sits under the buttons of the
failure and again, as the run it produced starts, above the step being read; a
window that said nothing would look like one that corrected a file, and the same
failure would return next time unexplained.

The server has two answers because the configuration leaves one of them open. A
run that pins a host is offered a fresh search instead of it (`server=auto`, the
one host value that does not mean "connect to this one": `newFlagSet` keeps
`serverStart`/`serverStop` as the configuration decided them for it), and a run
that leaves the server to the launch is offered a server of its own (`serverStart`
alone, so the launch's own rule still decides the stop). A run already starting a
server gets neither, and `ErrServerStart` gets neither either: a server that
failed to start is not a server to start again.

A countdown is never a CSS animation alone. It fires whether or not the system
asked for less motion, so the bar's width comes from the countdown's own state
(`useCountdown`) and the stylesheet only decides whether that width slides or
steps — with `prefers-reduced-motion` the bar is still there, one step per
second.

Both waits can be stopped, and what stopping them means is the difference between
them: the session one leaves the button as Launch, to decide by hand, and the
close after a success leaves the window where it is. `useCountdown` therefore
keeps its timers in a ref and `cancel` clears them: a bar that says the wait is
over while the run starts anyway is worse than no bar at all.

## The server, before Run

With `serverStart=auto` and nothing discovered, `Run` starts its own server in
silence. To be able to ask, `Start` asks first, with the window's presenter and
dialog installed (`session.Configure` + `launcher.SetDialog`).

The search does not stop to ask. `resolveServerBeforeRun` opens the question with
an empty list and then searches in a loop under it, so the page is one question
whose table grows: a server that starts after the window opened still becomes a
row. Each pass is `ops.SearchServersWithProgress` under the context of the
question it is answering — the announcement of
`ops.DiscoverServersAndSelectBestIpAddr` without its narration or its picker — and
the answer cancels that context, so a pass still in flight returns instead of
outliving the question. A pass that finds nobody opens the announce window of the
fallback (`server.DiscoverServers` falls back to `ListenAnnouncedServers`: the
launcher binds the target ports, joins the multicast groups and collects the
announces servers broadcast on their own initiative), and the loop keeps searching
under the question while it listens — the search does not stop to ask.
`mergeServers` keeps the newest measurement of each server, named by the id it
announces, dropping one only after two rounds in a row miss it, so a lost datagram
does not flicker a row out and a server with several interfaces stays one row. The
address a row shows is picked with the machine's own network first (the one its
default route leaves from), and `mergeServers` keeps it while it still answers: a
latency tie cannot change the preferred address under the same row, and the row
only moves when that address disappears. A row is not one address, though: its line is the one the run will use, with its
hostnames beside it, and the tooltip of that line lists every other address of
the server with its own hostnames. The preferred address is the bold one on that
line and the one `Use` connects to; the loopback and the virtual interfaces of a
local server stay in that tooltip, never making the row taller or a row of their
own. Latency is
what orders the servers, because it is what decides between two of the same LAN. The pass reports its rounds as `run-progress`: it is the effort of a search that
repeats until answered, not the fraction of one pass, so each pass continues the bar
where the last one stopped and it never walks back; `searchProgress` closes the gate
when the question is answered so a pass that outlives it cannot paint over the run
that follows. The passes of a launch are registered on the launch's own `searchWg`
(a `*sync.WaitGroup`, created with the service and recreated by every `Start`, and
captured in a local by each launch so a stale pass never reports Done on the next
launch's group); the one answer that starts this run's own server waits for the
passes of the launch to return — bounded at two seconds, a courtesy no port
invariant depends on — before the step's note is written, and no other answer
waits. No page draws that fraction any more: every step in progress, the
`server` one included, shows a spinner, and the server page draws it inside the
question above the list the search grows.

An answer names a server, not a row: a row answers with the server's id, and the
hub validates it against the list it is showing and turns it into the address the
run will connect to (an address is still accepted, for the answers that name one),
so a table that grew, or whose best address changed, between the click and the
answer cannot send the run anywhere else. A host typed by hand is checked
there too — RFC 1123 name or IPv4, because accepting any other text closed the
question and failed the launch later with `Failed to resolve serverHost` — and an
answer the question cannot use is *refused*: `Answer` returns `{accepted, reason}`,
the question stays open with the text as it was left, the reason is painted under
that field, and the run's terminal keeps its own warning. Closing it to ask again
would wipe that text and read as a flicker. `LaunchPage` mirrors the syntax check
so the obvious typo does not need a round trip. The other answers are the same
question's `Actions` — this run's own server, or a host typed by hand — so a LAN
with nothing in it is not a dead end: a launch configured to discover still falls
back to a server of its own, and a wrong host is answered with the reason and the
question again. `Server.SingleAutoSelect` is the one configuration that ends it
without a click: the only server that answers is used as soon as it answers. The
answers of that question (own server, host field, another host) are the footer
of the question, below a server list that scrolls in its own area and above the
terminal. The list scrolls rather than the page, so the footer never covers its
last row and the title keeps its place; while a question waits, its own spinner
and "Searching for servers…" line carry the search and the step's activity line
is left out to keep the list tall. The host field and its `Connect` button are one split
control: shared 30 px height, a single outer outline and only the outside
corners rounded. The error outline is painted on the split wrapper, so it
surrounds both halves, and the reason sits under the split so it cannot move the
buttons beside it. The footer's 10 px inset keeps the first action off the edge.

An answer that names a host or a server is the start of a connection the window
has nothing else to show for: the question is closed and the run needs a moment
to reach the server, so a *Connecting to …* dialog is raised over the page it
came from — the page stays as it was, and the dialog carries no close of its own
because there is nothing to decide under it. It goes when the server step
settles (`done`, `failed` or `skipped`), when the question opens again, and when
the launch ends.

A choice that fails is not the end of the launch. When the window asked the
question and the run then fails on the server it answered with — its own server
that will not start, a row that stopped answering, a host that does not resolve or
cannot be secured — `perform` puts the server page back in progress
(`trackedSteps.retryServer`), opens the question again and only then emits
`run-alert` with the failure, instead of ending the launch on the failure page.
The dialog is over the question, and the retry waits for it: its search starts
when the window acknowledges it (`AcknowledgeAlert`), so the page, its list and
the terminal do not change while the failure is read. The next answer is a new
run of the same launch. The retry belongs to the question: a server the
configuration never asked about, a `SingleAutoSelect` search that would answer
itself in a loop, a `Stop` or a close, and a failure that is not about the server
choice all end the launch as before. A `Stop` or a closing window while the
dialog is up ends the wait through the run's context, on the failure that raised
it.

The window paints the failure on the kit's opaque dialog surface with the page
dimmed and blurred behind it: the document is transparent for the native Mica
backdrop, so a dialog that only used Mantine's body colour would be see-through.

An unanswered question is a canceled launch: a `Stop`, or the window closing while
the question waits, answers it with nothing, and `resolveServerBeforeRun` returns
a cancelation instead of running with a server nobody chose. `serverStop=true` is
forced only for a single-game server whose configured stop is `auto`; a multi-game
server is never stopped by this window.

## The client paths, after Run

There is no pre-flight for `Client.Executable`, `Client.Path` or
`Client.Isolation.Path`: their conditions depend on the official-vs-custom
decision, and duplicating that logic here is the drift this window avoids.
Instead the exit code is mapped, and `ErrInvalidClientPath` — shared by three
failures — is told apart with the last failure the reporter recorded plus the
configuration. The choices travel in `RunOptions` and nothing is written to
`config.toml`.

## Dialogs and events

`dialogs.go` serialises the questions: one pending prompt, an `Answer` channel,
and an abandoned mode that answers everything after Stop by itself (a run can
ask a second question after the picker). `open` publishes a question and returns
it before waiting, which is what lets the search repaint its rows through
`updateServers`: the same id, re-announced, so the window repaints a table
instead of opening a second question, and a round that outlives the question
reaches nobody. Events are `run-log`, `run-progress`, `run-spinner`,
`run-notice`, `run-alert`, `dialog-request`, `dialog-closed` and `run-finished`;
`run-alert` is the failure of a server choice shown as a dialog over the question
that is open again and holds its search until the window answers it through
`AcknowledgeAlert`, while `run-finished` is the launch itself ending; the
presenter's banner, sections and key/value pairs arrive as `run-log` lines with
the `info`, `section` and `detail` levels, so the window paints one narration
rather than two.

`collectingReporter` serves both `Resolve` and the run, so it is also where the
two are kept apart: it retains only the `warn` and `fail` lines (a plan's
warnings are those, not every line the run said) and it does not paint them, so
`Resolve` leaves the log the run will use untouched.

`run-notice` is the non-blocking advisory: the server's `[Safe]` mode is a line
of the run, not a question, so `windowReporter` raises it as a notice and the window paints it above the run instead of opening a dialog. The progress the
run reports can arrive out of order (discovery reports from several goroutines),
which is another reason no page draws it: the steps show a spinner, and the one
determinate bar left is the taskbar's plan.

`dialog-closed` is the other half of a question: when the hub answers a prompt by
itself — a `Stop`, or the window closing — the dialog has no run behind it, and a
window that kept painting it would show a question nobody is waiting for.

The run's progress bar is called from several goroutines during discovery, so its
emission is serialised with a mutex.

## The keyboard

`Esc` leaves `Session` (back to the game), a failed launch (back to
`Session`, through the same cleanup as the header's "Back to the session"
action) and a successful one (the `Stay` of its countdown, so the window keeps
the result instead of closing), and it does nothing while a question waits, which
would otherwise turn a
keystroke into an answer. The launch page had its own copy of the way back and
skipped the cleanup, so Esc after a failure re-armed the countdown and the window
relaunched with the options that had just failed; `backToSession` is the one way
back now. The launch pages have no `Esc` while a run is in flight: `Stop` cancels
a run that is changing the machine and a keystroke away from that is not worth
it. The host field of the server question submits on `Enter`.

## The taskbar icon

`taskbar.go` owns the coalescing loop and the state it shows; each platform draws
it. The bar it fills is the launch's plan, not a phase of it: `taskbarProgressFor`
counts the step in progress over the steps this launch takes (skipped steps in
neither half), and the server is the indeterminate animation, because looking for
one, connecting to one or starting this launch's own has no length the window
knows. So `windowProgress` (the server search's fraction) reaches no page and the
spinner labels paint only their own line, while the steps publish the taskbar
from `publishLocked`;
the one bar the taskbar keeps is therefore the plan's. When the launch ends a
success takes the bar away — the work is over and the badge is the whole answer
— while a failure leaves it where the run stopped, which is the only thing that
says how far it got. Windows fills the progress entry of its taskbar button and
puts a generated check or cross over the icon; macOS badges the dock tile with the percentage and
the same two glyphs; Linux emits the Unity `LauncherEntry` signal that GNOME's
dash, Plasma and the docks derived from them read. `taskbaricon.go` draws the two
32x32 overlays as DIB bits, so the pixels are covered by a test that needs no
window.

## One window

`application.Options.SingleInstance` keys the window on
`com.luskaner.ageserver.launcher`: a second launch brings the existing window
forward instead of opening a copy, which would collide with the run's pid lock
and with the game the window already chose.

## Closing the window

`events.Common.WindowClosing` cancels the run and prevents that close; a
goroutine waits for `Run` to return (its teardown) and then closes the window.
Closing without this would skip the revert of hosts, certificates and isolation.
Never `os.Exit` with a run in flight.

## Layout of a development run

`ChdirToExe` leaves the working directory in `bin/`. `task dev:stage` builds the
archive layout there: `resources/`, `bin/` for the helpers (the executor resolves
`Dir(exe) + File`), `server/` as a sibling with a complete server
(`resources/` + `bin/genCert`), and `battle-server-manager/` as another sibling
(`executables.FindPath` looks for `<exeDir>/<name>/<name>.exe`, not `bin/`).

## Checks

```text
go vet ./...
go test ./...
cd frontend && npx tsc --noEmit
```

The `go-test-gui-launcher` job in `.github/workflows/tests.yml` runs exactly
this, on Windows and on Ubuntu with `-tags purego`, after building the frontend.

The window takes its typography from `gui/frontend/src/theme.ts`, which asks the
user agent for the platform's native stack (Segoe UI Variable Text, SF Pro on
macOS, system-ui elsewhere); the same kind of change belongs there, because the
shared kit is also the config app's.

`frontend/bindings` is generated and committed; regenerate it with
`wails3 generate bindings -clean=true -ts -i` in this directory whenever a bound
method or type changes. The frontend imports it from
`bindings/github.com/luskaner/ageServer/gui/launcher`.

For live testing, `WAILS_MCP=1` and `WAILS_MCP_PORT=9098` expose the Wails MCP
server (`http://127.0.0.1:9098/mcp`): `js_eval`, `dom_query`, `window_control`,
`emit_event` and `call_bound_method` drive the running window.

## Driving the window from a shell

The MCP server speaks plain JSON-RPC over HTTP POST at `/mcp` with no session
header, so `curl` is enough: `{"method":"tools/call","params":{"name":...}}`.
Besides the tools above it serves `dom_html`, `windows_list`, `mouse_move`,
`mouse_click`, `mouse_drag`, `mouse_scroll`, `keyboard_type`, `keyboard_press`,
`screenshot_dom`, `wait_for_event` and `call_bound_method`. `WAILS_MCP=1` is
honoured by `wails3 build` too — the build gains the `mcp` tag
(`-tags production,mcp`) — and by the built `bin/launcher-gui.exe`, so a
production binary is reviewed the same way after `task dev:stage`. Two
caveats from a full MCP-driven pass: `screenshot_dom` is a structural DOM
outline, not pixels, so real screenshots come from the OS (on Windows, GDI
`CopyFromScreen` over the window's client rect); and a mockup can be rendered
inside the window itself — `window_control set_url` to a `file:///` page,
capture it, then `set_url` back to `http://wails.localhost/` plus
`force_reload` to restore the app.

## Edges a live review found

Captures and mockups of a complete pass (game picker, session plan, server
question, a failed run, a cancel, min and wide sizes) are in `docs/ui/`
(`docs/` sits in `.git/info/exclude`, so committing them needs `git add -f`):
`01`–`09` are real captures, `mock-*` are the proposed changes with their HTML
source, and `improvement-plan.md` is the plan that closed them. All five are the
behaviour described above now: the run's progress reaches the page, a failure
offers its actions wherever it happened, the button counts down and turns into
the Stop of its own wait, the server question turns into cards
and the rail into a page picker at the minimum width, and `Esc` after a failure
no longer re-arms the countdown. `backToSession` keeps the previous run's log in
the terminal (only `backToGames` clears it), which reads as intended context
after a failure (`03`).
