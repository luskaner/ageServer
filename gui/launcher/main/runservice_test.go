package main

import (
	"context"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	mapset "github.com/deckarep/golang-set/v3"
	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/launcher-common/launcher"
	"github.com/luskaner/ageServer/launcher-common/launcher/server"
)

// chdir moves into dir for the duration of the test: the launcher resolves its
// configuration paths relative to the working directory, which is what
// ChdirToExe sets in the real binary.
func chdir(t *testing.T, dir string) {
	t.Helper()
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(previous); err != nil {
			t.Errorf("restore working directory: %v", err)
		}
	})
}

func writeFile(t *testing.T, path string, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestExitTableCoversEveryCode is the guard the result screen needs: a code the
// shared launcher can return must have a sentence here, or the user would see a
// number. A new constant in launcher-common breaks this test until the window
// learns to say it.
func TestExitTableCoversEveryCode(t *testing.T) {
	for code := range common.ErrLast {
		if _, ok := exitText[code]; !ok {
			t.Errorf("no text for common exit code %d", code)
		}
	}
	for code := launcher.ErrInvalidCanTrustCertificate; code <= launcher.ErrReadApiCACert; code++ {
		if _, ok := exitText[code]; !ok {
			t.Errorf("no text for launcher exit code %d", code)
		}
	}
	for code := range exitText {
		if text, _ := textFor(code); text == "" {
			t.Errorf("exit code %d has an empty text", code)
		}
	}
}

func TestCanceledCodes(t *testing.T) {
	for _, code := range []int{launcher.ErrCanceled, launcher.ErrServerStartCanceled, common.ErrSignal} {
		if _, canceled := textFor(code); !canceled {
			t.Errorf("exit code %d should be reported as a cancelation", code)
		}
	}
	if _, canceled := textFor(common.ErrSuccess); canceled {
		t.Fatal("success reported as a cancelation")
	}
}

// TestGamesReturnsExistingConfigPath: the first screen shows which config.toml
// was found, so a boolean is not enough.
func TestGamesReturnsExistingConfigPath(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)
	writeFile(t, filepath.Join("resources", "config.toml"), "Log = false\n")

	service := newRunService("test", nil, UIState{Kind: "ready"})
	games := service.Games()
	if len(games) == 0 {
		t.Fatal("no games returned")
	}
	if want := filepath.Join("resources", "config.toml"); games[0].MainConfigPath != want {
		t.Fatalf("main config path = %q, want %q", games[0].MainConfigPath, want)
	}
	if games[0].GameConfigPath != "" {
		t.Fatalf("game config path = %q, want empty", games[0].GameConfigPath)
	}
}

// TestResolveDoesNotLeakGameFile is the invariant that LoadConfig's write-back
// of the game file must not survive into the next resolution: resolving age2 and
// then age3 has to name age3's file, not age2's.
func TestResolveDoesNotLeakGameFile(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)
	writeFile(t, filepath.Join("resources", "config.toml"), "Log = false\n")
	writeFile(t, filepath.Join("resources", "config.age2.toml"), "[Game]\n")
	writeFile(t, filepath.Join("resources", "config.age3.toml"), "[Game]\n")

	service := newRunService("test", nil, UIState{Kind: "ready"})
	age2, err := service.Resolve("age2")
	if err != nil {
		t.Fatalf("resolve age2: %v", err)
	}
	if file := rowValue(age2, "Game configuration"); filepath.Base(file) != "config.age2.toml" {
		t.Fatalf("age2 game file = %q", file)
	}
	age3, err := service.Resolve("age3")
	if err != nil {
		t.Fatalf("resolve age3: %v", err)
	}
	if file := rowValue(age3, "Game configuration"); filepath.Base(file) != "config.age3.toml" {
		t.Fatalf("age3 game file = %q, want config.age3.toml", file)
	}
}

// rowValue is the value of the row a plan shows under a label, or "" when the
// plan does not show it at all.
func rowValue(plan SessionPlan, label string) string {
	for _, section := range plan.Sections {
		for _, row := range section.Rows {
			if row.Label == label {
				return row.Value
			}
		}
	}
	return ""
}

// rowSource is the layer the plan says a value came from, or "" when the plan
// does not show the row.
func rowSource(plan SessionPlan, label string) string {
	for _, section := range plan.Sections {
		for _, row := range section.Rows {
			if row.Label == label {
				return row.Source
			}
		}
	}
	return ""
}

// hasSection reports whether the plan shows a section at all.
func hasSection(plan SessionPlan, title string) bool {
	for _, section := range plan.Sections {
		if section.Title == title {
			return true
		}
	}
	return false
}

// The screen lists every setting, not only the ones that leave their default:
// what a launch does is the whole configuration, and a person reading it needs
// to know both what it says and which layer said it.
func TestResolveShowsEverySettingWithItsSource(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)
	writeFile(t, filepath.Join("resources", "config.toml"), "[Config]\nCanAddHost = false\n")

	service := newRunService("test", nil, UIState{Kind: "ready"})
	plan, err := service.Resolve("age2")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	for _, title := range []string{filesTitle, generalTitle, certificatesTitle, serverTitle, programsTitle, clientTitle} {
		if !hasSection(plan, title) {
			t.Errorf("the plan has no %q section", title)
		}
	}

	// The file said no, and the row says so and says who said it.
	if got := rowValue(plan, "Point the official domain to the server"); got != "No" {
		t.Errorf("CanAddHost = %q, want No", got)
	}
	if got := rowSource(plan, "Point the official domain to the server"); got != "file" {
		t.Errorf("CanAddHost source = %q, want file", got)
	}
	// A setting nobody touched is still a row, and it is the default.
	if got := rowValue(plan, "Reach the internet when needed"); got != "Yes" {
		t.Errorf("CanUseInternet = %q, want Yes", got)
	}
	if got := rowSource(plan, "Reach the internet when needed"); got != "default" {
		t.Errorf("CanUseInternet source = %q, want default", got)
	}
	// The game was chosen to get here, so it is not a row of its own.
	for _, section := range plan.Sections {
		for _, row := range section.Rows {
			if row.Label == "Game" || row.Label == "Game ID" {
				t.Errorf("the plan shows the game as a row: %q", row.Label)
			}
		}
	}
}

// The two file rows are not settings, but which layer is in charge of the run is
// still worth a badge: a file that exists spoke, and a missing one leaves the
// defaults.
func TestResolveSaysWhichFileLayerSpoke(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)

	service := newRunService("test", nil, UIState{Kind: "ready"})
	empty, err := service.Resolve("age2")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	for _, label := range []string{"Main configuration", "Game configuration"} {
		if got := rowSource(empty, label); got != "default" {
			t.Errorf("%s source with no files = %q, want default", label, got)
		}
		if got := rowValue(empty, label); got != "None found, the defaults are used" {
			t.Errorf("%s value = %q", label, got)
		}
	}

	dir = t.TempDir()
	chdir(t, dir)
	writeFile(t, filepath.Join("resources", "config.toml"), "Log = false\n")
	writeFile(t, filepath.Join("resources", "config.age2.toml"), "[Game]\n")
	plan, err := service.Resolve("age2")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	for _, label := range []string{"Main configuration", "Game configuration"} {
		if got := rowSource(plan, label); got != "file" {
			t.Errorf("%s source = %q, want file", label, got)
		}
	}
}

// A flag is the last layer, so it is the one reported when a file and an
// argument disagree.
func TestResolveNamesTheFlagAsTheSource(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)
	writeFile(t, filepath.Join("resources", "config.toml"), "[Config]\nCanUseInternet = true\n")

	service := newRunService("test", []string{"--internet=false"}, UIState{Kind: "ready"})
	plan, err := service.Resolve("age2")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if got := rowValue(plan, "Reach the internet when needed"); got != "No" {
		t.Errorf("CanUseInternet = %q, want No", got)
	}
	if got := rowSource(plan, "Reach the internet when needed"); got != "flag" {
		t.Errorf("CanUseInternet source = %q, want flag", got)
	}
}

// "auto" and "required" are decisions the launch takes later, so the row spells
// the decision out instead of leaving a word that says nothing.
func TestResolveSpellsOutAutomaticValues(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)

	service := newRunService("test", nil, UIState{Kind: "ready"})
	plan, err := service.Resolve("age2")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	automatic := map[string]string{
		"Start a server":          "Search the network while you choose a server",
		"Stop the server on exit": "When this run started it",
		"Isolate the profiles":    "Yes, the game's own launcher needs it",
		"Server to connect to":    "Looked for when a server is needed",
		"Isolated data folder":    "The working directory",
		"External API server":     "Embedded in the server",
		"Games served":            "Only the game being launched",
	}
	for label, want := range automatic {
		if got := rowValue(plan, label); got != want {
			t.Errorf("%s = %q, want %q", label, got, want)
		}
	}
}

// rowTone is the tone the plan paints a row with: "yes", "no", "auto" or "".
func rowTone(plan SessionPlan, label string) string {
	for _, section := range plan.Sections {
		for _, row := range section.Rows {
			if row.Label == label {
				return row.Tone
			}
		}
	}
	return ""
}

// hasRow reports whether the plan shows a row with that description.
func hasRow(plan SessionPlan, label string) bool {
	for _, section := range plan.Sections {
		for _, row := range section.Rows {
			if row.Label == label {
				return true
			}
		}
	}
	return false
}

// The configuration depends on the game: a row the game never reads is not a
// row, and an "auto" the game already answers is shown as the answer.
func TestResolveLeavesOutWhatTheGameDoesNotRead(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)
	service := newRunService("test", nil, UIState{Kind: "ready"})

	// AoE: DE has no metadata to isolate.
	age1, err := service.Resolve("age1")
	if err != nil {
		t.Fatalf("resolve age1: %v", err)
	}
	if hasRow(age1, "Isolate the metadata") {
		t.Error("age1 shows a metadata isolation it does not have")
	}
	if !hasRow(age1, "Isolate the profiles") {
		t.Error("age1 lost its profile isolation")
	}
	if hasRow(age1, "Trust the certificate in the game") {
		t.Error("age1 shows a game certificate trust it does not have")
	}

	// A "required" manager follows the game: AoE IV needs a standalone battle
	// server, so the manager runs and the program it runs is worth a row.
	writeFile(t, filepath.Join("resources", "config.toml"),
		"[Server.BattleServerManager]\nRun = 'required'\n")
	age4, err := service.Resolve("age4")
	if err != nil {
		t.Fatalf("resolve age4: %v", err)
	}
	if got := rowValue(age4, "Battle server manager"); got != "Yes, this game needs a battle server" {
		t.Errorf("age4 battle server manager = %q", got)
	}
	if !hasRow(age4, "Manager program") {
		t.Error("age4 does not say which battle server manager it runs")
	}
	if hasRow(age4, "Trust the certificate in the game") {
		t.Error("age4 shows a game certificate trust it does not have")
	}

	// AoE II does not need one, so neither the manager nor its program is left
	// to review. On macOS which build was found only decides that later.
	age2, err := service.Resolve("age2")
	if err != nil {
		t.Fatalf("resolve age2: %v", err)
	}
	if !hasRow(age2, "Trust the certificate in the game") {
		t.Error("age2 lost the game certificate trust it reads")
	}
	if runtime.GOOS == "darwin" {
		if got := rowValue(age2, "Battle server manager"); got != "Only when the game needs it" {
			t.Errorf("age2 battle server manager on darwin = %q", got)
		}
	} else {
		if got := rowValue(age2, "Battle server manager"); got != "No, this game does not need one" {
			t.Errorf("age2 battle server manager = %q", got)
		}
		if hasRow(age2, "Manager program") {
			t.Error("age2 shows a battle server manager program it never runs")
		}
	}

	// Broadcasting a battle server is a Windows question, and only for the games
	// whose battle server runs on this machine.
	broadcast := "Broadcast the battle server"
	if runtime.GOOS == "windows" {
		if !hasRow(age2, broadcast) {
			t.Error("age2 on Windows lost the broadcast row it reads")
		}
		if hasRow(age4, broadcast) {
			t.Error("age4 shows a broadcast row the launch ignores")
		}
	} else if hasRow(age2, broadcast) {
		t.Error("a non-Windows run shows a broadcast row it ignores")
	}
}

// The tone is what makes the screen readable at a glance: a green tick for what
// will happen, a red cross for what will not, an hourglass for what the launch
// still decides, and nothing at all for a value that is only a fact.
func TestResolvePaintsWhatHappens(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)

	service := newRunService("test", nil, UIState{Kind: "ready"})
	plan, err := service.Resolve("age2")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	want := map[string]string{
		"Reach the internet when needed":            "yes",
		"Write a log file":                          "no",
		"Point the official domain to the server":   "yes",
		"Commands run after setup":                  "no",
		"Trust the certificate in the system store": "",
		"Start a server":                            "auto",
		"Stop the server on exit":                   "auto",
		"Server to connect to":                      "auto",
		"Games served":                              "",
		"Server program":                            "auto",
		"External API server":                       "",
		"Battle server manager":                     "no",
		"Isolate the profiles":                      "yes",
		"Announced ports":                           "",
		"Main configuration":                        "",
	}
	for label, tone := range want {
		if got := rowTone(plan, label); got != tone {
			t.Errorf("%s tone = %q, want %q", label, got, tone)
		}
	}
}

// A custom client launcher does not need the isolation, so the rows say what will
// happen and the folder that will not be used is gone.
func TestResolveResolvesIsolationForACustomLauncher(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)
	writeFile(t, filepath.Join("resources", "config.toml"),
		"[Client]\nExecutable = 'C:/Games/launcher.exe'\n")

	service := newRunService("test", nil, UIState{Kind: "ready"})
	plan, err := service.Resolve("age2")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	// The word in the file is "required"; the row says it will not happen, and
	// why.
	for _, label := range []string{"Isolate the profiles", "Isolate the metadata"} {
		if got := rowValue(plan, label); got != "No, only the game's own launcher needs it" {
			t.Errorf("%s = %q", label, got)
		}
	}
	if hasRow(plan, "Isolated data folder") {
		t.Error("an isolation that will not happen still names its folder")
	}
}

// A server the configuration decided is what the rows and the sentence at the
// top of the screen say: the launch will not search for anything.
func TestResolveShowsConfiguredServer(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)
	writeFile(t, filepath.Join("resources", "config.toml"),
		"[Server]\nStart = 'false'\nHost = '192.168.1.9'\nGames = ['age2']\n")

	service := newRunService("test", nil, UIState{Kind: "ready"})
	plan, err := service.Resolve("age2")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if got := rowValue(plan, "Start a server"); got != "No" {
		t.Errorf("Start = %q, want No", got)
	}
	if got := rowValue(plan, "Server to connect to"); got != "192.168.1.9" {
		t.Errorf("Host = %q", got)
	}
	// A list that already matches the launch is the single-game behaviour.
	if got := rowValue(plan, "Games served"); got != "Only the game being launched" {
		t.Errorf("Games = %q", got)
	}
	if plan.Server != "Use the server at 192.168.1.9." {
		t.Errorf("server sentence = %q", plan.Server)
	}
}

// A server that serves another game besides this one is news: stopping it would
// cut off somebody else, and the row is the only place that says so.
func TestResolveShowsServerGamesWhenTheyDiffer(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)
	writeFile(t, filepath.Join("resources", "config.toml"),
		"[Server]\nStart = 'true'\nGames = ['age2', 'age3']\n")

	service := newRunService("test", nil, UIState{Kind: "ready"})
	plan, err := service.Resolve("age2")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if got := rowValue(plan, "Games served"); got != "age2, age3" {
		t.Errorf("Games = %q", got)
	}
}

// TestReporterPrefersFailureSentenceOverFaultDetail: the result screen shows
// the sentence of a failure, not the "Exit code: N." detail a privileged helper
// may write after it. The detail is still the fallback for a failure that never
// had a sentence.
func TestReporterPrefersFailureSentenceOverFaultDetail(t *testing.T) {
	reporter := &windowReporter{}
	reporter.Fail("Failed to backup profiles.")
	reporter.Fault("Exit code: 16.")
	if got := reporter.failure(); got != "Failed to backup profiles." {
		t.Fatalf("failure() = %q, want the failure sentence", got)
	}

	reporter.Fail("A later failure.")
	if got := reporter.failure(); got != "A later failure." {
		t.Fatalf("failure() = %q, want the newest failure sentence", got)
	}

	reporter.reset()
	reporter.Fault("Only a detail.")
	if got := reporter.failure(); got != "Only a detail." {
		t.Fatalf("failure() = %q, want the fault detail fallback", got)
	}
}

// TestServerQuestionRefusesAnAnswerItCannotUse: the rows are repainted while the
// search finds more, so an answer names a server and not a position, and a host
// typed by hand is checked where it is answered. A refusal leaves the question
// open: closing it to ask again would wipe the field the person is editing, and
// the run must never be sent after a server that was never offered.
func TestServerQuestionRefusesAnAnswerItCannotUse(t *testing.T) {
	hub := &promptHub{}
	offered := []launcher.ServerCandidate{{Ip: "192.168.1.5"}, {Ip: "192.168.1.6"}}
	answers := make(chan Answer, 1)
	go func() {
		answers <- hub.ask(promptRequest{Kind: promptSelectServer, Servers: offered, Actions: serverActions, NeedsHost: true})
	}()

	// The prompt is emitted and waits; the id is the first of the hub.
	deadline := time.Now().Add(time.Second)
	for hub.pendingID() == "" && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	id := hub.pendingID()
	if id == "" {
		t.Fatal("the prompt was never emitted")
	}
	for _, refused := range []Answer{
		{Key: "10.0.0.9"},                      // a server no round found
		{Action: "unknown"},                    // a button it is not offering
		{Action: actionEnterHost, Text: "   "}, // nothing typed
		{Action: actionEnterHost, Text: "::1"}, // IPv6
	} {
		if hub.answer(id, refused).Accepted {
			t.Fatalf("the question took an answer it cannot use: %+v", refused)
		}
		if hub.pendingID() != id {
			t.Fatalf("the question closed on %+v, want it still waiting", refused)
		}
	}

	if !hub.answer(id, Answer{Action: actionEnterHost, Text: "server.lan"}).Accepted {
		t.Fatal("the question refused a host it can use")
	}
	if reply := <-answers; reply.Text != "server.lan" {
		t.Fatalf("answer = %+v, want the typed host", reply)
	}
}

// TestServerQuestionTakesARowAndAnAction: the two ways of answering a server
// question both reach the run, and only the ones the question offered.
func TestServerQuestionTakesARowAndAnAction(t *testing.T) {
	hub := &promptHub{}
	offered := []launcher.ServerCandidate{{Ip: "192.168.1.5"}}

	for _, want := range []Answer{{Key: "192.168.1.5"}, {Action: actionOwnServer}} {
		answers := make(chan Answer, 1)
		go func() {
			answers <- hub.ask(promptRequest{Kind: promptSelectServer, Servers: offered, Actions: serverActions})
		}()
		deadline := time.Now().Add(time.Second)
		for hub.pendingID() == "" && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		if !hub.answer(hub.pendingID(), want).Accepted {
			t.Fatalf("answer did not close the prompt for %+v", want)
		}
		if got := <-answers; got != want {
			t.Fatalf("answer = %+v, want %+v", got, want)
		}
	}
}

// TestServerQuestionRepaintsWhileItWaits: the search keeps finding servers under
// an open question, and the window has to hear about them under the same id, so a
// table grows instead of a second question opening over the first.
func TestServerQuestionRepaintsWhileItWaits(t *testing.T) {
	type event struct {
		name    string
		payload any
	}
	var (
		mu     sync.Mutex
		events []event
	)
	previous := hubEvents
	hubEvents = func(name string, payload any) {
		mu.Lock()
		events = append(events, event{name: name, payload: payload})
		mu.Unlock()
	}
	t.Cleanup(func() { hubEvents = previous })

	hub := &promptHub{}
	pending, ok := hub.open(promptRequest{Kind: promptSelectServer})
	if !ok {
		t.Fatal("the question was not published")
	}
	hub.updateServers(pending, []launcher.ServerCandidate{{Ip: "192.168.1.5"}})

	mu.Lock()
	defer mu.Unlock()
	ids := map[string]bool{}
	rows := 0
	for _, got := range events {
		request, isRequest := got.payload.(promptRequest)
		if got.name != "dialog-request" || !isRequest {
			continue
		}
		ids[request.ID] = true
		rows = len(request.Servers)
	}
	if len(ids) != 1 {
		t.Fatalf("the repaint opened %d questions, want 1: %v", len(ids), ids)
	}
	if rows != 1 {
		t.Fatalf("the repaint left %d rows, want the server it found", rows)
	}
}

// TestHubResetClearsAbandoned: Cancel leaves the backend answering by itself,
// and Start has to clear that so "Launch again" asks again.
func TestHubResetClearsAbandoned(t *testing.T) {
	hub := &promptHub{}
	hub.abandon()
	if reply := hub.ask(promptRequest{Kind: promptConfirmStart}); reply.Accept {
		t.Fatal("abandoned hub confirmed a server start")
	}

	hub.reset()
	answers := make(chan Answer, 1)
	go func() {
		answers <- hub.ask(promptRequest{Kind: promptConfirmStart})
	}()
	deadline := time.Now().Add(time.Second)
	for hub.pendingID() == "" && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	id := hub.pendingID()
	if id == "" {
		t.Fatal("the prompt was never emitted")
	}
	if !hub.answer(id, Answer{Accept: true}).Accepted {
		t.Fatal("the reset hub did not wait for an answer")
	}
	if reply := <-answers; !reply.Accept {
		t.Fatal("the answered prompt was not the run's answer")
	}
}

// TestAbandonTellsTheWindowTheDialogIsGone: Stop answers the pending question
// with its default, and the window has to hear that too. Without the event the
// dialog stayed on screen over a run that was already over.
func TestAbandonTellsTheWindowTheDialogIsGone(t *testing.T) {
	type event struct {
		name    string
		payload any
	}
	var (
		mu     sync.Mutex
		events []event
	)
	// The hub emits from the run's goroutine and from the one that answers, so
	// the collector is guarded like the window it stands in for.
	listenPrompts(t, func(name string, payload any) {
		mu.Lock()
		events = append(events, event{name: name, payload: payload})
		mu.Unlock()
	})

	hub := &promptHub{}
	answers := make(chan Answer, 1)
	go func() {
		answers <- hub.ask(promptRequest{Kind: promptSelectServer, Servers: []launcher.ServerCandidate{{Ip: "192.168.1.5"}, {Ip: "192.168.1.6"}}})
	}()
	deadline := time.Now().Add(time.Second)
	for hub.pendingID() == "" && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	id := hub.pendingID()
	if id == "" {
		t.Fatal("the prompt was never emitted")
	}

	hub.abandon()
	if reply := <-answers; reply.Accept {
		t.Fatalf("abandoned picker accepted: %+v", reply)
	}
	mu.Lock()
	defer mu.Unlock()
	var closed bool
	for _, got := range events {
		if got.name == "dialog-request" {
			continue
		}
		if got.name != "dialog-closed" {
			t.Fatalf("unexpected event %q", got.name)
		}
		if payload, ok := got.payload.(map[string]any); ok && payload["id"] == id {
			closed = true
		}
	}
	if !closed {
		t.Fatalf("abandon never announced the closed dialog: %+v", events)
	}
}

// TestCollectingReporterKeepsOnlyAdvisoryLines: the Session screen paints these
// lines above the plan, so only the ones that are a problem belong there. A load
// reports its ordinary work too, and none of that is worth presenting as a
// warning.
func TestCollectingReporterKeepsOnlyAdvisoryLines(t *testing.T) {
	reporter := &collectingReporter{}
	reporter.Info("an ordinary line")
	reporter.Ok("another one")
	reporter.Step("a step")
	reporter.Detail("a detail")
	reporter.Println("a plain line")
	reporter.Warn("a warning")
	reporter.Fail("a failure")

	got := reporter.warnings()
	want := []string{"a warning", "a failure"}
	if !slices.Equal(got, want) {
		t.Fatalf("warnings() = %q, want %q", got, want)
	}
}

// TestFinishIsIdempotent: Start and the run itself both end a launch, and the
// second of them must not close the channel twice.
func TestFinishIsIdempotent(t *testing.T) {
	service := newRunService("test", nil, UIState{Kind: "ready"})
	done := make(chan struct{})
	service.done = done
	service.finish(done)
	select {
	case <-done:
	default:
		t.Fatal("finish did not close the launch's channel")
	}
	if service.done != nil {
		t.Fatal("finish left the launch's channel in place")
	}
	service.finish(done) // a second end of the same launch is a no-op
}

// blockedLaunch starts a launch that stops on the missing-server question, which
// is the part of a launch that happens before the run's own goroutine. The
// cleanup cancels it, so a failing assertion never leaves a launch behind.
func blockedLaunch(t *testing.T) (*RunService, <-chan StartOutcome) {
	t.Helper()
	dir := t.TempDir()
	chdir(t, dir)
	writeFile(t, filepath.Join("resources", "config.toml"), "Log = false\n")

	previous := searchServers
	// The context of the question is the first argument of a pass: this search
	// ignores it, because the question is where this launch waits.
	searchServers = func(_ context.Context, _ string, _ mapset.Set[netip.Addr], _ mapset.Set[uint16], _ server.Progress) []launcher.ServerCandidate {
		// An empty LAN: the question is where the launch waits, and it waits
		// while the search keeps finding nothing.
		return nil
	}
	t.Cleanup(func() { searchServers = previous })
	// The launch finds the game before it asks about the server, and a test
	// machine has no game installed: the question only exists if the game is
	// there, so the search is answered here.
	previousLocate := locateGameFn
	locateGameFn = func(string, *launcher.Configuration) (string, bool) { return "Steam", true }
	t.Cleanup(func() { locateGameFn = previousLocate })

	service := newRunService("test", nil, UIState{Kind: "ready"})
	outcome := make(chan StartOutcome, 1)
	go func() { outcome <- service.Start("age2", RunOptions{}) }()
	// The cleanup waits on the channel the window-close path waits on, so it is
	// the same invariant the test asserts and it holds whether or not the test
	// already read the outcome.
	t.Cleanup(func() {
		service.cancelRunning()
		select {
		case <-service.doneChan():
		case <-time.After(5 * time.Second):
			t.Error("the launch did not end after being canceled")
		}
	})

	deadline := time.Now().Add(5 * time.Second)
	for service.hub.pendingID() == "" && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if service.hub.pendingID() == "" {
		t.Fatal("the missing-server question never appeared")
	}
	return service, outcome
}

// TestCancelDuringTheMissingServerQuestionEndsTheLaunch: the window can be closed
// while the discovery question is open, which is before the run's own goroutine
// exists. Closing has to cancel that question, end the launch and release the
// waiter that closes the window.
func TestCancelDuringTheMissingServerQuestionEndsTheLaunch(t *testing.T) {
	service, outcome := blockedLaunch(t)
	if !service.cancelRunning() {
		t.Fatal("closing the window found nothing to cancel")
	}
	select {
	case got := <-outcome:
		if !got.Canceled {
			t.Fatalf("outcome = %+v, want a cancelation", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the launch did not end after being canceled")
	}
	// The window-close path waits on this channel, so it has to be closed even
	// though no run ever started.
	select {
	case <-service.doneChan():
	default:
		t.Fatal("the launch did not release the window-close waiter")
	}
}

// TestStartRefusesASecondLaunchWhileTheQuestionIsOpen: the launch is claimed
// before the discovery, so a second click cannot start a second one.
func TestStartRefusesASecondLaunchWhileTheQuestionIsOpen(t *testing.T) {
	service, _ := blockedLaunch(t)
	second := service.Start("age2", RunOptions{})
	if second.OK {
		t.Fatal("a second launch was accepted while the first was still asking")
	}
	if second.ExitCode != common.ErrPidLock {
		t.Fatalf("exit code = %d, want %d", second.ExitCode, common.ErrPidLock)
	}
}

// promptEvents routes the questions the window would have been shown to the test
// that is listening.
//
// The hook is installed once and dispatches through a guarded sink instead of
// being swapped per test: the search goroutine can outlive the answer that ends
// its question by the tail of a round, and swapping a variable it reads would be
// a data race the detector is right about.
var promptEvents struct {
	mu   sync.Mutex
	sink func(name string, payload any)
}

func init() {
	hubEvents = func(name string, payload any) {
		promptEvents.mu.Lock()
		sink := promptEvents.sink
		promptEvents.mu.Unlock()
		if sink != nil {
			sink(name, payload)
		}
	}
}

// listenPrompts points the hook at a collector for the duration of one test.
func listenPrompts(t *testing.T, sink func(name string, payload any)) {
	t.Helper()
	promptEvents.mu.Lock()
	promptEvents.sink = sink
	promptEvents.mu.Unlock()
	t.Cleanup(func() {
		promptEvents.mu.Lock()
		promptEvents.sink = nil
		promptEvents.mu.Unlock()
	})
}

// stubSearch replaces the discovery for one test, with the round number it is
// asked for, so a test can make the network fill up while a question waits.
func stubSearch(t *testing.T, round func(call int) []launcher.ServerCandidate) *atomic.Int32 {
	t.Helper()
	var calls atomic.Int32
	previous := searchServers
	searchServers = func(_ context.Context, _ string, _ mapset.Set[netip.Addr], _ mapset.Set[uint16], _ server.Progress) []launcher.ServerCandidate {
		call := int(calls.Add(1))
		// A round takes seconds in the real thing; a test needs the loop to hand
		// over between rounds, not to burn a core while it waits.
		time.Sleep(2 * time.Millisecond)
		return round(call)
	}
	t.Cleanup(func() { searchServers = previous })
	return &calls
}

// serverResolution is what one call of resolveServerBeforeRun came back with.
type serverResolution struct {
	opts     RunOptions
	canceled bool
}

// ownServerNote is the sentence the server page carries when the answer to the
// question was to start this run's own server. The wait before that answer is
// what the tests below are about, and they read the sentence as its proof.
const ownServerNote = "No server answered the search, so this run starts its own."

// ctxSearch is the discovery replaced for one test, keeping the context of the
// question every pass searched under and how many of them are in flight.
//
// A pass now searches under the context of the question it is answering: the
// launch cancels that context when the question is answered, and it waits for the
// passes of the launch before it starts a server of its own. A test needs both
// halves — the context each pass was given, and whether it had returned.
type ctxSearch struct {
	calls    atomic.Int32
	inFlight atomic.Int32
	mu       sync.Mutex
	seen     []context.Context
}

// stubSearchContext replaces the discovery for one test with a function that sees
// the number of the question its pass belongs to and the context of that
// question, so a test can hold a pass in flight or count the ones of a launch.
func stubSearchContext(t *testing.T, run func(question int, ctx context.Context) []launcher.ServerCandidate) *ctxSearch {
	t.Helper()
	stub := &ctxSearch{}
	previous := searchServers
	searchServers = func(ctx context.Context, _ string, _ mapset.Set[netip.Addr], _ mapset.Set[uint16], _ server.Progress) []launcher.ServerCandidate {
		stub.calls.Add(1)
		stub.inFlight.Add(1)
		defer stub.inFlight.Add(-1)
		return run(stub.question(ctx), ctx)
	}
	t.Cleanup(func() {
		// A pass that outlived its question reads the variable this stub put
		// there, so the ones still running are waited for before the real
		// discovery goes back: swapping it under a live goroutine would be a data
		// race the detector is right about.
		deadline := time.Now().Add(5 * time.Second)
		for stub.inFlight.Load() != 0 && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		searchServers = previous
	})
	return stub
}

// question is the number of the question a pass belongs to, in the order the
// questions searched: the launch creates one context per question, so the context
// a pass was given names its question.
func (s *ctxSearch) question(ctx context.Context) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	for index, seen := range s.seen {
		if seen == ctx {
			return index + 1
		}
	}
	s.seen = append(s.seen, ctx)
	return len(s.seen)
}

// contexts is the context of every question that searched, in the order the
// questions started.
func (s *ctxSearch) contexts() []context.Context {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]context.Context(nil), s.seen...)
}

// waitGroupDrained reports whether wg's count is back at zero, which is the only
// state it can be left in once every pass of a launch has reported itself done:
// Wait returns then and only then, so a leaked Add or a Done on somebody else's
// count shows up here instead of hanging a launch. A count driven below zero
// panics inside that wait, which is the other half of what the tests assert.
func waitGroupDrained(wg *sync.WaitGroup) bool {
	if wg == nil {
		return false
	}
	drained := make(chan struct{})
	go func() {
		wg.Wait()
		close(drained)
	}()
	select {
	case <-drained:
		return true
	case <-time.After(5 * time.Second):
		return false
	}
}

// recordRequests collects the questions the window would have been shown.
func recordRequests(t *testing.T) func() []promptRequest {
	t.Helper()
	var (
		mu       sync.Mutex
		requests []promptRequest
	)
	listenPrompts(t, func(name string, payload any) {
		request, ok := payload.(promptRequest)
		if name != "dialog-request" || !ok {
			return
		}
		mu.Lock()
		requests = append(requests, request)
		mu.Unlock()
	})
	return func() []promptRequest {
		mu.Lock()
		defer mu.Unlock()
		return append([]promptRequest(nil), requests...)
	}
}

// A failed run goes back to the server question only when the failure is about
// the server this window chose: its own, a row of the table or a host typed by
// hand. A failure of the machine around it, and a server nobody was asked about,
// end the launch as before.
func TestAsksServerAgainOnlyForTheChosenServer(t *testing.T) {
	host := RunOptions{ServerHost: "192.168.1.5"}
	own := RunOptions{ServerStart: launcher.ModeTrue}
	cases := []struct {
		name    string
		outcome StartOutcome
		opts    RunOptions
		want    bool
	}{
		{"a picked server that stopped answering", StartOutcome{ExitCode: launcher.ErrInvalidServerHost}, host, true},
		{"a picked server that cannot be reached", StartOutcome{ExitCode: launcher.ErrServerUnreachable}, host, true},
		{"a picked server that cannot be secured", StartOutcome{ExitCode: launcher.ErrServerConnectSecure}, host, true},
		{"a picked server whose certificate expired", StartOutcome{ExitCode: launcher.ErrServerCertMissingExpired}, host, true},
		{"a picked server with no certificate folder", StartOutcome{ExitCode: launcher.ErrServerCertDirectory}, host, true},
		{"a picked server that failed to start", StartOutcome{ExitCode: launcher.ErrServerStart}, host, false},
		{"this run's own server that failed", StartOutcome{ExitCode: launcher.ErrServerStart}, own, true},
		{"this run's own server with no executable", StartOutcome{ExitCode: launcher.ErrServerExecutable}, own, true},
		{"this run's own server with bad arguments", StartOutcome{ExitCode: launcher.ErrInvalidServerArgs}, own, true},
		{"the hosts file", StartOutcome{ExitCode: launcher.ErrConfigIpMap}, host, false},
		{"no server choice", StartOutcome{ExitCode: launcher.ErrInvalidServerHost}, RunOptions{}, false},
		{"a canceled run", StartOutcome{ExitCode: launcher.ErrServerStartCanceled, Canceled: true}, own, false},
		{"a successful run", StartOutcome{OK: true}, host, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := asksServerAgain(tc.outcome, tc.opts); got != tc.want {
				t.Fatalf("asksServerAgain = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestSearchKeepsLookingWhileTheQuestionWaits: the search does not stop to ask.
// A server that answers after the question opened still becomes a row, the rows
// stay ordered by latency, and the answer names the server, so a list that grew
// between the click and the answer cannot send the run anywhere else.
func TestSearchKeepsLookingWhileTheQuestionWaits(t *testing.T) {
	calls := stubSearch(t, func(call int) []launcher.ServerCandidate {
		switch call {
		case 1:
			return []launcher.ServerCandidate{{Ip: "192.168.1.9", LatencyMs: 30}}
		default:
			return []launcher.ServerCandidate{
				{Ip: "192.168.1.9", LatencyMs: 30},
				{Ip: "192.168.1.5", LatencyMs: 4},
			}
		}
	})
	requests := recordRequests(t)

	service := newRunService("test", nil, UIState{Kind: "ready"})
	cfg := &launcher.Configuration{Server: launcher.Server{Start: launcher.ModeAuto}}
	trackedSteps.reset(planLaunchSteps("age2", cfg))
	t.Cleanup(func() { trackedSteps.reset(nil) })
	type resolved struct {
		opts     RunOptions
		canceled bool
	}
	answers := make(chan resolved, 1)
	go func() {
		opts, canceled, _ := service.resolveServerBeforeRun("age2", cfg, RunOptions{}, nil)
		answers <- resolved{opts: opts, canceled: canceled}
	}()

	// The question appears before anything has answered: the launch does not
	// wait for a search to finish before it can be looked at.
	waitFor(t, "the server question", func() bool { return len(requests()) > 0 })
	first := requests()[0]
	if !first.Searching || len(first.Servers) != 0 {
		t.Fatalf("first question = %+v, want a search still running", first)
	}
	if len(first.Actions) != len(serverActions) || !first.NeedsHost {
		t.Fatalf("first question offers %+v, want the ways out of an empty search", first.Actions)
	}

	// The second round brings one more server, fastest first.
	waitFor(t, "both servers", func() bool {
		last := requests()[len(requests())-1]
		return len(last.Servers) == 2
	})
	last := requests()[len(requests())-1]
	if last.Servers[0].Ip != "192.168.1.5" {
		t.Fatalf("rows = %+v, want the fastest first", last.Servers)
	}
	if last.ID != first.ID {
		t.Fatalf("the rows arrived as a new question (%s) instead of repainting %s", last.ID, first.ID)
	}

	if !service.hub.answer(last.ID, Answer{Key: "192.168.1.5"}).Accepted {
		t.Fatal("the answer did not close the question")
	}
	got := <-answers
	if got.canceled {
		t.Fatal("the launch was canceled by an answer that picked a server")
	}
	if got.opts.ServerHost != "192.168.1.5" || got.opts.ServerStart != launcher.ModeFalse {
		t.Fatalf("options = %+v, want the picked server and none of our own", got.opts)
	}
	// The page keeps the sentence of the choice: the run never narrates it.
	if note := noteOf(trackedSteps.steps, "server"); note != "Using the server at 192.168.1.5." {
		t.Fatalf("server note = %q, want the choice the window made", note)
	}
	// Picking a server keeps that same page: the connection is not a second
	// server step that has to be dropped.
	if got := statesOf(trackedSteps.steps)["server"]; got == stepSkipped {
		t.Fatalf("server = %q after picking one, want the page kept", got)
	}

	// The search outlived the question by nothing: one round may have been in
	// flight, and no more than that.
	callsAtAnswer := calls.Load()
	time.Sleep(30 * time.Millisecond)
	if grown := calls.Load() - callsAtAnswer; grown > 1 {
		t.Fatalf("the search kept running after the answer: %d more rounds", grown)
	}
}

// TestSearchStopsAtTheOnlyServerWhenAsked: a configuration that says a single
// server needs no asking uses it as soon as it answers, without the run waiting
// for a click that the configuration already gave.
func TestSearchStopsAtTheOnlyServerWhenAsked(t *testing.T) {
	stubSearch(t, func(int) []launcher.ServerCandidate {
		return []launcher.ServerCandidate{{Ip: "192.168.1.5", LatencyMs: 4}}
	})
	requests := recordRequests(t)

	service := newRunService("test", nil, UIState{Kind: "ready"})
	cfg := &launcher.Configuration{Server: launcher.Server{
		Start:            launcher.ModeAuto,
		SingleAutoSelect: true,
	}}
	opts, canceled, _ := service.resolveServerBeforeRun("age2", cfg, RunOptions{}, nil)
	if canceled {
		t.Fatal("a question nobody had to answer was canceled")
	}
	if opts.ServerHost != "192.168.1.5" {
		t.Fatalf("options = %+v, want the only server found", opts)
	}
	// It was still shown: a table that flickers past is worse than no table, and
	// the run's own record has to say which server it used.
	if len(requests()) == 0 {
		t.Fatal("the question was never shown")
	}
}

// TestQuestionWaitsForTheDialogBeforeItSearches: the retry opens the question
// before it announces the failure, so the question is the page under the dialog,
// and the search starts only once the dialog has been read. Nothing on the page
// moves while the failure is on screen.
func TestQuestionWaitsForTheDialogBeforeItSearches(t *testing.T) {
	calls := stubSearch(t, func(int) []launcher.ServerCandidate {
		return []launcher.ServerCandidate{{Ip: "192.168.1.5", LatencyMs: 4}}
	})
	requests := recordRequests(t)

	service := newRunService("test", nil, UIState{Kind: "ready"})
	cfg := &launcher.Configuration{Server: launcher.Server{Start: launcher.ModeAuto}}
	type resolved struct {
		opts     RunOptions
		canceled bool
	}
	answers := make(chan resolved, 1)
	opened := make(chan struct{})
	release := make(chan struct{})
	go func() {
		opts, canceled, _ := service.resolveServerBeforeRun("age2", cfg, RunOptions{}, func() bool {
			close(opened)
			<-release
			return true
		})
		answers <- resolved{opts: opts, canceled: canceled}
	}()

	<-opened
	if len(requests()) == 0 {
		t.Fatal("the failure was put in front of a question that was never shown")
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("the search ran %d rounds before the dialog was read", got)
	}
	close(release)
	waitFor(t, "the search", func() bool { return calls.Load() > 0 })
	if !service.hub.answer(requests()[0].ID, Answer{Action: actionOwnServer}).Accepted {
		t.Fatal("the answer did not close the question")
	}
	got := <-answers
	if got.canceled {
		t.Fatal("the launch was canceled by an answer that chose a server")
	}
	if got.opts.ServerStart != launcher.ModeTrue {
		t.Fatalf("options = %+v, want this run's own server", got.opts)
	}
}

// TestDialogHoldsTheRetryUntilItIsClosed: run-alert is a question for the person,
// not a notification, and the retry waits for the window to acknowledge it. A run
// that ends while the dialog is up releases it with the failure.
func TestDialogHoldsTheRetryUntilItIsClosed(t *testing.T) {
	service := newRunService("test", nil, UIState{Kind: "ready"})
	done := make(chan bool, 1)
	go func() {
		done <- service.announceServerFailure(context.Background(), StartOutcome{Message: "serverStart is false."})
	}()
	waitFor(t, "the failure dialog", func() bool {
		service.mu.Lock()
		defer service.mu.Unlock()
		return service.alertAck != nil
	})
	select {
	case <-done:
		t.Fatal("the retry went on before the dialog was acknowledged")
	default:
	}
	service.AcknowledgeAlert()
	if ok := <-done; !ok {
		t.Fatal("the acknowledgement did not release the retry")
	}
	// Closing it again, or after the run is over, finds no dialog to release.
	service.AcknowledgeAlert()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	released := make(chan bool, 1)
	go func() {
		released <- service.announceServerFailure(ctx, StartOutcome{Message: "serverStart is false."})
	}()
	if ok := <-released; ok {
		t.Fatal("a canceled run released a dialog it never showed")
	}
}

// A server with several interfaces is one row even when the pass that measures
// it picks a different address: the row is named by the id the server announces,
// not by the address of the moment.
func TestMergeKeepsOneRowWhenTheAddressChanges(t *testing.T) {
	known := map[string]*knownServer{}
	first := mergeServers(known, []launcher.ServerCandidate{{
		Id:        "server-a",
		Ip:        "192.168.1.9",
		Hosts:     []string{"pc-david"},
		LatencyMs: 4,
		Addresses: []launcher.ServerAddress{
			{Ip: "192.168.1.9", Hosts: []string{"pc-david"}},
			{Ip: "192.168.56.1", Hosts: []string{"other"}},
		},
	}})
	if len(first) != 1 || first[0].Ip != "192.168.1.9" {
		t.Fatalf("first pass = %+v, want one row at its address", first)
	}
	second := mergeServers(known, []launcher.ServerCandidate{{
		Id:        "server-a",
		Ip:        "192.168.56.1",
		Hosts:     []string{"other"},
		LatencyMs: 1,
		Addresses: []launcher.ServerAddress{
			{Ip: "192.168.56.1", Hosts: []string{"other"}},
			{Ip: "192.168.1.9", Hosts: []string{"pc-david"}},
		},
	}})
	if len(second) != 1 {
		t.Fatalf("a changed address became another row: %+v", second)
	}
	if second[0].Ip != "192.168.1.9" || len(second[0].Hosts) != 1 || second[0].Hosts[0] != "pc-david" {
		t.Fatalf("row = %+v, want the address and hostnames already shown", second)
	}
	if len(second[0].Addresses) != 2 || second[0].Addresses[0].Ip != "192.168.1.9" {
		t.Fatalf("addresses = %+v, want the preferred one first", second[0].Addresses)
	}
}

// The row only moves when the address it was showing stops answering: a lost
// measurement of one interface is not an absent server.
func TestMergeMovesTheAddressOnlyWhenTheOldOneStopsAnswering(t *testing.T) {
	known := map[string]*knownServer{}
	mergeServers(known, []launcher.ServerCandidate{{
		Id:    "server-a",
		Ip:    "192.168.1.9",
		Hosts: []string{"pc-david"},
		Addresses: []launcher.ServerAddress{
			{Ip: "192.168.1.9", Hosts: []string{"pc-david"}},
			{Ip: "192.168.56.1", Hosts: []string{"pc-david.mshome.net"}},
		},
	}})
	next := mergeServers(known, []launcher.ServerCandidate{{
		Id:    "server-a",
		Ip:    "192.168.56.1",
		Hosts: []string{"pc-david.mshome.net"},
		Addresses: []launcher.ServerAddress{
			{Ip: "192.168.56.1", Hosts: []string{"pc-david.mshome.net"}},
		},
	}})
	if len(next) != 1 {
		t.Fatalf("the same server became another row: %+v", next)
	}
	if next[0].Ip != "192.168.56.1" || len(next[0].Hosts) != 1 || next[0].Hosts[0] != "pc-david.mshome.net" {
		t.Fatalf("row = %+v, want the address that still answers", next)
	}
}

// The bar of a search that repeats until answered may not walk back: each pass
// continues where the last one stopped, and the end is never claimed because the
// search has no end.
func TestSearchBarNeverWalksBack(t *testing.T) {
	previous := -1
	for pass := 1; pass <= 8; pass++ {
		for round := 1; round <= 3; round++ {
			value := searchPercent(pass, round, 3)
			if value < previous {
				t.Fatalf("pass %d round %d = %d%%, behind %d%%", pass, round, value, previous)
			}
			previous = value
		}
	}
	if previous >= 100 {
		t.Fatalf("an endless search reached %d%%", previous)
	}
}

// A row answers with the server's id, which survives the best address changing
// between passes, and the hub turns it into the address of that moment for the
// run.
func TestServerQuestionAnswersTheAddressOfTheChosenId(t *testing.T) {
	hub := &promptHub{}
	offered := []launcher.ServerCandidate{
		{Id: "server-a", Ip: "192.168.1.9"},
		{Id: "server-b", Ip: "192.168.1.5"},
	}
	answers := make(chan Answer, 1)
	go func() {
		answers <- hub.ask(promptRequest{Kind: promptSelectServer, Servers: offered})
	}()
	waitFor(t, "the server question", func() bool { return hub.pendingID() != "" })
	if result := hub.answer(hub.pendingID(), Answer{Key: "server-b"}); !result.Accepted {
		t.Fatalf("the answer by id was refused: %+v", result)
	}
	if got := <-answers; got.Key != "192.168.1.5" {
		t.Fatalf("answer = %+v, want the chosen server's address", got)
	}
}

// waitFor waits for something the run does on its own goroutine, and fails with
// what the test was waiting for when it never happens.
func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if done() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// TestEveryAnswerSaysItLivesInThisRun: the window offers flags of this run, so
// each one has to say what the configuration keeps and where that value lives —
// a sentence that a person with a broken value needs to know where to fix it.
func TestEveryAnswerSaysItLivesInThisRun(t *testing.T) {
	service := newRunService("test", nil, UIState{Kind: "ready"})
	cfg := &launcher.Configuration{
		Client: launcher.Client{
			Executable: launcher.Executable{Path: launcher.ModeAuto},
			Path:       `C:\Games\AoE2`,
			Isolation:  launcher.ClientIsolation{Path: `D:\Isolation`},
		},
		Server: launcher.Server{Start: launcher.ModeAuto},
	}

	cases := []struct {
		code int
		kind MissingKind
		// speaksOfTheRun is the sentence of a value the person has to supply: the
		// server answers are about a decision of the launch instead, and they say
		// so in their own words.
		speaksOfTheRun bool
	}{
		{launcher.ErrGameLauncherNotFound, MissingClientExecutable, true},
		{launcher.ErrInvalidIsolationPath, MissingIsolationPath, true},
		{launcher.ErrInvalidServerHost, MissingServer, false},
	}
	for _, c := range cases {
		outcome := service.outcomeFor(c.code, cfg, launcher.Loaded{}, nil, RunOptions{})
		if len(outcome.Missing) != 1 {
			t.Fatalf("outcomeFor(%d).Missing = %v, want one", c.code, outcome.Missing)
		}
		missing := outcome.Missing[0]
		if missing.Kind != c.kind {
			t.Errorf("outcomeFor(%d).Missing[0].Kind = %q, want %q", c.code, missing.Kind, c.kind)
		}
		// The two path answers are picks this run makes; every answer leaves the
		// configuration alone, which is the half a person acts on.
		if c.speaksOfTheRun && !strings.Contains(missing.Ephemeral, "this run only") {
			t.Errorf("outcomeFor(%d).Missing[0].Ephemeral = %q, want the run it applies to", c.code, missing.Ephemeral)
		}
		if !strings.Contains(missing.Ephemeral, "not changed") {
			t.Errorf("outcomeFor(%d).Missing[0].Ephemeral = %q, want the configuration left alone", c.code, missing.Ephemeral)
		}
	}
	// A value the configuration keeps is named with the layer it comes from: the
	// server decision is a default here, and saying so is where the person has to
	// go to change it.
	ephemeral := service.outcomeFor(launcher.ErrInvalidServerHost, cfg, launcher.Loaded{}, nil, RunOptions{}).Missing[0].Ephemeral
	if !strings.Contains(ephemeral, "the built-in defaults") {
		t.Errorf("Ephemeral = %q, want where the value lives", ephemeral)
	}
}

// TestTheAnswerNamesTheFileThatDecidedTheValue: a value that comes from a file is
// the one the sentence can name, and the file it names is the one that won — the
// game's over the main one.
func TestTheAnswerNamesTheFileThatDecidedTheValue(t *testing.T) {
	dir := t.TempDir()
	main := filepath.Join(dir, "config.toml")
	game := filepath.Join(dir, "config.age2.toml")
	writeFile(t, main, "[Client]\nPath = '/games/aoe2'\n")
	writeFile(t, game, "[Client]\nPath = '/games/aoe2de'\n")

	service := newRunService("test", nil, UIState{Kind: "ready"})
	service.report.Fail("The client path does not exist.")
	cfg := &launcher.Configuration{Client: launcher.Client{Path: `C:\Games\AoE2Game`}}
	loaded := launcher.Loaded{MainFile: main, GameFile: game, FilesToPrint: []string{main, game}}

	outcome := service.outcomeFor(launcher.ErrInvalidClientPath, cfg, loaded, nil, RunOptions{})
	if len(outcome.Missing) != 1 {
		t.Fatalf("Missing = %v, want one", outcome.Missing)
	}
	ephemeral := outcome.Missing[0].Ephemeral
	if !strings.Contains(ephemeral, game) {
		t.Errorf("Ephemeral = %q, want the game's file", ephemeral)
	}
}

// TestTheAnswerSaysWhenThisWindowAlreadyChose: a run that failed with a value
// picked here has no configuration value left to name, and saying "the
// configuration keeps it" would be the one lie this screen can tell.
func TestTheAnswerSaysWhenThisWindowAlreadyChose(t *testing.T) {
	service := newRunService("test", nil, UIState{Kind: "ready"})
	cfg := &launcher.Configuration{Client: launcher.Client{Executable: launcher.Executable{Path: `C:\a.exe`}}}
	opts := RunOptions{ClientExe: `C:\a.exe`}

	outcome := service.outcomeFor(launcher.ErrGameLauncherNotFound, cfg, launcher.Loaded{}, nil, opts)
	if len(outcome.Missing) != 1 {
		t.Fatalf("Missing = %v, want one", outcome.Missing)
	}
	ephemeral := outcome.Missing[0].Ephemeral
	if !strings.Contains(ephemeral, "the choice made in this window") {
		t.Errorf("Ephemeral = %q, want the choice this window made", ephemeral)
	}
	if strings.Contains(ephemeral, "the configuration keeps") {
		t.Errorf("Ephemeral = %q, want no value the run did not use", ephemeral)
	}
}

// TestServerFailuresOfferTheLeverTheConfigurationLeaves covers both answers and
// the runs that have neither: a pinned host is replaced by a search, a launch
// that finds its own server is offered one, and a run already starting a server
// is offered nothing, because asking again would repeat the same wait.
func TestServerFailuresOfferTheLeverTheConfigurationLeaves(t *testing.T) {
	service := newRunService("test", nil, UIState{Kind: "ready"})
	cases := []struct {
		name string
		cfg  *launcher.Configuration
		code int
		want MissingKind
	}{
		{
			name: "no host, server left to the launch",
			cfg:  &launcher.Configuration{Server: launcher.Server{Start: launcher.ModeAuto}},
			code: launcher.ErrServerUnreachable,
			want: MissingServer,
		},
		{
			name: "a pinned host",
			cfg: &launcher.Configuration{Server: launcher.Server{
				Start: launcher.ModeFalse,
				Host:  "192.168.1.50",
			}},
			code: launcher.ErrInvalidServerHost,
			want: MissingServerHost,
		},
		{
			name: "the run already starts one",
			cfg:  &launcher.Configuration{Server: launcher.Server{Start: launcher.ModeTrue}},
			code: launcher.ErrServerUnreachable,
			want: "",
		},
		{
			name: "a server that will not start is not a server to start",
			cfg:  &launcher.Configuration{Server: launcher.Server{Start: launcher.ModeAuto}},
			code: launcher.ErrServerStart,
			want: "",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			outcome := service.outcomeFor(c.code, c.cfg, launcher.Loaded{}, nil, RunOptions{})
			if c.want == "" {
				if len(outcome.Missing) != 0 {
					t.Fatalf("Missing = %v, want none", outcome.Missing)
				}
				return
			}
			if len(outcome.Missing) != 1 || outcome.Missing[0].Kind != c.want {
				t.Fatalf("Missing = %v, want one of kind %q", outcome.Missing, c.want)
			}
		})
	}
}

// TestTheSearchHostIsNotAHostToConnectTo: "auto" is the one host a recovery
// sends, and it means "search again". A run that read it as a pinned host would
// also turn its own server off — which is the lever the other answer uses — so
// the two answers would cancel each other.
func TestTheSearchHostIsNotAHostToConnectTo(t *testing.T) {
	service := newRunService("test", nil, UIState{Kind: "ready"})

	search, _, err := service.newFlagSet("age2", RunOptions{ServerHost: launcher.ModeAuto})
	if err != nil {
		t.Fatalf("newFlagSet: %v", err)
	}
	if got, err := search.GetString("server"); err != nil || got != launcher.ModeAuto {
		t.Fatalf("server = %q, %v, want %q", got, err, launcher.ModeAuto)
	}
	if search.Changed("serverStart") || search.Changed("serverStop") {
		t.Errorf("a search host set the server start/stop of the run")
	}

	pinned, _, err := service.newFlagSet("age2", RunOptions{ServerHost: "192.168.1.5"})
	if err != nil {
		t.Fatalf("newFlagSet: %v", err)
	}
	for _, flag := range []string{"serverStart", "serverStop"} {
		if got, err := pinned.GetString(flag); err != nil || got != launcher.ModeFalse {
			t.Errorf("%s = %q, %v, want %q for a pinned host", flag, got, err, launcher.ModeFalse)
		}
	}
}

// launchAsking starts a launch that stops on the missing-server question, with
// whatever discovery the test stubbed: it is the part of a launch that happens
// before the run's own goroutine, which is where the search and its wait live. The
// cleanup cancels the launch and waits for it to end, so a failing assertion never
// leaves one behind.
func launchAsking(t *testing.T) (*RunService, <-chan StartOutcome) {
	t.Helper()
	dir := t.TempDir()
	chdir(t, dir)
	writeFile(t, filepath.Join("resources", "config.toml"), "Log = false\n")

	// The launch finds the game before it asks about the server, and a test
	// machine has no game installed: the question only exists if the game is
	// there, so the search is answered here.
	previousLocate := locateGameFn
	locateGameFn = func(string, *launcher.Configuration) (string, bool) { return "Steam", true }
	t.Cleanup(func() { locateGameFn = previousLocate })

	service := newRunService("test", nil, UIState{Kind: "ready"})
	outcomes := make(chan StartOutcome, 1)
	go func() { outcomes <- service.Start("age2", RunOptions{}) }()
	t.Cleanup(func() {
		service.cancelRunning()
		select {
		case <-service.doneChan():
		case <-time.After(5 * time.Second):
			t.Error("the launch did not end after being canceled")
		}
	})
	waitFor(t, "the missing-server question", func() bool { return service.hub.pendingID() != "" })
	return service, outcomes
}

// TestOwnServerWaitsForTheSearchPassToReturn is the wait before this run's own
// server. Answering the question with "start my own server" cancels the context
// the search of that question runs under, and the sentence the server page keeps
// is written only once the pass that was still searching has returned: without the
// wait the launch would start a server while the search behind the answer was
// still in its fallback window.
func TestOwnServerWaitsForTheSearchPassToReturn(t *testing.T) {
	// What a pass still has to do after its question is answered: the round in
	// flight ends on its own, and it takes a moment to do it.
	const fallback = 150 * time.Millisecond
	passes := stubSearchContext(t, func(_ int, ctx context.Context) []launcher.ServerCandidate {
		<-ctx.Done()
		time.Sleep(fallback)
		return nil
	})
	requests := recordRequests(t)

	service := newRunService("test", nil, UIState{Kind: "ready"})
	cfg := &launcher.Configuration{Server: launcher.Server{Start: launcher.ModeAuto}}
	// The sentence of the answer is a note of the launch's steps, and an empty
	// tracker ignores it: without the plan the assertion below could never hold.
	trackedSteps.reset(planLaunchSteps("age2", cfg))
	t.Cleanup(func() { trackedSteps.reset(nil) })

	answers := make(chan serverResolution, 1)
	go func() {
		opts, canceled, _ := service.resolveServerBeforeRun("age2", cfg, RunOptions{}, nil)
		answers <- serverResolution{opts: opts, canceled: canceled}
	}()
	waitFor(t, "the server question", func() bool { return len(requests()) > 0 })
	waitFor(t, "the search", func() bool { return passes.calls.Load() > 0 })

	answeredAt := time.Now()
	reqs := requests()
	lastRequest := reqs[len(reqs)-1]
	if result := service.hub.answer(lastRequest.ID, Answer{Action: actionOwnServer}); !result.Accepted {
		t.Fatalf("the answer asking for this run's own server was refused: %+v", result)
	}
	// The answer to the question cancels the context of that question, which is
	// what lets the pass in flight end on its own instead of outliving the launch.
	contexts := passes.contexts()
	if len(contexts) != 1 {
		t.Fatalf("the question searched under %d contexts, want one", len(contexts))
	}
	if contexts[0] == nil {
		t.Fatal("the search was given no context to run under")
	}
	waitFor(t, "the canceled search", func() bool { return contexts[0].Err() != nil })

	got := <-answers
	if got.canceled {
		t.Fatal("the launch was canceled by an answer that asked for its own server")
	}
	if got.opts.ServerStart != launcher.ModeTrue {
		t.Fatalf("options = %+v, want this run's own server", got.opts)
	}
	if elapsed := time.Since(answeredAt); elapsed < fallback {
		t.Fatalf("the answer came back after %s, before the pass of the search had returned (%s)", elapsed, fallback)
	}
	// Nothing was still searching when this run's own server was decided.
	if still := passes.inFlight.Load(); still != 0 {
		t.Fatalf("%d pass(es) of the search were still in flight when this run's own server was decided", still)
	}
	if note := noteOf(trackedSteps.steps, "server"); note != ownServerNote {
		t.Fatalf("server note = %q, want %q", note, ownServerNote)
	}
}

// TestOwnServerWaitIsBoundedWhenTheSearchIgnoresTheAnswer is the other half of the
// same wait: a pass that ignores the cancelation of its question cannot hold the
// launch forever. The wait expires, the launch goes on with a server of its own,
// and nothing panics.
func TestOwnServerWaitIsBoundedWhenTheSearchIgnoresTheAnswer(t *testing.T) {
	gate := make(chan struct{})
	var once sync.Once
	openGate := func() { once.Do(func() { close(gate) }) }
	// Opening the gate before the stub takes the variable away is what keeps the
	// pass from outliving the test that made it.
	defer openGate()

	passes := stubSearchContext(t, func(_ int, _ context.Context) []launcher.ServerCandidate {
		// A pass that ignores the cancelation of its question: the wait before
		// this run's own server still has to end.
		<-gate
		return nil
	})
	requests := recordRequests(t)

	service := newRunService("test", nil, UIState{Kind: "ready"})
	cfg := &launcher.Configuration{Server: launcher.Server{Start: launcher.ModeAuto}}
	trackedSteps.reset(planLaunchSteps("age2", cfg))
	t.Cleanup(func() { trackedSteps.reset(nil) })

	answers := make(chan serverResolution, 1)
	go func() {
		opts, canceled, _ := service.resolveServerBeforeRun("age2", cfg, RunOptions{}, nil)
		answers <- serverResolution{opts: opts, canceled: canceled}
	}()
	waitFor(t, "the server question", func() bool { return len(requests()) > 0 })
	waitFor(t, "the search", func() bool { return passes.calls.Load() > 0 })

	answeredAt := time.Now()
	reqs := requests()
	lastRequest := reqs[len(reqs)-1]
	if result := service.hub.answer(lastRequest.ID, Answer{Action: actionOwnServer}); !result.Accepted {
		t.Fatalf("the answer asking for this run's own server was refused: %+v", result)
	}
	var got serverResolution
	select {
	case got = <-answers:
	case <-time.After(10 * time.Second):
		t.Fatal("the wait before this run's own server never ended: it has no bound")
	}
	// Two seconds is the bound: the decision cannot come before the wait could
	// expire, and it cannot hang on a pass that never returns either.
	if elapsed := time.Since(answeredAt); elapsed < 1500*time.Millisecond {
		t.Fatalf("this run's own server was decided after %s, before the wait for the search could expire", elapsed)
	} else if elapsed > 5*time.Second {
		t.Fatalf("the wait before this run's own server took %s, want it bounded", elapsed)
	}
	if got.canceled {
		t.Fatal("the launch was canceled by an answer that asked for its own server")
	}
	if got.opts.ServerStart != launcher.ModeTrue {
		t.Fatalf("options = %+v, want this run's own server", got.opts)
	}
	if note := noteOf(trackedSteps.steps, "server"); note != ownServerNote {
		t.Fatalf("server note = %q, want %q", note, ownServerNote)
	}
	// The expired wait touched nothing: the pass is where it was.
	if passes.inFlight.Load() == 0 {
		t.Fatal("the test needs the pass of the search still in flight when the wait expired")
	}
	openGate()
}

// TestRetryWaitsForEveryPassOfTheLaunch is the retry of a failed server choice:
// the question asked again belongs to the same launch, so the wait that covers
// this run's own server covers the passes of the previous question too — the one
// still in the fallback window of its search when the second answer arrives. Each
// answer cancels the context of its own question, and the sentence of the own
// server is written only once every pass of the launch has returned.
//
// The retry itself lives in perform, after a session this machine does not have:
// the test drives the two questions it asks, with the configuration it asks them
// about (serverStart=auto, singleAutoSelect off), which is the part of the retry
// the wait belongs to.
func TestRetryWaitsForEveryPassOfTheLaunch(t *testing.T) {
	gate := make(chan struct{})
	var once sync.Once
	openGate := func() { once.Do(func() { close(gate) }) }
	defer openGate()

	var rowServed atomic.Bool
	passes := stubSearchContext(t, func(question int, ctx context.Context) []launcher.ServerCandidate {
		if question == 1 && rowServed.CompareAndSwap(false, true) {
			// The row the first question is answered with.
			return []launcher.ServerCandidate{{Ip: "192.168.1.5", LatencyMs: 4}}
		}
		// Every other pass outlives the answer to its question: the first one
		// waits for the gate, which is the fallback window a retry has to wait
		// for, and the second one ends with the answer to it.
		<-ctx.Done()
		if question == 1 {
			<-gate
		}
		return nil
	})
	requests := recordRequests(t)

	service := newRunService("test", nil, UIState{Kind: "ready"})
	cfg := &launcher.Configuration{Server: launcher.Server{Start: launcher.ModeAuto}}
	trackedSteps.reset(planLaunchSteps("age2", cfg))
	t.Cleanup(func() { trackedSteps.reset(nil) })

	// The first question: a server of the table that this run then fails to use.
	first := make(chan serverResolution, 1)
	go func() {
		opts, canceled, _ := service.resolveServerBeforeRun("age2", cfg, RunOptions{}, nil)
		first <- serverResolution{opts: opts, canceled: canceled}
	}()
	waitFor(t, "the first question", func() bool { return len(requests()) > 0 })
	firstID := requests()[0].ID
	waitFor(t, "a server on the table", func() bool {
		tableReqs := requests()
		return len(tableReqs[len(tableReqs)-1].Servers) > 0
	})
	answerReqs := requests()
	lastTable := answerReqs[len(answerReqs)-1]
	if result := service.hub.answer(lastTable.ID, Answer{Key: "192.168.1.5"}); !result.Accepted {
		t.Fatalf("the answer naming a row was refused: %+v", result)
	}
	gotFirst := <-first
	if gotFirst.canceled {
		t.Fatal("the first question was canceled by an answer that picked a server")
	}
	if gotFirst.opts.ServerHost != "192.168.1.5" {
		t.Fatalf("first answer = %+v, want the server of the row", gotFirst.opts)
	}

	// The retry: the question again, about the server as the configuration left it.
	askCfg := *cfg
	askCfg.Server.SingleAutoSelect = false
	second := make(chan serverResolution, 1)
	go func() {
		opts, canceled, _ := service.resolveServerBeforeRun("age2", &askCfg, gotFirst.opts, nil)
		second <- serverResolution{opts: opts, canceled: canceled}
	}()
	waitFor(t, "the second question", func() bool {
		for _, request := range requests() {
			if request.ID != firstID {
				return true
			}
		}
		return false
	})
	questionReqs := requests()
	secondID := questionReqs[len(questionReqs)-1].ID
	waitFor(t, "the second search", func() bool { return len(passes.contexts()) >= 2 })
	if result := service.hub.answer(secondID, Answer{Action: actionOwnServer}); !result.Accepted {
		t.Fatalf("the answer asking for this run's own server was refused: %+v", result)
	}

	// The pass of the previous question is still in its fallback window, so this
	// run's own server may not be decided yet: the wait covers the passes of the
	// launch, not the ones of the question being answered.
	select {
	case <-second:
		t.Fatal("this run's own server was decided while a pass of the previous question was still searching")
	case <-time.After(200 * time.Millisecond):
	}
	contexts := passes.contexts()
	if len(contexts) < 2 {
		t.Fatalf("the launch searched under %d contexts, want one per question", len(contexts))
	}
	for index, ctx := range contexts {
		if err := ctx.Err(); err == nil {
			t.Errorf("the context of question %d was not canceled by the answer to it", index+1)
		}
	}
	if contexts[0] == contexts[1] {
		t.Error("both questions searched under the same context, want one of its own each")
	}

	openGate()
	select {
	case got := <-second:
		if got.canceled {
			t.Fatal("the retry was canceled by an answer that asked for its own server")
		}
		if got.opts.ServerStart != launcher.ModeTrue {
			t.Fatalf("retry options = %+v, want this run's own server", got.opts)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the wait before this run's own server never ended after the previous pass returned")
	}
	if still := passes.inFlight.Load(); still != 0 {
		t.Fatalf("%d pass(es) of the search were still in flight when the retry decided this run's own server", still)
	}
	if note := noteOf(trackedSteps.steps, "server"); note != ownServerNote {
		t.Fatalf("server note = %q, want %q", note, ownServerNote)
	}
}

// TestAStaleSearchNeverTouchesTheNextLaunchsWaitGroup is the wait group a launch
// keeps for the passes of its search: it is the launch's, it is created with the
// service and made again by every Start, and each pass reports back to the group
// it captured when it was started.
//
// A pass that ignores the cancelation that ended its launch is what proves it: the
// new launch starts, searches on its own group, and only the return of the old pass
// could move a count it must never touch. A Done on the new group would drive it
// below zero — a panic in the sync package — and a leaked Add would leave the group
// a launch waits on hanging.
func TestAStaleSearchNeverTouchesTheNextLaunchsWaitGroup(t *testing.T) {
	gate := make(chan struct{})
	var once sync.Once
	openGate := func() { once.Do(func() { close(gate) }) }
	defer openGate()

	var staleReturned atomic.Bool
	passes := stubSearchContext(t, func(question int, _ context.Context) []launcher.ServerCandidate {
		if question == 1 {
			// The pass of the first launch ignores the cancelation that ended that
			// launch: it outlives it.
			<-gate
			staleReturned.Store(true)
			return nil
		}
		// The passes of the next launch are ordinary ones.
		time.Sleep(2 * time.Millisecond)
		return nil
	})

	service, outcomes := launchAsking(t)
	waitFor(t, "the pass of the launch", func() bool { return passes.calls.Load() > 0 })
	first := service.searchWg
	if first == nil {
		t.Fatal("the launch kept no wait group for the passes of its search")
	}
	// A launch in progress is refused, which is the state the search of the next
	// one has to be safe under.
	if again := service.Start("age2", RunOptions{}); again.OK || again.ExitCode != common.ErrPidLock {
		t.Fatalf("a second launch while one is in progress = %+v, want the pid-lock refusal", again)
	}

	// The launch ends with its question abandoned, while its pass stays in flight.
	service.cancelRunning()
	select {
	case got := <-outcomes:
		if !got.Canceled {
			t.Fatalf("outcome = %+v, want a cancelation", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the launch did not end after being canceled")
	}
	select {
	case <-service.doneChan():
	case <-time.After(5 * time.Second):
		t.Fatal("the canceled launch did not release the window-close waiter")
	}
	if staleReturned.Load() {
		t.Fatal("the pass of the canceled launch ended with it, and the test needs one that outlives its launch")
	}

	// Only now, with that launch over, does a new one start and search.
	next := make(chan StartOutcome, 1)
	go func() { next <- service.Start("age2", RunOptions{}) }()
	waitFor(t, "the new launch's question", func() bool { return service.hub.pendingID() != "" })
	waitFor(t, "a pass of the new launch", func() bool { return passes.calls.Load() > 1 })
	second := service.searchWg
	if second == nil {
		t.Fatal("the new launch kept no wait group for the passes of its search")
	}
	if second == first {
		t.Fatal("the new launch reused the wait group of the previous one, so a pass of that one would land its Done on it")
	}

	// The old pass returns while the new launch is searching: its Done belongs to
	// the group it captured.
	openGate()
	waitFor(t, "the previous launch's pass", func() bool { return staleReturned.Load() })

	service.cancelRunning()
	select {
	case got := <-next:
		if !got.Canceled {
			t.Fatalf("the new launch's outcome = %+v, want a cancelation", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the new launch did not end after being canceled")
	}
	select {
	case <-service.doneChan():
	case <-time.After(5 * time.Second):
		t.Fatal("the new launch did not release the window-close waiter")
	}
	waitFor(t, "the passes of the search", func() bool { return passes.inFlight.Load() == 0 })
	if !waitGroupDrained(first) {
		t.Fatal("the wait group of the canceled launch never ended: a pass added to it and never reported back")
	}
	if !waitGroupDrained(second) {
		t.Fatal("the wait group of the new launch did not end balanced: a pass of the previous launch moved its count")
	}
}

// TestSearchLabelAndPercentAreUnchanged is the visible state the window paints for
// the search: giving its passes a context changes no sentence and no fraction. The
// page and the taskbar read both, and the steps match the label as the phrase of
// the phase, so a new string here would move a page instead of the run.
func TestSearchLabelAndPercentAreUnchanged(t *testing.T) {
	if searchingLabel != "Looking for servers..." {
		t.Fatalf("searchingLabel = %q, want the sentence the window and the steps know", searchingLabel)
	}
	cases := []struct {
		pass, round, rounds int
		want                int
	}{
		{1, 1, 3, 25},
		{1, 3, 3, 50},
		{2, 3, 3, 67},
	}
	for _, c := range cases {
		if got := searchPercent(c.pass, c.round, c.rounds); got != c.want {
			t.Errorf("searchPercent(%d, %d, %d) = %d, want %d", c.pass, c.round, c.rounds, got, c.want)
		}
	}
}
