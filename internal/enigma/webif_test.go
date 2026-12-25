package enigma

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// webInterface fakes the receiver's port 80: api answers /api/…, web answers
// /web/…; nil handlers answer 404 like a server without that page.
func webInterface(t *testing.T, api, web http.HandlerFunc) (*httptest.Server, *[]string) {
	t.Helper()
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		q := url.Values{}
		for k, v := range r.Form {
			if k != "sessionid" {
				q[k] = v
			}
		}
		calls = append(calls, r.Method+" "+r.URL.Path+"?"+q.Encode())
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
	if want := []string{"GET /api/servicelistreload?mode=2"}; strings.Join(*calls, " ") != strings.Join(want, " ") {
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
			if got := strings.Join(*calls, " "); got != "GET /api/servicelistreload?mode=2 POST /web/servicelistreload?mode=2" {
				t.Fatalf("calls = %s", got)
			}
			// The classic interface is remembered: no second question for /api/.
			*calls = nil
			if err := (WebIf{BaseURL: srv.URL}).ReloadBouquets(context.Background()); err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(*calls, " "); got != "POST /web/servicelistreload?mode=2" {
				t.Fatalf("second time: calls = %s", got)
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

// dreamOS fakes the DreamOS WebInterface: every /web/ page wants the session
// id of /web/session, and commands are refused as GET.
type dreamOS struct {
	standby  bool
	knows4   bool // newstate=4 (wake up)
	zapped   string
	sessions int
	restarts int
	plugins  int
	message  string
}

func (d *dreamOS) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	if r.URL.Path == "/web/session" {
		d.sessions++
		io.WriteString(w, "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<e2sessionid>abc123</e2sessionid>\n")
		return
	}
	if r.Form.Get("sessionid") != "abc123" || r.Header.Get("User-Agent") != userAgent {
		http.Error(w, "sessionid is missing, invalid or expired!", http.StatusPreconditionFailed)
		return
	}
	if r.Method == http.MethodGet && len(r.Form) > 0 {
		http.Error(w, "use POST", http.StatusMethodNotAllowed)
		return
	}
	state := func(ok bool, text string) {
		s := "False"
		if ok {
			s = "True"
		}
		io.WriteString(w, "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<e2simplexmlresult>\n\t<e2state>"+s+"</e2state>\n\t<e2statetext>"+text+"</e2statetext>\n</e2simplexmlresult>")
	}
	switch r.URL.Path {
	case "/web/servicelistreload":
		state(r.Form.Get("mode") == "2", "")
	case "/web/pluginlistread":
		d.plugins++
		state(true, "")
	case "/web/message":
		d.message = r.Form.Get("text")
		state(true, "")
	case "/web/powerstate":
		switch r.Form.Get("newstate") {
		case "4":
			if d.knows4 {
				d.standby = false
			}
		case "0":
			d.standby = !d.standby
		case "3":
			d.restarts++
		}
		s := "false"
		if d.standby {
			s = "true"
		}
		io.WriteString(w, "<e2powerstate>\n<e2instandby>\n\t\t"+s+"\n</e2instandby>\n</e2powerstate>")
	case "/web/getcurrent":
		io.WriteString(w, "<e2currentserviceinformation><e2service><e2servicename>TRT 1 HD</e2servicename></e2service></e2currentserviceinformation>")
	case "/web/timerlist":
		io.WriteString(w, "<e2timerlist><e2timer><e2state>0</e2state></e2timer><e2timer><e2state>2</e2state></e2timer></e2timerlist>")
	case "/web/getservices":
		io.WriteString(w, "<e2servicelist><e2service><e2servicereference>1:0:19:283D:3FB:1:C00000:0:0:0:</e2servicereference><e2servicename>Das Erste HD</e2servicename></e2service></e2servicelist>")
	case "/web/zap":
		if d.standby {
			state(false, "in standby")
			return
		}
		d.zapped = r.Form.Get("sRef")
		state(true, "")
	default:
		http.NotFound(w, r)
	}
}

func TestDreamOSWebInterface(t *testing.T) {
	defer func(d time.Duration) { wakePause = d }(wakePause)
	wakePause = time.Millisecond
	for _, knows4 := range []bool{true, false} {
		d := &dreamOS{standby: true, knows4: knows4}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/web/") {
				d.ServeHTTP(w, r)
				return
			}
			http.NotFound(w, r)
		}))
		defer srv.Close()
		w, ctx := WebIf{BaseURL: srv.URL}, context.Background()

		st, err := w.Status(ctx)
		if err != nil || !st.Standby || !st.Recording || st.Current != "TRT 1 HD" {
			t.Fatalf("status %+v %v", st, err)
		}
		if err := w.ReloadBouquets(ctx); err != nil {
			t.Fatal(err)
		}
		if err := w.Zap(ctx, "4097:0:1:1:1:1DE:0:0:0:0:http%3a//h/a%252Bb.ts:X"); err != nil || d.standby {
			t.Fatalf("zap from standby: %v, standby %v", err, d.standby)
		}
		if d.zapped != "4097:0:1:1:1:1DE:0:0:0:0:http%3a//h/a%252Bb.ts:X" {
			t.Fatalf("zapped to %q", d.zapped)
		}
		if names, err := w.Services(ctx, "userbouquet.x.tv"); err != nil || len(names) != 1 || names[0].Name != "Das Erste HD" {
			t.Fatalf("services %v %v", names, err)
		}
		if err := w.RestartGUI(ctx); err != nil || d.restarts != 1 {
			t.Fatalf("restart: %v, %d", err, d.restarts)
		}
		if err := w.ReloadPlugins(ctx); err != nil || d.plugins != 1 {
			t.Fatalf("plugins: %v, %d", err, d.plugins)
		}
		if err := w.Message(ctx, "Grüße & ü", 10); err != nil || d.message != "Grüße & ü" {
			t.Fatalf("message: %v, %q", err, d.message)
		}
		if d.sessions != 1 {
			t.Fatalf("%d sessions opened", d.sessions)
		}
		if k := w.Kind(ctx); k != "webinterface" {
			t.Fatalf("kind %q", k)
		}
	}
}

func TestOpenWebifCommands(t *testing.T) {
	var power, zapped string
	standby := "true"
	srv, _ := webInterface(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/statusinfo":
			io.WriteString(w, `{"inStandby": "`+standby+`", "isRecording": "false", "currservice_name": "ZDF"}`)
		case "/api/powerstate":
			power += r.URL.Query().Get("newstate")
			standby = "false"
			io.WriteString(w, `{"result": true, "instandby": false}`)
		case "/api/zap":
			zapped = r.URL.Query().Get("sRef")
			io.WriteString(w, `{"result": true}`)
		case "/api/pluginlistread", "/api/message":
			io.WriteString(w, `{"result": true, "message": "ok"}`)
		default:
			http.NotFound(w, r)
		}
	}, nil)
	w, ctx := WebIf{BaseURL: srv.URL}, context.Background()
	if st, err := w.Status(ctx); err != nil || !st.Standby || st.Recording || st.Current != "ZDF" {
		t.Fatalf("%+v %v", st, err)
	}
	if err := w.Zap(ctx, "1:0:1:0:0:0:0:0:0:0:http%3a//h/x:Y"); err != nil || zapped == "" || power != "4" {
		t.Fatalf("zap: %v, %q, power %q", err, zapped, power)
	}
	if err := w.RestartGUI(ctx); err != nil || power != "43" {
		t.Fatalf("restart: %v, power %q", err, power)
	}
	for _, err := range []error{w.ReloadPlugins(ctx), w.Message(ctx, "x", 5)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if k := w.Kind(ctx); k != "openwebif" {
		t.Fatalf("kind %q", k)
	}
	srv.Close()
	if k := w.Kind(ctx); k != "" {
		t.Fatalf("kind of a dead server %q", k)
	}
}

func TestWebIfDisabled(t *testing.T) {
	if err := (WebIf{}).ReloadBouquets(context.Background()); err == nil {
		t.Fatal("reload without an address")
	}
}
