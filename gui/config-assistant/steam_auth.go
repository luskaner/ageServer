package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"github.com/luskaner/ageServer/config-assistant/steam"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

const (
	// steamLoginURL is Steam's own store sign-in. It redirects to the account
	// page, not the dynamicstore JSON document; the injected script fetches the
	// owned apps from that normal page, so the user never sees the raw JSON.
	steamLoginURL = "https://store.steampowered.com/login/?redir=account%2F"
	// steamMessagePrefix marks the one raw message this window is allowed to
	// send to the service.
	steamMessagePrefix = "ageserver.steam:"
	// steamAuthBootstrap opens Steam from a page the window can inject the
	// lookup script into. Wails only registers WebviewWindowOptions.JS when it
	// starts with an HTML page; WebView2 then keeps that script registered for
	// every later navigation, including Steam's own pages.
	steamAuthBootstrap = `<!doctype html><html><body><script>setTimeout(function(){location.replace("` + steamLoginURL + `")}, 100)</script></body></html>`
)

// steamAuthSession is one open Steam sign-in window.
type steamAuthSession struct {
	windowID uint
	result   chan steam.Auth
	closed   chan struct{}
	once     sync.Once
}

func (s *steamAuthSession) close() {
	s.once.Do(func() { close(s.closed) })
}

// steamMessage is the JSON payload posted by the Steam page.
type steamMessage struct {
	OwnedApps []int  `json:"ownedApps"`
	AccountID string `json:"accountId"`
	Hide      bool   `json:"hide"`
}

// steamAuth opens Steam's own page in a dedicated embedded window and waits for
// the page to report the apps the signed-in account owns. The password never
// reaches the Go process: it is typed on Steam's page, in WebView2.
func (s *Service) steamAuth(ctx context.Context) (steam.Auth, error) {
	app := application.Get()
	if app == nil {
		return steam.Auth{}, errors.New("the window is not ready")
	}

	s.steamMu.Lock()
	if s.steamSession != nil {
		s.steamMu.Unlock()
		return steam.Auth{}, errors.New("a Steam sign-in window is already open")
	}
	session := &steamAuthSession{
		result: make(chan steam.Auth, 1),
		closed: make(chan struct{}),
	}
	s.steamSession = session
	s.steamMu.Unlock()

	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             "steam-auth",
		Title:            "Sign in to Steam",
		Width:            1000,
		Height:           760,
		MinWidth:         860,
		MinHeight:        620,
		HTML:             steamAuthBootstrap,
		JS:               steamLookupScript,
		BackgroundType:   application.BackgroundTypeSolid,
		BackgroundColour: application.NewRGB(255, 255, 255),
	})
	s.steamMu.Lock()
	session.windowID = window.ID()
	s.steamMu.Unlock()
	window.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) {
		session.close()
	})
	window.Show()
	window.Focus()

	defer func() {
		window.Close()
		s.steamMu.Lock()
		if s.steamSession == session {
			s.steamSession = nil
		}
		s.steamMu.Unlock()
	}()

	for {
		select {
		case result := <-session.result:
			return result, nil
		case <-session.closed:
			return steam.Auth{}, errors.New("the Steam sign-in was cancelled")
		case <-ctx.Done():
			return steam.Auth{}, errors.New("the Steam sign-in was not completed in time")
		}
	}
}

// handleRawMessage receives the message posted by the Steam page. Raw messages
// are only trusted while this service has a sign-in window waiting for exactly
// that window and from Steam's store origin.
func (s *Service) handleRawMessage(window application.Window, message string, originInfo *application.OriginInfo) {
	if !strings.HasPrefix(message, steamMessagePrefix) {
		return
	}
	s.steamMu.Lock()
	session := s.steamSession
	if session == nil || window == nil || window.ID() != session.windowID {
		s.steamMu.Unlock()
		return
	}
	if !steamOrigin(originInfo) {
		s.steamMu.Unlock()
		return
	}
	s.steamMu.Unlock()

	var payload steamMessage
	if err := json.Unmarshal([]byte(strings.TrimPrefix(message, steamMessagePrefix)), &payload); err != nil {
		return
	}
	if payload.Hide {
		window.Hide()
		return
	}
	if len(payload.OwnedApps) > 2_000_000 {
		return
	}
	owned := make(map[string]bool, len(payload.OwnedApps))
	for _, appID := range payload.OwnedApps {
		if appID > 0 {
			owned[strconv.Itoa(appID)] = true
		}
	}
	steamID := ""
	if id, err := steam.SteamID64FromAccountID(payload.AccountID); err == nil {
		steamID = id
	}
	select {
	case session.result <- steam.Auth{SteamID: steamID, OwnedApps: owned}:
	default:
	}
}

// steamOrigin accepts the store page Wails reports for the embedded Steam
// window. An empty origin is accepted because some WebView2 versions do not
// report one for the top-level page; the window identity is checked separately.
func steamOrigin(info *application.OriginInfo) bool {
	if info == nil || strings.TrimSpace(info.Origin) == "" {
		return true
	}
	parsed, err := url.Parse(info.Origin)
	if err != nil {
		return false
	}
	return strings.EqualFold(parsed.Hostname(), "store.steampowered.com")
}

// steamLookupScript reads the authenticated store session from the page. It is
// registered for every document the window creates, so it survives the login
// redirect and the store's own page loads. It retries because the first load
// of the login page is not the store response yet.
const steamLookupScript = `(() => {
  const bridge = window.chrome && window.chrome.webview;
  if (!bridge || !bridge.postMessage) return;
  if (!/(^|\.)store\.steampowered\.com$/.test(location.hostname)) return;
  if (window.__ageserverSteamBridge) return;
  window.__ageserverSteamBridge = true;
  let sent = false;
  const attempt = async () => {
    if (sent) return;
    try {
      const response = await fetch(
        'https://store.steampowered.com/dynamicstore/userdata/?v=' + Date.now(),
        {credentials: 'include', cache: 'no-store'},
      );
      if (!response.ok) return;
      const data = await response.json();
      // A signed-out store answers with empty arrays: that is not a result.
      if (!data || !Array.isArray(data.rgOwnedApps) || data.rgOwnedApps.length === 0) return;
      // The normal Steam page stays on screen until the account is read; hide
      // it as soon as the owned-apps response is in, before the second fetch.
      bridge.postMessage('ageserver.steam:' + JSON.stringify({hide: true}));
      let accountId = '';
      try {
        const account = await fetch('https://store.steampowered.com/account/', {
          credentials: 'include',
          cache: 'no-store',
        });
        const html = await account.text();
        const match =
          html.match(/g_AccountID\s*=\s*(\d+)/) ||
          html.match(/"accountid"\s*:\s*"?(\d+)/i);
        if (match) accountId = match[1];
      } catch (_) {}
      bridge.postMessage(
        'ageserver.steam:' +
          JSON.stringify({ownedApps: data.rgOwnedApps, accountId: accountId}),
      );
      sent = true;
      clearInterval(timer);
    } catch (_) {
      // The login page is not the store yet, or Steam has not answered: the
      // retry below will try again.
    }
  };
  const timer = setInterval(attempt, 1500);
  attempt();
})();`
