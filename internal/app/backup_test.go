package app

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"buketmatik/internal/box"
)

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, text := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(w, text)
	}
	zw.Close()
	return buf.Bytes()
}

// A downloaded backup moves a whole receiver: playlists, lists, settings,
// the uploaded file and the channels.
func TestBackupMovesAReceiver(t *testing.T) {
	old := newBox(t, nil)
	src := old.playlist("One", "Two")
	if _, err := old.AddSource(SourceInput{Name: "X", Type: "xtream", Server: "http://x.example", Username: "u1", Password: "p1"}); err != nil {
		t.Fatal(err)
	}
	s := old.settings()
	s.EPGDays, s.PiconDir = 9, "/media/other-receiver/picon"
	if err := old.UpdateSettings(s); err != nil {
		t.Fatal(err)
	}
	var file bytes.Buffer
	if err := old.WriteBackup(&file, true, 1<<30, ""); err != nil {
		t.Fatal(err)
	}

	b := newBox(t, nil)
	b.playlist("Else")
	if err := b.Restore(bytes.NewReader(file.Bytes())); err != nil {
		t.Fatal(err)
	}
	// The service still running must not write its own state over it.
	b.mu.Lock()
	b.save()
	b.mu.Unlock()
	b.Wait()
	after := b.start(DefaultSettings())
	if len(after.st.Sources) != 2 || after.st.Sources[0].ID != src.ID || after.st.Sources[1].Password != "p1" {
		t.Fatalf("playlists = %+v", after.st.Sources)
	}
	v := after.View()
	if n := len(v.Bouquets[0].Channels); n != 2 || v.Bouquets[0].Channels[1].Missing {
		t.Fatalf("list = %+v", v.Bouquets[0])
	}
	if v.Settings.EPGDays != 9 || v.Settings.PiconDir != "" {
		t.Fatalf("settings = %+v; a folder that is not here must go", v.Settings)
	}
	if !v.Dirty || after.st.BouquetFormat != 0 || after.st.LastApply == nil {
		t.Fatal("the restored lists are not sent to the TV by themselves")
	}
	if err := after.RefreshSource(context.Background(), src.ID); err != nil {
		t.Fatalf("the uploaded playlist is not here: %v", err)
	}
	// What was here before can still be looked up.
	if data, err := os.ReadFile(after.statePath() + ".before"); err != nil || !strings.Contains(string(data), `"P"`) {
		t.Fatalf("state before: %v", err)
	}
}

func TestRestoreRefusesOtherFiles(t *testing.T) {
	b := newBox(t, nil)
	b.playlist("One")
	b.mu.Lock()
	b.save()
	b.mu.Unlock()
	before, _ := os.ReadFile(b.statePath())
	manifest := `{"format":1,"product":"BuketMatik"}`
	for name, data := range map[string][]byte{
		"no zip":         []byte("hello"),
		"other zip":      zipOf(t, map[string]string{"a.txt": "x"}),
		"no state":       zipOf(t, map[string]string{"manifest.json": manifest}),
		"broken state":   zipOf(t, map[string]string{"manifest.json": manifest, "state.json": "{"}),
		"newer format":   zipOf(t, map[string]string{"manifest.json": `{"format":2,"product":"BuketMatik"}`, "state.json": "{}"}),
		"odd source ids": zipOf(t, map[string]string{"manifest.json": manifest, "state.json": `{"sources":[{"id":"../../x"}]}`}),
	} {
		if err := b.Restore(bytes.NewReader(data)); err == nil {
			t.Errorf("%s: restored", name)
		}
		if now, _ := os.ReadFile(b.statePath()); !bytes.Equal(before, now) {
			t.Fatalf("%s: the state changed", name)
		}
	}
	// The service goes on as before: a later change is still saved.
	if _, err := b.CreateBouquet("Later", nil); err != nil {
		t.Fatal(err)
	}
	if now, _ := os.ReadFile(b.statePath()); !strings.Contains(string(now), "Later") {
		t.Fatal("nothing is saved any more after a file that was refused")
	}
	// Names that lead out of the data folder are not even looked at.
	evil := zipOf(t, map[string]string{"manifest.json": manifest, "state.json": `{"sources":[]}`,
		"../evil.txt": "x", "uploads/../../evil.m3u": "x", "channels/../evil.json": "[]", "web-password": "mine\n"})
	if err := b.Restore(bytes.NewReader(evil)); err != nil {
		t.Fatal(err)
	}
	filepath.WalkDir(b.dir, func(p string, _ os.DirEntry, _ error) error {
		if strings.Contains(filepath.Base(p), "evil") || filepath.Base(p) == "web-password" {
			t.Errorf("written: %s", p)
		}
		return nil
	})
}

// The copy in /etc/enigma2 is what an image backup brings along: a freshly
// installed service sets itself up from it.
func TestNewImageFindsItsSettings(t *testing.T) {
	b := newBox(t, nil)
	if err := b.saveCopy(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(b.copyPath()); err == nil {
		t.Fatal("an empty service wrote a copy")
	}
	src := b.playlist("One", "Two")
	if err := b.saveCopy(); err != nil {
		t.Fatal(err)
	}
	first, err := os.Stat(b.copyPath())
	if err != nil {
		t.Fatal(err)
	}
	// Written only when something changed: a refresh is no change.
	os.Chtimes(b.copyPath(), time.Now().Add(-time.Hour), time.Now().Add(-time.Hour))
	first, _ = os.Stat(b.copyPath())
	if err := b.RefreshSource(context.Background(), src.ID); err != nil {
		t.Fatal(err)
	}
	b.saveCopy()
	if again, _ := os.Stat(b.copyPath()); !again.ModTime().Equal(first.ModTime()) {
		t.Fatal("written again without a change")
	}
	if _, err := b.CreateBouquet("Second", nil); err != nil {
		t.Fatal(err)
	}
	b.saveCopy()
	if again, _ := os.Stat(b.copyPath()); again.ModTime().Equal(first.ModTime()) {
		t.Fatal("a change was not kept")
	}

	// The new image: the data folder is gone, /etc/enigma2 was restored.
	b.Wait()
	os.RemoveAll(b.conf.DataDir)
	after := b.start(DefaultSettings())
	if len(after.st.Sources) != 1 || len(after.st.Bouquets) != 2 {
		t.Fatalf("restored: %d playlists, %d lists", len(after.st.Sources), len(after.st.Bouquets))
	}
	after.loadMissing(context.Background())
	if v := after.View().Bouquets[0].Channels; len(v) != 2 || v[0].Missing {
		t.Fatalf("channels = %+v", v)
	}

	// Switched off, the copy goes; a service with its own state never reads one.
	s := after.settings()
	s.KeepCopy = false
	if err := after.UpdateSettings(s); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(after.copyPath()); err == nil {
		t.Fatal("the copy stays although it is switched off")
	}
	after.saveCopy()
	if _, err := os.Stat(after.copyPath()); err == nil {
		t.Fatal("written although it is switched off")
	}
}

// A stick with a settings file sets up a receiver nobody has touched yet.
func TestSettingsFromAStick(t *testing.T) {
	b := newBox(t, nil)
	b.App.cfg.ConfigFile = filepath.Join(b.conf.DataDir, "config.xml")
	stick := filepath.Join(b.dir, "media", "usb")
	os.MkdirAll(stick, 0o755)
	os.MkdirAll(filepath.Join(b.dir, "proc"), 0o755)
	mounts := func(text string) { os.WriteFile(filepath.Join(b.dir, "proc", "mounts"), []byte(text), 0o644) }
	mounts("")
	ctx := context.Background()
	b.pickUp(ctx)
	list := filepath.Join(b.dir, "list.m3u")
	os.WriteFile(list, []byte("#EXTM3U\n#EXTINF:-1 group-title=\"G\",One\nhttp://h/1.ts\n"), 0o644)
	os.WriteFile(filepath.Join(stick, pickUpConfig), []byte(`<config><supplier><name>S</name><type>m3u</type><m3uurl>file://`+
		filepath.ToSlash(list)+`</m3uurl></supplier></config>`), 0o644)
	b.pickUp(ctx)
	if len(b.View().Sources) != 0 {
		t.Fatal("read from a folder that is no mounted disk")
	}
	mounts("ubi0:rootfs / ubifs rw 0 0\n//nas/tv /media/net cifs rw 0 0\n/dev/sda1 /media/usb vfat rw 0 0\n")
	b.pickUp(ctx)
	b.Wait()
	if v := b.View(); len(v.Sources) != 1 || v.Sources[0].Name != "S" {
		t.Fatalf("sources = %+v\n%s", v.Sources, b.out)
	}
	// Set up now: another stick changes nothing.
	os.WriteFile(filepath.Join(stick, pickUpConfig), []byte(`<config><supplier><name>Other</name><type>m3u</type><m3uurl>http://h/x</m3uurl></supplier></config>`), 0o644)
	mounts("/dev/sdb1 /media/usb vfat rw 0 0\n")
	b.pickUp(ctx)
	if v := b.View(); len(v.Sources) != 1 || v.Sources[0].Name != "S" {
		t.Fatalf("a stick changed a receiver in use: %+v", v.Sources)
	}
	// Nor does it bring back what the owner removed, also after a restart.
	if err := b.Reset(ctx, ResetWhat{Playlists: true, Lists: true}); err != nil {
		t.Fatal(err)
	}
	b.Wait()
	mounts("/dev/sdc1 /media/usb vfat rw 0 0\n")
	after := b.start(DefaultSettings())
	for _, a := range []*App{b.App, after} {
		a.pickUp(ctx)
		if v := a.View(); len(v.Sources) != 0 {
			t.Fatalf("the stick undid the reset: %+v", v.Sources)
		}
	}
}

func TestNothingIsWrittenOntoAFullFlash(t *testing.T) {
	b := newBox(t, nil)
	src := b.playlist("One")
	free := int64(flashReserve + 100)
	useDisk(t, func(string) (box.Space, error) { return box.Space{Total: 64 << 20, Free: free}, nil })
	var full ErrNoSpace
	if err := b.writeChannels(src.ID, bytes.Repeat([]byte("x"), 200)); !errors.As(err, &full) {
		t.Errorf("channels: %v", err)
	}
	if err := b.RebuildEPG(context.Background(), true); !errors.As(err, &full) {
		t.Errorf("guide: %v", err)
	}
	if err := b.Restore(bytes.NewReader(nil)); !errors.As(err, &full) {
		t.Errorf("backup: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(b.conf.DataDir, "*.tmp")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
	if p := troubles(b); !strings.Contains(p, "nearly full") {
		t.Errorf("problems = %q", p)
	}
	free = 40 << 20
	if err := b.RebuildEPG(context.Background(), true); err != nil {
		t.Errorf("with room again: %v", err)
	}
}

func TestBigPlaylistsAreKeptCompressed(t *testing.T) {
	b := newBox(t, nil)
	src := b.playlist("One")
	if _, err := os.Stat(b.cachePath(src.ID)); err != nil {
		t.Fatalf("small playlist: %v", err)
	}
	big := []byte(`[{"id":"a","name":"` + strings.Repeat("n", packAbove) + `","url":"http://h/1"}]`)
	if err := b.writeChannels(src.ID, big); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(b.cachePath(src.ID)); err == nil {
		t.Error("the plain file stays next to the compressed one")
	}
	if st, err := os.Stat(b.cachePath(src.ID) + ".gz"); err != nil || st.Size() > int64(len(big))/10 {
		t.Fatalf("compressed: %v %v", st, err)
	}
	r, err := b.openChannels(src.ID)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(r)
	r.Close()
	if !bytes.Equal(data, big) {
		t.Fatal("not what was written")
	}
	if err := b.DeleteSource(src.ID); err != nil {
		t.Fatal(err)
	}
	if left, _ := filepath.Glob(b.cachePath(src.ID) + "*"); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}

// With a small flash the guide files go to a disk, and the archive's past
// days come along.
func TestGuideFilesGoToADisk(t *testing.T) {
	b := newBox(t, nil)
	b.Wait()
	disk := filepath.Join(b.dir, "disk")
	os.MkdirAll(disk, 0o755)
	os.WriteFile(filepath.Join(b.conf.DataDir, "guide-archive.gob"), []byte("past"), 0o644)
	s := b.settings()
	s.CacheDir = disk
	if err := b.UpdateSettings(s); err != nil {
		t.Fatal(err)
	}
	after := b.start(s)
	if after.EPGPath() != filepath.Join(disk, cacheFolder, "epg.xml") {
		t.Fatalf("guide = %s", after.EPGPath())
	}
	if data, _ := os.ReadFile(filepath.Join(disk, cacheFolder, "guide-archive.gob")); string(data) != "past" {
		t.Fatal("the archive did not move")
	}
	if _, err := os.Stat(filepath.Join(b.conf.DataDir, "guide-archive.gob")); err == nil {
		t.Fatal("the archive is still on the flash")
	}
	if a := after.guideAddress(); !strings.HasSuffix(a, "/disk/buketmatik/epg.xml") {
		t.Fatalf("EPGImport reads %s", a)
	}
	// A disk that is gone is no reason to stop.
	os.RemoveAll(disk)
	if again := b.start(s); again.EPGPath() != filepath.Join(b.conf.DataDir, "epg.xml") {
		t.Fatalf("without the disk: %s", again.EPGPath())
	}
}
