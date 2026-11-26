package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testPassword = "s3cretpass"

func guarded() http.Handler {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("next"))
	})
	return Protect(next, testPassword)
}

func do(h http.Handler, method, target, remote string, setup func(*http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, nil)
	r.RemoteAddr = remote
	if setup != nil {
		setup(r)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func withLogin(user, pass string) func(*http.Request) {
	return func(r *http.Request) { r.SetBasicAuth(user, pass) }
}

const lan = "192.168.1.50:51234"

func TestGuardTrustsTheReceiverItself(t *testing.T) {
	h := guarded()
	for _, remote := range []string{"127.0.0.1:40000", "[::1]:40000", "[::ffff:127.0.0.1]:40000"} {
		for _, target := range []string{"/api/state", "/stalker/src/ch1", "/epg.xml"} {
			if w := do(h, http.MethodGet, target, remote, nil); w.Code != http.StatusOK {
				t.Errorf("%s %s: status %d, want 200", remote, target, w.Code)
			}
		}
	}
}

func TestGuardTellsTheReceiverTheLogin(t *testing.T) {
	w := do(guarded(), http.MethodGet, LoginPath, "127.0.0.1:40000", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
	var got map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["user"] != WebUser || got["password"] != testPassword {
		t.Fatalf("login = %v", got)
	}
}

func TestGuardNeverTellsTheNetworkTheLogin(t *testing.T) {
	w := do(guarded(), http.MethodGet, LoginPath, lan, withLogin(WebUser, testPassword))
	if w.Code != http.StatusForbidden || strings.Contains(w.Body.String(), testPassword) {
		t.Fatalf("status %d body %q", w.Code, w.Body.String())
	}
}

func TestGuardAsksTheNetworkForThePassword(t *testing.T) {
	h := guarded()
	cases := []struct {
		name  string
		setup func(*http.Request)
	}{
		{"no login", nil},
		{"wrong password", withLogin(WebUser, "guess")},
		{"wrong user", withLogin("root", testPassword)},
		{"empty password", withLogin(WebUser, "")},
	}
	for _, c := range cases {
		w := do(h, http.MethodGet, "/api/state", lan, c.setup)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s: status %d, want 401", c.name, w.Code)
		}
		if !strings.HasPrefix(w.Header().Get("WWW-Authenticate"), "Basic ") {
			t.Errorf("%s: no Basic challenge", c.name)
		}
		if w.Body.String() == "next" {
			t.Errorf("%s: request reached the interface", c.name)
		}
	}
	if w := do(h, http.MethodGet, "/api/state", lan, withLogin(WebUser, testPassword)); w.Code != http.StatusOK {
		t.Fatalf("correct login: status %d", w.Code)
	}
}

func TestGuardKeepsStalkerLinksOnTheReceiver(t *testing.T) {
	h := guarded()
	for _, target := range []string{"/stalker/src/ch1", "/stalker", "//stalker/src/ch1", "/x/../stalker/src/ch1", "/%73talker/src/ch1"} {
		w := do(h, http.MethodGet, target, lan, withLogin(WebUser, testPassword))
		if w.Code != http.StatusForbidden {
			t.Errorf("%s: status %d, want 403", target, w.Code)
		}
	}
}

func TestGuardRefusesCrossSiteChanges(t *testing.T) {
	h := guarded()
	cases := []struct {
		name   string
		header map[string]string
		want   int
	}{
		{"own page", map[string]string{"Origin": "http://192.168.1.10:8088", "Sec-Fetch-Site": "same-origin"}, http.StatusOK},
		{"script without origin", nil, http.StatusOK},
		{"other site", map[string]string{"Origin": "http://evil.example"}, http.StatusForbidden},
		{"other site by fetch metadata", map[string]string{"Sec-Fetch-Site": "cross-site"}, http.StatusForbidden},
		{"sibling site", map[string]string{"Origin": "http://192.168.1.10:9000", "Sec-Fetch-Site": "same-site"}, http.StatusForbidden},
	}
	for _, c := range cases {
		w := do(h, http.MethodPost, "http://192.168.1.10:8088/api/apply", lan, func(r *http.Request) {
			r.SetBasicAuth(WebUser, testPassword)
			for k, v := range c.header {
				r.Header.Set(k, v)
			}
		})
		if w.Code != c.want {
			t.Errorf("%s: status %d, want %d", c.name, w.Code, c.want)
		}
	}
	// Reading stays possible from links and bookmarks.
	w := do(h, http.MethodGet, "http://192.168.1.10:8088/", lan, func(r *http.Request) {
		r.SetBasicAuth(WebUser, testPassword)
		r.Header.Set("Sec-Fetch-Site", "cross-site")
	})
	if w.Code != http.StatusOK {
		t.Fatalf("GET from a link: status %d", w.Code)
	}
}

func TestLoadOrCreatePassword(t *testing.T) {
	file := filepath.Join(t.TempDir(), "sub", "web-password")
	pw, err := LoadOrCreatePassword(file)
	if err != nil {
		t.Fatal(err)
	}
	if len(pw) != 12 || strings.Trim(pw, passwordAlphabet) != "" {
		t.Fatalf("password %q: want 12 characters from the alphabet", pw)
	}
	again, err := LoadOrCreatePassword(file)
	if err != nil || again != pw {
		t.Fatalf("second start: %q, %v; want the saved %q", again, err, pw)
	}

	// An emptied file gets a new password instead of an empty login.
	if err := os.WriteFile(file, []byte("  \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fresh, err := LoadOrCreatePassword(file)
	if err != nil || fresh == "" {
		t.Fatalf("empty file: %q, %v", fresh, err)
	}

	// A password the user wrote stays as written, minus the newline.
	if err := os.WriteFile(file, []byte("my own pass\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if own, _ := LoadOrCreatePassword(file); own != "my own pass" {
		t.Fatalf("own password = %q", own)
	}
}

func TestRandomPasswordsDiffer(t *testing.T) {
	seen := map[string]bool{}
	for range 50 {
		pw, err := randomPassword(12)
		if err != nil {
			t.Fatal(err)
		}
		if seen[pw] {
			t.Fatalf("repeated password %q", pw)
		}
		seen[pw] = true
	}
}
