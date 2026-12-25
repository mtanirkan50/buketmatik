package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const firefox = "Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0"

// device is a phone or PC on the home network: it keeps its cookie.
type device struct {
	h      http.Handler
	remote string
	host   string
	cookie *http.Cookie
}

func (d *device) send(method, target, body string, header map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://"+d.host+target, strings.NewReader(body))
	r.RemoteAddr = d.remote
	r.Header.Set("User-Agent", firefox)
	if method != http.MethodGet {
		r.Header.Set("Origin", "http://"+d.host)
		r.Header.Set("Sec-Fetch-Site", "same-origin")
	}
	for k, v := range header {
		if v == "" {
			r.Header.Del(k)
		} else {
			r.Header.Set(k, v)
		}
	}
	if d.cookie != nil {
		r.AddCookie(d.cookie)
	}
	w := httptest.NewRecorder()
	d.h.ServeHTTP(w, r)
	for _, c := range w.Result().Cookies() {
		if c.MaxAge < 0 {
			d.cookie = nil
		} else {
			d.cookie = c
		}
	}
	return w
}

func phone(h http.Handler) *device {
	return &device{h: h, remote: lan, host: "192.168.1.10:8088"}
}

func newTestGuard(t *testing.T) (*Guard, string) {
	t.Helper()
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if token, ok := r.Context().Value(tokenKey{}).(string); ok {
			io.WriteString(w, token)
			return
		}
		io.WriteString(w, "next")
	})
	file := filepath.Join(t.TempDir(), "web-password")
	g, err := NewGuard(next, file, nil)
	if err != nil {
		t.Fatal(err)
	}
	return g, file
}

func TestLoginPageTakesThePlaceOfThePage(t *testing.T) {
	g, file := newTestGuard(t)
	password, _ := os.ReadFile(file)
	p := phone(g)

	w := p.send("GET", "/", "", map[string]string{"Accept": "text/html,application/xhtml+xml"})
	if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), `id="password"`) {
		t.Fatalf("start page without a login: %d %.80s", w.Code, w.Body.String())
	}
	if w.Header().Get("WWW-Authenticate") != "" {
		t.Error("a browser must see the login page, not its own password prompt")
	}
	if strings.Contains(w.Body.String(), strings.TrimSpace(string(password))) {
		t.Fatal("the login page tells the password")
	}
	if csp := w.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Errorf("csp = %q", csp)
	}

	// The interface's own requests learn that they have to log in again.
	w = p.send("GET", "/api/state", "", nil)
	var answer struct{ Login bool }
	json.Unmarshal(w.Body.Bytes(), &answer)
	if w.Code != http.StatusUnauthorized || !answer.Login {
		t.Fatalf("api without a login: %d %s", w.Code, w.Body.String())
	}

	if w = p.send("POST", "/api/login", `{"password":"wrong"}`, nil); w.Code != http.StatusUnauthorized || p.cookie != nil {
		t.Fatalf("wrong password: %d", w.Code)
	}
	w = p.send("POST", "/api/login", `{"password":"`+strings.TrimSpace(string(password))+`"}`, nil)
	if w.Code != http.StatusOK || p.cookie == nil {
		t.Fatalf("login: %d %s", w.Code, w.Body.String())
	}
	if !p.cookie.HttpOnly || p.cookie.SameSite == http.SameSiteNoneMode {
		t.Errorf("cookie = %v", p.cookie)
	}
	for _, target := range []string{"/", "/api/state", "/api/system"} {
		if w = p.send("GET", target, "", nil); w.Body.String() != "next" {
			t.Errorf("%s with a session: %d %s", target, w.Code, w.Body.String())
		}
	}

	// The session outlives a restart of the service, not a logout.
	kept := *p.cookie
	again, err := NewGuard(g.next, file, nil)
	if err != nil {
		t.Fatal(err)
	}
	p.h = again
	if w = p.send("GET", "/api/state", "", nil); w.Code != http.StatusOK {
		t.Fatalf("after a restart: %d", w.Code)
	}
	if w = p.send("POST", "/api/logout", "", nil); w.Code != http.StatusOK || p.cookie != nil {
		t.Fatalf("logout: %d %v", w.Code, p.cookie)
	}
	if w = p.send("GET", "/api/state", "", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("after the logout: %d", w.Code)
	}

	// Nobody can make a session up or stretch one.
	for _, value := range []string{"", ".", "1.99999999999.x.y", strings.Replace(kept.Value, "1.", "1.9", 1), kept.Value + "x"} {
		p.cookie = &http.Cookie{Name: cookieName, Value: value}
		if w = p.send("GET", "/api/state", "", nil); w.Code != http.StatusUnauthorized {
			t.Errorf("forged session %q: %d", value, w.Code)
		}
	}
}

func TestLoginRefusesOtherSites(t *testing.T) {
	g, file := newTestGuard(t)
	password, _ := os.ReadFile(file)
	body := `{"password":"` + strings.TrimSpace(string(password)) + `"}`
	p := phone(g)
	for name, header := range map[string]map[string]string{
		"other origin":   {"Origin": "http://evil.example", "Sec-Fetch-Site": "cross-site"},
		"old browser":    {"Origin": "", "Sec-Fetch-Site": "", "Referer": "http://evil.example/x"},
		"hidden browser": {"Origin": "", "Sec-Fetch-Site": ""},
	} {
		if w := p.send("POST", "/api/login", body, header); w.Code != http.StatusForbidden {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	if w := p.send("POST", "/api/login", body, map[string]string{"Origin": "", "Sec-Fetch-Site": "", "Referer": "http://192.168.1.10:8088/"}); w.Code != http.StatusOK {
		t.Errorf("old browser on our own page: %d", w.Code)
	}
}

func TestGuessingIsSlowedDown(t *testing.T) {
	g, file := newTestGuard(t)
	password, _ := os.ReadFile(file)
	right := `{"password":"` + strings.TrimSpace(string(password)) + `"}`
	thief := phone(g)
	codes := map[int]int{}
	for range freeAttempts + 3 {
		codes[thief.send("POST", "/api/login", `{"password":"guess"}`, nil).Code]++
	}
	if codes[http.StatusUnauthorized] != freeAttempts || codes[http.StatusTooManyRequests] != 3 {
		t.Fatalf("answers = %v", codes)
	}
	if w := thief.send("POST", "/api/login", right, nil); w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" {
		t.Fatalf("right password while waiting: %d", w.Code)
	}
	owner := phone(g)
	owner.remote = "192.168.1.77:5000"
	if w := owner.send("POST", "/api/login", right, nil); w.Code != http.StatusOK {
		t.Fatalf("somebody else is locked out: %d", w.Code)
	}

	// The same for scripts with HTTP Basic, while a browser that remembers
	// an old password is led to the login page.
	h := guarded()
	for range freeAttempts {
		do(h, "GET", "/api/state", lan, withLogin(WebUser, "old"))
	}
	if w := do(h, "GET", "/api/state", lan, withLogin(WebUser, testPassword)); w.Code != http.StatusTooManyRequests {
		t.Fatalf("basic: %d", w.Code)
	}
	w := do(h, "GET", "/", lan, func(r *http.Request) {
		r.SetBasicAuth(WebUser, "old")
		r.Header.Set("User-Agent", firefox)
		r.Header.Set("Accept", "text/html")
	})
	if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), "<form") {
		t.Fatalf("browser with an old password: %d", w.Code)
	}
}

func TestQRCodeLogsInOnce(t *testing.T) {
	g, _ := newTestGuard(t)
	tv := func() string {
		return do(g, "GET", "/api/qr.png?login=1", "127.0.0.1:40000", nil).Body.String()
	}
	token := tv()
	if len(token) < 20 || token == tv() {
		t.Fatalf("token = %q", token)
	}
	// Only the receiver's own screen gets a code that logs in.
	if w := do(g, "GET", "/api/qr.png?login=1", lan, func(r *http.Request) { r.SetBasicAuth(WebUser, g.password) }); w.Body.String() != "next" {
		t.Fatalf("network got a login code: %s", w.Body.String())
	}
	p := phone(g)
	if w := p.send("GET", "/login", "", map[string]string{"Accept": "text/html"}); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "<form") {
		t.Fatalf("login page: %d", w.Code)
	}
	if w := p.send("POST", "/api/login", `{"token":"`+token+`"}`, nil); w.Code != http.StatusOK || p.cookie == nil {
		t.Fatalf("login by code: %d %s", w.Code, w.Body.String())
	}
	other := phone(g)
	if w := other.send("POST", "/api/login", `{"token":"`+token+`"}`, nil); w.Code != http.StatusUnauthorized || other.cookie != nil {
		t.Fatalf("the code worked twice: %d", w.Code)
	}
}

func TestReceiverIsTrustedOnlyByItsOwnName(t *testing.T) {
	h := guarded()
	from := func(method, target, host string, header map[string]string) int {
		return do(h, method, target, "127.0.0.1:40000", func(r *http.Request) {
			r.Host = host
			for k, v := range header {
				r.Header.Set(k, v)
			}
		}).Code
	}
	page := map[string]string{"User-Agent": firefox}
	cases := []struct {
		name, method, target, host string
		header                     map[string]string
		want                       int
	}{
		{"plugin reads", "GET", "/api/state", "127.0.0.1:8088", nil, 200},
		{"plugin changes", "POST", "/api/apply", "localhost:8088", nil, 200},
		{"player without a Host", "GET", "/stalker/s/1", "", nil, 200},
		// A foreign name that leads to 127.0.0.1 (DNS rebinding).
		{"rebound page reads", "GET", "/api/state", "evil.example:8088", page, 401},
		{"rebound page asks for the login", "GET", LoginPath, "evil.example:8088", page, 403},
		{"rebound page gets a stream", "GET", "/stalker/s/1", "evil.example:8088", page, 403},
		// HbbTV and web pages in a browser on the receiver.
		{"page changes something", "POST", "/api/apply", "127.0.0.1:8088", map[string]string{"User-Agent": firefox, "Origin": "http://hbbtv.example"}, 403},
		{"old page changes something", "POST", "/api/apply", "127.0.0.1:8088", page, 403},
		{"page without origin", "POST", LoginPath, "127.0.0.1:8088", page, 403},
		{"our interface on the receiver", "POST", "/api/apply", "127.0.0.1:8088", map[string]string{"User-Agent": firefox, "Origin": "http://127.0.0.1:8088"}, 200},
		// Restarting, updating and removing need the password even there.
		{"system without a login", "GET", "/api/system", "127.0.0.1:8088", nil, 401},
		{"system change without a login", "POST", "/api/system/uninstall", "127.0.0.1:8088", nil, 401},
	}
	for _, c := range cases {
		if got := from(c.method, c.target, c.host, c.header); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
	if w := do(h, "POST", "/api/system/restart", "127.0.0.1:40000", withLogin(WebUser, testPassword)); w.Code != http.StatusOK {
		t.Errorf("system with a login: %d", w.Code)
	}
	// The plugin's channel stays shut for the network, even with a login.
	if w := do(h, "POST", "/api/plugin/poll", lan, withLogin(WebUser, testPassword)); w.Code != http.StatusForbidden {
		t.Errorf("plugin channel from the network: %d", w.Code)
	}
}

func TestOwnPasswordStaysOffTheTV(t *testing.T) {
	g, file := newTestGuard(t)
	first, _ := os.ReadFile(file)
	p, other := phone(g), phone(g)
	for _, d := range []*device{p, other} {
		d.send("POST", "/api/login", `{"password":"`+strings.TrimSpace(string(first))+`"}`, nil)
	}
	if w := p.send("PUT", "/api/system/password", `{"new":"abc"}`, nil); w.Code != http.StatusBadRequest {
		t.Fatalf("short password: %d", w.Code)
	}
	if w := p.send("PUT", "/api/system/password", `{"new":" my own secret "}`, nil); w.Code != http.StatusOK {
		t.Fatalf("change: %d %s", w.Code, w.Body.String())
	}
	if saved, _ := os.ReadFile(file); strings.TrimSpace(string(saved)) != "my own secret" {
		t.Fatalf("saved = %q", saved)
	}
	if w := p.send("GET", "/api/state", "", nil); w.Code != http.StatusOK {
		t.Errorf("the device that changed it was logged out: %d", w.Code)
	}
	if w := other.send("GET", "/api/state", "", nil); w.Code != http.StatusUnauthorized {
		t.Errorf("another device kept its session: %d", w.Code)
	}
	tv := func(method string) map[string]any {
		var v map[string]any
		json.Unmarshal(do(g, method, LoginPath, "127.0.0.1:40000", nil).Body.Bytes(), &v)
		return v
	}
	if v := tv("GET"); v["own"] != true || v["password"] != nil {
		t.Fatalf("the TV shows an own password: %v", v)
	}
	// It stays the owner's after a restart, until the TV makes a new one.
	again, err := NewGuard(g.next, file, nil)
	if err != nil {
		t.Fatal(err)
	}
	g = again
	if v := tv("GET"); v["own"] != true {
		t.Fatalf("after a restart: %v", v)
	}
	v := tv("POST")
	fresh, _ := v["password"].(string)
	if v["own"] != false || len(fresh) != 12 {
		t.Fatalf("new password on the TV: %v", v)
	}
	p.h = g
	if w := p.send("GET", "/api/state", "", nil); w.Code != http.StatusUnauthorized {
		t.Errorf("old session after a new password: %d", w.Code)
	}
	if w := p.send("POST", "/api/login", `{"password":"`+fresh+`"}`, nil); w.Code != http.StatusOK {
		t.Errorf("login with the new password: %d", w.Code)
	}
	// And back to a random one from the web interface, shown there once.
	w := p.send("PUT", "/api/system/password", `{"random":true}`, nil)
	var out map[string]any
	json.Unmarshal(w.Body.Bytes(), &out)
	if shown, _ := out["password"].(string); w.Code != http.StatusOK || len(shown) != 12 || out["own"] != false {
		t.Fatalf("random password: %d %v", w.Code, out)
	}
}
