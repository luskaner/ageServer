package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/common/bsManagerConfig"
	"github.com/luskaner/ageServer/common/game"
)

// validateConfiguration reports the checks an editor can make without starting
// the manager. Region/name uniqueness and port availability need the running
// servers and are left to the manager.
func validateConfiguration(gameID string, configuration bsManagerConfig.Configuration, path string) []ValidationError {
	var issues []ValidationError
	add := func(severity, field, message string) {
		issues = append(issues, ValidationError{Severity: severity, Field: field, Message: message})
	}

	for _, value := range []struct {
		field string
		value string
	}{
		{"Region", configuration.Region},
		{"Name", configuration.Name},
		{"Host", configuration.Host},
		{"CertsPath", configuration.CertsPath},
		{"Executable.Path", configuration.Executable.Path},
	} {
		if strings.TrimSpace(value.value) == "" {
			add("error", value.field, "cannot be empty; use 'auto' or a value.")
		}
	}

	ports := []struct {
		field string
		value int
		used  bool
	}{
		{"Ports.Bs", configuration.Ports.Bs, true},
		{"Ports.WebSocket", configuration.Ports.WebSocket, true},
		{"Ports.OutOfBand", configuration.Ports.OutOfBand, gameID != game.AoE1},
	}
	seen := make(map[int]string)
	for _, port := range ports {
		if port.value < 0 || port.value > 65535 {
			add("error", port.field, "must be between 0 and 65535; 0 lets the manager choose a free port.")
			continue
		}
		if !port.used || port.value == 0 {
			continue
		}
		if other, ok := seen[port.value]; ok {
			add("error", port.field, fmt.Sprintf("must differ from %s; both are set to %d.", other, port.value))
			continue
		}
		seen[port.value] = port.field
	}
	if gameID == game.AoE1 && configuration.Ports.OutOfBand != 0 {
		add("warning", "Ports.OutOfBand", "is ignored for Age of Empires: DE.")
	}

	args, err := common.ParseCommandArgsFromSlice(configuration.Executable.ExtraArgs, nil, true)
	if err != nil {
		add("error", "Executable.ExtraArgs", "cannot be parsed: "+err.Error())
	} else {
		warned := make(map[string]bool)
		for _, arg := range args {
			flag, owned := bsManagerConfig.IsOwnedFlag(arg)
			if !owned || warned[flag] {
				continue
			}
			warned[flag] = true
			add("warning", "Executable.ExtraArgs", fmt.Sprintf("%s is added by the manager already; the extra copy may be ignored.", flag))
		}
	}

	if configuration.Executable.Path != bsManagerConfig.Auto &&
		strings.TrimSpace(configuration.Executable.Path) != "" {
		executable := os.ExpandEnv(configuration.Executable.Path)
		if info, err := os.Stat(executable); err != nil {
			add("warning", "Executable.Path", "does not exist on this PC; the manager will fail to start the battle server.")
		} else if info.IsDir() {
			add("warning", "Executable.Path", "is a folder; the manager expects the executable file.")
		}
	}
	if configuration.CertsPath != bsManagerConfig.Auto && strings.TrimSpace(configuration.CertsPath) != "" {
		certsPath := os.ExpandEnv(configuration.CertsPath)
		if info, err := os.Stat(certsPath); err != nil {
			add("warning", "CertsPath", "does not exist on this PC.")
		} else if !info.IsDir() {
			add("warning", "CertsPath", "is not a folder.")
		} else {
			for _, name := range expectedCertificateFiles(gameID) {
				if _, err := os.Stat(filepath.Join(certsPath, name)); err != nil {
					add("warning", "CertsPath", fmt.Sprintf("does not contain %s.", name))
				}
			}
		}
	}
	if path != "" {
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			add("error", "Path", "is a folder, not a configuration file.")
		}
	}

	return issues
}

// expectedCertificateFiles is the pair the manager reads for this game.
func expectedCertificateFiles(gameID string) []string {
	if gameID == game.AoE4 || gameID == game.AoM {
		return []string{common.Cert, common.Key}
	}
	return []string{common.SelfSignedCert, common.SelfSignedKey}
}

func hasBlockingErrors(issues []ValidationError) bool {
	for _, issue := range issues {
		if issue.Severity == "error" {
			return true
		}
	}
	return false
}

func blockingError(issues []ValidationError) error {
	var messages []string
	for _, issue := range issues {
		if issue.Severity == "error" {
			messages = append(messages, issue.Field+": "+issue.Message)
		}
	}
	return fmt.Errorf("configuration has errors: %s", strings.Join(messages, "; "))
}
