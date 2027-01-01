package router

import (
	"net"
	"sync"
	"time"
)

// GHSA-9xjp-cg89-5cv8: the platform login creates a user and its save data
// from client-supplied identity fields before any authentication runs, so an
// unauthenticated caller could fill the disk with arbitrary accounts by
// varying those fields. The structural fix (identity proof before persistent
// creation) belongs to the authentication redesign; until then a per-source
// rate limit bounds how fast new identities can be minted from one address,
// and the identity fields are bounded before they reach user creation.
//
// The limit is deliberately generous: a LAN party behind one NAT address
// re-logs its players in bursts, and a crash-looping client retries every few
// seconds.
const (
	loginRateLimit      = 60
	loginRateWindow     = time.Minute
	maxLoginAliasLength = 128
)

type loginWindow struct {
	start time.Time
	count int
}

// loginRateLimiter is a fixed-window per-source-IP rate limiter.
type loginRateLimiter struct {
	mu      sync.Mutex
	windows map[string]*loginWindow
	limit   int
	window  time.Duration
	now     func() time.Time
}

func newLoginRateLimiter(limit int, window time.Duration) *loginRateLimiter {
	return &loginRateLimiter{
		windows: make(map[string]*loginWindow),
		limit:   limit,
		window:  window,
		now:     time.Now,
	}
}

// allow reports whether one more login from remoteAddr may proceed. Expired
// windows are swept on every call so the map stays bounded by the number of
// recently active sources.
func (l *loginRateLimiter) allow(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	for ip, w := range l.windows {
		if now.Sub(w.start) >= l.window {
			delete(l.windows, ip)
		}
	}
	w := l.windows[host]
	if w == nil {
		w = &loginWindow{start: now}
		l.windows[host] = w
	} else if now.Sub(w.start) >= l.window {
		w.start = now
		w.count = 0
	}
	w.count++
	return w.count <= l.limit
}

// loginLimiter guards the pre-authentication platform login.
var loginLimiter = newLoginRateLimiter(loginRateLimit, loginRateWindow)
