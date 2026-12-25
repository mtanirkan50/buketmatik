package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"buketmatik/internal/box"
	"buketmatik/internal/i18n"
)

// config.xml lets an image or an installer set BuketMatik up without the
// tablet, in the spirit of e2m3u2bouquet's config.xml:
//
//	<config>
//	  <language>auto</language>       <!-- auto | tr | de | en -->
//	  <streamtype>5002</streamtype>   <!-- 4097 GStreamer, 5001 gstplayer, 5002 exteplayer3 -->
//	  <refreshhour>4</refreshhour>    <!-- -1 = no nightly refresh -->
//	  <bouquettop>0</bouquettop>      <!-- 1 = IPTV bouquets above the satellite ones -->
//	  <picons>1</picons>
//	  <supplier>
//	    <name>My IPTV</name>
//	    <enabled>1</enabled>
//	    <type>stalker</type>          <!-- stalker | xtream | m3u -->
//	    <portal>http://portal.example/c/</portal>
//	    <mac>00:1A:79:12:34:56</mac>  <!-- or "auto": the receiver's own MAC -->
//	    <allbouquet>1</allbouquet>    <!-- one bouquet per provider group -->
//	    <includegroups>TR*, Sport*</includegroups>
//	    <excludegroups>*XXX*</excludegroups>
//	  </supplier>
//	</config>
//
// The file is applied when its content changes (and on the first start), so
// what is changed on the tablet afterwards stays until config.xml changes.
// Suppliers are matched by <name>; one removed from the file, or set to
// <enabled>0</enabled>, is removed from BuketMatik with its bouquets.

// ProvisionConfig is the parsed config.xml. Optional numbers stay strings so
// that a missing element leaves the current setting alone.
type ProvisionConfig struct {
	XMLName      xml.Name            `xml:"config"`
	Language     string              `xml:"language,omitempty"`
	StreamType   string              `xml:"streamtype,omitempty"`
	RefreshHour  string              `xml:"refreshhour,omitempty"`
	BouquetTop   string              `xml:"bouquettop,omitempty"`
	Picons       string              `xml:"picons,omitempty"`
	EPGDays      string              `xml:"epgdays,omitempty"`
	UserAgent    string              `xml:"useragent,omitempty"`
	StreamFormat string              `xml:"streamformat,omitempty"`
	InsecureTLS  string              `xml:"insecuretls,omitempty"`
	AutoUpdate   string              `xml:"autoupdate,omitempty"`
	Suppliers    []ProvisionSupplier `xml:"supplier"`
}

type ProvisionSupplier struct {
	Name          string `xml:"name"`
	Enabled       string `xml:"enabled,omitempty"`
	Type          string `xml:"type,omitempty"`
	Portal        string `xml:"portal,omitempty"`
	Server        string `xml:"server,omitempty"`
	M3UURL        string `xml:"m3uurl,omitempty"`
	EPGURL        string `xml:"epgurl,omitempty"`
	Username      string `xml:"username,omitempty"`
	Password      string `xml:"password,omitempty"`
	MAC           string `xml:"mac,omitempty"`
	Serial        string `xml:"serial,omitempty"`
	DeviceID      string `xml:"deviceid,omitempty"`
	DeviceID2     string `xml:"deviceid2,omitempty"`
	AllBouquet    string `xml:"allbouquet,omitempty"`
	BouquetPrefix string `xml:"bouquetprefix,omitempty"`
	IncludeGroups string `xml:"includegroups,omitempty"`
	ExcludeGroups string `xml:"excludegroups,omitempty"`
}

// BoxMACPath is where <mac>auto</mac> reads the receiver's own address.
var BoxMACPath = "/sys/class/net/eth0/address"

func ownMAC() string {
	if b, err := os.ReadFile(BoxMACPath); err == nil {
		return strings.TrimSpace(string(b))
	}
	return box.MAC("/")
}

// ParseProvision reads config.xml content.
func ParseProvision(data []byte) (ProvisionConfig, error) {
	var c ProvisionConfig
	if err := xml.Unmarshal(data, &c); err != nil {
		return c, fmt.Errorf(i18n.T("The file is not valid XML: %w"), err)
	}
	seen := map[string]bool{}
	for i, s := range c.Suppliers {
		name := strings.TrimSpace(s.Name)
		if name == "" {
			return c, errors.New(i18n.T("<supplier> number %d has no <name>", i+1))
		}
		key := strings.ToLower(name)
		if seen[key] {
			return c, errors.New(i18n.T("The <supplier> “%s” appears twice", name))
		}
		seen[key] = true
	}
	return c, nil
}

func xmlBool(s string) (value, set bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "":
		return false, false
	case "1", "true", "yes", "on":
		return true, true
	default:
		return false, true
	}
}

func intSetting(s string) (int, bool, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false, nil
	}
	n, err := strconv.Atoi(s)
	return n, true, err
}

func splitPatterns(s string) []string {
	var out []string
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == '\n' }) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// input turns a supplier into the same input the tablet sends, so it goes
// through the same validation.
func (s ProvisionSupplier) input() (SourceInput, error) {
	t := strings.ToLower(strings.TrimSpace(s.Type))
	in := SourceInput{
		Name: strings.TrimSpace(s.Name), Type: t, EPGURL: s.EPGURL,
		Username: s.Username, Password: s.Password,
	}
	switch t {
	case "stalker":
		in.Server = s.Portal
		if in.Server == "" {
			in.Server = s.Server
		}
		mac := strings.TrimSpace(s.MAC)
		if strings.EqualFold(mac, "auto") {
			if mac = ownMAC(); mac == "" {
				return in, i18n.Error("<mac>auto</mac>: the receiver's own MAC address cannot be read")
			}
		}
		in.MAC, in.Serial, in.DeviceID, in.DeviceID2 = mac, s.Serial, s.DeviceID, s.DeviceID2
	case "xtream":
		in.Server = s.Server
	case "m3u":
		in.URL = s.M3UURL
	default:
		return in, fmt.Errorf("unknown <type> %q (stalker, xtream or m3u)", s.Type)
	}
	if err := in.validate(); err != nil {
		return in, err
	}
	in.Name = strings.TrimSpace(s.Name) // keep the supplier name even if validate filled one in
	return in, nil
}

// Provision applies config.xml when its content differs from the last one
// applied. It returns the ids of the sources that need a refresh.
func (a *App) Provision(data []byte) (refresh []string, err error) {
	cfg, err := ParseProvision(data)
	if err != nil {
		a.setProvisionError(err)
		return nil, err
	}
	i18n.SetOverride(cfg.Language)

	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])

	// Check every supplier before changing anything: a typo must not remove
	// the working setup.
	type planned struct {
		sup     ProvisionSupplier
		in      SourceInput
		enabled bool
	}
	var plan []planned
	for _, s := range cfg.Suppliers {
		enabled, set := xmlBool(s.Enabled)
		if !set {
			enabled = true
		}
		p := planned{sup: s, enabled: enabled}
		if enabled {
			in, err := s.input()
			if err != nil {
				err = fmt.Errorf("%s: %w", strings.TrimSpace(s.Name), err)
				a.setProvisionError(err)
				return nil, err
			}
			p.in = in
		}
		plan = append(plan, p)
	}
	settings, err := provisionSettings(a.settings(), cfg)
	if err != nil {
		a.setProvisionError(err)
		return nil, err
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if a.st.ProvisionHash == hash {
		if a.st.ProvisionError != "" {
			a.st.ProvisionError = ""
			a.save()
		}
		return nil, nil
	}

	prevSettings := a.st.Settings
	a.st.Settings = settings
	if prevSettings.ServiceType != settings.ServiceType || prevSettings.BouquetsOnTop != settings.BouquetsOnTop {
		a.touch()
	}

	wanted := map[string]bool{}
	for _, p := range plan {
		key := strings.ToLower(strings.TrimSpace(p.sup.Name))
		src := a.provisionedSource(key)
		if !p.enabled {
			if src != nil {
				a.removeSourceLocked(src.ID)
			}
			continue
		}
		wanted[key] = true
		if src == nil {
			src = &Source{ID: newID()}
			a.st.Sources = append(a.st.Sources, src)
		}
		applyInput(src, p.in)
		src.Provisioned = strings.TrimSpace(p.sup.Name)
		src.AutoBouquets, _ = xmlBool(p.sup.AllBouquet)
		src.BouquetName = strings.TrimSpace(p.sup.BouquetPrefix)
		src.IncludeGroup = splitPatterns(p.sup.IncludeGroups)
		src.ExcludeGroup = splitPatterns(p.sup.ExcludeGroups)
		delete(a.catalogs, src.ID)
		// Apply the new group rules to the channels already known; the
		// refresh that follows brings them up to date.
		a.syncAutoBouquetsLocked(src.ID)
		refresh = append(refresh, src.ID)
	}
	for _, src := range append([]*Source(nil), a.st.Sources...) {
		if src.Provisioned != "" && !wanted[strings.ToLower(src.Provisioned)] {
			a.removeSourceLocked(src.ID)
		}
	}
	a.st.ProvisionHash = hash
	a.st.ProvisionError = ""
	a.log.Printf("config.xml applied: %d supplier(s)", len(wanted))
	return refresh, a.save()
}

// provisionSettings puts the file's settings over s; what the file does not
// name stays as it is.
func provisionSettings(s Settings, cfg ProvisionConfig) (Settings, error) {
	if n, set, err := intSetting(cfg.StreamType); err != nil || (set && !validPlayer(n)) {
		return s, i18n.Error("<streamtype> must be 4097, 5001, 5002 or 1")
	} else if set {
		s.ServiceType = n
	}
	if n, set, err := intSetting(cfg.RefreshHour); err != nil || (set && (n < -1 || n > 23)) {
		return s, i18n.Error("<refreshhour> must be -1 (off) or an hour from 0 to 23")
	} else if set {
		s.RefreshHour = n
	}
	if v, set := xmlBool(cfg.BouquetTop); set {
		s.BouquetsOnTop = v
	}
	if v, set := xmlBool(cfg.Picons); set {
		s.Picons = v
	}
	if n, set, err := intSetting(cfg.EPGDays); err != nil || (set && (n < 1 || n > maxEPGDays)) {
		return s, errors.New(i18n.T("<epgdays> must be a number from 1 to %d", maxEPGDays))
	} else if set {
		s.EPGDays = n
	}
	if v := strings.TrimSpace(cfg.UserAgent); v != "" {
		s.UserAgent = v
	}
	switch v := strings.ToLower(strings.TrimSpace(cfg.StreamFormat)); v {
	case "":
	case "ts":
		s.StreamFormat = "ts"
	case "m3u8", "hls":
		s.StreamFormat = "m3u8"
	default:
		return s, i18n.Error("<streamformat> must be ts or m3u8")
	}
	if v, set := xmlBool(cfg.InsecureTLS); set {
		s.InsecureTLS = v
	}
	switch v := strings.ToLower(strings.TrimSpace(cfg.AutoUpdate)); v {
	case "":
	case "off", "notify", "install":
		s.AutoUpdate = v
	default:
		return s, i18n.Error("<autoupdate> must be off, notify or install")
	}
	s.normalize()
	return s, nil
}

func (a *App) setProvisionError(err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	msg := err.Error()
	if a.st.ProvisionError != msg {
		a.st.ProvisionError = msg
		a.save()
	}
	a.log.Printf("config.xml: %v", err)
}

// provisionedSource finds the source of a <supplier>. A source added on the
// tablet under the same name is taken over: a file exported from this
// receiver and loaded again must not add every playlist a second time.
// Uploaded playlist files are never taken over (they have no address).
func (a *App) provisionedSource(key string) *Source {
	for _, s := range a.st.Sources {
		if s.Provisioned != "" && strings.ToLower(s.Provisioned) == key {
			return s
		}
	}
	for _, s := range a.st.Sources {
		if s.Provisioned == "" && s.Type != "file" && strings.ToLower(strings.TrimSpace(s.Name)) == key {
			return s
		}
	}
	return nil
}

// removeSourceLocked drops a source, its automatic bouquets and its channels
// from the other bouquets. Callers hold a.mu.
func (a *App) removeSourceLocked(id string) {
	kept := a.st.Sources[:0]
	for _, s := range a.st.Sources {
		if s.ID != id {
			kept = append(kept, s)
		}
	}
	a.st.Sources = kept
	bouquets := a.st.Bouquets[:0]
	for _, b := range a.st.Bouquets {
		if b.AutoSource == id {
			a.touch()
			continue
		}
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
		bouquets = append(bouquets, b)
	}
	a.st.Bouquets = bouquets
	a.forgetSourceLocked(id)
	delete(a.channels, id)
	delete(a.index, id)
	delete(a.stalkers, id)
	delete(a.catalogs, id)
	a.removeChannels(id)
	os.Remove(a.uploadPath(id))
}

// globMatch matches a provider group against a pattern with * and ?,
// ignoring case. Group names may contain "/", so path.Match does not fit.
func globMatch(pattern, name string) bool {
	p, n := []rune(strings.ToLower(pattern)), []rune(strings.ToLower(name))
	var star, mark = -1, 0
	i, j := 0, 0
	for j < len(n) {
		switch {
		case i < len(p) && (p[i] == '?' || p[i] == n[j]):
			i++
			j++
		case i < len(p) && p[i] == '*':
			star, mark = i, j
			i++
		case star >= 0:
			i = star + 1
			mark++
			j = mark
		default:
			return false
		}
	}
	for i < len(p) && p[i] == '*' {
		i++
	}
	return i == len(p)
}

func groupWanted(src *Source, group string) bool {
	if len(src.IncludeGroup) > 0 {
		in := false
		for _, p := range src.IncludeGroup {
			if globMatch(p, group) {
				in = true
				break
			}
		}
		if !in {
			return false
		}
	}
	for _, p := range src.ExcludeGroup {
		if globMatch(p, group) {
			return false
		}
	}
	return true
}

// syncAutoBouquetsLocked makes one bouquet per wanted provider group of a
// source with automatic lists (from config.xml or the playlist's settings),
// in the provider's order, and drops the ones whose group went away or that
// are no longer wanted. Callers hold a.mu.
func (a *App) syncAutoBouquetsLocked(sourceID string) {
	src := a.source(sourceID)
	if src == nil {
		return
	}
	existing := map[string]*Bouquet{}
	for _, b := range a.st.Bouquets {
		if b.AutoSource == sourceID {
			existing[b.AutoGroup] = b
		}
	}
	type group struct {
		name string
		refs []ChannelRef
	}
	var groups []*group
	byName := map[string]*group{}
	if src.AutoBouquets {
		for _, c := range a.channels[sourceID] {
			g := c.Group
			if g == "" {
				g = noGroup()
			}
			if !groupWanted(src, g) {
				continue
			}
			gr := byName[g]
			if gr == nil {
				gr = &group{name: g}
				byName[g] = gr
				groups = append(groups, gr)
			}
			gr.refs = append(gr.refs, ChannelRef{Source: sourceID, ID: c.ID, Name: c.Name})
		}
	}
	// Until the first download there are no channels: keep what exists.
	if src.AutoBouquets && len(a.channels[sourceID]) == 0 {
		return
	}
	for _, g := range groups {
		name := g.name
		if src.BouquetName != "" {
			name = src.BouquetName + " - " + g.name
		}
		if b := existing[g.name]; b != nil {
			if b.Name != name || !sameRefs(b.Channels, g.refs) {
				b.Name, b.Channels = name, g.refs
				a.touch()
			}
			delete(existing, g.name)
			continue
		}
		a.st.Bouquets = append(a.st.Bouquets, &Bouquet{ID: newID(), Name: name, Channels: g.refs,
			AutoSource: sourceID, AutoGroup: g.name})
		a.touch()
	}
	if len(existing) > 0 {
		kept := a.st.Bouquets[:0]
		for _, b := range a.st.Bouquets {
			if b.AutoSource == sourceID && existing[b.AutoGroup] == b {
				continue
			}
			kept = append(kept, b)
		}
		a.st.Bouquets = kept
		a.touch()
	}
}

// fillAutoBouquetsLocked gives the automatic lists their channels back after
// a start; state.json leaves them out (see save). For the TV nothing changed.
func (a *App) fillAutoBouquetsLocked(sourceID string) {
	byGroup := map[string]*Bouquet{}
	for _, b := range a.st.Bouquets {
		if b.AutoSource == sourceID && len(b.Channels) == 0 {
			byGroup[b.AutoGroup] = b
		}
	}
	if len(byGroup) == 0 {
		return
	}
	// "No group" is a word of the language the list was made in: it is the
	// list whose group no channel has.
	real := map[string]bool{}
	for _, c := range a.channels[sourceID] {
		real[c.Group] = true
	}
	var none *Bouquet
	for g, b := range byGroup {
		if !real[g] {
			none = b
		}
	}
	for _, c := range a.channels[sourceID] {
		b := byGroup[c.Group]
		if c.Group == "" {
			b = none
		}
		if b != nil {
			b.Channels = append(b.Channels, ChannelRef{Source: sourceID, ID: c.ID, Name: c.Name})
		}
	}
}

func sameRefs(a, b []ChannelRef) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// WatchProvision applies config.xml at start and whenever it changes:
// sources are refreshed and the bouquets sent to the TV without the tablet.
func (a *App) WatchProvision(ctx context.Context, path string, every time.Duration) {
	var lastMod time.Time
	var lastSize int64 = -1
	check := func() {
		st, err := os.Stat(path)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				a.setProvisionError(err)
			}
			lastMod, lastSize = time.Time{}, -1
			i18n.SetOverride("")
			return
		}
		if st.ModTime().Equal(lastMod) && st.Size() == lastSize {
			return
		}
		lastMod, lastSize = st.ModTime(), st.Size()
		data, err := os.ReadFile(path)
		if err != nil {
			a.setProvisionError(err)
			return
		}
		ids, err := a.Provision(data)
		if err != nil || len(ids) == 0 {
			a.applyIfDirty(ctx)
			return
		}
		a.refreshOrRetry(ctx, ids)
		a.applyIfDirty(ctx)
	}
	check()
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			check()
		}
	}
}

func (a *App) applyIfDirty(ctx context.Context) {
	a.mu.Lock()
	dirty := a.st.Dirty
	a.mu.Unlock()
	if !dirty {
		return
	}
	if err := a.Apply(ctx); err != nil {
		a.log.Printf("automatic lists: %v", err)
	}
}
