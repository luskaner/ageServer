package router

import (
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/server/internal"
)

type Proxy struct {
	Router
	proxy            *httputil.ReverseProxy
	host             string
	service          internal.ProxyService
	initializeRoutes func(gameId string, next http.Handler) http.Handler
}

func NewProxy(host string, service internal.ProxyService, initFn func(gameId string, next http.Handler) http.Handler) (proxy Proxy) {
	proxy = Proxy{host: host, service: service, initializeRoutes: initFn}
	if !internal.CanUseInternet {
		return
	}
	ip, err := common.DirectHostToIP(host)
	if err != nil {
		return
	}
	remote, err := url.Parse(fmt.Sprintf("https://%s", ip))
	if err != nil {
		return
	}
	proxy.proxy = &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL.Scheme = remote.Scheme
			pr.Out.URL.Host = remote.Host
			pr.Out.Host = host
			internal.OmitOfficialRequestHeaders(pr.Out.Header, proxy.service)
		},
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				ServerName: host,
			},
		},
	}
	return
}

func (p *Proxy) Name() string {
	return fmt.Sprintf("proxy %s", p.host)
}

// Upstream returns the reverse proxy to the official service. It is nil when
// there is no internet, so a caller that can serve locally has to keep a
// fallback instead of handing every request to it.
func (p *Proxy) Upstream() http.Handler {
	if p.proxy == nil {
		return nil
	}
	return p.proxy
}

func (p *Proxy) Check(r *http.Request) bool {
	host := r.Host
	if newHost, _, err := net.SplitHostPort(r.Host); err == nil {
		host = newHost
	}
	return strings.ToLower(host) == strings.ToLower(p.host)
}

func (p *Proxy) InitializeRoutes(gameId string, next http.Handler) http.Handler {
	p.initialize()
	current := next
	if p.initializeRoutes != nil {
		current = p.initializeRoutes(gameId, next)
	}
	if p.proxy != nil {
		p.group.HandlePath("/", p.proxy)
	}
	return current
}
