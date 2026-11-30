module github.com/luskaner/ageServer/gui/launcher

go 1.27.4

require (
	github.com/deckarep/golang-set/v3 v3.0.0
	github.com/ebitengine/purego v0.11.3
	github.com/godbus/dbus/v5 v5.2.4
	github.com/spf13/pflag v1.0.9
	github.com/wailsapp/wails/v3 v3.1.0
)

replace github.com/wailsapp/wails/v3 => github.com/luskaner/wails/v3 v3.1.0
