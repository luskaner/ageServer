package main

import (
	"slices"
	"testing"
)

func TestParseArgs(t *testing.T) {
	tests := []struct {
		name      string
		args      []string
		archives  []string
		all       bool
		optimized bool
		noGUI     bool
	}{
		{
			name: "legacy root only",
			args: []string{"/legacy"},
		},
		{
			name: "all after the legacy root",
			args: []string{"/legacy", "--all"},
			all:  true,
		},
		{
			name: "all as the first argument",
			args: []string{"--all"},
			all:  true,
		},
		{
			name: "short all",
			args: []string{"/legacy", "-all"},
			all:  true,
		},
		{
			name:     "archive list",
			args:     []string{"/legacy", "server, battle-server-manager"},
			archives: []string{"server", "battle-server-manager"},
		},
		{
			name:     "all with an archive list",
			args:     []string{"/legacy", "--all", "server,launcher"},
			archives: []string{"server", "launcher"},
			all:      true,
		},
		{
			name:     "all and archives in one argument",
			args:     []string{"/legacy", "--all server,full"},
			archives: []string{"server", "full"},
			all:      true,
		},
		{
			name:      "optimized",
			args:      []string{"/legacy", "--optimized"},
			optimized: true,
		},
		{
			name:      "optimized with an archive list",
			args:      []string{"/legacy", "--optimized", "server,launcher"},
			archives:  []string{"server", "launcher"},
			optimized: true,
		},
		{
			name:      "optimized as the first argument",
			args:      []string{"--optimized"},
			optimized: true,
		},
		{
			name:  "no gui",
			args:  []string{"/legacy", "--no-gui"},
			noGUI: true,
		},
		{
			name:     "no gui with an archive list",
			args:     []string{"/legacy", "--no-gui", "server,launcher"},
			archives: []string{"server", "launcher"},
			noGUI:    true,
		},
		{
			name:      "optimized and no gui",
			args:      []string{"/legacy", "--optimized", "--no-gui"},
			optimized: true,
			noGUI:     true,
		},
		{
			name:  "all and no gui",
			args:  []string{"/legacy", "--all", "--no-gui"},
			all:   true,
			noGUI: true,
		},
		{
			name:     "repeated archive",
			args:     []string{"/legacy", "full,full"},
			archives: []string{"full"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			archives, opts := parseArgs(test.args)
			if !slices.Equal(archives, test.archives) {
				t.Errorf("archives = %v, want %v", archives, test.archives)
			}
			if opts.all != test.all {
				t.Errorf("all = %t, want %t", opts.all, test.all)
			}
			if opts.optimized != test.optimized {
				t.Errorf("optimized = %t, want %t", opts.optimized, test.optimized)
			}
			if opts.noGUI != test.noGUI {
				t.Errorf("noGUI = %t, want %t", opts.noGUI, test.noGUI)
			}
		})
	}
}

func TestOptionsValidate(t *testing.T) {
	tests := []struct {
		name    string
		options options
		wantErr bool
	}{
		{name: "this PC"},
		{name: "all", options: options{all: true}},
		{name: "optimized", options: options{optimized: true}},
		{name: "all and optimized", options: options{all: true, optimized: true}, wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := test.options.validate()
			if (err != nil) != test.wantErr {
				t.Errorf("validate() error = %v, wantErr %t", err, test.wantErr)
			}
		})
	}
}
