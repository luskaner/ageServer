package cmd

import "github.com/luskaner/ageServer/server/internal"

// applyProgressionConfig publishes the validated [Progression] switches. The
// decoder already enforces booleans; copying the master and each category
// through one resolver keeps the semantics in one place.
func applyProgressionConfig(cfg *internal.Configuration) {
	internal.ProgressionConfigRuntime = cfg.Progression
}
