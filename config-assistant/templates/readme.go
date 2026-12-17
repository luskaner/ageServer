package templates

import (
	"fmt"
	"slices"
	"strings"

	"github.com/luskaner/ageServer/common/game"
)

// readmeGames maps the README's game headings to the catalog's game IDs.
// game.DoW is intentionally omitted until the companion repository README gains
// a corresponding section (RenderReadme fails when a mapped game has no section).
var readmeGames = map[string]string{
	"Age of Empires: Definitive Edition":     game.AoE1,
	"Age of Empires II: Definitive Edition":  game.AoE2,
	"Age of Empires III: Definitive Edition": game.AoE3,
	"Age of Empires IV: Anniversary edition": game.AoE4,
	"Age of Mythology: Retold":               game.AoM,
}

// readmeBlock is one fenced block of the README, located by its fence lines.
type readmeBlock struct {
	gameID string
	name   string
	open   int
	close  int
}

// RenderReadme rewrites the fenced template blocks of the companion README
// from the embedded files.
//
// The templates are the source of the manual: the per-game language list,
// achievements, DLCs and INI files in files/ are what the assistant writes, and
// the companion README's blocks are their published copy. The rest of the
// README is left
// untouched, so the steps, the notes and the prose stay hand-written.
//
// It fails when a game has no section, when a block has no template, when a
// template has no block, or when a type appears twice: a new template file
// needs its fenced block added by hand once, and from then on it is generated.
func RenderReadme(content string) (string, error) {
	newline := "\n"
	if strings.Contains(content, "\r\n") {
		newline = "\r\n"
	}
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	blocks, sections, err := parseReadmeBlocks(lines)
	if err != nil {
		return "", err
	}

	// Validate the whole document before rewriting anything, so a mismatch
	// cannot leave half of the README regenerated.
	byGame := make(map[string]map[string]readmeBlock)
	for _, block := range blocks {
		if byGame[block.gameID] == nil {
			byGame[block.gameID] = make(map[string]readmeBlock)
		}
		if _, duplicate := byGame[block.gameID][block.name]; duplicate {
			return "", fmt.Errorf("%s: the README has two %s blocks", block.gameID, block.name)
		}
		byGame[block.gameID][block.name] = block
	}
	for heading, gameID := range readmeGames {
		if !sections[gameID] {
			return "", fmt.Errorf("the README has no %q section", heading)
		}
		expected, err := readmeTemplates(gameID)
		if err != nil {
			return "", err
		}
		for name := range byGame[gameID] {
			if _, ok := expected[name]; !ok {
				return "", fmt.Errorf("%s: the README has a %s block with no template", gameID, name)
			}
		}
		for name := range expected {
			if _, ok := byGame[gameID][name]; !ok {
				return "", fmt.Errorf("%s: the README has no fenced block for %s", gameID, name)
			}
		}
	}

	// Replace from the end: the line numbers of the earlier blocks stay valid.
	out := append([]string(nil), lines...)
	for _, block := range slices.Backward(blocks) {

		expected, err := readmeTemplates(block.gameID)
		if err != nil {
			return "", err
		}
		body := templateLines(expected[block.name])
		replacement := make([]string, 0, len(body)+2)
		replacement = append(replacement, out[block.open])
		replacement = append(replacement, body...)
		replacement = append(replacement, out[block.close])
		next := make([]string, 0, len(out)-(block.close-block.open)+len(replacement))
		next = append(next, out[:block.open]...)
		next = append(next, replacement...)
		next = append(next, out[block.close+1:]...)
		out = next
	}
	return strings.Join(out, newline), nil
}

// parseReadmeBlocks finds the fenced blocks of the game sections and records
// which games have a section, so a missing one is reported as such.
func parseReadmeBlocks(lines []string) ([]readmeBlock, map[string]bool, error) {
	var blocks []readmeBlock
	sections := make(map[string]bool)
	currentGame := ""
	inFence := false
	open := -1
	var body []string

	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			if !inFence {
				inFence = true
				if currentGame != "" {
					open = i
					body = nil
				}
				continue
			}
			if open >= 0 {
				blocks = append(blocks, readmeBlock{
					gameID: currentGame,
					name:   classifyReadmeBlock(strings.Join(body, "\n")),
					open:   open,
					close:  i,
				})
			}
			inFence = false
			open = -1
			body = nil
			continue
		}
		if !inFence {
			switch {
			case strings.HasPrefix(line, "#### "):
				heading := strings.TrimSpace(strings.TrimPrefix(line, "#### "))
				currentGame = readmeGames[heading]
				if currentGame != "" {
					sections[currentGame] = true
				}
			case strings.HasPrefix(line, "### "), strings.HasPrefix(line, "## "), strings.HasPrefix(line, "# "):
				currentGame = ""
			}
			continue
		}
		if open >= 0 {
			body = append(body, strings.TrimSuffix(line, "\r"))
		}
	}
	if inFence {
		return nil, nil, fmt.Errorf("the README has an unclosed fenced block")
	}
	return blocks, sections, nil
}

// readmeTemplates is the set of files a game publishes in its README section.
func readmeTemplates(gameID string) (map[string][]byte, error) {
	content, err := For(gameID)
	if err != nil {
		return nil, err
	}
	result := map[string][]byte{
		"supported_languages.txt": content.LanguagesText,
		"achievements.json":       content.Achievements,
		"configs.user.ini":        content.UserINI,
	}
	if len(content.AppINI) > 0 {
		result["configs.app.ini"] = content.AppINI
	}
	if len(content.MainINI) > 0 {
		result["configs.main.ini"] = content.MainINI
	}
	return result, nil
}

// classifyReadmeBlock names a fenced block the way its template file is named.
// The language list has no marker of its own, so it is the fallback: an unknown
// block then collides with it instead of being overwritten silently.
func classifyReadmeBlock(block string) string {
	switch {
	case strings.HasPrefix(block, `[{"name"`):
		return "achievements.json"
	case strings.HasPrefix(block, "[app::dlcs]"):
		return "configs.app.ini"
	case strings.HasPrefix(block, "[user::general]"):
		return "configs.user.ini"
	case strings.HasPrefix(block, "[main::connectivity]"):
		return "configs.main.ini"
	default:
		return "supported_languages.txt"
	}
}

// templateLines splits a template into the lines a fenced block holds, without
// its trailing newline: the closing fence supplies that line.
func templateLines(content []byte) []string {
	lines := strings.Split(strings.ReplaceAll(string(content), "\r\n", "\n"), "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}
