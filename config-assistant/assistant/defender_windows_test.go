//go:build windows

package assistant

import (
	"encoding/base64"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	commonExecutor "github.com/luskaner/ageServer/common/executor/exec"
)

func TestPowerShellLiteral(t *testing.T) {
	tests := []struct {
		value string
		want  string
	}{
		{`C:\Games\AoE2DE`, `'C:\Games\AoE2DE'`},
		{`C:\Games\O'Brien`, `'C:\Games\O''Brien'`},
		{`C:\Games\$profile`, `'C:\Games\$profile'`},
	}
	for _, test := range tests {
		if got := powerShellLiteral(test.value); got != test.want {
			t.Errorf("powerShellLiteral(%q) = %q, want %q", test.value, got, test.want)
		}
	}
}

func TestAddDefenderExclusionUsesSharedExecutor(t *testing.T) {
	previous := defenderExec
	t.Cleanup(func() { defenderExec = previous })

	var got commonExecutor.Options
	defenderExec = func(options commonExecutor.Options) *commonExecutor.Result {
		got = options
		return &commonExecutor.Result{}
	}
	folder := `C:\Games\O'Brien`
	if err := addDefenderExclusion(folder); err != nil {
		t.Fatalf("addDefenderExclusion() error = %v", err)
	}
	if got.File != "powershell.exe" || !got.SpecialFile {
		t.Errorf("executor file = %q special=%v, want powershell.exe as a special file", got.File, got.SpecialFile)
	}
	if !got.AsAdmin || !got.Wait || !got.ExitCode || !got.UseWorkingPath {
		t.Errorf("executor options = %+v, want admin, wait, exit code and the current working path", got)
	}
	index := slices.Index(got.Args, "-EncodedCommand")
	if index < 0 || index+1 >= len(got.Args) {
		t.Fatalf("executor args = %v, want an -EncodedCommand", got.Args)
	}
	decoded, err := base64.StdEncoding.DecodeString(got.Args[index+1])
	if err != nil {
		t.Fatalf("decode the encoded command: %v", err)
	}
	script := utf16LEString(decoded)
	want := strings.Join([]string{
		"$ErrorActionPreference = 'Stop'",
		"Add-MpPreference -ExclusionPath 'C:\\Games\\O''Brien' -ErrorAction Stop",
		"$wanted = 'C:\\Games\\O''Brien'",
		"$found = $false",
		"foreach ($path in @((Get-MpPreference -ErrorAction Stop).ExclusionPath)) {",
		`  if ($path -and ($path.TrimEnd('\') -ieq $wanted)) { $found = $true; break }`,
		"}",
		"if (-not $found) { throw 'The exclusion is not present after Add-MpPreference.' }",
	}, "\n")
	if script != want {
		t.Errorf("encoded command = %q, want %q", script, want)
	}
}

func TestAddDefenderExclusionReportsPowerShellFailure(t *testing.T) {
	previous := defenderExec
	t.Cleanup(func() { defenderExec = previous })
	defenderExec = func(commonExecutor.Options) *commonExecutor.Result {
		return &commonExecutor.Result{ExitCode: 1}
	}
	err := addDefenderExclusion(`C:\Games\AoE2DE`)
	if err == nil || !strings.Contains(err.Error(), "PowerShell exited with code 1") {
		t.Fatalf("addDefenderExclusion() error = %v, want the PowerShell exit code", err)
	}
}

// utf16LEString decodes the little-endian UTF-16 payload of -EncodedCommand.
func utf16LEString(raw []byte) string {
	units := make([]uint16, 0, len(raw)/2)
	for index := 0; index+1 < len(raw); index += 2 {
		units = append(units, uint16(raw[index])|uint16(raw[index+1])<<8)
	}
	return string(utf16.Decode(units))
}
