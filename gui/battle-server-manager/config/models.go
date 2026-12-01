package main

import (
	"github.com/luskaner/ageServer/common/bsManagerConfig"
	"github.com/luskaner/ageServer/common/game"
)

// ValidationError is one issue of a document. Severity is "error" or
// "warning"; Field is the TOML key the row edits.
type ValidationError struct {
	Severity string `json:"severity"`
	Field    string `json:"field"`
	Message  string `json:"message"`
}

// GameDocument tells the load screen where a game's document lives and whether
// it exists yet.
type GameDocument struct {
	Game   game.Info `json:"game"`
	Path   string    `json:"path"`
	Exists bool      `json:"exists"`
}

// Document is one loaded config.<game>.toml. Content is the exact text on
// disk: Save uses it as the base so comments and unknown keys survive.
type Document struct {
	Path             string                        `json:"path"`
	Game             string                        `json:"game"`
	SuggestedName    string                        `json:"suggestedName"`
	New              bool                          `json:"new"`
	Content          string                        `json:"content"`
	Config           bsManagerConfig.Configuration `json:"config"`
	ValidationErrors []ValidationError             `json:"validationErrors"`
}
