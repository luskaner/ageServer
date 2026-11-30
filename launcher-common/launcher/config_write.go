package launcher

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/common/tomledit"
)

// configField is one editable key: where it lives in a document and how to read
// its value from the configuration model. The formatter is chosen from the Go
// type, so a field cannot be written in the wrong TOML shape by accident.
type configField struct {
	section string
	key     string
	get     func(*Configuration) any
}

func mainDocumentFields() []configField {
	return []configField{
		{"Config", "CanAddHost", func(c *Configuration) any { return c.Config.CanAddHost }},
		{"Config", "CanBroadcastBattleServer", func(c *Configuration) any { return c.Config.CanBroadcastBattleServer }},
		{"Config", "Log", func(c *Configuration) any { return c.Config.Log }},
		{"Config", "CanUseInternet", func(c *Configuration) any { return c.Config.CanUseInternet }},
		{"Config.Certificate", "CanTrustInPc", func(c *Configuration) any { return c.Config.Certificate.CanTrustInPc }},
		{"Config.Certificate", "CanTrustInGame", func(c *Configuration) any { return c.Config.Certificate.CanTrustInGame }},
		{"Server", "Start", func(c *Configuration) any { return c.Server.Start }},
		{"Server", "Stop", func(c *Configuration) any { return c.Server.Stop }},
		{"Server", "SingleAutoSelect", func(c *Configuration) any { return c.Server.SingleAutoSelect }},
		{"Server", "StartWithoutConfirmation", func(c *Configuration) any { return c.Server.StartWithoutConfirmation }},
		{"Server", "Executable", func(c *Configuration) any { return c.Server.Executable.Path }},
		{"Server", "ExecutableArgs", func(c *Configuration) any { return c.Server.Executable.Args }},
		{"Server", "Games", func(c *Configuration) any { return c.Server.Games }},
		{"Server", "Host", func(c *Configuration) any { return c.Server.Host }},
		{"Server", "AnnouncePorts", func(c *Configuration) any { return c.Server.AnnouncePorts }},
		{"Server", "AnnounceMulticastGroups", func(c *Configuration) any { return c.Server.AnnounceMulticastGroups }},
		{"Server.Api", "Host", func(c *Configuration) any { return c.Server.Api.Host }},
		{"Server.BattleServerManager", "Run", func(c *Configuration) any { return c.Server.BattleServerManager.Run }},
		{"Server.BattleServerManager", "Executable", func(c *Configuration) any { return c.Server.BattleServerManager.Executable.Path }},
		{"Server.BattleServerManager", "ExecutableArgs", func(c *Configuration) any { return c.Server.BattleServerManager.Executable.Args }},
	}
}

func gameDocumentFields() []configField {
	return []configField{
		{"Config", "SetupCommand", func(c *Configuration) any { return c.Config.SetupCommand }},
		{"Config", "RevertCommand", func(c *Configuration) any { return c.Config.RevertCommand }},
		{"Config.Certificate", "CanTrustInGame", func(c *Configuration) any { return c.Config.Certificate.CanTrustInGame }},
		{"Client", "Executable", func(c *Configuration) any { return c.Client.Executable.Path }},
		{"Client", "ExecutableArgs", func(c *Configuration) any { return c.Client.Executable.Args }},
		{"Client", "Path", func(c *Configuration) any { return c.Client.Path }},
		{"Client.Isolation", "Metadata", func(c *Configuration) any { return c.Client.Isolation.Metadata }},
		{"Client.Isolation", "Profiles", func(c *Configuration) any { return c.Client.Isolation.Profiles }},
		{"Client.Isolation", "Path", func(c *Configuration) any { return c.Client.Isolation.Path }},
	}
}

// DocumentFields lists the keys a document kind owns, for callers that need to
// report which values a comparison covered.
func DocumentFields(kind DocumentKind) []string {
	fields := documentFields(kind)
	keys := make([]string, 0, len(fields))
	for _, field := range fields {
		keys = append(keys, field.section+"."+field.key)
	}
	return keys
}

func documentFields(kind DocumentKind) []configField {
	switch kind {
	case DocumentKindMain:
		return mainDocumentFields()
	case DocumentKindGame:
		return gameDocumentFields()
	default:
		return nil
	}
}

// saveTemplate starts a missing destination from the template beside it when
// there is one, so a config.game.toml selected outside resources can be saved
// next to itself as config.<game>.toml. It falls back to the shipped template.
func saveTemplate(path string, kind DocumentKind, gameID string) ([]byte, error) {
	if kind == DocumentKindGame {
		sibling := filepath.Join(filepath.Dir(path), "config.game.toml")
		content, err := os.ReadFile(sibling)
		if err == nil {
			return content, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("read game template %s: %w", sibling, err)
		}
	}
	return TemplateDocument(kind, gameID)
}

// SaveDocument writes only the keys whose submitted value differs from the
// initial one. Comments, unknown keys, ordering and untouched values stay as they
// were; an unchanged existing document is left alone.
//
// A missing destination starts from the shipped template of its kind, so a new
// document keeps the template comments and defaults. overwrite is the save-as
// confirmation: an existing destination is refused without it.
func SaveDocument(path string, values Configuration, initial Configuration, kind DocumentKind, gameID string, overwrite bool) error {
	if path == "" {
		return fmt.Errorf("save launcher configuration: no destination path")
	}
	fields := documentFields(kind)
	if fields == nil {
		return fmt.Errorf("save launcher configuration: unknown document kind %q", kind)
	}
	if kind == DocumentKindGame {
		if _, ok := game.InfoFor(gameID); !ok {
			return fmt.Errorf("save launcher configuration: unknown game %q", gameID)
		}
	}

	content, err := os.ReadFile(path)
	exists := err == nil
	if errors.Is(err, os.ErrNotExist) {
		content, err = saveTemplate(path, kind, gameID)
		if err != nil {
			return err
		}
	} else if err != nil {
		return fmt.Errorf("read launcher configuration %s: %w", path, err)
	}
	if exists && !overwrite {
		return fmt.Errorf("save launcher configuration: destination %s already exists", path)
	}

	document, err := tomledit.Parse(content)
	if err != nil {
		return fmt.Errorf("parse launcher configuration %s: %w", path, err)
	}
	changed := false
	for _, field := range fields {
		before := field.get(&initial)
		after := field.get(&values)
		if sameConfigValue(before, after) {
			continue
		}
		changed = true
		if field.section == "Server" && field.key == "Games" && emptyStringSlice(after) {
			// An empty Games list is the documented way to say "serve the
			// launched game", so the key goes instead of being pinned to [].
			if _, err := document.Delete(field.section, field.key); err != nil {
				return fmt.Errorf("remove %s.%s: %w", field.section, field.key, err)
			}
			continue
		}
		if err := document.Ensure(field.section, field.key, formatConfigValue(after)); err != nil {
			return fmt.Errorf("write %s.%s: %w", field.section, field.key, err)
		}
	}
	if !changed && exists {
		return nil
	}
	if exists {
		return tomledit.WriteFile(path, document.Bytes())
	}
	return tomledit.WriteNewFile(path, document.Bytes())
}

func formatConfigValue(value any) string {
	switch typed := value.(type) {
	case string:
		return formatConfigString(typed)
	case bool:
		if typed {
			return "true"
		}
		return "false"
	case int:
		return strconv.Itoa(typed)
	case []string:
		parts := make([]string, len(typed))
		for index, item := range typed {
			parts[index] = formatConfigString(item)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case []int:
		parts := make([]string, len(typed))
		for index, item := range typed {
			parts[index] = strconv.Itoa(item)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	default:
		return fmt.Sprint(value)
	}
}

// formatConfigString uses the templates' single-quoted style, and falls back to
// a double-quoted string only when the value cannot be a literal string.
func formatConfigString(value string) string {
	if !strings.ContainsAny(value, "'\n\r\t") {
		return "'" + value + "'"
	}
	return strconv.Quote(value)
}

func sameConfigValue(before any, after any) bool {
	switch typed := before.(type) {
	case []string:
		other, ok := after.([]string)
		return ok && slices.Equal(typed, other)
	case []int:
		other, ok := after.([]int)
		return ok && slices.Equal(typed, other)
	default:
		return reflect.DeepEqual(before, after)
	}
}

func emptyStringSlice(value any) bool {
	items, ok := value.([]string)
	return ok && len(items) == 0
}
