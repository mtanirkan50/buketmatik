package app

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"buketmatik/internal/box"
	"buketmatik/internal/enigma"
	"buketmatik/internal/i18n"
)

// Many receivers have 64 to 512 MB of flash for the whole image. When it is
// full, Enigma2 cannot save its settings and opkg stops working, so the
// service never takes the last megabytes, and the guide files, which are
// large and can be made again, go to a disk or stick when the flash is small.

const (
	flashReserve = 8 << 20   // never filled by the service
	smallFlash   = 512 << 20 // below this the guide files prefer a disk
	diskNeeds    = 300 << 20 // free space that makes a disk worth using
	cacheFolder  = "buketmatik"
)

// diskSpace is replaced in tests.
var diskSpace = box.Disk

// ErrNoSpace: writing would leave Enigma2 without room for its own files.
type ErrNoSpace struct {
	Dir  string
	Free int64
}

func (e ErrNoSpace) Error() string {
	return i18n.T("The receiver's memory is nearly full (%[1]s free in %[2]s): make room or use a USB stick", megabytes(e.Free), e.Dir)
}

func megabytes(n int64) string {
	if n >= 10<<30 {
		return fmt.Sprintf("%d GB", n>>30)
	}
	return fmt.Sprintf("%d MB", max(n, 0)>>20)
}

// room says how many bytes may be written to dir; without an answer from
// the file system there is no limit.
func room(dir string) (int64, bool) {
	sp, err := diskSpace(dir)
	if err != nil || sp.Total == 0 {
		return 0, false
	}
	return sp.Free - flashReserve, true
}

// checkRoom refuses need more bytes in dir when that would eat the reserve.
func checkRoom(dir string, need int64) error {
	if left, known := room(dir); known && left < need {
		return ErrNoSpace{Dir: dir, Free: left + flashReserve}
	}
	return nil
}

// roomWriter stops a file that is written piece by piece before the flash
// is full.
type roomWriter struct {
	w     io.Writer
	dir   string
	left  int64
	known bool
}

func newRoomWriter(w io.Writer, dir string) *roomWriter {
	left, known := room(dir)
	return &roomWriter{w: w, dir: dir, left: left, known: known}
}

func (r *roomWriter) Write(p []byte) (int, error) {
	if r.known {
		if r.left -= int64(len(p)); r.left < 0 {
			return 0, ErrNoSpace{Dir: r.dir, Free: flashReserve}
		}
	}
	return r.w.Write(p)
}

// cacheFiles are what goes to the cache folder.
var cacheFiles = []string{"epg.xml", "epg-map.json", "guide-playlists.gob", "guide-archive.gob", "guide-ids.gz"}

func (a *App) cacheFile(name string) string {
	dir := a.cacheDir
	if dir == "" {
		dir = a.cfg.DataDir
	}
	return filepath.Join(dir, name)
}

// chooseCacheDir picks the folder for the guide files when the service
// starts: the one from the settings, or a disk when the flash is small. A
// disk that is not there today is no error: the files are made again.
func (a *App) chooseCacheDir(s Settings) string {
	dir := ""
	if s.CacheDir != "" {
		if st, err := os.Stat(s.CacheDir); err == nil && st.IsDir() {
			dir = filepath.Join(s.CacheDir, cacheFolder)
		} else {
			a.log.Printf("storage: %s is not there, the guide files stay on the flash", s.CacheDir)
		}
	} else if sp, err := diskSpace(a.cfg.DataDir); err == nil && sp.Total > 0 && sp.Total < smallFlash {
		var best int64
		for _, m := range box.Disks(a.root()) {
			if m.ReadOnly {
				continue
			}
			if d, err := diskSpace(m.Dir); err == nil && d.Free > diskNeeds && d.Free > best {
				best, dir = d.Free, filepath.Join(m.Dir, cacheFolder)
			}
		}
	}
	if dir == "" || dir == a.cfg.DataDir {
		return a.cfg.DataDir
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		a.log.Printf("storage: %v; the guide files stay on the flash", err)
		return a.cfg.DataDir
	}
	a.moveCacheFiles(a.cfg.DataDir, dir)
	return dir
}

// moveCacheFiles brings the guide files along (the archive's past days
// cannot be downloaded again); of two copies the newer one wins.
func (a *App) moveCacheFiles(from, to string) {
	for _, name := range cacheFiles {
		src, dst := filepath.Join(from, name), filepath.Join(to, name)
		st, err := os.Stat(src)
		if err != nil {
			continue
		}
		if have, err := os.Stat(dst); err != nil || have.ModTime().Before(st.ModTime()) {
			if err := copyFile(src, dst); err != nil {
				a.log.Printf("storage: %v", err)
				continue
			}
		}
		os.Remove(src)
	}
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst + ".tmp")
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(dst+".tmp", dst)
	}
	if err != nil {
		os.Remove(dst + ".tmp")
	}
	return err
}

// packAbove: channel caches of big providers are kept compressed; they
// shrink to a tenth, which spares both the flash's space and its writes.
const packAbove = 512 << 10

// writeChannels saves a playlist's channels (JSON).
func (a *App) writeChannels(sourceID string, data []byte) error {
	plain, packed := a.cachePath(sourceID), a.cachePath(sourceID)+".gz"
	path, stale := plain, packed
	if len(data) > packAbove {
		var buf bytes.Buffer
		zw, _ := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
		zw.Write(data)
		if err := zw.Close(); err != nil {
			return err
		}
		data, path, stale = buf.Bytes(), packed, plain
	}
	if err := checkRoom(a.cfg.DataDir, int64(len(data))); err != nil {
		return err
	}
	if err := enigma.WriteFileAtomic(path, data); err != nil {
		return err
	}
	if err := os.Remove(stale); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// openChannels reads what writeChannels saved.
func (a *App) openChannels(sourceID string) (io.ReadCloser, error) {
	f, err := os.Open(a.cachePath(sourceID) + ".gz")
	if errors.Is(err, os.ErrNotExist) {
		return os.Open(a.cachePath(sourceID))
	}
	if err != nil {
		return nil, err
	}
	zr, err := gzip.NewReader(f)
	if err != nil {
		f.Close()
		return nil, err
	}
	return struct {
		io.Reader
		io.Closer
	}{zr, f}, nil
}

// removeStrayChannels deletes the channels of playlists that are not there
// any more: a restored backup brings its own. An empty state may be one that
// could not be read, so then everything stays.
func (a *App) removeStrayChannels() {
	if len(a.st.Sources) == 0 {
		return
	}
	files, _ := filepath.Glob(filepath.Join(a.cfg.DataDir, "channels", "*.json*"))
	for _, f := range files {
		if id, _, _ := strings.Cut(filepath.Base(f), "."); a.source(id) == nil {
			os.Remove(f)
		}
	}
}

func (a *App) removeChannels(sourceID string) {
	os.Remove(a.cachePath(sourceID))
	os.Remove(a.cachePath(sourceID) + ".gz")
}

// clockSlack: a receiver built "tomorrow" in another time zone is fine.
const clockSlack = 48 * time.Hour

// clockWrong: many receivers have no battery clock and start in 1970 or at
// an old time until the satellite or the network tells them. Certificates
// and the guide's times make no sense until then.
func (a *App) clockWrong() bool {
	return !a.cfg.BuildDate.IsZero() && a.now().Before(a.cfg.BuildDate.Add(-clockSlack))
}
