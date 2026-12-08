//go:build windows

package assistant

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"

	commonExecutor "github.com/luskaner/ageServer/common/executor/exec"
)

// defenderStatus asks Windows Defender whether it is running and whether the
// folder is already excluded. The folder reaches the script through the
// environment, so a path with quotes or spaces needs no escaping.
func defenderStatus(folder string) DefenderInfo {
	info := DefenderInfo{Folder: folder}
	if strings.TrimSpace(folder) == "" {
		return info
	}
	script := strings.Join([]string{
		"$ErrorActionPreference = 'Stop'",
		"try {",
		"  $status = Get-MpComputerStatus",
		"  $preferences = Get-MpPreference",
		"  $identity = [Security.Principal.WindowsIdentity]::GetCurrent()",
		"  $principal = [Security.Principal.WindowsPrincipal]$identity",
		"  $isAdmin = $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)",
		"  $excluded = 0",
		"  $wanted = $env:AGE_EXCLUSION.TrimEnd('\\')",
		"  foreach ($path in $preferences.ExclusionPath) {",
		"    if ($path -and ($path.TrimEnd('\\') -ieq $wanted)) { $excluded = 1 }",
		"  }",
		"  Write-Output 'supported=1'",
		"  Write-Output ('active=' + [int][bool]$status.AntivirusEnabled)",
		"  Write-Output ('excluded=' + $excluded)",
		"  Write-Output ('restricted=' + [int](-not $isAdmin))",
		"} catch { Write-Output 'supported=0' }",
	}, "\n")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
	command.Env = append(os.Environ(), "AGE_EXCLUSION="+folder)
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	output, err := command.Output()
	if err != nil {
		return info
	}
	for line := range strings.SplitSeq(string(output), "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch key {
		case "supported":
			info.Supported = value == "1"
		case "active":
			info.Active = value == "1"
		case "excluded":
			info.Excluded = value == "1"
		case "restricted":
			info.Restricted = value == "1"
		}
	}
	return info
}

// defenderExec runs the elevated command. It is a variable so tests can assert
// what the shared executor is asked to do without opening a UAC prompt.
var defenderExec = func(options commonExecutor.Options) *commonExecutor.Result {
	return options.Exec()
}

// addDefenderExclusion runs Add-MpPreference in an elevated PowerShell through
// the shared executor, which owns the platform's elevation mechanism. The
// elevated process also reads the exclusion list back: a standard user cannot
// read it with Get-MpPreference, so verifying from this process would report a
// false failure after a successful add. The command is encoded so the folder's
// characters never reach a command line.
func addDefenderExclusion(folder string) error {
	wanted := strings.TrimRight(folder, `\`)
	script := strings.Join([]string{
		"$ErrorActionPreference = 'Stop'",
		"Add-MpPreference -ExclusionPath " + powerShellLiteral(folder) + " -ErrorAction Stop",
		"$wanted = " + powerShellLiteral(wanted),
		"$found = $false",
		"foreach ($path in @((Get-MpPreference -ErrorAction Stop).ExclusionPath)) {",
		`  if ($path -and ($path.TrimEnd('\') -ieq $wanted)) { $found = $true; break }`,
		"}",
		"if (-not $found) { throw 'The exclusion is not present after Add-MpPreference.' }",
	}, "\n")
	encoded := base64.StdEncoding.EncodeToString(utf16LE(script))
	result := defenderExec(commonExecutor.Options{
		File:           "powershell.exe",
		SpecialFile:    true,
		UseWorkingPath: true,
		AsAdmin:        true,
		Wait:           true,
		ExitCode:       true,
		Args:           []string{"-NoProfile", "-NonInteractive", "-EncodedCommand", encoded},
	})
	if result.Err != nil {
		return fmt.Errorf("Windows did not add the exclusion: %w", result.Err)
	}
	if result.ExitCode != 0 {
		return fmt.Errorf("Windows did not add the exclusion: PowerShell exited with code %d", result.ExitCode)
	}
	return nil
}

// powerShellLiteral quotes a value for a PowerShell single-quoted string. A
// single quote is escaped by doubling it; every other character is literal.
func powerShellLiteral(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

// utf16LE is the encoding PowerShell's -EncodedCommand expects.
func utf16LE(text string) []byte {
	units := utf16.Encode([]rune(text))
	raw := make([]byte, 0, len(units)*2)
	for _, unit := range units {
		raw = append(raw, byte(unit), byte(unit>>8))
	}
	return raw
}
