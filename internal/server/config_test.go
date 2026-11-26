package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"buketmatik/internal/app"
	"buketmatik/internal/i18n"
)

// httptestRecorder makes a request and keeps the whole response, headers
// included (th.do keeps only JSON bodies).
func httptestRecorder(th *tmdbHarness, method, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	th.h.ServeHTTP(w, httptest.NewRequest(method, path, nil))
	return w
}

func newConfigHarness(t *testing.T) *tmdbHarness {
	t.Helper()
	dir := t.TempDir()
	cfg := app.Config{DataDir: filepath.Join(dir, "data"), E2Dir: filepath.Join(dir, "e2"), EPGImportDir: filepath.Join(dir, "epg"),
		ConfigFile: filepath.Join(dir, "data", "config.xml")}
	th := &tmdbHarness{t: t, cfg: cfg, logs: &lockedBuffer{}}
	th.start()
	t.Cleanup(th.app.Wait)
	return th
}

// The language picked in Settings reaches config.xml and /api/lang; an
// unknown one is refused.
func TestLanguageRoute(t *testing.T) {
	th := newConfigHarness(t)
	defer i18n.SetOverride("")
	if code, res := th.do("PUT", "/api/language", map[string]string{"language": "de"}); code != http.StatusOK || res["override"] != "de" || res["lang"] != "de" {
		t.Fatalf("%d %v", code, res)
	}
	if _, res := th.do("GET", "/api/lang", nil); res["override"] != "de" {
		t.Fatalf("/api/lang %v", res)
	}
	if data, _ := os.ReadFile(th.cfg.ConfigFile); !strings.Contains(string(data), "<language>de</language>") {
		t.Fatalf("config.xml: %s", data)
	}
	if code, _ := th.do("PUT", "/api/language", map[string]string{"language": "xx"}); code != http.StatusBadRequest {
		t.Fatalf("unknown language: %d", code)
	}
	if _, res := th.do("PUT", "/api/language", map[string]string{"language": "auto"}); res["override"] != "" {
		t.Fatalf("auto: %v", res)
	}
}

// Import refuses a broken file; export downloads the receiver's setup.
func TestImportExportRoutes(t *testing.T) {
	th := newConfigHarness(t)
	if code, res := th.do("POST", "/api/config", "<config><streamtype>9</streamtype></config>"); code != http.StatusBadRequest || res["error"] == nil {
		t.Fatalf("broken file: %d %v", code, res)
	}
	if code, _ := th.do("POST", "/api/config", "<config><streamtype>5002</streamtype></config>"); code != http.StatusOK {
		t.Fatalf("import: %d", code)
	}
	w := httptestRecorder(th, "GET", "/api/config/export")
	if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Disposition"), "buketmatik-config.xml") ||
		!strings.Contains(w.Body.String(), "<streamtype>5002</streamtype>") {
		t.Fatalf("export: %d %q\n%s", w.Code, w.Header().Get("Content-Disposition"), w.Body.String())
	}
}
