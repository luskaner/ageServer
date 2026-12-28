package router

import (
	"fmt"
	"net/http"
	"path"
	"strings"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/server/internal/routes/cdnAgeOfEmpires/aoe/serverStatus"
)

type CdnAgeOfEmpires struct {
	Proxy
	// upstream overrides the configured official CDN proxy, for tests.
	upstream http.Handler
}

func (c *CdnAgeOfEmpires) Name() string {
	return common.CdnAgeOfEmpires
}

func (c *CdnAgeOfEmpires) Initialize(_ string) bool {
	return true
}

func (c *CdnAgeOfEmpires) cdnUpstream() http.Handler {
	if c.upstream != nil {
		return c.upstream
	}
	if c.proxy == nil {
		return nil
	}
	return c.proxy
}

func cdnMethodNotAllowed(w http.ResponseWriter) {
	w.Header().Set("Allow", "GET, HEAD")
	http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
}

// cdnModsHandler serves the /aoe-mods/... download tree. The files live on the
// official CDN, so requests go to the bounded official upstream when it exists
// and answer 404 otherwise. Response headers such as Content-Type, ETag and
// Cache-Control are passed through unchanged from the upstream.
func cdnModsHandler(upstream http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			cdnMethodNotAllowed(w)
			return
		}
		if upstream == nil {
			http.NotFound(w, r)
			return
		}
		upstream.ServeHTTP(w, r)
	})
}

// isCDNModsAPIPath reports whether the path belongs to the mods API trees.
// Poll is excluded: the CDN answers /Poll/list with 404, not 405.
func isCDNModsAPIPath(urlPath string) bool {
	for _, root := range []string{"/api/v4", "/api/v1"} {
		if len(urlPath) < len(root) || !strings.EqualFold(urlPath[:len(root)], root) {
			continue
		}
		cleaned := strings.ToLower(path.Clean(urlPath))
		root = strings.ToLower(root)
		if cleaned == root || strings.HasPrefix(cleaned, root+"/") {
			return true
		}
	}
	return false
}

func (c *CdnAgeOfEmpires) InitializeRoutes(gameId string, next http.Handler) http.Handler {
	c.Proxy = NewProxy(common.CdnAgeOfEmpires, func(gameId string, next http.Handler) http.Handler {
		var prefix string
		if gameId == game.AoM {
			prefix = "athens"
		} else {
			prefix = "rl"
		}
		aoeGroup := c.group.Subgroup("/aoe")
		aoeGroup.HandleFunc("GET", fmt.Sprintf("/%s-server-status.json", prefix), serverStatus.ServerStatus)
		// The official CDN download tree. The GET pattern also accepts HEAD;
		// other methods answer 405 in the mux without reaching the upstream.
		c.group.Handle("GET", "/aoe-mods/", cdnModsHandler(c.cdnUpstream()))
		// The official CDN answers these poll paths with 404, not 405.
		c.group.HandlePath("/Poll/list", http.HandlerFunc(serverStatus.ServerStatus))
		c.group.HandlePath("/poll/list", http.HandlerFunc(serverStatus.ServerStatus))
		mux := c.group.mux
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// The CDN is read-only: the captured Mods POSTs answer 405
			// instead of being sent upstream or to the catch-all proxy.
			if r.Method != http.MethodGet && r.Method != http.MethodHead && isCDNModsAPIPath(r.URL.Path) {
				cdnMethodNotAllowed(w)
				return
			}
			mux.ServeHTTP(w, r)
		})
	})
	return c.Proxy.InitializeRoutes(gameId, next)
}
