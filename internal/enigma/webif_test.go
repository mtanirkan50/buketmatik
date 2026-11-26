package enigma

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// webInterface fakes the receiver's port 80: api answers /api/…, web answers
// /web/…; nil handlers answer 404 like a server without that page.
func webInterface(t *testing.T, api, web http.HandlerFunc) (*httptest.Server, *[]string) {
	t.Helper()
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.URL.Path+"?"+r.URL.RawQuery)
		switch {
		case strings.HasPrefix(r.URL.Path, "/api/") && api != nil:
			api(w, r)
		case strings.HasPrefix(r.URL.Path, "/web/") && web != nil:
			web(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

func answer(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, body) }
}

const webOK = `<?xml version="1.0" encoding="UTF-8"?>
<e2simplexmlresult>
	<e2state>True</e2state>
	<e2statetext>reloading done</e2statetext>
</e2simplexmlresult>`

func TestReloadBouquetsUsesOpenWebifFirst(t *testing.T) {
	srv, calls := webInterface(t, answer(`{"result": true, "message": "reloaded"}`), answer(webOK))
	if err := (WebIf{BaseURL: srv.URL}).ReloadBouquets(context.Background()); err != nil {
		t.Fatal(err)
	}
	if want := []string{"/api/servicelistreload?mode=2"}; strings.Join(*calls, " ") != strings.Join(want, " ") {
		t.Fatalf("calls = %v, want %v", *calls, want)
	}
}

// DreamOS and older images only have the classic WebInterface: /api/ is
// missing (404) or answers an HTML page, /web/ reloads.
func TestReloadBouquetsFallsBackToWebInterface(t *testing.T) {
	for name, api := range map[string]http.HandlerFunc{
		"404":  nil,
		"html": answer("<html><body>No such resource</body></html>"),
	} {
		t.Run(name, func(t *testing.T) {
			srv, calls := webInterface(t, api, answer(webOK))
			if err := (WebIf{BaseURL: srv.URL}).ReloadBouquets(context.Background()); err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(*calls, " "); got != "/api/servicelistreload?mode=2 /web/servicelistreload?mode=2" {
				t.Fatalf("calls = %s", got)
			}
		})
	}
}

func TestReloadBouquetsWebInterfaceFailure(t *testing.T) {
	srv, _ := webInterface(t, nil, answer(`<?xml version="1.0"?><e2simplexmlresult><e2state>False</e2state><e2statetext>no lamedb</e2statetext></e2simplexmlresult>`))
	err := (WebIf{BaseURL: srv.URL}).ReloadBouquets(context.Background())
	if err == nil || !strings.Contains(err.Error(), "no lamedb") {
		t.Fatalf("error = %v", err)
	}
	srv, _ = webInterface(t, nil, nil)
	if err := (WebIf{BaseURL: srv.URL}).ReloadBouquets(context.Background()); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("no web interface at all: error = %v", err)
	}
	srv, _ = webInterface(t, nil, answer("not xml"))
	if err := (WebIf{BaseURL: srv.URL}).ReloadBouquets(context.Background()); err == nil {
		t.Fatal("a page that is not the WebInterface's answer counted as a reload")
	}
}

// A refusal of OpenWebif itself is final: the /web/ path would only ask the
// same server again (the plugin takes over, see app.reloadLists).
func TestReloadBouquetsDoesNotRetryOpenWebifRefusals(t *testing.T) {
	for name, api := range map[string]http.HandlerFunc{
		"password": func(w http.ResponseWriter, r *http.Request) { http.Error(w, "login", http.StatusUnauthorized) },
		"result":   answer(`{"result": false, "message": "busy"}`),
		"error":    func(w http.ResponseWriter, r *http.Request) { http.Error(w, "boom", http.StatusInternalServerError) },
	} {
		t.Run(name, func(t *testing.T) {
			srv, calls := webInterface(t, api, answer(webOK))
			if err := (WebIf{BaseURL: srv.URL}).ReloadBouquets(context.Background()); err == nil {
				t.Fatal("refusal counted as a reload")
			}
			if len(*calls) != 1 {
				t.Fatalf("calls = %v", *calls)
			}
		})
	}
}

func TestWebIfDisabled(t *testing.T) {
	if err := (WebIf{}).ReloadBouquets(context.Background()); err == nil {
		t.Fatal("reload without an address")
	}
}
