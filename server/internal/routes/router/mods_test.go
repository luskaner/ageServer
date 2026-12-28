package router

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	ageAPIServer "github.com/luskaner/ageAPIServer"
	"github.com/luskaner/ageServer/common/game"
	i "github.com/luskaner/ageServer/server/internal"
)

// fakeMods echoes the path it received, so a test can tell whether the request
// reached the mods API or something else.
type fakeMods struct{}

func (fakeMods) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(r.URL.Path))
	})
}

func (fakeMods) Shutdown(context.Context) error { return nil }

// withMods installs the fake library for the duration of one test.
func withMods(t *testing.T) {
	t.Helper()
	oldAPI := i.ModsAPI
	oldEnabled := i.ModsEnabled
	i.ModsAPI = fakeMods{}
	i.ModsEnabled = true
	t.Cleanup(func() {
		i.ModsAPI = oldAPI
		i.ModsEnabled = oldEnabled
	})
}

// apiHandler builds the api.ageofempires.com handler. The proxy is nil without
// internet, so an unmatched path answers 404 from the mux instead of dialling
// upstream.
func apiHandler() http.Handler {
	a := NewApiAgeOfEmpires()
	return a.InitializeRoutes(game.AoE1, http.NotFoundHandler())
}

// TestApiAgeOfEmpiresHandsTheModsTreeToTheLibrary covers both casings the
// clients disagree on, the legacy v1 tree and the polls.
func TestApiAgeOfEmpiresHandsTheModsTreeToTheLibrary(t *testing.T) {
	withMods(t)
	handler := apiHandler()

	cases := []struct{ method, path string }{
		{http.MethodGet, "/api/v4/Mods/Games"},
		{http.MethodPost, "/api/v4/mods/Find/"},
		{http.MethodGet, "/api/v4/Mods/Detail/583126/"},
		{http.MethodPost, "/api/v1/Mods/Detail/"},
		{http.MethodGet, "/Poll/list"},
		{http.MethodGet, "/poll/list"},
		{http.MethodGet, "/Poll/11111111-1111-1111-1111-111111111111"},
		{http.MethodGet, "/poll/11111111-1111-1111-1111-111111111111"},
		{http.MethodPost, "/textmoderation"},
	}
	for _, tc := range cases {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(tc.method, tc.path, nil))
		if got := recorder.Body.String(); got != tc.path {
			t.Fatalf("%s %s reached %q, want the mods API", tc.method, tc.path, got)
		}
	}
}

// recordingMods captures the request the API host hands to the library, so the
// moderation method and the JSON body keys can be checked without the database.
type recordingMods struct {
	method string
	path   string
	body   string
}

func (m *recordingMods) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		m.method = r.Method
		m.path = r.URL.Path
		m.body = string(body)
		_, _ = w.Write(body)
	})
}

func (m *recordingMods) Shutdown(context.Context) error { return nil }

// TestApiHostHandsModerationRequestIntact pins POST /textmoderation on the API
// host: the method and body keys of the game request reach the library intact.
func TestApiHostHandsModerationRequestIntact(t *testing.T) {
	oldAPI := i.ModsAPI
	oldEnabled := i.ModsEnabled
	oldApiEnabled := i.ApiEnabled
	capture := &recordingMods{}
	i.ModsAPI = capture
	i.ModsEnabled = true
	i.ApiEnabled = true
	t.Cleanup(func() {
		i.ModsAPI = oldAPI
		i.ModsEnabled = oldEnabled
		i.ApiEnabled = oldApiEnabled
	})

	body := `{"conversationId":"conv-1","includeResponse":true,"language":"en-US","textContent":"hello","textType":"SanitisationUsername"}`
	request := httptest.NewRequest(http.MethodPost, "/textmoderation", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	apiHandler().ServeHTTP(recorder, request)

	if capture.method != http.MethodPost || capture.path != "/textmoderation" {
		t.Fatalf("moderation reached %s %s, want POST /textmoderation", capture.method, capture.path)
	}
	if capture.body != body {
		t.Fatalf("moderation body = %q, want %q", capture.body, body)
	}
}

// TestApiHostServesRealModerationAndPollResponses exercises the embedded
// library behind the API host: both poll casings answer 200, moderation
// returns its full response envelope, its method is restricted to POST and the
// library authentication still applies.
func TestApiHostServesRealModerationAndPollResponses(t *testing.T) {
	server, err := ageAPIServer.New(ageAPIServer.Config{})
	if err != nil {
		t.Fatalf("new library: %v", err)
	}
	t.Cleanup(func() { _ = server.Shutdown(context.Background()) })

	oldAPI := i.ModsAPI
	oldEnabled := i.ModsEnabled
	oldApiEnabled := i.ApiEnabled
	i.ModsAPI = server
	i.ModsEnabled = true
	i.ApiEnabled = true
	t.Cleanup(func() {
		i.ModsAPI = oldAPI
		i.ModsEnabled = oldEnabled
		i.ApiEnabled = oldApiEnabled
	})

	handler := apiHandler()
	auth := "Steam1.0 " + modsSteamToken(76561198000000456)
	for _, path := range []string{"/Poll/list", "/poll/list"} {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request.Header.Set("Authorization", auth)
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusOK {
			t.Fatalf("GET %s = %d body=%s, want 200", path, recorder.Code, recorder.Body.String())
		}
		var polls []any
		if err := json.Unmarshal(recorder.Body.Bytes(), &polls); err != nil {
			t.Fatalf("GET %s body = %q, want a JSON array: %v", path, recorder.Body.String(), err)
		}
	}

	body := `{"conversationId":"conv-1","includeResponse":true,"language":"en-US","textContent":"hello","textType":"SanitisationUsername"}`
	moderation := func(method string, authenticated bool) *httptest.ResponseRecorder {
		request := httptest.NewRequest(method, "/textmoderation", strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		if authenticated {
			request.Header.Set("Authorization", auth)
		}
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder
	}

	recorder := moderation(http.MethodPost, true)
	if recorder.Code != http.StatusOK {
		t.Fatalf("POST /textmoderation = %d body=%s, want 200", recorder.Code, recorder.Body.String())
	}
	var response map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("moderation body is not JSON: %v", err)
	}
	wantKeys := []string{
		"familyFriendlyResult", "filterResult", "language", "maturePlusResult",
		"matureResult", "mediumResult", "moderatedText", "translationAvailable",
	}
	if len(response) != len(wantKeys) {
		t.Fatalf("moderation response keys = %v, want %v", response, wantKeys)
	}
	for _, key := range wantKeys {
		if _, ok := response[key]; !ok {
			t.Fatalf("moderation response missing %q: %v", key, response)
		}
	}
	if response["moderatedText"] != "hello" || response["language"] != "en" {
		t.Fatalf("moderatedText/language = %v/%v, want hello/en", response["moderatedText"], response["language"])
	}

	if got := moderation(http.MethodGet, true).Code; got != http.StatusNotFound {
		t.Fatalf("GET /textmoderation = %d, want 404", got)
	}
	if got := moderation(http.MethodPost, false).Code; got != http.StatusUnauthorized {
		t.Fatalf("unauthenticated POST /textmoderation = %d, want 401", got)
	}
}

// TestAoe4HostHandsTheModsTreeToTheLibrary covers the AoE IV host, which
// reuses the handler of the generic one.
func TestAoe4HostHandsTheModsTreeToTheLibrary(t *testing.T) {
	withMods(t)
	handler := NewAoe4ApiAgeOfEmpires().InitializeRoutes(game.AoE4, http.NotFoundHandler())

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v4/Mods/Download/583126/file", nil))
	if got := recorder.Body.String(); got != "/api/v4/Mods/Download/583126/file" {
		t.Fatalf("request reached %q, want the mods API", got)
	}
}

// TestApiAgeOfEmpiresHandsMatchContentToTheLibrary checks the savegame tree is
// served by the same instance, before the proxy fallback. The test request
// carries a decodable ticket, so it is an emulated client (a request without
// credentials would be an official one and go upstream as soon as there is
// internet).
func TestApiAgeOfEmpiresHandsMatchContentToTheLibrary(t *testing.T) {
	withMods(t)
	handler := apiHandler()

	for _, tc := range []struct{ method, path string }{
		{http.MethodPost, "/api/MatchContent/"},
		{http.MethodGet, "/api/MatchContent/234876462"},
		{http.MethodGet, "/API/MatchContent/234876462/file/deadbeef"},
	} {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(tc.method, tc.path, nil)
		request.Header.Set("Authorization", "Steam1.0 "+modsSteamToken(76561198000000456))
		handler.ServeHTTP(recorder, request)
		if got := recorder.Body.String(); got != tc.path {
			t.Fatalf("%s %s reached %q, want the library", tc.method, tc.path, got)
		}
	}
}

// TestGameHostHandsMatchContentToTheLibrary covers the titles that reach the
// endpoints through the game host, and that the mods tree is not mounted there.
func TestGameHostHandsMatchContentToTheLibrary(t *testing.T) {
	withMods(t)
	g := &Game{}
	handler := g.InitializeRoutes(game.AoE2, nil)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/MatchContent/42", nil))
	if got := recorder.Body.String(); got != "/api/MatchContent/42" {
		t.Fatalf("MatchContent reached %q, want the library", got)
	}

	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v4/Mods/Games", nil))
	if recorder.Code == http.StatusOK && recorder.Body.String() == "/api/v4/Mods/Games" {
		t.Fatal("the mods tree must not be mounted on the game host")
	}
}

// TestModsEnabledServesLocallyForEveryClient pins that [Mods] Enabled=true
// uses the embedded library even with internet and an official-looking request.
func TestModsEnabledServesLocallyForEveryClient(t *testing.T) {
	withMods(t)
	oldInternet := i.CanUseInternet
	i.CanUseInternet = true
	t.Cleanup(func() { i.CanUseInternet = oldInternet })

	upstream := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("upstream"))
	})
	handler := withAgeAPIServer(http.NotFoundHandler(), game.AoE2, upstream, true)
	for _, path := range []string{"/api/v4/Mods/Games", "/Poll/list", "/Poll/11111111-1111-1111-1111-111111111111", "/textmoderation"} {
		for _, header := range []string{"", "Steam1.0 " + modsSteamToken(76561198000000456)} {
			request := httptest.NewRequest(http.MethodGet, path, nil)
			if path == "/textmoderation" {
				request = httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"textType":"SanitisationUsername","textContent":"hello"}`))
				request.Header.Set("Content-Type", "application/json")
			}
			if header != "" {
				request.Header.Set("Authorization", header)
			}
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, request)
			if got := recorder.Body.String(); got != path {
				t.Fatalf("%s with Authorization %q reached %q, want the local mods API", path, header, got)
			}
		}
	}
}

// TestModsDisabledProxiesModsToUpstream pins [Mods] Enabled=false: every mods
// request, from official or emulated clients alike, goes to the upstream proxy.
func TestModsDisabledProxiesModsToUpstream(t *testing.T) {
	withMods(t)
	i.ModsEnabled = false

	upstream := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("upstream"))
	})
	handler := withAgeAPIServer(http.NotFoundHandler(), game.AoE2, upstream, true)
	for _, path := range []string{"/api/v4/Mods/Games", "/api/v4/mods/Find/", "/api/v1/Mods/Detail/", "/Poll/list", "/Poll/11111111-1111-1111-1111-111111111111", "/textmoderation"} {
		for _, ticket := range []string{"", modsSteamToken(76561198000000456)} {
			request := httptest.NewRequest(http.MethodGet, path, nil)
			if ticket != "" {
				request.Header.Set("Authorization", "Steam1.0 "+ticket)
			}
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, request)
			if got := recorder.Body.String(); got != "upstream" {
				t.Fatalf("%s with ticket %q reached %q, want upstream", path, ticket, got)
			}
		}
	}
}

// TestModsDisabledWithoutUpstreamAnswers404 covers the offline fallback and
// the case where the API host was built without a host handler.
func TestModsDisabledWithoutUpstreamAnswers404(t *testing.T) {
	withMods(t)
	i.ModsEnabled = false
	handler := withAgeAPIServer(nil, game.AoE2, nil, true)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v4/Mods/Games", nil))
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("code = %d, want 404 without an upstream", recorder.Code)
	}
}

// TestApiHostModsDisabledWithoutInternetAnswers404 is the real API host
// regression for the nil fallback that used to panic with [Mods] off.
func TestApiHostModsDisabledWithoutInternetAnswers404(t *testing.T) {
	withMods(t)
	i.ModsEnabled = false
	withCanUseInternet(t, false)
	handler := NewAoe4ApiAgeOfEmpires().InitializeRoutes(game.AoE4, nil)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v4/Mods/Games", nil))
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("code = %d, want 404 without internet", recorder.Code)
	}
}

// TestMatchContentStaysLocalWhenModsAreDisabled pins the decoupling: the
// library is built for [CustomFiles] alone, so MatchContent keeps working
// while the disabled mods tree falls back to the host proxy path (404 offline).
func TestMatchContentStaysLocalWhenModsAreDisabled(t *testing.T) {
	withMods(t)
	i.ModsEnabled = false
	handler := apiHandler()

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/MatchContent/", nil))
	if got := recorder.Body.String(); got != "/api/MatchContent/" {
		t.Fatalf("MatchContent reached %q, want the library", got)
	}

	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v4/Mods/Games", nil))
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("mods path code = %d, want the mux 404 with the feature off", recorder.Code)
	}
}

// TestApiAgeOfEmpiresWithoutModsForwardsNothing pins the rollback: with the
// feature off the paths are not registered here, so the proxy keeps them.
func TestApiAgeOfEmpiresWithoutModsForwardsNothing(t *testing.T) {
	old := i.ModsAPI
	i.ModsAPI = nil
	t.Cleanup(func() { i.ModsAPI = old })

	handler := apiHandler()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v4/mods/Games", nil))
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("code = %d, want 404 from the mux", recorder.Code)
	}
}

// TestClientDispatchKeepsTheProxyForSelectedClients covers both branches of
// the MatchContent client condition: the selected client goes upstream, the
// rest stays local.
func TestClientDispatchKeepsTheProxyForSelectedClients(t *testing.T) {
	old := proxyMatchContentRequest
	t.Cleanup(func() { proxyMatchContentRequest = old })

	upstream := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("upstream"))
	})
	local := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("local"))
	})

	proxyMatchContentRequest = func(string, *http.Request) bool { return true }
	recorder := httptest.NewRecorder()
	clientDispatch(game.AoE2, local, upstream).ServeHTTP(recorder,
		httptest.NewRequest(http.MethodGet, "/api/v4/Mods/Games", nil))
	if got := recorder.Body.String(); got != "upstream" {
		t.Fatalf("selected client reached %q, want the upstream proxy", got)
	}

	proxyMatchContentRequest = func(string, *http.Request) bool { return false }
	recorder = httptest.NewRecorder()
	clientDispatch(game.AoE2, local, upstream).ServeHTTP(recorder,
		httptest.NewRequest(http.MethodGet, "/api/v4/Mods/Games", nil))
	if got := recorder.Body.String(); got != "local" {
		t.Fatalf("unselected client reached %q, want the mods API", got)
	}
}

// TestClientDispatchWithoutUpstreamAnswersLocally pins the offline fallback: a
// selected client still gets a real answer when there is nothing to forward to.
func TestClientDispatchWithoutUpstreamAnswersLocally(t *testing.T) {
	old := proxyMatchContentRequest
	t.Cleanup(func() { proxyMatchContentRequest = old })
	proxyMatchContentRequest = func(string, *http.Request) bool { return true }

	local := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("local"))
	})
	recorder := httptest.NewRecorder()
	clientDispatch(game.AoE2, local, nil).ServeHTTP(recorder,
		httptest.NewRequest(http.MethodGet, "/api/v4/Mods/Games", nil))
	if got := recorder.Body.String(); got != "local" {
		t.Fatalf("body = %q, want the local answer without internet", got)
	}
}

// TestMatchContentFollowsTheClientCondition pins the user decision that the
// whole api host follows the official-client rule, not only the mods tree:
// savegame requests of an official client go upstream with internet, and those
// of an emulated client keep the local library even then. The game host passes
// no upstream, so it stays local for everyone.
func TestMatchContentFollowsTheClientCondition(t *testing.T) {
	withMods(t)
	oldInternet := i.CanUseInternet
	t.Cleanup(func() { i.CanUseInternet = oldInternet })
	i.CanUseInternet = true

	upstream := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("upstream"))
	})
	apiHost := withAgeAPIServer(http.NotFoundHandler(), game.AoE2, upstream, true)
	gameHost := withAgeAPIServer(http.NotFoundHandler(), game.AoE2, nil, false)

	// No credentials: indistinguishable from an official client, goes upstream.
	recorder := httptest.NewRecorder()
	apiHost.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/MatchContent/", nil))
	if got := recorder.Body.String(); got != "upstream" {
		t.Fatalf("official client MatchContent reached %q, want the upstream proxy", got)
	}

	// A decodable (gbe_fork) ticket means an emulated client: local answer.
	recorder = httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/MatchContent/", nil)
	request.Header.Set("Authorization", "Steam1.0 "+modsSteamToken(76561198000000456))
	apiHost.ServeHTTP(recorder, request)
	if got := recorder.Body.String(); got != "/api/MatchContent/" {
		t.Fatalf("emulated client MatchContent reached %q, want the library", got)
	}

	// The game host was never proxied: same ticket shape, still local.
	recorder = httptest.NewRecorder()
	gameHost.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/MatchContent/", nil))
	if got := recorder.Body.String(); got != "/api/MatchContent/" {
		t.Fatalf("game host MatchContent reached %q, want the library", got)
	}
}

// TestIsPublishPath covers the casing and the trailing slash of the only
// endpoint whose body needs a raised read deadline.
func TestIsPublishPath(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{"/api/v4/mods/Publish", true},
		{"/api/v4/Mods/publish/", true},
		{"/API/V4/MODS/PUBLISH", true},
		{"/api/v4/mods/Find/", false},
		{"/api/v4/mods/published", false},
	}
	for _, tc := range cases {
		if got := isPublishPath(tc.path); got != tc.want {
			t.Fatalf("isPublishPath(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

// TestApiHostsRewriteTheLibraryOpsRoutes covers the public names of the
// library's ops routes: the request is rewritten onto the path the library
// registers, and it is the library that answers. The fake library echoes the
// path it received, so the body proves which path arrived.
func TestApiHostsRewriteTheLibraryOpsRoutes(t *testing.T) {
	withMods(t)
	handler := apiHandler()

	for _, tc := range []struct{ public, library string }{
		{"/test/api", "/test"},
		{"/test/api/", "/test"},
		{"/TEST/API", "/test"},
		{"/cacert.pem/api", "/cacert.pem"},
	} {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, tc.public, nil))
		if got := recorder.Body.String(); got != tc.library {
			t.Fatalf("%s reached %q, want the library path %q", tc.public, got, tc.library)
		}
	}
}

// TestApiHostsLeaveTheBareOpsPathsToTheHost pins that only the public names are
// rewritten: the bare /test and /cacert.pem are not a second way in, they keep
// whatever the host handler did with them.
func TestApiHostsLeaveTheBareOpsPathsToTheHost(t *testing.T) {
	withMods(t)
	handler := apiHandler()

	for _, path := range []string{"/test", "/cacert.pem"} {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		if recorder.Code != http.StatusNotFound {
			t.Fatalf("%s code = %d, want the mux 404", path, recorder.Code)
		}
	}
}

// TestApiTreeDisabledAnswers404WithoutForwarding pins [Api] Enabled=false: the
// mods tree is answered here, not by the embedded library and not by the
// official service, while MatchContent keeps following its own switch.
func TestApiTreeDisabledAnswers404WithoutForwarding(t *testing.T) {
	withMods(t)
	old := i.ApiEnabled
	i.ApiEnabled = false
	t.Cleanup(func() { i.ApiEnabled = old })

	upstream := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("upstream"))
	})
	handler := withAgeAPIServer(http.NotFoundHandler(), game.AoE1, upstream, true)
	for _, path := range []string{"/api/v4/Mods/Games", "/api/v1/Mods/Detail/", "/Poll/list", "/Poll/11111111-1111-1111-1111-111111111111", "/textmoderation"} {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, path, nil)
		if path == "/textmoderation" {
			request = httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"textType":"SanitisationUsername","textContent":"hello"}`))
			request.Header.Set("Content-Type", "application/json")
		}
		handler.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusNotFound {
			t.Fatalf("%s code = %d, want 404 with the API tree off", path, recorder.Code)
		}
		if recorder.Body.String() == "upstream" {
			t.Fatalf("%s was forwarded upstream with the API tree off", path)
		}
	}

	// The savegame endpoints are governed by [CustomFiles], not by the API
	// switch: they keep answering locally.
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/MatchContent/", nil)
	request.Header.Set("Authorization", "Steam1.0 "+modsSteamToken(76561198000000456))
	handler.ServeHTTP(recorder, request)
	if got := recorder.Body.String(); got != "/api/MatchContent/" {
		t.Fatalf("MatchContent reached %q with the API tree off, want the library", got)
	}
}

// The library's public ops names are diagnostics of the tree, so turning the
// tree off takes them with it instead of leaving them to the host handler.
func TestApiTreeDisabledAnswers404ForTheLibraryOpsRoutes(t *testing.T) {
	withMods(t)
	old := i.ApiEnabled
	i.ApiEnabled = false
	t.Cleanup(func() { i.ApiEnabled = old })

	handler := withLibraryOps(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("host"))
	}))
	for _, path := range []string{"/test/api", "/cacert.pem/api"} {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		if recorder.Code != http.StatusNotFound || recorder.Body.String() == "host" {
			t.Fatalf("%s code = %d body = %q, want a local 404", path, recorder.Code, recorder.Body.String())
		}
	}
}

// Without a library there is no embedded fallback, but the tree is still off:
// the request must not reach the upstream proxy.
func TestApiTreeDisabledWithoutLibraryAnswers404(t *testing.T) {
	oldAPI := i.ModsAPI
	oldEnabled := i.ModsEnabled
	oldApiEnabled := i.ApiEnabled
	i.ModsAPI = nil
	i.ModsEnabled = false
	i.ApiEnabled = false
	t.Cleanup(func() {
		i.ModsAPI = oldAPI
		i.ModsEnabled = oldEnabled
		i.ApiEnabled = oldApiEnabled
	})

	upstream := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("upstream"))
	})
	handler := withAgeAPIServer(http.NotFoundHandler(), game.AoE1, upstream, true)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v4/Mods/Games", nil))
	if recorder.Code != http.StatusNotFound || recorder.Body.String() == "upstream" {
		t.Fatalf("code = %d body = %q, want a local 404", recorder.Code, recorder.Body.String())
	}
}

// TestApiHostsWithoutTheLibraryDoNotRewrite pins the rollback: with no library
// there is nothing to rewrite to, so the public paths are not registered.
func TestApiHostsWithoutTheLibraryDoNotRewrite(t *testing.T) {
	old := i.ModsAPI
	i.ModsAPI = nil
	t.Cleanup(func() { i.ModsAPI = old })

	handler := apiHandler()
	for _, path := range []string{"/test/api", "/cacert.pem/api"} {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		if recorder.Code != http.StatusNotFound {
			t.Fatalf("%s code = %d, want the mux 404 without the library", path, recorder.Code)
		}
	}
}
