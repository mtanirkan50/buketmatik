package app

import (
	"archive/zip"
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"buketmatik/internal/box"
	"buketmatik/internal/i18n"
	"buketmatik/internal/playlist"
	"buketmatik/internal/redact"
)

// SystemView is everything the web interface's System page shows. Nothing
// in it needs a command to run, so the page can ask every few seconds.
type SystemView struct {
	Service  ServiceView     `json:"service"`
	Receiver box.Info        `json:"receiver"`
	Software SoftwareView    `json:"software"`
	Memory   box.Memory      `json:"memory"`
	Uptime   int64           `json:"uptime"` // of the receiver, seconds
	Storage  []StorageView   `json:"storage"`
	TV       TVView          `json:"tv"`
	Clock    ClockView       `json:"clock"`
	Refresh  RefreshPlan     `json:"refresh"`
	Guide    GuideImportView `json:"guide"`
	Helpers  HelpersView     `json:"helpers"`
}

type ServiceView struct {
	Version   string    `json:"version"`
	Go        string    `json:"go"`
	Uptime    int64     `json:"uptime"`
	MemoryMB  float64   `json:"memoryMB"`
	Address   string    `json:"address"`
	Port      string    `json:"port"`
	DataDir   string    `json:"dataDir"`
	CacheDir  string    `json:"cacheDir"`
	CanManage bool      `json:"canManage"` // restart, update, uninstall work here
	MAC       string    `json:"mac,omitempty"`
	Started   time.Time `json:"started"`
}

// SoftwareView is what only the plugin inside Enigma2 can tell.
type SoftwareView struct {
	Enigma   string `json:"enigma,omitempty"`
	Python   string `json:"python,omitempty"`
	Screen   string `json:"screen,omitempty"`
	Language string `json:"language,omitempty"`
}

type StorageView struct {
	Name string `json:"name"` // flash, data, cache, picons, tmp
	Dir  string `json:"dir"`
	box.Space
	Low bool `json:"low,omitempty"`
}

// TVView is the connection to Enigma2.
type TVView struct {
	Plugin        bool   `json:"plugin"`                  // it asked a moment ago
	PluginVersion string `json:"pluginVersion,omitempty"` // of the code Enigma2 has loaded
	PluginOld     bool   `json:"pluginOld,omitempty"`     // older than the service: restart the interface
	PluginSeen    int64  `json:"pluginSeen,omitempty"`    // seconds ago
	OneListOnly   bool   `json:"oneListOnly,omitempty"`   // "multiple bouquets" is off
}

type ClockView struct {
	Now   time.Time `json:"now"`
	Wrong bool      `json:"wrong,omitempty"`
}

type RefreshPlan struct {
	Last *time.Time `json:"last,omitempty"`
	Next *time.Time `json:"next,omitempty"`
}

// GuideImportView: how the guide gets from the service into Enigma2.
type GuideImportView struct {
	Installed bool           `json:"installed"`
	Automatic bool           `json:"automatic"` // the plugin starts the import
	Waiting   bool           `json:"waiting"`   // a newer guide is not on the TV yet
	Imported  *time.Time     `json:"imported,omitempty"`
	Importer  *EPGImportInfo `json:"importer,omitempty"`
	SizeMB    float64        `json:"sizeMB,omitempty"`
}

func (a *App) guideImport() GuideImportView {
	info, _, _, _ := a.PluginSeen()
	v := GuideImportView{Installed: a.epgImportInstalled(), Automatic: a.pluginCan(cmdGuideImport) && info.EPGImport != nil, Importer: info.EPGImport}
	a.mu.Lock()
	defer a.mu.Unlock()
	v.Waiting, v.Imported = a.st.GuideImport, a.st.GuideImported
	return v
}

const lowFlash = 12 << 20

func (a *App) System(ctx context.Context) SystemView {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	now := a.now()
	info, _, asked, alive := a.PluginSeen()
	a.mu.Lock()
	s, last := a.st.Settings, a.st.LastAutoRefresh
	piconDir := a.st.Picons.Dir
	a.mu.Unlock()

	v := SystemView{
		Service: ServiceView{Version: a.cfg.Version, Go: runtime.Version(), Uptime: int64(time.Since(a.started).Seconds()),
			MemoryMB: float64(m.Sys-m.HeapReleased) / (1 << 20), Port: a.cfg.Port, DataDir: a.cfg.DataDir, CacheDir: a.cacheDir,
			CanManage: a.restart != nil, Started: a.started},
		Receiver: box.Read(a.root()),
		Software: SoftwareView{Enigma: info.Enigma, Python: info.Python, Screen: info.Screen, Language: info.Language},
		Memory:   box.ReadMemory(a.root()),
		Uptime:   box.Uptime(a.root()),
		TV: TVView{Plugin: alive, PluginVersion: info.Version, PluginOld: a.pluginOld(),
			OneListOnly: a.oneListOnly()},
		Clock:   ClockView{Now: now, Wrong: a.clockWrong()},
		Refresh: RefreshPlan{Last: last},
		Guide:   a.guideImport(),
		Helpers: a.Helpers(),
	}
	if urls := a.TabletURLs(); len(urls) > 0 {
		v.Service.Address = urls[0]
	}
	if mac := box.MAC(a.root()); mac != "" {
		v.Service.MAC = mac
	}
	// The image's own words fill what its files do not say.
	if v.Receiver.Image == "" {
		v.Receiver.Image = info.Image
	}
	if v.Receiver.ImageVersion == "" {
		v.Receiver.ImageVersion = info.ImageVersion
	}
	if v.Receiver.Model == "" {
		v.Receiver.Model = info.Model
	}
	if !asked.IsZero() {
		v.TV.PluginSeen = int64(now.Sub(asked).Seconds())
	}
	if s.RefreshHour >= 0 {
		next := time.Date(now.Year(), now.Month(), now.Day(), s.RefreshHour, 0, 0, 0, now.Location())
		if !next.After(now) {
			next = next.AddDate(0, 0, 1)
		}
		v.Refresh.Next = &next
	}
	if st, err := os.Stat(a.EPGPath()); err == nil {
		v.Guide.SizeMB = float64(st.Size()) / (1 << 20)
	}
	v.Storage = a.storage(piconDir)
	return v
}

func (a *App) storage(piconDir string) []StorageView {
	out := []StorageView{}
	add := func(name, dir string, low int64) {
		if dir == "" {
			return
		}
		sp, err := diskSpace(dir)
		if err != nil || sp.Total == 0 {
			return
		}
		for _, have := range out {
			if have.Space == sp && name != "data" {
				return // the same file system again
			}
		}
		out = append(out, StorageView{Name: name, Dir: dir, Space: sp, Low: sp.Free < low})
	}
	add("data", a.cfg.DataDir, lowFlash)
	add("cache", a.cacheDir, 50<<20)
	add("picons", piconDir, lowFlash)
	add("tmp", os.TempDir(), 4<<20)
	return out
}

// pluginOld: Enigma2 has loaded another version of the plugin than the
// service has; it reads new code only when it starts.
func (a *App) pluginOld() bool {
	info, _, _, alive := a.PluginSeen()
	return alive && info.Version != "" && info.Version != a.cfg.Version
}

// oneListOnly: Enigma2 shows a single list instead of all bouquets
// ("multiple bouquets" is off, the default on DreamOS and Vu+ images).
func (a *App) oneListOnly() bool {
	info, _, _, alive := a.PluginSeen()
	if alive && info.MultiBouquet != nil {
		return !*info.MultiBouquet
	}
	// Enigma2 writes only what differs from its default, so "false" here is
	// certain; a missing line says nothing.
	f, err := os.Open(filepath.Join(a.cfg.E2Dir, "settings"))
	if err != nil {
		return false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "config.usage.multibouquet="); ok {
			return strings.EqualFold(strings.TrimSpace(v), "false")
		}
	}
	return false
}

// systemProblems are the summary's lines about the receiver itself.
func (a *App) systemProblems() []trouble {
	var out []trouble
	if a.clockWrong() {
		out = append(out, trouble{i18n.T("The receiver's clock is wrong (%s): playlists and the guide cannot be loaded. Connect a satellite signal or switch on network time in the receiver's settings.", a.now().Format("2006-01-02 15:04")), fixSystem})
	}
	if sp, err := diskSpace(a.cfg.DataDir); err == nil && sp.Total > 0 && sp.Free < lowFlash {
		out = append(out, trouble{ErrNoSpace{Dir: a.cfg.DataDir, Free: sp.Free}.Error(), fixSystem})
	}
	if a.oneListOnly() {
		out = append(out, trouble{i18n.T("The receiver shows only one list: switch on “multiple bouquets” (web interface: System)."), fixAllLists})
	}
	if a.pluginOld() {
		out = append(out, trouble{i18n.T("The TV still runs the plugin from before the update: restart the receiver's interface (web interface: System)."), fixRestartGUI})
	}
	return out
}

// ---- diagnostics ----

// secrets are the logins the service knows; no file it hands out for
// diagnostics may contain one, whatever form a text has.
func (a *App) secrets() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := []string{a.st.Settings.WebifPassword, a.st.TMDB.APIKey}
	for _, s := range a.st.Sources {
		out = append(out, s.Username, s.Password, s.MAC, strings.ReplaceAll(s.MAC, ":", "%3A"), s.Serial, s.DeviceID, s.DeviceID2)
		// All guide addresses, not only the ones in use: the playlist's own
		// may stand in the log although the user entered another.
		addresses := append([]string{s.URL, s.Server}, playlist.SplitURLs(s.EPGURL+" "+s.DetectedEPGURL)...)
		for _, address := range append(addresses, s.DetectedEPGURLs...) {
			out = append(out, redact.Parts(address)...)
		}
		if s.Stalker != nil {
			out = append(out, s.Stalker.Token)
		}
	}
	// Longer ones first: one may be part of another.
	sort.Slice(out, func(i, j int) bool { return len(out[i]) > len(out[j]) })
	return out
}

func hide(s string) string {
	if s == "" {
		return ""
	}
	return redact.Hidden
}

// stateForDiagnostics leaves out names and logins, and keeps what explains
// a problem.
func (a *App) stateForDiagnostics() any {
	a.mu.Lock()
	defer a.mu.Unlock()
	type list struct {
		Name     string `json:"name"`
		Channels int    `json:"channels"`
		Auto     bool   `json:"auto,omitempty"`
	}
	st := a.st
	st.Bouquets = nil
	st.TMDB = TMDBConfig{}
	st.Settings.WebifPassword = hide(st.Settings.WebifPassword)
	st.Sources = nil
	for _, s := range a.st.Sources {
		cp := *s
		cp.Stalker = nil
		cp.Username, cp.Password, cp.Serial = hide(cp.Username), hide(cp.Password), hide(cp.Serial)
		cp.DeviceID, cp.DeviceID2 = hide(cp.DeviceID), hide(cp.DeviceID2)
		cp.MAC, cp.Server = redact.Text(cp.MAC), redact.Text(cp.Server)
		cp.URL, cp.EPGURL, cp.DetectedEPGURL = redact.Site(cp.URL), redact.Site(cp.EPGURL), redact.Site(cp.DetectedEPGURL)
		cp.DetectedEPGURLs = nil
		for _, address := range s.DetectedEPGURLs {
			cp.DetectedEPGURLs = append(cp.DetectedEPGURLs, redact.Site(address))
		}
		st.Sources = append(st.Sources, &cp)
	}
	lists := []list{}
	for _, b := range a.st.Bouquets {
		lists = append(lists, list{b.Name, len(b.Channels), b.AutoSource != ""})
	}
	return map[string]any{"state": st, "lists": lists}
}

// Diagnostics writes a zip file for a problem report: what the receiver is,
// the log, the state without logins and what lies in Enigma2's folders.
func (a *App) Diagnostics(ctx context.Context, w io.Writer) error {
	secrets := a.secrets()
	clean := func(s string) string { return redact.Text(redact.Values(s, secrets...)) }
	zw := zip.NewWriter(w)
	add := func(name, text string) {
		if text == "" {
			return
		}
		if f, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: a.now()}); err == nil {
			io.WriteString(f, clean(text))
		}
	}
	addJSON := func(name string, v any) {
		var text strings.Builder
		enc := json.NewEncoder(&text)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false) // "\u0026password=" would not look like a login
		if err := enc.Encode(v); err != nil {
			text.WriteString(err.Error())
		}
		add(name, text.String())
	}
	info, status, _, _ := a.PluginSeen()
	addJSON("system.json", a.System(ctx))
	addJSON("plugin.json", map[string]any{"info": info, "status": status})
	addJSON("state.json", a.stateForDiagnostics())
	addJSON("update.json", a.UpdateState())
	if a.cfg.Logs != nil {
		add("buketmatik.log", a.cfg.Logs.Text())
	}
	for name, path := range map[string]string{
		"last-crash.log": filepath.Join(a.cfg.DataDir, "last-crash.log"),
		"update.log":     filepath.Join(os.TempDir(), updateFolder, "update.log"),
		"plugin.log":     filepath.Join(os.TempDir(), "buketmatik-plugin.log"),
		"bouquets.tv":    filepath.Join(a.cfg.E2Dir, "bouquets.tv"),
		"epgimport.xml":  filepath.Join(a.cfg.EPGImportDir, "buketmatik.sources.xml"),
		"image.txt":      filepath.Join(a.root(), "etc/image-version"),
		"issue.txt":      filepath.Join(a.root(), "etc/issue"),
	} {
		add(name, lastBytes(path, 200<<10))
	}
	add("files.txt", a.fileList())
	add("packages.txt", a.packageList())
	return zw.Close()
}

// lastBytes is the end of a file, "" when it is not there.
func lastBytes(path string, n int64) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || st.IsDir() {
		return ""
	} else if st.Size() > n {
		f.Seek(-n, io.SeekEnd)
	}
	data, _ := io.ReadAll(io.LimitReader(f, n))
	return string(data)
}

// fileList names files with their sizes; other plugins' lists hold logins,
// so nothing of their content.
func (a *App) fileList() string {
	var sb strings.Builder
	for _, pattern := range []string{
		filepath.Join(a.cfg.DataDir, "*"), filepath.Join(a.cfg.DataDir, "*", "*"), filepath.Join(a.cacheDir, "*"),
		filepath.Join(a.cfg.E2Dir, "*bouquet*"), filepath.Join(a.cfg.E2Dir, "lamedb*"), filepath.Join(a.cfg.EPGImportDir, "*"),
		filepath.Join(a.cfg.PluginDir, "BuketMatik*", "*.py*"),
		"/home/root/logs/*crash*", "/media/hdd/*crash*", "/tmp/*crash*", "/data/*crash*",
	} {
		if !filepath.IsAbs(pattern) && a.cfg.PluginDir == "" && strings.HasPrefix(pattern, "BuketMatik") {
			continue
		}
		found, _ := filepath.Glob(pattern)
		for i, p := range found {
			if i == 200 {
				fmt.Fprintf(&sb, "… %d more\n", len(found)-i)
				break
			}
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				fmt.Fprintf(&sb, "%10d  %s  %s\n", st.Size(), st.ModTime().Format("2006-01-02 15:04"), p)
			}
		}
	}
	return sb.String()
}

// packageList reads the package manager's own file: running it could wait
// for a lock.
func (a *App) packageList() string {
	var sb strings.Builder
	for _, file := range []string{"var/lib/opkg/status", "usr/lib/opkg/status", "var/lib/dpkg/status"} {
		f, err := os.Open(filepath.Join(a.root(), filepath.FromSlash(file)))
		if err != nil {
			continue
		}
		name := ""
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
			if v, ok := strings.CutPrefix(sc.Text(), "Package: "); ok {
				name = v
			}
			if v, ok := strings.CutPrefix(sc.Text(), "Version: "); ok {
				for _, part := range []string{"enigma2", "serviceapp", "epgimport", "gstreamer1.0-plugin", "exteplayer", "gstplayer", "openwebif", "webinterface", "buketmatik", "python3-core", "python-core"} {
					if strings.Contains(name, part) {
						fmt.Fprintf(&sb, "%s %s\n", name, v)
						break
					}
				}
			}
		}
		f.Close()
	}
	return sb.String()
}

// ---- port ----

// SetPort moves the web interface to another port; it takes effect when the
// service starts again (the caller does that).
func (a *App) SetPort(port int) error {
	if port < 1024 || port > 65535 {
		return i18n.Error("Choose a port between 1024 and 65535")
	}
	p := fmt.Sprint(port)
	if p == a.cfg.Port {
		return nil
	}
	l, err := net.Listen("tcp", ":"+p)
	if err != nil {
		return i18n.Error("Another program uses this port already")
	}
	l.Close()
	return os.WriteFile(filepath.Join(a.cfg.DataDir, "port"), []byte(p+"\n"), 0o644)
}
