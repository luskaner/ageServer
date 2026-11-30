// Package tomledit edits TOML documents without rewriting them: only the
// bytes of the values that change are replaced, and new keys are inserted next
// to the section they belong to. Comments, key order, unknown keys and the
// original line endings stay where they were.
package tomledit

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/pelletier/go-toml/v2/unstable"
)

// Table is a table header of a document and the byte offset where it starts.
type Table struct {
	Path       string
	Offset     int
	ArrayTable bool
}

// Document is a TOML document being edited. A Document is not safe for
// concurrent use.
type Document struct {
	content []byte
	newline string
}

// Parse validates content and returns a document that can be edited. The
// returned document owns a copy of content.
func Parse(content []byte) (*Document, error) {
	if _, err := Tables(content); err != nil {
		return nil, err
	}
	return &Document{
		content: append([]byte(nil), content...),
		newline: detectNewline(content),
	}, nil
}

// Bytes returns the current content of the document.
func (d *Document) Bytes() []byte {
	return append([]byte(nil), d.content...)
}

// Tables lists the table headers of a document in order. A path can start
// several tables (`[[Games.age2.BattleServers]]` repeats once per server), so
// every header is returned as its own entry.
func Tables(content []byte) ([]Table, error) {
	parser := &unstable.Parser{KeepComments: true}
	parser.Reset(content)
	var tables []Table
	seen := make(map[string]int)
	for parser.NextExpression() {
		expression := parser.Expression()
		if expression.Kind != unstable.Table && expression.Kind != unstable.ArrayTable {
			continue
		}
		path := nodePath(expression)
		arrayTable := expression.Kind == unstable.ArrayTable
		key := fmt.Sprintf("%t:%s", arrayTable, path)
		occurrence := seen[key]
		seen[key]++
		// The unstable parser does not fill Raw for table headers, so the
		// offset is taken from the header line itself.
		offset, err := tableHeaderOffset(content, path, arrayTable, occurrence)
		if err != nil {
			return nil, err
		}
		tables = append(tables, Table{Path: path, Offset: offset, ArrayTable: arrayTable})
	}
	if err := parser.Error(); err != nil {
		return nil, fmt.Errorf("invalid TOML: %w", err)
	}
	return tables, nil
}

// Set replaces the value assigned to key inside section. The rest of the line,
// including an inline comment, stays as it was. It reports an error when the
// key is not in the document; Ensure adds it in that case.
func (d *Document) Set(section string, key string, replacement string) error {
	parser := &unstable.Parser{KeepComments: true}
	parser.Reset(d.content)
	current := ""
	for parser.NextExpression() {
		expression := parser.Expression()
		switch expression.Kind {
		case unstable.Table, unstable.ArrayTable:
			current = nodePath(expression)
		case unstable.KeyValue:
			if current != section || nodeKey(expression) != key {
				continue
			}
			raw := expression.Raw
			rawContent := d.content[raw.Offset : raw.Offset+raw.Length]
			equals := bytes.IndexByte(rawContent, '=')
			if equals < 0 {
				return fmt.Errorf("key %s.%s has no assignment", section, key)
			}
			valueOffset := int(raw.Offset) + equals + 1
			for valueOffset < len(d.content) && (d.content[valueOffset] == ' ' || d.content[valueOffset] == '\t') {
				valueOffset++
			}
			valueEnd := int(raw.Offset + raw.Length)
			for valueEnd > valueOffset && (d.content[valueEnd-1] == ' ' || d.content[valueEnd-1] == '\t' || d.content[valueEnd-1] == '\r' || d.content[valueEnd-1] == '\n') {
				valueEnd--
			}
			replacementBytes := []byte(replacement)
			updated := make([]byte, 0, len(d.content)-(valueEnd-valueOffset)+len(replacementBytes))
			updated = append(updated, d.content[:valueOffset]...)
			updated = append(updated, replacementBytes...)
			updated = append(updated, d.content[valueEnd:]...)
			d.content = updated
			return nil
		}
	}
	if err := parser.Error(); err != nil {
		return fmt.Errorf("invalid TOML: %w", err)
	}
	notFoundSection := section
	if notFoundSection == "" {
		notFoundSection = "root"
	}
	return fmt.Errorf("%s.%s was not found", notFoundSection, key)
}

// Ensure replaces an editable value, adding the key (and the table that holds
// it) when an older document does not have it yet.
func (d *Document) Ensure(section string, key string, replacement string) error {
	found, err := d.Has(section, key)
	if err != nil {
		return err
	}
	if found {
		return d.Set(section, key, replacement)
	}
	tables, err := Tables(d.content)
	if err != nil {
		return err
	}
	line := key + " = " + replacement + d.newline
	if section == "" {
		// Root keys have to stay above the first table.
		insertAt := len(d.content)
		if len(tables) > 0 {
			insertAt = tables[0].Offset
		}
		d.content = insertDocumentLine(d.content, insertAt, line, d.newline)
		return nil
	}
	sectionIndex := -1
	for index, table := range tables {
		if table.Path == section && !table.ArrayTable {
			sectionIndex = index
			break
		}
	}
	if sectionIndex == -1 {
		// The table is missing too. It goes next to its siblings ([Games.age3]
		// with the other games), before whatever closes that group, so the
		// document keeps reading in order; when the group is missing as well it
		// is appended at the end.
		block := "[" + section + "]" + d.newline + line
		if dot := strings.LastIndex(section, "."); dot >= 0 {
			parent := section[:dot]
			last := -1
			for index, table := range tables {
				if table.Path == parent || strings.HasPrefix(table.Path, parent+".") {
					last = index
				}
			}
			if last >= 0 {
				end := len(d.content)
				if last+1 < len(tables) {
					end = tables[last+1].Offset
				}
				insertAt := blockCutEnd(d.content, tableBlock{start: tables[last].Offset, end: end})
				d.content = insertDocumentLine(d.content, insertAt, block, d.newline)
				return nil
			}
		}
		if len(d.content) > 0 && d.content[len(d.content)-1] != '\n' {
			d.content = append(d.content, '\n')
		}
		d.content = append(d.content, []byte(d.newline+block)...)
		return nil
	}
	// Insert the key after the last key of its table, before the comments that
	// close it and before the next header.
	d.content = insertTableLine(d.content, d.sectionInsertOffset(tables, sectionIndex), line, d.newline)
	return nil
}

// sectionInsertOffset is where a key added to an existing table goes: after the
// last key/value of the table, so comments that close the table keep belonging
// to what follows. A table with no keys gets the new key after its header.
func (d *Document) sectionInsertOffset(tables []Table, index int) int {
	start := tables[index].Offset
	end := len(d.content)
	if index+1 < len(tables) {
		end = tables[index+1].Offset
	}
	block := d.content[start:end]
	parser := &unstable.Parser{KeepComments: true}
	parser.Reset(block)
	section := ""
	at := 0
	for parser.NextExpression() {
		expression := parser.Expression()
		switch expression.Kind {
		case unstable.Table, unstable.ArrayTable:
			section = nodePath(expression)
		case unstable.KeyValue:
			if section != tables[index].Path {
				continue
			}
			position := int(expression.Raw.Offset + expression.Raw.Length)
			for position < len(block) && block[position] != '\n' {
				position++
			}
			if position < len(block) {
				position++
			}
			at = start + position
		}
	}
	if at != 0 {
		return at
	}
	position := 0
	for position < len(block) && block[position] != '\n' {
		position++
	}
	if position < len(block) {
		position++
	}
	return start + position
}

// Delete removes key from section, together with the rest of its line. It
// reports whether the key was there.
func (d *Document) Delete(section string, key string) (bool, error) {
	parser := &unstable.Parser{KeepComments: true}
	parser.Reset(d.content)
	current := ""
	for parser.NextExpression() {
		expression := parser.Expression()
		switch expression.Kind {
		case unstable.Table, unstable.ArrayTable:
			current = nodePath(expression)
		case unstable.KeyValue:
			if current != section || nodeKey(expression) != key {
				continue
			}
			start := int(expression.Raw.Offset)
			end := start + int(expression.Raw.Length)
			for end < len(d.content) && d.content[end] != '\n' {
				end++
			}
			if end < len(d.content) {
				end++
			}
			updated := make([]byte, 0, len(d.content)-(end-start))
			updated = append(updated, d.content[:start]...)
			updated = append(updated, d.content[end:]...)
			d.content = updated
			return true, nil
		}
	}
	if err := parser.Error(); err != nil {
		return false, fmt.Errorf("invalid TOML: %w", err)
	}
	return false, nil
}

// Has reports whether section assigns key.
func (d *Document) Has(section string, key string) (bool, error) {
	parser := &unstable.Parser{KeepComments: true}
	parser.Reset(d.content)
	current := ""
	for parser.NextExpression() {
		expression := parser.Expression()
		switch expression.Kind {
		case unstable.Table, unstable.ArrayTable:
			current = nodePath(expression)
		case unstable.KeyValue:
			if current == section && nodeKey(expression) == key {
				return true, nil
			}
		}
	}
	if err := parser.Error(); err != nil {
		return false, fmt.Errorf("invalid TOML: %w", err)
	}
	return false, nil
}

// tableBlock is a table header and the byte range it owns: from the header to
// where the next table starts (or the end of the document).
type tableBlock struct {
	start int
	end   int
}

// documentLine is one line of a range of a document, with where it starts.
type documentLine struct {
	start int
	text  string
}

// linesOf splits a range of a document into trimmed lines.
func linesOf(content []byte, start, end int) []documentLine {
	var lines []documentLine
	for index := start; index < end; {
		lineEnd := end
		if next := bytes.IndexByte(content[index:end], '\n'); next >= 0 {
			lineEnd = index + next + 1
		}
		lines = append(lines, documentLine{
			start: index,
			text:  strings.TrimSpace(string(content[index:lineEnd])),
		})
		index = lineEnd
	}
	return lines
}

// blockCutEnd narrows where a block ends so the comments that follow it stay: a
// run of comment lines separated from the block by a blank line describes what
// comes next, not the block being removed.
func blockCutEnd(content []byte, block tableBlock) int {
	lines := linesOf(content, block.start, block.end)
	last := len(lines) - 1
	for last >= 0 && lines[last].text == "" {
		last--
	}
	if last < 0 || !strings.HasPrefix(lines[last].text, "#") {
		return block.end
	}
	first := last
	for first > 0 && strings.HasPrefix(lines[first-1].text, "#") {
		first--
	}
	if first == 0 || lines[first-1].text != "" {
		return block.end
	}
	return lines[first].start
}

// insertDocumentLine inserts a complete TOML line at the given offset, keeping
// it on a line of its own and away from the line that follows it.
func insertDocumentLine(content []byte, offset int, line string, newline string) []byte {
	prefix := ""
	if offset > 0 && content[offset-1] != '\n' {
		prefix = newline
	}
	suffix := ""
	if offset < len(content) {
		// A blank line separates the new key from the table header that follows.
		suffix = newline
	}
	updated := make([]byte, 0, len(content)+len(prefix)+len(line)+len(suffix))
	updated = append(updated, content[:offset]...)
	updated = append(updated, prefix...)
	updated = append(updated, line...)
	updated = append(updated, suffix...)
	updated = append(updated, content[offset:]...)
	return updated
}

// insertTableLine inserts a key at the end of an existing table without the
// blank line insertDocumentLine adds before a following table.
func insertTableLine(content []byte, offset int, line string, newline string) []byte {
	prefix := ""
	if offset > 0 && content[offset-1] != '\n' {
		prefix = newline
	}
	updated := make([]byte, 0, len(content)+len(prefix)+len(line))
	updated = append(updated, content[:offset]...)
	updated = append(updated, prefix...)
	updated = append(updated, line...)
	updated = append(updated, content[offset:]...)
	return updated
}

// tableHeaderOffset finds the byte offset of the `[path]` (or `[[path]]`) line
// that starts a table. Matching whole lines, and not the first occurrence of
// the header text, keeps headers quoted inside comments from being taken for
// the table itself.
func tableHeaderOffset(content []byte, path string, arrayTable bool, occurrence int) (int, error) {
	header := "[" + path + "]"
	if arrayTable {
		header = "[[" + path + "]]"
	}
	found := 0
	offset := 0
	for offset < len(content) {
		next := bytes.IndexByte(content[offset:], '\n')
		var line []byte
		if next < 0 {
			line = content[offset:]
			next = len(content)
		} else {
			line = content[offset : offset+next]
			next = offset + next + 1
		}
		trimmed := strings.TrimSpace(string(line))
		if strings.HasPrefix(trimmed, header) {
			// A table header may be followed by a comment on the same line.
			rest := strings.TrimSpace(trimmed[len(header):])
			if rest == "" || strings.HasPrefix(rest, "#") {
				if found == occurrence {
					return offset, nil
				}
				found++
			}
		}
		offset = next
	}
	return 0, fmt.Errorf("table %s occurrence %d was not found", header, occurrence)
}

// nodeKey returns the first key component from an AST node.
func nodeKey(node *unstable.Node) string {
	keys := node.Key()
	if !keys.Next() {
		return ""
	}
	return string(keys.Node().Data)
}

// nodePath returns all key components from an AST table node.
func nodePath(node *unstable.Node) string {
	keys := node.Key()
	var parts []string
	for keys.Next() {
		parts = append(parts, string(keys.Node().Data))
	}
	return strings.Join(parts, ".")
}

// detectNewline returns the line ending a document uses for new lines.
func detectNewline(content []byte) string {
	if index := bytes.IndexByte(content, '\n'); index > 0 && content[index-1] == '\r' {
		return "\r\n"
	}
	return "\n"
}
