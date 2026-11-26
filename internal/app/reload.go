package app

import (
	"context"
	"sync"
	"time"
)

// reloadWatcherAlive is how long after its last question the Enigma2
// plugin's reload watcher counts as running; it asks every few seconds.
const reloadWatcherAlive = 20 * time.Second

// reloadRequests hands the channel-list reload to the BuketMatik plugin
// inside Enigma2 when the receiver's web interface cannot do it: no OpenWebif
// or WebInterface on the image, a password on it, or an error. The plugin
// asks for the pending request every few seconds (GET /api/reload-request),
// calls eDVBDB.reloadServicelist and reloadBouquets, and acknowledges it.
type reloadRequests struct {
	mu      sync.Mutex
	last    uint64    // number of the newest request
	pending uint64    // request the plugin has yet to carry out, 0 = none
	asked   time.Time // the plugin's last question
}

// ReloadRequest is the plugin's view: the request to carry out, 0 = none.
type ReloadRequest struct {
	Pending uint64 `json:"pending"`
}

// ReloadRequest answers the plugin's watcher and notes that it runs.
func (a *App) ReloadRequest() ReloadRequest {
	r := &a.reloads
	r.mu.Lock()
	defer r.mu.Unlock()
	r.asked = a.now()
	return ReloadRequest{Pending: r.pending}
}

// ReloadDone: the plugin reloaded the lists for request n. A newer request
// made meanwhile stays pending.
func (a *App) ReloadDone(n uint64) {
	r := &a.reloads
	r.mu.Lock()
	defer r.mu.Unlock()
	r.asked = a.now()
	if n != 0 && n == r.pending {
		r.pending = 0
	}
}

// reloadLists makes Enigma2 re-read the bouquets just written: through
// OpenWebif (or the classic WebInterface), otherwise through the plugin.
// The plugin's reload counts as done when its watcher runs; without it the
// web interface's error is returned, and the request still waits for the
// plugin's next start.
func (a *App) reloadLists(ctx context.Context, s Settings) error {
	w := a.webif(s)
	err := w.ReloadBouquets(ctx)
	r := &a.reloads
	r.mu.Lock()
	defer r.mu.Unlock()
	if err == nil {
		r.pending = 0 // nothing left for the plugin to do
		return nil
	}
	r.last++
	r.pending = r.last
	if r.asked.IsZero() || a.now().Sub(r.asked) > reloadWatcherAlive {
		return err
	}
	if w.Enabled() {
		a.log.Printf("lists: the web interface did not reload them (%v); the Enigma2 plugin does (request %d)", err, r.pending)
	}
	return nil
}
