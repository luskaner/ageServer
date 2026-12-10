package ops

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/luskaner/ageServer/common/executor/exec"
	commonLogger "github.com/luskaner/ageServer/common/logger"
	launcherCommon "github.com/luskaner/ageServer/launcher-common"
	"github.com/luskaner/ageServer/launcher-common/journal"
	"github.com/luskaner/ageServer/launcher-common/ui"
)

// nilFileLogger deja el logger de fichero global a nil durante el test. Con él
// a nil, Root.Buffer ejecuta la función de callback con un writer nil (es nil-safe)
// y WriteFileLog no toca nada: así Revert() puede llegar a la llamada del revert
// de configuración sin leer el journal, los hosts ni los certificados reales.
func nilFileLogger(t *testing.T) {
	t.Helper()
	orig := commonLogger.FileLogger
	commonLogger.FileLogger = nil
	t.Cleanup(func() { commonLogger.FileLogger = orig })
}

// tempStores reemplaza los ArgsStore globales por ficheros temporales para que
// los tests de Config no ensucien el estado real y se restauren automáticamente.
func tempStores(t *testing.T) {
	t.Helper()
	origConfig := launcherCommon.RevertConfigStore
	origCommand := launcherCommon.RevertCommandStore
	launcherCommon.RevertConfigStore = launcherCommon.NewArgsStore(filepath.Join(t.TempDir(), "revert_config.txt"))
	launcherCommon.RevertCommandStore = launcherCommon.NewArgsStore(filepath.Join(t.TempDir(), "revert_command.txt"))
	t.Cleanup(func() {
		launcherCommon.RevertConfigStore = origConfig
		launcherCommon.RevertCommandStore = origCommand
	})
}

// tempJournal instala un journal vacío en un directorio temporal y redirige el
// seam journalOpenFn hacia él, para que ningún test lea el journal real del
// usuario. Devuelve la ruta del journal por si el test quiere rellenarlo.
func tempJournal(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "journal.json")
	setJournalOpenAt(t, path)
	return path
}

// setJournalOpenAt inyecta en el seam del paquete un journal.OpenAt(path).
func setJournalOpenAt(t *testing.T, path string) {
	t.Helper()
	orig := journalOpenFn
	journalOpenFn = func() (*journal.Journal, error) { return journal.OpenAt(path) }
	t.Cleanup(func() { journalOpenFn = orig })
}

// corruptJournal instala un journal ilegible (ErrCorrupt al leerlo).
func corruptJournal(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "journal.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	setJournalOpenAt(t, path)
	return path
}

// appendJournalEntries guarda entradas en el journal de path.
func appendJournalEntries(t *testing.T, path string, entries ...journal.Entry) {
	t.Helper()
	j, err := journal.OpenAt(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if err = j.Append(entry); err != nil {
			t.Fatal(err)
		}
	}
}

// noAgent makes the agent probes answer "not running": the one AgentRunning and
// KillAgent use, and the one Revert uses to decide whether a config-admin-agent
// is worth stopping when there is nothing to revert. Both defaults read the
// machine's process table, so an agent left running by a launcher answered for
// them and a Config with no state of its own still reported teardown work. A test
// that needs the opposite answer injects its own probe.
func noAgent(t *testing.T) {
	t.Helper()
	orig := processFn
	processFn = func(string) (string, *os.Process, error) { return "", nil, errors.New("not running") }
	origAdminRunning := configAdminAgentRunningFn
	configAdminAgentRunningFn = func(bool) bool { return false }
	t.Cleanup(func() {
		processFn = orig
		configAdminAgentRunningFn = origAdminRunning
	})
}

func TestConfigSetGameId(t *testing.T) {
	c := &Config{}
	c.SetGameId("age2")
	if c.gameId != "age2" {
		t.Fatalf("gameId = %q, want age2", c.gameId)
	}
}

func TestConfigRequiresConfigRevert(t *testing.T) {
	tempStores(t)
	c := &Config{}

	// Journal vacío y store vacío: no requiere revert.
	tempJournal(t)
	if c.RequiresConfigRevert() {
		t.Fatal("empty journal and empty store should not require revert")
	}

	// El store legacy con flags sigue bastando por sí solo.
	if err := launcherCommon.RevertConfigStore.Store([]string{"--ip"}); err != nil {
		t.Fatal(err)
	}
	if !c.RequiresConfigRevert() {
		t.Fatal("store with args should require revert")
	}

	// Entradas del journal, de cualquier juego, bastan con el store vacío.
	if err := launcherCommon.RevertConfigStore.Delete(); err != nil {
		t.Fatal(err)
	}
	path := tempJournal(t)
	appendJournalEntries(t, path,
		journal.Entry{Kind: journal.KindHosts, GameId: "age2", State: journal.StateApplied},
	)
	if !c.RequiresConfigRevert() {
		t.Fatal("journal entries of any game should require revert")
	}
}

// Un journal que no se puede leer no dice nada: sin store legacy no hay nada
// constatado que revertir, y con él, el store sigue contando.
func TestConfigRequiresConfigRevertWithCorruptJournal(t *testing.T) {
	tempStores(t)
	c := &Config{}

	corruptJournal(t)
	if c.RequiresConfigRevert() {
		t.Fatal("a corrupt journal proves nothing and an empty store has no flags")
	}

	if err := launcherCommon.RevertConfigStore.Store([]string{"--ip"}); err != nil {
		t.Fatal(err)
	}
	if !c.RequiresConfigRevert() {
		t.Fatal("the legacy store with flags still requires revert")
	}
}

func TestConfigRevertCommand(t *testing.T) {
	tempStores(t)
	c := &Config{}

	// Sin setupCommandRan siempre devuelve vacío.
	if got := c.RevertCommand(); len(got) != 0 {
		t.Fatalf("RevertCommand() = %v, want empty", got)
	}

	// Replace, no Store: el store de comandos se sobrescribe entero (una
	// sesion nunca fusiona su comando con el de otra).
	if err := launcherCommon.RevertCommandStore.Replace([]string{"echo", "hi"}); err != nil {
		t.Fatal(err)
	}
	c.setupCommandRan = true
	got := c.RevertCommand()
	if len(got) != 2 || got[0] != "echo" || got[1] != "hi" {
		t.Fatalf("RevertCommand() = %v", got)
	}

	// Volver a desactivar setupCommandRan devuelve vacío aunque haya store.
	c.setupCommandRan = false
	if got := c.RevertCommand(); len(got) != 0 {
		t.Fatalf("RevertCommand() with setupCommandRan=false = %v, want empty", got)
	}
}

func TestConfigRequiresRunningRevertCommand(t *testing.T) {
	tempStores(t)

	// setupCommandRan false: nunca requiere.
	c := &Config{setupCommandRan: false}
	if c.RequiresRunningRevertCommand() {
		t.Fatal("setupCommandRan=false should not require running revert")
	}

	// setupCommandRan true pero store vacío: no requiere.
	c.setupCommandRan = true
	if c.RequiresRunningRevertCommand() {
		t.Fatal("setupCommandRan=true with empty store should not require")
	}

	// setupCommandRan true y store con args: requiere.
	if err := launcherCommon.RevertCommandStore.Replace([]string{"run"}); err != nil {
		t.Fatal(err)
	}
	if !c.RequiresRunningRevertCommand() {
		t.Fatal("setupCommandRan=true with store should require")
	}
}

// The heading is only honest when there is something to undo. Revert runs on every
// exit, but on a clean run each step already undid its own changes, so all that is
// left is a kill that finds nothing, a log close and a lock release: three things
// that print nothing. Announcing a phase for that is worse than staying quiet,
// because the reader is told to wait for work that does not exist.
func TestHasTeardownWork(t *testing.T) {
	tempStores(t)
	tempJournal(t)
	// Pinned, so the answer does not depend on whether an agent happens to be
	// running on the machine that runs the tests.
	orig := processFn
	t.Cleanup(func() { processFn = orig })
	processFn = func(string) (string, *os.Process, error) { return "", nil, errors.New("not running") }
	if err := launcherCommon.RevertConfigStore.Store([]string{"--revert"}); err != nil {
		t.Fatalf("storing revert args: %v", err)
	}
	c := &Config{}
	if !c.HasTeardownWork() {
		t.Error("a stored revert argument is work")
	}
	if err := launcherCommon.RevertConfigStore.Delete(); err != nil {
		t.Fatalf("clearing the store: %v", err)
	}
	if c.HasTeardownWork() {
		t.Error("a Config that touched nothing must report no work")
	}
	c.serverExe = "server.exe"
	if !c.HasTeardownWork() {
		t.Error("a started server is work")
	}
	c.serverExe = ""
	c.battleServerExe = "bsm.exe"
	if c.HasTeardownWork() {
		t.Error("a battle server executable with no region is not work")
	}
	c.battleServerRegion = "eu"
	if !c.HasTeardownWork() {
		t.Error("a battle server region is work")
	}
}

// Las entradas del journal son trabajo de teardown con el store vacío: el
// cleanup las deshará, así que el aviso de la fase es honesto.
func TestHasTeardownWorkSeesJournalEntries(t *testing.T) {
	tempStores(t)
	path := tempJournal(t)
	noAgent(t)
	appendJournalEntries(t, path,
		journal.Entry{Kind: journal.KindHosts, GameId: "age2", State: journal.StateApplied},
	)
	c := &Config{}
	if !c.HasTeardownWork() {
		t.Error("journal entries are teardown work")
	}
}

// The teardown announces the agent only when there is one to stop. A clean run has
// no agent by then, and "Stopping config-admin-agent..." over nothing is a step
// that did not happen.
func TestKillAgentOnlySpeaksWhenThereIsAnAgent(t *testing.T) {
	orig := processFn
	t.Cleanup(func() { processFn = orig })
	tempJournal(t)
	c := &Config{}
	var out strings.Builder
	console := ui.SetOutput(&out)
	defer console()

	processFn = func(string) (string, *os.Process, error) { return "", nil, errors.New("not running") }
	if c.AgentRunning() {
		t.Error("no agent must not report one running")
	}
	out.Reset()
	c.KillAgent()
	if out.Len() != 0 {
		t.Errorf("KillAgent printed %q with no agent running", out.String())
	}

	processFn = func(string) (string, *os.Process, error) { return "pid", &os.Process{}, nil }
	if !c.AgentRunning() {
		t.Error("a running agent must be reported")
	}
	if !c.HasTeardownWork() {
		t.Error("a running agent is teardown work, and needs its heading")
	}
}

// La llamada al revert de configuración pasa por el seam configRevertFn del
// paquete: (*Config).Revert, tras SetGameId("age2") y con algo que revertir,
// debe llamarlo exactamente una vez con el gameId propio y los mismos argumentos
// de siempre (logRoot del FileLogger, headless false, el writer del buffer, la
// función que anota las opciones y executor.RunRevert).
//
// El recorder no ejecuta el revert real: observa la llamada, no el efecto.
func TestConfigRevertCallsSeamOnceWithSetGameId(t *testing.T) {
	tempStores(t)
	// Entradas en el store legacy bastan para RequiresConfigRevert sin leer
	// ningún journal real; el journal temporal queda vacío.
	tempJournal(t)
	nilFileLogger(t)
	noAgent(t)
	if err := launcherCommon.RevertConfigStore.Store([]string{"--ip"}); err != nil {
		t.Fatal(err)
	}

	var calls int
	var gotGameId, gotLogRoot string
	var gotHeadless bool
	var gotWriter io.Writer
	var gotOptionsFn func(*exec.Options)
	var gotRunRevertFn func([]string, bool, io.Writer, func(*exec.Options)) *exec.Result
	orig := configRevertFn
	configRevertFn = func(gameId string, logRoot string, headless bool, out io.Writer, optionsFn func(options *exec.Options), runRevertFn func(flags []string, bin bool, out io.Writer, optionsFn func(options *exec.Options)) (result *exec.Result)) bool {
		calls++
		gotGameId, gotLogRoot, gotHeadless = gameId, logRoot, headless
		gotWriter, gotOptionsFn, gotRunRevertFn = out, optionsFn, runRevertFn
		return true
	}
	t.Cleanup(func() { configRevertFn = orig })

	c := &Config{}
	c.SetGameId("age2")
	if !c.HasTeardownWork() {
		t.Fatal("a stored revert argument must be teardown work for this test to mean anything")
	}
	c.Revert()

	if calls != 1 {
		t.Fatalf("configRevertFn called %d times, want exactly 1", calls)
	}
	if gotGameId != "age2" {
		t.Errorf("configRevertFn gameId = %q, want age2", gotGameId)
	}
	// El logRoot es la carpeta del FileLogger (vacío aquí: el logger global es
	// nil); el contrato es que sea el mismo valor de siempre, sea cual sea.
	if gotLogRoot != commonLogger.FileLogger.Folder() {
		t.Errorf("configRevertFn logRoot = %q, want the FileLogger folder %q", gotLogRoot, commonLogger.FileLogger.Folder())
	}
	if gotHeadless {
		t.Error("configRevertFn headless = true, want false")
	}
	if gotWriter != nil {
		t.Errorf("configRevertFn writer = %v, want the buffer's writer (nil with no file logger)", gotWriter)
	}
	if gotOptionsFn == nil {
		t.Error("configRevertFn received a nil optionsFn, want the one that annotates the options")
	}
	if gotRunRevertFn == nil {
		t.Error("configRevertFn received a nil runRevertFn, want executor.RunRevert")
	}
}

// Un Config recién Reset() con el store y el journal vacíos no tiene trabajo de
// teardown, y Revert() no puede llegar a llamar al revert de configuración: sin
// nada que revertir, la llamada no se da aunque el caller pida el revert.
func TestConfigRevertWithoutTeardownWorkCallsNothing(t *testing.T) {
	tempStores(t)
	tempJournal(t)
	nilFileLogger(t)
	noAgent(t)

	var calls int
	orig := configRevertFn
	configRevertFn = func(string, string, bool, io.Writer, func(*exec.Options), func([]string, bool, io.Writer, func(*exec.Options)) *exec.Result) bool {
		calls++
		return true
	}
	t.Cleanup(func() { configRevertFn = orig })

	c := &Config{}
	c.Reset()
	if c.HasTeardownWork() {
		t.Fatal("a freshly Reset() Config with empty stores and journal has no teardown work")
	}
	c.Revert()
	if calls != 0 {
		t.Errorf("configRevertFn called %d times with no teardown work, want 0", calls)
	}
}
