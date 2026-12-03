// Package ini edits the small INI files the emulator ships.
//
// It is line based on purpose: ColdClientLoader.ini and configs.*.ini are
// documented as files a person edits by hand, so their comments, key order and
// line endings have to survive the assistant. Only the value of a key the
// assistant owns is replaced, and a missing key is added at the end of its
// section.
package ini

import "strings"

// DetectNewline returns the line ending a document uses.
func DetectNewline(document []byte) string {
	if strings.Contains(string(document), "\r\n") {
		return "\r\n"
	}
	return "\n"
}

// Get returns the value of key in section.
func Get(document []byte, section string, key string) (string, bool) {
	current := ""
	for _, raw := range strings.Split(string(document), "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if line == "" || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			current = strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(line, "["), "]"))
			continue
		}
		if current != strings.ToLower(section) {
			continue
		}
		name, value, found := strings.Cut(line, "=")
		if !found || strings.ToLower(strings.TrimSpace(name)) != strings.ToLower(key) {
			continue
		}
		return strings.TrimSpace(value), true
	}
	return "", false
}

// Set replaces key in section, adding the key or the section when missing.
func Set(document []byte, section string, key string, value string) []byte {
	newline := DetectNewline(document)
	lines := strings.Split(strings.ReplaceAll(string(document), "\r\n", "\n"), "\n")
	current := ""
	sectionStart := -1
	sectionEnd := len(lines)
	for index, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			name := strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(trimmed, "["), "]"))
			if current == strings.ToLower(section) {
				sectionEnd = index
			}
			current = name
			if current == strings.ToLower(section) && sectionStart == -1 {
				sectionStart = index
			}
			continue
		}
		if current != strings.ToLower(section) || sectionStart == -1 {
			continue
		}
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ";") {
			continue
		}
		name, _, found := strings.Cut(trimmed, "=")
		if !found || strings.ToLower(strings.TrimSpace(name)) != strings.ToLower(key) {
			continue
		}
		lines[index] = key + "=" + value
		return []byte(strings.Join(lines, newline))
	}
	if sectionStart == -1 {
		for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
			lines = lines[:len(lines)-1]
		}
		lines = append(lines, "", "["+section+"]", key+"="+value)
		return []byte(strings.Join(lines, newline))
	}
	// After the last value of the section, so the comments that close it keep
	// belonging to what follows.
	insertAt := sectionStart + 1
	for index := sectionStart + 1; index < sectionEnd; index++ {
		trimmed := strings.TrimSpace(lines[index])
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ";") {
			continue
		}
		insertAt = index + 1
	}
	lines = append(lines[:insertAt], append([]string{key + "=" + value}, lines[insertAt:]...)...)
	return []byte(strings.Join(lines, newline))
}

// EnsureTrailingNewline normalises the end of a file so appending to it later
// does not join two keys.
func EnsureTrailingNewline(document []byte) []byte {
	newline := DetectNewline(document)
	return []byte(strings.TrimRight(string(document), "\r\n") + newline)
}
