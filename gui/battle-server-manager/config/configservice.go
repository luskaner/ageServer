package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"

	"github.com/luskaner/ageServer/common/bsManagerConfig"
	"github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/common/paths"
	"github.com/luskaner/ageServer/common/tomledit"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// errFileChanged asks the window whether to overwrite a document somebody else
// changed while it was open.
var errFileChanged = errors.New("the file changed on disk since it was opened")

var gameDocumentName = regexp.MustCompile(`^config\.([^.]+)\.toml$`)

// ConfigService exposes the battle server manager documents to the window.
type ConfigService struct {
	mu          sync.Mutex
	dirty       bool
	allowClose  bool
	startupPath string
	startupErr  error
}

// Games returns the shared game catalog, which is also the list of documents
// the editor can open.
func (s *ConfigService) Games() []game.Info {
	return game.Catalog
}

// GameDocuments returns one entry per supported game. A document that exists in
// resources/ or next to the executable wins; otherwise the path is where Create
// would write it.
func (s *ConfigService) GameDocuments() []GameDocument {
	documents := make([]GameDocument, 0, len(game.Catalog))
	for _, info := range game.Catalog {
		path, exists := findGamePath(info.ID)
		documents = append(documents, GameDocument{Game: info, Path: path, Exists: exists})
	}
	return documents
}

// DefaultPath is where Create writes a game's document.
func (s *ConfigService) DefaultPath(gameID string) string {
	path, _ := findGamePath(gameID)
	return path
}

// OpenStartup opens the path passed on the command line, if any. It is the
// first thing the window asks for, so "Open with" and shortcuts work.
func (s *ConfigService) OpenStartup() (*Document, error) {
	if s.startupErr != nil {
		return nil, s.startupErr
	}
	if s.startupPath == "" {
		return nil, nil
	}
	return s.OpenPath(s.startupPath)
}

// OpenGame opens an existing document, or returns a new one based on the
// embedded template when the game has none yet.
func (s *ConfigService) OpenGame(gameID string) (*Document, error) {
	if _, ok := game.InfoFor(gameID); !ok {
		return nil, fmt.Errorf("unsupported game %q", gameID)
	}
	path, exists := findGamePath(gameID)
	if exists {
		return s.readDocument(path, gameID)
	}
	content, err := newTemplate()
	if err != nil {
		return nil, err
	}
	configuration, err := parseConfiguration([]byte(content))
	if err != nil {
		return nil, err
	}
	return &Document{
		Path:             path,
		Game:             gameID,
		SuggestedName:    filepath.Base(path),
		New:              true,
		Content:          content,
		Config:           configuration,
		ValidationErrors: validateConfiguration(gameID, configuration, path),
	}, nil
}

// CreateGame returns a new document even when a file exists, so the load screen
// can offer Create explicitly. The window asks before overwriting on Save.
func (s *ConfigService) CreateGame(gameID string) (*Document, error) {
	if _, ok := game.InfoFor(gameID); !ok {
		return nil, fmt.Errorf("unsupported game %q", gameID)
	}
	path := s.DefaultPath(gameID)
	content, err := newTemplate()
	if err != nil {
		return nil, err
	}
	configuration, err := parseConfiguration([]byte(content))
	if err != nil {
		return nil, err
	}
	return &Document{
		Path:             path,
		Game:             gameID,
		SuggestedName:    filepath.Base(path),
		New:              true,
		Content:          content,
		Config:           configuration,
		ValidationErrors: validateConfiguration(gameID, configuration, path),
	}, nil
}

// OpenPath opens a conventional config.<game>.toml document.
func (s *ConfigService) OpenPath(path string) (*Document, error) {
	if path == "" {
		return nil, errors.New("configuration path is empty")
	}
	gameID := gameFromPath(path)
	if gameID == "" {
		return nil, fmt.Errorf("%s is not a battle server manager configuration; expected config.<game>.toml", filepath.Base(path))
	}
	if _, ok := game.InfoFor(gameID); !ok {
		return nil, fmt.Errorf("%s is not a supported game configuration", filepath.Base(path))
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve configuration path: %w", err)
	}
	return s.readDocument(absolute, gameID)
}

// OpenPathAsGame opens a file whose name does not identify its game, keeping
// the name it has on disk. It is available once the caller has asked the user
// which game the file belongs to.
func (s *ConfigService) OpenPathAsGame(path string, gameID string) (*Document, error) {
	if _, ok := game.InfoFor(gameID); !ok {
		return nil, fmt.Errorf("unsupported game %q", gameID)
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve configuration path: %w", err)
	}
	return s.readDocument(absolute, gameID)
}

// Validate is the live validation of the form. It never touches the manager.
func (s *ConfigService) Validate(gameID string, configuration bsManagerConfig.Configuration, path string) []ValidationError {
	if _, ok := game.InfoFor(gameID); !ok {
		return []ValidationError{{Severity: "error", Field: "Game", Message: fmt.Sprintf("unsupported game %q", gameID)}}
	}
	return validateConfiguration(gameID, configuration, path)
}

// Save validates the form, writes the values into the original document and
// then reads it back. force overwrites a file that changed on disk.
func (s *ConfigService) Save(path string, gameID string, configuration bsManagerConfig.Configuration, base string, force bool) (*Document, error) {
	if _, ok := game.InfoFor(gameID); !ok {
		return nil, fmt.Errorf("unsupported game %q", gameID)
	}
	issues := validateConfiguration(gameID, configuration, path)
	if hasBlockingErrors(issues) {
		return nil, blockingError(issues)
	}
	if path == "" {
		return nil, errors.New("configuration path is empty")
	}
	if base == "" {
		var err error
		base, err = newTemplate()
		if err != nil {
			return nil, err
		}
	}
	content, err := applyConfiguration(base, configuration)
	if err != nil {
		return nil, err
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve configuration path: %w", err)
	}
	current, readErr := os.ReadFile(absolute)
	exists := readErr == nil
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		return nil, fmt.Errorf("read configuration %s: %w", absolute, readErr)
	}
	if exists && !force && string(current) != base {
		return nil, fmt.Errorf("%w: %s", errFileChanged, absolute)
	}
	if exists {
		if err := tomledit.WriteFile(absolute, []byte(content)); err != nil {
			return nil, err
		}
	} else {
		if err := tomledit.WriteNewFile(absolute, []byte(content)); err != nil {
			return nil, err
		}
	}
	return s.readDocument(absolute, gameID)
}

// SelectFile opens the native TOML picker; closing it is a normal empty answer.
func (s *ConfigService) SelectFile() (string, error) {
	path, err := application.Get().Dialog.OpenFile().
		SetTitle("Open battle server manager configuration").
		CanChooseFiles(true).
		CanChooseDirectories(false).
		AddFilter("TOML files", "*.toml").
		PromptForSingleSelection()
	if err != nil {
		return "", fmt.Errorf("open configuration picker: %w", err)
	}
	return path, nil
}

// SelectSaveDestination opens the native save dialog for a document.
func (s *ConfigService) SelectSaveDestination(fileName string) (string, error) {
	path, err := application.Get().Dialog.SaveFile().
		SetMessage("Choose where to save the battle server manager configuration").
		SetFilename(fileName).
		AddFilter("TOML files", "*.toml").
		PromptForSingleSelection()
	if err != nil {
		return "", fmt.Errorf("open configuration destination picker: %w", err)
	}
	return path, nil
}

// SelectFolder opens the native directory picker for CertsPath.
func (s *ConfigService) SelectFolder() (string, error) {
	path, err := application.Get().Dialog.OpenFile().
		SetTitle("Select the server certificates folder").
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
	if runtimeGOOS() != "windows" {
		filterPattern = "*"
	}
	path, err := application.Get().Dialog.OpenFile().
		SetTitle("Select the battle server executable").
		CanChooseFiles(true).
		CanChooseDirectories(false).
		AddFilter(filterName, filterPattern).
		PromptForSingleSelection()
	if err != nil {
		return "", fmt.Errorf("open executable picker: %w", err)
	}
	return path, nil
}

// SetDirty lets the native close handler know whether closing would lose
// edits. It is not a document operation, so it returns nothing.
func (s *ConfigService) SetDirty(dirty bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dirty = dirty
	if dirty {
		s.allowClose = false
	}
}

func (s *ConfigService) shouldBlockClose() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dirty && !s.allowClose
}

func (s *ConfigService) permitClose() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.allowClose = true
	s.dirty = false
}

func (s *ConfigService) readDocument(path string, gameID string) (*Document, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read configuration %s: %w", path, err)
	}
	if _, err := tomledit.Parse(content); err != nil {
		return nil, fmt.Errorf("parse configuration %s: %w", path, err)
	}
	configuration, err := parseConfiguration(content)
	if err != nil {
		return nil, fmt.Errorf("parse configuration %s: %w", path, err)
	}
	return &Document{
		Path:             path,
		Game:             gameID,
		SuggestedName:    filepath.Base(path),
		Content:          string(content),
		Config:           configuration,
		ValidationErrors: validateConfiguration(gameID, configuration, path),
	}, nil
}

func findGamePath(gameID string) (string, bool) {
	for _, candidate := range candidatePaths(gameID) {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			absolute, absErr := filepath.Abs(candidate)
			if absErr == nil {
				return absolute, true
			}
			return candidate, true
		}
	}
	absolute, err := filepath.Abs(candidatePaths(gameID)[0])
	if err == nil {
		return absolute, false
	}
	return candidatePaths(gameID)[0], false
}

func candidatePaths(gameID string) []string {
	name := "config." + gameID + ".toml"
	return []string{
		filepath.Join(paths.ResourcesDir, name),
		name,
	}
}

func gameFromPath(path string) string {
	matches := gameDocumentName.FindStringSubmatch(strings.ToLower(filepath.Base(path)))
	if len(matches) != 2 {
		return ""
	}
	return matches[1]
}

func runtimeGOOS() string {
	return runtime.GOOS
}
