//go:build linux

package main

import (
	"fmt"
	"net/url"
	"os/exec"
	"strings"
)

func openURL(raw string) error {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return fmt.Errorf("open %s: not an http(s) URL", raw)
	}
	if err := exec.Command("xdg-open", parsed.String()).Start(); err != nil {
		return fmt.Errorf("open %s: %w", raw, err)
	}
	return nil
}
