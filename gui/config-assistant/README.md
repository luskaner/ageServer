# ageServer Configuration Assistant

The window of the ageServer configuration assistant: the wizard that prepares
the Goldberg emulator and the ageServer launcher for a game installation.

The wizard itself — the state machine, the verified downloads, the emulator and
launcher writers, the user and DLC values — is the `config-assistant/` Go
module of this repository (`../..`). This module is only the window around
it: `service.go` forwards every call, turns the library's narration into Wails
events, and adds the two things only a window can do (the native folder picker
and opening a folder in the file manager).

The interface is built from the suite's shared kit in `gui/frontend`
(`@ageserver/ui`), like the server configurator, the launcher and the manager's
configurator. The window keeps the native Mica backdrop and the WinUI
navigation rail.

## Requirements

- Go 1.27+
- Node.js 22+
- Wails v3 CLI (`go install github.com/wailsapp/wails/v3/cmd/wails3@latest`)

## Development

```bash
cd gui/config-assistant
export NODE_ENV=development
wails3 dev -config ./build/config.yml -port 9244
```

The Vite server uses 9244 (the server configurator 9245, the launcher 9246, its
editor 9247 and the manager's 9248), so every window of the suite can be open
at once. For live inspection, `WAILS_MCP=1` and `WAILS_MCP_PORT=9100` expose the
Wails MCP server at `http://127.0.0.1:9100/mcp`.

## The library

The window imports `github.com/luskaner/ageServer/config-assistant`, the Go
module at `../..` in this repository. `go.mod` pins the published
pseudo-version and the workspace resolves the module from `config-assistant/`,
so a checkout builds with the library's sources, even uncommitted ones.

To pick up a library commit from elsewhere:

```bash
go get github.com/luskaner/ageServer/config-assistant@<commit>
wails3 generate bindings -clean=true -ts -i
```

The library commit must be pushed before the pin resolves.

## Build

```bash
cd gui/config-assistant
task build
```

The production build embeds `frontend/dist` and starts at `bin/config-assistant-gui`.
The frontend has its own commands (`npm run build`, `npx tsc --noEmit`) inside
`frontend/`.
