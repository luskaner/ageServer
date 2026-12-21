package router

import (
	"net/http"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/common/game"
	i "github.com/luskaner/ageServer/server/internal"
)

type ApiAgeOfEmpires struct {
	Proxy
	apiName string
}

func (a *ApiAgeOfEmpires) Name() string {
	return a.apiName
}

func (a *ApiAgeOfEmpires) Initialize(_ string) bool {
	return true
}

func (a *ApiAgeOfEmpires) InitializeRoutes(gameId string, next http.Handler) http.Handler {
	a.Proxy = NewProxy(a.Name(), i.ProxyServiceApi, func(_ string, next http.Handler) http.Handler {
		// Without an explicit next handler (the normal host wiring), use the
		// group mux: it carries the reverse proxy at "/" when there is internet
		// and answers 404 without it, so the fallback is never nil. A caller
		// that provides next keeps it while offline.
		if next == nil || a.Proxy.Upstream() != nil {
			return a.group.mux
		}
		return next
	})
	// The embedded library is mounted once, around the whole host handler, so
	// every tree it owns (mods and MatchContent) is handled before the proxy
	// fallback instead of being registered prefix by prefix. Its ops routes are
	// exposed under this server's namespace (withLibraryOps) instead of at the
	// bare /test and /cacert.pem.
	host := withAgeAPIServer(a.Proxy.InitializeRoutes(gameId, next), gameId, a.Proxy.Upstream(), true)
	return withLibraryOps(host)
}

func NewApiAgeOfEmpires() *ApiAgeOfEmpires {
	return &ApiAgeOfEmpires{
		apiName: common.ApiAgeOfEmpires,
	}
}

type Aoe4ApiAgeOfEmpires struct {
	ApiAgeOfEmpires
}

func (a *Aoe4ApiAgeOfEmpires) Initialize(gameId string) bool {
	return gameId == game.AoE4
}

func NewAoe4ApiAgeOfEmpires() *Aoe4ApiAgeOfEmpires {
	return &Aoe4ApiAgeOfEmpires{
		ApiAgeOfEmpires{
			apiName: common.Aoe4ApiAgeOfEmpires,
		},
	}
}
