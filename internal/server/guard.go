package server

import (
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// WebUser is the fixed user name of the web interface's HTTP Basic login.
const WebUser = "admin"

// LoginPath answers the receiver itself with the web login, so the Enigma2
// plugin can show it on the TV next to the address and the QR code.
const LoginPath = "/api/web-login"

// Protect puts the web interface behind a password without changing what the
// receiver itself may do:
//
//   - requests from the receiver (127.0.0.1, ::1) pass as before: the Enigma2
//     plugin, EPGImport and the stream player following a bouquet entry;
//   - /stalker/ links are resolved for the receiver only, because each one
//     hands out a playable address of the subscription;
//   - everything else from the network needs the password (HTTP Basic, user
//     "admin"), and changes must come from the interface's own pages.
func Protect(next http.Handler, password string) http.Handler {
	return &guard{next: next, password: password}
}

type guard struct {
	next     http.Handler
	password string
}

func (g *guard) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	clean := path.Clean("/" + r.URL.Path)
	if isLoopback(r.RemoteAddr) {
		if clean == LoginPath && r.Method == http.MethodGet {
			writeJSON(w, http.StatusOK, map[string]string{"user": WebUser, "password": g.password})
			return
		}
		g.next.ServeHTTP(w, r)
		return
	}
	if clean == "/stalker" || strings.HasPrefix(clean, "/stalker/") || clean == LoginPath {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	user, pass, ok := r.BasicAuth()
	if !ok || !equal(user, WebUser) || !equal(pass, g.password) {
		w.Header().Set("WWW-Authenticate", `Basic realm="BuketMatik", charset="UTF-8"`)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if !sameOrigin(r) {
		http.Error(w, "cross-site request refused", http.StatusForbidden)
		return
	}
	w.Header().Set("X-Frame-Options", "DENY")
	g.next.ServeHTTP(w, r)
}

func equal(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func isLoopback(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

// sameOrigin refuses state-changing requests that another site's page makes
// with the browser's cached login (cross-site request forgery). The tablet
// interface itself always sends its own origin.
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
		return true // not a browser page (curl, scripts): the password was enough
	}
	u, err := url.Parse(origin)
	return err == nil && strings.EqualFold(u.Host, r.Host)
}

// readableLetters make up the web password; they leave out look-alikes (0/o, 1/l/i) for reading off a TV.
const readableLetters = "abcdefghjkmnpqrstuvwxyz23456789"

// LoadOrCreatePassword reads the web password from file, creating a random
// one (readable only by root) on first start or when the file is empty.
func LoadOrCreatePassword(file string) (string, error) {
	b, err := os.ReadFile(file)
	if err == nil {
		if pw := strings.TrimSpace(string(b)); pw != "" {
			return pw, nil
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	pw, err := randomPassword(12)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(file, []byte(pw+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("web password: %w", err)
	}
	return pw, nil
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
