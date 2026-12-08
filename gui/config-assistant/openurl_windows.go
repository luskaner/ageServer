//go:build windows

package main

import (
	"fmt"
	"net/url"
	"os/exec"
	"strings"
)

// openURL hands a URL to the default browser. Explorer is the file manager, not
// the browser: passing it a URL opened a folder and left Steam's sign-in waiting
// for an answer that could never arrive.
func openURL(raw string) error {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return fmt.Errorf("open %s: not an http(s) URL", raw)
	}
	command := exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", parsed.String())
	if err := command.Start(); err != nil {
		return fmt.Errorf("open %s: %w", raw, err)
	}
	_ = command.Process.Release()
	return nil
}
