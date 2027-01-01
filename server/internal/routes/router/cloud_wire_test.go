package router

import (
	"encoding/json"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/luskaner/ageServer/common/game"
	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/models"
)

const testCloudFileKey = "game/abc123"

func addTestCloudFile(g models.Game) {
	g.Resources().CloudFiles().Value[models.CloudBuiltinPrefix+"_data.txt"] = models.CloudfilesIndex{
		Id:       7,
		Key:      testCloudFileKey,
		Type:     "text/plain",
		Version:  "2019-02-02",
		Length:   5,
		Checksum: "x",
	}
}

func newTestGameWithDisabledCloud(t *testing.T, gameId string) models.Game {
	t.Helper()
	return newTestGameWithResourceSetup(t, gameId, func(f *fakeResources) {
		f.cloudFiles = models.BuildCloudfilesIndex(filepath.Join(t.TempDir(), "config"), "")
	})
}

func getFileURLPath(names ...string) string {
	encoded, _ := json.Marshal(names)
	return "/game/cloud/getFileURL?names=" + url.QueryEscape(string(encoded))
}

func TestGetFileURLWireLayout(t *testing.T) {
	// httptest.NewRequest serves every request as example.com.
	const host = "example.com"
	row := func(fields int) string {
		cols := []string{`"_data.txt"`, "5", "7", `"https://` + host + `/cloudfiles/` + testCloudFileKey + `"`}
		if fields == 5 {
			cols = append(cols, `"`+testCloudFileKey+`"`)
		}
		return "[" + strings.Join(cols, ",") + "]"
	}
	cases := []struct {
		gameId string
		fields int
	}{
		{game.AoE2, 5},
		{game.AoE3, 4},
		{game.AoE4, 4},
		{game.AoM, 5},
	}
	for _, tc := range cases {
		t.Run(tc.gameId, func(t *testing.T) {
			g := newTestGame(t, tc.gameId)
			addTestCloudFile(g)
			h := gameHandler(tc.gameId)
			sid := createSession(t, g)
			requests := []struct {
				name string
				path string
				want string
			}{
				{"found", getFileURLPath("_data.txt"), `[0,[` + row(tc.fields) + `]]`},
				{"missing", getFileURLPath("missing.txt"), `[2,[null]]`},
				{"mixed", getFileURLPath("missing.txt", "_data.txt", "other.txt"), `[2,[null,` + row(tc.fields) + `,null]]`},
			}
			for _, req := range requests {
				rr := doRequest(h, "GET", req.path, g, sid, "", nil)
				if rr.Code != 200 {
					t.Fatalf("%s: GET getFileURL got %d", req.name, rr.Code)
				}
				if got := strings.TrimSpace(rr.Body.String()); got != req.want {
					t.Errorf("%s: got %s, want %s", req.name, got, req.want)
				}
			}
		})
	}
}

func TestGetFileURLCloudDisabled(t *testing.T) {
	for _, gameId := range []string{game.AoE2, game.AoE3, game.AoE4, game.AoM} {
		t.Run(gameId, func(t *testing.T) {
			g := newTestGameWithDisabledCloud(t, gameId)
			h := gameHandler(gameId)
			sid := createSession(t, g)
			rr := doRequest(h, "GET", getFileURLPath("a.txt", "b.txt"), g, sid, "", nil)
			if got, want := strings.TrimSpace(rr.Body.String()), `[2,[null,null]]`; got != want {
				t.Fatalf("got %s (code %d), want %s", got, rr.Code, want)
			}
		})
	}
}

func getTempCredentials(t *testing.T, g models.Game, fullKey string) i.A {
	t.Helper()
	h := gameHandler(g.Title())
	sid := createSession(t, g)
	rr := doRequest(h, "GET", "/game/cloud/getTempCredentials?key="+url.QueryEscape(fullKey), g, sid, "", nil)
	if rr.Code != 200 {
		t.Fatalf("getTempCredentials got %d", rr.Code)
	}
	var response i.A
	if err := json.Unmarshal(rr.Body.Bytes(), &response); err != nil {
		t.Fatalf("getTempCredentials body %q: %v", rr.Body.String(), err)
	}
	if len(response) != 4 {
		t.Fatalf("getTempCredentials = %s, want 4 fields", rr.Body.String())
	}
	return response
}

func TestGetTempCredentialsSuccess(t *testing.T) {
	g := newTestGame(t, game.AoE3)
	addTestCloudFile(g)
	fullKey := "/cloudfiles/" + testCloudFileKey
	before := time.Now().Add(-time.Second)
	response := getTempCredentials(t, g, fullKey)
	if response[0] != float64(0) {
		t.Fatalf("result = %v, want 0", response[0])
	}
	expiry, ok := response[1].(float64)
	if !ok || time.Unix(int64(expiry), 0).Before(before) {
		t.Fatalf("expiry = %v, want a future Unix time", response[1])
	}
	sas, ok := response[2].(string)
	if !ok || !strings.HasPrefix(sas, "sig=") {
		t.Fatalf("credential = %#v, want a SAS query starting with sig=", response[2])
	}
	query, err := url.ParseQuery(sas)
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for k := range query {
		keys = append(keys, k)
	}
	if len(keys) != 5 {
		t.Fatalf("SAS keys = %v, want sig, se, sv, sp and sr", keys)
	}
	se, err := time.Parse(time.RFC3339, query.Get("se"))
	if err != nil || se.Unix() != int64(expiry) {
		t.Errorf("se = %q, want the expiry %v", query.Get("se"), int64(expiry))
	}
	if query.Get("sv") != "2019-02-02" || query.Get("sp") != "r" || query.Get("sr") != "b" {
		t.Errorf("SAS query = %q", sas)
	}
	cred, ok := g.Resources().CloudFiles().Credentials.Get(query.Get("sig"))
	if !ok || cred.Data() == nil || cred.Data().Key != testCloudFileKey || cred.Data().Scope != models.ScopeDownload {
		t.Errorf("sig %q does not grant %s with the download scope", query.Get("sig"), testCloudFileKey)
	}
	if response[3] != fullKey {
		t.Errorf("key = %v, want %s", response[3], fullKey)
	}
}

func TestGetTempCredentialsErrors(t *testing.T) {
	fullKey := "/cloudfiles/replays/9/0/missing.gz"
	cases := []struct {
		name string
		g    models.Game
	}{
		{"unknown key", newTestGame(t, game.AoE3)},
		{"cloud disabled", newTestGameWithDisabledCloud(t, game.AoE3)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			response := getTempCredentials(t, tc.g, fullKey)
			if response[0] != float64(2) {
				t.Errorf("result = %v, want 2", response[0])
			}
			if response[2] != nil {
				t.Errorf("credential = %#v, want null", response[2])
			}
			if response[3] != fullKey {
				t.Errorf("key = %v, want %s", response[3], fullKey)
			}
		})
	}
}
