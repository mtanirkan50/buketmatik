package app

import (
	"context"
	"fmt"
	"net"
	"sort"
	"strings"
	"time"

	"buketmatik/internal/i18n"
	"buketmatik/internal/selfupdate"
)

// ---- where the tablet finds us ----

type ifaceAddr struct {
	Name string
	IP   net.IP
}

func ifaceRank(name string) int {
	switch {
	case strings.HasPrefix(name, "eth"), strings.HasPrefix(name, "en"):
		return 0
	case strings.HasPrefix(name, "wlan"), strings.HasPrefix(name, "wl"), strings.HasPrefix(name, "ra"):
		return 1
	}
	return 2
}

var virtualIfaces = []string{"lo", "docker", "veth", "br-", "tun", "tap", "tailscale", "utun", "wg", "zt"}

// pickAddresses orders the receiver's IPv4 addresses the way a person would
// look for them: wired first, then Wi-Fi; VPN and container bridges never.
func pickAddresses(addrs []ifaceAddr) []string {
	var keep []ifaceAddr
	for _, a := range addrs {
		ip := a.IP.To4()
		if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
			continue
		}
		virtual := false
		for _, p := range virtualIfaces {
			if strings.HasPrefix(a.Name, p) {
				virtual = true
			}
		}
		if !virtual {
			keep = append(keep, ifaceAddr{a.Name, ip})
		}
	}
	sort.SliceStable(keep, func(i, j int) bool { return ifaceRank(keep[i].Name) < ifaceRank(keep[j].Name) })
	out := make([]string, len(keep))
	for i, a := range keep {
		out[i] = a.IP.String()
	}
	return out
}

func lanAddresses() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var all []ifaceAddr
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok {
				all = append(all, ifaceAddr{iface.Name, n.IP})
			}
		}
	}
	return pickAddresses(all)
}

// TabletURLs are the addresses to open on the tablet, best first.
func (a *App) TabletURLs() []string {
	var urls []string
	for _, ip := range lanAddresses() {
		urls = append(urls, fmt.Sprintf("http://%s:%s", ip, a.cfg.Port))
	}
	return urls
}

// ---- compact status for the on-TV plugin ----

// Summary is what the Enigma2 plugin shows. Texts are ready to display so the
// plugin, which runs inside Enigma2, stays as simple as possible.
type Summary struct {
	Version         string   `json:"version"`
	URL             string   `json:"url"`
	URLs            []string `json:"urls"`
	Sources         int      `json:"sources"`
	Bouquets        int      `json:"bouquets"`
	Channels        int      `json:"channels"`
	Busy            bool     `json:"busy"`
	Refreshing      bool     `json:"refreshing"`
	LastRefreshText string   `json:"lastRefreshText"`
	Dirty           bool     `json:"dirty"`
	LastApplyText   string   `json:"lastApplyText"`
	LastApplyError  string   `json:"lastApplyError,omitempty"`
	EPGText         string   `json:"epgText"`
	Subscription    string   `json:"subscription,omitempty"` // nearest expiry
	Problems        []string `json:"problems"`
	// Fixes names, for a line of Problems, what helps: the web interface
	// puts a button for it next to the line.
	Fixes map[string]string `json:"fixes,omitempty"`
	// Update is a newer version that can be installed, "" when there is none.
	Update string `json:"update,omitempty"`
}

// trouble is a line of Problems and what helps against it: one of the fix
// names, or "" when the text says it all.
type trouble struct{ text, fix string }

const (
	fixApply      = "apply"       // send the lists again
	fixAllLists   = "all-lists"   // switch on "multiple bouquets"
	fixRestartGUI = "restart-gui" // restart the receiver's interface
	fixServiceApp = "serviceapp"  // install it
	fixSources    = "sources"     // pages of the web interface
	fixSettings   = "settings"
	fixSystem     = "system"
)

func (s *Summary) problem(t trouble) {
	s.Problems = append(s.Problems, t.text)
	if t.fix != "" {
		if s.Fixes == nil {
			s.Fixes = map[string]string{}
		}
		s.Fixes[t.text] = t.fix
	}
}

// humanWhen says when something happened the way the tablet UI does.
func humanWhen(t, now time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return i18n.T("just now")
	case d < time.Hour:
		n := int(d.Minutes())
		return i18n.N(n, "%d minute ago", "%d minutes ago", n)
	}
	clock := t.Format("15:04")
	y1, m1, d1 := t.Date()
	y2, m2, d2 := now.Date()
	if y1 == y2 && m1 == m2 && d1 == d2 {
		return i18n.T("today at %s", clock)
	}
	if yy, ym, yd := now.AddDate(0, 0, -1).Date(); y1 == yy && m1 == ym && d1 == yd {
		return i18n.T("yesterday at %s", clock)
	}
	return i18n.T("%[1]s at %[2]s", dayMonth(t), clock)
}

// dayMonth is a date without the year: "5 March", "5 Mart", "5. März".
func dayMonth(t time.Time) string {
	return i18n.T("%[1]d %[2]s", t.Day(), i18n.MonthName(t.Month()))
}

// fullDate is a date with the year: "5 March 2027", "5 Mart 2027",
// "5. März 2027".
func fullDate(t time.Time) string {
	return i18n.T("%[1]d %[2]s %[3]d", t.Day(), i18n.MonthName(t.Month()), t.Year())
}

func (a *App) Summary() Summary {
	urls := a.TabletURLs()
	receiver := a.systemProblems()
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	s := Summary{
		Version:        a.cfg.Version,
		URLs:           urls,
		Sources:        len(a.st.Sources),
		Bouquets:       len(a.st.Bouquets),
		Dirty:          a.st.Dirty,
		LastApplyError: a.st.LastApplyError,
		Refreshing:     a.refreshingAll.Load(),
		Problems:       []string{},
	}
	if len(urls) > 0 {
		s.URL = urls[0]
	}
	var newest, soonest *time.Time
	for _, src := range a.st.Sources {
		if src.Refreshing {
			s.Refreshing = true
		}
		if src.UpdatedAt != nil && (newest == nil || src.UpdatedAt.After(*newest)) {
			newest = src.UpdatedAt
		}
		if src.Error != "" {
			s.problem(trouble{i18n.T("“%[1]s”: %[2]s", src.Name, src.Error), fixSources})
		}
		warnings, expiry := accountWarnings(src, now)
		for _, w := range warnings {
			s.problem(trouble{w, fixSources})
		}
		if expiry != "" && (soonest == nil || src.Account.Expires.Before(*soonest)) {
			soonest = src.Account.Expires
			s.Subscription = expiry
			if len(a.st.Sources) > 1 {
				s.Subscription = i18n.T("“%[1]s” %[2]s", src.Name, expiry)
			}
		}
	}
	if newest != nil {
		s.LastRefreshText = humanWhen(*newest, now)
	}
	seen := map[string]bool{}
	for _, b := range a.st.Bouquets {
		for _, r := range b.Channels {
			if !seen[r.key()] && a.channel(r.Source, r.ID) != nil {
				seen[r.key()] = true
			}
		}
	}
	s.Channels = len(seen)
	if a.st.LastApply != nil {
		s.LastApplyText = humanWhen(*a.st.LastApply, now)
	}
	if a.st.LastApplyError != "" {
		s.problem(trouble{i18n.T("Send to TV: %s", a.st.LastApplyError), fixApply})
	}
	if a.st.ProvisionError != "" {
		s.problem(trouble{"config.xml: " + a.st.ProvisionError, fixSettings})
	}
	if t := a.playerTrouble(a.st.Settings); t.text != "" {
		s.problem(t)
	}
	e := a.st.EPG
	switch {
	case e.Running:
		s.EPGText = i18n.T("updating…")
	case e.UpdatedAt != nil && e.Wanted > 0:
		s.EPGText = i18n.N(e.Wanted, "for %[1]d of %[2]d channel, updated %[3]s", "for %[1]d of %[2]d channels, updated %[3]s",
			e.Matched, e.Wanted, humanWhen(*e.UpdatedAt, now))
	case e.UpdatedAt != nil && s.Channels > 0:
		// The lists have channels, but no playlist gives a guide for them.
		s.EPGText = i18n.T("no guide link for the channels in the lists")
	case e.UpdatedAt != nil:
		s.EPGText = i18n.T("no channels in the lists yet")
	default:
		s.EPGText = i18n.T("not loaded yet")
	}
	if e.Error != "" {
		s.problem(trouble{i18n.T("Programme guide: %s", e.Error), fixSettings})
	}
	for _, t := range receiver {
		s.problem(t)
	}
	if selfupdate.Newer(a.st.Update.Latest, a.cfg.Version) && a.st.Settings.AutoUpdate != "off" {
		s.Update = a.st.Update.Latest
	}
	s.Busy = s.Refreshing || e.Running
	return s
}

// ---- refresh everything on request ----

// RefreshAll re-downloads every playlist and pushes the result to the TV,
// the same as the nightly run but on demand (the plugin's yellow button).
// It returns false when a run is already in progress.
func (a *App) RefreshAll(ctx context.Context) bool {
	if !a.refreshingAll.CompareAndSwap(false, true) {
		return false
	}
	go func() {
		defer a.refreshingAll.Store(false)
		a.mu.Lock()
		ids := make([]string, 0, len(a.st.Sources))
		for _, s := range a.st.Sources {
			ids = append(ids, s.ID)
		}
		a.mu.Unlock()
		for _, id := range ids {
			a.RefreshSource(ctx, id)
		}
		if err := a.Apply(ctx); err != nil {
			a.log.Printf("refresh on request: %v", err)
		}
	}()
	return true
}
