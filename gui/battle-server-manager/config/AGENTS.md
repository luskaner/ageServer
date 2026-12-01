# Battle server manager configurator notes

- One document is one `config.<game>.toml` from `common/game.Catalog`. The
  window loads `resources/config.<game>.toml` relative to the executable first,
  then `config.<game>.toml`; it never discovers files from the caller's working
  directory. `common.ChdirToExe` runs before the service is created.
- `common/bsManagerConfig` is the shared model: the manager's `Configuration`,
  `Executable`, `Ports`, defaults and owned flags live there. `battle-server-manager/internal`
  aliases the types, so changing the shared package changes both applications.
- The editor does not write TOML by hand. `common/tomledit` finds the known keys,
  including inside `[Executable]` and `[Ports]`, replaces only their values and
  preserves comments, unknown keys, ordering and CRLF. A second save with no
  changes is a no-op.
- `resources/config.game.toml` is an embedded copy of the manager's template,
  because `go:embed` cannot cross module boundaries. `configuration_test.go`
  fails when the copies drift. A new document uses `Path = 'auto'`, not the
  template's example machine path.
- The backend validates every document before writing. Errors (empty values,
  port range, duplicate static ports, malformed arguments) block saving; missing
  executable/certificate paths and manager-owned arguments are warnings. Filesystem checks are skipped for empty values, which already have a
  blocking error. `Save` compares the submitted content with the opened base and
  requires `force` after an external change.
- `ConfigService.OpenPath` accepts only conventional `config.<game>.toml` names.
  `OpenPathAsGame` exists for a file whose name does not identify its game; a
  drop or open flow that offers a game picker must keep that path and pass the
  chosen game explicitly.
- The window title includes the game. Identity, Network, Certificates,
  Executable and Ports are the same one-page-at-a-time rail as the other
  configurators. `OutOfBand` is omitted for `age1`, where the manager ignores
  it; the validator does not report a warning for a setting the editor does not
  show.
- `AutoManualCard` keeps its last manual value while it is mounted. Every card
  needs a stable, field-specific React `key`: without it, moving from Region to
  Certificates reuses the component state and leaks the previous value.
- `AutoManualCard`, `PathPickerInput`, `SettingCard`, `IssueSummary`,
  `LoadingOverlay`, `AppBrand` and the WinUI nav styles come from
  `gui/frontend`. Do not fork them here; a change to the kit is a change to all
  four Wails apps.
- The save menu offers Save as… for every document and Reload from disk only for
  an existing document. Opening another file and reloading go through the same
  unsaved-changes guard as closing. A drop uses the same guard and opens the
  first dropped path.
- This is a configuration editor, not a launcher. "Save and start" is out of
  scope; the manager remains a separate CLI.

## Visual verification

The development window uses port 9248 for Vite and 9101 for MCP:

```powershell
$env:NODE_ENV='development'
$env:WAILS_MCP='1'
$env:WAILS_MCP_PORT='9101'
wails3 dev -config ./build/config.yml -port 9248
```

Drive the real window through `http://127.0.0.1:9101/mcp`; `screenshot_dom` is
only a structural outline, so capture real pixels from the OS window. Review the
load screen (missing and existing files), all five editor sections, a blocking
error (Save disabled), a warning, dirty state, save and reload, the discard
dialog and the close guard. Check the default and minimum window sizes and fix
what the captures expose before committing. Do not run `npm run build` while the
dev session is open: it rewrites `frontend/dist` and can reload the form.
