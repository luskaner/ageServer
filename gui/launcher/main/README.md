# ageServer launcher

The launcher, as a Wails v3 window: reads `config.toml`, finds or starts the
server, maps hosts, trusts the certificate, isolates the profile and starts the
game, reverting everything on exit. There is no console launcher; this module is
what the launcher and full archives ship as `launcher.exe` and `launcher`.

It ships for Windows 7+ on x86-64 (and ARM64 from Windows 10), Linux on
x86-64/ARM64 and macOS on Intel/Apple Silicon. Windows 7 uses the fork and its
legacy Go toolchain; Linux and macOS are built CGO-free with the Wails `purego`
backend, the same one `tests.yml` vets.

## Running it

The window accepts the launcher's flags on its command line:

```text
launcher.exe --config C:\path\config.toml --server 192.168.1.10
```

In development the binary is `bin/launcher-gui` (`launcher-gui.exe`), which is
what `wails3 build` and `wails3 task dev` produce; the release renames it.

`--help` shows the options in the window, and an argument that cannot be parsed
opens the window in its syntax state without launching anything. `-v/--version`
is not part of the shared flag set; the version is shown in the window. A valid
`--game` skips the game picker and opens that game's session directly.

The window has four steps. `Session` shows the effective configuration — the
files it read merged with the flags — without the settings that are already at
their default, and it launches on its own after ten seconds unless something is
touched there. `Result` closes the window after a successful launch; a failure
stays with its terminal open and offers what can still be done: the recovery of a
path the run could not find, the revert of the part of the machine the failure
names, and the way back to `Session`. The server is configured in `config.toml`;
when a launch is set to discover one and the LAN is empty, the window offers to
start a server of its own. The gear in the window header opens the separate
`config` window in the archive root (see
[`gui/launcher/config`](../config/README.md)): it offers the global configuration
and, once a game is selected, that game's configuration. `bin/config` is the
internal helper, not the editor.

## Development

```bash
cd gui/launcher/main
export NODE_ENV=development
wails3 task dev:stage    # helpers, resources and a complete server into bin/
wails3 dev -config ./build/config.yml -port 9246
```

The development port is 9246 (the config editor uses 9245), so both windows can
be open at once. For live inspection:

```powershell
$env:NODE_ENV='development'
$env:WAILS_MCP='1'
$env:WAILS_MCP_PORT='9098'
wails3 dev -config ./build/config.yml -port 9246
```

`task dev:stage` is not optional for a real launch: `ChdirToExe` leaves the
working directory in `bin/`, which only holds the archive layout once this task
has built it.

## Release

`task build -- --all` builds both Wails frontends and then GoReleaser for every
platform. The launcher and
full archives carry this window as `launcher.exe` (`launcher` on Linux and macOS),
at the root of the archive, with the helpers in `bin/` and the configuration,
scripts and docs the archive ships next to it (`resources/`, `start_*.bat`,
`docs/README.txt`).
