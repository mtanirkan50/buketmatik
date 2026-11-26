package app

import (
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
