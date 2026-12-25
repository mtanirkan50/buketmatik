package app

import (
	"context"
	"errors"
	"net"
	"net/url"
	"slices"
	"time"

	"buketmatik/internal/box"
	"buketmatik/internal/enigma"
)

// What the service does by itself: the nightly refresh and what was missed
// while the receiver was off, retries when the network was not there, the
// clock after a cold start, and the check for a new version.

func (a *App) Start(ctx context.Context) {
	a.bg = ctx
	a.bgWork.Add(1)
	go func() {
		defer a.bgWork.Done()
		a.LoadGuides()
	}()
	go a.scheduler(ctx)
}

func pause(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

func (a *App) scheduler(ctx context.Context) {
	// Give the network and Enigma2 a moment after boot.
	if !pause(ctx, 20*time.Second) {
		return
	}
	a.afterStart(ctx)
	if !pause(ctx, 20*time.Second) {
		return
	}
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		a.tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// afterStart finishes what an installation or an update left to do.
func (a *App) afterStart(ctx context.Context) {
	a.loadMissing(ctx)
	a.mu.Lock()
	// Lists that an older version wrote, or that a removal of the package
	// took off the TV while the settings stayed, go to the TV again. So do
	// lists that lead to the port the service had before.
	again := a.st.LastApply != nil && (a.st.BouquetFormat != enigma.BouquetFormat || a.portMoved())
	if again {
		a.touch()
	}
	a.mu.Unlock()
	if again {
		a.log.Print("lists: sending them to the TV again")
		if err := a.Apply(ctx); err != nil {
			a.log.Printf("lists: %v", err)
		}
	}
	a.freshInstall(ctx)
}

// portMoved: the lists on the TV name another port of this service, in the
// addresses of portal channels; callers hold a.mu.
func (a *App) portMoved() bool {
	return a.st.WrittenPort != "" && a.st.WrittenPort != a.cfg.Port &&
		slices.ContainsFunc(a.st.Sources, func(s *Source) bool { return s.Type == "stalker" })
}

func (a *App) tick(ctx context.Context) {
	a.checkPlayer(ctx)
	a.playerWanted()
	a.pickUp(ctx)
	a.mu.Lock()
	a.localizeFavoritesLocked() // the menu language may have changed
	a.mu.Unlock()
	if a.clockWrong() && !a.fixClock(ctx) {
		return // nothing below makes sense without the time
	}
	a.refreshIfDue(ctx)
	a.matchIfDue(ctx)
	a.updateIfDue(ctx)
	a.keepCopyIfDue()
}

// refreshDue: the refresh hour of today, or of yesterday when it is still
// ahead, has passed since the last run. A receiver that is off at night
// catches up as soon as it is on.
func refreshDue(last *time.Time, now time.Time, hour int) bool {
	if hour < 0 {
		return false
	}
	slot := time.Date(now.Year(), now.Month(), now.Day(), hour, 0, 0, 0, now.Location())
	if slot.After(now) {
		slot = slot.AddDate(0, 0, -1)
	}
	// A last run "in the future" was stamped by a wrong clock.
	return last == nil || last.Before(slot) || last.After(now.Add(clockSlack))
}

// refreshRetry are the playlists whose download failed because of the
// network. They are tried again a few times; an answer of the provider,
// even a refusal, is not: many count or limit the downloads.
type refreshRetry struct {
	ids  []string
	at   time.Time
	step int
}

var retryAfter = []time.Duration{2 * time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour}

func networkTrouble(err error) bool {
	var asked *url.Error
	var dns *net.DNSError
	var op *net.OpError
	return errors.As(err, &asked) || errors.As(err, &dns) || errors.As(err, &op)
}

func (a *App) refreshIfDue(ctx context.Context) {
	now := a.now()
	a.mu.Lock()
	due := refreshDue(a.st.LastAutoRefresh, now, a.st.Settings.RefreshHour)
	var ids []string
	step := 0
	switch {
	case due:
		for _, s := range a.st.Sources {
			ids = append(ids, s.ID)
		}
		a.st.LastAutoRefresh = &now
		a.save()
	case len(a.retry.ids) > 0 && !now.Before(a.retry.at):
		ids, step = a.retry.ids, a.retry.step
	}
	a.mu.Unlock()
	if len(ids) == 0 {
		return
	}
	a.log.Printf("automatic refresh: %d playlist(s)", len(ids))
	failed := a.refresh(ctx, ids)
	a.mu.Lock()
	a.retry = refreshRetry{}
	if len(failed) > 0 && step < len(retryAfter) {
		a.retry = refreshRetry{ids: failed, at: a.now().Add(retryAfter[step]), step: step + 1}
		a.log.Printf("automatic refresh: %d playlist(s) again in %s", len(failed), retryAfter[step])
	}
	a.mu.Unlock()
	if len(failed) == len(ids) {
		return // nothing new for the TV, and most likely no network
	}
	a.publish(ctx)
}

// refresh downloads the playlists one after another and returns the ones
// the network kept away.
func (a *App) refresh(ctx context.Context, ids []string) (failed []string) {
	for _, id := range ids {
		if err := a.RefreshSource(ctx, id); err != nil && networkTrouble(err) {
			failed = append(failed, id)
		}
	}
	return failed
}

// refreshOrRetry is refresh for playlists that were just added: right after
// boot the network may not be there yet.
func (a *App) refreshOrRetry(ctx context.Context, ids []string) {
	if failed := a.refresh(ctx, ids); len(failed) > 0 {
		a.mu.Lock()
		a.retry = refreshRetry{ids: failed, at: a.now().Add(retryAfter[0]), step: 1}
		a.mu.Unlock()
	}
}

// publish brings the TV up to date after a refresh: stream addresses may
// have changed.
func (a *App) publish(ctx context.Context) {
	a.mu.Lock()
	dirty := a.st.Dirty
	a.mu.Unlock()
	if dirty {
		if err := a.Apply(ctx); err != nil {
			a.log.Printf("automatic refresh: %v", err)
		}
		return
	}
	a.RebuildEPG(ctx, true)
	a.SyncPicons(ctx, false)
}

// ---- clock ----

// timeServers answer the time without knowing anyone.
var timeServers = []string{"pool.ntp.org", "time.google.com", "time.cloudflare.com"}

const clockEvery = 5 * time.Minute

// fixClock asks the network for the time when the receiver's clock is
// before this version was even built. That happens to receivers without a
// battery clock and without a satellite signal: https downloads fail then.
// A clock that is merely a little off is none of the service's business.
func (a *App) fixClock(ctx context.Context) bool {
	if !a.clockAsked.IsZero() && time.Since(a.clockAsked) < clockEvery { // monotonic: right even if the clock jumps
		return false
	}
	a.clockAsked = time.Now()
	a.log.Printf("clock: %s cannot be right, asking the network", a.now().Format("2006-01-02 15:04"))
	t, err := box.NetworkTime(ctx, timeServers...)
	if err == nil && (t.Before(a.cfg.BuildDate.Add(-clockSlack)) || t.After(a.cfg.BuildDate.AddDate(30, 0, 0))) {
		err = errors.New("the answer is no better: " + t.Format(time.RFC3339))
	}
	if err == nil {
		err = box.SetClock(t)
	}
	if err != nil {
		a.log.Printf("clock: %v", err)
		return false
	}
	a.log.Printf("clock: set to %s", a.now().Format("2006-01-02 15:04:05 MST"))
	return !a.clockWrong()
}
