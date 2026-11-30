# ageServer Launcher Configurator

A Wails v3 window that edits the launcher's configuration without a text editor:

- `config.toml` for the global settings (server, certificate, API, discovery);
- one `config.<game>.toml` at a time for commands, the game client, certificates
  and isolation.

It loads the same defaults and the same file overlay as `launcher.LoadConfig`, but
it reads **only files**: environment variables and command-line flags belong to a
run and must not be written back as configuration. Validation is done in Go, with
the same pure rules the launcher run applies. Comments, unknown keys, key order
and untouched values are preserved; a save writes only the keys whose value
changed, through a temporary file and a backup.

## Relation to `bin/config`

The archive carries two different programs whose names both contain `config`:

- `config` at the archive root (this window) edits the launcher configuration;
- `bin/config` (`launcher-config`) is the internal privileged helper the launcher
  invokes to change hosts and certificates. It is not this editor.

## Running and building

From this directory:

```bash
wails3 task dev          # Vite on 9247 plus the window
wails3 task build        # production frontend and binary
wails3 task run          # run the built binary
```

The Go binary embeds `frontend/dist`, so the frontend must be built before a plain
`go build`. The development binary is `launcher-config-gui`; the release
destination is `config` at the launcher archive root (and `launcher/config` in
the full archive).

The launcher opens the editor directly with `--config <config.toml>` and, for a
game document, `--game <id>`. A launcher failure can add `--highlight <field>`
to open the section that holds that setting and mark it; the field is a
configuration key such as `Server.Host` or `Client.Path`. All three flags are
optional; with no arguments the editor opens `resources/config.toml` or shows
its load screen.

## Files

- `main.go` — Wails application, window and file drop.
- `configservice.go` — document operations exposed to the window.
- `models.go` — JSON DTOs, kept separate from `launcher.Configuration` because its
  squashed `Executable` fields would collide in JSON.
- `systemservice.go` — accent colour, reveal and close.
- `frontend/` — React 19 + Mantine 9, using the shared `gui/frontend` kit.
- `../../../common/tomledit` — the shared comment-preserving TOML engine.
- `../../../launcher-common/launcher/config_document.go`, `config_write.go` and
  `config_validate.go` — the file-only loader, changed-key saver and rules.

## Checks

```bash
gofmt -l .
go build ./...
go vet ./...
go test ./... -count=1
cd frontend && npx tsc --noEmit && npm run build
GOOS=linux CGO_ENABLED=0 go vet -tags purego ./...
GOOS=darwin CGO_ENABLED=0 go vet -tags purego ./...
```
