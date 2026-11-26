package app

import (
	"context"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A receiver without ServiceApp does not know service types 5001/5002:
// OpenWebif lists such channels as "<n/a>" and they do not play. The
// bouquets must fall back to 4097 and switch to 5002 once ServiceApp is
// installed.
func TestBouquetsFallBackWithoutServiceApp(t *testing.T) {
	dir := t.TempDir()
	plugins := filepath.Join(dir, "Plugins")
	os.MkdirAll(filepath.Join(plugins, "Extensions"), 0o755)
	defaults := DefaultSettings()
	defaults.WebifURL = ""
	defaults.ServiceType = 5002
	a, err := New(Config{
		DataDir:      filepath.Join(dir, "data"),
		E2Dir:        filepath.Join(dir, "enigma2"),
		EPGImportDir: filepath.Join(dir, "epgimport"),
		PluginDir:    filepath.Join(plugins, "Extensions"),
		PublicURL:    "http://127.0.0.1:8088",
	}, defaults, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	url := writePlaylist(t, dir, providerList)
	provisionAndRefresh(t, a, `<config><streamtype>5002</streamtype><supplier><name>P</name><type>m3u</type><m3uurl>`+url+
		`</m3uurl><allbouquet>1</allbouquet><includegroups>TR | Spor</includegroups></supplier></config>`)
	if err := a.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	defer a.Wait()

	services := func() string {
		files, _ := filepath.Glob(filepath.Join(dir, "enigma2", "userbouquet.dreaminator_*"))
		var all []string
		for _, f := range files {
			b, _ := os.ReadFile(f)
			for _, line := range strings.Split(string(b), "\n") {
				if strings.HasPrefix(line, "#SERVICE ") && strings.Contains(line, "beIN") {
					all = append(all, line)
				}
			}
		}
		return strings.Join(all, "\n")
	}
	if got := services(); !strings.HasPrefix(got, "#SERVICE 4097:") {
		t.Fatalf("without ServiceApp the channel must use 4097, got %q", got)
	}
	if !strings.Contains(strings.Join(a.Summary().Problems, "\n"), "ServiceApp") {
		t.Fatal("the TV must say why the standard player is used")
	}
	a.mu.Lock()
	if a.st.Settings.ServiceType != 5002 {
		t.Fatal("the setting itself must stay 5002")
	}
	a.mu.Unlock()

	// ServiceApp gets installed: the next check rewrites the bouquets.
	os.MkdirAll(filepath.Join(plugins, "SystemPlugins", "ServiceApp"), 0o755)
	a.checkPlayer(ctx)
	if got := services(); !strings.HasPrefix(got, "#SERVICE 5002:") {
		t.Fatalf("with ServiceApp the channel must use 5002, got %q", got)
	}
	if strings.Contains(strings.Join(a.Summary().Problems, "\n"), "ServiceApp") {
		t.Fatal("the warning must go away once ServiceApp is installed")
	}
}
