package app

import (
	"io"
	"log"
	"net"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"buketmatik/internal/i18n"
)

func TestPickAddresses(t *testing.T) {
	got := pickAddresses([]ifaceAddr{
		{"lo", net.ParseIP("127.0.0.1")},
		{"tailscale0", net.ParseIP("100.64.0.7")},
		{"wlan0", net.ParseIP("192.168.1.60")},
		{"docker0", net.ParseIP("172.17.0.1")},
		{"eth0", net.ParseIP("192.168.1.45")},
		{"eth0", net.ParseIP("169.254.10.2")},
		{"eth0", net.ParseIP("fe80::1")},
	})
	want := []string{"192.168.1.45", "192.168.1.60"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// Dates read naturally in every interface language.
func TestHumanWhen(t *testing.T) {
	t.Cleanup(func() { i18n.SetOverride("") })
	now := time.Date(2026, 9, 30, 14, 0, 0, 0, time.Local)
	times := []time.Time{
		now.Add(-20 * time.Second),
		now.Add(-90 * time.Second),
		now.Add(-12 * time.Minute),
		time.Date(2026, 9, 30, 4, 0, 0, 0, time.Local),
		time.Date(2026, 9, 29, 4, 5, 0, 0, time.Local),
		time.Date(2026, 3, 2, 4, 0, 0, 0, time.Local),
	}
	expires := time.Date(2027, 3, 5, 12, 0, 0, 0, time.Local)
	for lang, want := range map[string][]string{
		"en": {"just now", "1 minute ago", "12 minutes ago", "today at 04:00", "yesterday at 04:05", "2 March at 04:00", "5 March 2027"},
		"tr": {"az önce", "1 dakika önce", "12 dakika önce", "bugün 04:00", "dün 04:05", "2 Mart 04:00", "5 Mart 2027"},
		"de": {"gerade eben", "vor 1 Minute", "vor 12 Minuten", "heute um 04:00", "gestern um 04:05", "am 2. März um 04:00", "5. März 2027"},
	} {
		i18n.SetOverride(lang)
		for i, at := range times {
			if got := humanWhen(at, now); got != want[i] {
				t.Errorf("%s: humanWhen(%v) = %q, want %q", lang, at, got, want[i])
			}
		}
		if got := fullDate(expires); got != want[len(times)] {
			t.Errorf("%s: fullDate = %q, want %q", lang, got, want[len(times)])
		}
	}
}

func TestSummary(t *testing.T) {
	dir := t.TempDir()
	defaults := DefaultSettings()
	defaults.WebifURL = ""
	a, err := New(Config{DataDir: dir, E2Dir: filepath.Join(dir, "e2"), EPGImportDir: filepath.Join(dir, "epg"), Port: "8088"},
		defaults, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	s := a.Summary()
	if s.Sources != 0 || s.Channels != 0 || s.EPGText != "not loaded yet" || s.Problems == nil {
		t.Fatalf("empty summary = %+v", s)
	}
	src, err := a.AddUploadedSource("Mine", "", "x.m3u", strings.NewReader("#EXTM3U\n#EXTINF:-1,Один\nhttp://h/1.ts\n"))
	if err != nil {
		t.Fatal(err)
	}
	ch := a.Channels(src.ID, "", "", 0, 0).Items[0]
	a.ModifyBouquet(a.st.Bouquets[0].ID, []ChannelRef{{Source: ch.Source, ID: ch.ID}}, nil)
	a.mu.Lock()
	a.source(src.ID).Error = "The server answered: 403"
	a.mu.Unlock()

	s = a.Summary()
	if s.Sources != 1 || s.Channels != 1 || !s.Dirty || s.LastRefreshText != "just now" {
		t.Fatalf("summary = %+v", s)
	}
	if len(s.Problems) != 1 || !strings.Contains(s.Problems[0], "“Mine”: The server answered: 403") {
		t.Fatalf("problems = %q", s.Problems)
	}
	for _, u := range s.URLs {
		if !strings.HasSuffix(u, ":8088") {
			t.Errorf("tablet url %q lacks the port", u)
		}
	}
}
