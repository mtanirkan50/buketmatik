package app

import (
	"context"
	"io"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"buketmatik/internal/i18n"
)

func provisionApp(t *testing.T) (*App, string) {
	t.Helper()
	dir := t.TempDir()
	defaults := DefaultSettings()
	defaults.WebifURL = ""
	a, err := New(Config{
		DataDir:      filepath.Join(dir, "data"),
		E2Dir:        filepath.Join(dir, "enigma2"),
		EPGImportDir: filepath.Join(dir, "epgimport"),
		PublicURL:    "http://127.0.0.1:8088",
	}, defaults, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { i18n.SetOverride("") })
	return a, dir
}

func writePlaylist(t *testing.T, dir, body string) string {
	t.Helper()
	p := filepath.Join(dir, "list.m3u")
	if err := os.WriteFile(p, []byte("#EXTM3U\n"+body), 0o644); err != nil {
		t.Fatal(err)
	}
	return "file://" + filepath.ToSlash(p)
}

const providerList = `#EXTINF:-1 group-title="TR | Ulusal",TRT 1
http://h/trt1.ts
#EXTINF:-1 group-title="TR | Ulusal",Show TV
http://h/show.ts
#EXTINF:-1 group-title="TR | Spor",beIN Sports 1
http://h/bein1.ts
#EXTINF:-1 group-title="DE | Allgemein",Das Erste
http://h/ard.ts
#EXTINF:-1 group-title="TR | XXX Adult",Hidden
http://h/x.ts
`

func provisionAndRefresh(t *testing.T, a *App, xml string) []string {
	t.Helper()
	ids, err := a.Provision([]byte(xml))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if err := a.RefreshSource(context.Background(), id); err != nil {
			t.Fatal(err)
		}
	}
	return ids
}

// bouquetNames lists the automatic bouquets (the app always has its own
// empty favourites list besides them).
func bouquetNames(a *App) []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []string
	for _, b := range a.st.Bouquets {
		if b.AutoSource == "" {
			continue
		}
		names := make([]string, 0, len(b.Channels))
		for _, c := range b.Channels {
			names = append(names, c.Name)
		}
		out = append(out, b.Name+": "+strings.Join(names, ", "))
	}
	return out
}

func TestProvisionMakesOneBouquetPerWantedGroup(t *testing.T) {
	a, dir := provisionApp(t)
	url := writePlaylist(t, dir, providerList)
	config := `<config>
  <streamtype>5002</streamtype>
  <bouquettop>0</bouquettop>
  <supplier>
    <name>Benim IPTV</name>
    <type>m3u</type>
    <m3uurl><![CDATA[` + url + `]]></m3uurl>
    <allbouquet>1</allbouquet>
    <bouquetprefix>IPTV</bouquetprefix>
    <includegroups>TR*</includegroups>
    <excludegroups>*xxx*</excludegroups>
  </supplier>
</config>`
	if ids := provisionAndRefresh(t, a, config); len(ids) != 1 {
		t.Fatalf("refresh ids = %v", ids)
	}
	got := bouquetNames(a)
	want := []string{"IPTV - TR | Ulusal: TRT 1, Show TV", "IPTV - TR | Spor: beIN Sports 1"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("bouquets:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	a.mu.Lock()
	s, dirty := a.st.Settings, a.st.Dirty
	src := a.st.Sources[0]
	a.mu.Unlock()
	if s.ServiceType != 5002 || s.BouquetsOnTop {
		t.Fatalf("settings not applied: %+v", s)
	}
	if !dirty {
		t.Fatal("new bouquets must be waiting to be sent to the TV")
	}
	if src.Name != "Benim IPTV" || src.Provisioned != "Benim IPTV" || src.Type != "m3u" {
		t.Fatalf("source = %+v", src)
	}

	// The provider renames nothing but drops a group and adds a channel.
	writePlaylist(t, dir, `#EXTINF:-1 group-title="TR | Ulusal",TRT 1
http://h/trt1.ts
#EXTINF:-1 group-title="TR | Ulusal",ATV
http://h/atv.ts
`)
	if err := a.RefreshSource(context.Background(), src.ID); err != nil {
		t.Fatal(err)
	}
	got = bouquetNames(a)
	if len(got) != 1 || got[0] != "IPTV - TR | Ulusal: TRT 1, ATV" {
		t.Fatalf("after the provider change: %q", got)
	}
}

func TestProvisionAppliesOnlyChangedFiles(t *testing.T) {
	a, dir := provisionApp(t)
	url := writePlaylist(t, dir, providerList)
	config := `<config><supplier><name>P</name><type>m3u</type><m3uurl>` + url + `</m3uurl><allbouquet>1</allbouquet></supplier></config>`
	provisionAndRefresh(t, a, config)

	// A change made on the tablet afterwards…
	a.mu.Lock()
	a.st.Settings.ServiceType = 5001
	a.mu.Unlock()
	// …survives a restart with the same config.xml.
	ids, err := a.Provision([]byte(config))
	if err != nil || len(ids) != 0 {
		t.Fatalf("unchanged file: ids %v, err %v", ids, err)
	}
	a.mu.Lock()
	st := a.st.Settings.ServiceType
	a.mu.Unlock()
	if st != 5001 {
		t.Fatal("an unchanged config.xml must not undo tablet changes")
	}
}

func TestProvisionRemovesDroppedAndDisabledSuppliers(t *testing.T) {
	a, dir := provisionApp(t)
	url := writePlaylist(t, dir, providerList)
	two := `<config>
  <supplier><name>A</name><type>m3u</type><m3uurl>` + url + `</m3uurl><allbouquet>1</allbouquet><includegroups>DE*</includegroups></supplier>
  <supplier><name>B</name><type>m3u</type><m3uurl>` + url + `</m3uurl><allbouquet>1</allbouquet><includegroups>TR | Spor</includegroups></supplier>
</config>`
	provisionAndRefresh(t, a, two)
	if n := len(bouquetNames(a)); n != 2 {
		t.Fatalf("bouquets = %v", bouquetNames(a))
	}
	// A manual bouquet with a channel of B, made on the tablet.
	a.mu.Lock()
	var bID string
	for _, s := range a.st.Sources {
		if s.Provisioned == "B" {
			bID = s.ID
		}
	}
	a.mu.Unlock()
	if _, err := a.CreateBouquet("Mine", []ChannelRef{{Source: bID, ID: a.Channels(bID, "", "", 0, 0).Items[0].ID}}); err != nil {
		t.Fatal(err)
	}

	disabled := strings.Replace(two, "<name>B</name>", "<name>B</name><enabled>0</enabled>", 1)
	provisionAndRefresh(t, a, disabled)
	if got := bouquetNames(a); len(got) != 1 || got[0] != "DE | Allgemein: Das Erste" {
		t.Fatalf("after disabling B: %q", got)
	}
	a.mu.Lock()
	for _, b := range a.st.Bouquets {
		if b.Name == "Mine" && len(b.Channels) != 0 {
			t.Errorf("the manual bouquet still points at B: %+v", b.Channels)
		}
	}
	a.mu.Unlock()

	onlyB := `<config><supplier><name>B</name><type>m3u</type><m3uurl>` + url + `</m3uurl></supplier></config>`
	provisionAndRefresh(t, a, onlyB)
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.st.Sources) != 1 || a.st.Sources[0].Provisioned != "B" {
		t.Fatalf("sources = %+v", a.st.Sources)
	}
	for _, b := range a.st.Bouquets {
		if b.AutoSource != "" {
			t.Fatalf("A's automatic bouquet survived: %+v", b)
		}
	}
}

func TestProvisionRejectsMistakesWithoutTouchingTheSetup(t *testing.T) {
	a, dir := provisionApp(t)
	url := writePlaylist(t, dir, providerList)
	good := `<config><supplier><name>P</name><type>m3u</type><m3uurl>` + url + `</m3uurl></supplier></config>`
	provisionAndRefresh(t, a, good)

	for name, bad := range map[string]string{
		"broken xml":     `<config><supplier>`,
		"no name":        `<config><supplier><type>m3u</type></supplier></config>`,
		"twice":          `<config><supplier><name>X</name><type>m3u</type><m3uurl>` + url + `</m3uurl></supplier><supplier><name>x</name><type>m3u</type><m3uurl>` + url + `</m3uurl></supplier></config>`,
		"bad type":       `<config><supplier><name>P</name><type>dvb</type></supplier></config>`,
		"bad mac":        `<config><supplier><name>P</name><type>stalker</type><portal>http://p.example/c/</portal><mac>nope</mac></supplier></config>`,
		"bad streamtype": `<config><streamtype>1234</streamtype><supplier><name>P</name><type>m3u</type><m3uurl>` + url + `</m3uurl></supplier></config>`,
	} {
		if _, err := a.Provision([]byte(bad)); err == nil {
			t.Errorf("%s: accepted", name)
		}
		a.mu.Lock()
		n, perr := len(a.st.Sources), a.st.ProvisionError
		a.mu.Unlock()
		if n != 1 || perr == "" {
			t.Errorf("%s: sources %d, error %q", name, n, perr)
		}
	}
	if !strings.Contains(strings.Join(a.Summary().Problems, "\n"), "config.xml") {
		t.Fatal("the TV status must mention the config.xml problem")
	}
}

func TestProvisionStalkerWithTheReceiversMAC(t *testing.T) {
	a, dir := provisionApp(t)
	macFile := filepath.Join(dir, "address")
	os.WriteFile(macFile, []byte("00:1d:ec:0a:bb:cc\n"), 0o644)
	old := BoxMACPath
	BoxMACPath = macFile
	defer func() { BoxMACPath = old }()

	ids, err := a.Provision([]byte(`<config><language>de</language><supplier><name>Portal</name><type>stalker</type>
<portal>portal.example/c/</portal><mac>auto</mac><serial>SN1</serial><allbouquet>1</allbouquet></supplier></config>`))
	if err != nil || len(ids) != 1 {
		t.Fatalf("ids %v err %v", ids, err)
	}
	a.mu.Lock()
	src := *a.st.Sources[0]
	a.mu.Unlock()
	if src.MAC != "00:1D:EC:0A:BB:CC" || src.Server != "http://portal.example/c/" || src.Serial != "SN1" || !src.AutoBouquets {
		t.Fatalf("source = %+v", src)
	}
	if i18n.Lang() != "de" {
		t.Fatalf("<language>de</language> not applied: %q", i18n.Lang())
	}
}

// Dropping config.xml on the receiver is enough: the watcher refreshes the
// supplier and writes the bouquets to Enigma2 without the tablet.
func TestWatchProvisionSendsBouquetsToTheTV(t *testing.T) {
	a, dir := provisionApp(t)
	url := writePlaylist(t, dir, providerList)
	cfgPath := filepath.Join(dir, "config.xml")
	os.WriteFile(cfgPath, []byte(`<config><supplier><name>P</name><type>m3u</type><m3uurl>`+url+
		`</m3uurl><allbouquet>1</allbouquet><includegroups>TR | Spor</includegroups></supplier></config>`), 0o644)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { a.WatchProvision(ctx, cfgPath, 20*time.Millisecond); close(done) }()
	defer func() { cancel(); <-done; a.Wait() }()

	deadline := time.Now().Add(10 * time.Second)
	for {
		a.mu.Lock()
		applied, dirty := a.st.LastApply != nil, a.st.Dirty
		a.mu.Unlock()
		if applied && !dirty {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("bouquets were not sent to the TV")
		}
		time.Sleep(20 * time.Millisecond)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "enigma2", "userbouquet.buketmatik_*"))
	var spor bool
	for _, f := range files {
		b, _ := os.ReadFile(f)
		if strings.Contains(string(b), "beIN Sports 1") {
			spor = true
		}
		if strings.Contains(string(b), "TRT 1") {
			t.Errorf("%s has a channel of a group that was not included", f)
		}
	}
	if !spor {
		t.Fatalf("no bouquet file with the included group among %v", files)
	}
}

// The template shipped in the package must stay a valid, working config that
// names every element there is and changes no setting by being copied.
func TestConfigExampleIsValid(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "packaging", "config.xml.example"))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := ParseProvision(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Suppliers) == 0 {
		t.Fatal("the example has no supplier")
	}
	for _, s := range cfg.Suppliers {
		if _, err := s.input(); err != nil {
			t.Errorf("supplier %q: %v", s.Name, err)
		}
	}
	a, _ := provisionApp(t)
	before := a.settings()
	if _, err := a.Provision(data); err != nil {
		t.Fatal(err)
	}
	if after := a.settings(); after != before {
		t.Errorf("the template changes the defaults:\n%+v\n%+v", before, after)
	}
	for _, of := range []reflect.Type{reflect.TypeFor[ProvisionConfig](), reflect.TypeFor[ProvisionSupplier]()} {
		for i := range of.NumField() {
			if name, _, _ := strings.Cut(of.Field(i).Tag.Get("xml"), ","); !strings.Contains(string(data), "<"+name+">") {
				t.Errorf("the template does not show <%s>", name)
			}
		}
	}
}

func TestGlobMatch(t *testing.T) {
	for _, c := range []struct {
		p, s string
		ok   bool
	}{
		{"TR*", "TR | Ulusal", true},
		{"tr*", "TR | Ulusal", true},
		{"*spor*", "TR | Spor 4K", true},
		{"TR | Spor", "TR | Spor", true},
		{"TR | Spor", "TR | Spor 4K", false},
		{"*XXX*", "Adult/XXX/Night", true},
		{"DE?", "DE1", true},
		{"DE?", "DE", false},
		{"*", "", true},
		{"İ*", "İzmir TV", true},
	} {
		if got := globMatch(c.p, c.s); got != c.ok {
			t.Errorf("globMatch(%q, %q) = %v", c.p, c.s, got)
		}
	}
}
