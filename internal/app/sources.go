package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"strings"
	"time"

	"buketmatik/internal/fetch"
	"buketmatik/internal/i18n"
	"buketmatik/internal/playlist"
	"buketmatik/internal/redact"
	"buketmatik/internal/stalker"
)

type SourceInput struct {
	Name      string `json:"name"`
	Type      string `json:"type"`
	URL       string `json:"url"`
	EPGURL    string `json:"epgUrl"`
	Server    string `json:"server"`
	Username  string `json:"username"`
	Password  string `json:"password"`
	MAC       string `json:"mac"`
	Serial    string `json:"serial"`
	DeviceID  string `json:"deviceId"`
	DeviceID2 string `json:"deviceId2"`

	// Auto sets the automatic lists; nil leaves them as they are.
	Auto *AutoInput `json:"auto,omitempty"`
}

// AutoInput makes one list per provider group of a source and keeps them up
// to date: what <allbouquet>, <bouquetprefix>, <includegroups> and
// <excludegroups> do in config.xml. Groups are patterns with *, separated by
// commas.
type AutoInput struct {
	Enabled bool   `json:"enabled"`
	Prefix  string `json:"prefix"`
	Include string `json:"include"`
	Exclude string `json:"exclude"`
}

func validURL(u string) bool {
	p, err := url.Parse(u)
	return err == nil && (p.Scheme == "http" || p.Scheme == "https" || p.Scheme == "file") && (p.Host != "" || p.Scheme == "file")
}

func (in *SourceInput) validate() error {
	for _, f := range []*string{&in.Name, &in.URL, &in.EPGURL, &in.Server, &in.Username, &in.Password, &in.MAC, &in.Serial, &in.DeviceID, &in.DeviceID2} {
		*f = strings.TrimSpace(*f)
	}
	switch in.Type {
	case "m3u":
		if !validURL(in.URL) {
			return i18n.Error("A playlist link starting with http:// or https:// is needed")
		}
		in.Server, in.Username, in.Password = "", "", ""
	case "xtream":
		in.Server = playlist.NormalizeServer(in.Server)
		if !validURL(in.Server) || in.Username == "" || in.Password == "" {
			return i18n.Error("Xtream needs the server address, the username and the password")
		}
		in.URL = ""
	case "file":
		// The playlist itself arrives through AddUploadedSource/ReplaceUpload.
		in.URL, in.Server, in.Username, in.Password = "", "", "", ""
	case "stalker":
		if _, err := stalker.Candidates(in.Server); err != nil || in.Server == "" {
			return i18n.Error("The portal address is needed, for example http://portal.example/stalker_portal/c/")
		}
		mac, err := stalker.NormalizeMAC(in.MAC)
		if err != nil {
			return err
		}
		in.MAC, in.URL = mac, ""
		if !strings.Contains(in.Server, "://") {
			in.Server = "http://" + in.Server
		}
	default:
		return i18n.Error("Unknown playlist type")
	}
	if urls := playlist.SplitURLs(in.EPGURL); len(urls) > 0 {
		for _, u := range urls {
			if !validURL(u) {
				return errors.New(i18n.T("The programme guide link %q must start with http:// or https://", u))
			}
		}
		in.EPGURL = strings.Join(urls, ", ")
	}
	if in.Type != "stalker" {
		in.MAC, in.Serial, in.DeviceID, in.DeviceID2 = "", "", "", ""
	}
	if in.Name == "" {
		host := in.Server
		if in.Type == "m3u" {
			host = in.URL
		}
		if p, err := url.Parse(host); err == nil && p.Host != "" {
			in.Name = p.Hostname()
		} else {
			in.Name = i18n.T("Playlist")
		}
	}
	return nil
}

func (a *App) AddSource(in SourceInput) (*Source, error) {
	if err := in.validate(); err != nil {
		return nil, err
	}
	a.mu.Lock()
	s := &Source{ID: newID()}
	applyInput(s, in)
	a.st.Sources = append(a.st.Sources, s)
	a.save()
	cp := *s
	cp.Stalker = nil // the portal token never leaves the receiver
	a.mu.Unlock()
	a.load(s.ID)
	return &cp, nil
}

// load downloads a playlist that was just added or changed, in the
// background. Its automatic lists go to the TV right away: with them there
// is nothing left to do by hand.
func (a *App) load(id string) {
	a.bgWork.Add(1)
	go func() {
		defer a.bgWork.Done()
		a.refreshOrRetry(a.bg, []string{id})
		a.mu.Lock()
		s := a.source(id)
		send := s != nil && s.AutoBouquets && s.UpdatedAt != nil
		a.mu.Unlock()
		if send {
			a.applyIfDirty(a.bg)
		}
	}()
}

func applyInput(s *Source, in SourceInput) {
	before := stalkerFingerprint(*s)
	s.Name, s.Type, s.URL, s.EPGURL = in.Name, in.Type, in.URL, in.EPGURL
	s.Server, s.Username, s.Password = in.Server, in.Username, in.Password
	s.MAC, s.Serial, s.DeviceID, s.DeviceID2 = in.MAC, in.Serial, in.DeviceID, in.DeviceID2
	// A token belongs to one portal and one box identity.
	if stalkerFingerprint(*s) != before {
		s.Stalker = nil
	}
	if in.Auto != nil {
		s.AutoBouquets = in.Auto.Enabled
		s.BouquetName = strings.TrimSpace(in.Auto.Prefix)
		s.IncludeGroup = splitPatterns(in.Auto.Include)
		s.ExcludeGroup = splitPatterns(in.Auto.Exclude)
	}
}

func (a *App) UpdateSource(id string, in SourceInput) (*Source, error) {
	if err := in.validate(); err != nil {
		return nil, err
	}
	a.mu.Lock()
	s := a.source(id)
	if s == nil {
		a.mu.Unlock()
		return nil, ErrNotFound
	}
	// An uploaded playlist stays an uploaded playlist: switching type would
	// leave the source without anything to read.
	if (s.Type == "file") != (in.Type == "file") {
		a.mu.Unlock()
		return nil, i18n.Error("The type of an uploaded playlist cannot be changed — delete it and add it again")
	}
	applyInput(s, in)
	delete(a.catalogs, id)
	// New group rules apply to the channels already known at once.
	a.syncAutoBouquetsLocked(id)
	a.save()
	cp := *s
	cp.Stalker = nil // the portal token never leaves the receiver
	a.mu.Unlock()
	a.load(id)
	return &cp, nil
}

func (a *App) DeleteSource(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	kept := a.st.Sources[:0]
	found := false
	for _, s := range a.st.Sources {
		if s.ID == id {
			found = true
			continue
		}
		kept = append(kept, s)
	}
	if !found {
		return ErrNotFound
	}
	a.st.Sources = kept
	for _, b := range a.st.Bouquets {
		refs := b.Channels[:0]
		for _, r := range b.Channels {
			if r.Source != id {
				refs = append(refs, r)
			}
		}
		if len(refs) != len(b.Channels) {
			a.touch()
		}
		b.Channels = refs
	}
	a.forgetSourceLocked(id)
	delete(a.channels, id)
	delete(a.index, id)
	delete(a.stalkers, id)
	delete(a.catalogs, id)
	a.removeChannels(id)
	os.Remove(a.uploadPath(id))
	return a.save()
}

func (a *App) fetchOptions(s Settings, timeout time.Duration) fetch.Options {
	return fetch.Options{UserAgent: s.UserAgent, InsecureTLS: s.InsecureTLS, Timeout: timeout}
}

func (a *App) download(ctx context.Context, src Source, s Settings) (playlist.Result, error) {
	o := a.fetchOptions(s, 3*time.Minute)
	switch src.Type {
	case "m3u":
		rc, err := fetch.Open(ctx, o, src.URL)
		if err != nil {
			return playlist.Result{}, err
		}
		defer rc.Close()
		return playlist.ParseM3U(rc)
	case "file":
		rc, err := fetch.Open(ctx, o, "file://"+a.uploadPath(src.ID))
		if err != nil {
			return playlist.Result{}, i18n.Error("The playlist file is not on the receiver — upload it again")
		}
		defer rc.Close()
		return playlist.ParseM3U(rc)
	case "stalker":
		return a.fetchStalker(ctx, src)
	case "xtream":
		x := playlist.Xtream{Server: src.Server, Username: src.Username, Password: src.Password, Format: s.StreamFormat}
		return x.Fetch(ctx, o)
	}
	return playlist.Result{}, errors.New(i18n.T("Unknown type %q", src.Type))
}

// RefreshSource downloads a source again and swaps in the new channel list.
func (a *App) RefreshSource(ctx context.Context, id string) error {
	a.mu.Lock()
	src := a.source(id)
	if src == nil {
		a.mu.Unlock()
		return ErrNotFound
	}
	if src.Refreshing {
		a.mu.Unlock()
		return nil
	}
	src.Refreshing = true
	delete(a.catalogs, id)
	snapshot, settings := *src, a.st.Settings
	a.mu.Unlock()

	res, err := a.download(ctx, snapshot, settings)
	var acc *Account
	if err == nil {
		// The subscription costs one request; keep it fresh with each refresh.
		acc = a.fetchAccount(ctx, snapshot, settings)
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	src = a.source(id)
	if src == nil {
		return nil // deleted meanwhile
	}
	src.Refreshing = false
	if err != nil {
		// The error quotes the address, and with it the login.
		src.Error = redact.Text(err.Error())
		a.log.Printf("playlist %q: %v", src.Name, err)
		a.save()
		return err
	}
	now := time.Now()
	src.Error = ""
	src.UpdatedAt = &now
	src.ChannelCount = len(res.Channels)
	src.DetectedEPGURLs, src.DetectedEPGURL = res.EPGURLs, ""
	if acc != nil {
		src.Account = acc
	}

	if a.channelsChanged(id, res.Channels) && a.sourceInUse(id) {
		a.touch()
	}
	a.setChannels(id, res.Channels)
	a.syncAutoBouquetsLocked(id)
	if data, err := json.Marshal(res.Channels); err == nil && !a.frozen.Load() {
		if err := a.writeChannels(id, data); err != nil {
			a.log.Printf("could not save the channels: %v", err)
		}
	}
	a.log.Printf("playlist %q updated: %d channels", src.Name, len(res.Channels))
	return a.save()
}

// channelsChanged tells whether the bouquets would change. The archive is
// left out: it plays from the TV catalog only, and its pointer would make
// every refresh look like a change.
func (a *App) channelsChanged(sourceID string, next []playlist.Channel) bool {
	prev := a.channels[sourceID]
	if len(prev) != len(next) {
		return true
	}
	for i := range prev {
		p, n := prev[i], next[i]
		p.Catchup, n.Catchup = nil, nil
		if p != n {
			return true
		}
	}
	return false
}

func (a *App) sourceInUse(sourceID string) bool {
	for _, b := range a.st.Bouquets {
		for _, r := range b.Channels {
			if r.Source == sourceID {
				return true
			}
		}
	}
	return false
}

// ---- browsing ----

type Group struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// noGroup names the group of channels that have none. It is also a key: the
// web UI sends it back to filter, and automatic bouquets are made per group.
func noGroup() string { return i18n.T("No group") }

func (a *App) Groups(sourceID string) ([]Group, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.source(sourceID) == nil {
		return nil, ErrNotFound
	}
	pos := map[string]int{}
	groups := []Group{}
	none := noGroup()
	for _, c := range a.channels[sourceID] {
		g := c.Group
		if g == "" {
			g = none
		}
		i, ok := pos[g]
		if !ok {
			i = len(groups)
			pos[g] = i
			groups = append(groups, Group{Name: g})
		}
		groups[i].Count++
	}
	return groups, nil
}

type ChannelView struct {
	Source string `json:"source"`
	ID     string `json:"id"`
	Name   string `json:"name"`
	Group  string `json:"group"`
	Logo   string `json:"logo,omitempty"`
}

type ChannelPage struct {
	Items []ChannelView `json:"items"`
	Total int           `json:"total"`
}

// Channels lists channels of one source (or all sources when sourceID is
// empty), optionally narrowed to a group and a search query: limit of them
// (0: all) after the first offset.
func (a *App) Channels(sourceID, group, query string, offset, limit int) ChannelPage {
	a.mu.Lock()
	defer a.mu.Unlock()
	q := strings.ToLower(strings.TrimSpace(query))
	page := ChannelPage{Items: []ChannelView{}}
	none := noGroup()
	for _, s := range a.st.Sources {
		if sourceID != "" && s.ID != sourceID {
			continue
		}
		for _, c := range a.channels[s.ID] {
			g := c.Group
			if g == "" {
				g = none
			}
			if group != "" && g != group {
				continue
			}
			if q != "" && !strings.Contains(strings.ToLower(c.Name), q) {
				continue
			}
			if page.Total++; page.Total <= offset {
				continue
			}
			if limit <= 0 || len(page.Items) < limit {
				page.Items = append(page.Items, ChannelView{Source: s.ID, ID: c.ID, Name: c.Name, Group: g, Logo: c.Logo})
			}
		}
	}
	return page
}
