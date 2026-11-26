package app

import (
	"context"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// reloadApp is an App whose receiver web interface answers with status:
// 200 reloads through OpenWebif, 401 stands for a password, 404 for an image
// without any web interface.
func reloadApp(t *testing.T, webifURL bool) (*App, *atomic.Int32, *atomic.Int32, *time.Time) {
	t.Helper()
	var status, calls atomic.Int32
	status.Store(http.StatusOK)
	webif := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if code := int(status.Load()); code != http.StatusOK {
			http.Error(w, "no", code)
			return
		}
		io.WriteString(w, `{"result": true}`)
	}))
	t.Cleanup(webif.Close)
	dir := t.TempDir()
	defaults := DefaultSettings()
	defaults.WebifURL = ""
	if webifURL {
		defaults.WebifURL = webif.URL
	}
	os.MkdirAll(filepath.Join(dir, "e2"), 0o755)
	a, err := New(Config{DataDir: filepath.Join(dir, "data"), E2Dir: filepath.Join(dir, "e2"), EPGImportDir: filepath.Join(dir, "epg")},
		defaults, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	a.clock = func() time.Time { return now }
	t.Cleanup(a.bgWork.Wait)
	return a, &status, &calls, &now
}

func TestReloadThroughOpenWebifLeavesNothingForThePlugin(t *testing.T) {
	a, _, calls, _ := reloadApp(t, true)
	a.ReloadRequest() // the plugin runs
	if err := a.Apply(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("OpenWebif calls = %d", calls.Load())
	}
	if got := a.ReloadRequest().Pending; got != 0 {
		t.Fatalf("plugin asked to reload %d although OpenWebif did", got)
	}
}

func TestReloadFallsBackToThePlugin(t *testing.T) {
	a, status, _, now := reloadApp(t, true)
	ctx := context.Background()
	status.Store(http.StatusUnauthorized)

	// Without the plugin's watcher the failure is reported as before, and
	// the request waits for the watcher's start.
	if err := a.Apply(ctx); err == nil {
		t.Fatal("failed reload reported as done without the plugin")
	}
	first := a.ReloadRequest().Pending
	if first == 0 {
		t.Fatal("no request left for the plugin")
	}

	// The watcher runs now: the plugin takes the reload over.
	if err := a.Apply(ctx); err != nil {
		t.Fatalf("apply with the plugin watching: %v", err)
	}
	second := a.ReloadRequest().Pending
	if second == 0 || second == first {
		t.Fatalf("pending = %d after %d", second, first)
	}
	a.ReloadDone(first) // a late acknowledgement of the older request
	if got := a.ReloadRequest().Pending; got != second {
		t.Fatalf("stale acknowledgement cleared request %d (pending %d)", second, got)
	}
	a.ReloadDone(second)
	if got := a.ReloadRequest().Pending; got != 0 {
		t.Fatalf("pending = %d after the plugin's reload", got)
	}

	// A request OpenWebif carries out later is withdrawn.
	if err := a.ReloadReceiverBouquets(ctx); err != nil {
		t.Fatal(err)
	}
	if a.ReloadRequest().Pending == 0 {
		t.Fatal("receiver bouquet edits do not use the plugin")
	}
	status.Store(http.StatusOK)
	if err := a.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if got := a.ReloadRequest().Pending; got != 0 {
		t.Fatalf("pending = %d although OpenWebif reloaded", got)
	}

	// A watcher that stopped asking no longer counts.
	status.Store(http.StatusNotFound)
	*now = now.Add(reloadWatcherAlive + time.Second)
	if err := a.Apply(ctx); err == nil {
		t.Fatal("reload reported as done by a plugin that stopped asking")
	}
}

// Without an OpenWebif address (development, tests) Apply stays quiet; on
// the receiver the plugin's watcher still reloads.
func TestReloadWithoutWebifAddress(t *testing.T) {
	a, _, calls, _ := reloadApp(t, false)
	ctx := context.Background()
	if err := a.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if err := a.ReloadReceiverBouquets(ctx); err == nil {
		t.Fatal("receiver reload without any way to reload reported as done")
	}
	a.ReloadRequest()
	if err := a.ReloadReceiverBouquets(ctx); err != nil {
		t.Fatalf("with the plugin watching: %v", err)
	}
	if a.ReloadRequest().Pending == 0 {
		t.Fatal("no request for the plugin")
	}
	if calls.Load() != 0 {
		t.Fatalf("contacted a receiver without an address: %d calls", calls.Load())
	}
}
