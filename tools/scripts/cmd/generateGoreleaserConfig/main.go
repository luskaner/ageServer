package main

import (
	"errors"
	"os"
	"slices"
	"strings"

	"scripts/internal/goreleaser"
)

// tokenSeparators split one argument into tokens: archive names are separated
// by commas, and Task can keep "--all server" in a single argument.
const tokenSeparators = ", \t"

// options are the platform flags of the tool. Without one the configuration
// keeps only the host OS and architecture, as `task build` does.
type options struct {
	// all writes the configuration for every supported platform.
	all bool
	// optimized also targets the best instruction set the host CPU supports,
	// which only makes sense for this PC.
	optimized bool
	// noGUI leaves the graphical applications out of the archives; they ship
	// by default on every system where they work.
	noGUI bool
}

// validate rejects the flag combinations that contradict each other.
func (o options) validate() error {
	if o.all && o.optimized {
		return errors.New("--all and --optimized contradict each other: --optimized builds for this PC only")
	}
	return nil
}

// parseArgs reads the positional arguments of the tool:
//
//	[1] GOROOT_LEGACY, or a flag/archive name when no legacy toolchain is given
//	[2..] "--all", "--optimized", "--no-gui" and/or a comma-separated list of archive names
//
// Without archive names every archive is generated.
func parseArgs(args []string) (archives []string, opts options) {
	rest := args
	if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
		// The legacy toolchain root stays os.Args[1]: WindowsLegacy.Tool reads it there.
		rest = rest[1:]
	}
	for _, arg := range rest {
		tokens := strings.FieldsFunc(arg, func(r rune) bool {
			return strings.ContainsRune(tokenSeparators, r)
		})
		for _, token := range tokens {
			token = strings.ToLower(token)
			switch token {
			case "--all", "-all":
				opts.all = true
			case "--optimized", "-optimized":
				opts.optimized = true
			case "--no-gui", "-no-gui":
				opts.noGUI = true
			default:
				if !slices.Contains(archives, token) {
					archives = append(archives, token)
				}
			}
		}
	}
	return archives, opts
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		panic(err)
	}
}

func run(args []string) error {
	archives, opts := parseArgs(args)
	if err := opts.validate(); err != nil {
		return err
	}
	switch {
	case opts.optimized && opts.noGUI:
		return goreleaser.GenerateOptimizedNoGUI(archives...)
	case opts.optimized:
		return goreleaser.GenerateOptimized(archives...)
	case opts.all && opts.noGUI:
		return goreleaser.GenerateNoGUI(archives...)
	case opts.all:
		return goreleaser.Generate(archives...)
	case opts.noGUI:
		return goreleaser.GenerateCurrentNoGUI(archives...)
	default:
		return goreleaser.GenerateCurrent(archives...)
	}
}
