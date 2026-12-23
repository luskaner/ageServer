module github.com/luskaner/ageServer/gui/launcher

go 1.27.5

require (
	github.com/deckarep/golang-set/v3 v3.0.0
	github.com/ebitengine/purego v0.11.3
	github.com/godbus/dbus/v5 v5.2.4
	github.com/spf13/pflag v1.1.0
	github.com/wailsapp/wails/v3 v3.1.0
)

require (
	github.com/coder/websocket v1.8.15 // indirect
	github.com/go-ole/go-ole v1.3.0 // indirect
	github.com/stretchr/testify v1.12.1 // indirect
	go.yaml.in/yaml/v3 v3.0.6 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/term v0.49.0 // indirect
)

replace github.com/wailsapp/wails/v3 => github.com/luskaner/wails/v3 v3.1.0
