package app

import (
	"encoding/json"
	"io"
	"log"
	"path/filepath"
	"strings"
	"testing"

	"dreaminator/internal/stalker"
)

// The portal session token lets anyone act as this box on the portal; it
// must stay in the receiver's own state and never reach the interface.
func TestPortalTokenStaysOnTheReceiver(t *testing.T) {
	dir := t.TempDir()
	defaults := DefaultSettings()
	defaults.WebifURL = ""
	a, err := New(Config{
		DataDir:      filepath.Join(dir, "data"),
		E2Dir:        filepath.Join(dir, "enigma2"),
		EPGImportDir: filepath.Join(dir, "epgimport"),
		PublicURL:    "http://127.0.0.1:8088",
	}, defaults, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	const token = "SECRET-PORTAL-TOKEN"
	src := &Source{ID: "s1", Name: "portal", Type: "stalker", Server: "http://portal.example/c/",
		MAC: "00:1A:79:00:00:01", Stalker: &stalker.Session{Endpoint: "http://portal.example/portal.php", Token: token}}
	a.st.Sources = append(a.st.Sources, src)

	view, err := json.Marshal(a.View())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(view), token) {
		t.Fatalf("state view leaks the portal token: %s", view)
	}
	if a.st.Sources[0].Stalker == nil || a.st.Sources[0].Stalker.Token != token {
		t.Fatal("hiding the token from the view must not log the box out")
	}
}
