# ageLANServer — agent instructions

These rules apply to the whole repository. A nested `AGENTS.md` such as
`gui/server/config/AGENTS.md` adds details for its own directory and takes
precedence there. `DEVELOPMENT.md` describes the toolchain; this file is the
checklist that must be satisfied before a change is considered done.

## Workspace shape

- `go.work` lists 20 modules and the repository root is **not** a module. Run Go
  commands from a module directory (`server`, `common`, …), never from the root:
  `go build ./...` there fails with "directory prefix . does not contain modules
  listed in go.work".
- Shared code lives in `common/`; `battle-server-manager` also pulls
  `battle-server-broadcast` through a `replace` in `go.work`.
- `.github/workflows/tests.yml` is the contract: on ubuntu-latest and
  windows-latest, for `common`, `launcher-common`, `launcher-config-admin`,
  `launcher-config`, `launcher-agent`, `launcher-config-admin-agent`, `server`,
  `battle-server-manager` and `tools/scripts`, it runs `go vet ./...` and
  `go test ./... -count=1`, plus `-race` for `common` and `server`. `gui/common`
  runs in its own job: Windows natively, Ubuntu with `CGO_ENABLED=0` and
  `-tags purego`, as do `gui/launcher/main`, `gui/launcher/config` and
  `gui/battle-server-manager/config`; each Wails app builds its frontend before
  vetting and testing and also cross-vets Darwin and Linux. There is no console
  launcher: `gui/launcher/main` is the launcher, and it is what the archives ship
  as `launcher.exe`. Everything below is what those jobs do, so run it locally
  first.
- CI pins Go 1.27.4, the same version as `go.work` and every `go.mod`.

## After every change

Run this in every module you touched, and in the modules that import it (the
workspace compiles shared code through `go.work`, so a `common` change has to
pass in `server` too):

```text
gofmt -l .        # must print nothing; run gofmt -w . when it does
go build ./...
go vet ./...
go test ./... -count=1
```

For `common` and `server`, also run what CI runs with the race detector:

```text
go test ./... -count=1 -race
```

When the change touches platform-specific files (`*_windows.go`, `*_unix.go`,
build-tagged tests), type-check the other target as well:

```text
$env:GOOS='linux'; $env:CGO_ENABLED='0'; go vet ./...
```

Wails compiles on Linux and macOS in two ways: with cgo (GTK3/WebKit2GTK,
Cocoa; what `wails3 build` uses) and, since v3.1.0, with its experimental
CGO-free backend behind the `purego` tag. That backend is the cross-check for
the Wails modules, and it needs neither a C toolchain nor GTK/WebKit:

```text
$env:GOOS='linux'; $env:CGO_ENABLED='0'; go vet -tags purego ./...
```

The exception that is left is `config-helper`: it is Windows-only
(`main_windows.go` defines `run`, which its untagged tests call), so it can only
be vetted on Windows.

### Keep the tree modern

Go 1.27 ships the modernizers the GoLand report asks for. After Go work, apply
them instead of hand-editing:

```text
go fix -any -atomictypes -embedlit -forvar -mapsloop -minmax -newexpr -rangeint `
  -slicesbackward -slicescontains -slicessort -stringscut -stringscutprefix `
  -stringsseq -unsafefuncs ./...
```

(PowerShell above; on a POSIX shell use `\` continuations.) Then repeat the same
command with `-diff` until it prints nothing: one modernizer can enable another
(a `for i := 0; i < n; i++` becomes `for i := range n`, and that can turn an
inner loop into `for range m`). Run `gofmt` afterwards, and read the result —
a generated hunk can be wrong, e.g. substituting `os.PathSeparator` with the
literal `"\\"`, which compiles on Windows and breaks Linux.

Do not enable `omitzero` (it can change JSON output) or `waitgroupgo` (it
rewrites correct `wg.Add`/`go`/`wg.Done` code that the inspection only guessed
was wrong).

### Benchmarks

There are no `func Benchmark*` functions in the repository today, so no
benchmark suite is part of "done". Add one in the package that owns the hot path
when you change performance-sensitive code in `server` or `common`, and run it
before and after the change:

```text
go test ./... -run '^$' -bench . -benchmem
```

Do not add benchmarks just to have them: `server` and `common` already take
minutes under `-race`.

### GUI configurator

`gui/server/config` (the server configuration editor), `gui/launcher/main`
(the launcher window), `gui/launcher/config` (the launcher configuration
editor), `gui/battle-server-manager/config` (the battle server manager
configuration editor) and `gui/config-assistant` (the configuration
assistant) are Go + React Wails apps, and all build their interface from the
source kit in `gui/frontend`. The assistant's wizard logic is the
`config-assistant/` Go module in this repository, not in the app. Each app has
its own `AGENTS.md`; the minimum after a change in any of them is:

```text
go test ./...
cd frontend && npx tsc --noEmit
```

The module's templates also render the companion README's game blocks: `go test
./config-assistant/...` checks it when the companion checkout is beside this
repository (`CONFIG_ASSISTANT_COMPANION` overrides the location).

A change to `gui/frontend` is a change to all five apps: run `npx tsc --noEmit`
and `npm run build` in each `frontend/`, because Vite resolves the kit's bare
imports from the app that imports them.

### Visual verification is part of done

Any Wails change that can affect what a person sees or can click is not done
from unit tests alone. Drive the real window in development mode with the MCP
server enabled, exercise the affected states, and capture the window:

```powershell
$env:NODE_ENV='development'
$env:WAILS_MCP='1'
$env:WAILS_MCP_PORT='9100'   # launcher: 9098, server config: 9099, assistant: 9100, battle server manager: 9101
wails3 dev -config ./build/config.yml -port 9244  # launcher: 9246, server config: 9245, assistant: 9244, battle server manager: 9248
```

Run it from the app directory. The MCP endpoint is
`http://127.0.0.1:<MCP_PORT>/mcp`; it speaks JSON-RPC over HTTP and provides
`windows_list`, `window_control`, `js_eval`, `dom_html`, `dom_query`,
`screenshot_dom`, `mouse_*`, `keyboard_*`, `emit_event`, `wait_for_event` and
`call_bound_method`. Use it instead of guessing from the DOM: `screenshot_dom`
is a structural outline, so a real pixel capture still comes from the OS (on
Windows, copy the window's client rect to a PNG). Review the load/empty state,
the main editor pages, validation errors and warnings, a game document, dirty
state, save/save-as and any modal or close guard the change touches. Check at
least the default and minimum window sizes. Save the captures with the review
notes (the app's `docs/ui/` is fine; it is excluded from git) and fix what the
captures expose before committing. If a state cannot be reached in the dev
layout, say which one and why in the final report; never claim a visual check
that was not run.

Do not run `npm run build` against a live `wails3 dev` session: writing
`frontend/dist` can trigger a full reload and discard form state.

## Inspection reports (`docs/report`)

`docs/report/*.xml` is a snapshot of a GoLand batch inspection, not a CI job.
Treat every finding as a prompt to read the code, not as a defect to silence:

- Fix real defects, and prove the rest is fine before changing it.
- The checks above must stay green. A silenced inspection or a `//nolint` is not
  a fix.
- Reviewed false positives — do not "fix" them again:
  * `config-helper/winepath_windows.go`: `go vet` flags the
    `uintptr → unsafe.Pointer` conversion of the C string Wine returns. It is
    safe there (Wine's heap, never Go memory) and cannot be expressed otherwise
    without obfuscation; the comment in the code states it.
  * `ErrInvalidDialog` in `launcher-common/launcher/errors.go`: unused, but it
    is part of an `iota` block, so removing it renumbers every later exit code.
  * `common/uuid` and `server/internal/models/playfab/data`: mixed receivers are
    required — value receivers for the read-only methods, pointer receivers for
    the mutators.
  * `i.A` (which is `[]any`) composite literals cannot elide the element type.
  * The `CssUnusedSymbol` hits in `gui/frontend/src/style.css`
    are class names built at runtime (`app-infobar--${severity}`,
    `winui-nav-item`).
- `DuplicatedCode` reports need a real extract-method refactor; that is a
  follow-up, not a mechanical edit.

## Before committing

- `gofmt -l` on the touched modules prints nothing and the checks above pass.
- `git status --short` lists only the files you meant to change: build artifacts
  (`changeme.exe`, `config-helper.exe`, `gui/server/config/bin`,
  `gui/launcher/main/bin`) must not be staged.
- Commits are GPG-signed in this repository. Create them with `git commit -S`
  (and `commit.gpgsign=true`), then confirm with `git verify-commit HEAD`
  before pushing.
- Push, then check `git status -sb`: the branch line must not report
  `[ahead N]`, and the working tree must not hide changes you forgot to commit.
