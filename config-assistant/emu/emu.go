// Package emu writes the emulator installation the README describes: the four
// files of gbe_fork, the dlls folder with this repository's DLLs, and the
// steam_settings the game reads.
//
// Every write is idempotent. A re-run reads what is already there and merges:
// the user's DLC selection and account values are kept, comments and keys the
// emulator adds survive, and a file that is about to change is backed up first.
package emu

import (
	"errors"
	"fmt"
	"maps"
	"os"
	pathpkg "path"
	"path/filepath"
	"strings"
	"time"

	agegame "github.com/luskaner/ageServer/common/game"

	"github.com/luskaner/ageServer/config-assistant/fsutil"
	"github.com/luskaner/ageServer/config-assistant/game"
	"github.com/luskaner/ageServer/config-assistant/ini"
	"github.com/luskaner/ageServer/config-assistant/targetos"
	"github.com/luskaner/ageServer/config-assistant/templates"
	"github.com/luskaner/ageServer/config-assistant/usercfg"
)

// Names of the files copied from release/steamclient_experimental.
const (
	SteamClientDLL    = "steamclient.dll"
	SteamClient64DLL  = "steamclient64.dll"
	ColdClientLoader  = "ColdClientLoader.ini"
	SteamClientLoader = "steamclient_loader_x64.exe"
)

// DLL names as the release renames them. The version suffix is not part of the
// lookup: the files are found by base name so a new release works unchanged.
const (
	DLLAge2FakeOnline    = "Age2FakeOnline"
	DLLAge3FakeOnline    = "Age3FakeOnline"
	DLLAgeFakeHostsCerts = "AgeFakeHostsCerts"
	DLLAgeFakeSignKey    = "AgeFakeSignKey"
)

// DLL is one of this repository's DLLs, as the game's step needs it.
type DLL struct {
	Name string `json:"name"`
	// Required is the README's list for the game; Optional is offered with a
	// note (AgeFakeSignKey is inert without --sigkey-der).
	Required bool   `json:"required"`
	Note     string `json:"note"`
}

// AvailableDLLs is the DLL list of a game, in README order.
func AvailableDLLs(gameID string) []DLL {
	switch gameID {
	case agegame.AoE1:
		return []DLL{
			{Name: DLLAgeFakeHostsCerts, Required: true},
			{Name: DLLAgeFakeSignKey, Note: "Optional. It is inert without --sigkey-der, which the launcher passes when it supports it."},
		}
	case agegame.AoE2:
		return []DLL{
			{Name: DLLAge2FakeOnline, Required: true},
			{Name: DLLAgeFakeHostsCerts, Required: true},
			{Name: DLLAgeFakeSignKey, Required: true},
		}
	case agegame.AoE3:
		return []DLL{
			{Name: DLLAge3FakeOnline, Required: true},
			{Name: DLLAgeFakeHostsCerts, Required: true},
			{Name: DLLAgeFakeSignKey, Required: true},
		}
	case agegame.AoE4, agegame.AoM:
		return []DLL{
			{Name: DLLAgeFakeHostsCerts, Required: true},
			{Name: DLLAgeFakeSignKey, Required: true},
		}
	default:
		return nil
	}
}

// Plan is everything applying the configuration needs.
type Plan struct {
	Target targetos.OS
	GameID string
	// GameDir is the installation folder the ColdClientLoader points at.
	GameDir string
	// EmuDir is the folder outside the game where the emulator is written.
	EmuDir string
	// EmuSourceDir is the extracted release/steamclient_experimental folder.
	EmuSourceDir string
	// FullReleaseDir is the extracted full archive with this repository's DLLs.
	FullReleaseDir string
	// OptionalDLLs are the optional DLLs the user ticked.
	OptionalDLLs map[string]bool
	// User are the [user::general] values.
	User usercfg.Values
	// DLCs is the selected DLC inventory; UnlockAll sets unlock_all=1.
	DLCs      map[string]bool
	UnlockAll bool
	// SystemCertificates leaves the hosts file and the certificate store to
	// the launcher, so the DLL that overrides them for the game is not needed.
	SystemCertificates bool
	// Stamp is the backup timestamp; empty means now.
	Stamp string
}

// Result lists what the run wrote.
type Result struct {
	EmuDir string `json:"emuDir"`
	// Files are the files written or replaced, in order.
	Files []string `json:"files"`
	// Backups are the timestamped copies of what was replaced.
	Backups []string `json:"backups"`
	// DLLs are the logical DLL names copied into dlls/.
	DLLs []string `json:"dlls"`
	// Warnings are the notes the summary repeats.
	Warnings []string `json:"warnings"`
}

// EmulatorFiles are the four files copied from gbe_fork.
var EmulatorFiles = []string{SteamClientDLL, SteamClient64DLL, ColdClientLoader, SteamClientLoader}

// ValidateEmuDir checks the folder the emulator goes into.
//
// The README requires it outside the game's directory: the loader would
// otherwise end up in a folder Steam validates or replaces. When the target is
// this machine the folder is created and probed; otherwise the path is only
// checked for shape, because creating it here would be wrong.
func ValidateEmuDir(emuDir string, gameDir string, target targetos.OS) error {
	if strings.TrimSpace(emuDir) == "" {
		return errors.New("choose the folder where the emulator will be installed")
	}
	if !isAbsoluteForTarget(emuDir, target) {
		return fmt.Errorf("%s is not an absolute path", emuDir)
	}
	if gameDir != "" && within(emuDir, gameDir, target) {
		return fmt.Errorf("the emulator folder cannot be inside the game folder (%s)", gameDir)
	}
	if !target.RealValidation() {
		return nil
	}
	if err := os.MkdirAll(emuDir, 0o755); err != nil {
		return fmt.Errorf("create %s: %w", emuDir, err)
	}
	probe, err := os.CreateTemp(emuDir, ".write-test*")
	if err != nil {
		return fmt.Errorf("the assistant cannot write to %s: %w", emuDir, err)
	}
	name := probe.Name()
	_ = probe.Close()
	_ = os.Remove(name)
	return nil
}

// isAbsoluteForTarget reports whether value is an absolute path in the target's
// conventions, so a Windows path is judged as Windows even when the assistant
// runs on Unix (and the other way around).
func isAbsoluteForTarget(value string, target targetos.OS) bool {
	if target == targetos.Windows {
		if strings.HasPrefix(value, `\\`) || strings.HasPrefix(value, "//") {
			return true
		}
		return len(value) >= 3 &&
			((value[0] >= 'a' && value[0] <= 'z') || (value[0] >= 'A' && value[0] <= 'Z')) &&
			value[1] == ':' && (value[2] == '\\' || value[2] == '/')
	}
	return strings.HasPrefix(value, "/")
}

// within reports whether path is base or under it, both interpreted for target.
func within(value string, base string, target targetos.OS) bool {
	if target == targetos.Windows {
		p := strings.TrimRight(strings.ToLower(strings.ReplaceAll(value, "/", `\`)), `\`)
		b := strings.TrimRight(strings.ToLower(strings.ReplaceAll(base, "/", `\`)), `\`)
		return p == b || strings.HasPrefix(p, b+`\`)
	}
	p := pathpkg.Clean(strings.ReplaceAll(value, `\`, "/"))
	b := pathpkg.Clean(strings.ReplaceAll(base, `\`, "/"))
	if b == "/" {
		return strings.HasPrefix(p, "/")
	}
	return p == b || strings.HasPrefix(p, b+"/")
}

// Apply writes the emulator configuration.
func Apply(plan Plan) (Result, error) {
	if _, ok := agegame.InfoFor(plan.GameID); !ok {
		return Result{}, fmt.Errorf("unsupported game %q", plan.GameID)
	}
	templatesForGame, err := templates.For(plan.GameID)
	if err != nil {
		return Result{}, err
	}
	if issues := usercfg.Validate(plan.User, templatesForGame.Languages); len(issues) > 0 {
		return Result{}, errors.New(issues[0].Message)
	}
	selected, err := selectedDLLs(plan)
	if err != nil {
		return Result{}, err
	}
	if err := ValidateEmuDir(plan.EmuDir, plan.GameDir, plan.Target); err != nil {
		return Result{}, err
	}
	stamp := plan.Stamp
	if stamp == "" {
		stamp = fsutil.Timestamp(time.Now())
	}
	result := Result{EmuDir: plan.EmuDir}
	settings := filepath.Join(plan.EmuDir, "steam_settings")
	for _, dir := range []string{plan.EmuDir, filepath.Join(plan.EmuDir, "dlls"), settings, filepath.Join(plan.EmuDir, "saves")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return result, fmt.Errorf("create %s: %w", dir, err)
		}
	}

	// 1. The four files of the emulator. Whether the loader was already there
	// decides if editing it has anything to lose: on a fresh installation the
	// copy itself is the original.
	hadLoader := fileExists(filepath.Join(plan.EmuDir, ColdClientLoader))
	for _, name := range EmulatorFiles {
		source := filepath.Join(plan.EmuSourceDir, name)
		if _, err := os.Stat(source); err != nil {
			return result, fmt.Errorf("%s is missing from the downloaded emulator (%s)", name, source)
		}
		target := filepath.Join(plan.EmuDir, name)
		if err := fsutil.CopyFileAtomic(source, target); err != nil {
			return result, err
		}
		result.Files = append(result.Files, target)
	}

	// 2. steam_settings, merged where the game already has values.
	written, warnings, err := writeSettings(plan, templatesForGame, stamp, &result)
	if err != nil {
		return result, err
	}
	result.Files = append(result.Files, written...)
	result.Warnings = append(result.Warnings, warnings...)

	// 3. ColdClientLoader.ini points at the game and the dlls folder.
	loaderPath := filepath.Join(plan.EmuDir, ColdClientLoader)
	loader, err := os.ReadFile(loaderPath)
	if err != nil {
		return result, fmt.Errorf("read %s: %w", loaderPath, err)
	}
	loader = ini.Set(loader, "SteamClient", "Exe", plan.GameDir+separator(plan.Target)+game.GameExe(plan.GameID))
	loader = ini.Set(loader, "SteamClient", "AppId", game.AppID(plan.GameID))
	loader = ini.Set(loader, "Injection", "DllsToInjectFolder", "dlls")
	loader = ini.EnsureTrailingNewline(loader)
	if hadLoader {
		if err := replace(loaderPath, loader, stamp, &result); err != nil {
			return result, err
		}
	} else if err := fsutil.WriteFileAtomic(loaderPath, loader, 0o644); err != nil {
		return result, err
	}
	result.Files = append(result.Files, loaderPath)

	// 4. This repository's DLLs. A system mode must also remove the stale
	// hosts-and-certificate DLL of an earlier emulator apply: the loader
	// injects every DLL in the folder, so leaving it would keep overriding
	// what the launcher now handles.
	if plan.SystemCertificates {
		if err := removeDLLs(plan.EmuDir, DLLAgeFakeHostsCerts, stamp, &result); err != nil {
			return result, err
		}
	}
	for _, dll := range selected {
		source, err := findDLL(plan.FullReleaseDir, dll)
		if err != nil {
			return result, err
		}
		target := filepath.Join(plan.EmuDir, "dlls", filepath.Base(source))
		if err := fsutil.CopyFileAtomic(source, target); err != nil {
			return result, err
		}
		result.Files = append(result.Files, target)
		result.DLLs = append(result.DLLs, dll)
	}
	return result, nil
}

// writeSettings writes the steam_settings files, merging the ones a re-run
// already has.
func writeSettings(plan Plan, templatesForGame templates.Game, stamp string, result *Result) ([]string, []string, error) {
	settings := filepath.Join(plan.EmuDir, "steam_settings")
	var written []string
	var warnings []string
	write := func(name string, content []byte) error {
		path := filepath.Join(settings, name)
		if err := replace(path, append([]byte(nil), content...), stamp, result); err != nil {
			return err
		}
		written = append(written, path)
		return nil
	}
	if err := write("supported_languages.txt", templatesForGame.LanguagesText); err != nil {
		return written, warnings, err
	}
	if err := write("achievements.json", templatesForGame.Achievements); err != nil {
		return written, warnings, err
	}
	if len(templatesForGame.AppINI) > 0 {
		path := filepath.Join(settings, "configs.app.ini")
		existing, err := os.ReadFile(path)
		if err != nil && !os.IsNotExist(err) {
			return written, warnings, fmt.Errorf("read %s: %w", path, err)
		}
		selection := mergedDLCs(existing, plan.DLCs)
		content, err := templates.RenderAppINI(plan.GameID, selection, plan.UnlockAll, nil)
		if err != nil {
			return written, warnings, err
		}
		if err := replace(path, content, stamp, result); err != nil {
			return written, warnings, err
		}
		written = append(written, path)
	}
	userPath := filepath.Join(settings, "configs.user.ini")
	existingUser, err := os.ReadFile(userPath)
	if err != nil && !os.IsNotExist(err) {
		return written, warnings, fmt.Errorf("read %s: %w", userPath, err)
	}
	values := plan.User
	if len(existingUser) > 0 {
		values = usercfg.Merge(usercfg.Parse(existingUser), plan.User)
	}
	if err := replace(userPath, usercfg.Render(templatesForGame.UserINI, existingUser, values), stamp, result); err != nil {
		return written, warnings, err
	}
	written = append(written, userPath)
	if len(templatesForGame.MainINI) > 0 {
		if err := write("configs.main.ini", templatesForGame.MainINI); err != nil {
			return written, warnings, err
		}
	}
	if plan.GameID == agegame.AoE4 {
		warnings = append(warnings, "AoE IV has additional protections outside the assistant's scope; you will need a way to bypass them.")
	}
	return written, warnings, nil
}

// mergedDLCs unions the selection with the entries already uncommented in an
// existing file, so a re-run never loses what the user kept before.
func mergedDLCs(existing []byte, selected map[string]bool) map[string]bool {
	merged := make(map[string]bool, len(selected)+len(existing))
	maps.Copy(merged, selected)
	for raw := range strings.SplitSeq(string(existing), "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "[") {
			continue
		}
		id, _, found := strings.Cut(line, "=")
		if !found {
			continue
		}
		id = strings.TrimSpace(id)
		if id == "unlock_all" || id == "" {
			continue
		}
		merged[id] = true
	}
	return merged
}

// replace backs up a path that exists and writes the new content atomically.
func replace(path string, content []byte, stamp string, result *Result) error {
	backup, err := fsutil.Backup(path, stamp)
	if err != nil {
		return err
	}
	if backup != "" && result != nil {
		result.Backups = append(result.Backups, backup)
	}
	if err := fsutil.WriteFileAtomic(path, content, 0o644); err != nil {
		return err
	}
	return nil
}

// selectedDLLs resolves the DLL names the plan installs.
func selectedDLLs(plan Plan) ([]string, error) {
	available := AvailableDLLs(plan.GameID)
	selected := make([]string, 0, len(available))
	for _, dll := range available {
		if plan.SystemCertificates && dll.Name == DLLAgeFakeHostsCerts {
			continue
		}
		if dll.Required || plan.OptionalDLLs[dll.Name] {
			selected = append(selected, dll.Name)
		}
	}
	if len(selected) == 0 && !plan.SystemCertificates {
		return nil, errors.New("no DLL was selected for this game")
	}
	return selected, nil
}

// removeDLLs backs up and removes every file of a logical DLL in dlls/. A
// missing folder or DLL is not an error: a fresh system-mode install has none.
func removeDLLs(emuDir string, name string, stamp string, result *Result) error {
	dir := filepath.Join(emuDir, "dlls")
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", dir, err)
	}
	needle := strings.ToLower(name)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		base := strings.ToLower(entry.Name())
		if !strings.HasSuffix(base, ".dll") || !strings.Contains(base, needle) {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		backup, err := fsutil.Backup(path, stamp)
		if err != nil {
			return err
		}
		if backup != "" && result != nil {
			result.Backups = append(result.Backups, backup)
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove %s: %w", path, err)
		}
	}
	return nil
}

// findDLL locates a DLL of the full release by name, whatever version suffix
// the release added.
func findDLL(dir string, name string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", dir, err)
	}
	needle := strings.ToLower(name)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		base := strings.ToLower(entry.Name())
		if strings.HasSuffix(base, ".dll") && strings.Contains(base, strings.ToLower(needle)) {
			return filepath.Join(dir, entry.Name()), nil
		}
	}
	return "", fmt.Errorf("the full archive does not contain %s.dll", name)
}

// fileExists reports a regular file.
func fileExists(path string) bool {
	stat, err := os.Stat(path)
	return err == nil && !stat.IsDir()
}

func separator(target targetos.OS) string {
	if target == targetos.Windows {
		return `\`
	}
	return "/"
}

// LoaderExe is the loader the launcher will start, as config.<game>.toml has to
// name it.
func LoaderExe(emuDir string, target targetos.OS) string {
	return joinPath(emuDir, SteamClientLoader, target)
}

func joinPath(dir string, name string, target targetos.OS) string {
	return strings.TrimRight(dir, `/\`) + separator(target) + name
}
