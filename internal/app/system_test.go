package app

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"buketmatik/internal/logbuf"
	"buketmatik/internal/selfupdate"
)

// The file for a problem report explains the receiver without a single login.
func TestDiagnosticsHoldNoLogins(t *testing.T) {
	logs, err := logbuf.Open("", nil)
	if err != nil {
		t.Fatal(err)
	}
	b := newBox(t, func(c *Config, _ *Settings) { c.Logs = logs })
	os.MkdirAll(filepath.Join(b.dir, "etc"), 0o755)
	os.WriteFile(filepath.Join(b.dir, "etc", "image-version"), []byte("distro=openatv\nimageversion=7.6\nmachine_name=ZERO4K\n"), 0o644)
	os.WriteFile(filepath.Join(b.dir, "etc", "issue"), []byte("openATV \n"), 0o644)
	if _, err := b.AddSource(SourceInput{Name: "Mein Anbieter", Type: "stalker", Server: "http://portal.example:8080/c/", MAC: "00:1A:79:AB:CD:EF", Serial: "SN-SECRET-1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.AddSource(SourceInput{Name: "X", Type: "xtream", Server: "http://x.example", Username: "benutzer77", Password: "geheim88"}); err != nil {
		t.Fatal(err)
	}
	// Providers that put the login into the path or into the file's name.
	for _, p := range []SourceInput{
		{Name: "Token", URL: "https://token.example/T0KENabcdef/list.m3u"},
		{Name: "File", URL: "https://file.example/tv_channels_dateinutzer_plus.m3u"},
		{Name: "Path", URL: "http://path.example/playlist/pfadnutzer/pfadgeheim/m3u_plus?output=ts", EPGURL: "http://path.example/xmltv.php?type=xmltv&username=epgnutzer&password=epggeheim"},
	} {
		p.Type = "m3u"
		if _, err := b.AddSource(p); err != nil {
			t.Fatal(err)
		}
	}
	// Guides that the playlists name themselves: one in use, and one that is
	// not, because the user entered another.
	b.mu.Lock()
	n := len(b.st.Sources)
	b.st.Sources[n-2].DetectedEPGURLs = []string{"http://guide.example/epg/gefunden99/guide.xml.gz"}
	b.st.Sources[n-1].DetectedEPGURLs = []string{"http://unused.example/epg/unbenutzt55/guide.xml.gz"}
	b.mu.Unlock()
	s := b.settings()
	s.WebifUser, s.WebifPassword = "root", "webif-pass"
	b.UpdateSettings(s)
	b.Wait()
	io.WriteString(logs, "Get \"http://path.example/playlist/pfadnutzer/pfadgeheim/m3u_plus?output=ts\": refused; T0KENabcdef gefunden99 unbenutzt55\n")
	io.WriteString(logs, "GET http://x.example/live/benutzer77/geheim88/12.ts failed\n")
	io.WriteString(logs, "portal says 00:1A:79:AB:CD:EF is unknown, serial SN-SECRET-1, webif-pass\n")
	b.PluginPoll(PluginPoll{Info: pluginReport()})

	var file bytes.Buffer
	if err := b.Diagnostics(context.Background(), &file); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(file.Bytes()), int64(file.Len()))
	if err != nil {
		t.Fatal(err)
	}
	all := map[string]string{"the log page's download": b.LogText()}
	lines, _ := b.Log(0, 400)
	for _, l := range lines {
		all["the log page"] += l.Text + "\n"
	}
	for _, f := range zr.File {
		r, _ := f.Open()
		data, _ := io.ReadAll(r)
		r.Close()
		all[f.Name] = string(data)
	}
	for name, text := range all {
		for _, secret := range []string{"00:1A:79:AB:CD:EF", "AB:CD:EF", "SN-SECRET-1", "benutzer77", "geheim88", "webif-pass", "pfadnutzer", "pfadgeheim",
			"epgnutzer", "epggeheim", "T0KENabcdef", "dateinutzer", "gefunden99", "unbenutzt55"} {
			if strings.Contains(strings.ToUpper(text), strings.ToUpper(secret)) {
				t.Errorf("%s tells %s", name, secret)
			}
		}
	}
	for _, host := range []string{"path.example", "token.example", "file.example", "guide.example", "unused.example"} {
		if !strings.Contains(all["state.json"], host) {
			t.Errorf("state.json does not name %s", host)
		}
	}
	for _, name := range []string{"system.json", "state.json", "plugin.json", "buketmatik.log", "files.txt", "image.txt"} {
		if all[name] == "" {
			t.Errorf("%s is missing", name)
		}
	}
	if !strings.Contains(all["system.json"], "ZERO4K") || !strings.Contains(all["buketmatik.log"], "x.example") {
		t.Errorf("nothing left to understand:\n%s\n%s", all["system.json"], all["buketmatik.log"])
	}
}

func TestSystemPage(t *testing.T) {
	b := newBox(t, nil)
	v := b.System(context.Background())
	if v.Service.Version != "1.1.0" || v.Service.CanManage || v.TV.Plugin || !v.Guide.Installed || v.Guide.Automatic {
		t.Fatalf("view = %+v", v)
	}
	if len(v.Helpers.Items) != 2 || !v.Helpers.Items[0].Installed || v.Helpers.Items[1].Installed {
		t.Fatalf("helpers = %+v", v.Helpers)
	}
	info := pluginReport()
	info.Version, info.Image, info.Model = "1.0.1", "Newnigma2", "dm900"
	b.PluginPoll(PluginPoll{Info: info})
	v = b.System(context.Background())
	if !v.TV.Plugin || !v.TV.PluginOld || v.Receiver.Image != "Newnigma2" || v.Receiver.Model != "dm900" {
		t.Fatalf("with an old plugin = %+v %+v", v.TV, v.Receiver)
	}
}

func TestPortIsChosenOnlyWhenFree(t *testing.T) {
	b := newBox(t, nil)
	l, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	taken := l.Addr().(*net.TCPAddr).Port
	if err := b.SetPort(taken); err == nil {
		t.Error("a port in use was accepted")
	}
	l.Close()
	for _, p := range []int{0, 80, 70000} {
		if b.SetPort(p) == nil {
			t.Errorf("port %d was accepted", p)
		}
	}
	if err := b.SetPort(taken); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(b.conf.DataDir, "port")); strings.TrimSpace(string(data)) != strconv.Itoa(taken) {
		t.Fatalf("port file = %q", data)
	}
}

// releasesPage stands for the releases on GitHub.
func releasesPage(t *testing.T, latest string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/latest" && latest != "" {
			http.Redirect(w, r, "/tag/v"+latest, http.StatusFound)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	old := releases
	releases = selfupdate.Source{Base: srv.URL, Client: srv.Client()}
	t.Cleanup(func() { releases = old })
}

func TestNewVersionIsNoticed(t *testing.T) {
	releasesPage(t, "1.2.0")
	b := newBox(t, nil)
	b.packageManager = func() string { return "opkg" }
	ctx := context.Background()
	b.updateIfDue(ctx)
	v := b.UpdateState()
	if v.Latest != "1.2.0" || !v.Available || v.Mode != "notify" || v.Running || v.Job != nil {
		t.Fatalf("state = %+v", v)
	}
	if b.Summary().Update != "1.2.0" || b.View().Update != "1.2.0" {
		t.Fatal("neither the TV nor the web interface says so")
	}
	checked := *v.CheckedAt
	b.now = b.now.Add(time.Hour)
	b.updateIfDue(ctx)
	if !b.UpdateState().CheckedAt.Equal(checked) {
		t.Fatal("asked again within a day")
	}
	s := b.settings()
	s.AutoUpdate = "off"
	b.UpdateSettings(s)
	b.now = b.now.Add(48 * time.Hour)
	b.updateIfDue(ctx)
	if !b.UpdateState().CheckedAt.Equal(checked) || b.View().Update != "" {
		t.Fatal("asked or told although it is switched off")
	}
}

func TestNoNewerVersion(t *testing.T) {
	releasesPage(t, "1.1.0")
	b := newBox(t, nil)
	b.packageManager = func() string { return "opkg" }
	if v, err := b.CheckUpdate(context.Background()); err != nil || v.Available {
		t.Fatalf("state = %+v, %v", v, err)
	}
	if err := b.InstallUpdate(); err == nil {
		t.Fatal("installed the same version")
	}
	releasesPage(t, "")
	if v, err := b.CheckUpdate(context.Background()); err == nil || v.Error == "" || v.Latest != "1.1.0" {
		t.Fatalf("without an answer = %+v, %v", v, err)
	}
}

// At night a version is installed once; a download that failed is tried
// again, a version that did not start is not.
func TestNightlyUpdate(t *testing.T) {
	if _, err := selfupdate.ThisAsset("opkg", ""); err == nil {
		t.Skip("would install a package on this computer")
	}
	releasesPage(t, "1.2.0")
	b := newBox(t, nil)
	b.packageManager = func() string { return "opkg" }
	s := b.settings()
	s.AutoUpdate, s.RefreshHour = "install", 4
	b.UpdateSettings(s)
	tries := func() int { return strings.Count(b.out.String(), "update: ") }
	b.now = time.Date(2027, 1, 5, 4, 20, 0, 0, time.Local)
	ctx := context.Background()
	b.updateIfDue(ctx)
	n := tries() // "a version is available", and that this computer has no package
	if n < 2 || b.st.Update.Tried != "" {
		t.Fatalf("tried = %q after a try that installed nothing; %s", b.st.Update.Tried, b.out)
	}
	b.now = b.now.Add(time.Minute)
	b.updateIfDue(ctx)
	if tries() != n {
		t.Fatalf("again a minute later: %s", b.out)
	}
	b.now = b.now.Add(20 * time.Minute)
	b.updateIfDue(ctx)
	if tries() != n+1 {
		t.Fatalf("not tried again: %s", b.out)
	}
	b.updateTried("1.2.0")
	b.now = b.now.Add(24 * time.Hour)
	b.updateIfDue(ctx)
	if tries() != n+1 {
		t.Fatalf("a version that did not start is tried again: %s", b.out)
	}
}

// An update that fails says why, and leaves everything as it was.
func TestFailedDownloadIsReported(t *testing.T) {
	if runtime.GOARCH != "arm64" && runtime.GOARCH != "arm" && runtime.GOARCH != "mipsle" {
		if _, err := selfupdate.ThisAsset("opkg", ""); err == nil {
			t.Fatal("there is a package for this computer now: test it")
		}
	}
	releasesPage(t, "1.2.0")
	b := newBox(t, nil)
	b.packageManager = func() string { return "" }
	b.CheckUpdate(context.Background())
	if err := b.InstallUpdate(); err == nil || err == ErrUpdateRunning {
		t.Fatalf("without a package manager: %v", err)
	}
	// Interrupted by a power cut: not "running" for ever.
	selfupdate.WriteStatus(b.updateStatusFile(), selfupdate.Status{State: "downloading", From: "1.1.0", To: "1.2.0"})
	if v := b.UpdateState(); v.Running || v.Job == nil || v.Job.State != "failed" {
		t.Fatalf("after a power cut: %+v", v)
	}
	selfupdate.WriteStatus(b.updateStatusFile(), selfupdate.Status{State: "installing", From: "1.1.0", To: "1.2.0"})
	if v := b.UpdateState(); !v.Running {
		t.Fatalf("while installing: %+v", v)
	}
}
