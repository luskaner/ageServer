package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/launcher-common/launcher"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// ConfigService exposes the launcher configuration documents to the window.
type ConfigService struct {
	mu         sync.Mutex
	dirty      bool
	allowClose bool
	startup    startupTarget
	startupErr error
}

// SetDirty lets the window tell the native close handler whether closing would
// lose edits. It is not a document operation, so it returns nothing.
func (s *ConfigService) SetDirty(dirty bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dirty = dirty
	if dirty {
		s.allowClose = false
	}
}

// shouldBlockClose reports whether the native close has to be turned into the
// window's Save / Discard / Cancel question.
func (s *ConfigService) shouldBlockClose() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dirty && !s.allowClose
}

// permitClose lets the close that follows a saved or discarded document pass
// through the handler.
func (s *ConfigService) permitClose() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.allowClose = true
	s.dirty = false
}

// Games returns the supported games from the shared catalog.
func (s *ConfigService) Games() []game.Info {
	return game.Catalog
}

// DefaultPaths are the files OpenDefault tries, most specific first.
func (s *ConfigService) DefaultPaths() []string {
	return launcher.ConfigPaths2File("config.toml", "")
}

// OpenDefault opens resources/config.toml, or ./config.toml when the first does
// not exist. A missing file is reported so the load screen can stay visible.
func (s *ConfigService) OpenDefault() (*Document, error) {
	paths := s.DefaultPaths()
	for _, path := range paths {
		if _, err := os.Stat(path); err == nil {
			return s.OpenPath(path)
		}
	}
	return nil, fmt.Errorf("no launcher configuration found; tried %s", strings.Join(paths, ", "))
}

// SelectFile opens the native TOML picker and returns the chosen path. Closing
// it is a normal answer. The caller opens the path so it can offer a game for
// the shared config.game.toml template before loading it.
func (s *ConfigService) SelectFile() (string, error) {
	path, err := application.Get().Dialog.OpenFile().
		SetTitle("Select launcher configuration").
		CanChooseFiles(true).
		CanChooseDirectories(false).
		AddFilter("TOML files", "*.toml").
		PromptForSingleSelection()
	if err != nil {
		return "", fmt.Errorf("open configuration picker: %w", err)
	}
	return path, nil
}

// OpenPath loads a document by path, as the file drop and the pickers do.
func (s *ConfigService) OpenPath(path string) (*Document, error) {
	if path == "" {
		return nil, errors.New("configuration path is empty")
	}
	base := strings.ToLower(filepath.Base(path))
	if base == "config.toml" {
		return s.readDocument(path, path, launcher.DocumentKindMain, "", false)
	}
	if strings.HasPrefix(base, "config.") && strings.HasSuffix(base, ".toml") {
		gameID := strings.TrimSuffix(strings.TrimPrefix(base, "config."), ".toml")
		if _, ok := game.InfoFor(gameID); !ok {
			return nil, fmt.Errorf("%s is not a supported game configuration", filepath.Base(path))
		}
		return s.readGamePath(path, gameID)
	}
	return nil, fmt.Errorf("%s is not a launcher configuration file", filepath.Base(path))
}

// OpenPathAsGame loads a per-game document whose file name does not identify
// its game. The window asks the user to choose the game after a drop or picker,
// so the document can keep the name it has on disk.
func (s *ConfigService) OpenPathAsGame(path string, gameID string) (*Document, error) {
	if path == "" {
		return nil, errors.New("configuration path is empty")
	}
	if _, ok := game.InfoFor(gameID); !ok {
		return nil, fmt.Errorf("unsupported game %q", gameID)
	}
	return s.readGamePath(path, gameID)
}

// readGamePath reads path as one game's document, whatever its file is called.
func (s *ConfigService) readGamePath(path string, gameID string) (*Document, error) {
	return s.readDocument(filepath.Join(filepath.Dir(path), "config.toml"), path, launcher.DocumentKindGame, gameID, false)
}

// OpenGameTemplate loads the shared config.game.toml for a game chosen by the
// caller. It opens the sibling config.<game>.toml when that file exists;
// otherwise the template becomes a new document saved under that name.
func (s *ConfigService) OpenGameTemplate(path string, gameID string) (*Document, error) {
	if _, ok := game.InfoFor(gameID); !ok {
		return nil, fmt.Errorf("unsupported game %q", gameID)
	}
	if !strings.EqualFold(filepath.Base(path), "config.game.toml") {
		return nil, fmt.Errorf("%s is not the shared game template", filepath.Base(path))
	}
	mainPath := filepath.Join(filepath.Dir(path), "config.toml")
	configuration, _, sources, err := launcher.ReadDocument(mainPath, path)
	if err != nil {
		return nil, err
	}
	target := filepath.Join(filepath.Dir(path), launcher.GameDocumentName(gameID))
	if _, err := os.Stat(target); err == nil {
		return s.readDocument(mainPath, target, launcher.DocumentKindGame, gameID, false)
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("check game configuration %s: %w", target, err)
	}
	return &Document{
		Path:             target,
		MainPath:         mainPath,
		Kind:             string(launcher.DocumentKindGame),
		Game:             gameID,
		SuggestedName:    filepath.Base(target),
		New:              true,
		GameForm:         new(gameFormOf(configuration)),
		Sources:          sourceStrings(sources),
		ValidationErrors: validationIssues(launcher.DocumentKindGame, gameID, configuration, sources),
	}, nil
}

// OpenGame opens or drafts the per-game document next to the global one.
func (s *ConfigService) OpenGame(mainPath string, gameID string) (*Document, error) {
	if _, ok := game.InfoFor(gameID); !ok {
		return nil, fmt.Errorf("unsupported game %q", gameID)
	}
	path := filepath.Join(filepath.Dir(mainPath), launcher.GameDocumentName(gameID))
	if _, err := os.Stat(path); err == nil {
		return s.readDocument(mainPath, path, launcher.DocumentKindGame, gameID, false)
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("check game configuration %s: %w", path, err)
	}
	return s.newGameDraft(mainPath, gameID, path)
}

// CreateMain opens a new global document from the shipped template.
func (s *ConfigService) CreateMain() (*Document, error) {
	configuration, err := templateConfiguration(launcher.DocumentKindMain, "")
	if err != nil {
		return nil, err
	}
	path := filepath.Join(launcher.ConfigPaths()[0], "config.toml")
	return &Document{
		Path:             path,
		MainPath:         path,
		Kind:             string(launcher.DocumentKindMain),
		SuggestedName:    "config.toml",
		New:              true,
		Main:             new(mainFormOf(configuration)),
		Sources:          defaultSources(launcher.DocumentKindMain),
		ValidationErrors: launcher.ValidateMain(*configuration, validationContext(launcher.DocumentKindMain, "", configuration, nil)),
	}, nil
}

// CreateGame opens a new per-game document from the shipped template.
func (s *ConfigService) CreateGame(gameID string) (*Document, error) {
	if _, ok := game.InfoFor(gameID); !ok {
		return nil, fmt.Errorf("unsupported game %q", gameID)
	}
	configuration, err := templateConfiguration(launcher.DocumentKindGame, gameID)
	if err != nil {
		return nil, err
	}
	form := gameFormOf(configuration)
	mainPath := filepath.Join(launcher.ConfigPaths()[0], "config.toml")
	merged, err := mergeGame(mainPath, form)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(launcher.ConfigPaths()[0], launcher.GameDocumentName(gameID))
	return &Document{
		Path:             path,
		MainPath:         mainPath,
		Kind:             string(launcher.DocumentKindGame),
		Game:             gameID,
		SuggestedName:    launcher.GameDocumentName(gameID),
		New:              true,
		GameForm:         new(form),
		Sources:          defaultSources(launcher.DocumentKindGame),
		ValidationErrors: launcher.ValidateGame(merged, validationContext(launcher.DocumentKindGame, gameID, &merged, nil)),
	}, nil
}

// SaveMain validates and saves a global document. overwrite is the save-as
// confirmation.
func (s *ConfigService) SaveMain(path string, form MainForm, initial MainForm, overwrite bool) (*Document, error) {
	if strings.ToLower(filepath.Base(path)) != "config.toml" {
		return nil, fmt.Errorf("a global launcher configuration must be named config.toml")
	}
	var values launcher.Configuration
	form.apply(&values)
	var before launcher.Configuration
	initial.apply(&before)
	if issues := launcher.ValidateMain(values, validationContext(launcher.DocumentKindMain, "", &values, nil)); hasBlockingErrors(issues) {
		return nil, blockingError(issues)
	}
	if err := launcher.SaveDocument(path, values, before, launcher.DocumentKindMain, "", overwrite); err != nil {
		return nil, err
	}
	return s.OpenPath(path)
}

// SaveGame validates and saves a per-game document. The game is explicit, so
// the destination keeps any name the user chose for it.
func (s *ConfigService) SaveGame(path string, gameID string, form GameForm, initial GameForm, overwrite bool) (*Document, error) {
	if _, ok := game.InfoFor(gameID); !ok {
		return nil, fmt.Errorf("unsupported game %q", gameID)
	}
	mainPath := filepath.Join(filepath.Dir(path), "config.toml")
	values, err := mergeGame(mainPath, form)
	if err != nil {
		return nil, err
	}
	var before launcher.Configuration
	initial.apply(&before)
	if issues := launcher.ValidateGame(values, validationContext(launcher.DocumentKindGame, gameID, &values, nil)); hasBlockingErrors(issues) {
		return nil, blockingError(issues)
	}
	if err := launcher.SaveDocument(path, values, before, launcher.DocumentKindGame, gameID, overwrite); err != nil {
		return nil, err
	}
	return s.readGamePath(path, gameID)
}

// ValidateMain is the live validation of the global form.
func (s *ConfigService) ValidateMain(form MainForm) []launcher.ValidationError {
	var configuration launcher.Configuration
	form.apply(&configuration)
	return launcher.ValidateMain(configuration, validationContext(launcher.DocumentKindMain, "", &configuration, nil))
}

// ValidateGame is the live validation of one per-game form against the global
// document it belongs to. mainPath is the sibling config.toml, so Server.Games
// and other cross-document rules are checked with the real values.
func (s *ConfigService) ValidateGame(form GameForm, gameID string, mainPath string) []launcher.ValidationError {
	configuration, err := mergeGame(mainPath, form)
	if err != nil {
		var fallback launcher.Configuration
		form.apply(&fallback)
		configuration = fallback
	}
	return launcher.ValidateGame(configuration, validationContext(launcher.DocumentKindGame, gameID, &configuration, nil))
}

// ConfiguredGames lists the games that already have a document next to the
// global one, for the rail's Configured/Defaults marks.
func (s *ConfigService) ConfiguredGames(mainPath string) []string {
	directory := filepath.Dir(mainPath)
	configured := make([]string, 0, len(game.Catalog))
	for _, info := range game.Catalog {
		if _, err := os.Stat(filepath.Join(directory, launcher.GameDocumentName(info.ID))); err == nil {
			configured = append(configured, info.ID)
		}
	}
	return configured
}

// SelectSaveDestination opens the native save dialog for a document.
func (s *ConfigService) SelectSaveDestination(fileName string) (string, error) {
	path, err := application.Get().Dialog.SaveFile().
		SetMessage("Choose where to save the launcher configuration").
		SetFilename(fileName).
		AddFilter("TOML files", "*.toml").
		PromptForSingleSelection()
	if err != nil {
		return "", fmt.Errorf("open configuration destination picker: %w", err)
	}
	return path, nil
}

// SelectFolder opens the native directory picker.
func (s *ConfigService) SelectFolder() (string, error) {
	path, err := application.Get().Dialog.OpenFile().
		SetTitle("Select folder").
		CanChooseFiles(false).
		CanChooseDirectories(true).
		PromptForSingleSelection()
	if err != nil {
		return "", fmt.Errorf("open folder picker: %w", err)
	}
	return path, nil
}

// SelectExecutable opens the native executable picker.
func (s *ConfigService) SelectExecutable() (string, error) {
	filterName, filterPattern := "Executables", "*.exe"
	if runtime.GOOS != "windows" {
		filterPattern = "*"
	}
	path, err := application.Get().Dialog.OpenFile().
		SetTitle("Select executable").
		CanChooseFiles(true).
		CanChooseDirectories(false).
		AddFilter(filterName, filterPattern).
		PromptForSingleSelection()
	if err != nil {
		return "", fmt.Errorf("open executable picker: %w", err)
	}
	return path, nil
}

func (s *ConfigService) readDocument(mainPath string, gamePath string, kind launcher.DocumentKind, gameID string, isNew bool) (*Document, error) {
	if kind == launcher.DocumentKindMain {
		// A global document is the main layer, not a game layered over itself.
		gamePath = ""
	}
	configuration, loaded, sources, err := launcher.ReadDocument(mainPath, gamePath)
	if err != nil {
		return nil, err
	}
	path := gamePath
	if kind == launcher.DocumentKindMain {
		path = mainPath
	}
	issues := validationIssues(kind, gameID, configuration, sources)
	document := &Document{
		Path:             path,
		MainPath:         mainPath,
		Kind:             string(kind),
		Game:             gameID,
		SuggestedName:    filepath.Base(path),
		New:              isNew,
		Sources:          sourceStrings(sources),
		ValidationErrors: issues,
	}
	if kind == launcher.DocumentKindMain {
		document.SuggestedName = "config.toml"
		document.Main = new(mainFormOf(configuration))
	} else {
		if loaded.GameFile == "" {
			document.New = true
		}
		document.GameForm = new(gameFormOf(configuration))
	}
	return document, nil
}

// newGameDraft opens a per-game document that is not on disk yet. The main file
// remains its base; the game fields start from the official defaults.
func (s *ConfigService) newGameDraft(mainPath string, gameID string, path string) (*Document, error) {
	configuration, _, _, err := launcher.ReadDocument(mainPath, "")
	if err != nil {
		return nil, err
	}
	// The draft has to start from the same template a save will use; otherwise
	// an untouched new document would save the template's different values.
	if template, templateErr := templateConfiguration(launcher.DocumentKindGame, gameID); templateErr == nil {
		configuration.Client = template.Client
		configuration.Config.SetupCommand = template.Config.SetupCommand
		configuration.Config.RevertCommand = template.Config.RevertCommand
	} else {
		configuration.Client = launcher.Client{}
		configuration.Client.Executable.Path = launcher.ModeAuto
		configuration.Client.Path = launcher.ModeAuto
		configuration.Client.Isolation.Metadata = "required"
		configuration.Client.Isolation.Profiles = "required"
		configuration.Client.Isolation.Path = launcher.ModeAuto
		configuration.Config.SetupCommand = []string{}
		configuration.Config.RevertCommand = []string{}
	}
	return &Document{
		Path:          path,
		MainPath:      mainPath,
		Kind:          string(launcher.DocumentKindGame),
		Game:          gameID,
		SuggestedName: filepath.Base(path),
		New:           true,
		GameForm:      new(gameFormOf(configuration)),
		// The game fields come from the template, not from the global file;
		// a global [Client] is not inherited by this draft.
		Sources:          defaultSources(launcher.DocumentKindGame),
		ValidationErrors: validationIssues(launcher.DocumentKindGame, gameID, configuration, nil),
	}, nil
}

// mergeGame applies a per-game form over the main document, which is what the
// run will see and therefore what ValidateGame has to check.
func mergeGame(mainPath string, form GameForm) (launcher.Configuration, error) {
	configuration, _, _, err := launcher.ReadDocument(mainPath, "")
	if err != nil {
		return launcher.Configuration{}, err
	}
	form.apply(configuration)
	return *configuration, nil
}

func templateConfiguration(kind launcher.DocumentKind, gameID string) (*launcher.Configuration, error) {
	content, err := launcher.TemplateDocument(kind, gameID)
	if err != nil {
		return nil, err
	}
	temporary, err := os.CreateTemp("", "launcher-config-template-*.toml")
	if err != nil {
		return nil, fmt.Errorf("create template file: %w", err)
	}
	path := temporary.Name()
	defer func() { _ = os.Remove(path) }()
	if _, err := temporary.Write(content); err != nil {
		_ = temporary.Close()
		return nil, fmt.Errorf("write template file: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return nil, fmt.Errorf("close template file: %w", err)
	}
	configuration, _, _, err := launcher.ReadDocument(path, "")
	if err != nil {
		return nil, err
	}
	return configuration, nil
}

func validationIssues(kind launcher.DocumentKind, gameID string, configuration *launcher.Configuration, sources map[string]launcher.DocumentSource) []launcher.ValidationError {
	context := validationContext(kind, gameID, configuration, sources)
	if kind == launcher.DocumentKindMain {
		return launcher.ValidateMain(*configuration, context)
	}
	return launcher.ValidateGame(*configuration, context)
}

func validationContext(kind launcher.DocumentKind, gameID string, configuration *launcher.Configuration, sources map[string]launcher.DocumentSource) launcher.ValidationContext {
	globalClient := false
	if kind == launcher.DocumentKindMain {
		for key, source := range sources {
			if strings.HasPrefix(key, "Client.") && source == launcher.DocumentSourceGlobal {
				globalClient = true
				break
			}
		}
	}
	_ = configuration
	return launcher.ValidationContext{GameID: gameID, GOOS: runtime.GOOS, GlobalClient: globalClient}
}

func sourceStrings(sources map[string]launcher.DocumentSource) map[string]string {
	result := make(map[string]string, len(sources))
	for key, source := range sources {
		result[key] = string(source)
	}
	return result
}

func defaultSources(kind launcher.DocumentKind) map[string]string {
	result := make(map[string]string)
	for _, field := range launcher.DocumentFields(kind) {
		result[field] = string(launcher.DocumentSourceDefault)
	}
	return result
}

func hasBlockingErrors(issues []launcher.ValidationError) bool {
	for _, issue := range issues {
		if issue.Severity == launcher.SeverityError {
			return true
		}
	}
	return false
}

func blockingError(issues []launcher.ValidationError) error {
	var messages []string
	for _, issue := range issues {
		if issue.Severity == launcher.SeverityError {
			messages = append(messages, issue.Field+": "+issue.Message)
		}
	}
	return fmt.Errorf("configuration has errors: %s", strings.Join(messages, "; "))
}
