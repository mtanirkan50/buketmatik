// Package app holds BuketMatik's state (sources, bouquets, settings) and the
// workflows around it: refreshing playlists, pushing bouquets to Enigma2 and
// building the EPG.
package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"buketmatik/internal/enigma"
	"buketmatik/internal/i18n"
	"buketmatik/internal/playlist"
	"buketmatik/internal/stalker"
)

var ErrNotFound = i18n.Error("Not found")

type Config struct {
	DataDir      string
	E2Dir        string
	EPGImportDir string
	PluginDir    string // where Enigma2 plugins live, to detect EPGImport
	PublicURL    string // how EPGImport on the box reaches us
	Port         string // web UI port, for the tablet address
	// PiconCandidates overrides the folders searched for picons (tests, dev).
	PiconCandidates []string
	Version         string
	// TMDB API and picture CDN bases; empty means the real ones (tests use fakes).
	TMDBAPIBase   string
	TMDBImageBase string
	// ConfigFile is config.xml; a file uploaded in the web interface is
	// saved there, so the receiver keeps it like one copied by hand.
	ConfigFile string
}

type Settings struct {
	ServiceType   int    `json:"serviceType"`   // 4097 GStreamer, 5001/5002 ServiceApp
	StreamFormat  string `json:"streamFormat"`  // Xtream: ts | m3u8
	RefreshHour   int    `json:"refreshHour"`   // -1 disables the nightly refresh
	BouquetsOnTop bool   `json:"bouquetsOnTop"` // our bouquets before or after the existing ones
	WebifURL      string `json:"webifUrl"`
	WebifUser     string `json:"webifUser"`
	WebifPassword string `json:"webifPassword"`
	InsecureTLS   bool   `json:"insecureTls"`
	UserAgent     string `json:"userAgent"`
	Picons        bool   `json:"picons"`   // channel logos as Enigma2 picons
	PiconDir      string `json:"piconDir"` // "" = find the folder Enigma2 uses
}

func DefaultSettings() Settings {
	return Settings{
		ServiceType:   4097,
		StreamFormat:  "ts",
		RefreshHour:   4,
		BouquetsOnTop: true,
		WebifURL:      "http://127.0.0.1",
		UserAgent:     "VLC/3.0.20 LibVLC/3.0.20",
		Picons:        true,
	}
}

func (s *Settings) normalize() {
	switch s.ServiceType {
	case 4097, 5001, 5002:
	default:
		s.ServiceType = 4097
	}
	if s.StreamFormat != "m3u8" {
		s.StreamFormat = "ts"
	}
	if s.RefreshHour < -1 || s.RefreshHour > 23 {
		s.RefreshHour = 4
	}
}

type Source struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Type     string `json:"type"` // m3u | file | xtream | stalker
	URL      string `json:"url,omitempty"`
	EPGURL   string `json:"epgUrl,omitempty"`
	Server   string `json:"server,omitempty"` // Xtream server or Stalker portal
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`

	// Stalker portal identity; see internal/stalker.
	MAC       string           `json:"mac,omitempty"`
	Serial    string           `json:"serial,omitempty"`
	DeviceID  string           `json:"deviceId,omitempty"`
	DeviceID2 string           `json:"deviceId2,omitempty"`
	Stalker   *stalker.Session `json:"stalker,omitempty"`
	Account   *Account         `json:"account,omitempty"`

	DetectedEPGURLs []string `json:"detectedEpgUrls,omitempty"`
	// DetectedEPGURL is the single-guide field of v0.1 states; read only.
	DetectedEPGURL string     `json:"detectedEpgUrl,omitempty"`
	ChannelCount   int        `json:"channelCount"`
	UpdatedAt      *time.Time `json:"updatedAt,omitempty"`
	Error          string     `json:"error,omitempty"`
	Refreshing     bool       `json:"refreshing"`

	// Set for sources declared in config.xml (see provision.go): the
	// <supplier> name it came from and how its bouquets are made.
	Provisioned  string   `json:"provisioned,omitempty"`
	AutoBouquets bool     `json:"autoBouquets,omitempty"`
	IncludeGroup []string `json:"includeGroups,omitempty"`
	ExcludeGroup []string `json:"excludeGroups,omitempty"`
	BouquetName  string   `json:"bouquetName,omitempty"` // prefix for the automatic bouquets
}

// epgURLs lists the guides to try, best first: the ones typed by the user
// win over the ones the playlist or provider advertises.
func (s *Source) epgURLs() []string {
	if s.EPGURL != "" {
		return playlist.SplitURLs(s.EPGURL)
	}
	if len(s.DetectedEPGURLs) > 0 {
		return s.DetectedEPGURLs
	}
	return playlist.SplitURLs(s.DetectedEPGURL)
}

type ChannelRef struct {
	Source string `json:"source"`
	ID     string `json:"id"`
	Name   string `json:"name"`
}

func (r ChannelRef) key() string { return r.Source + "/" + r.ID }

type Bouquet struct {
	ID       string       `json:"id"`
	Name     string       `json:"name"`
	Channels []ChannelRef `json:"channels"`

	// Automatic bouquets mirror one provider group of a config.xml source
	// and are rebuilt with every refresh.
	AutoSource string `json:"autoSource,omitempty"`
	AutoGroup  string `json:"autoGroup,omitempty"`
}

type EPGStatus struct {
	Running    bool       `json:"running"`
	UpdatedAt  *time.Time `json:"updatedAt,omitempty"`
	Error      string     `json:"error,omitempty"`
	Wanted     int        `json:"wanted"`
	Matched    int        `json:"matched"`
	Programmes int        `json:"programmes"`
	Sig        string     `json:"sig,omitempty"`
}

type State struct {
	Sources         []*Source   `json:"sources"`
	Bouquets        []*Bouquet  `json:"bouquets"`
	Settings        Settings    `json:"settings"`
	Dirty           bool        `json:"dirty"`
	LastApply       *time.Time  `json:"lastApply,omitempty"`
	LastApplyError  string      `json:"lastApplyError,omitempty"`
	LastAutoRefresh *time.Time  `json:"lastAutoRefresh,omitempty"`
	EPG             EPGStatus   `json:"epg"`
	Picons          PiconStatus `json:"picons"`
	// TMDB holds the user's API key. State is never served as-is: the API
	// shows TMDBStatus, and PUT /api/settings replaces Settings only.
	TMDB TMDBConfig `json:"tmdb"`

	// ProvisionHash is the config.xml content last applied: the file is
	// applied again only when it changes, so edits made on the tablet stay.
	ProvisionHash  string `json:"provisionHash,omitempty"`
	ProvisionError string `json:"provisionError,omitempty"`
}

type App struct {
	cfg Config
	log *log.Logger
	bg  context.Context

	mu       sync.Mutex
	st       State
	channels map[string][]playlist.Channel // by source id
	index    map[string]map[string]int     // source id -> channel id -> position
	seq      uint64                        // bumped on every change that affects the TV

	applyMu         sync.Mutex
	epgMu           sync.Mutex
	piconMu         sync.Mutex
	catalogPosterMu sync.Mutex    // the slow artwork re-encode, one at a time
	artworkSlots    chan struct{} // concurrent artwork downloads
	refreshingAll   atomic.Bool
	stalkers        map[string]*stalkerEntry // by source id
	catalogs        map[string]*catalogStore // transient Stalker browser metadata
	lib             library                  // favorites and recents of the TV catalog, see library.go
	libWriteMu      sync.Mutex               // one library.json write at a time
	bgWork          sync.WaitGroup           // background EPG builds, so tests and shutdown can wait
	tmdbs           tmdbService              // optional TMDB decoration, see tmdb.go
	guide           guideIndex               // programmes for the TV catalog, see guide.go
	clock           func() time.Time         // tests move time; nil is time.Now
	writtenType     int                      // service type of the bouquets last written, see player.go
	reloads         reloadRequests           // channel-list reloads left to the Enigma2 plugin, see reload.go
}

func New(cfg Config, defaults Settings, logger *log.Logger) (*App, error) {
	a := &App{
		cfg:      cfg,
		log:      logger,
		bg:       context.Background(),
		channels: map[string][]playlist.Channel{},
		index:    map[string]map[string]int{},
		stalkers: map[string]*stalkerEntry{},

		artworkSlots: make(chan struct{}, artworkFetchers),
	}
	if err := os.MkdirAll(filepath.Join(cfg.DataDir, "channels"), 0o755); err != nil {
		return nil, err
	}
	a.st.Settings = defaults
	if err := a.loadState(); err != nil {
		return nil, err
	}
	a.st.Settings.normalize()
	a.st.EPG.Running = false
	a.st.Picons.Running = false
	for _, s := range a.st.Sources {
		s.Refreshing = false
		a.loadChannels(s.ID)
	}
	if err := a.loadLibrary(); err != nil {
		return nil, err
	}
	if len(a.st.Bouquets) == 0 {
		a.st.Bouquets = []*Bouquet{{ID: newID(), Name: FavoritesList()}}
	}
	a.localizeFavoritesLocked()
	return a, a.save()
}

// loadState reads state.json or, when a power cut left it unreadable, the
// previous version kept by save. An unreadable file is moved aside, never
// overwritten; if no copy is readable the service starts empty, so the WebUI
// stays reachable instead of the service exiting at every boot.
func (a *App) loadState() error {
	return loadRecovering(a, a.statePath(), "state", &a.st)
}

// loadRecovering reads a JSON file written by enigma.WriteFileAtomicBackup
// into v, falling back to the previous version; v keeps its defaults when
// neither copy is readable.
func loadRecovering[T any](a *App, path, what string, v *T) error {
	for _, p := range []string{path, path + ".bak"} {
		data, err := os.ReadFile(p)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		next := *v
		if err := json.Unmarshal(data, &next); err != nil {
			broken := asideName(p)
			os.Rename(p, broken)
			a.log.Printf("%s: file %s is damaged (%v) and was kept as %s", what, filepath.Base(p), err, filepath.Base(broken))
			continue
		}
		if p != path {
			a.log.Printf("%s: using the previous version %s", what, filepath.Base(p))
		}
		*v = next
		return nil
	}
	return nil
}

// asideName is a free name for keeping an unreadable file next to p.
func asideName(p string) string {
	base := fmt.Sprintf("%s.broken-%s", p, time.Now().Format("20060102-150405"))
	name := base
	for n := 2; ; n++ {
		if _, err := os.Lstat(name); os.IsNotExist(err) {
			return name
		}
		name = fmt.Sprintf("%s-%d", base, n)
	}
}

func (a *App) statePath() string { return filepath.Join(a.cfg.DataDir, "state.json") }

func (a *App) cachePath(sourceID string) string {
	return filepath.Join(a.cfg.DataDir, "channels", sourceID+".json")
}

// save persists state; callers hold a.mu.
func (a *App) save() error {
	data, err := json.MarshalIndent(&a.st, "", "  ")
	if err != nil {
		return err
	}
	if err := enigma.WriteFileAtomicBackup(a.statePath(), data); err != nil {
		a.log.Printf("could not save the state: %v", err)
		return err
	}
	return nil
}

func (a *App) loadChannels(sourceID string) {
	data, err := os.ReadFile(a.cachePath(sourceID))
	if err != nil {
		return
	}
	var chans []playlist.Channel
	if err := json.Unmarshal(data, &chans); err != nil {
		a.log.Printf("channel cache %s is damaged: %v", sourceID, err)
		return
	}
	a.setChannels(sourceID, chans)
}

func (a *App) setChannels(sourceID string, chans []playlist.Channel) {
	idx := make(map[string]int, len(chans))
	for i, c := range chans {
		idx[c.ID] = i
	}
	delete(a.catalogs, sourceID)
	a.channels[sourceID] = chans
	a.index[sourceID] = idx
}

func (a *App) channel(sourceID, id string) *playlist.Channel {
	i, ok := a.index[sourceID][id]
	if !ok {
		return nil
	}
	return &a.channels[sourceID][i]
}

func (a *App) source(id string) *Source {
	for _, s := range a.st.Sources {
		if s.ID == id {
			return s
		}
	}
	return nil
}

func (a *App) bouquet(id string) *Bouquet {
	for _, b := range a.st.Bouquets {
		if b.ID == id {
			return b
		}
	}
	return nil
}

// touch records a change that the TV does not know about yet.
func (a *App) touch() {
	a.seq++
	a.st.Dirty = true
}

func newID() string {
	b := make([]byte, 4)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// ---- read-only views for the API ----

type RefView struct {
	Source  string `json:"source"`
	ID      string `json:"id"`
	Name    string `json:"name"`
	Logo    string `json:"logo,omitempty"`
	Missing bool   `json:"missing,omitempty"`
}

type BouquetView struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Channels []RefView `json:"channels"`
	// Set for the bouquets config.xml keeps in step with a provider group:
	// the interface marks them, edits are replaced at the next refresh.
	AutoSource string `json:"autoSource,omitempty"`
	AutoGroup  string `json:"autoGroup,omitempty"`
}

type StateView struct {
	Version            string        `json:"version"`
	Sources            []*Source     `json:"sources"`
	Bouquets           []BouquetView `json:"bouquets"`
	Settings           Settings      `json:"settings"`
	Dirty              bool          `json:"dirty"`
	LastApply          *time.Time    `json:"lastApply,omitempty"`
	LastApplyError     string        `json:"lastApplyError,omitempty"`
	EPG                EPGStatus     `json:"epg"`
	EPGImportInstalled bool          `json:"epgImportInstalled"`
	Picons             PiconStatus   `json:"picons"`
	TabletURL          string        `json:"tabletUrl,omitempty"`
	// ServiceAppInstalled tells the settings page whether players 5001/5002
	// can work; without it the bouquets use 4097 (see player.go).
	ServiceAppInstalled bool `json:"serviceAppInstalled"`
	// ConfigManaged: config.xml sets this receiver up (see provision.go).
	ConfigManaged bool `json:"configManaged"`
}

func (a *App) View() StateView {
	urls := a.TabletURLs()
	a.mu.Lock()
	defer a.mu.Unlock()
	v := StateView{
		Version:             a.cfg.Version,
		Sources:             make([]*Source, len(a.st.Sources)),
		Settings:            a.st.Settings,
		Dirty:               a.st.Dirty,
		LastApply:           a.st.LastApply,
		LastApplyError:      a.st.LastApplyError,
		EPG:                 a.st.EPG,
		EPGImportInstalled:  a.epgImportInstalled(),
		Picons:              a.st.Picons,
		ServiceAppInstalled: a.serviceAppInstalled(),
		ConfigManaged:       a.st.ProvisionHash != "",
	}
	if len(urls) > 0 {
		v.TabletURL = urls[0]
	}
	for i, s := range a.st.Sources {
		cp := *s
		// The portal session token stays on the receiver: the interface
		// never needs it, and it lets anyone act as this box on the portal.
		cp.Stalker = nil
		v.Sources[i] = &cp
	}
	for _, b := range a.st.Bouquets {
		bv := BouquetView{ID: b.ID, Name: b.Name, Channels: make([]RefView, 0, len(b.Channels)),
			AutoSource: b.AutoSource, AutoGroup: b.AutoGroup}
		for _, r := range b.Channels {
			rv := RefView{Source: r.Source, ID: r.ID, Name: r.Name}
			if ch := a.channel(r.Source, r.ID); ch != nil {
				rv.Name, rv.Logo = ch.Name, ch.Logo
			} else {
				rv.Missing = true
			}
			bv.Channels = append(bv.Channels, rv)
		}
		v.Bouquets = append(v.Bouquets, bv)
	}
	return v
}

func (a *App) epgImportInstalled() bool {
	if a.cfg.PluginDir != "" {
		if _, err := os.Stat(filepath.Join(a.cfg.PluginDir, "EPGImport")); err == nil {
			return true
		}
	}
	st, err := os.Stat(a.cfg.EPGImportDir)
	return err == nil && st.IsDir()
}
