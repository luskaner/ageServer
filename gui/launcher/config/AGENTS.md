# Configurator notes

- One load is one document: either `config.toml` (kind `main`) or one
  `config.<game>.toml` (kind `game`). Their forms are separate DTOs; never expose
  `launcher.Configuration` to Wails/TypeScript.
- The loader is `launcher.ReadDocument`, not `launcher.LoadConfig`: it applies
  defaults, the main file and the game file, and reads no environment variables
  or flags. A transient shell variable must never become permanent configuration.
- File names are only hints. The conventional `config.<game>.toml` opens
  directly; any other name opens a game picker, and `OpenPathAsGame` loads the
  file as the selected game. The document keeps its path, and `SaveGame` carries
  the game explicitly instead of requiring the conventional name. The same
  applies to save-as: a renamed game document stays a game document.
- A new document starts from `resources/config.toml` or
  `resources/config.game.toml` when they are there, so its comments survive the
  first save. A template is not required: `launcher.TemplateDocument` writes the
  document from the built-in defaults when no template file is found, so
  creating a configuration never depends on an installation detail.
- Saving compares the submitted form with the initial one and writes only changed
  keys through `launcher.SaveDocument` (`common/tomledit` underneath). Unknown
  keys, comments, ordering and untouched values stay byte-for-byte. A second save
  with no edits is a no-op.
- `Server.Games` is removed when cleared, restoring "serve the launched game".
  Other empty lists are written as `[]`.
- `common/game.Info.HasCertificateStore` is the capability that decides whether
  a game document exposes `Client.Path` and `Config.Certificate.CanTrustInGame`.
  AoE I: DE and AoE IV: AE have none, so those settings and their section are
  omitted rather than shown disabled; the other games inherit the global value
  and can override it per document. Any setting that does not apply to the game
  being edited is omitted, not rendered read-only.
- A game document uses the same one-section-at-a-time rail as the global one:
  Commands, Game client, Certificates and Isolation. The cards stay mounted and
  use `hidden`, so moving between sections never discards edits.
- The global rail is General, Server, Announcement, Server programs and Battle
  server manager. **Announcement** is the hybrid page: its **Send** group holds
  `Config.CanBroadcastBattleServer`, and its **Listen** group holds
  `Server.AnnouncePorts` and `Server.AnnounceMulticastGroups`.
- A setting whose values are `auto`, `true`, `false` or `required` shows them as
  Automatic, Yes, No and As required through the shared `ChoiceSelect`; the
  document keeps the stored value untouched.
- A path or executable uses the shared `AutoManualCard` with
  `switchOn="custom"`: the switch on means Custom, and the value plus its native
  picker sit in the collapsible the row opens. The row title never holds the
  Automatic/Custom control. Settings use the shared `SettingCard` with a
  monochrome icon per key (`FIELD_ICONS`), so the row, its icon column and its
  inline error/warning read as in the server configurator.
- The header menu is the server configurator's: only **Save as…**, and only for
  a document that already exists. Reload, Open folder and New global
  configuration are not offered.
- The game name is already the window title, so the sidebar lists only the
  game's sections; the page header names the section, so page content never
  repeats its title. The header is the shared one: `AppBrand` over the rail,
  `.app-page-title` (20 px, 650) and a dimmed one-line subtitle. The footer names
  the document by its base name, with the full path in the tooltip.
- Reading or writing a document runs under the shared `LoadingOverlay`, which
  blocks the window while Go works. The document already carries Go's
  validation, so the first live validation pass after a load or save is skipped.
- Validation is Go-only: the window calls `ValidateMain`/`ValidateGame` for live
  feedback and the save methods validate again. Warnings do not block; a TOML
  syntax error prevents opening the editor. The summary above the page is the
  shared `IssueSummary`: it lists every issue with its setting title and message,
  and selecting one opens the section and highlights the row; a warning count is
  never shown alone.
- A dropped `config.<game>.toml` is matched against the catalog Go loaded. The
  drop listener reads that catalog through a ref, so a file dropped before
  `Games()` resolves still opens as its game instead of asking for it.
- `ValidateGame` receives the sibling `config.toml` path so `Server.Games` and
  other cross-document rules are checked against the real main document.
- The announce-port range is enforced by `ValidateAnnouncePorts`, called from
  `session.Run` as well: the run stores ports as `uint16`, so `70000` would
  otherwise wrap.
- Runtime checks (files, elevation, server probes, installed game) stay in
  `session.Run`; they are not validation rules.
- The development binary is `launcher-config-gui`; `launcher-config` is the
  internal helper. The release destination is the archive-root `config`.

## Visual verification

UI changes are reviewed in the real window, not only with `tsc` and Go tests.
Start the development window with the MCP server from this directory:

```powershell
$env:NODE_ENV='development'
$env:WAILS_MCP='1'
$env:WAILS_MCP_PORT='9100'
wails3 dev -config ./build/config.yml -port 9247
```

The stateless JSON-RPC endpoint is `http://127.0.0.1:9100/mcp`; a call is:

```json
{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"js_eval","arguments":{"js":"return document.title"}}}
```

`windows_list`, `window_control`, `js_eval`, `dom_html`, `dom_query`,
`screenshot_dom`, `mouse_*`, `keyboard_*`, `emit_event`, `wait_for_event` and
`call_bound_method` drive it. `screenshot_dom` is only a structural DOM
outline: capture real pixels from the OS window (on Windows, GDI
`CopyFromScreen` over the client rect) and inspect those.

A pass covers the load screen (default file absent and present), the global
editor, a game document including an inherited value, warnings versus blocking
errors (Save disabled), the dirty marker, Save and Save as, and the
Save/Discard/Cancel close guard. Load a file through `emit_event`
`files-dropped` with `{ "files": ["C:\\path\\config.toml"] }` to exercise
the real drag-and-drop path; use `mouse_click` with a CSS selector for anything
below the fold and `keyboard_type` for real input. Check the default and minimum
window sizes. Keep the captures with the review notes under `docs/ui/` (excluded
from git) and fix what they expose before committing. Do not run
`npm run build` while the dev session is open: it rewrites `frontend/dist` and
can reload the form.
