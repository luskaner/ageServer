// Package templates holds the per-game content of steam_settings: the language
// list, the achievements and the DLC inventory the companion README documents.
//
// The files are embedded so the assistant works offline and cannot read them
// from the game's disk. They are the source of the companion's manual too:
// `go generate` rewrites the fenced blocks of its README from them, and the
// test fails while that README is out of date.
package templates

import (
	"embed"
	"fmt"
	"strings"
	"time"

	"github.com/luskaner/ageServer/common/game"
)

//go:generate go run ./internal/readmegen

//go:embed files
var files embed.FS

// SealedVersion is the release the templates were last synced with. A download
// newer than this may ship settings these files do not know yet, and the
// assistant says so instead of writing an outdated configuration silently.
const SealedVersion = "2026-12-02"

// NewerThanSealed reports whether a release published after the sealed date may
// ship settings these templates do not know yet.
func NewerThanSealed(published string) bool {
	publishedAt, err := time.Parse(time.RFC3339, strings.TrimSpace(published))
	if err != nil {
		return false
	}
	sealedAt, err := time.Parse("2006-01-02", SealedVersion)
	if err != nil {
		return false
	}
	// Compare whole days: a release published on the sealed day itself was
	// already covered by the sync.
	return publishedAt.UTC().Format("2006-01-02") > sealedAt.Format("2006-01-02")
}

// Game is everything the assistant writes into steam_settings for one game.
type Game struct {
	ID string
	// Languages is supported_languages.txt split into values, in README order.
	Languages []string
	// LanguagesText is the file verbatim, line endings included.
	LanguagesText []byte
	// Achievements is achievements.json verbatim. The double backslashes of
	// AoE IV are JSON escapes and are not decoded.
	Achievements []byte
	// AppINI is the DLC template, empty for a game without DLCs.
	AppINI []byte
	// MainINI is configs.main.ini, empty for a game that does not need it.
	MainINI []byte
	// UserINI is the [user::general] template with its comments.
	UserINI []byte
}

// Games is the catalog order, so the window lists the games like the launcher.
func Games() []game.Info {
	return game.Catalog
}

// For returns the templates of a game.
func For(gameID string) (Game, error) {
	if _, ok := game.InfoFor(gameID); !ok {
		return Game{}, fmt.Errorf("unsupported game %q", gameID)
	}
	read := func(name string) ([]byte, error) {
		content, err := files.ReadFile("files/" + gameID + "/" + name)
		if err != nil {
			return nil, fmt.Errorf("template %s of %s: %w", name, gameID, err)
		}
		return content, nil
	}
	languages, err := read("supported_languages.txt")
	if err != nil {
		return Game{}, err
	}
	achievements, err := read("achievements.json")
	if err != nil {
		return Game{}, err
	}
	userINI, err := read("configs.user.ini")
	if err != nil {
		return Game{}, err
	}
	result := Game{
		ID:            gameID,
		Languages:     SplitLanguages(languages),
		LanguagesText: languages,
		Achievements:  achievements,
		UserINI:       userINI,
	}
	if content, err := read("configs.app.ini"); err == nil {
		result.AppINI = content
	} else if !isMissing(err) {
		return Game{}, err
	}
	if content, err := read("configs.main.ini"); err == nil {
		result.MainINI = content
	} else if !isMissing(err) {
		return Game{}, err
	}
	return result, nil
}

// isMissing distinguishes "this game has no such template" from a broken
// embed.
func isMissing(err error) bool {
	return strings.Contains(err.Error(), "file does not exist")
}

// SplitLanguages turns supported_languages.txt into its values.
func SplitLanguages(content []byte) []string {
	var languages []string
	for _, line := range strings.Split(string(content), "\n") {
		value := strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if value != "" {
			languages = append(languages, value)
		}
	}
	return languages
}

// HasDLCs reports whether the game has a configs.app.ini step.
func HasDLCs(gameID string) bool {
	templates, err := For(gameID)
	return err == nil && len(templates.AppINI) > 0
}

// HasMainINI reports whether the game needs disable_lan_only.
func HasMainINI(gameID string) bool {
	templates, err := For(gameID)
	return err == nil && len(templates.MainINI) > 0
}

// DLC is one entry of configs.app.ini.
type DLC struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Group string `json:"group"`
}

// DLCs lists the entries of a game's configs.app.ini, in README order.
func DLCs(gameID string) ([]DLC, error) {
	templates, err := For(gameID)
	if err != nil {
		return nil, err
	}
	return ParseAppINI(templates.AppINI), nil
}

// ParseAppINI reads the `#<id>=<name>` lines of a DLC template and the plain
// comment that groups them.
func ParseAppINI(content []byte) []DLC {
	var entries []DLC
	group := ""
	for _, line := range strings.Split(string(content), "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if !strings.HasPrefix(line, "#") {
			continue
		}
		comment := strings.TrimSpace(strings.TrimPrefix(line, "#"))
		id, name, found := strings.Cut(comment, "=")
		if !found {
			if comment != "" {
				group = comment
			}
			continue
		}
		id = strings.TrimSpace(id)
		if id == "" || !isDigits(id) {
			continue
		}
		entries = append(entries, DLC{ID: id, Name: strings.TrimSpace(name), Group: group})
	}
	return entries
}

func isDigits(value string) bool {
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	return value != ""
}

// RenderAppINI writes the DLC file with the selected entries uncommented.
//
// It starts from the template so the groups, the order and the comments stay
// the README's, and only the leading `#` of the selected entries changes. An
// entry the user kept from an earlier run that is not in the template is
// appended under its own group so a newer DLC list is never silently dropped.
func RenderAppINI(gameID string, unlocked map[string]bool, unlockAll bool, extra map[string]string) ([]byte, error) {
	templates, err := For(gameID)
	if err != nil {
		return nil, err
	}
	if len(templates.AppINI) == 0 {
		return nil, fmt.Errorf("%s has no DLC configuration", gameID)
	}
	newline := "\n"
	if strings.Contains(string(templates.AppINI), "\r\n") {
		newline = "\r\n"
	}
	var builder strings.Builder
	seen := make(map[string]bool)
	for _, raw := range strings.Split(string(templates.AppINI), "\n") {
		line := strings.TrimSuffix(raw, "\r")
		trimmed := strings.TrimSpace(line)
		switch {
		case trimmed == "[app::dlcs]":
			builder.WriteString(line + newline)
			continue
		case strings.HasPrefix(trimmed, "unlock_all="):
			value := "0"
			if unlockAll {
				value = "1"
			}
			builder.WriteString("unlock_all=" + value + newline)
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			comment := strings.TrimSpace(strings.TrimPrefix(trimmed, "#"))
			id, _, found := strings.Cut(comment, "=")
			if found && isDigits(strings.TrimSpace(id)) {
				id = strings.TrimSpace(id)
				seen[id] = true
				if unlocked[id] {
					builder.WriteString(strings.TrimPrefix(trimmed, "#") + newline)
				} else {
					builder.WriteString("#" + strings.TrimPrefix(trimmed, "#") + newline)
				}
				continue
			}
		}
		builder.WriteString(line + newline)
	}
	for id, name := range extra {
		if seen[id] || !isDigits(id) {
			continue
		}
		builder.WriteString("#" + id + "=" + name + newline)
	}
	return []byte(builder.String()), nil
}
