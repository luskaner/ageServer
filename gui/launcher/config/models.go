package main

import (
	"github.com/luskaner/ageServer/launcher-common/launcher"
)

// Document is one loaded launcher configuration: the global config.toml or one
// per-game config.<game>.toml. Exactly one of Main and Game is set.
type Document struct {
	Path string `json:"path"`
	// MainPath is the global config.toml this document belongs to (the same
	// file for a global document).
	MainPath string `json:"mainPath"`
	// Kind is "main" for config.toml and "game" for a per-game document. A
	// renamed per-game file keeps its game once the user has chosen it on load.
	Kind string `json:"kind"`
	// Game is the game a "game" document belongs to (empty for "main").
	Game string `json:"game"`
	// SuggestedName is the file name the document proposes when saved.
	SuggestedName string `json:"suggestedName"`
	// New reports a document that is not on disk yet.
	New bool `json:"new"`
	// Main is the global form; GameForm is the per-game form.
	Main             *MainForm                  `json:"main,omitempty"`
	GameForm         *GameForm                  `json:"gameForm,omitempty"`
	Sources          map[string]string          `json:"sources"`
	ValidationErrors []launcher.ValidationError `json:"validationErrors"`
}

// MainForm is the editable shape of config.toml. It deliberately does not reuse
// launcher.Configuration: its squashed Executable fields would collide in JSON
// with Client.Executable.
type MainForm struct {
	Config              MainConfigForm          `json:"config"`
	Certificate         CertificateForm         `json:"certificate"`
	Server              MainServerForm          `json:"server"`
	Api                 ApiForm                 `json:"api"`
	BattleServerManager BattleServerManagerForm `json:"battleServerManager"`
}

type MainConfigForm struct {
	CanAddHost               bool   `json:"canAddHost"`
	CanBroadcastBattleServer string `json:"canBroadcastBattleServer"`
	Log                      bool   `json:"log"`
	CanUseInternet           bool   `json:"canUseInternet"`
}

type CertificateForm struct {
	CanTrustInPc   string `json:"canTrustInPc"`
	CanTrustInGame bool   `json:"canTrustInGame"`
}

type MainServerForm struct {
	Start                    string   `json:"start"`
	Stop                     string   `json:"stop"`
	SingleAutoSelect         bool     `json:"singleAutoSelect"`
	StartWithoutConfirmation bool     `json:"startWithoutConfirmation"`
	Executable               string   `json:"executable"`
	ExecutableArgs           []string `json:"executableArgs"`
	Games                    []string `json:"games"`
	Host                     string   `json:"host"`
	AnnouncePorts            []int    `json:"announcePorts"`
	AnnounceMulticastGroups  []string `json:"announceMulticastGroups"`
}

type ApiForm struct {
	Host string `json:"host"`
}

type BattleServerManagerForm struct {
	Run            string   `json:"run"`
	Executable     string   `json:"executable"`
	ExecutableArgs []string `json:"executableArgs"`
}

// GameForm is the editable shape of one config.<game>.toml.
type GameForm struct {
	SetupCommand  []string            `json:"setupCommand"`
	RevertCommand []string            `json:"revertCommand"`
	Client        GameClientForm      `json:"client"`
	Isolation     IsolationForm       `json:"isolation"`
	Certificate   GameCertificateForm `json:"certificate"`
}

// GameCertificateForm is the per-game override of the certificate settings.
// CanTrustInPc is a machine setting and stays global; only the game's own
// certificate store can differ between titles.
type GameCertificateForm struct {
	CanTrustInGame bool `json:"canTrustInGame"`
}

type GameClientForm struct {
	Executable     string   `json:"executable"`
	ExecutableArgs []string `json:"executableArgs"`
	Path           string   `json:"path"`
}

type IsolationForm struct {
	Metadata string `json:"metadata"`
	Profiles string `json:"profiles"`
	Path     string `json:"path"`
}

func mainFormOf(configuration *launcher.Configuration) MainForm {
	return MainForm{
		Config: MainConfigForm{
			CanAddHost:               configuration.Config.CanAddHost,
			CanBroadcastBattleServer: configuration.Config.CanBroadcastBattleServer,
			Log:                      configuration.Config.Log,
			CanUseInternet:           configuration.Config.CanUseInternet,
		},
		Certificate: CertificateForm{
			CanTrustInPc:   configuration.Config.Certificate.CanTrustInPc,
			CanTrustInGame: configuration.Config.Certificate.CanTrustInGame,
		},
		Server: MainServerForm{
			Start:                    configuration.Server.Start,
			Stop:                     configuration.Server.Stop,
			SingleAutoSelect:         configuration.Server.SingleAutoSelect,
			StartWithoutConfirmation: configuration.Server.StartWithoutConfirmation,
			Executable:               configuration.Server.Executable.Path,
			ExecutableArgs:           append([]string(nil), configuration.Server.Executable.Args...),
			Games:                    append([]string(nil), configuration.Server.Games...),
			Host:                     configuration.Server.Host,
			AnnouncePorts:            append([]int(nil), configuration.Server.AnnouncePorts...),
			AnnounceMulticastGroups:  append([]string(nil), configuration.Server.AnnounceMulticastGroups...),
		},
		Api: ApiForm{Host: configuration.Server.Api.Host},
		BattleServerManager: BattleServerManagerForm{
			Run:            configuration.Server.BattleServerManager.Run,
			Executable:     configuration.Server.BattleServerManager.Executable.Path,
			ExecutableArgs: append([]string(nil), configuration.Server.BattleServerManager.Executable.Args...),
		},
	}
}

func (form MainForm) apply(configuration *launcher.Configuration) {
	configuration.Config.CanAddHost = form.Config.CanAddHost
	configuration.Config.CanBroadcastBattleServer = form.Config.CanBroadcastBattleServer
	configuration.Config.Log = form.Config.Log
	configuration.Config.CanUseInternet = form.Config.CanUseInternet
	configuration.Config.Certificate.CanTrustInPc = form.Certificate.CanTrustInPc
	configuration.Config.Certificate.CanTrustInGame = form.Certificate.CanTrustInGame
	configuration.Server.Start = form.Server.Start
	configuration.Server.Stop = form.Server.Stop
	configuration.Server.SingleAutoSelect = form.Server.SingleAutoSelect
	configuration.Server.StartWithoutConfirmation = form.Server.StartWithoutConfirmation
	configuration.Server.Executable.Path = form.Server.Executable
	configuration.Server.Executable.Args = append([]string(nil), form.Server.ExecutableArgs...)
	configuration.Server.Games = append([]string(nil), form.Server.Games...)
	configuration.Server.Host = form.Server.Host
	configuration.Server.AnnouncePorts = append([]int(nil), form.Server.AnnouncePorts...)
	configuration.Server.AnnounceMulticastGroups = append([]string(nil), form.Server.AnnounceMulticastGroups...)
	configuration.Server.Api.Host = form.Api.Host
	configuration.Server.BattleServerManager.Run = form.BattleServerManager.Run
	configuration.Server.BattleServerManager.Executable.Path = form.BattleServerManager.Executable
	configuration.Server.BattleServerManager.Executable.Args = append([]string(nil), form.BattleServerManager.ExecutableArgs...)
}

func gameFormOf(configuration *launcher.Configuration) GameForm {
	return GameForm{
		SetupCommand:  append([]string(nil), configuration.Config.SetupCommand...),
		RevertCommand: append([]string(nil), configuration.Config.RevertCommand...),
		Client: GameClientForm{
			Executable:     configuration.Client.Executable.Path,
			ExecutableArgs: append([]string(nil), configuration.Client.Executable.Args...),
			Path:           configuration.Client.Path,
		},
		Isolation: IsolationForm{
			Metadata: configuration.Client.Isolation.Metadata,
			Profiles: configuration.Client.Isolation.Profiles,
			Path:     configuration.Client.Isolation.Path,
		},
		Certificate: GameCertificateForm{
			CanTrustInGame: configuration.Config.Certificate.CanTrustInGame,
		},
	}
}

func (form GameForm) apply(configuration *launcher.Configuration) {
	configuration.Config.SetupCommand = append([]string(nil), form.SetupCommand...)
	configuration.Config.RevertCommand = append([]string(nil), form.RevertCommand...)
	configuration.Client.Executable.Path = form.Client.Executable
	configuration.Client.Executable.Args = append([]string(nil), form.Client.ExecutableArgs...)
	configuration.Client.Path = form.Client.Path
	configuration.Client.Isolation.Metadata = form.Isolation.Metadata
	configuration.Client.Isolation.Profiles = form.Isolation.Profiles
	configuration.Client.Isolation.Path = form.Isolation.Path
	configuration.Config.Certificate.CanTrustInGame = form.Certificate.CanTrustInGame
}
