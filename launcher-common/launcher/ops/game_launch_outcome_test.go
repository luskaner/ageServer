package ops

// Tarea H de PLAN.md: hallazgo del reviewer. El usuario lanzo el juego, el
// launcher dijo "Game started." y no arranco nada. Motivo: reportLaunchEnded
// (game.go) solo se alcanza en la rama !result.Success() && result.Err == nil,
// pero la cadena real de produccion (custom.Exec.execute -> exec.Options.Exec)
// lanza el cliente con Pid:true, Wait:false: un arranque correcto devuelve
// Result{Pid: n} (Success() == true -> siempre "Game started.") y un fallo de
// arranque devuelve Err != nil (otra rama). La combinacion Result{ExitCode: n}
// sin Err solo la produce el fake: era codigo muerto en produccion.
//
// CONTRATO QUE SE ESPERA DEL IMPLEMENTADOR
//
// Cuando el ejecutable cliente es el ColdClientLoader
// (steamclient_loader_x64.exe, coldClientLoaderExe de emulator.go):
//
//  1. El loader se lanza de forma que el paso conozca su fin y su codigo de
//     salida real: Wait:true, ExitCode:true, no Pid:true con Wait:false. Este
//     fichero no puede observarlo directamente: las Options se construyen
//     dentro de custom.Exec (common/**), invisible desde ops. Lo que si fijan
//     estos tests es el comportamiento que solo produce esa cadena: alimentan
//     al seam base.Executor con el Result que un lanzamiento
//     Wait:true/ExitCode:true devuelve (Result{ExitCode: n}, sin Pid, sin
//     Err) y exigen que el paso informe de ese codigo. Verificar las Options
//     en si corresponde a los tests de common/game/executor/custom y
//     common/executor/exec. (CRITERIO PARCIALMENTE NO VERIFICABLE desde este
//     paquete: la parte "Wait:true, ExitCode:true" como tal.)
//
//  2. Cuando el loader ha terminado, el paso consulta el seam de procesos del
//     juego ANTES de decir nada del juego: processFn (la unica via que este
//     paquete tiene para "hay un proceso?"), con el nombre del proceso del
//     juego (p. ej. AoE2DE_s para gameId AoE2; common/process/game). Es lo
//     unico que separa el criterio 1 (loader termino, el juego no aparece ->
//     informe de fallo) del criterio 3 (loader termino, el juego SI aparecio
//     -> "Game started."): la respuesta del executor es identica en ambos.
//
//  3. Cuando el cliente NO es el loader (el ejecutable del juego a secas), el
//     comportamiento actual queda intacto: lanzamiento fire-and-forget (el
//     executor devuelve Result{Pid: n}, la forma que produce Pid:true),
//     "Game started.", sin consultas al seam de procesos del juego y sin
//     ventana de espera.
//
//  4. Cualquier ventana de espera que introduzca el diseno debe ser corta y
//     estar limitada: el paso nunca puede bloquearse indefinidamente.
//
// SEAMS USADOS (todos existentes, ninguno nuevo):
//   - fakeLauncherExecutor (game_test.go): el seam base.Executor de
//     LaunchAgentAndGame. Do devuelve el Result que el test elige;
//     GameProcesses dice que es titulo de Steam para que apliquen las causas
//     probables de Steam.
//   - processFn (var de game.go): "hay un proceso?". installGameProbe instala
//     una respuesta por test y graba cada consulta.
//   - Config.Report (captureReporter, game_test.go): las lineas Ok y Fail del
//     run. Con nilFileLogger (root_test.go) nada escapa por otro canal.
//   - writeLoaderWithoutIni (emulator_test.go): ruta real de
//     steamclient_loader_x64.exe en t.TempDir(), sin ini, para que el aviso
//     del desajuste del ini (tarea D) no interfiera en estos tests.
//   - t.TempDir() en todo: ni Steam, ni procesos, ni el juego reales.

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/common/executables"
	"github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/common/game/executor/custom"
)

// gameProcessProbe instala processFn con una respuesta fijada por el test y
// graba cada nombre consultado, para que un test pueda exigir que el paso
// consulto (o no consulto) el estado del proceso del juego.
//
// La respuesta "el juego corre" se da para cualquier nombre distinto del
// agente: el implementador elige el nombre exacto que consulta (el proceso de
// common/process/game, el Exe del ini, ...), y el test no debe acotarlo. El
// agente se responde siempre "no corre" para que KillAgent no llame al Kill
// real (que no tiene seam) creyendo que hay un agente que matar.
type gameProcessProbe struct {
	mu          sync.Mutex
	queries     []string
	gameRunning bool
}

// installGameProbe deja processFn instalado durante el test y lo restaura al
// acabar.
func installGameProbe(t *testing.T, gameRunning bool) *gameProcessProbe {
	t.Helper()
	probe := &gameProcessProbe{gameRunning: gameRunning}
	agent := executables.NativeFileName(false, executables.LauncherAgent)
	orig := processFn
	processFn = func(name string) (string, *os.Process, error) {
		probe.mu.Lock()
		probe.queries = append(probe.queries, name)
		probe.mu.Unlock()
		if !gameRunning || name == agent {
			return "", nil, errNotRunning
		}
		// Handle valido solo para comprobaciones de existencia: la
		// implementacion no debe hacer nada mas con el (Signal, Kill, ...).
		return name, &os.Process{Pid: 987654}, nil
	}
	t.Cleanup(func() { processFn = orig })
	return probe
}

// gameQueries devuelve los nombres consultados que no son el agente.
func (p *gameProcessProbe) gameQueries() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	agent := executables.NativeFileName(false, executables.LauncherAgent)
	var out []string
	for _, query := range p.queries {
		if query != agent {
			out = append(out, query)
		}
	}
	return out
}

// newOutcomeLaunchConfig monta un Config como newLaunchConfig
// (emulator_test.go) pero con el reporter que graba Ok/Fail (captureReporter)
// y el sondeo de procesos ya instalado.
func newOutcomeLaunchConfig(t *testing.T, gameRunning bool) (*Config, *captureReporter, *gameProcessProbe) {
	t.Helper()
	nilFileLogger(t)
	tempStores(t)
	_ = tempJournal(t)
	probe := installGameProbe(t, gameRunning)
	rec := &captureReporter{}
	c := &Config{Report: rec}
	c.SetGameId(game.AoE2)
	return c, rec, probe
}

// outcomeOutput junta las lineas Ok y Fail del run: lo que el paso dijo, al
// margen de por donde salio (captureReporter, game_test.go).
func outcomeOutput(rec *captureReporter) string {
	lines := append(append([]string{}, rec.ok...), rec.fails...)
	return strings.Join(lines, "\n")
}

// Criterio H.1: el cliente es el ColdClientLoader, el loader termino (se lanza
// con Wait:true/ExitCode, asi que el Result del executor trae su codigo de
// salida real: 3, como en el log age2/2026-12-12T02-46-57) y el seam de
// procesos dice que NINGUN proceso del juego aparecio. La salida NO contiene
// "Game started."; informa del codigo real; nombra las causas probables (Steam
// no esta corriendo; el juego no esta donde Steam lo busca; el launcher del
// cliente apunta a otro ejecutable); el exit code del paso es != 0. Y como
// este caso se distingue del criterio H.3 solo por la respuesta del seam de
// procesos del juego, el paso debe haberlo consultado.
//
// ROJO hoy: la rama de fallo (reportLaunchEnded) nunca consulta processFn por
// el juego, asi que gameQueries queda vacio.
func TestColdClientLoaderEndingWithoutTheGameReportsExitCodeAndCauses(t *testing.T) {
	loaderPath := writeLoaderWithoutIni(t)
	c, rec, probe := newOutcomeLaunchConfig(t, false)

	exitCode := c.LaunchAgentAndGame(&fakeLauncherExecutor{exitCode: 3, steamProcess: true}, custom.Exec{Executable: loaderPath}, nil, "", "false", "")

	out := outcomeOutput(rec)
	if strings.Contains(out, "Game started.") {
		t.Errorf("the loader ended with exit code 3 and no game process appeared, but the run still said %q:\n%s", "Game started.", out)
	}
	if !regexp.MustCompile(`(?i)exit\s*code\D*3`).MatchString(out) {
		t.Errorf("the real exit code 3 of the loader is not reported:\n%s", out)
	}
	for _, cause := range []string{
		"Steam is not running",
		"library",
		"another executable",
	} {
		if !strings.Contains(out, cause) {
			t.Errorf("the likely causes do not include %q:\n%s", cause, out)
		}
	}
	if queries := probe.gameQueries(); len(queries) == 0 {
		t.Errorf("the step reported the loader's end without consulting the game-process seam (processFn); without that check it cannot tell this case from a loader that did start the game:\n%s", out)
	}
	if exitCode == common.ErrSuccess {
		t.Error("a game that never appeared was reported with exit code 0")
	}
}

// Criterio H.2: el loader termina con OTRO codigo distinto de cero: el mismo
// informe, con ESE codigo (no uno hardcoded en el mensaje).
//
// ROJO hoy: mismo motivo que el criterio H.1 (no consulta el seam de procesos
// del juego); el codigo en si ya se informa.
func TestColdClientLoaderEndingWithNonZeroCodeReportsThatCode(t *testing.T) {
	loaderPath := writeLoaderWithoutIni(t)
	c, rec, probe := newOutcomeLaunchConfig(t, false)

	exitCode := c.LaunchAgentAndGame(&fakeLauncherExecutor{exitCode: 7, steamProcess: true}, custom.Exec{Executable: loaderPath}, nil, "", "false", "")

	out := outcomeOutput(rec)
	if strings.Contains(out, "Game started.") {
		t.Errorf("the loader ended with exit code 7 and no game appeared, but the run said %q:\n%s", "Game started.", out)
	}
	if !regexp.MustCompile(`(?i)exit\s*code\D*7`).MatchString(out) {
		t.Errorf("the exit code 7 the loader ended with is not the one reported:\n%s", out)
	}
	if queries := probe.gameQueries(); len(queries) == 0 {
		t.Errorf("the step reported the loader's end without consulting the game-process seam (processFn):\n%s", out)
	}
	if exitCode == common.ErrSuccess {
		t.Error("a failed launch was reported with exit code 0")
	}
}

// Criterio H.3: el loader termina (otra vez lanzado con Wait:true/ExitCode,
// codigo 3), pero el seam de procesos del juego dice que el juego SI aparecio.
// Se dice "Game started." y no se informan causas ni fallo: el juego corre, y
// el codigo de salida del loader no es el del juego.
//
// ROJO hoy: con Result{ExitCode: 3} el paso entra en reportLaunchEnded sin
// mirar nunca si el juego aparecio.
func TestColdClientLoaderEndingButTheGameAppearedSaysGameStarted(t *testing.T) {
	loaderPath := writeLoaderWithoutIni(t)
	c, rec, probe := newOutcomeLaunchConfig(t, true)

	exitCode := c.LaunchAgentAndGame(&fakeLauncherExecutor{exitCode: 3, steamProcess: true}, custom.Exec{Executable: loaderPath}, nil, "", "false", "")

	out := outcomeOutput(rec)
	if !strings.Contains(out, "Game started.") {
		t.Errorf("the game process did appear (the game-process seam says so) but the run never said %q:\n%s", "Game started.", out)
	}
	if strings.Contains(strings.ToLower(out), "likely causes") {
		t.Errorf("the run reported likely causes although the game did appear:\n%s", out)
	}
	if strings.Contains(strings.ToLower(out), "failed to start") {
		t.Errorf("the run reported a failed launch although the game did appear:\n%s", out)
	}
	if exitCode != common.ErrSuccess {
		t.Errorf("exitCode = %d, want 0: a game that is running is a successful launch", exitCode)
	}
	if len(probe.gameQueries()) == 0 {
		t.Error("the run said the game started without ever consulting the game-process seam")
	}
}

// Criterio H.4: el cliente NO es el loader (el ejecutable del juego a secas).
// Comportamiento actual intacto: "Game started.", sin consultas al seam de
// procesos del juego y sin ventana de espera. El fake devuelve la forma de
// produccion de hoy para este caso (Pid: n, porque el cliente se lanza con
// Pid:true/Wait:false), y el seam de procesos responderia "no corre": si el
// paso esperase o sondease, fallaria por tiempo o mintiera.
func TestDirectGameClientStartsTheGameWithoutProbingOrWaiting(t *testing.T) {
	gameExe := filepath.Join(t.TempDir(), "AoE2DE_s.exe")
	c, rec, probe := newOutcomeLaunchConfig(t, false)

	started := time.Now()
	exitCode := c.LaunchAgentAndGame(&fakeLauncherExecutor{exitCode: 0, steamProcess: true}, custom.Exec{Executable: gameExe}, nil, "", "false", "")
	elapsed := time.Since(started)

	out := outcomeOutput(rec)
	if !strings.Contains(out, "Game started.") {
		t.Errorf("a direct game executable that spawns (Pid != 0) must keep today's %q:\n%s", "Game started.", out)
	}
	if exitCode != common.ErrSuccess {
		t.Errorf("exitCode = %d, want 0", exitCode)
	}
	if queries := probe.gameQueries(); len(queries) != 0 {
		t.Errorf("the step probed the game-process seam (%v) although the client is the game executable itself, launched fire-and-forget: any wait or probe here is a regression", queries)
	}
	if elapsed > 5*time.Second {
		t.Errorf("the step took %s to return for a direct game executable: it must not wait for it", elapsed)
	}
}

// Criterio H.5: el paso no puede bloquearse indefinidamente. Con el loader
// terminado (Result con ExitCode), el juego sin aparecer nunca y un seam de
// procesos que siempre responde "no corre", el paso debe volver solo, dentro
// de una ventana corta. Si el diseno sondea, la ventana limita el sondeo; si
// no vuelve, el test falla a los 15 s en vez de colgar la suite.
func TestColdClientLoaderOutcomeCannotBlockIndefinitely(t *testing.T) {
	loaderPath := writeLoaderWithoutIni(t)
	c, rec, _ := newOutcomeLaunchConfig(t, false)

	type outcome struct{ code int }
	done := make(chan outcome, 1)
	const bound = 15 * time.Second
	testStarted := time.Now()
	go func() {
		code := c.LaunchAgentAndGame(&fakeLauncherExecutor{exitCode: 3, steamProcess: true}, custom.Exec{Executable: loaderPath}, nil, "", "false", "")
		done <- outcome{code}
	}()
	select {
	case o := <-done:
		if elapsed := time.Since(testStarted); elapsed > bound {
			t.Errorf("the step took %s to return: the wait window must be short", elapsed)
		}
		out := outcomeOutput(rec)
		if strings.Contains(out, "Game started.") {
			t.Errorf("the game never appeared but the run said %q:\n%s", "Game started.", out)
		}
		if o.code == common.ErrSuccess {
			t.Error("a launch whose game never appeared was reported with exit code 0")
		}
	case <-time.After(bound):
		t.Fatalf("the step did not return within %s: a ColdClientLoader launch whose game never appears must not be able to block indefinitely", bound)
	}
}
