package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/luskaner/ageServer/common/bsManagerConfig"
	"github.com/luskaner/ageServer/common/tomledit"
	"github.com/pelletier/go-toml/v2"
)

// parseConfiguration reads a document over the manager defaults: a missing
// key means the value the manager would apply, while a key written as an empty
// string stays empty and is reported by validation.
func parseConfiguration(content []byte) (bsManagerConfig.Configuration, error) {
	configuration := bsManagerConfig.Defaults()
	if err := toml.Unmarshal(content, &configuration); err != nil {
		return bsManagerConfig.Configuration{}, fmt.Errorf("parse battle server manager configuration: %w", err)
	}
	configuration.Normalize()
	return configuration, nil
}

// applyConfiguration writes the form values into the original document. Only
// the value bytes change: comments, unknown keys, ordering and line endings are
// kept by tomledit.
func applyConfiguration(base string, configuration bsManagerConfig.Configuration) (string, error) {
	document, err := tomledit.Parse([]byte(base))
	if err != nil {
		return "", fmt.Errorf("parse battle server manager document: %w", err)
	}
	values := []struct {
		section string
		key     string
		value   string
	}{
		{"", "Region", quote(configuration.Region)},
		{"", "Name", quote(configuration.Name)},
		{"", "Host", quote(configuration.Host)},
		{"", "CertsPath", quote(configuration.CertsPath)},
		{"Executable", "Path", quote(configuration.Executable.Path)},
		{"Executable", "ExtraArgs", stringList(configuration.Executable.ExtraArgs)},
		{"Ports", "Bs", strconv.Itoa(configuration.Ports.Bs)},
		{"Ports", "WebSocket", strconv.Itoa(configuration.Ports.WebSocket)},
		{"Ports", "OutOfBand", strconv.Itoa(configuration.Ports.OutOfBand)},
	}
	for _, entry := range values {
		if err := document.Ensure(entry.section, entry.key, entry.value); err != nil {
			return "", fmt.Errorf("write %s.%s: %w", entry.section, entry.key, err)
		}
	}
	return string(document.Bytes()), nil
}

// quote writes a TOML string with the form that needs the fewest escapes. A
// Windows path stays readable in single quotes; a value that contains one uses
// a basic string with proper escaping.
func quote(value string) string {
	if !strings.ContainsAny(value, "'\r\n") {
		return "'" + value + "'"
	}
	return strconv.Quote(value)
}

func stringList(values []string) string {
	if len(values) == 0 {
		return "[]"
	}
	quoted := make([]string, 0, len(values))
	for _, value := range values {
		quoted = append(quoted, quote(value))
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}
