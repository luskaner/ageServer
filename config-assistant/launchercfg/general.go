package launchercfg

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	agegame "github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/launcher-common/launcher"
)

// General is the launcher configuration as the wizard edits it: the global
// config.toml and the chosen game's document in one flat shape.
//
// It is flat because the wizard shows the effective values, not the files: a
// person decides when the server starts once, and which document that key lives
// in is a detail of the writer (launcher.SaveDocument) rather than a second
// model. The library, not the window, reads and writes the documents.
type General struct {
	// Path is the global document, and GamePath the chosen game's document.
	Path       string                     `json:"path"`
	GamePath   string                     `json:"gamePath"`
	Exists     bool                       `json:"exists"`
	GameExists bool                       `json:"gameExists"`
	Issues     []launcher.ValidationError `json:"issues"`

	// The per-game rules are the launcher's, not the window's: which
	// launchers this platform has, whether the game keeps a certificate
	// store, needs a battle server or has metadata to isolate. A window that
	// listed them itself would drift from the run it is configuring.
	ClientOptions        []string `json:"clientOptions"`
	HasCertificateStore  bool     `json:"hasCertificateStore"`
	BattleServerRequired bool     `json:"battleServerRequired"`
	HasMetadata          bool     `json:"hasMetadata"`

	CanAddHost               bool     `json:"canAddHost"`
	CanUseInternet           bool     `json:"canUseInternet"`
	Log                      bool     `json:"log"`
	CanTrustInPc             string   `json:"canTrustInPc"`
	CanTrustInGame           bool     `json:"canTrustInGame"`
	CanBroadcastBattleServer string   `json:"canBroadcastBattleServer"`
	SetupCommand             []string `json:"setupCommand"`
	RevertCommand            []string `json:"revertCommand"`

	Start                    string   `json:"start"`
	Stop                     string   `json:"stop"`
	Host                     string   `json:"host"`
	Games                    []string `json:"games"`
	SingleAutoSelect         bool     `json:"singleAutoSelect"`
	StartWithoutConfirmation bool     `json:"startWithoutConfirmation"`
	AnnouncePorts            []int    `json:"announcePorts"`
	AnnounceMulticastGroups  []string `json:"announceMulticastGroups"`
	ServerExecutable         string   `json:"serverExecutable"`
	ServerArgs               []string `json:"serverArgs"`
	ApiHost                  string   `json:"apiHost"`

	ManagerRun        string   `json:"managerRun"`
	ManagerExecutable string   `json:"managerExecutable"`
	ManagerArgs       []string `json:"managerArgs"`

	ClientExecutable  string   `json:"clientExecutable"`
	ClientArgs        []string `json:"clientArgs"`
	ClientPath        string   `json:"clientPath"`
	IsolationMetadata string   `json:"isolationMetadata"`
	IsolationProfiles string   `json:"isolationProfiles"`
	IsolationPath     string   `json:"isolationPath"`
}

// GeneralResult is what writing the two documents did.
type GeneralResult struct {
	MainPath    string `json:"mainPath"`
	GamePath    string `json:"gamePath"`
	CreatedMain bool   `json:"createdMain"`
	CreatedGame bool   `json:"createdGame"`
}

// MainDocument is the global document of an installation: the one the launcher
// reads, and otherwise the one a new installation will create.
func MainDocument(root string) (string, bool) {
	for _, candidate := range []string{
		filepath.Join(root, "resources", "config.toml"),
		filepath.Join(root, "config.toml"),
	} {
		if exists(candidate) {
			return candidate, true
		}
	}
	return filepath.Join(root, "resources", "config.toml"), false
}

// GameDocument is the chosen game's document next to the global one.
func GameDocument(mainPath string, gameID string) string {
	return filepath.Join(filepath.Dir(mainPath), launcher.GameDocumentName(gameID))
}

// ReadGeneral loads both documents, the defaults included, and reports the
// values the wizard starts from and the validation of those values.
//
// It is launcher.ReadDocument, never launcher.LoadConfig: an environment
// variable or a flag must not become part of the file the wizard writes.
func ReadGeneral(root string, gameID string) (launcher.Configuration, General, error) {
	if _, ok := agegame.InfoFor(gameID); !ok {
		return launcher.Configuration{}, General{}, fmt.Errorf("unsupported game %q", gameID)
	}
	mainPath, mainExists := MainDocument(root)
	gamePath := GameDocument(mainPath, gameID)
	configuration, loaded, _, err := launcher.ReadDocument(mainPath, gamePath)
	if err != nil {
		return launcher.Configuration{}, General{}, err
	}
	general := GeneralOf(configuration, gameID, mainPath, gamePath, mainExists, loaded.GameFile != "")
	general.Issues = GeneralIssues(general, gameID)
	return *configuration, general, nil
}

// GeneralOf turns a configuration into the wizard's flat shape.
func GeneralOf(configuration *launcher.Configuration, gameID string, mainPath string, gamePath string, mainExists bool, gameExists bool) General {
	info, _ := agegame.InfoFor(gameID)
	return General{
		ClientOptions:            launcher.ClientLauncherOptions(gameID, runtime.GOOS),
		HasCertificateStore:      info.HasCertificateStore,
		BattleServerRequired:     battleServerRequired(gameID),
		HasMetadata:              gameID != agegame.AoE1 && gameID != agegame.DoW,
		Path:                     mainPath,
		GamePath:                 gamePath,
		Exists:                   mainExists,
		GameExists:               gameExists,
		CanAddHost:               configuration.Config.CanAddHost,
		CanUseInternet:           configuration.Config.CanUseInternet,
		Log:                      configuration.Config.Log,
		CanTrustInPc:             configuration.Config.Certificate.CanTrustInPc,
		CanTrustInGame:           configuration.Config.Certificate.CanTrustInGame,
		CanBroadcastBattleServer: configuration.Config.CanBroadcastBattleServer,
		SetupCommand:             append([]string(nil), configuration.Config.SetupCommand...),
		RevertCommand:            append([]string(nil), configuration.Config.RevertCommand...),
		Start:                    configuration.Server.Start,
		Stop:                     configuration.Server.Stop,
		Host:                     configuration.Server.Host,
		Games:                    append([]string(nil), configuration.Server.Games...),
		SingleAutoSelect:         configuration.Server.SingleAutoSelect,
		StartWithoutConfirmation: configuration.Server.StartWithoutConfirmation,
		AnnouncePorts:            append([]int(nil), configuration.Server.AnnouncePorts...),
		AnnounceMulticastGroups:  append([]string(nil), configuration.Server.AnnounceMulticastGroups...),
		ServerExecutable:         configuration.Server.Executable.Path,
		ServerArgs:               append([]string(nil), configuration.Server.Executable.Args...),
		ApiHost:                  configuration.Server.Api.Host,
		ManagerRun:               configuration.Server.BattleServerManager.Run,
		ManagerExecutable:        configuration.Server.BattleServerManager.Executable.Path,
		ManagerArgs:              append([]string(nil), configuration.Server.BattleServerManager.Executable.Args...),
		ClientExecutable:         configuration.Client.Executable.Path,
		ClientArgs:               append([]string(nil), configuration.Client.Executable.Args...),
		ClientPath:               configuration.Client.Path,
		IsolationMetadata:        configuration.Client.Isolation.Metadata,
		IsolationProfiles:        configuration.Client.Isolation.Profiles,
		IsolationPath:            configuration.Client.Isolation.Path,
	}
}

// Configuration turns the wizard's values back into the launcher's model,
// which is what the reader, the validator and the writer all take.
func (g General) Configuration() launcher.Configuration {
	return launcher.Configuration{
		Config: launcher.Config{
			CanAddHost:               g.CanAddHost,
			CanBroadcastBattleServer: g.CanBroadcastBattleServer,
			CanUseInternet:           g.CanUseInternet,
			Log:                      g.Log,
			SetupCommand:             append([]string(nil), g.SetupCommand...),
			RevertCommand:            append([]string(nil), g.RevertCommand...),
			Certificate: launcher.ConfigCertificate{
				CanTrustInPc:   g.CanTrustInPc,
				CanTrustInGame: g.CanTrustInGame,
			},
		},
		Server: launcher.Server{
			Executable: launcher.Executable{
				Path: g.ServerExecutable,
				Args: append([]string(nil), g.ServerArgs...),
			},
			Games:                    append([]string(nil), g.Games...),
			Start:                    g.Start,
			Host:                     g.Host,
			Stop:                     g.Stop,
			SingleAutoSelect:         g.SingleAutoSelect,
			StartWithoutConfirmation: g.StartWithoutConfirmation,
			AnnouncePorts:            append([]int(nil), g.AnnouncePorts...),
			AnnounceMulticastGroups:  append([]string(nil), g.AnnounceMulticastGroups...),
			BattleServerManager: launcher.BattleServerManager{
				Executable: launcher.Executable{
					Path: g.ManagerExecutable,
					Args: append([]string(nil), g.ManagerArgs...),
				},
				Run: g.ManagerRun,
			},
			Api: launcher.ServerApi{Host: g.ApiHost},
		},
		Client: launcher.Client{
			Executable: launcher.Executable{
				Path: g.ClientExecutable,
				Args: append([]string(nil), g.ClientArgs...),
			},
			Path: g.ClientPath,
			Isolation: launcher.ClientIsolation{
				Metadata: g.IsolationMetadata,
				Profiles: g.IsolationProfiles,
				Path:     g.IsolationPath,
			},
		},
	}
}

// GeneralIssues validates the values the wizard shows. Warnings are returned
// too: the wizard paints them under the row they belong to.
// battleServerRequired is the game's own rule: AoE IV and AoM need a
// standalone battle server, the rest (including DoW: DE) use the embedded one.
func battleServerRequired(gameID string) bool {
	return gameID == agegame.AoE4 || gameID == agegame.AoM
}

func GeneralIssues(g General, gameID string) []launcher.ValidationError {
	configuration := g.Configuration()
	context := launcher.ValidationContext{GameID: gameID, GOOS: runtime.GOOS}
	issues := launcher.ValidateMain(configuration, context)
	issues = append(issues, launcher.ValidateGame(configuration, context)...)
	return QuietEmulatorArgs(issues, g)
}

// QuietEmulatorArgs drops the advisory that says a launcher feature is
// irrelevant when that feature is already off.
//
// With the emulator the host and certificate arguments are the only way its
// DLLs can work, and the launcher's own host and certificate handling is
// disabled: the note describes the configuration the assistant just wrote,
// not something left to fix, so it is noise in the summary.
func QuietEmulatorArgs(issues []launcher.ValidationError, general General) []launcher.ValidationError {
	quiet := make([]launcher.ValidationError, 0, len(issues))
	for _, issue := range issues {
		if issue.Severity == launcher.SeverityWarning && issue.Field == "Client.ExecutableArgs" {
			switch {
			case !general.CanAddHost && strings.Contains(issue.Message, "{HostFilePath}"):
				continue
			case general.CanTrustInPc == launcher.ModeFalse && strings.Contains(issue.Message, "{CertFilePath}"):
				continue
			}
		}
		quiet = append(quiet, issue)
	}
	return quiet
}

// BlockingGeneral is the error that refuses a save, or nil when every issue is
// a warning.
func BlockingGeneral(issues []launcher.ValidationError) error {
	var messages []string
	for _, issue := range issues {
		if issue.Severity == launcher.SeverityError {
			messages = append(messages, issue.Field+": "+issue.Message)
		}
	}
	if len(messages) == 0 {
		return nil
	}
	return fmt.Errorf("configuration has errors: %s", strings.Join(messages, "; "))
}

// ApplyGeneral writes both documents, preserving comments, ordering and every
// key the wizard did not change (launcher.SaveDocument). A document that does
// not exist yet starts from the shipped template of its kind.
//
// overwrite is the wizard's own confirmation: Finish is the save-as.
func ApplyGeneral(root string, gameID string, before launcher.Configuration, after launcher.Configuration) (GeneralResult, error) {
	mainPath, mainExists := MainDocument(root)
	gamePath := GameDocument(mainPath, gameID)
	result := GeneralResult{
		MainPath:    mainPath,
		GamePath:    gamePath,
		CreatedMain: !mainExists,
		CreatedGame: !exists(gamePath),
	}
	if err := launcher.SaveDocument(mainPath, after, before, launcher.DocumentKindMain, "", true); err != nil {
		return result, err
	}
	if err := launcher.SaveDocument(gamePath, after, before, launcher.DocumentKindGame, gameID, true); err != nil {
		return result, err
	}
	return result, nil
}

// RemoveGameDocument is used by the tests: the writer refuses a directory that
// is not writable, and a test cleans up what it created.
func RemoveGameDocument(path string) error {
	err := os.Remove(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
