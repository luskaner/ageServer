# Configurator notes

- One load is one document: either `config.toml` (kind `main`) or one
  `config.<game>.toml` (kind `game`). Their forms are separate DTOs; never expose
  `launcher.Configuration` to Wails/TypeScript.
- The loader is `launcher.ReadDocument`, not `launcher.LoadConfig`: it applies
  defaults, the main file and the game file, and reads no environment variables
  or flags. A transient shell variable must never become permanent configuration.
- A new document starts from `resources/config.toml` or
  `resources/config.game.toml`, so its comments survive the first save.
- Saving compares the submitted form with the initial one and writes only changed
  keys through `launcher.SaveDocument` (`common/tomledit` underneath). Unknown
  keys, comments, ordering and untouched values stay byte-for-byte. A second save
  with no edits is a no-op.
- `Server.Games` is removed when cleared, restoring "serve the launched game".
  Other empty lists are written as `[]`.
- Validation is Go-only: the window calls `ValidateMain`/`ValidateGame` for live
  feedback and the save methods validate again. Warnings do not block; a TOML
  syntax error prevents opening the editor.
- `ValidateGame` receives the sibling `config.toml` path so `Server.Games` and
  other cross-document rules are checked against the real main document.
- The announce-port range is enforced by `ValidateAnnouncePorts`, called from
  `session.Run` as well: the run stores ports as `uint16`, so `70000` would
  otherwise wrap.
- Runtime checks (files, elevation, server probes, installed game) stay in
  `session.Run`; they are not validation rules.
- The development binary is `launcher-config-gui`; `launcher-config` is the
  internal helper. The release destination is the archive-root `config`.
