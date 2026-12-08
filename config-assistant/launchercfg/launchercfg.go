// Package launchercfg finds the ageServer launcher installation and edits the
// per-game configuration it reads.
//
// The launcher reads `resources/config.<game>.toml` and `./config.<game>.toml`,
// in that order; a release also ships the per-game files inside
// `launcher/main/resources`. The assistant edits whichever file the launcher
// will actually read, creates it from the shipped template when it is missing,
// and touches only the keys the README names: the file is full of comments and
// settings a person wrote, and none of them may be rewritten.
package launchercfg

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	agegame "github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/common/tomledit"
	"github.com/luskaner/ageServer/launcher-common/launcher"

	"github.com/luskaner/ageServer/config-assistant/fsutil"
	"github.com/luskaner/ageServer/config-assistant/targetos"
)

// LauncherExe is the executable an installation folder has to contain.
const LauncherExe = "launcher.exe"

// Layout is where the launcher and its per-game document are.
type Layout struct {
	Root string `json:"root"`
	// GameConfig is the document the launcher reads.
	GameConfig string `json:"gameConfig"`
	// Template is the shipped document that seeds a missing GameConfig.
	Template string `json:"template"`
	// Existed reports whether GameConfig was already there.
	Existed bool `json:"existed"`
	// ReadPath is "resources", "." or "template": why that file was chosen.
	ReadPath string `json:"readPath"`
}

// Probe decides which document to edit.
//
// The principal path wins. The archive template is used only to seed the
// principal file: editing it would configure a file the launcher never reads.
func Probe(root string, gameID string) (Layout, error) {
	if _, ok := agegame.InfoFor(gameID); !ok {
		return Layout{}, fmt.Errorf("unsupported game %q", gameID)
	}
	if strings.TrimSpace(root) == "" {
		return Layout{}, errors.New("choose the ageServer launcher folder")
	}
	root = filepath.Clean(root)
	name := launcher.GameDocumentName(gameID)
	principal := filepath.Join(root, "resources", name)
	inTree := filepath.Join(root, "launcher", "main", "resources", name)
	beside := filepath.Join(root, name)
	layout := Layout{
		Root:       root,
		GameConfig: principal,
		Template:   findTemplate(root, gameID),
		ReadPath:   "resources",
	}
	if exists(principal) {
		layout.Existed = true
		return layout, nil
	}
	if exists(inTree) {
		// A release ships the template here; the launcher reads resources/.
		layout.Template = inTree
		return layout, nil
	}
	if exists(beside) {
		layout.GameConfig = beside
		layout.ReadPath = "."
		layout.Existed = true
		return layout, nil
	}
	return layout, nil
}

// findTemplate looks for the generic template a release ships.
func findTemplate(root string, gameID string) string {
	candidates := []string{
		filepath.Join(root, "resources", "config.game.toml"),
		filepath.Join(root, "launcher", "main", "resources", "config.game.toml"),
		filepath.Join(root, launcher.GameDocumentName(gameID)),
	}
	for _, candidate := range candidates {
		if exists(candidate) {
			return candidate
		}
	}
	return ""
}

func exists(path string) bool {
	stat, err := os.Stat(path)
	return err == nil && !stat.IsDir()
}

// executablePath is a seam for the tests; production reads the running
// executable.
var executablePath = os.Executable

// SiblingFolders lists where a full archive keeps one of the suite's folders
// relative to the assistant executable: ./name, ../name and ../../name. The
// assistant only ships in full archives, so these are the normal locations;
// the levels above cover an assistant placed in a tools or bin folder.
func SiblingFolders(name string) []string {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil
	}
	executable, err := executablePath()
	if err != nil {
		return nil
	}
	dir := filepath.Dir(executable)
	folders := make([]string, 0, 3)
	for range 3 {
		folders = append(folders, filepath.Join(dir, name))
		dir = filepath.Dir(dir)
	}
	return folders
}

// SiblingInstallation is the launcher the full archive ships beside the
// assistant, if there is one.
func SiblingInstallation() string {
	return findInstallationIn(SiblingFolders("launcher"))
}

// FindInstallation is the first candidate that holds launcher.exe. lastUsed
// and the registry are included for standalone launchers, but the archive's
// sibling folders come first.
func FindInstallation(lastUsed string) string {
	candidates := append(SiblingFolders("launcher"), Installations(lastUsed)...)
	return findInstallationIn(candidates)
}

// IsInstallation reports whether root is a launcher folder.
func IsInstallation(root string) bool {
	root = strings.TrimSpace(root)
	return root != "" && exists(filepath.Join(root, LauncherExe))
}

func findInstallationIn(candidates []string) string {
	for _, root := range candidates {
		if IsInstallation(root) {
			return filepath.Clean(root)
		}
	}
	return ""
}

// Installations lists candidate launcher folders: the assistant's siblings in
// a full archive, the last one used, the registry's uninstall entries and the
// usual places.
func Installations(lastUsed string) []string {
	var candidates []string
	add := func(path string) {
		if path == "" {
			return
		}
		path = filepath.Clean(path)
		for _, existing := range candidates {
			if strings.EqualFold(existing, path) {
				return
			}
		}
		candidates = append(candidates, path)
	}
	for _, dir := range SiblingFolders("launcher") {
		add(dir)
	}
	for _, dir := range SiblingFolders("ageServer") {
		add(dir)
	}
	add(lastUsed)
	for _, path := range registryInstalls() {
		add(path)
	}
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		add(filepath.Join(local, "ageServer"))
		add(filepath.Join(local, "Programs", "ageServer"))
	}
	if programFiles := os.Getenv("ProgramFiles"); programFiles != "" {
		add(filepath.Join(programFiles, "ageServer"))
	}
	add(`C:\ageServer`)
	return candidates
}

// FoundInstallation validates a folder as a launcher installation and returns
// the document layout for the game.
func FoundInstallation(root string, gameID string) (Layout, error) {
	root = filepath.Clean(strings.TrimSpace(root))
	if root == "" {
		return Layout{}, errors.New("choose the ageServer launcher folder")
	}
	stat, err := os.Stat(root)
	if err != nil {
		return Layout{}, fmt.Errorf("%s does not exist", root)
	}
	if !stat.IsDir() {
		return Layout{}, fmt.Errorf("%s is not a folder", root)
	}
	if !exists(filepath.Join(root, LauncherExe)) {
		return Layout{}, fmt.Errorf("%s does not contain %s", root, LauncherExe)
	}
	return Probe(root, gameID)
}

// Args are the optional launcher arguments the assistant may add.
type Args struct {
	// OverrideHostsCerts adds --overrideHosts/--overrideCerts (launcher 1.8.0+).
	OverrideHostsCerts bool
	// SigKey adds --sigkey-der (the launcher has to know {SigKeyFilePath}).
	SigKey bool
}

// ApplyOptions is one edit of the per-game document.
type ApplyOptions struct {
	Root   string
	GameID string
	Target targetos.OS
	// LoaderExe is the path of steamclient_loader_x64.exe the launcher starts.
	LoaderExe string
	// Official asks for an official game launcher instead of the Goldberg
	// loader. ClientExecutable is then 'auto' or a keyword such as 'msstore'.
	Official         bool
	ClientExecutable string
	// GameDir is written to Client.Path for the games that need it.
	GameDir string
	// NeedClientPath is true for the games with a certificate store.
	NeedClientPath bool
	// Isolation is the [Client.Isolation] block to write.
	Isolation Isolation
	Args      Args
	// Stamp is the backup timestamp; empty means now.
	Stamp string
}

// Isolation is the [Client.Isolation] block.
type Isolation struct {
	Path     string
	Profiles string
	Metadata string
}

// Result is what the edit did.
type Result struct {
	Path string `json:"path"`
	// Backup is the timestamped copy of a document that existed.
	Backup string `json:"backup"`
	// Created reports a document built from the template.
	Created bool `json:"created"`
	// Args is the final ExecutableArgs array.
	Args []string `json:"args"`
}

// Apply edits the document, preserving its comments and unknown keys.
func Apply(options ApplyOptions) (Result, error) {
	if _, ok := agegame.InfoFor(options.GameID); !ok {
		return Result{}, fmt.Errorf("unsupported game %q", options.GameID)
	}
	layout, err := Probe(options.Root, options.GameID)
	if err != nil {
		return Result{}, err
	}
	content, err := documentContent(layout)
	if err != nil {
		return Result{}, err
	}
	document, err := tomledit.Parse(content)
	if err != nil {
		return Result{}, fmt.Errorf("parse %s: %w", layout.GameConfig, err)
	}
	stamp := options.Stamp
	if stamp == "" {
		stamp = fsutil.Timestamp(time.Now())
	}
	result := Result{Path: layout.GameConfig, Created: !layout.Existed}
	if layout.Existed {
		result.Backup, err = fsutil.Backup(layout.GameConfig, stamp)
		if err != nil {
			return result, err
		}
	}
	executable := options.LoaderExe
	if options.Official {
		executable = options.ClientExecutable
		if executable == "" {
			executable = launcher.ModeAuto
		}
	}
	if err := document.Ensure("Client", "Executable", tomlString(executable, options.Target)); err != nil {
		return result, fmt.Errorf("write Client.Executable: %w", err)
	}
	if options.Official {
		// An official launcher derives the installation folder itself, which is
		// what lets the assistant offer the automatic option without the
		// Goldberg loader. The arguments are left as they were.
		if err := document.Ensure("Client", "Path", tomlString(launcher.ModeAuto, options.Target)); err != nil {
			return result, fmt.Errorf("write Client.Path: %w", err)
		}
	} else if options.NeedClientPath || options.GameDir != "" {
		if options.GameDir == "" {
			return result, fmt.Errorf("Client.Path is required for %s with a custom launcher", options.GameID)
		}
		if err := document.Ensure("Client", "Path", tomlString(options.GameDir, options.Target)); err != nil {
			return result, fmt.Errorf("write Client.Path: %w", err)
		}
	}
	var args []string
	if !options.Official {
		args, err = mergedArgs(content, layout.GameConfig, options)
		if err != nil {
			return result, err
		}
		if err := document.Ensure("Client", "ExecutableArgs", renderArray(args, options.Target)); err != nil {
			return result, fmt.Errorf("write Client.ExecutableArgs: %w", err)
		}
	}
	if options.Isolation.Metadata != "" {
		if err := document.Ensure("Client.Isolation", "Metadata", tomlString(options.Isolation.Metadata, options.Target)); err != nil {
			return result, fmt.Errorf("write Client.Isolation.Metadata: %w", err)
		}
	}
	if options.Isolation.Profiles != "" {
		if err := document.Ensure("Client.Isolation", "Profiles", tomlString(options.Isolation.Profiles, options.Target)); err != nil {
			return result, fmt.Errorf("write Client.Isolation.Profiles: %w", err)
		}
	}
	if path := options.Isolation.Path; path != "" || options.Isolation.Profiles == "true" {
		if path == "" {
			return result, errors.New("an isolated profile needs Client.Isolation.Path")
		}
		if err := document.Ensure("Client.Isolation", "Path", tomlString(path, options.Target)); err != nil {
			return result, fmt.Errorf("write Client.Isolation.Path: %w", err)
		}
	}
	if err := fsutil.WriteFileAtomic(layout.GameConfig, document.Bytes(), 0o644); err != nil {
		return result, err
	}
	result.Args = args
	return result, nil
}

// documentContent reads the document or seeds it from the template.
func documentContent(layout Layout) ([]byte, error) {
	content, err := os.ReadFile(layout.GameConfig)
	if err == nil {
		return content, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read %s: %w", layout.GameConfig, err)
	}
	if layout.Template != "" {
		content, err := os.ReadFile(layout.Template)
		if err != nil {
			return nil, fmt.Errorf("read template %s: %w", layout.Template, err)
		}
		return content, nil
	}
	return []byte(minimalDocument), nil
}

// minimalDocument is the fallback when no template is shipped. It has the two
// tables the assistant writes, so a new document is valid on its own.
const minimalDocument = `# Per-game ageServer launcher configuration.

[Client]
Executable = ''
ExecutableArgs = []

[Client.Isolation]
Metadata = 'required'
Profiles = 'required'
Path = ''
`

// mergedArgs appends the arguments the README asks for to the ones already
// configured.
//
// The launcher joins the array with spaces, replaces the placeholders and
// parses the result again with a shell word splitter. A path with a space
// therefore has to be quoted inside the argument, which is why the values are
// written as '--overrideHosts="{HostFilePath}"'.
func mergedArgs(content []byte, gamePath string, options ApplyOptions) ([]string, error) {
	var existing []string
	if len(content) > 0 {
		configuration, _, _, err := launcher.ReadDocument("", gamePath)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", gamePath, err)
		}
		existing = append(existing, configuration.Client.Executable.Args...)
	}
	existing = CertificateArgs(existing, options.Args.OverrideHostsCerts)
	if options.Args.SigKey && !hasArgument(existing, "--sigkey-der") {
		existing = append(existing, `--sigkey-der="{SigKeyFilePath}"`)
	}
	return existing, nil
}

// CertificateArgs adds or removes the launcher arguments that make Goldberg
// carry the hosts file and the certificate. A system mode has to remove them
// from an existing document too, or they would keep overriding the launcher's
// own handling.
func CertificateArgs(args []string, enabled bool) []string {
	result := make([]string, 0, len(args)+2)
	for _, argument := range args {
		if !enabled && (argumentMatches(argument, "--overrideHosts") || argumentMatches(argument, "--overrideCerts")) {
			continue
		}
		result = append(result, argument)
	}
	if !enabled {
		return result
	}
	if !hasArgument(result, "--overrideHosts") {
		result = append(result, `--overrideHosts="{HostFilePath}"`)
	}
	if !hasArgument(result, "--overrideCerts") {
		result = append(result, `--overrideCerts="{CertFilePath}"`)
	}
	return result
}

func hasArgument(args []string, flag string) bool {
	for _, argument := range args {
		if argumentMatches(argument, flag) {
			return true
		}
	}
	return false
}

func argumentMatches(argument string, flag string) bool {
	return argument == flag || strings.HasPrefix(argument, flag+"=") || strings.HasPrefix(argument, flag+`="`)
}

// renderArray writes a TOML array of strings.
func renderArray(values []string, target targetos.OS) string {
	parts := make([]string, len(values))
	for index, value := range values {
		parts[index] = tomlString(value, target)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// tomlString writes a TOML literal string using the launcher templates'
// convention: single quotes, and a Windows path's backslashes doubled because
// the value is read back as a literal and the launcher expects `C:\\Path`.
func tomlString(value string, target targetos.OS) string {
	if target == targetos.Windows {
		value = strings.ReplaceAll(value, "/", `\`)
		value = strings.ReplaceAll(value, `\`, `\\`)
	}
	if !strings.ContainsAny(value, "'\n\r\t") {
		return "'" + value + "'"
	}
	escaped := strings.ReplaceAll(value, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	escaped = strings.ReplaceAll(escaped, "\n", `\n`)
	escaped = strings.ReplaceAll(escaped, "\r", `\r`)
	escaped = strings.ReplaceAll(escaped, "\t", `\t`)
	return `"` + escaped + `"`
}

// Validate runs the launcher's own rules over the edited document.
func Validate(path string, gameID string, goos string) ([]launcher.ValidationError, error) {
	configuration, _, _, err := launcher.ReadDocument("", path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return launcher.ValidateGame(*configuration, launcher.ValidationContext{
		GameID: gameID,
		GOOS:   goos,
	}), nil
}
