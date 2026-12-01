package main

import (
	"flag"
	"fmt"
	"io"
	"path/filepath"
)

// parseStartupPath reads the one positional argument the app accepts:
//
//	battle-server-config path/to/config.age2.toml
//
// With no argument the load screen is shown.
func parseStartupPath(args []string) (string, error) {
	fs := flag.NewFlagSet("battle-server-config", flag.ContinueOnError)
	// A window has no console, so a usage message would go nowhere.
	fs.SetOutput(io.Discard)
	if err := fs.Parse(args); err != nil {
		return "", err
	}
	if fs.NArg() == 0 {
		return "", nil
	}
	if fs.NArg() > 1 {
		return "", fmt.Errorf("unexpected argument %q", fs.Arg(1))
	}
	path, err := filepath.Abs(fs.Arg(0))
	if err != nil {
		return "", fmt.Errorf("resolve configuration path: %w", err)
	}
	return path, nil
}
