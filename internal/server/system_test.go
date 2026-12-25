package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"buketmatik/internal/app"
)

const threeChannels = `#EXTM3U
#EXTINF:-1 group-title="News",One
http://h/1.ts
#EXTINF:-1 group-title="News",Two
http://h/2.ts
#EXTINF:-1 group-title="Sport",Three
http://h/3.ts
`

// newSystemHarness has one playlist with two groups.
func newSystemHarness(t *testing.T) (*tmdbHarness, *app.Source) {
	t.Helper()
	th := newConfigHarness(t)
	src, err := th.app.AddUploadedSource("TV", "", "tv.m3u", strings.NewReader(threeChannels))
	if err != nil {
		t.Fatal(err)
	}
	return th, src
}

func names(v any) string {
	var out []string
	for _, i := range v.([]any) {
		out = append(out, i.(map[string]any)["name"].(string))
	}
	return strings.Join(out, ",")
}

// Lists are filled on the receiver: a page need not send thousands of
// channels back to it, nor get them all at once.
func TestListsFromGroupsAndCopies(t *testing.T) {
	th, src := newSystemHarness(t)
	group := map[string]string{"source": src.ID, "name": "News"}
	code, list := th.do("POST", "/api/bouquets", map[string]any{"name": "News", "group": group})
	if code != http.StatusOK {
		t.Fatalf("list of a group: %d %v", code, list)
	}
	code, dup := th.do("POST", "/api/bouquets", map[string]any{"name": "Copy", "from": list["id"]})
	if code != http.StatusOK {
		t.Fatalf("copy: %d %v", code, dup)
	}
	id := dup["id"].(string)
	th.do("POST", "/api/bouquets/"+id+"/channels", map[string]any{"group": map[string]string{"source": src.ID, "name": "Sport"}})
	if _, page := th.do("GET", "/api/bouquets/"+id+"/channels?offset=1&limit=1", nil); page["total"] != 3.0 || names(page["items"]) != "Two" {
		t.Fatalf("page of the copy: %v", page)
	}
	if _, page := th.do("GET", "/api/bouquets/"+list["id"].(string)+"/channels", nil); names(page["items"]) != "One,Two" {
		t.Fatalf("the original changed: %v", page)
	}
	if _, page := th.do("GET", "/api/channels?source="+src.ID+"&offset=2&limit=5", nil); page["total"] != 3.0 || names(page["items"]) != "Three" {
		t.Fatalf("channels: %v", page)
	}
	if code, _ := th.do("POST", "/api/bouquets", map[string]any{"name": "Copy", "from": "nope"}); code != http.StatusNotFound {
		t.Fatalf("copy of nothing: %d", code)
	}

	order := func() string {
		_, page := th.do("GET", "/api/bouquets/"+id+"/channels", nil)
		return names(page["items"])
	}
	_, page := th.do("GET", "/api/bouquets/"+id+"/channels", nil)
	c := page["items"].([]any)
	th.do("PUT", "/api/bouquets/"+id, map[string]any{"channels": []any{c[2], c[0], c[1]}})
	if got := order(); got != "Three,One,Two" {
		t.Fatalf("order by hand: %s", got)
	}
	if code, v := th.do("POST", "/api/bouquets/"+id+"/sort", map[string]any{}); code != http.StatusOK || order() != "One,Two,Three" {
		t.Fatalf("order of the playlist: %d %v, %s", code, v, order())
	}
}

func TestStateIsSentOnlyWhenItChanged(t *testing.T) {
	th, _ := newSystemHarness(t)
	get := func(tag string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/api/state", nil)
		r.Header.Set("If-None-Match", tag)
		w := httptest.NewRecorder()
		th.h.ServeHTTP(w, r)
		return w
	}
	first := get("")
	tag := first.Header().Get("ETag")
	if first.Code != http.StatusOK || tag == "" {
		t.Fatalf("%d %q", first.Code, tag)
	}
	if again := get(tag); again.Code != http.StatusNotModified || again.Body.Len() != 0 {
		t.Fatalf("unchanged: %d, %d bytes", again.Code, again.Body.Len())
	}
	th.do("POST", "/api/bouquets", map[string]any{"name": "New"})
	if changed := get(tag); changed.Code != http.StatusOK || !strings.Contains(changed.Body.String(), `"New"`) {
		t.Fatalf("changed: %d", changed.Code)
	}
}

// A page from before an update knows fewer settings: what it leaves out
// stays as it is.
func TestSettingsLeftOutStay(t *testing.T) {
	th := newConfigHarness(t)
	th.do("PUT", "/api/settings", map[string]any{"epgDays": 7, "autoUpdate": "install", "picons": false})
	th.do("PUT", "/api/settings", map[string]any{"serviceType": 5002})
	_, state := th.do("GET", "/api/state", nil)
	s := state["settings"].(map[string]any)
	if s["epgDays"] != 7.0 || s["autoUpdate"] != "install" || s["picons"] != false || s["serviceType"] != 5002.0 || s["refreshHour"] != 4.0 {
		t.Fatalf("settings %v", s)
	}
}

func TestSystemRoutes(t *testing.T) {
	th, _ := newSystemHarness(t)
	code, sys := th.do("GET", "/api/system", nil)
	if code != http.StatusOK {
		t.Fatalf("%d %v", code, sys)
	}
	for _, part := range []string{"service", "receiver", "software", "memory", "storage", "tv", "clock", "refresh", "guide", "helpers"} {
		if sys[part] == nil {
			t.Errorf("the System page lacks %q", part)
		}
	}
	if _, v := th.do("GET", "/api/system/update", nil); v["mode"] != "notify" || v["available"] != false {
		t.Errorf("update: %v", v)
	}
	if _, v := th.do("GET", "/api/system/packages", nil); len(v["items"].([]any)) != 2 {
		t.Errorf("packages: %v", v)
	}
	if code, _ := th.do("POST", "/api/system/packages/rm%20-rf/install", nil); code != http.StatusNotFound {
		t.Errorf("a package that is not on the list: %d", code)
	}
	if code, v := th.do("POST", "/api/system/tv", map[string]string{"action": "format"}); code != http.StatusNotFound {
		t.Errorf("unknown action: %d %v", code, v)
	}
	if code, v := th.do("PUT", "/api/system/port", map[string]int{"port": 80}); code != http.StatusBadRequest || v["error"] == nil {
		t.Errorf("a port of the web server: %d %v", code, v)
	}
	// Here nothing can start the service again, so nothing may stop it.
	if code, v := th.do("POST", "/api/system/restart", nil); code != http.StatusBadRequest || v["error"] == nil {
		t.Errorf("restart: %d %v", code, v)
	}
	if code, v := th.do("POST", "/api/system/reset", map[string]bool{}); code != http.StatusBadRequest {
		t.Errorf("reset of nothing: %d %v", code, v)
	}
}

func TestBackupTravelsToAnotherReceiver(t *testing.T) {
	th, _ := newSystemHarness(t)
	th.do("POST", "/api/bouquets", map[string]any{"name": "Evening"})
	w := httptestRecorder(th, "GET", "/api/system/backup")
	if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Disposition"), "buketmatik-backup-") {
		t.Fatalf("backup: %d %q", w.Code, w.Header().Get("Content-Disposition"))
	}
	backup := w.Body.Bytes()
	if _, err := zip.NewReader(bytes.NewReader(backup), int64(len(backup))); err != nil {
		t.Fatal(err)
	}

	restore := func(th *tmdbHarness, file []byte) (int, string) {
		var form bytes.Buffer
		mw := multipart.NewWriter(&form)
		part, _ := mw.CreateFormFile("file", "backup.zip")
		part.Write(file)
		mw.Close()
		r := httptest.NewRequest("POST", "/api/system/restore", &form)
		r.Header.Set("Content-Type", mw.FormDataContentType())
		w := httptest.NewRecorder()
		th.h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	other := newConfigHarness(t)
	if code, text := restore(other, []byte("not a backup")); code != http.StatusBadRequest {
		t.Fatalf("a broken file: %d %s", code, text)
	}
	if code, text := restore(other, backup); code != http.StatusOK {
		t.Fatalf("restore: %d %s", code, text)
	}
	other.start() // as the service does by itself after the answer
	t.Cleanup(other.app.Wait)
	_, state := other.do("GET", "/api/state", nil)
	if !strings.Contains(names(state["bouquets"]), "Evening") || names(state["sources"]) != "TV" {
		t.Fatalf("lists %v, playlists %v", names(state["bouquets"]), names(state["sources"]))
	}
}

func TestDiagnosticsAndLogDownload(t *testing.T) {
	th, _ := newSystemHarness(t)
	w := httptestRecorder(th, "GET", "/api/system/diagnostics")
	body, _ := io.ReadAll(w.Body)
	z, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil || len(z.File) < 3 {
		t.Fatalf("diagnostics: %v", err)
	}
	if w = httptestRecorder(th, "GET", "/api/system/log/download"); w.Code != http.StatusOK || !strings.HasSuffix(w.Header().Get("Content-Disposition"), `.log"`) {
		t.Fatalf("log: %d %q", w.Code, w.Header().Get("Content-Disposition"))
	}
	if code, v := th.do("GET", "/api/system/log?after=0", nil); code != http.StatusOK || v["lines"] == nil || v["next"] == nil {
		t.Fatalf("log lines: %d %v", code, v)
	}
}

// What the plugin on the TV asks for and reports.
func TestPluginPollRoute(t *testing.T) {
	th, _ := newSystemHarness(t)
	_, v := th.do("POST", "/api/plugin/poll", map[string]any{"status": map[string]any{"standby": true}})
	if v["needInfo"] != true || v["interval"].(float64) < 1000 || v["commands"] == nil {
		t.Fatalf("first question: %v", v)
	}
	info := map[string]any{"version": "1.0.1", "python": "3.12", "image": "OpenPLi", "commands": []string{"zap", "message"}}
	th.do("POST", "/api/plugin/poll", map[string]any{"info": info})
	_, sys := th.do("GET", "/api/system", nil)
	tv := sys["tv"].(map[string]any)
	if tv["plugin"] != true || tv["pluginVersion"] != "1.0.1" || sys["software"].(map[string]any)["python"] != "3.12" {
		t.Fatalf("after the report: %v %v", tv, sys["software"])
	}
	_, box := th.do("GET", "/api/box", nil)
	if box["ok"] != true {
		t.Fatalf("the plugin answers for the receiver: %v", box)
	}
}

// The web interface names a channel by its id in the playlist, to show its
// programme and to play it on the TV.
func TestChannelProgrammeAndPlayRoutes(t *testing.T) {
	th, src := newSystemHarness(t)
	id := th.app.Channels(src.ID, "", "", 0, 0).Items[0].ID
	programme := "/api/catalog/" + src.ID + "/epg?day=0&tz=60&channel="
	if code, v := th.do("GET", programme+id, nil); code != http.StatusOK || v["days"] == nil || v["programmes"] == nil {
		t.Fatalf("programme: %d %v", code, v)
	}
	if code, v := th.do("GET", programme+"unknown", nil); code == http.StatusOK {
		t.Fatalf("programme of no channel: %v", v)
	}
	for _, body := range []any{"{bad", map[string]any{}, map[string]any{"source": src.ID}, map[string]any{"channel": id}} {
		if code, v := th.do("POST", "/api/tv/play", body); code != http.StatusBadRequest {
			t.Errorf("%v: %d %v", body, code, v)
		}
	}

	play := map[string]any{"source": src.ID, "channel": id}
	if code, v := th.do("POST", "/api/tv/play", play); code == http.StatusOK || v["error"] == "" {
		t.Fatalf("nobody at the TV: %d %v", code, v)
	}
	th.app.PluginPoll(app.PluginPoll{Info: &app.PluginInfo{Version: "1.1.0", Commands: []string{"zap", "play"}}})
	got := make(chan app.PluginCommand, 1)
	go func() {
		defer close(got)
		for range 400 {
			if a := th.app.PluginPoll(app.PluginPoll{}); len(a.Commands) > 0 {
				got <- a.Commands[0]
				th.app.PluginPoll(app.PluginPoll{Results: []app.PluginResult{{ID: a.Commands[0].ID, OK: true}}})
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	if code, v := th.do("POST", "/api/tv/play", play); code != http.StatusOK || v["ok"] != true {
		t.Fatalf("play: %d %v", code, v)
	}
	if c := <-got; c.Name != "zap" {
		t.Fatalf("command = %+v", c)
	}
	// Without a recording of that time nothing is sent.
	play["start"] = 1700000000
	if code, v := th.do("POST", "/api/tv/play", play); code != http.StatusNotFound || v["code"] != "archive" {
		t.Fatalf("no recording: %d %v", code, v)
	}
}

func TestGuideMatchRoutes(t *testing.T) {
	th, src := newSystemHarness(t)
	_, list := th.do("POST", "/api/bouquets", map[string]any{"name": "News", "group": map[string]string{"source": src.ID, "name": "News"}})
	if list["id"] == nil {
		t.Fatal(list)
	}
	_, page := th.do("GET", "/api/epg/channels?state=unmatched", nil)
	if page["total"] != 2.0 || page["unmatched"] != 2.0 || names(page["items"]) != "One,Two" {
		t.Fatalf("channels without a guide: %v", page)
	}
	id := page["items"].([]any)[0].(map[string]any)["id"]
	if code, v := th.do("PUT", "/api/epg/match", map[string]any{"source": src.ID, "id": id, "guide": "One.tr"}); code != http.StatusOK {
		t.Fatalf("match: %d %v", code, v)
	}
	_, page = th.do("GET", "/api/epg/channels?q=one", nil)
	if one := page["items"].([]any)[0].(map[string]any); page["total"] != 1.0 || one["byHand"] != true || one["tvgId"] != "One.tr" {
		t.Fatalf("after choosing: %v", page)
	}
	if code, _ := th.do("PUT", "/api/epg/match", map[string]any{"source": src.ID, "id": "nope", "guide": "x"}); code != http.StatusNotFound {
		t.Fatalf("unknown channel: %d", code)
	}
}

// Every address the page's scripts use exists, and System asks for the
// password in each of its parts, also on the receiver itself.
func TestSystemNeedsThePasswordEverywhere(t *testing.T) {
	th := newConfigHarness(t)
	g, err := NewGuard(th.h, t.TempDir()+"/web-password", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, route := range []string{"GET ", "GET /log", "GET /log/download", "GET /diagnostics", "POST /restart", "POST /restart-gui", "PUT /port", "POST /tv",
		"GET /update", "POST /update/check", "POST /update", "GET /packages", "POST /packages/epgimport/install", "GET /backup", "POST /restore",
		"POST /reset", "POST /uninstall", "GET /password", "PUT /password"} {
		method, path, _ := strings.Cut(route, " ")
		for _, from := range []*device{phone(g), {h: g, remote: "127.0.0.1:5000", host: "127.0.0.1:8088"}} {
			w := from.send(method, "/api/system"+path, "{}", nil)
			var answer map[string]any
			json.Unmarshal(w.Body.Bytes(), &answer)
			if w.Code != http.StatusUnauthorized || answer["login"] != true {
				t.Errorf("%s from %s without a login: %d %v", route, from.remote, w.Code, fmt.Sprint(answer))
			}
		}
	}
}
