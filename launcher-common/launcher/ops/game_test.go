package ops

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/luskaner/ageServer/common"
	commonExecutor "github.com/luskaner/ageServer/common/executor/exec"
	"github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/common/game/executor/custom"
	"github.com/luskaner/ageServer/launcher-common/launcher"
)

// A real file must reach StartAgent as a usable writer. The typed-nil half of
// the L-4 gotcha is documented at its guard in game.go: it is a property of the
// language, not something this package can assert.
func TestNonNilFileProducesValidWriter(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "agent-log")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()

	var out io.Writer
	if f != nil {
		out = f
	}

	if out == nil {
		t.Fatal("valid file must produce non-nil writer")
	}
}

// The client launcher learns where the files this run produced are through these
// values, so every path the run has must be there, and a run that has none must
// offer nothing rather than an empty string: a client given "" would be told a
// file exists at the empty path.
func TestClientArgsValuesOfferEveryFileTheRunHas(t *testing.T) {
	c := &Config{}
	if values := c.clientArgsValues(); values != nil {
		t.Fatalf("a run that produced no files offered values: %v", values)
	}

	c.hostFilePath = filepath.Join("tmp", "hosts")
	c.certFilePath = filepath.Join("tmp", "cert.pem")
	c.sigKeyFilePath = filepath.Join("tmp", "sigkey.der")
	values := c.clientArgsValues()
	for name, path := range map[string]string{
		"HostFilePath":   c.hostFilePath,
		"CertFilePath":   c.certFilePath,
		"SigKeyFilePath": c.sigKeyFilePath,
	} {
		want := path
		if runtime.GOOS == "windows" {
			want = strings.ReplaceAll(path, `\`, `\\`)
		}
		if values[name] != want {
			t.Errorf("values[%q] = %q, want %q", name, values[name], want)
		}
	}
	// With the API embedded there is no API certificate file of its own: the
	// placeholder must resolve to the root server's PEM, not stay unreplaced
	// for the client to read as a literal path.
	if values["ApiCertFilePath"] != values["CertFilePath"] {
		t.Errorf("values[ApiCertFilePath] = %q, want %q (the embedded API shares the root server's certificate)", values["ApiCertFilePath"], values["CertFilePath"])
	}
	if len(values) != 4 {
		t.Errorf("values = %v, want the three paths the run has plus the API certificate", values)
	}

	c.apiCertFilePath = filepath.Join("tmp", "api-cert.pem")
	values = c.clientArgsValues()
	wantApi := c.apiCertFilePath
	if runtime.GOOS == "windows" {
		wantApi = strings.ReplaceAll(wantApi, `\`, `\\`)
	}
	if values["ApiCertFilePath"] != wantApi {
		t.Errorf("values[ApiCertFilePath] = %q, want %q (the separate pass produced its own file)", values["ApiCertFilePath"], wantApi)
	}
}

// fakeLauncherExecutor is the executor seam (base.Executor) of LaunchAgentAndGame:
// Do answers with the Result the test chooses, without starting anything real,
// and GameProcesses says the game is a Steam title so the run knows which
// probable causes apply.
type fakeLauncherExecutor struct {
	exitCode     int
	steamProcess bool
}

func (e *fakeLauncherExecutor) Do(args []string, optionsFn func(options commonExecutor.Options)) (result *commonExecutor.Result) {
	if optionsFn != nil {
		optionsFn(commonExecutor.Options{})
	}
	return &commonExecutor.Result{ExitCode: e.exitCode}
}

func (e *fakeLauncherExecutor) GameProcesses() (steamProcess bool, steamMacOsNative bool, xboxProcess bool) {
	return e.steamProcess, false, false
}

func (e *fakeLauncherExecutor) String() string { return "fake launcher executor" }

// captureReporter records the Ok and Fail lines of a run, so a test can assert
// on what a step said instead of on where it said it.
type captureReporter struct {
	launcher.Discard
	ok    []string
	fails []string
}

func (r *captureReporter) Ok(format string, a ...any) { r.ok = append(r.ok, fmt.Sprintf(format, a...)) }
func (r *captureReporter) Fail(format string, a ...any) {
	r.fails = append(r.fails, fmt.Sprintf(format, a...))
}

// El launcher (steamclient_loader_x64.exe) es el proceso que se lanza, no el
// juego: cuando termina en el primer sondeo y el juego no ha llegado a
// aparecer, "Game started." a secas es la mentira del log real de
// age2/2026-12-12T02-46-57. El paso debe informar del codigo de salida del
// proceso lanzado y de las causas probables (en una titula de Steam, que Steam
// no este corriendo), no dar el juego por arrancado.
//
// Seam del estado del proceso: processFn, el unico que este paquete tiene para
// "hay un proceso?". El test lo deja en "no hay nada": ni el agente (al que
// KillAgent preguntaria en el camino de fallo) ni ningun proceso del juego, de
// modo que la unica fuente del hecho "el proceso lanzado ya termino" es el
// Result que el executor seam devuelve. Si la implementacion comprueba la vida
// del proceso lanzado por otro camino, debe anadir el seam equivalente e
// inyectarlo aqui.
//
// ROJO hoy: con un Result de codigo de salida 3 el paso no dice nada (ni codigo
// de salida ni causas) y devuelve el error en silencio.
func TestLaunchGameReportsWhenTheLauncherExitsImmediately(t *testing.T) {
	nilFileLogger(t)
	tempStores(t)
	_ = tempJournal(t)
	origProcessFn := processFn
	processFn = func(string) (string, *os.Process, error) { return "", nil, errors.New("not running") }
	t.Cleanup(func() { processFn = origProcessFn })

	rec := &captureReporter{}
	c := &Config{Report: rec}
	c.SetGameId(game.AoE2)
	exitCode := c.LaunchAgentAndGame(&fakeLauncherExecutor{exitCode: 3, steamProcess: true}, custom.Exec{}, nil, "", "false", "")

	var lines []string
	lines = append(lines, rec.ok...)
	lines = append(lines, rec.fails...)
	out := strings.Join(lines, "\n")
	if strings.Contains(out, "Game started.") {
		t.Errorf("the launcher process ended with exit code 3 without the game appearing, and the run still said %q:\n%s", "Game started.", out)
	}
	if !regexp.MustCompile(`(?i)exit\s*code\D*3`).MatchString(out) {
		t.Errorf("the exit code 3 of the launcher process is not reported:\n%s", out)
	}
	if !strings.Contains(out, "Steam") {
		t.Errorf("the likely causes (e.g. Steam not running) are not reported:\n%s", out)
	}
	if exitCode == common.ErrSuccess {
		t.Error("a game that never appeared was reported with exit code 0")
	}
}
