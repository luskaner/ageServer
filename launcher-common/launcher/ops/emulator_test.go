package ops

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	commonExecutor "github.com/luskaner/ageServer/common/executor/exec"
	"github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/common/game/executor/custom"
	"github.com/luskaner/ageServer/launcher-common/launcher"
)

// Tarea D de PLAN.md: el usuario lanzo AoE2:DE y el juego no arranco porque
// F:\ageLANServer\build\ColdClientLoader.ini (linea 4) decia
// `Exe=E:\SteamLibrary\steamapps\common\AoE3DE\AoE3DE_s.exe`: el ColdClientLoader
// arrancaba AoE3 y nadie aviso. El paso de lanzar el juego debe leer el ini que
// hay junto al loader y avisar (Warn, no Fail) cuando apunta a otro juego.
//
// Punto de enganche esperado: LaunchAgentAndGame (game.go), ANTES de
// executer.Do(args, ...), con un helper propio del paquete (p. ej.
// warnIfColdClientLoaderTargetsAnotherGame(customExecutor, gameId, reporter)).
// El ejecutable cliente del caso ColdClientLoader es customExecutor.Executable:
// el asistente de configuracion escribe Client.Executable =
// '<emuDir>\steamclient_loader_x64.exe' (config-assistant/emu/emu.go y
// launchercfg) y session.go lo convierte en custom.Exec. Estos tests ejercitan
// el camino REAL: LaunchAgentAndGame con un ini de verdad escrito en t.TempDir(),
// nunca el ini del build ni el Steam real.

// errNotRunning es el error que setNoProcesses inyecta en processFn.
var errNotRunning = errors.New("not running")

// warnRecorder captura solo lo que el aviso debe producir: lineas Warn del
// Reporter. Reutiliza el mismo seam que los tests existentes del paquete
// (Config.Report, campo inyectado antes del run). No es captureReporter de
// game_test.go: ese graba Ok/Fail y este test afirma sobre Warn, que alli no se
// graba y no se puede tocar (fichero ajeno).
type warnRecorder struct {
	launcher.Discard
	warns []string
}

func (r *warnRecorder) Warn(format string, a ...any) {
	r.warns = append(r.warns, fmt.Sprintf(format, a...))
}

// writeColdClientEmuDir escribe en un directorio temporal el par real de ficheros
// del emulador: steamclient_loader_x64.exe (vacio basta: el launcher no lo
// ejecuta, el fake executor lo intercepta) y ColdClientLoader.ini con la clave
// Exe apuntando a gameExePath. Devuelve la ruta del loader y la del ini.
func writeColdClientEmuDir(t *testing.T, gameExePath string) (loaderPath string, iniPath string) {
	t.Helper()
	dir := t.TempDir()
	loaderPath = filepath.Join(dir, "steamclient_loader_x64.exe")
	if err := os.WriteFile(loaderPath, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	iniPath = filepath.Join(dir, "ColdClientLoader.ini")
	content := "# modified version of ColdClientLoader originally by Rat431\n" +
		"[SteamClient]\n" +
		"Exe=" + gameExePath + "\n" +
		"AppId=933110\n"
	if err := os.WriteFile(iniPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return loaderPath, iniPath
}

// writeLoaderWithoutIni escribe solo el loader, sin ini.
func writeLoaderWithoutIni(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	loaderPath := filepath.Join(dir, "steamclient_loader_x64.exe")
	if err := os.WriteFile(loaderPath, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	return loaderPath
}

// setNoProcesses deja processFn en "no hay ningun proceso": ni agente que matar
// ni juego corriendo, para que el run no toque procesos reales.
func setNoProcesses(t *testing.T) {
	t.Helper()
	orig := processFn
	processFn = func(string) (string, *os.Process, error) { return "", nil, errNotRunning }
	t.Cleanup(func() { processFn = orig })
}

// newLaunchConfig devuelve un Config con gameId, reporter y los seams del
// paquete ya aislados (nilFileLogger/tempStores/tempJournal de root_test.go y
// processFn a "no hay procesos"), como hace
// TestLaunchGameReportsWhenTheLauncherExitsImmediately.
func newLaunchConfig(t *testing.T) (*Config, *warnRecorder) {
	t.Helper()
	nilFileLogger(t)
	tempStores(t)
	_ = tempJournal(t)
	setNoProcesses(t)
	rec := &warnRecorder{}
	c := &Config{Report: rec}
	c.SetGameId(game.AoE2)
	return c, rec
}

// launchWithLoader lanza con el executor fake del paquete y devuelve el exit
// code del run.
func launchWithLoader(c *Config, loaderExecutable string) int {
	return c.LaunchAgentAndGame(&fakeLauncherExecutor{exitCode: 0, steamProcess: true}, custom.Exec{Executable: loaderExecutable}, nil, "", "false", "")
}

// Criterio D.1 (caso feliz): el ini apunta al mismo juego que se lanza
// (gameId age2 -> AoE2DE_s.exe, el nombre de common/process/game/game.go) -> el
// paso lanza sin ningun aviso.
//
// ROJO/VERDE: mientras no exista la lectura del ini este test pasa por omision;
// fija el contrato "no avisar de menos" que la implementacion no puede romper.
func TestLaunchGameWithColdClientLoaderPointingAtTheSameGameDoesNotWarn(t *testing.T) {
	sameGameExe := filepath.Join(t.TempDir(), "Age of Empires 2 DE", "AoE2DE_s.exe")
	loaderPath, _ := writeColdClientEmuDir(t, sameGameExe)
	c, rec := newLaunchConfig(t)

	exitCode := launchWithLoader(c, loaderPath)

	if exitCode != 0 {
		t.Errorf("exitCode = %d, want 0: an ini that points at the launched game must not fail the run", exitCode)
	}
	if len(rec.warns) != 0 {
		t.Errorf("the run warned about an ini that points at the launched game: %v", rec.warns)
	}
}

// Criterio D.1: el ini apunta a OTRO juego (el caso real: se lanza age2 y el
// ini dice AoE3DE_s.exe) -> hay un aviso ANTES de lanzar que nombre (a) la ruta
// del ini, (b) la ruta del juego al que apunta y (c) el juego que se pretendia
// lanzar, y que NO aborta: el aviso es Warn, no un fallo, y el paso sigue hasta
// su "Game started.".
//
// ROJO hoy: LaunchAgentAndGame no mira el ini, no dice nada y el usuario repite
// el fallo original sin explicacion.
func TestLaunchGameWithColdClientLoaderPointingAtAnotherGameWarnsWithBothPaths(t *testing.T) {
	otherGameExe := filepath.Join(t.TempDir(), "Age of Empires 3 DE", "AoE3DE_s.exe")
	loaderPath, iniPath := writeColdClientEmuDir(t, otherGameExe)
	c, rec := newLaunchConfig(t)

	exitCode := launchWithLoader(c, loaderPath)

	all := strings.Join(rec.warns, "\n")
	if len(rec.warns) == 0 {
		t.Fatalf("the ini points at %s while the run launches %s, and the run said nothing (no Warns)", otherGameExe, game.AoE2)
	}
	if !strings.Contains(all, iniPath) {
		t.Errorf("the warning does not name the ini path %q:\n%s", iniPath, all)
	}
	if !strings.Contains(all, otherGameExe) {
		t.Errorf("the warning does not name the game the ini points at (%q):\n%s", otherGameExe, all)
	}
	if !strings.Contains(all, game.AoE2) {
		t.Errorf("the warning does not name the game that was meant to be launched (%q):\n%s", game.AoE2, all)
	}
	// Aviso, no fallo: el lanzamiento sigue y no se aborta.
	if exitCode != 0 {
		t.Errorf("exitCode = %d, want 0: the mismatch is a warning, not a failed launch", exitCode)
	}
}

// countingExecutor es fakeLauncherExecutor contando los Do: mismo contrato
// (base.Executor) y mismo Result, para probar que el aviso no corta el paso.
type countingExecutor struct {
	exitCode     int
	steamProcess bool
	calls        int
}

func (e *countingExecutor) Do(args []string, optionsFn func(options commonExecutor.Options)) (result *commonExecutor.Result) {
	e.calls++
	if optionsFn != nil {
		optionsFn(commonExecutor.Options{})
	}
	return &commonExecutor.Result{ExitCode: e.exitCode}
}

func (e *countingExecutor) GameProcesses() (steamProcess bool, steamMacOsNative bool, xboxProcess bool) {
	return e.steamProcess, false, false
}

func (e *countingExecutor) String() string { return "counting executor" }

// Criterio D.1 (no abortar, lado del lanzamiento): con el desajuste avisado, el
// paso sigue: el executor fake recibe su Do y la narracion sigue normal.
func TestLaunchGameWarnsAboutIniMismatchAndStillStartsTheGame(t *testing.T) {
	otherGameExe := filepath.Join(t.TempDir(), "Age of Mythology Retold", "AoMRT_s.exe")
	loaderPath, _ := writeColdClientEmuDir(t, otherGameExe)
	c, rec := newLaunchConfig(t)

	counting := &countingExecutor{exitCode: 0, steamProcess: true}
	exitCode := c.LaunchAgentAndGame(counting, custom.Exec{Executable: loaderPath}, nil, "", "false", "")

	if exitCode != 0 {
		t.Errorf("exitCode = %d, want 0", exitCode)
	}
	if counting.calls == 0 {
		t.Error("the run never launched the game although the ini mismatch is only a warning")
	}
	if len(rec.warns) == 0 {
		t.Error("the expected warning did not happen, so this test does not test what it claims")
	}
}

// Criterio D.2: sin ini junto al loader no se dice nada y no es un error.
func TestLaunchGameWithColdClientLoaderWithoutIniIsSilent(t *testing.T) {
	loaderPath := writeLoaderWithoutIni(t)
	c, rec := newLaunchConfig(t)

	exitCode := launchWithLoader(c, loaderPath)

	if exitCode != 0 {
		t.Errorf("exitCode = %d, want 0: a missing ini is not a run error", exitCode)
	}
	if len(rec.warns) != 0 {
		t.Errorf("the run warned about a missing ini: %v", rec.warns)
	}
}

// Criterio D.2: ini corrupto (existe pero sin clave Exe) no avisa y no es error.
func TestLaunchGameWithColdClientLoaderIniWithoutExeKeyIsSilent(t *testing.T) {
	loaderPath := writeLoaderWithoutIni(t)
	iniPath := filepath.Join(filepath.Dir(loaderPath), "ColdClientLoader.ini")
	content := "[SteamClient]\nAppId=813780\nExeRunDir=\n"
	if err := os.WriteFile(iniPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	c, rec := newLaunchConfig(t)

	exitCode := launchWithLoader(c, loaderPath)

	if exitCode != 0 {
		t.Errorf("exitCode = %d, want 0: an ini without the Exe key is not a run error", exitCode)
	}
	if len(rec.warns) != 0 {
		t.Errorf("the run warned about an ini without the Exe key: %v", rec.warns)
	}
}

// Criterio D.1 (frontera): el ejecutable cliente NO es el ColdClientLoader
// (otra ruta) -> aunque al lado haya un ini apuntando a otro juego, no se
// avisa: el chequeo es del loader, no de cualquier exe.
func TestLaunchGameWithoutColdClientLoaderDoesNotWarnEvenWithMismatchedIniNearby(t *testing.T) {
	otherGameExe := filepath.Join(t.TempDir(), "Age of Empires 3 DE", "AoE3DE_s.exe")
	loaderPath, _ := writeColdClientEmuDir(t, otherGameExe)
	otherExe := filepath.Join(filepath.Dir(loaderPath), "someOtherGame.exe")
	c, rec := newLaunchConfig(t)

	exitCode := launchWithLoader(c, otherExe)

	if exitCode != 0 {
		t.Errorf("exitCode = %d, want 0", exitCode)
	}
	if len(rec.warns) != 0 {
		t.Errorf("the run warned although the client executable is not the ColdClientLoader: %v", rec.warns)
	}
}

// Criterio 5: el aviso pasa por el seam de reportero del paquete (Config.Report,
// el mismo mecanismo con el que los tests existentes inyectan base.Executor y
// processFn): asi el frontend lo ve en el log del launcher. Con el FileLogger a
// nil, si el aviso solo se imprimiera por otro canal (stdout directo, logger
// global), este test lo veria vacio.
//
// ROJO hoy: no hay aviso que capturar.
func TestColdClientLoaderMismatchWarningReachesTheReporter(t *testing.T) {
	otherGameExe := filepath.Join(t.TempDir(), "Age of Empires 3 DE", "AoE3DE_s.exe")
	loaderPath, _ := writeColdClientEmuDir(t, otherGameExe)
	c, rec := newLaunchConfig(t)

	_ = launchWithLoader(c, loaderPath)

	if len(rec.warns) == 0 {
		t.Fatal("no Warn reached the Reporter seam: the mismatch is invisible in the launcher log")
	}
	joined := strings.Join(rec.warns, "\n")
	if !strings.Contains(joined, "AoE3DE_s.exe") {
		t.Errorf("the Warn the Reporter received does not name the exe the ini points at:\n%s", joined)
	}
}
