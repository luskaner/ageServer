package launcher

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/knadh/koanf/parsers/toml/v2"
	"github.com/knadh/koanf/providers/confmap"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/v2"
	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/common/game"
)

// DocumentKind distinguishes the global launcher document from a per-game one.
type DocumentKind string

const (
	DocumentKindMain DocumentKind = "main"
	DocumentKindGame DocumentKind = "game"
)

// DocumentSource is the layer a setting's effective value came from in an
// editor document. It is deliberately not Source: a run can also be changed by
// the environment and the arguments, and an editor that read those would write
// a transient shell variable back to disk as if it were configuration.
type DocumentSource string

const (
	DocumentSourceDefault DocumentSource = "default"
	DocumentSourceGlobal  DocumentSource = "global"
	DocumentSourceGame    DocumentSource = "game"
)

// ReadDocument resolves the configuration an editor shows: built-in defaults,
// then the main file, then the game file. Environment variables and flags are
// not read.
//
// A missing main or game file is not an error. A file that exists but cannot be
// parsed is, and the error names it.
func ReadDocument(mainPath string, gamePath string) (*Configuration, Loaded, map[string]DocumentSource, error) {
	settings := koanf.New(".")
	_ = settings.Load(confmap.Provider(defaultLayers(), "."), nil)

	var loaded Loaded
	sources := make(map[string]DocumentSource)
	for _, key := range flattenKeys(defaultLayers()) {
		sources[key] = DocumentSourceDefault
	}

	mainFile, err := loadDocument(settings, mainPath)
	if err != nil {
		return nil, loaded, nil, err
	}
	if mainFile != "" {
		loaded.MainFile = mainFile
		loaded.FilesToPrint = append(loaded.FilesToPrint, mainFile)
		for _, key := range fileKeys(mainFile) {
			sources[key] = DocumentSourceGlobal
		}
	}

	gameFile, err := loadDocument(settings, gamePath)
	if err != nil {
		return nil, loaded, nil, err
	}
	if gameFile != "" {
		loaded.GameFile = gameFile
		loaded.FilesToPrint = append(loaded.FilesToPrint, gameFile)
		for _, key := range fileKeys(gameFile) {
			sources[key] = DocumentSourceGame
		}
	}

	var configuration Configuration
	if err := settings.Unmarshal("", &configuration); err != nil {
		return nil, loaded, nil, fmt.Errorf("decode launcher configuration: %w", err)
	}
	return &configuration, loaded, sources, nil
}

// loadDocument applies one file over the settings and returns the file it used,
// or an empty string when the file does not exist.
func loadDocument(settings *koanf.Koanf, path string) (string, error) {
	if path == "" {
		return "", nil
	}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("stat configuration file %s: %w", path, err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("configuration file %s is a directory", path)
	}
	if err := settings.Load(file.Provider(path), toml.Parser()); err != nil {
		return "", &common.KoanfFileLoadError{Path: path, Err: err}
	}
	return path, nil
}

// TemplateDocument returns the shipped template for a document kind. A new
// document starts from it so that its comments and defaults survive the first
// save. The release expands config.game.toml into config.<game>.toml for every
// supported game, so a game document looks for its own generated copy first and
// then for the generic source template used in development.
func TemplateDocument(kind DocumentKind, gameID string) ([]byte, error) {
	names := []string{"config.toml"}
	if kind == DocumentKindGame {
		names = []string{GameDocumentName(gameID), "config.game.toml"}
		for _, info := range game.Catalog {
			if info.ID != gameID {
				names = append(names, GameDocumentName(info.ID))
			}
		}
	}
	var tried []string
	for _, directory := range ConfigPaths() {
		for _, name := range names {
			path := filepath.Join(directory, name)
			tried = append(tried, path)
			content, err := os.ReadFile(path)
			if err == nil {
				return content, nil
			}
			if !errors.Is(err, os.ErrNotExist) {
				return nil, fmt.Errorf("read configuration template %s: %w", path, err)
			}
		}
	}
	return nil, fmt.Errorf("configuration template for %s was not found in %v", kind, tried)
}

// GameDocumentName is the conventional per-game file name.
func GameDocumentName(gameID string) string {
	return fmt.Sprintf("config.%s.toml", gameID)
}
