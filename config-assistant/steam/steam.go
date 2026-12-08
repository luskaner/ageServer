// Package steam signs a user in with Steam and lists the DLC the account owns.
//
// The sign-in is Steam's own OpenID 2.0 flow: the system browser talks to
// Steam, the assistant only receives the account id on a one-shot listener on
// the loopback interface and verifies the assertion with Steam before trusting
// it. Neither the password nor the browser's session is ever seen or stored.
//
// The DLC inventory comes from Steam's own store session: the account's owned
// apps include the DLC app ids, which the assistant matches against the game's
// DLC catalogue. Reading the local Steam library is kept as a fallback helper,
// but it cannot know about DLC that is owned and not installed.
package steam

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/andygrunwald/vdf"

	"github.com/luskaner/ageServer/config-assistant/usercfg"
)

// OpenIDEndpoint is Steam's OpenID 2.0 provider.
const OpenIDEndpoint = "https://steamcommunity.com/openid/login"

// claimedIDPrefix is how Steam spells the account in its answer.
const claimedIDPrefix = "https://steamcommunity.com/openid/id/"

// SignInTimeout bounds how long the window waits for the browser.
const SignInTimeout = 5 * time.Minute

// requestTimeout bounds the two HTTP calls the sign-in makes.
const requestTimeout = 30 * time.Second

// Account is the Steam account the client on this PC last signed in with.
type Account struct {
	SteamID string
	Persona string
}

// Auth is what the browser-based Steam sign-in returns: the account and every
// app id the account owns. The caller keeps only the DLC ids it recognises.
type Auth struct {
	SteamID   string
	OwnedApps map[string]bool
}

// SteamID64FromAccountID turns the 32-bit account id exposed by the store into
// the 64-bit id the rest of the assistant uses.
func SteamID64FromAccountID(accountID string) (string, error) {
	id, err := strconv.ParseUint(strings.TrimSpace(accountID), 10, 32)
	if err != nil {
		return "", errors.New("Steam returned an invalid account id")
	}
	return strconv.FormatUint(usercfg.SteamID64Base+id, 10), nil
}

// SignIn opens Steam's sign-in page in the system browser and returns the
// SteamID64 of the account that signed in.
//
// openURL is the window's way of handing a URL to the browser. The call blocks
// until the browser comes back, the user cancels, or the context ends.
func SignIn(ctx context.Context, openURL func(string) error) (string, error) {
	if openURL == nil {
		return "", errors.New("the window cannot open a browser")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("listen for Steam's answer: %w", err)
	}
	defer func() {
		_ = listener.Close()
	}()

	const returnPath = "/steam/openid/return"
	origin := "http://" + listener.Addr().String()
	returnTo := origin + returnPath
	answers := make(chan url.Values, 1)
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != returnPath {
			http.NotFound(w, r)
			return
		}
		values := r.URL.Query()
		message := ""
		switch values.Get("openid.mode") {
		case "id_res":
			message = "Steam answered. You can close this tab and return to the assistant."
		case "cancel":
			message = "The Steam sign-in was cancelled. Return to the assistant."
		default:
			http.NotFound(w, r)
			return
		}
		writePage(w, message)
		// Flush before the window closes the listener, so the tab the user is
		// looking at keeps its confirmation instead of a reset connection.
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		select {
		case answers <- values:
		default:
		}
	})}
	go func() {
		_ = server.Serve(listener)
	}()
	defer func() {
		_ = server.Close()
	}()

	if err := openURL(signInURL(origin, returnTo)); err != nil {
		return "", fmt.Errorf("open Steam in the browser: %w", err)
	}

	var answer url.Values
	select {
	case <-ctx.Done():
		return "", errors.New("the Steam sign-in was not completed in time")
	case answer = <-answers:
	}
	if answer.Get("openid.mode") == "cancel" {
		return "", errors.New("the Steam sign-in was cancelled")
	}
	if answer.Get("openid.return_to") != returnTo {
		return "", errors.New("Steam answered a different request")
	}
	if endpoint := answer.Get("openid.op_endpoint"); endpoint != OpenIDEndpoint {
		return "", errors.New("the answer did not come from Steam")
	}
	verifyCtx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	if err := verify(verifyCtx, answer); err != nil {
		return "", err
	}
	return claimedSteamID(answer.Get("openid.claimed_id"))
}

// signInURL builds the checkid_setup request Steam answers.
func signInURL(origin string, returnTo string) string {
	values := url.Values{
		"openid.ns":         {"http://specs.openid.net/auth/2.0"},
		"openid.mode":       {"checkid_setup"},
		"openid.return_to":  {returnTo},
		"openid.realm":      {origin},
		"openid.identity":   {"http://specs.openid.net/auth/2.0/identifier_select"},
		"openid.claimed_id": {"http://specs.openid.net/auth/2.0/identifier_select"},
	}
	return OpenIDEndpoint + "?" + values.Encode()
}

// verify asks Steam whether the assertion the browser carried is genuine.
func verify(ctx context.Context, answer url.Values) error {
	fields := url.Values{}
	for key, values := range answer {
		if !strings.HasPrefix(key, "openid.") || key == "openid.mode" {
			continue
		}
		for _, value := range values {
			fields.Add(key, value)
		}
	}
	fields.Set("openid.mode", "check_authentication")
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, OpenIDEndpoint, strings.NewReader(fields.Encode()))
	if err != nil {
		return fmt.Errorf("build the verification request: %w", err)
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := &http.Client{Timeout: requestTimeout}
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("ask Steam to verify the sign-in: %w", err)
	}
	defer func() {
		_ = response.Body.Close()
	}()
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<16))
	if err != nil {
		return fmt.Errorf("read Steam's answer: %w", err)
	}
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("Steam could not verify the sign-in (HTTP %d)", response.StatusCode)
	}
	for line := range strings.SplitSeq(string(body), "\n") {
		if strings.TrimSpace(line) == "is_valid:true" {
			return nil
		}
	}
	return errors.New("Steam did not confirm the sign-in")
}

// claimedSteamID reads the account out of the claimed identifier.
func claimedSteamID(claimed string) (string, error) {
	id, found := strings.CutPrefix(strings.TrimSpace(claimed), claimedIDPrefix)
	if !found {
		return "", errors.New("Steam answered with an unexpected identifier")
	}
	if !validSteamID(id) {
		return "", errors.New("Steam answered with an invalid account id")
	}
	return id, nil
}

// validSteamID accepts a 64-bit individual account id.
func validSteamID(value string) bool {
	if value == "" {
		return false
	}
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	id, err := strconv.ParseUint(value, 10, 64)
	if err != nil {
		return false
	}
	return id >= usercfg.SteamID64Base && id <= usercfg.SteamID64Max
}

// writePage answers the browser with a sentence to read.
func writePage(w http.ResponseWriter, message string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = fmt.Fprintf(w, `<!doctype html><html lang="en"><head><meta charset="utf-8">`+
		`<title>ageServer configuration assistant</title></head>`+
		`<body style="font-family: system-ui, sans-serif; margin: 0; padding: 3rem; max-width: 40rem;">`+
		`<p style="font-size: 1rem; line-height: 1.5;">%s</p></body></html>`, html.EscapeString(message))
}

// LibraryFolder is the steamapps folder that holds an installation.
//
// A Steam library lays installations out as <library>/steamapps/common/<game>,
// so the folder is derived from the game folder the wizard already validated.
func LibraryFolder(gameDir string) (string, error) {
	if strings.TrimSpace(gameDir) == "" {
		return "", errors.New("choose the game folder first")
	}
	common := filepath.Dir(filepath.Clean(gameDir))
	if !strings.EqualFold(filepath.Base(common), "common") {
		return "", fmt.Errorf("%s is not inside a Steam library (steamapps/common)", gameDir)
	}
	return filepath.Dir(common), nil
}

// InstalledDepots lists the depot ids Steam installed for an app.
//
// The depots live in the game's appmanifest, which only the Steam client
// writes: a copy installed by other means has none, and the caller is told so
// instead of being given an empty list that would look like "owns nothing".
func InstalledDepots(steamapps string, appID string) (map[string]bool, error) {
	if strings.TrimSpace(appID) == "" {
		return nil, errors.New("the game has no Steam application id")
	}
	path := filepath.Join(steamapps, "appmanifest_"+appID+".acf")
	file, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("Steam has no manifest for this game (%s): the copy was not installed by Steam", path)
		}
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	defer func() {
		_ = file.Close()
	}()
	manifest, err := vdf.NewParser(file).Parse()
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	appState, ok := manifest["AppState"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s is not a Steam app manifest", path)
	}
	depots := make(map[string]bool)
	for _, section := range []string{"InstalledDepots", "MountedDepots"} {
		entries, ok := appState[section].(map[string]any)
		if !ok {
			continue
		}
		for id := range entries {
			if isDigits(id) {
				depots[id] = true
			}
		}
	}
	// SharedDepots maps a depot to the app that owns it; both sides are ids
	// Steam may have installed.
	if entries, ok := appState["SharedDepots"].(map[string]any); ok {
		for key, value := range entries {
			if isDigits(key) {
				depots[key] = true
			}
			if id, ok := value.(string); ok && isDigits(id) {
				depots[id] = true
			}
		}
	}
	return depots, nil
}

// LocalAccount is the account the Steam client on this PC last signed in with.
//
// It is read from loginusers.vdf, which the client writes under config/. The
// result is advisory: it is what lets the wizard notice that the library it
// reads belongs to a different account than the one that signed in.
func LocalAccount(steamapps string) (Account, bool) {
	path := filepath.Join(filepath.Dir(steamapps), "config", "loginusers.vdf")
	file, err := os.Open(path)
	if err != nil {
		return Account{}, false
	}
	defer func() {
		_ = file.Close()
	}()
	document, err := vdf.NewParser(file).Parse()
	if err != nil {
		return Account{}, false
	}
	users, ok := document["users"].(map[string]any)
	if !ok {
		return Account{}, false
	}
	for id, raw := range users {
		entry, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if most, _ := entry["MostRecent"].(string); most != "1" {
			continue
		}
		if !validSteamID(id) {
			continue
		}
		account := Account{SteamID: id}
		account.Persona, _ = entry["PersonaName"].(string)
		return account, true
	}
	return Account{}, false
}

func isDigits(value string) bool {
	if value == "" {
		return false
	}
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}
