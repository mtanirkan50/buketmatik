package server

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"html/template"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"buketmatik/internal/i18n"
)

// Sessions are cookies signed with a key that never leaves the receiver, so
// they survive restarts and updates without being stored. The password is
// part of the signature: a new one ends every session.

const (
	cookieName = "buketmatik"
	sessionAge = 90 * 24 * time.Hour
	tokenAge   = 10 * time.Minute
)

// loadOrCreateKey reads the key, or makes one. Where it cannot be saved (the
// flash is full), sessions end with the next start of the service.
func loadOrCreateKey(file string) []byte {
	if b, err := os.ReadFile(file); err == nil {
		if key, err := hex.DecodeString(strings.TrimSpace(string(b))); err == nil && len(key) >= 32 {
			return key
		}
	}
	key := make([]byte, 32)
	rand.Read(key)
	os.MkdirAll(filepath.Dir(file), 0o755)
	writeSecret(file, []byte(hex.EncodeToString(key)+"\n"))
	return key
}

func (g *Guard) sign(payload string) string {
	g.mu.RLock()
	defer g.mu.RUnlock()
	m := hmac.New(sha256.New, g.key)
	m.Write([]byte(payload + "\x00" + g.password))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func (g *Guard) newSession() string {
	nonce := make([]byte, 9)
	rand.Read(nonce)
	payload := "1." + strconv.FormatInt(time.Now().Add(sessionAge).Unix(), 10) + "." + base64.RawURLEncoding.EncodeToString(nonce)
	return payload + "." + g.sign(payload)
}

// sessionLeft is how long the request's session is still good, 0 when there
// is none. Receivers without a clock battery start in 1970 or 2000: a session
// that seems to last longer than one can is valid, not a mistake.
func (g *Guard) sessionLeft(r *http.Request) time.Duration {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return 0
	}
	i := strings.LastIndexByte(c.Value, '.')
	if i < 0 || !hmac.Equal([]byte(c.Value[i+1:]), []byte(g.sign(c.Value[:i]))) {
		return 0
	}
	f := strings.Split(c.Value[:i], ".")
	if len(f) != 3 || f[0] != "1" {
		return 0
	}
	until, err := strconv.ParseInt(f[1], 10, 64)
	if err != nil {
		return 0
	}
	return max(time.Until(time.Unix(until, 0)), 0)
}

// cookie holds a session; the interface has no https, so it cannot be
// marked "Secure".
func (g *Guard) cookie(value string, age time.Duration) *http.Cookie {
	c := &http.Cookie{Name: cookieName, Value: value, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: int(age.Seconds())}
	if age < 0 {
		c.MaxAge = -1
	}
	return c
}

// login takes the password, or the one-time token of the TV's QR code.
func (g *Guard) login(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !sameOrigin(r) {
		http.Error(w, "cross-site request refused", http.StatusForbidden)
		return
	}
	var body struct {
		Password string `json:"password"`
		Token    string `json:"token"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	from := "login " + remoteHost(r.RemoteAddr)
	if wait := g.fails.wait(from); wait > 0 {
		tooMany(w, wait)
		return
	}
	switch {
	case body.Token != "" && g.tokens.take(body.Token):
	case body.Token == "" && g.good(WebUser, strings.TrimSpace(body.Password)):
	default:
		g.fails.count(from)
		text := i18n.T("Wrong password")
		if body.Token != "" {
			text = i18n.T("This QR code has expired: scan it on the TV again")
		}
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": text})
		return
	}
	g.fails.forget(from)
	http.SetCookie(w, g.cookie(g.newSession(), sessionAge))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// tokens are handed to the TV's QR code: whoever sees the TV may log in,
// once, for some minutes.
type tokens struct {
	mu    sync.Mutex
	until map[string]time.Time
}

type tokenKey struct{} // request context: the token for the QR code

func (t *tokens) issue() string {
	b := make([]byte, 15)
	rand.Read(b)
	token := base64.RawURLEncoding.EncodeToString(b)
	t.mu.Lock()
	defer t.mu.Unlock()
	now := time.Now()
	for k, until := range t.until {
		if now.After(until) {
			delete(t.until, k)
		}
	}
	if t.until == nil || len(t.until) > 100 {
		t.until = map[string]time.Time{}
	}
	t.until[token] = now.Add(tokenAge)
	return token
}

func (t *tokens) take(token string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	until, ok := t.until[token]
	delete(t.until, token)
	return ok && time.Now().Before(until)
}

// loginPage stands alone: nothing of the interface is given out before the
// login, so it brings its own small style and script. The script works in
// browsers that are too old for the interface.
func (g *Guard) loginPage(w http.ResponseWriter, r *http.Request, status int) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; form-action 'none'; base-uri 'none'; frame-ancestors 'none'")
	w.WriteHeader(status)
	if r.Method == http.MethodHead {
		return
	}
	g.mu.RLock()
	own := g.own
	g.mu.RUnlock()
	hint := i18n.T("The password is on the TV: Menu → Plugins → BuketMatik, then the Menu key. The QR code there logs in without typing.")
	if own {
		hint = i18n.T("Forgotten? The QR code on the TV logs in without the password: Menu → Plugins → BuketMatik, then the Menu key.")
	}
	loginTemplate.Execute(w, map[string]any{
		"In":   g.sessionLeft(r) > 0,
		"Lang": i18n.Lang(), "Title": i18n.T("Log in"), "Label": i18n.T("Password"), "Button": i18n.T("Log in"),
		"Hint": hint, "Offline": i18n.T("The receiver does not answer"), "Working": i18n.T("Logging in…"),
	})
}

var loginTemplate = template.Must(template.New("login").Parse(`<!doctype html>
<html lang="{{.Lang}}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">
<title>BuketMatik</title>
<link rel="icon" href="/icon.svg" type="image/svg+xml">
<style>
:root { --bg: #f5f6fa; --card: #ffffff; --text: #161827; --muted: #646a80; --border: #d5d9e6; --bad: #c8362e; }
@media (prefers-color-scheme: dark) { :root { --bg: #0f1117; --card: #171a23; --text: #ecedf3; --muted: #9a9fb4; --border: #333949; --bad: #f06d64; } }
* { box-sizing: border-box; }
body { margin: 0; min-height: 100vh; display: flex; align-items: center; justify-content: center; padding: 16px; background: #f5f6fa; background: var(--bg);
  color: #161827; color: var(--text); font: 17px/1.45 system-ui, -apple-system, "Segoe UI", Roboto, sans-serif; }
form { width: 100%; max-width: 380px; padding: 28px; border-radius: 20px; background: #ffffff; background: var(--card); box-shadow: 0 12px 32px rgba(30, 27, 75, .14); text-align: center; }
img { width: 64px; height: 64px; }
h1 { margin: 12px 0 20px; font-size: 24px; }
label { display: block; margin-bottom: 6px; text-align: left; font-size: 15px; font-weight: 600; }
input { width: 100%; height: 52px; padding: 0 14px; border: 1px solid #d5d9e6; border: 1px solid var(--border); border-radius: 12px; background: transparent; color: inherit; font: inherit; }
button { width: 100%; height: 52px; margin-top: 14px; border: 0; border-radius: 12px; background: #5146e5; background: linear-gradient(135deg, #4f46e5, #9333ea); color: #fff; font: inherit; font-weight: 700; cursor: pointer; }
button:disabled { opacity: .6; }
#error { min-height: 24px; margin: 12px 0 0; color: #c8362e; color: var(--bad); }
.hint { margin: 8px 0 0; color: #646a80; color: var(--muted); font-size: 14px; }
</style>
</head>
<body>
<form id="form" autocomplete="on">
  <img src="/icon.svg" alt="">
  <h1>BuketMatik</h1>
  <input type="text" name="username" value="admin" autocomplete="username" hidden>
  <label for="password">{{.Label}}</label>
  <input id="password" name="password" type="password" autocomplete="current-password" autocapitalize="off" spellcheck="false" autofocus>
  <button id="go" type="submit">{{.Button}}</button>
  <p id="error" role="alert"></p>
  <p class="hint">{{.Hint}}</p>
</form>
<script>
(function () {
  var form = document.getElementById('form'), field = document.getElementById('password');
  var button = document.getElementById('go'), error = document.getElementById('error');
  // /login#/system leads back to that page, /login#<token> comes from the QR code.
  var page = location.hash.charAt(1) === '/' ? location.hash : '';
  function send(body) {
    button.disabled = true;
    error.textContent = '';
    button.textContent = {{.Working}};
    var x = new XMLHttpRequest();
    x.open('POST', '/api/login');
    x.setRequestHeader('Content-Type', 'application/json');
    x.onreadystatechange = function () {
      if (x.readyState !== 4) return;
      if (x.status === 200) {
        if (location.pathname === '/login') location.replace('/' + page); else location.reload();
        return;
      }
      button.disabled = false;
      button.textContent = {{.Button}};
      var text = '';
      try { text = JSON.parse(x.responseText).error; } catch (e) { /* no answer */ }
      error.textContent = text || {{.Offline}};
      field.focus();
    };
    x.send(JSON.stringify(body));
  }
  form.onsubmit = function (e) {
    if (e && e.preventDefault) e.preventDefault();
    send({ password: field.value });
    return false;
  };
  if (location.pathname === '/login' && {{.In}}) {
    location.replace('/' + page); // logged in already
  } else if (location.pathname === '/login' && !page && location.hash.length > 10) {
    var token = location.hash.slice(1);
    if (window.history && history.replaceState) history.replaceState(null, '', '/login');
    send({ token: token });
  }
})();
</script>
</body>
</html>
`))
