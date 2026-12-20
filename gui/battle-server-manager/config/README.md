# Battle Server Manager Configurator

A small Wails application for editing the per-game
`config.<game>.toml` files read by `battle-server-manager`. It is the GUI
counterpart of the manager's CLI; it does not start or replace the manager.

## Requirements

| Platform | Requirement |
| --- | --- |
| Windows | Windows 10 or later with WebView2. The binary is also built for the Windows 7 target of the manager archive, on x86-64 and on x86-32 (the win7/win10 32-bit archives); there the last supported WebView2 Runtime is 109.0.1518.140, which the [Evergreen Bootstrapper](https://go.microsoft.com/fwlink/p/?LinkId=2124703) installs automatically. |
| Linux | GTK 3 and WebKit2GTK 4.1. The manager CLI itself stays dependency-free. The editor binary is built for 64-bit platforms only, so the 32-bit Linux manager archives (x86-32, ARMv5 and ARMv6) ship only the CLI. |
| macOS | macOS 13 or later. Builds are not signed or notarized; the editor binary is 64-bit only (Intel and Apple Silicon). |

## Using it

The archives place `battle-server-config` next to `battle-server-manager` and
its `resources/` folder. Run it from there. On the start screen, each game has a
card:

- **Edit configuration** opens `resources/config.<game>.toml` if it exists.
- **Create configuration** starts from the template embedded in the application.
  The template is the manager's own, with `Executable.Path` set to `auto`; its
  comments are kept in the new file.
- **Open file…** opens a conventional `config.<game>.toml` elsewhere.

A `config.<game>.toml` dropped on the window opens as well. You can also pass a
path on the command line, which makes "Open with" and shortcuts work:

```text
battle-server-config path/to/config.age2.toml
```

The editor is split into Identity, Network, Certificates, Executable and Ports,
matching the manager's model. Every string setting can stay automatic (`auto`)
or be set manually. The automatic value is explained in the row; the file keeps
`auto`, so the manager resolves it at runtime.

Ports use `0` to let the manager choose a free port. The out-of-band port is
omitted for Age of Empires: DE, where the manager ignores it. Extra arguments
are edited one entry at a time and can be reordered; arguments owned by the
manager produce a warning rather than being silently removed.

Validation is done in Go. Errors block **Save**; warnings do not. Region and name
uniqueness and port availability depend on the running servers and are checked
by the manager when it starts, not by this editor.

## Saving

**Save** writes the document through a temporary file and a rename, keeping its
comments, unknown keys, ordering and line endings. If the file changed on disk
after it was opened, the editor asks before overwriting it. **Save as…** writes
to another path, and **Reload from disk** re-reads the current file. Closing
with unsaved changes asks whether to save, discard or cancel.

## Development

```bash
cd gui/battle-server-manager/config/frontend
npm install

cd ..
NODE_ENV=development WAILS_MCP=1 WAILS_MCP_PORT=9101 \
  wails3 dev -config ./build/config.yml -port 9248
```

The Go binary embeds `frontend/dist`, so a production build needs the frontend
first:

```bash
cd frontend && npm run build
cd .. && go build ./...
```

The shared interface kit is `gui/frontend`; this app only adds its editor
sections and its small CSS overrides. See `AGENTS.md` for the document and
validation invariants.
