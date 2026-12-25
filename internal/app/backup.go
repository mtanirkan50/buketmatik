package app

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"buketmatik/internal/box"
	"buketmatik/internal/enigma"
	"buketmatik/internal/i18n"
)

// A backup holds everything the owner made: playlists with their logins,
// lists in their order, settings, favorites, uploaded playlist files, TMDB
// matches. config.xml (configfile.go) only sets up playlists; a backup moves
// a whole receiver. Two kinds:
//
//   - downloaded in the web interface, with the channels, so the lists work
//     on another receiver at once;
//   - a copy the service keeps in Enigma2's settings folder, which the
//     image's own backup includes: after flashing a new image and installing
//     the package again, the service finds it and sets itself up.
//
// The web password is in neither.

const (
	backupFormat = 1
	copyName     = "buketmatik-backup.zip"
	MaxBackup    = 300 << 20
	maxStateFile = 64 << 20
	maxCopyFiles = 5 << 20 // uploaded playlists in the automatic copy
)

type backupManifest struct {
	Format  int       `json:"format"`
	Product string    `json:"product"`
	Version string    `json:"version"`
	Created time.Time `json:"created"`
	// Sum tells whether the automatic copy is still up to date.
	Sum string `json:"sum,omitempty"`
}

// backupState is the state without what belongs to this moment or this
// receiver: sessions, progress, what was sent when.
func (a *App) backupState() State {
	st := a.st
	st.Sources = make([]*Source, len(a.st.Sources))
	for i, s := range a.st.Sources {
		cp := *s
		cp.Stalker, cp.Refreshing, cp.Error = nil, false, ""
		st.Sources[i] = &cp
	}
	st.Bouquets = make([]*Bouquet, len(a.st.Bouquets))
	for i, b := range a.st.Bouquets {
		cp := *b
		if cp.AutoSource != "" {
			cp.Channels = nil // made from the playlist again
		}
		st.Bouquets[i] = &cp
	}
	st.EPG, st.Picons, st.Update = EPGStatus{}, PiconStatus{}, UpdateInfo{}
	st.LastApplyError, st.LastAutoRefresh, st.ProvisionError = "", nil, ""
	st.GuideImport, st.GuideImported, st.GuideSum, st.MultiBouquetSet = false, nil, "", false
	st.BouquetFormat, st.WrittenType, st.WrittenPort, st.Dirty = 0, 0, "", true // to be sent to the TV after restoring
	return st
}

// empty: nothing an owner would miss.
func (st *State) empty() bool {
	for _, b := range st.Bouquets {
		if len(b.Channels) > 0 {
			return false
		}
	}
	return len(st.Sources) == 0
}

// WriteBackup writes the backup as a zip archive. withChannels adds the
// channel lists of the playlists; maxUploads bounds the uploaded files.
func (a *App) WriteBackup(w io.Writer, withChannels bool, maxUploads int64, sum string) error {
	a.mu.Lock()
	state, err := json.MarshalIndent(a.backupState(), "", " ")
	type file struct{ name, path string }
	var files []file
	var ids []string
	for _, s := range a.st.Sources {
		ids = append(ids, s.ID)
		if s.Type == "file" {
			files = append(files, file{"uploads/" + s.ID + ".m3u", a.uploadPath(s.ID)})
		}
	}
	a.mu.Unlock()
	if err != nil {
		return err
	}
	a.SaveLibrary()

	zw := zip.NewWriter(w)
	add := func(name string, data []byte) error {
		f, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: a.now()})
		if err == nil {
			_, err = f.Write(data)
		}
		return err
	}
	manifest, _ := json.Marshal(backupManifest{Format: backupFormat, Product: "BuketMatik", Version: a.cfg.Version, Created: a.now(), Sum: sum})
	if err := errors.Join(add("manifest.json", manifest), add("state.json", state)); err != nil {
		return err
	}
	for _, f := range []file{{"library.json", a.libraryPath()}, {"config.xml", a.cfg.ConfigFile}} {
		if f.path == "" {
			continue
		}
		if data, err := os.ReadFile(f.path); err == nil {
			if err := add(f.name, data); err != nil {
				return err
			}
		}
	}
	for _, f := range files {
		in, err := os.Open(f.path)
		if err != nil {
			continue
		}
		if st, err := in.Stat(); err == nil && st.Size() <= maxUploads {
			maxUploads -= st.Size()
			var out io.Writer
			if out, err = zw.CreateHeader(&zip.FileHeader{Name: f.name, Method: zip.Deflate, Modified: st.ModTime()}); err == nil {
				_, err = io.Copy(out, in)
			}
			if err != nil {
				in.Close()
				return err
			}
		}
		in.Close()
	}
	if withChannels {
		for _, id := range ids {
			in, err := a.openChannels(id)
			if err != nil {
				continue
			}
			out, err := zw.CreateHeader(&zip.FileHeader{Name: "channels/" + id + ".json", Method: zip.Deflate, Modified: a.now()})
			if err == nil {
				_, err = io.Copy(out, in)
			}
			in.Close()
			if err != nil {
				return err
			}
		}
	}
	return zw.Close()
}

// ---- restoring ----

var ErrNotBackup = i18n.Error("This is not a BuketMatik backup")

// restorable are the only names taken out of a backup, whatever else the
// archive holds: nothing can be written outside the data folder.
var restorable = regexp.MustCompile(`^(?:state\.json|library\.json|config\.xml|uploads/[A-Za-z0-9_-]{1,64}\.m3u|channels/[A-Za-z0-9_-]{1,64}\.json)$`)

// Restore replaces this receiver's playlists, lists and settings with the
// ones of a backup. The service must be started again afterwards; it then
// sends the lists to the TV. The state before stays as state.json.before.
func (a *App) Restore(r io.Reader) error {
	if err := checkRoom(a.cfg.DataDir, 1<<20); err != nil {
		return err
	}
	staged := filepath.Join(a.cfg.DataDir, "restore.tmp")
	defer os.Remove(staged)
	f, err := os.OpenFile(staged, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	n, err := io.Copy(newRoomWriter(f, a.cfg.DataDir), io.LimitReader(r, MaxBackup+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf(i18n.T("Could not save the file: %w"), err)
	}
	if n > MaxBackup {
		return errors.New(i18n.T("The file is larger than %d MB", MaxBackup>>20))
	}
	// From here on, what this service knows is history: it must not write it
	// over the restored files.
	a.mu.Lock()
	a.frozen.Store(true)
	a.mu.Unlock()
	if err := a.restoreFile(staged); err != nil {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.frozen.Store(false)
		a.save()
		return err
	}
	a.log.Print("backup: restored")
	return nil
}

// restoreFile checks the archive completely before it replaces anything.
func (a *App) restoreFile(path string) error {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return ErrNotBackup
	}
	defer zr.Close()
	var m backupManifest
	var st State
	st.Settings = DefaultSettings()
	files := map[string]*zip.File{}
	var need int64
	for _, f := range zr.File {
		switch {
		case f.Name == "manifest.json":
			if data, err := readZip(f, 64<<10); err != nil || json.Unmarshal(data, &m) != nil {
				return ErrNotBackup
			}
		case restorable.MatchString(f.Name):
			files[f.Name] = f
			need += int64(f.UncompressedSize64)
		}
	}
	if m.Product != "BuketMatik" || m.Format < 1 || files["state.json"] == nil {
		return ErrNotBackup
	}
	if m.Format > backupFormat {
		return i18n.Error("The backup is from a newer version: update BuketMatik first")
	}
	if need > MaxBackup {
		return errors.New(i18n.T("The file is larger than %d MB", MaxBackup>>20))
	}
	data, err := readZip(files["state.json"], maxStateFile)
	if err != nil || json.Unmarshal(data, &st) != nil {
		return ErrNotBackup
	}
	for _, s := range st.Sources {
		if s == nil || !regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`).MatchString(s.ID) {
			return ErrNotBackup
		}
	}
	if err := checkRoom(a.cfg.DataDir, need); err != nil {
		return err
	}
	// Folders of the other receiver that are not here.
	for _, dir := range []*string{&st.Settings.PiconDir, &st.Settings.CacheDir} {
		if _, err := os.Stat(*dir); *dir != "" && err != nil {
			*dir = ""
		}
	}
	st.Settings.normalize()
	st.BouquetFormat, st.Dirty, st.SetUp = 0, true, true
	if st.LastApply == nil && !st.empty() {
		now := a.now()
		st.LastApply = &now // send them to the TV without being asked
	}
	if data, err = json.Marshal(&st); err != nil {
		return err
	}

	for name, f := range files {
		if name == "state.json" {
			continue
		}
		if err := a.unpack(f, name); err != nil {
			return err
		}
	}
	if _, err := os.Stat(a.statePath()); err == nil {
		if err := copyFile(a.statePath(), a.statePath()+".before"); err != nil {
			return err
		}
		os.Chmod(a.statePath()+".before", 0o600)
	}
	if err := enigma.WriteFileAtomic(a.statePath(), data); err != nil {
		return err
	}
	os.Remove(a.statePath() + ".bak") // would bring the old state back after a power cut
	return nil
}

func readZip(f *zip.File, limit int64) ([]byte, error) {
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err == nil && int64(len(data)) > limit {
		err = errors.New("too large")
	}
	return data, err
}

func (a *App) unpack(f *zip.File, name string) error {
	path, limit := filepath.Join(a.cfg.DataDir, filepath.FromSlash(name)), int64(maxStateFile)
	switch {
	case name == "config.xml":
		if path = a.cfg.ConfigFile; path == "" {
			return nil
		}
	case strings.HasPrefix(name, "uploads/"):
		limit = MaxUpload
	case strings.HasPrefix(name, "channels/"):
		data, err := readZip(f, 200<<20)
		if err != nil {
			return ErrNotBackup
		}
		return a.writeChannels(strings.TrimSuffix(strings.TrimPrefix(name, "channels/"), ".json"), data)
	}
	data, err := readZip(f, limit)
	if err != nil {
		return ErrNotBackup
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := enigma.WriteFileAtomic(path, data); err != nil {
		return err
	}
	return os.Chmod(path, 0o600)
}

// ---- the copy next to Enigma2's settings ----

func (a *App) copyPath() string { return filepath.Join(a.cfg.E2Dir, copyName) }

// settingsCopy guards the copy; its lock is taken before a.mu, never after.
type settingsCopy struct {
	mu     sync.Mutex
	sum    string // of the copy written last
	looked time.Time
}

// copyWanted reacts to the switch in the settings.
func (a *App) copyWanted(on bool) {
	a.copy.mu.Lock()
	defer a.copy.mu.Unlock()
	a.copy.sum, a.copy.looked = "", time.Time{} // the next tick writes it
	if !on {
		os.Remove(a.copyPath())
	}
}

// copySum changes when something in the backup changes.
func (a *App) copySum() (sum string, empty bool) {
	h := sha1.New()
	a.mu.Lock() // to the end: the state's lists and maps are the live ones
	defer a.mu.Unlock()
	st := a.backupState()
	for _, s := range st.Sources {
		if s.Type == "file" {
			if fi, err := os.Stat(a.uploadPath(s.ID)); err == nil {
				fmt.Fprintln(h, s.ID, fi.Size(), fi.ModTime().Unix())
			}
		}
		// These move with every refresh and are no reason to write again.
		s.UpdatedAt, s.Account, s.ChannelCount, s.DetectedEPGURLs = nil, nil, 0, nil
	}
	st.LastApply = nil
	json.NewEncoder(h).Encode(st)
	if data, err := os.ReadFile(a.libraryPath()); err == nil {
		h.Write(data)
	}
	return hex.EncodeToString(h.Sum(nil)), st.empty()
}

func copyManifest(path string) (m backupManifest, err error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return m, err
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name == "manifest.json" {
			data, err := readZip(f, 64<<10)
			if err == nil {
				err = json.Unmarshal(data, &m)
			}
			return m, err
		}
	}
	return m, ErrNotBackup
}

// saveCopy writes the copy when something changed. An empty service never
// replaces it: that is what a receiver looks like before restoring.
func (a *App) saveCopy() error {
	if !a.settings().KeepCopy || a.cfg.E2Dir == "" || a.frozen.Load() {
		return nil
	}
	a.copy.mu.Lock()
	defer a.copy.mu.Unlock()
	sum, empty := a.copySum()
	if empty || sum == a.copy.sum {
		return nil
	}
	if m, err := copyManifest(a.copyPath()); err == nil && m.Sum == sum {
		a.copy.sum = sum
		return nil
	}
	var buf bytes.Buffer
	if err := a.WriteBackup(&buf, false, maxCopyFiles, sum); err != nil {
		return err
	}
	if err := checkRoom(a.cfg.E2Dir, int64(buf.Len())); err != nil {
		return err
	}
	if _, err := os.Stat(a.cfg.E2Dir); err != nil {
		return err
	}
	if err := enigma.WriteFileAtomic(a.copyPath(), buf.Bytes()); err != nil {
		return err
	}
	a.copy.sum = sum
	return os.Chmod(a.copyPath(), 0o600) // it holds the logins
}

const copyEvery = 10 * time.Minute

func (a *App) keepCopyIfDue() {
	a.copy.mu.Lock()
	due := time.Since(a.copy.looked) >= copyEvery
	if due {
		a.copy.looked = time.Now()
	}
	a.copy.mu.Unlock()
	if !due {
		return
	}
	if err := a.saveCopy(); err != nil {
		a.log.Printf("backup: %v", err)
	}
}

// restoreCopy sets up a service that knows nothing yet from the copy.
func (a *App) restoreCopy() {
	for _, p := range []string{a.statePath(), a.statePath() + ".bak", a.cfg.ConfigFile} {
		if p == "" {
			continue
		}
		if _, err := os.Stat(p); err == nil {
			return
		}
	}
	if _, err := os.Stat(a.copyPath()); err != nil || a.cfg.E2Dir == "" {
		return
	}
	if err := a.restoreFile(a.copyPath()); err != nil {
		a.log.Printf("backup: %s was not used: %v", a.copyPath(), err)
		return
	}
	a.log.Printf("backup: playlists, lists and settings restored from %s", a.copyPath())
}

// loadMissing downloads playlists whose channels should be here and are not:
// the copy above has none, and a power cut can damage the saved ones.
func (a *App) loadMissing(ctx context.Context) {
	a.mu.Lock()
	var ids []string
	for _, s := range a.st.Sources {
		if s.ChannelCount > 0 && len(a.channels[s.ID]) == 0 {
			ids = append(ids, s.ID)
		}
	}
	a.mu.Unlock()
	if len(ids) > 0 {
		a.log.Printf("loading %d playlist(s) whose channels are not here", len(ids))
		a.refreshOrRetry(ctx, ids)
	}
}

// ---- a file on a stick ----

// The names looked for in the top folder of a stick or disk.
const pickUpConfig, pickUpBackup = "buketmatik-config.xml", copyName

// pickUp sets up a service that never had playlists from a file the owner
// put on a USB stick: no shell and no typing on a phone. After that, sticks
// are none of the service's business: one that stays in the receiver must
// not bring back what the owner removed.
func (a *App) pickUp(ctx context.Context) {
	a.mu.Lock()
	configured := a.st.SetUp
	a.mu.Unlock()
	if configured {
		return
	}
	disks := box.Disks(a.root())
	key := fmt.Sprint(disks)
	if key == a.sticks {
		return // looked at them already
	}
	a.sticks = key
	for _, d := range disks {
		if data, err := os.ReadFile(filepath.Join(d.Dir, pickUpConfig)); err == nil && len(data) < 1<<20 {
			if err := a.LoadConfigFile(data); err != nil {
				a.log.Printf("%s on %s: %v", pickUpConfig, d.Dir, err)
				continue
			}
			a.log.Printf("set up with %s from %s", pickUpConfig, d.Dir)
			a.mu.Lock()
			a.st.SetUp = true // also when the file only had settings
			a.save()
			a.mu.Unlock()
			return
		}
		if f, err := os.Open(filepath.Join(d.Dir, pickUpBackup)); err == nil {
			err = a.Restore(f)
			f.Close()
			if err != nil {
				a.log.Printf("%s on %s: %v", pickUpBackup, d.Dir, err)
				continue
			}
			a.log.Printf("set up with %s from %s", pickUpBackup, d.Dir)
			a.Restart()
			return
		}
	}
}
