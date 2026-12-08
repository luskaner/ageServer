package main

import "testing"

func TestEditorEnvironmentDropsTheAssistantMCPPort(t *testing.T) {
	got := editorEnvironment([]string{
		"PATH=/bin",
		"WAILS_MCP=1",
		"WAILS_MCP_PORT=9100",
		"HOME=/tmp",
	})
	if len(got) != 2 || got[0] != "PATH=/bin" || got[1] != "HOME=/tmp" {
		t.Fatalf("editorEnvironment() = %v", got)
	}
}
