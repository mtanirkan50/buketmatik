package app

import (
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"buketmatik/internal/i18n"
)

func configApp(t *testing.T) (*App, string) {
	t.Helper()
	dir := t.TempDir()
	defaults := DefaultSettings()
	defaults.WebifURL = ""
	a, err := New(Config{
		DataDir:      filepath.Join(dir, "data"),
		E2Dir:        filepath.Join(dir, "enigma2"),
		EPGImportDir: filepath.Join(dir, "epgimport"),
		PublicURL:    "http://127.0.0.1:8088",
		ConfigFile:   filepath.Join(dir, "data", "config.xml"),
	}, defaults, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Wait)
	return a, dir
}

func TestLoadConfigFileKeepsAndAppliesIt(t *testing.T) {
	a, dir := configApp(t)
	url := writePlaylist(t, dir, providerList)
	file := []byte(`<config><streamtype>5002</streamtype><supplier><name>P</name><type>m3u</type><m3uurl>` + url +
		`</m3uurl><allbouquet>1</allbouquet><includegroups>TR*</includegroups></supplier></config>`)

	if err := a.LoadConfigFile(file); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(a.cfg.ConfigFile)
	if err != nil || string(saved) != string(file) {
		t.Fatalf("config.xml not kept as loaded: %q %v", saved, err)
	}
	a.Wait()
	a.mu.Lock()
	n, st := len(a.st.Sources), a.st.Settings.ServiceType
	a.mu.Unlock()
	if n != 1 || st != 5002 {
		t.Fatalf("sources %d, player %d", n, st)
	}
}

func TestLoadConfigFileRefusesMistakes(t *testing.T) {
	a, _ := configApp(t)
	for name, bad := range map[string]string{
		"not xml":    "hello",
		"bad mac":    `<config><supplier><name>P</name><type>stalker</type><portal>http://p.example/c/</portal><mac>x</mac></supplier></config>`,
		"bad player": `<config><streamtype>9</streamtype></config>`,
	} {
		err := a.LoadConfigFile([]byte(bad))
		if err == nil || !strings.Contains(err.Error(), "settings file") {
			t.Errorf("%s: %v", name, err)
		}
		if _, statErr := os.Stat(a.cfg.ConfigFile); !os.IsNotExist(statErr) {
			t.Fatalf("%s: a refused file was saved", name)
		}
	}
}

// waitRefreshed waits for the refresh UpdateSource starts in the background.
func waitRefreshed(t *testing.T, a *App, id string, after *time.Time) {
	t.Helper()
	for i := 0; i < 500; i++ {
		a.mu.Lock()
		s := a.source(id)
		done := s != nil && !s.Refreshing && s.UpdatedAt != nil && (after == nil || s.UpdatedAt.After(*after))
		a.mu.Unlock()
		if done {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the playlist was not refreshed")
}

// Automatic lists set by hand on the tablet work like the ones from
// config.xml, change at once and travel in the exported settings file.
func TestAutomaticListsSetByHand(t *testing.T) {
	a, dir := configApp(t)
	in := SourceInput{Name: "Hand", Type: "m3u", URL: writePlaylist(t, dir, providerList),
		Auto: &AutoInput{Enabled: true, Prefix: "IPTV", Include: "TR*", Exclude: "*Adult*"}}
	src, err := a.AddSource(in)
	if err != nil {
		t.Fatal(err)
	}
	waitRefreshed(t, a, src.ID, nil)
	want := []string{"IPTV - TR | Ulusal: TRT 1, Show TV", "IPTV - TR | Spor: beIN Sports 1"}
	if got := bouquetNames(a); !slices.Equal(got, want) {
		t.Fatalf("automatic lists %q, want %q", got, want)
	}
	exported, err := ParseProvision(a.ExportConfig())
	if err != nil || len(exported.Suppliers) != 1 {
		t.Fatalf("%v %+v", err, exported)
	}
	if s := exported.Suppliers[0]; s.AllBouquet != "1" || s.BouquetPrefix != "IPTV" || s.IncludeGroups != "TR*" || s.ExcludeGroups != "*Adult*" {
		t.Fatalf("exported %+v", s)
	}
	// They are on the TV without another step.
	a.Wait()
	index, _ := os.ReadFile(filepath.Join(dir, "enigma2", "bouquets.tv"))
	if n := strings.Count(string(index), "userbouquet.buketmatik_"); n != 2 || a.View().Dirty {
		t.Fatalf("%d lists on the TV, unsent changes %v:\n%s", n, a.View().Dirty, index)
	}

	// Without "Auto" (an older page) the lists stay; switched off they go.
	a.mu.Lock()
	before := *a.source(src.ID).UpdatedAt
	a.mu.Unlock()
	in.Auto = nil
	if _, err := a.UpdateSource(src.ID, in); err != nil {
		t.Fatal(err)
	}
	if len(bouquetNames(a)) != 2 {
		t.Fatalf("lists changed without Auto: %q", bouquetNames(a))
	}
	waitRefreshed(t, a, src.ID, &before)
	before = time.Now()
	in.Auto = &AutoInput{Enabled: false}
	if _, err := a.UpdateSource(src.ID, in); err != nil {
		t.Fatal(err)
	}
	if got := bouquetNames(a); len(got) != 0 {
		t.Fatalf("lists left after switching off: %q", got)
	}
	waitRefreshed(t, a, src.ID, &before)
}

// The language chosen in the web interface goes into config.xml, where the
// TV plugin reads it; the rest of the file is kept and not applied again.
func TestLanguageChosenByHand(t *testing.T) {
	a, dir := configApp(t)
	defer i18n.SetOverride("")
	url := writePlaylist(t, dir, providerList)

	// No settings file yet: one with just the language.
	if err := a.SetLanguage("de"); err != nil {
		t.Fatal(err)
	}
	if i18n.Override() != "de" {
		t.Fatalf("override %q", i18n.Override())
	}
	if data, _ := os.ReadFile(a.cfg.ConfigFile); !strings.Contains(string(data), "<language>de</language>") {
		t.Fatalf("config.xml: %s", data)
	}

	file := "<?xml version=\"1.0\"?>\n<!-- <language>xx</language> stays a comment -->\n<config>\n  <language>auto</language>\n  <supplier><name>P</name><type>m3u</type><m3uurl>" +
		url + "</m3uurl></supplier>\n</config>\n"
	if err := a.LoadConfigFile([]byte(file)); err != nil {
		t.Fatal(err)
	}
	a.Wait()
	// A playlist edited on the tablet after the file was loaded.
	a.mu.Lock()
	a.st.Sources[0].EPGURL = "http://guide.example/epg.xml"
	a.mu.Unlock()

	if err := a.SetLanguage("tr"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(a.cfg.ConfigFile)
	if want := strings.Replace(file, "<language>auto</language>", "<language>tr</language>", 1); string(data) != want {
		t.Fatalf("config.xml changed beyond the language:\n%s", data)
	}
	// The watcher finds the file applied already: the tablet edit stays.
	if _, err := a.Provision(data); err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	epg := a.st.Sources[0].EPGURL
	a.mu.Unlock()
	if epg != "http://guide.example/epg.xml" || i18n.Override() != "tr" {
		t.Fatalf("file applied again: epg %q, language %q", epg, i18n.Override())
	}

	if err := a.SetLanguage("auto"); err != nil || i18n.Override() != "" {
		t.Fatalf("auto: %v %q", err, i18n.Override())
	}
	if err := a.SetLanguage("xx"); err == nil {
		t.Fatal("an unknown language was taken")
	}
	os.WriteFile(a.cfg.ConfigFile, []byte("<config><language>de"), 0o600)
	if err := a.SetLanguage("de"); !errors.Is(err, ErrBrokenConfigFile) {
		t.Fatalf("broken file: %v", err)
	}
}

// A receiver set up on the tablet is saved as a settings file; loaded on a
// new receiver it gives the same playlists and settings, and loaded again on
// the same receiver it adds nothing twice.
func TestExportedSettingsSetUpTheNextReceiver(t *testing.T) {
	a, dir := configApp(t)
	url := writePlaylist(t, dir, providerList)
	for _, in := range []SourceInput{
		{Name: "Portal", Type: "stalker", Server: "http://portal.example/c/", MAC: "00:1a:79:12:34:56", Serial: "SN9"},
		{Name: "Xt", Type: "xtream", Server: "http://xt.example:8080", Username: "u", Password: "p&w"},
	} {
		if err := in.validate(); err != nil {
			t.Fatal(err)
		}
		a.mu.Lock()
		src := &Source{ID: newID()}
		applyInput(src, in)
		a.st.Sources = append(a.st.Sources, src)
		a.mu.Unlock()
	}
	if err := a.LoadConfigFile([]byte(`<config><refreshhour>3</refreshhour><supplier><name>Lists</name><type>m3u</type><m3uurl>` + url +
		`</m3uurl><allbouquet>1</allbouquet><bouquetprefix>IPTV</bouquetprefix><excludegroups>DE*</excludegroups></supplier></config>`)); err != nil {
		t.Fatal(err)
	}
	a.Wait()
	a.mu.Lock()
	a.st.Sources = append(a.st.Sources, &Source{ID: newID(), Name: "Uploaded", Type: "file"})
	a.mu.Unlock()

	exported := a.ExportConfig()
	cfg, err := ParseProvision(exported)
	if err != nil {
		t.Fatalf("%v\n%s", err, exported)
	}
	if err := checkProvision(cfg); err != nil {
		t.Fatalf("exported file does not check out: %v\n%s", err, exported)
	}
	if cfg.RefreshHour != "3" || len(cfg.Suppliers) != 3 {
		t.Fatalf("export:\n%s", exported)
	}
	for _, s := range cfg.Suppliers {
		if s.Name == "Uploaded" {
			t.Fatal("an uploaded playlist file cannot travel in a settings file")
		}
		if s.Name == "Portal" && (s.MAC != "00:1A:79:12:34:56" || s.Serial != "SN9" || s.Portal != "http://portal.example/c/") {
			t.Fatalf("portal: %+v", s)
		}
		if s.Name == "Xt" && s.Password != "p&w" {
			t.Fatalf("xtream: %+v", s)
		}
		if s.Name == "Lists" && (s.AllBouquet != "1" || s.BouquetPrefix != "IPTV" || s.ExcludeGroups != "DE*") {
			t.Fatalf("lists: %+v", s)
		}
	}

	// A fresh receiver gets the same playlists.
	b, _ := configApp(t)
	if err := b.LoadConfigFile(exported); err != nil {
		t.Fatal(err)
	}
	b.Wait()
	b.mu.Lock()
	if len(b.st.Sources) != 3 {
		t.Fatalf("new receiver: %d sources", len(b.st.Sources))
	}
	b.mu.Unlock()

	// The same receiver loading its own file keeps one source per playlist.
	if err := a.LoadConfigFile(exported); err != nil {
		t.Fatal(err)
	}
	a.Wait()
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.st.Sources) != 4 { // three playlists and the uploaded file
		names := []string{}
		for _, s := range a.st.Sources {
			names = append(names, s.Name)
		}
		t.Fatalf("same receiver: %v", names)
	}
}
