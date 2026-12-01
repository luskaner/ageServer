package main

import (
	_ "embed"
	"fmt"

	"github.com/luskaner/ageServer/common/tomledit"
)

// The manager's template is copied into this module because go:embed cannot
// cross module boundaries. A test keeps the copy identical to
// battle-server-manager/resources/config.game.toml.
//
//go:embed resources/config.game.toml
var templateContent []byte

// newTemplate returns a new per-game document. It is the shipped template so
// its comments explain every setting, with the example executable path replaced
// by the manager's automatic default.
func newTemplate() (string, error) {
	document, err := tomledit.Parse(templateContent)
	if err != nil {
		return "", fmt.Errorf("parse battle server manager template: %w", err)
	}
	if err := document.Ensure("Executable", "Path", "'auto'"); err != nil {
		return "", fmt.Errorf("prepare battle server manager template: %w", err)
	}
	return string(document.Bytes()), nil
}
