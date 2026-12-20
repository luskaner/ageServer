# Battle-Server-Manager

The battle-server-manager is a tool that allows you to launch and stop Online-like Battle
Servers.

## Minimum system Requirements

- Windows without S edition/mode (recommended):
    - 7 on x86-64 (10 or higher recommended).
    - 7 on x86-32.
    - 10 on x86-32.
    - 11 on ARM.
- Linux with kernel 3.2 (5.10 or higher recommended):
    - x86-64 (recommended).
    - x86-32.
    - ARM64.
    - ARM32 (ARMv5/armel and ARMv6/armhf).
- macOS Ventura v13 (Sequoia v15 or higher recommended):
    - Intel (recommended).
    - Apple Silicon.

## Features

* Start a new Battle Server for a game.
* Stop (and clean up) one or more running Battle Servers for a given combination of region/game.
* Clean up non-running Battle Servers configurations for a given combination of region/game.

## Command Line

CLI is available. You can see the available commands and options by running
`battle-server-launcher -h`. Most options are mutually exclusive with the ones in configuration files.

## Configuration

The configuration options are available in the [
`config.game.toml`](resources/config.game.toml) files. The files contain comments
that
should help you understand the options.

## Exit Codes

* [Base codes](../common/errors.go).
* [Own codes](internal/errors.go).
