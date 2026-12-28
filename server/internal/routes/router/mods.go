package router

import (
	"net/http"
	"path"
	"strings"

	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/models/playfab"
)

// modsRoots are the trees the embedded ageAPIServer library owns on the Age of
// Empires hosts. They are matched in one place, not registered one by one on
// the mux: the library normalises the casing and the trailing slash itself, and
// a ServeMux pattern cannot match both /api/v4/Mods and /api/v4/mods.
var modsRoots = []string{"/api/v4", "/api/v1", "/poll"}

// matchContentRoot is the savegame/replay tree the same library serves. It is
// separate from modsRoots because it is also mounted on the game host and never
// follows the upstream proxy decision.
const matchContentRoot = "/api/MatchContent"

// withAgeAPIServer mounts the embedded library once, in front of the handler of
// a host. Everything the library owns is matched here (case-insensitively and
// with the trailing slash optional) and the rest is left to the host handler,
// which keeps the proxy fallback and the routes that were already local.
//
// The two trees follow different switches. The mods tree is local when
// [Mods] Enabled is true, for every client; when it is false the request falls
// back to the upstream proxy (or 404 without internet), never to the embedded
// library. MatchContent follows the official-client condition instead: an
// official client with internet keeps the official service, everything else
// gets the local answer. It is no accident that the game host passes no
// upstream: that host was never proxied, so every request it receives stays
// local.
//
// serveMods is false on the game host: that host only carries MatchContent, so
// the mods tree keeps whatever it did before this feature existed.
func withAgeAPIServer(host http.Handler, gameID string, upstream http.Handler, serveMods bool) http.Handler {
	server := i.ModsAPI
	if server == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !serveMods {
				serveFallback(w, r, host, upstream)
				return
			}
			if isModsPath(r.URL.Path) {
				if !i.ApiEnabled {
					// Off means off: neither the embedded library nor the official
					// service, which is what [Mods] Enabled=false alone still allows.
					http.NotFound(w, r)
					return
				}
				serveFallback(w, r, upstream, host)
				return
			}
			serveFallback(w, r, host, upstream)
		})
	}
	local := modsHandler(server.Handler())
	byClient := clientDispatch(gameID, local, upstream)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case isMatchContentPath(r.URL.Path):
			byClient.ServeHTTP(w, r)
		case serveMods && isModsPath(r.URL.Path):
			if !i.ApiEnabled {
				// Off means off: neither the embedded library nor the official
				// service, which is what [Mods] Enabled=false alone still allows.
				http.NotFound(w, r)
				return
			}
			if i.ModsEnabled {
				local.ServeHTTP(w, r)
				return
			}
			// Disabled: the official service answers when there is one; with no
			// internet (or no resolved upstream) the path stays 404 here.
			serveFallback(w, r, upstream, host)
		default:
			serveFallback(w, r, host, upstream)
		}
	})
}

// serveFallback sends the request to the first non-nil handler and answers 404
// when none exists. It keeps a missing host from panicking the API dispatch.
func serveFallback(w http.ResponseWriter, r *http.Request, handlers ...http.Handler) {
	for _, handler := range handlers {
		if handler != nil {
			handler.ServeHTTP(w, r)
			return
		}
	}
	http.NotFound(w, r)
}

// libraryOps maps the public ops paths of the Age of Empires hosts to the ops
// routes the embedded ageAPIServer library registers. It is a rewrite and not a
// second registration: the library keeps its own paths and is not modified, and
// this server keeps /test/root and /cacert.pem/root for itself, so neither side
// has to know about the other's names.
//
// The targets are the library's own ops routes since v1.1.0: /test is its
// liveness probe and /cacert.pem the certificate its listener terminates TLS
// with. Embedded, this server terminates TLS, so the library has no certificate
// of its own and that route answers 404 while the probe answers 200 or 503.
var libraryOps = []struct{ public, library string }{
	{"/test/api", "/test"},
	{"/cacert.pem/api", "/cacert.pem"},
}

// withLibraryOps exposes the library ops routes under the public names of
// libraryOps on the hosts that carry the library. It wraps the host handler, so
// the rewrite happens before the dispatch of withAgeAPIServer and the request
// reaches the library itself: these are local diagnostics, the official service
// has no counterpart, so they never follow the upstream client condition.
//
// Without the library there is nothing to rewrite to, so the public paths are
// left to the host handler instead of being registered as aliases.
func withLibraryOps(host http.Handler) http.Handler {
	if !i.ApiEnabled {
		// The tree is off as a whole: its diagnostics are not a second way in,
		// and they must not fall through to the official service either.
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, ok := libraryOpsTarget(r.URL.Path); ok {
				http.NotFound(w, r)
				return
			}
			serveFallback(w, r, host)
		})
	}
	server := i.ModsAPI
	if server == nil {
		return host
	}
	local := modsHandler(server.Handler())
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		target, ok := libraryOpsTarget(r.URL.Path)
		if !ok {
			host.ServeHTTP(w, r)
			return
		}
		rewritten := r.Clone(r.Context())
		rewritten.URL.Path = target
		rewritten.URL.RawPath = ""
		local.ServeHTTP(w, rewritten)
	})
}

// libraryOpsTarget returns the library path a public ops path rewrites to,
// ignoring the case and the trailing slash the clients disagree on.
func libraryOpsTarget(urlPath string) (string, bool) {
	cleaned := strings.ToLower(strings.TrimSuffix(urlPath, "/"))
	for _, op := range libraryOps {
		if cleaned == op.public {
			return op.library, true
		}
	}
	return "", false
}

// isModsPath reports whether the path belongs to the mods tree, ignoring the
// casing and the trailing slash the clients disagree on.
func isModsPath(urlPath string) bool {
	cleaned := ""
	for _, root := range modsRoots {
		if !hasPrefixFold(urlPath, root) {
			continue
		}
		if cleaned == "" {
			cleaned = strings.ToLower(path.Clean(urlPath))
		}
		if hasRootOrSubtree(cleaned, root) {
			return true
		}
	}
	return false
}

// isModsAPIPath reports whether the path belongs to the mods API trees. Poll
// is excluded: the CDN answers /Poll/list with 404, not 405.
func isModsAPIPath(urlPath string) bool {
	for _, root := range []string{"/api/v4", "/api/v1"} {
		if !hasPrefixFold(urlPath, root) {
			continue
		}
		if hasRootOrSubtree(strings.ToLower(path.Clean(urlPath)), strings.ToLower(root)) {
			return true
		}
	}
	return false
}

// isMatchContentPath reports whether the path addresses the savegame endpoints.
func isMatchContentPath(urlPath string) bool {
	if !hasPrefixFold(urlPath, matchContentRoot) {
		return false
	}
	return hasRootOrSubtree(strings.ToLower(path.Clean(urlPath)), strings.ToLower(matchContentRoot))
}

// hasRootOrSubtree reports whether cleaned is root itself or a path below it.
func hasRootOrSubtree(cleaned, root string) bool {
	return cleaned == root || strings.HasPrefix(cleaned, root+"/")
}

// hasPrefixFold is strings.HasPrefix ignoring ASCII case, without allocating a
// lowercase copy of every request path.
func hasPrefixFold(s, prefix string) bool {
	if len(s) < len(prefix) {
		return false
	}
	return strings.EqualFold(s[:len(prefix)], prefix)
}

// proxyMatchContentRequest selects the official service for MatchContent when
// the server has internet and the client is official. A client is not official
// exactly when its `Steam1.0` ticket can be decoded: gbe_fork emits plaintext
// auth tickets, while a real Steam ticket is opaque. Every other request (no
// token, another scheme, an opaque ticket) is treated as official and goes
// upstream.
//
// It is a variable so a test can drive both branches and so the condition can
// be replaced without touching the dispatch.
var proxyMatchContentRequest = func(_ string, r *http.Request) bool {
	if !i.CanUseInternet {
		return false
	}
	token, ok := steamToken(r)
	if !ok {
		return true
	}
	_, decodable := playfab.SteamIDFromToken(token)
	return !decodable
}

// steamToken returns the token of an `Authorization: Steam1.0 <token>` header.
// The scheme has a dot, so r.BasicAuth() cannot parse it.
func steamToken(r *http.Request) (string, bool) {
	const scheme = "Steam1.0 "
	token, found := strings.CutPrefix(r.Header.Get("Authorization"), scheme)
	token = strings.TrimSpace(token)
	return token, found && token != ""
}

// clientDispatch decides per MatchContent request between the local library
// and the upstream proxy. Without internet there is nothing to forward to, so
// the local answer wins: a selected client gets a real response instead of a
// 404.
func clientDispatch(gameID string, local http.Handler, upstream http.Handler) http.Handler {
	if upstream == nil {
		return local
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if proxyMatchContentRequest(gameID, r) {
			upstream.ServeHTTP(w, r)
			return
		}
		local.ServeHTTP(w, r)
	})
}

// modsHandler wraps the library so a streaming upload gets a read deadline
// sized for its body. The server-wide ReadTimeout only covers the small form
// posts the game normally makes, and a mod archive or savegame would be cut off
// before it finished arriving.
func modsHandler(handler http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			switch {
			case i.CustomFilesConfig.Enabled && isMatchContentPath(r.URL.Path):
				i.ExtendReadDeadline(w, i.CustomFilesConfig.MaxFileSize)
			case i.ModsEnabled && isPublishPath(r.URL.Path):
				i.ExtendReadDeadline(w, i.ModsConfig.MaxUploadSize)
			}
		}
		handler.ServeHTTP(w, r)
	})
}

// isPublishPath reports whether the request addresses the Publish endpoint,
// ignoring the casing and the trailing slash the clients disagree on.
func isPublishPath(urlPath string) bool {
	trimmed := strings.TrimSuffix(urlPath, "/")
	base := strings.ToLower(path.Base(trimmed))
	return base == "publish" || base == "create"
}
