package router

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/common/game"
)

type cdnModsFixture struct {
	path         string
	contentType  string
	body         []byte
	cacheControl string
	etag         string
}

func cdnModsFixtures() []cdnModsFixture {
	return []cdnModsFixture{
		{
			path:         "/aoe-mods/58219/thumbnail.png?v=20261201",
			contentType:  "image/png",
			body:         []byte("\x89PNG\r\n\x1a\nfake-thumbnail"),
			cacheControl: "public, max-age=86400",
			etag:         `"mod-image-v1"`,
		},
		{
			path:         "/aoe-mods/58219/My%20Mod.sga?download=1&cache=2",
			contentType:  "application/octet-stream",
			body:         []byte("SGA-fake-archive"),
			cacheControl: "public, max-age=3600",
			etag:         `"mod-sga-v1"`,
		},
		{
			path:         "/aoe-mods/58219/package.zip?version=2",
			contentType:  "application/zip",
			body:         []byte("PK\x03\x04fake-zip"),
			cacheControl: "public, max-age=1800",
			etag:         `"mod-zip-v1"`,
		},
	}
}

func TestCdnAgeOfEmpiresModsDownloadsViaUpstream(t *testing.T) {
	withCanUseInternet(t, false)
	fixtures := cdnModsFixtures()
	byURI := make(map[string]cdnModsFixture, len(fixtures))
	for _, fixture := range fixtures {
		byURI[fixture.path] = fixture
	}
	upstreamCalls := 0
	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalls++
		fixture, ok := byURI[r.URL.RequestURI()]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", fixture.contentType)
		w.Header().Set("Cache-Control", fixture.cacheControl)
		w.Header().Set("ETag", fixture.etag)
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Length", strconv.Itoa(len(fixture.body)))
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(fixture.body)
	})

	for _, gameID := range []string{game.AoE1, game.AoE2, game.AoE3, game.AoE4, game.AoM} {
		t.Run(gameID, func(t *testing.T) {
			upstreamCalls = 0
			c := &CdnAgeOfEmpires{upstream: upstream}
			handler := c.InitializeRoutes(gameID, nil)

			for _, fixture := range fixtures {
				req := httptest.NewRequest(http.MethodGet, "http://"+common.CdnAgeOfEmpires+fixture.path, nil)
				rr := httptest.NewRecorder()
				handler.ServeHTTP(rr, req)
				if rr.Code != http.StatusOK {
					t.Fatalf("GET %s = %d, want 200", fixture.path, rr.Code)
				}
				if !bytes.Equal(rr.Body.Bytes(), fixture.body) {
					t.Fatalf("GET %s body = %q, want %q", fixture.path, rr.Body.Bytes(), fixture.body)
				}
				if got := rr.Header().Get("Content-Type"); got != fixture.contentType {
					t.Fatalf("GET %s Content-Type = %q, want %q", fixture.path, got, fixture.contentType)
				}
				if got := rr.Header().Get("Cache-Control"); got != fixture.cacheControl {
					t.Fatalf("GET %s Cache-Control = %q, want %q", fixture.path, got, fixture.cacheControl)
				}
				if got := rr.Header().Get("ETag"); got != fixture.etag {
					t.Fatalf("GET %s ETag = %q, want %q", fixture.path, got, fixture.etag)
				}
			}

			head := fixtures[0]
			req := httptest.NewRequest(http.MethodHead, "http://"+common.CdnAgeOfEmpires+head.path, nil)
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, req)
			if rr.Code != http.StatusOK || rr.Body.Len() != 0 {
				t.Fatalf("HEAD %s = %d body=%q", head.path, rr.Code, rr.Body.String())
			}
			if got := rr.Header().Get("Content-Type"); got != head.contentType {
				t.Fatalf("HEAD %s Content-Type = %q, want %q", head.path, got, head.contentType)
			}
			wantCalls := len(fixtures) + 1
			if upstreamCalls != wantCalls {
				t.Fatalf("upstream calls = %d, want %d", upstreamCalls, wantCalls)
			}

			// A non-GET method on a download path is not forwarded upstream.
			req = httptest.NewRequest(http.MethodPost, "http://"+common.CdnAgeOfEmpires+fixtures[0].path, nil)
			rr = httptest.NewRecorder()
			handler.ServeHTTP(rr, req)
			if rr.Code != http.StatusMethodNotAllowed {
				t.Fatalf("POST /aoe-mods = %d, want 405", rr.Code)
			}
			if upstreamCalls != wantCalls {
				t.Fatalf("POST /aoe-mods reached upstream: calls = %d", upstreamCalls)
			}

			// Verified CDN distinctions stay local and never reach the upstream.
			statusPath := "/aoe/rl-server-status.json"
			if gameID == game.AoM {
				statusPath = "/aoe/athens-server-status.json"
			}
			for _, tc := range []struct {
				method string
				path   string
				want   int
			}{
				{http.MethodGet, statusPath, http.StatusNotFound},
				{http.MethodGet, "/Poll/list", http.StatusNotFound},
				{http.MethodGet, "/poll/list", http.StatusNotFound},
				{http.MethodPost, "/api/v4/Mods/Publish", http.StatusMethodNotAllowed},
				{http.MethodPost, "/api/v4/mods/Find/", http.StatusMethodNotAllowed},
				{http.MethodPost, "/api/v1/Mods/Detail/", http.StatusMethodNotAllowed},
			} {
				req := httptest.NewRequest(tc.method, "http://"+common.CdnAgeOfEmpires+tc.path, nil)
				rr := httptest.NewRecorder()
				handler.ServeHTTP(rr, req)
				if rr.Code != tc.want {
					t.Fatalf("%s %s = %d, want %d", tc.method, tc.path, rr.Code, tc.want)
				}
				if upstreamCalls != wantCalls {
					t.Fatalf("%s %s reached upstream: calls = %d", tc.method, tc.path, upstreamCalls)
				}
			}
		})
	}
}

func TestCdnAgeOfEmpiresModsDownloadsOffline(t *testing.T) {
	withCanUseInternet(t, false)
	c := &CdnAgeOfEmpires{}
	handler := c.InitializeRoutes(game.AoE2, nil)
	for _, fixture := range cdnModsFixtures() {
		req := httptest.NewRequest(http.MethodGet, "http://"+common.CdnAgeOfEmpires+fixture.path, nil)
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusNotFound {
			t.Fatalf("offline GET %s = %d, want 404", fixture.path, rr.Code)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "http://"+common.CdnAgeOfEmpires+"/aoe/rl-server-status.json", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("offline server status = %d, want 404", rr.Code)
	}
}

func TestHostMiddlewareCDNModsPaths(t *testing.T) {
	withCanUseInternet(t, false)
	handler := HostMiddleware(game.AoE2, io.Discard)

	req := httptest.NewRequest(http.MethodGet, "/aoe-mods/58219/thumbnail.png?v=20261201", nil)
	req.Host = common.CdnAgeOfEmpires
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("offline host CDN mods = %d, want 404", rr.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/v4/Mods/Publish", strings.NewReader("{}"))
	req.Host = common.CdnAgeOfEmpires
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusMethodNotAllowed {
		t.Fatalf("host CDN POST Mods = %d, want 405", rr.Code)
	}
	if allow := rr.Header().Get("Allow"); !strings.Contains(allow, "GET") {
		t.Fatalf("host CDN POST Mods Allow = %q, want GET", allow)
	}

	req = httptest.NewRequest(http.MethodGet, "/Poll/list", nil)
	req.Host = common.CdnAgeOfEmpires
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("host CDN GET /Poll/list = %d, want 404", rr.Code)
	}
}
