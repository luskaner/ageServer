package main

import "testing"

func TestFileVersionStringUsesThreeReleaseComponents(t *testing.T) {
	if got := fileVersionString(0x00020001, 0x00000005); got != "v2.1.0" {
		t.Fatalf("fileVersionString = %q, want v2.1.0", got)
	}
}
