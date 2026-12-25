package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"buketmatik/internal/i18n"
)

// WebUser is the user name for scripts that log in with HTTP Basic; the
// login page only asks for the password.
const WebUser = "admin"

// LoginPath answers the receiver itself with the web login, so the Enigma2
// plugin can show it on the TV next to the address and the QR code.
const LoginPath = "/api/web-login"

// Guard puts the web interface behind a password without changing what the
// receiver itself may do:
//
//   - requests from the receiver to 127.0.0.1 pass: the Enigma2 plugin,
//     EPGImport and the stream player following a bouquet entry. Pages a
//     browser on the receiver opens (HbbTV) are not the receiver: they
//     cannot change anything here (see localPage);
//   - /stalker/ links are resolved for the receiver only, because each one
//     hands out a playable address of the subscription; so is everything
//     below /api/plugin/;
//   - /api/system/ restarts, updates and removes things as root: it always
//     needs the password, also on the receiver;
//   - everything else from the network needs the password, by the login page
//     (a session cookie) or HTTP Basic, and changes must come from the
//     interface's own pages.
type Guard struct {
	next http.Handler
	file string // where the password is kept, "" in tests
	used func() // told about requests from the web interface

	mu       sync.RWMutex
	password string
	own      bool   // chosen by the owner, so the TV does not show it
	key      []byte // signs the session cookies

	tokens tokens
	fails  attempts
}

// Protect is a Guard with a fixed password.
func Protect(next http.Handler, password string) http.Handler {
	g := &Guard{next: next, password: password, key: make([]byte, 32)}
	rand.Read(g.key)
	return g
}

// NewGuard reads the password from file, or makes one on the first start.
// used is called for every request that comes from the web interface. A guard
// next to an error works, with a password that could not be saved.
func NewGuard(next http.Handler, file string, used func()) (*Guard, error) {
	password, err := LoadOrCreatePassword(file)
	if password == "" {
		return nil, err
	}
	g := &Guard{next: next, file: file, password: password, used: used,
		key: loadOrCreateKey(filepath.Join(filepath.Dir(file), "web-session-key"))}
	if _, missing := os.Stat(g.ownMark()); missing == nil && err == nil {
		g.own = true
	}
	return g, err
}

func (g *Guard) ownMark() string { return g.file + ".own" }

// Paths only the receiver itself may use.
func receiverOnly(p string) bool {
	return p == "/stalker" || strings.HasPrefix(p, "/stalker/") || p == LoginPath || strings.HasPrefix(p, "/api/plugin/")
}

// Paths that need the password even on the receiver.
func alwaysLocked(p string) bool { return p == "/api/system" || strings.HasPrefix(p, "/api/system/") }

// Paths that need no password: the login itself, and pictures for it.
func public(p string) bool {
	switch p {
	case "/login", "/api/login", "/icon.svg", "/icon-192.png", "/icon-512.png", "/manifest.webmanifest":
		return true
	}
	return false
}

// finish reads what a handler left of a small request body. The TV plugin's
// requests end the connection; ending one with unread data resets it, and
// the answer can get lost with it.
func finish(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength <= 0 || r.ContentLength > 64<<10 || r.Header.Get("Expect") != "" {
		return
	}
	http.NewResponseController(w).SetReadDeadline(time.Now().Add(2 * time.Second))
	io.Copy(io.Discard, r.Body)
}

func (g *Guard) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	defer finish(w, r)
	clean := path.Clean("/" + r.URL.Path)
	local := isLoopback(r.RemoteAddr) && ownHost(r.Host)
	if receiverOnly(clean) && !local {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if local && !alwaysLocked(clean) && !public(clean) {
		if localPage(r) && !sameOrigin(r) {
			http.Error(w, "cross-site request refused", http.StatusForbidden)
			return
		}
		switch {
		case clean == LoginPath:
			g.webLogin(w, r)
		case clean == "/api/logout": // of the System page
			g.logout(w)
		case clean == "/api/qr.png" && r.URL.Query().Has("login"):
			g.next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), tokenKey{}, g.tokens.issue())))
		default:
			g.next.ServeHTTP(w, r)
		}
		return
	}

	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "same-origin")
	switch {
	case clean == "/login":
		g.loginPage(w, r, http.StatusOK)
		return
	case clean == "/api/login":
		g.login(w, r)
		return
	case public(clean):
		g.next.ServeHTTP(w, r)
		return
	}
	if !g.authorized(w, r) {
		return
	}
	if !sameOrigin(r) {
		http.Error(w, "cross-site request refused", http.StatusForbidden)
		return
	}
	if g.used != nil {
		g.used()
	}
	switch clean {
	case "/api/logout":
		g.logout(w)
	case "/api/system/password":
		g.changePassword(w, r)
	default:
		g.next.ServeHTTP(w, r)
	}
}

func (g *Guard) logout(w http.ResponseWriter) {
	http.SetCookie(w, g.cookie("", -1))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// authorized checks the session cookie or HTTP Basic, and answers the
// request itself when neither is good.
func (g *Guard) authorized(w http.ResponseWriter, r *http.Request) bool {
	if left := g.sessionLeft(r); left > 0 {
		if left < sessionAge/2 {
			http.SetCookie(w, g.cookie(g.newSession(), sessionAge)) // in use: goes on
		}
		return true
	}
	if user, pass, basic := r.BasicAuth(); basic {
		from := "basic " + remoteHost(r.RemoteAddr)
		wait := g.fails.wait(from)
		switch {
		case wait > 0 && !browser(r):
			tooMany(w, wait)
			return false
		case wait > 0:
			// A browser that still remembers an old password: it gets the
			// login page below, and the password it sent is not looked at.
		case g.good(user, pass):
			g.fails.forget(from)
			return true
		default:
			g.fails.count(from)
		}
	}
	if browser(r) {
		// A page: the login page takes its place, under the same address.
		if r.Method == http.MethodGet && strings.Contains(r.Header.Get("Accept"), "text/html") {
			g.loginPage(w, r, http.StatusUnauthorized)
			return false
		}
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": i18n.T("Please log in again"), "login": true})
		return false
	}
	w.Header().Set("WWW-Authenticate", `Basic realm="BuketMatik", charset="UTF-8"`)
	http.Error(w, "unauthorized", http.StatusUnauthorized)
	return false
}

func (g *Guard) good(user, pass string) bool {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return equal(user, WebUser) && equal(pass, g.password)
}

func equal(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func remoteHost(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	return strings.Trim(host, "[]")
}

func isLoopback(remoteAddr string) bool {
	ip := net.ParseIP(remoteHost(remoteAddr))
	return ip != nil && ip.IsLoopback()
}

// ownHost: the request was addressed to 127.0.0.1 or localhost. A foreign
// name that merely leads here (DNS rebinding) makes a browser treat this
// service as part of that site.
func ownHost(host string) bool {
	if host == "" {
		return true // HTTP/1.0, some players
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// browser: every browser calls itself Mozilla (some old ones Opera), and no
// page can change that; the plugin, players and scripts do not.
func browser(r *http.Request) bool {
	ua := r.Header.Get("User-Agent")
	return strings.HasPrefix(ua, "Mozilla/") || strings.HasPrefix(ua, "Opera/") ||
		r.Header.Get("Sec-Fetch-Site") != "" || r.Header.Get("Sec-Fetch-Mode") != ""
}

// localPage: a page in a browser on the receiver wants to change something.
func localPage(r *http.Request) bool {
	return browser(r) || r.Header.Get("Origin") != "" || r.Header.Get("Referer") != ""
}

// sameOrigin refuses state-changing requests that another site's page makes
// with the browser's login (cross-site request forgery). The interface
// itself always sends its own origin.
func sameOrigin(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		// Not a browser (curl, scripts): the password was enough. An old
		// browser leaves the origin out; its referrer tells then.
		if !browser(r) {
			return true
		}
		origin = r.Header.Get("Referer")
	}
	u, err := url.Parse(origin)
	return err == nil && u.Host != "" && strings.EqualFold(u.Host, r.Host)
}

// webLogin tells the plugin what to show on the TV: the password, unless
// the owner chose it (the QR code logs in without one). POST makes a new
// random password, for an owner who forgot the own one.
func (g *Guard) webLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		if _, err := g.setPassword("", false); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
	} else if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	answer := map[string]any{"user": WebUser, "own": g.own}
	if !g.own {
		answer["password"] = g.password
	}
	writeJSON(w, http.StatusOK, answer)
}

const minPassword = 6

// changePassword sets the password from the web interface: a chosen one, or
// a new random one. Every other session ends.
func (g *Guard) changePassword(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPut:
	case http.MethodGet:
		g.mu.RLock()
		defer g.mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{"own": g.own})
		return
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		New    string `json:"new"`
		Random bool   `json:"random"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	body.New = strings.TrimSpace(body.New)
	if !body.Random && len([]rune(body.New)) < minPassword {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": i18n.T("The password needs at least %d characters", minPassword)})
		return
	}
	if body.Random {
		body.New = ""
	}
	password, err := g.setPassword(body.New, !body.Random)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	http.SetCookie(w, g.cookie(g.newSession(), sessionAge))
	answer := map[string]any{"ok": true, "own": !body.Random}
	if body.Random {
		answer["password"] = password
	}
	writeJSON(w, http.StatusOK, answer)
}

// setPassword replaces the password; "" makes a random one.
func (g *Guard) setPassword(password string, own bool) (string, error) {
	if password == "" {
		var err error
		if password, err = randomPassword(12); err != nil {
			return "", err
		}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.file != "" {
		if err := writeSecret(g.file, []byte(password+"\n")); err != nil {
			return "", err
		}
		if own {
			if err := writeSecret(g.ownMark(), []byte("chosen in the web interface\n")); err != nil {
				return "", err
			}
		} else {
			os.Remove(g.ownMark())
		}
	}
	g.password, g.own = password, own
	return password, nil
}

// writeSecret replaces a file that only root may read.
func writeSecret(file string, data []byte) error {
	tmp := file + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp, 0o600)
	}
	if err == nil {
		err = os.Rename(tmp, file)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// readableLetters make up the web password; they leave out look-alikes (0/o, 1/l/i) for reading off a TV.
const readableLetters = "abcdefghjkmnpqrstuvwxyz23456789"

// LoadOrCreatePassword reads the web password from file, creating a random
// one (readable only by root) on first start or when the file is empty. A
// password next to an error is good until the service ends: a full flash must
// not keep the web interface away, and the TV shows the password.
func LoadOrCreatePassword(file string) (string, error) {
	b, unreadable := os.ReadFile(file)
	if pw := strings.TrimSpace(string(b)); unreadable == nil && pw != "" {
		return pw, nil
	}
	pw, err := randomPassword(12)
	if err != nil {
		return "", err
	}
	if unreadable != nil && !errors.Is(unreadable, fs.ErrNotExist) {
		return pw, unreadable // the owner's is still in there
	}
	if err = os.MkdirAll(filepath.Dir(file), 0o755); err == nil {
		err = writeSecret(file, []byte(pw+"\n"))
	}
	return pw, err
}

func randomPassword(n int) (string, error) {
	// Bytes at or above the largest multiple of the alphabet size are
	// skipped, so every character is equally likely.
	limit := 256 - 256%len(readableLetters)
	out := make([]byte, 0, n)
	buf := make([]byte, 2*n)
	for len(out) < n {
		if _, err := rand.Read(buf); err != nil {
			return "", err
		}
		for _, b := range buf {
			if int(b) < limit && len(out) < n {
				out = append(out, readableLetters[int(b)%len(readableLetters)])
			}
		}
	}
	return string(out), nil
}

// attempts slows down guessing: after a few wrong passwords from an address
// it has to wait, longer each time. Nobody else is locked out.
type attempts struct {
	mu   sync.Mutex
	from map[string]*attempt
}

type attempt struct {
	n     int
	until time.Time
	last  time.Time
}

const (
	freeAttempts = 5
	longestWait  = time.Minute
	forgetAfter  = 15 * time.Minute
)

func (a *attempts) count(from string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	if a.from == nil {
		a.from = map[string]*attempt{}
	}
	for k, v := range a.from {
		if now.Sub(v.last) > forgetAfter {
			delete(a.from, k)
		}
	}
	t := a.from[from]
	if t == nil {
		if len(a.from) > 1000 {
			return
		}
		t = &attempt{}
		a.from[from] = t
	}
	t.n, t.last = t.n+1, now
	if t.n >= freeAttempts {
		t.until = now.Add(min(time.Second<<min(t.n-freeAttempts, 6), longestWait))
	}
}

func (a *attempts) wait(from string) time.Duration {
	a.mu.Lock()
	defer a.mu.Unlock()
	if t := a.from[from]; t != nil {
		return time.Until(t.until)
	}
	return 0
}

func (a *attempts) forget(from string) {
	a.mu.Lock()
	delete(a.from, from)
	a.mu.Unlock()
}

func tooMany(w http.ResponseWriter, wait time.Duration) {
	seconds := int(wait.Seconds()) + 1
	w.Header().Set("Retry-After", fmt.Sprint(seconds))
	writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": i18n.N(seconds, "Too many wrong passwords: wait %d second", "Too many wrong passwords: wait %d seconds", seconds)})
}
