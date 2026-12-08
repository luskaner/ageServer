# Configuration assistant window

This app is the window of the configuration assistant. The wizard's logic is
**not** here: it lives in the `config-assistant/` Go module of this
repository, and the app is a thin Wails adapter.

## Layers

- `main.go` — the Wails application: Mica, 1000×700, minimum 900×600, one
  instance, the embedded `frontend/dist`.
- `service.go` — the bound `Service`. Every method forwards to
  `assistant.Assistant`; `Emit` becomes a Wails event; `BrowseFolder`,
  `OpenFolder`, `OpenLog` and `LogPath` are the window-only parts.
- `systemservice.go` — the accent colour the shared `Root` reads.
- `openpath_{windows,linux,darwin}.go` — the file manager call per platform.
- `frontend/src/api.ts` — the generated bindings and the event helper.
- `frontend/src/App.tsx` — the page registry, the busy/error state and the
  Back/Next rule (a page advances when its step is `done` or `skipped`).
- `frontend/src/components/WizardShell.tsx` — the rail, the header, the
  scrolling body and the footer, built from the kit's `AppBrand`.
- `frontend/src/pages/` — one page per step, in the rail's order. Pages receive
  `state`, `run` (a call with the global busy state and error bar) and
  `commit` (a call whose error belongs to the page).

The library owns the wizard's state and the order of the rail. The frontend
must not derive a step's state on its own: `State.Steps` is what paints the
rail, and `Step.State` is what enables Next.

## The launcher's general configuration

The wizard also edits the ageServer launcher's `config.toml` and the chosen
game's `config.<game>.toml`: the **Server** and **Connection and
certificates** pages write the values of `State.General.Config`
(`launchercfg.General`). The library reads them with
`launchercfg.ReadGeneral` (`launcher.ReadDocument`, never `LoadConfig`, so no
environment variable or flag is saved) and writes them with
`launchercfg.ApplyGeneral` (`launcher.SaveDocument`, only the keys the pages
changed, comments intact). The launcher is required: the assistant finds it in
`./launcher`, `../launcher` or `../../launcher` next to its executable, and
only shows the folder picker when none of those exists. It finds the server and
battle-server-manager in the same places; the full archive ships all three.

Every per-game rule (certificate store, battle server, metadata isolation) is
the launcher's own (`launcher.ValidateMain`/`ValidateGame`), painted from
`State.General.Config.Issues`; the window does not keep a second table.

## The library

`go.mod` pins the published module and the workspace resolves the library from
`../..`, so a checkout builds with its sources, even uncommitted ones. Do not
add logic here that belongs in the library: downloads, verification, INI/toml
writing and validation all live there. When the library changes in a way a
standalone build needs, push the commit, pin its new pseudo-version with
`go get`, and regenerate the bindings.

## Bindings and the frontend

`frontend/bindings` is generated and committed. Regenerate it with:

```bash
wails3 generate bindings -clean=true -ts -i
```

The app imports the module's bindings from
`bindings/github.com/luskaner/ageServer/gui/config-assistant` and the library's
models from `bindings/github.com/luskaner/ageServer/config-assistant/...`.

The interface comes from `gui/frontend` (`@ageserver/ui`), resolved with the
Vite alias and deduped onto this app's `node_modules`. Use the kit's
components (`AppBrand`, `InfoBar`, `SettingCard`, `SwitchSettingCard`,
`PathPickerInput`, `ProgressLine`, `SectionHeading`, `WinUICheckbox`,
`LoadingOverlay`, `Root`) instead of new local surfaces. A kit change is a
change to all five apps: run `npx tsc --noEmit` and `npm run build` in every
`frontend/`.

## Checks

```bash
go vet ./...
cd frontend && npx tsc --noEmit && npm run build
```

The Go binary embeds `frontend/dist`, so build the frontend before compiling
the app.

## Live inspection

From this directory:

```bash
NODE_ENV=development WAILS_MCP=1 WAILS_MCP_PORT=9100 \
  wails3 dev -config ./build/config.yml -port 9244
```

The MCP endpoint is `http://127.0.0.1:9100/mcp`; `windows_list`, `js_eval`,
`dom_query`, `window_control` and `call_bound_method` drive the running window.
Captures from a review belong in `docs/ui/` (the repository excludes `docs/`).
The frontend is watched by Vite: edit `frontend/src` while the session runs,
but do not run `npm run build` against a live session (writing `frontend/dist`
reloads the window and loses form state).

## Ports

- Vite: **9244** (9245–9248 are the other windows).
- MCP: **9100** (9098 launcher, 9099 server config, 9101 manager).

## Edges a live pass found

- The welcome page's Start button sits above the legal notice: at 1000×700 the
  page overflows and the primary action must stay visible without scrolling.
- The Games page's "Scan again" is the only action above the list; the list
  itself is the picker, so a selected game is marked with the accent border.
- The requirements page clears its progress bars after a download: a full bar
  next to "not downloaded" would read as a successful run.
