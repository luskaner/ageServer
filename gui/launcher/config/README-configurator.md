ageServer Launcher Configurator
===============================

`config` is the graphical editor for the launcher configuration. It edits
`resources/config.toml` (global settings) and one `resources/config.<game>.toml`
at a time (commands, game client, certificates and isolation). A per-game file
that has been renamed is still accepted: when its name does not identify the
game, the editor asks which game it belongs to and keeps the original path.
Games with a certificate store can override the global in-game certificate
trust; AoE I: DE
and AoE IV: AE have none and do not expose that setting.

Start it from this folder, or use the gear in the launcher window to open the
global configuration or the selected game's configuration directly. With no
arguments it opens `resources/config.toml` automatically when it exists;
otherwise use **Open default configuration**, **Browse** or **Create new
configuration**. A game document can also be opened from the game list. Drag a
`.toml` file onto the window to open it.

Saving preserves comments, unknown keys and the values you did not change. The
window validates in Go and refuses to save a document with errors; warnings are
shown but do not block.

`config` is not `bin/config`. The latter is the internal privileged helper the
launcher invokes to change the hosts file and certificates, and it should not be
run as an editor.
