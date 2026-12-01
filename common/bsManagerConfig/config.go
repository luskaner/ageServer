// Package bsManagerConfig is the configuration contract shared by the battle
// server manager and its editor. The manager reads it with koanf and the editor
// reads and writes the same TOML document, so defaults and reserved flags live
// here instead of being copied into either side.
package bsManagerConfig

import "strings"

// Auto is the value that asks the manager to resolve a setting at start.
const Auto = "auto"

// Flags the manager already passes to the battle server. A value of
// Executable.ExtraArgs cannot repeat one of them: the executor appends its own
// arguments last, so the extra copy would be ambiguous.
const (
	FlagRegion             = "-region"
	FlagName               = "-name"
	FlagPublicPort         = "-publicPort"
	FlagRelayBroadcastPort = "-relaybroadcastPort"
	FlagSimulationPeriod   = "-simulationPeriod"
	FlagBsPort             = "-bsPort"
	FlagWebSocketPort      = "-webSocketPort"
	FlagSSLCert            = "-sslCert"
	FlagSSLKey             = "-sslKey"
	FlagOutOfBandPort      = "-outOfBandPort"
)

// OwnedFlags is every flag the executor adds on its own. The editor warns when
// ExtraArgs contains one of them.
var OwnedFlags = []string{
	FlagRegion,
	FlagName,
	FlagPublicPort,
	FlagRelayBroadcastPort,
	FlagSimulationPeriod,
	FlagBsPort,
	FlagWebSocketPort,
	FlagSSLCert,
	FlagSSLKey,
	FlagOutOfBandPort,
}

// Executable is the battle server program and the arguments added to it.
type Executable struct {
	Path      string   `json:"path"`
	ExtraArgs []string `json:"extraArgs"`
}

// Ports are the three ports the battle server may listen on. Zero asks the
// manager for a free port.
type Ports struct {
	Bs        int `json:"bs"`
	WebSocket int `json:"webSocket"`
	OutOfBand int `json:"outOfBand"`
}

// Configuration is one per-game battle-server-manager document.
type Configuration struct {
	Region     string     `json:"region"`
	Name       string     `json:"name"`
	Host       string     `json:"host"`
	CertsPath  string     `json:"certsPath"`
	Executable Executable `json:"executable"`
	Ports      Ports      `json:"ports"`
}

// Defaults returns the values the manager applies when a key is absent.
func Defaults() Configuration {
	return Configuration{
		Region:    Auto,
		Name:      Auto,
		Host:      Auto,
		CertsPath: Auto,
		Executable: Executable{
			Path:      Auto,
			ExtraArgs: []string{},
		},
	}
}

// Normalize fills the one value koanf cannot leave unset in the editor: a
// missing ExtraArgs list is an empty list, not null.
func (c *Configuration) Normalize() {
	if c.Executable.ExtraArgs == nil {
		c.Executable.ExtraArgs = []string{}
	}
}

// IsOwnedFlag reports whether arg is one of the manager-owned flags, either as
// `-flag` or as `-flag=value`. The name is returned for the warning.
func IsOwnedFlag(arg string) (string, bool) {
	name := arg
	if equals := strings.IndexByte(name, '='); equals >= 0 {
		name = name[:equals]
	}
	for _, owned := range OwnedFlags {
		if name == owned {
			return owned, true
		}
	}
	return "", false
}
