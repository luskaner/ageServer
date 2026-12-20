package goreleaser

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// launcherModule is where the launcher's resources live: the window is the
// launcher now, and its module owns the config.toml, the per-game template and
// the start scripts the archives ship.
const launcherModule = `gui/launcher/main`

const configSource = `%s/resources/config.game.toml`
const serverConfigSource = `%s/resources/config/config.game.toml`
const scriptSource = `%s/resources/{{.BaseOS}}/%s.{{.SrcScriptExt}}`
const gameScriptSource = `%s/resources/{{.BaseOS}}/start_{{.Game}}.{{.SrcScriptExt}}`
const baseScriptSource = `common/resources/start.{{.SrcScriptExt}}`

func overrideWindowsName(name string, os OperatingSystem, arch Architecture) string {
	if os == OSWindowsModern && arch == ArchArm64 && (name == "full" || name == "launcher" || name == "battle-server-manager") {
		return "win11"
	}
	return os.Name()
}

// archiveNames lists the archives the command line can select, in the order the
// generated configuration declares them.
var archiveNames = []string{"server", "battle-server-manager", "launcher", "full"}

// Generate writes the configuration for every archive, or only for the archives
// named in names when it is not empty.
func Generate(names ...string) error {
	return generate(nil, "", true, names)
}

// GenerateNoGUI is Generate without the graphical applications. They ship by
// default on every system where they work; this leaves them out.
func GenerateNoGUI(names ...string) error {
	return generate(nil, "", false, names)
}

func GenerateCurrent(names ...string) error {
	windowsOS, err := currentWindowsOS()
	if err != nil {
		return err
	}
	return generate(windowsOS, "", true, names)
}

func GenerateCurrentNoGUI(names ...string) error {
	windowsOS, err := currentWindowsOS()
	if err != nil {
		return err
	}
	return generate(windowsOS, "", false, names)
}

// GenerateOptimized writes the configuration for this PC only: the archives are
// restricted to the host OS and architecture, and their builds target the best
// instruction set the host CPU supports.
func GenerateOptimized(names ...string) error {
	return generateOptimized(true, names)
}

// GenerateOptimizedNoGUI is GenerateOptimized without the graphical applications.
func GenerateOptimizedNoGUI(names ...string) error {
	return generateOptimized(false, names)
}

func generateOptimized(withGUI bool, names []string) error {
	windowsOS, err := currentWindowsOS()
	if err != nil {
		return err
	}
	instructionSet, ok := detectHostInstructionSet()
	if !ok {
		return fmt.Errorf("optimized builds are not available on %s: this tool cannot read the CPU features there", runtime.GOARCH)
	}
	fmt.Fprintf(os.Stderr, "optimized builds for %s: %s\n", runtime.GOARCH, instructionSet)
	return generate(windowsOS, instructionSet, withGUI, names)
}

// selectArchives keeps the archives named in names. Without names it returns
// every archive; an unknown name is an error so a typo cannot produce a release
// that silently lacks one of the archives.
func selectArchives(names []string, archives ...*Archive) ([]*Archive, error) {
	if len(names) == 0 {
		return archives, nil
	}
	selected := make(map[string]bool, len(names))
	for _, name := range names {
		name = strings.ToLower(strings.TrimSpace(name))
		if !slices.Contains(archiveNames, name) {
			return nil, fmt.Errorf("unknown archive %q (available: %s)", name, strings.Join(archiveNames, ", "))
		}
		selected[name] = true
	}
	filtered := make([]*Archive, 0, len(selected))
	for _, archive := range archives {
		if selected[archive.Name()] {
			filtered = append(filtered, archive)
		}
	}
	return filtered, nil
}

func generate(currentWindowsOS OperatingSystem, instructionSet string, withGUI bool, names []string) error {
	// Server Archive
	serverArchive := NewArchive("server", Targets3264, nil)
	serverArchive.AddDocFiles("docs", nil, nil, "LICENSE", "server/README.md", "server/BattleServers.md")
	serverArchive.AddSrcDstFile("server/resources/responses", "resources/responses")
	serverArchive.AddSrcDstFile("server/resources/config", "resources/config")
	// The per-game template lives outside the copied directory on purpose: a
	// raw copy of it would land unreplaced, and AddConfigFiles would put the
	// generated file at resources/<game>.toml without the config/ folder.
	serverArchive.AddSrcOsDstFile(
		NewTemplate[FileData]("server/resources/config/config.game.toml"),
		nil,
		func(string) Renders[FileData] {
			return NewTemplate[FileData]("resources/config/config.{{.Game}}.toml")
		},
		nil, 0, true)
	serverArchive.AddSrcDstFile("server/resources/etc", "resources/etc")
	serverArchive.AddScriptFiles("", NewTemplate[FileData](baseScriptSource), nil, nil, false, false)
	serverArchive.AddScriptFiles("", NewTemplate[FileData](fmt.Sprintf(gameScriptSource, `server`)), nil, nil, true, true)
	serverArchive.AddScriptFiles("bin", NewTemplate[FileData](fmt.Sprintf(scriptSource, `server-genCert`, `genCert`)), SourceIgnoreFn{
		"windows": func(path string) bool {
			return path == `server-genCert/resources/windows/genCert.bat`
		},
		"darwin": func(path string) bool {
			return path == `server-genCert/resources/unix/genCert.sh`
		},
	}, nil, false, true)
	server := NewBinary("./server", Targets3264)
	serverArchive.AddMainBinary(server)
	serverGenCert := NewBinary("./server-genCert", Targets3264)
	serverArchive.AddAuxiliarBinary(serverGenCert)
	// GUI config (Wails app) - ships with Windows server archives
	// Place at root of server archive (config.exe) and server/config.exe in full archive
	if withGUI {
		guiConfig := NewBinary("./gui/server/config", TargetsWindowsGuiConfig)
		serverArchive.AddBinaryWithDestination(guiConfig, "config")
	}
	// Battle Server Manager Archive
	battleServerManagerArchive := NewArchive("battle-server-manager", Targets3264, overrideWindowsName)
	battleServerManagerArchive.AddDocFiles("docs", nil, nil, "battle-server-manager/README.md")
	battleServerManagerArchive.AddScriptFiles("", NewTemplate[FileData](baseScriptSource), nil, nil, false, false)
	battleServerManagerArchive.AddScriptFiles("", NewTemplate[FileData](fmt.Sprintf(gameScriptSource, `battle-server-manager`)), nil, nil, true, true)
	battleServerManagerArchive.AddScriptFiles("", NewTemplate[FileData](fmt.Sprintf(scriptSource, `battle-server-manager`, `clean`)), nil, nil, false, true)
	battleServerManagerArchive.AddScriptFiles("", NewTemplate[FileData](fmt.Sprintf(scriptSource, `battle-server-manager`, `remove-all`)), nil, nil, false, true)
	battleServerManagerArchive.AddConfigFiles("", NewTemplate[FileData](fmt.Sprintf(configSource, `battle-server-manager`)), true)
	battleServerManager := NewBinary("./battle-server-manager", Targets3264)
	battleServerManagerArchive.AddMainBinary(battleServerManager)
	// The configuration editor is a Wails app, but it belongs to the manager's
	// archive: users configure the manager they already installed. A separate
	// binary keeps the CLI usable on a headless machine.
	if withGUI {
		guiBattleServerConfig := NewBinary("./gui/battle-server-manager/config", Targets64WithWindows32)
		guiBattleServerConfig.AddTags(OSLinux.Goos(), "purego")
		guiBattleServerConfig.AddTags(OSMacOS.Goos(), "purego")
		guiBattleServerConfig.AddEnv(OSLinux.Goos(), "CGO_ENABLED=0")
		guiBattleServerConfig.AddEnv(OSMacOS.Goos(), "CGO_ENABLED=0")
		battleServerManagerArchive.AddBinaryWithDestination(guiBattleServerConfig, "battle-server-config")
		battleServerManagerArchive.AddDocFiles("docs", func(source string) Renders[FileData] {
			ext := filepath.Ext(source)
			root := strings.TrimSuffix(source, ext)
			return LiteralString[FileData](fmt.Sprintf("%s%s%s", root, "-config", ext))
		}, nil, "gui/battle-server-manager/config/README.md")
	}
	// Launcher archive
	launcherArchive := NewArchive("launcher", Targets64, overrideWindowsName)
	launcherArchive.AddSrcDstFile(launcherModule+"/resources/config.toml", "resources/config.toml")
	launcherArchive.AddScriptFiles("", NewTemplate[FileData](baseScriptSource), nil, nil, false, false)
	launcherArchive.AddScriptFiles("", NewTemplate[FileData](fmt.Sprintf(gameScriptSource, launcherModule)), nil, nil, true, true)
	launcherArchive.AddConfigFiles("", NewTemplate[FileData](fmt.Sprintf(configSource, launcherModule)), true)
	launcherArchive.AddDocFiles("docs", nil, nil, launcherModule+"/docs/README.md", "LICENSE")
	launcherArchive.AddDocFiles("docs", func(source string) Renders[FileData] {
		ext := filepath.Ext(source)
		root := strings.TrimSuffix(source, ext)
		return LiteralString[FileData](fmt.Sprintf("%s%s%s", root, "-config", ext))
	}, nil, "launcher-config/README.md")
	// The window is the launcher: it ships at the archive's root under the name
	// users already invoke (`launcher.exe`, `launcher`). The explicit destination
	// is what names it — AddMainBinary would take the last element of the module
	// path ("main") — and it follows the archive's platforms: the fork's legacy
	// toolchain builds Windows 7 x86-64, and the Wails CGO-free backend (purego)
	// makes Linux and macOS cross-compilable without GTK/WebKit or a macOS SDK.
	if withGUI {
		guiLauncher := NewBinary("./"+launcherModule, Targets64)
		guiLauncher.AddTags(OSLinux.Goos(), "purego")
		guiLauncher.AddTags(OSMacOS.Goos(), "purego")
		guiLauncher.AddEnv(OSLinux.Goos(), "CGO_ENABLED=0")
		guiLauncher.AddEnv(OSMacOS.Goos(), "CGO_ENABLED=0")
		launcherArchive.AddBinaryWithDestination(guiLauncher, "launcher")
		// The configurator is a separate program at the archive root. It is not
		// the internal privileged helper, which keeps its `bin/config` destination.
		guiLauncherConfig := NewBinary("./gui/launcher/config", Targets64)
		guiLauncherConfig.AddTags(OSLinux.Goos(), "purego")
		guiLauncherConfig.AddTags(OSMacOS.Goos(), "purego")
		guiLauncherConfig.AddEnv(OSLinux.Goos(), "CGO_ENABLED=0")
		guiLauncherConfig.AddEnv(OSMacOS.Goos(), "CGO_ENABLED=0")
		launcherArchive.AddBinaryWithDestination(guiLauncherConfig, "config")
		launcherArchive.AddDocFiles("docs", nil, nil, "gui/launcher/config/README-configurator.md")
	}
	launcherAgent := NewBinary("./launcher-agent", Targets64)
	launcherArchive.AddAuxiliarBinary(launcherAgent)
	launcherConfig := NewBinary("./launcher-config", Targets64)
	launcherArchive.AddAuxiliarBinary(launcherConfig)
	launcherConfigAdmin := NewBinary("./launcher-config-admin", Targets64)
	launcherArchive.AddAuxiliarBinary(launcherConfigAdmin)
	launcherConfigAdminAgent := NewBinary("./launcher-config-admin-agent", Targets64)
	launcherArchive.AddAuxiliarBinary(launcherConfigAdminAgent)
	// Full archive
	fullServerArchive := serverArchive.CloneWithFilesPrefix(`server`)
	fullLauncherArchive := launcherArchive.CloneWithFilesPrefix(`launcher`)
	fullBattleServerManager := battleServerManagerArchive.CloneWithFilesPrefix(`battle-server-manager`)
	fullArchive := NewMergedArchive("full", overrideWindowsName, fullServerArchive, fullLauncherArchive, fullBattleServerManager)
	fullArchive.RemoveFiles("LICENSE")
	fullArchive.AddDocFiles("docs", nil, nil, "LICENSE", "README.md")
	archives, err := selectArchives(names, serverArchive, battleServerManagerArchive, launcherArchive, fullArchive)
	if err != nil {
		return err
	}
	if currentWindowsOS != nil {
		return generateConfig(currentWindowsOS, currentWindowsArch(), instructionSet, archives...)
	}
	return GenerateConfig(archives...)
}
