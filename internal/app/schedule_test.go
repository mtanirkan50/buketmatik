package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"buketmatik/internal/i18n"
)

func TestRefreshCatchesUp(t *testing.T) {
	day := func(d, h, m int) time.Time { return time.Date(2026, 12, d, h, m, 0, 0, time.Local) }
	p := func(v time.Time) *time.Time { return &v }
	for _, c := range []struct {
		name string
		last *time.Time
		now  time.Time
		hour int
		want bool
	}{
		{"never", nil, day(10, 12, 0), 4, true},
		{"switched off", nil, day(10, 12, 0), -1, false},
		{"at the hour", p(day(9, 4, 0)), day(10, 4, 1), 4, true},
		{"done this night", p(day(10, 4, 0)), day(10, 4, 30), 4, false},
		{"off at night, on at noon", p(day(9, 4, 0)), day(10, 12, 0), 4, true},
		{"before the hour, yesterday done", p(day(9, 4, 5)), day(10, 3, 0), 4, false},
		{"before the hour, yesterday missed", p(day(8, 4, 5)), day(10, 3, 0), 4, true},
		{"stamped by a wrong clock", p(day(30, 4, 0)), day(10, 12, 0), 4, true},
	} {
		if got := refreshDue(c.last, c.now, c.hour); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

func TestNetworkTroubleIsTriedAgain(t *testing.T) {
	b := newBox(t, nil)
	answers := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if answers != http.StatusOK {
			http.Error(w, "no", answers)
			return
		}
		w.Write([]byte("#EXTM3U\n#EXTINF:-1,One\nhttp://h/1.ts\n"))
	}))
	b.st.Sources = append(b.st.Sources, &Source{ID: "s1", Name: "S", Type: "m3u", URL: srv.URL + "/list.m3u"})
	ctx := context.Background()
	b.st.Settings.RefreshHour = b.now.Hour()

	// The provider refuses: asking again and again would not help.
	answers = http.StatusForbidden
	b.refreshIfDue(ctx)
	if len(b.retry.ids) != 0 || b.st.Sources[0].Error == "" {
		t.Fatalf("refused, but %+v", b.retry)
	}

	// No network: again in two minutes, then less and less often.
	srv.CloseClientConnections()
	srv.Close()
	b.st.LastAutoRefresh = nil
	b.refreshIfDue(ctx)
	if len(b.retry.ids) != 1 || !b.retry.at.Equal(b.now.Add(retryAfter[0])) {
		t.Fatalf("retry = %+v", b.retry)
	}
	b.now = b.now.Add(time.Minute)
	b.refreshIfDue(ctx)
	if b.retry.step != 1 {
		t.Fatalf("too early: %+v", b.retry)
	}
	for step := 2; step <= len(retryAfter); step++ {
		b.now = b.retry.at
		b.refreshIfDue(ctx)
		if b.retry.step != step {
			t.Fatalf("step = %d, want %d", b.retry.step, step)
		}
	}
	b.now = b.retry.at
	b.refreshIfDue(ctx)
	if len(b.retry.ids) != 0 {
		t.Fatalf("never gives up: %+v", b.retry)
	}
}

func TestNothingHappensWithAWrongClock(t *testing.T) {
	built := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	b := newBox(t, func(c *Config, _ *Settings) { c.BuildDate = built })
	b.now = time.Date(1970, 1, 1, 0, 5, 0, 0, time.UTC)
	b.clockAsked = time.Now() // the network was asked a moment ago
	if !b.clockWrong() || !strings.Contains(troubles(b), "clock") {
		t.Fatal("1970 is not noticed")
	}
	b.tick(context.Background())
	if b.st.LastAutoRefresh != nil {
		t.Fatal("refreshed with a clock in 1970")
	}
	b.now = built.Add(-24 * time.Hour) // another time zone
	if b.clockWrong() {
		t.Fatal("a day before the build is no wrong clock")
	}
}

// After an update that writes the lists differently, and after the package
// was removed and installed again, the lists go to the TV by themselves.
func TestListsAreSentAgainAfterAnUpdate(t *testing.T) {
	b := newBox(t, nil)
	b.playlist("One")
	ctx := context.Background()
	file := filepath.Join(b.dir, "e2", "userbouquet.buketmatik_"+b.st.Bouquets[0].ID+".tv")
	b.afterStart(ctx)
	b.Wait()
	if _, err := os.Stat(file); err == nil {
		t.Fatal("lists the owner never sent appeared on the TV")
	}
	if err := b.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	b.Wait()
	if err := b.CleanTV(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); err == nil {
		t.Fatal("still on the TV after the removal")
	}
	if data, _ := os.ReadFile(filepath.Join(b.dir, "e2", "bouquets.tv")); strings.Contains(string(data), "buketmatik") {
		t.Fatalf("bouquets.tv:\n%s", data)
	}
	if left, _ := filepath.Glob(filepath.Join(b.dir, "epgimport", "buketmatik*")); len(left) != 0 {
		t.Fatalf("EPGImport still has %v", left)
	}
	after := b.start(DefaultSettings())
	after.afterStart(ctx)
	after.Wait()
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("not back after installing again: %v", err)
	}
}

// Starting over keeps the language, although it is in the settings file with
// the playlists.
func TestResetKeepsTheLanguage(t *testing.T) {
	t.Cleanup(func() { i18n.SetOverride("") })
	b := newBox(t, func(c *Config, _ *Settings) { c.ConfigFile = filepath.Join(c.DataDir, "config.xml") })
	list := filepath.Join(b.dir, "list.m3u")
	os.WriteFile(list, []byte("#EXTM3U\n#EXTINF:-1,One\nhttp://h/1.ts\n"), 0o644)
	if err := b.LoadConfigFile([]byte("<config><language>de</language><supplier><name>S</name><type>m3u</type><m3uurl>file://" +
		filepath.ToSlash(list) + "</m3uurl></supplier></config>")); err != nil {
		t.Fatal(err)
	}
	b.Wait()
	if err := b.Reset(context.Background(), ResetWhat{Playlists: true}); err != nil {
		t.Fatal(err)
	}
	b.Wait()
	data, err := os.ReadFile(b.conf.ConfigFile)
	if err != nil || !strings.Contains(string(data), "<language>de</language>") || strings.Contains(string(data), "supplier") {
		t.Fatalf("config.xml = %q, %v", data, err)
	}
	if ids, err := b.Provision(data); err != nil || len(ids) != 0 || i18n.Override() != "de" || len(b.View().Sources) != 0 {
		t.Fatalf("read again: %v, %v, language %q", ids, err, i18n.Override())
	}
}

// The channels of a playlist go with it, whatever form their file has. When
// the state could not be read, they stay.
func TestChannelsOfRemovedPlaylistsGo(t *testing.T) {
	b := newBox(t, nil)
	folder := filepath.Join(b.conf.DataDir, "channels")
	names := func() string {
		files, _ := os.ReadDir(folder)
		var out []string
		for _, f := range files {
			out = append(out, f.Name())
		}
		return strings.Join(out, " ")
	}
	for _, name := range []string{"gone.json", "packed.json.gz"} {
		os.WriteFile(filepath.Join(folder, name), []byte("[]"), 0o600)
	}
	b.start(DefaultSettings())
	if names() != "gone.json packed.json.gz" {
		t.Fatalf("without any playlist: %q", names())
	}
	src := b.playlist("One")
	b.Wait()
	b.start(DefaultSettings())
	if names() != src.ID+".json" {
		t.Fatalf("left: %q", names())
	}
}

func TestReset(t *testing.T) {
	b := newBox(t, nil)
	b.playlist("One")
	ctx := context.Background()
	if err := b.Reset(ctx, ResetWhat{}); err == nil {
		t.Fatal("nothing chosen, but no complaint")
	}
	s := b.settings()
	s.EPGDays = 10
	b.UpdateSettings(s)
	b.CreateBouquet("Mine", nil)
	if err := b.saveCopy(); err != nil {
		t.Fatal(err)
	}
	if err := b.Reset(ctx, ResetWhat{Lists: true}); err != nil {
		t.Fatal(err)
	}
	b.Wait()
	if v := b.View(); len(v.Bouquets) != 1 || len(v.Bouquets[0].Channels) != 0 || len(v.Sources) != 1 || v.Settings.EPGDays != 10 {
		t.Fatalf("after the lists: %+v", v)
	}
	if err := b.Reset(ctx, ResetWhat{Playlists: true, Settings: true, Library: true}); err != nil {
		t.Fatal(err)
	}
	b.Wait()
	if v := b.View(); len(v.Sources) != 0 || v.Settings.EPGDays != defaultEPGDays {
		t.Fatalf("after everything: %+v", v)
	}
	if _, err := os.Stat(b.copyPath()); err == nil {
		t.Fatal("the copy would bring everything back")
	}
}
