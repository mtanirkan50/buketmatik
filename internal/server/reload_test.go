package server

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"buketmatik/internal/app"
)

// An image without OpenWebif: /api/apply leaves the reload to the plugin,
// whose watcher reads and acknowledges the request.
func TestReloadRequestRoutes(t *testing.T) {
	noWebif := httptest.NewServer(http.NotFoundHandler())
	defer noWebif.Close()
	dir := t.TempDir()
	defaults := app.DefaultSettings()
	defaults.WebifURL = noWebif.URL
	os.MkdirAll(filepath.Join(dir, "e2"), 0o755)
	a, err := app.New(app.Config{DataDir: filepath.Join(dir, "data"), E2Dir: filepath.Join(dir, "e2"), EPGImportDir: filepath.Join(dir, "epg")},
		defaults, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Wait()
	h := Protect(New(a, fstest.MapFS{}), "secret")
	call := func(method, path, body string) (int, map[string]any) {
		t.Helper()
		req := httptest.NewRequest(method, path, bytes.NewReader([]byte(body)))
		req.RemoteAddr = "127.0.0.1:40000" // the plugin on the receiver itself
		req.Host = "127.0.0.1:8088"
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		var out map[string]any
		json.Unmarshal(rr.Body.Bytes(), &out)
		return rr.Code, out
	}
	if code, out := call("GET", "/api/reload-request", ""); code != 200 || out["pending"] != float64(0) {
		t.Fatalf("idle: %d %v", code, out)
	}
	if code, out := call("POST", "/api/apply", ""); code != 200 {
		t.Fatalf("apply: %d %v", code, out)
	}
	_, out := call("GET", "/api/reload-request", "")
	pending, _ := out["pending"].(float64)
	if pending == 0 {
		t.Fatalf("no reload request after apply: %v", out)
	}
	if code, out := call("POST", "/api/reload-request", `{"done": `+jsonNumber(pending)+`}`); code != 200 || out["pending"] != float64(0) {
		t.Fatalf("acknowledge: %d %v", code, out)
	}
	if code, _ := call("POST", "/api/reload-request", `not json`); code != 400 {
		t.Fatalf("invalid acknowledgement: %d", code)
	}

	// From the network the route needs the password like the rest of the API.
	req := httptest.NewRequest("GET", "/api/reload-request", nil)
	req.RemoteAddr = "192.168.1.20:40000"
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("network request without password: %d", rr.Code)
	}
}

func jsonNumber(f float64) string {
	b, _ := json.Marshal(f)
	return string(b)
}
