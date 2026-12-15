### System requirements

- OS requirements correspond to the server/launcher ones. Cross-compilation works on all systems out-the-box.
- Go 1.27:
    * Officially from https://go.dev/dl/ if not running Windows or is 10 and higher (or equivalent).
    * Unofficially from either [thongtech/go-legacy-win7](https://github.com/thongtech/go-legacy-win7) or [XTLS/go-win7](https://github.com/XTLS/go-win7) if running Windows
      7-8.X (or equivalent). Regardless if you install the official version, you need to install this one too for
      release.
- [Git](https://git-scm.com/downloads), with the latest supported for Windows 7-8 being v2.46.2.
- [Task](https://taskfile.dev/installation/).
- [GoReleaser](https://goreleaser.com/).
- [Node.js](https://nodejs.org/) 22+ (for Wails GUI frontend build).

### Setup

Copy `.env.example` to `.env` and set:

* ```GPG_FINGERPRINT``` to the fingerprint of the key. Required only for `task release`.
* ```GOROOT_LEGACY``` to the legacy go installation path. Required for `task build` and
  `task release`.

### Tools

Helper tools live in `tools/scripts/cmd` (one directory per tool) and are registered as `tool`
directives in `tools/scripts/go.mod`. There is no manual build step: `go` compiles and caches them
automatically.

Run any of them from the repository root:

```
go tool <name> [args]
```

Available tools: `copyBattleServerManagerResources`, `copyLauncherResources`, `copyServerResources`,
`createGameMockCA`, `createGameStructure`, `createServerResourcesFolder`, `generateGoreleaserConfig`.

List them with `go list tool`. They are normally invoked through `task`
(e.g. `task debug:prepare-server` or `task tools:run PROGRAM=createGameMockCA ARGS=age2`).

### GUI Configuration Application (Wails v3)

`gui/server/config` contains a Wails v3 (Go + React) application for editing the server's `config.toml`; `gui/launcher/main` and `gui/launcher/config` are the launcher window and its editor; `gui/battle-server-manager/config` edits the manager's per-game `config.<game>.toml` files; `gui/config-assistant` is the window of the configuration assistant.

**Development:**
```bash
cd gui/server/config
# Set NODE_ENV=development first (required for dev dependencies)
export NODE_ENV=development
wails3 dev -config ./build/config.yml -port 9245
```

**Build (production):**
```bash
cd gui/server/config
task build
# Or manually:
# 1. npm run build in frontend/
# 2. go build with -tags production
```

**Requirements:**
- Node.js 22+
- Go 1.27+
- Wails v3 CLI: `go install github.com/wailsapp/wails/v3/cmd/wails3@latest`

The frontend is in `gui/server/config/frontend/` (React + TypeScript + Vite).
The Go entry point is `gui/server/config/main.go` which embeds `frontend/dist` via `//go:embed all:frontend/dist`.

Windows builds need no C toolchain: Wails is pure Go there, including the 386 and
Windows 7 targets of the fork. Linux and macOS builds normally use cgo
(GTK3/WebKit2GTK and Cocoa); v3.1.0 also ships an experimental CGO-free backend
behind the `purego` tag (`go vet -tags purego ./...`), which is what CI checks on
Ubuntu. The launcher archive uses that backend for its Linux and macOS builds so
the release runner can cross-compile them; `wails3 build` on those systems still
uses cgo by default.

The interface components and the theme are shared with the other Wails
applications through `gui/frontend`, a source-only kit (no `package.json`) that
each app resolves with a Vite alias. Every app keeps its own `package.json` and
`package-lock.json`.

### GUI Launcher Application (Wails v3)

`gui/launcher/main` is the launcher. It performs the session through
`launcher-common/launcher/session` — the code the console binary used to run —
and it is what the archives ship as `launcher.exe` and `launcher`. It also owns
the launcher's resources (`resources/config.toml`, `config.game.toml`, the
`start_*.bat`/`start_*.sh` scripts and `docs/README.md`), which used to live in
the removed `launcher/` module.

**Development:**

```bash
cd gui/launcher/main
# Set NODE_ENV=development first, as for the configurator.
export NODE_ENV=development
task dev:stage        # helpers, resources and a complete server into bin/
wails3 dev -config ./build/config.yml -port 9246
```

`task dev:stage` is required for a real launch: the development executable lives
in `bin/`, and `ChdirToExe` leaves the working directory there, where
`resources/`, the helpers and the server of the archive layout do not exist
otherwise. The staging reproduces the archive layout, including a complete
`bin/server/` (`resources/` and `bin/genCert`), because the certificate pair is
generated with the server's own `genCert`.

For live inspection, start it with the MCP server:

```powershell
$env:NODE_ENV='development'
$env:WAILS_MCP='1'
$env:WAILS_MCP_PORT='9098'
wails3 dev -config ./build/config.yml -port 9246
```

The same environment variables work with `wails3 build` and with the built
`launcher-gui.exe`.

**Release:** `task build -- --all` builds all Wails frontends and then GoReleaser
for every platform.
The window is the launcher archive's main binary, published as `launcher.exe` on
Windows (7+ x86-64, 10+ ARM64) and `launcher` on Linux (x86-64/ARM64) and macOS
(Intel/Apple Silicon). The Unix builds carry the `purego` tag and
`CGO_ENABLED=0`, and the Windows 7 build uses the legacy toolchain, as the GUI
configurator does.

### GUI Configuration Assistant (Wails v3)

`gui/config-assistant` is the window of the configuration assistant that
prepares the Goldberg emulator and the launcher's configuration. Its wizard
logic is the `config-assistant/` Go module in this repository; the app forwards
every call, turns the library's narration into Wails events and owns only the
folder picker and the file manager calls. The state machine, the verified
downloads and the emulator/launcher writers are library code and stay there.

The workspace resolves the library from `config-assistant/`, so builds use its
sources; the app also pins the published pseudo-version in its `go.mod`. To pin
another library commit, run
`go get github.com/luskaner/ageServer/config-assistant@<commit>` and regenerate
the bindings.

The library's templates are also the source of the companion's manual: with the
[ageServerLauncherCompanion](https://github.com/luskaner/ageServerLauncherCompanion)
checkout beside this one, `go generate ./...` in `config-assistant` rewrites the
fenced game blocks of its README, and `go test ./...` fails while it is out of
date. CI clones the companion into a temporary directory and points
`CONFIG_ASSISTANT_COMPANION` at it, so the same guard runs there.

```bash
cd gui/config-assistant
export NODE_ENV=development
wails3 dev -config ./build/config.yml -port 9244
```

For live inspection, add `WAILS_MCP=1` and `WAILS_MCP_PORT=9100` (the other
windows use 9098, 9099 and 9101). The frontend is built from `gui/frontend`,
like the other windows.

### Debug

It is recommended to use an IDE such as [GoLand](https://www.jetbrains.com/go/) (free for academia)
or [Visual Studio Code](https://code.visualstudio.com/) (free) with
the [Go extension](https://marketplace.visualstudio.com/items?itemName=golang.go).

Depending on the module you want to debug, you will need to run the corresponding task **before**:

- server: ```task debug:prepare-server```
    - genCert: ```task debug:prepare-server-genCert```
- launcher: ```task debug:prepare-launcher```
    - config: ```task debug:build-config```
    - config-admin-agent: ```task debug:build-config-admin-agent```
    - agent: ```task debug:build-launcher-agent```
- battle-server-manager: ```task debug:prepare-battle-server-manager```

### Build

1. Make sure you have CGO disabled with ```go env -w CGO_ENABLED=0```
2. Run ```task build``` to build for the current platform only.

To build binaries for all supported platforms, add `--all`:
```task build -- --all```. On Windows, this includes Windows 7-compatible binaries (requires GOROOT_LEGACY)
and Windows 10+ binaries (amd64, arm64).

**What `task build` does:**
1. Generates the GoReleaser config for the flags it got (`generateGoreleaserConfig`)
2. Builds the frontends the selected archives ship (`prepare-frontends`: `npm ci && npm run build` in each needed app, the same step CI runs; it needs Node, not the wails3 CLI). An archive selection that ships no frontend for this host — `server` alone on Linux or macOS — skips this step entirely
3. Runs GoReleaser for single target (`goreleaser build --clean --snapshot --single-target`),
   without `--single-target` when `--all` is given

### Release

1. Install [gpg2](https://docs.releng.linuxfoundation.org/en/latest/gpg.html) if needed.
2. Create a new sign-only GPG key pair (*RSA 4096-bit*) with a passphrase.
3. Make sure you have CGO disabled with ```go env -w CGO_ENABLED=0```
4. Create a signed tag: `git tag -s vX.Y.Z -m "vX.Y.Z"`
5. Push the tag: `git push origin vX.Y.Z`
6. Finally run ```task release -- --all``` (or let GitHub Actions handle it on tag push)

*Note: You will also need a local tag in semantic form like vX.Y.Z*

**What `task release` does:**
1. Generates the GoReleaser config for the flags it got (`generateGoreleaserConfig`)
2. Builds the frontends the selected archives ship (`prepare-frontends`)
3. Runs GoReleaser release (`goreleaser release --clean --snapshot --fail-fast`)

`build`, `release` and `release-no-sign` take the same arguments, and without
them they build only for this PC (current OS and architecture), as `task build`
does. Add `--all` for every platform, as the tag workflow does:
`task release -- --all`. Add `--optimized` instead for this PC with the best
instruction set its CPU supports: `task release-no-sign -- --optimized,server`.
The tool reads the CPU features (GOAMD64 v1-v4 on amd64; GOARM64 v8.0/v8.1 and
the crypto extensions on arm64). `--optimized` and `--all` contradict each other
and are rejected together. Detection exists for amd64 and for arm64 on Linux and
macOS; other architectures reject the flag. The archive name ends in the
instruction set, e.g. `..._win10_x86-64-v3.zip`. Add `--no-gui` to leave the
graphical applications out — the server and battle-server configurators,
the launcher window and its configurator, and their manuals; on every
platform where they work they ship by default. It also skips their
frontends, so it needs no Node:
`task release-no-sign -- --optimized,server,--no-gui`.

To release only some archives and skip signing, run `task release-no-sign` with
their names separated by commas: `task release-no-sign server,launcher`. With
`--all` it is `task release-no-sign -- --all,server`. The valid names are
`server`, `battle-server-manager`, `launcher` and `full`. Without names the task
releases every archive. The task generates its GoReleaser configuration with only
the selected archives.

### GitHub Actions CI/CD

The `.github/workflows/releaser.yml` workflow triggers on tag push (`v*.*.*`):
1. Sets up Go 1.27
2. Sets up Node.js and builds all Wails frontends (`npm ci && npm run build` in each app's `frontend/`)
3. Downloads the legacy Go toolchain for Windows 7 compatibility
4. Generates GoReleaser config with `generateGoreleaserConfig --all`
5. Runs GoReleaser v2 with `release --fail-fast`

The GoReleaser config is generated by `tools/scripts/cmd/generateGoreleaserConfig` which creates `.goreleaser.yaml` with:
- Multi-platform builds (Linux x86_64/ARM64/ARM/386, Windows x86_64/ARM64/386, macOS x86_64/ARM64)
- Windows 7 (win7) and Windows 10+ (win10/win11) variants
- Archives: server, battle-server-manager, launcher, full (merged)
- GUI config binary placed at root of server archive and at `server/` in full archive
- GUI launcher binary placed at the root of the launcher and full archives, under the archive's own name (`launcher.exe`)
- `battle-server-config` placed at the root of the battle-server-manager archive and under `battle-server-manager/` in the full archive
- config-helper binaries included in Windows archives

### Project Structure (key modules)

```
server/                    # Main server binary
server-genCert/            # Certificate generation tool
launcher/                  # Game launcher
launcher-agent/            # Launcher background agent
launcher-config/           # Launcher configuration CLI
launcher-config-admin/     # Admin config tool
launcher-config-admin-agent/ # Admin agent
battle-server-manager/     # Battle server manager
battle-server-broadcast/   # Broadcast service
config-helper/             # Cross-platform config helper
gui/server/config/         # Wails GUI config editor (Go + React)
gui/launcher/main/         # Wails GUI launcher (Go + React)
gui/launcher/config/       # Wails GUI launcher config editor (Go + React)
gui/battle-server-manager/config/ # Wails GUI manager config editor (Go + React)
gui/frontend/              # Shared React kit of the Wails apps (source only)
gui/common/                # Shared Wails Go glue (appearance, backdrop)
tools/scripts/             # Build/release automation tools
common/                    # Shared Go packages
```