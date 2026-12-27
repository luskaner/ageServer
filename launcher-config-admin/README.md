# Launcher Config Admin

This executable makes and revert configuration changes which require admin privileges and is executed by `config`:

- Hosts file.
- Install of a self-signed certificate for the local Pc.

It is not meant to be run directly, only via `config`.
Resides in `bin` subdirectory.

## Hosts recovery

A standalone revert may run after an interrupted session. When a backup
exists, a clean, nonempty hosts file is left intact. The helper checks the
actual backup for AgeServer entries before restoring it. Matching only after
stripping those entries is insufficient. A stale or unrelated backup is kept
and the helper removes owned entries from the live file in place.

If the live file is missing or truncated and the backup cannot be validated,
the helper reports a recovery error and preserves the backup for inspection.
Only a successful restore from a validated backup consumes that backup.

## Command Line

CLI is available. You can see the available options with
`config-admin -h`.

## Exit Codes

* [Base codes](../common/errors.go).
* [Launcher shared codes](../launcher-common/errors.go).
* [Own codes](internal/errors.go).
