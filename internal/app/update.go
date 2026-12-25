package app

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"buketmatik/internal/box"
	"buketmatik/internal/i18n"
	"buketmatik/internal/redact"
	"buketmatik/internal/selfupdate"
)

// New versions: looked up once a day, installed on request or, when the
// owner wants that, at night. See package selfupdate for how.

// UpdateInfo is what the last look at the releases page found.
type UpdateInfo struct {
	Latest    string     `json:"latest,omitempty"`
	CheckedAt *time.Time `json:"checkedAt,omitempty"`
	Error     string     `json:"error,omitempty"`
	// Tried is the version last installed: one that did not start here is
	// not tried again every night.
	Tried string `json:"tried,omitempty"`
}

// UpdateView is the interface's picture of it.
type UpdateView struct {
	Current   string             `json:"current"`
	Latest    string             `json:"latest,omitempty"`
	Available bool               `json:"available"`
	NotesURL  string             `json:"notesUrl,omitempty"`
	CheckedAt *time.Time         `json:"checkedAt,omitempty"`
	Error     string             `json:"error,omitempty"`
	Mode      string             `json:"mode"`
	Asset     string             `json:"asset,omitempty"`
	Job       *selfupdate.Status `json:"job,omitempty"` // the last installation
	Running   bool               `json:"running"`
}

const (
	updateEvery    = 24 * time.Hour
	updateAgain    = 2 * time.Hour // after a failed look
	updateFolder   = "buketmatik-update"
	installedForUI = 24 * time.Hour // how long "updated to …" is worth showing
)

// releases is replaced in tests.
var releases = selfupdate.Source{}

func (a *App) updateStatusFile() string { return filepath.Join(a.cfg.DataDir, "update.json") }

// UpdateState tells what is known about new versions.
func (a *App) UpdateState() UpdateView {
	a.mu.Lock()
	u, mode := a.st.Update, a.st.Settings.AutoUpdate
	a.mu.Unlock()
	v := UpdateView{Current: a.cfg.Version, Latest: u.Latest, CheckedAt: u.CheckedAt, Error: u.Error, Mode: mode,
		Available: selfupdate.Newer(u.Latest, a.cfg.Version), Running: a.updating.Load()}
	if u.Latest != "" {
		v.NotesURL = selfupdate.Releases + "/tag/v" + u.Latest
	}
	if asset, err := a.asset(); err == nil {
		v.Asset = asset
	}
	if st, ok := selfupdate.ReadStatus(a.updateStatusFile()); ok {
		switch {
		case st.State == "downloading" && !v.Running, st.State == "installing" && time.Since(st.At) > 15*time.Minute:
			// The receiver was switched off in the middle.
			st.State, st.Error = "failed", i18n.T("the installation was interrupted")
		case st.State == "installing":
			v.Running = true
		}
		if v.Running || time.Since(st.At) < installedForUI {
			v.Job = &st
		}
	}
	return v
}

func (a *App) manager() string {
	if a.packageManager != nil {
		return a.packageManager()
	}
	return box.PackageManager()
}

// asset is the name of the package for this receiver.
func (a *App) asset() (string, error) {
	manager, arch := a.manager(), ""
	if manager == "dpkg" {
		arch = debArchitecture()
	}
	return selfupdate.ThisAsset(manager, arch)
}

// debArchitecture is what a Debian image calls itself.
var debArchitecture = sync.OnceValue(func() string {
	out, err := exec.Command("dpkg", "--print-architecture").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
})

// CheckUpdate looks for a new version now.
func (a *App) CheckUpdate(ctx context.Context) (UpdateView, error) {
	latest, err := releases.Latest(ctx)
	now := a.now()
	a.mu.Lock()
	a.st.Update.CheckedAt, a.st.Update.Error = &now, ""
	if err != nil {
		a.st.Update.Error = redact.Text(err.Error())
	} else {
		if latest != a.st.Update.Latest && selfupdate.Newer(latest, a.cfg.Version) {
			a.log.Printf("update: version %s is available", latest)
		}
		a.st.Update.Latest = latest
	}
	a.save()
	a.mu.Unlock()
	return a.UpdateState(), err
}

func (a *App) updateIfDue(ctx context.Context) {
	now := a.now()
	a.mu.Lock()
	u, s := a.st.Update, a.st.Settings
	a.mu.Unlock()
	if s.AutoUpdate == "off" {
		return
	}
	every := updateEvery
	if u.Error != "" {
		every = updateAgain
	}
	if u.CheckedAt == nil || now.Sub(*u.CheckedAt) >= every || u.CheckedAt.After(now.Add(clockSlack)) {
		if v, err := a.CheckUpdate(ctx); err == nil {
			u.Latest = v.Latest
		}
	}
	// At the hour of the nightly refresh (4 o'clock when that is off), after
	// it is done, and never twice for the same version. A download that
	// failed is tried again.
	hour := s.RefreshHour
	if hour < 0 {
		hour = 4
	}
	if s.AutoUpdate == "install" && now.Hour() == hour && now.Minute() >= 20 && u.Tried != u.Latest &&
		selfupdate.Newer(u.Latest, a.cfg.Version) && now.Sub(a.autoTried).Abs() >= 15*time.Minute {
		a.autoTried = now
		if err := a.InstallUpdate(); err != nil {
			a.log.Printf("update: %v", err)
		}
	}
}

var ErrUpdateRunning = i18n.Error("An update is running already")

// InstallUpdate starts the installation of the newest release in the
// background. The service is replaced along the way; UpdateState tells the
// progress before and after.
func (a *App) InstallUpdate() error {
	v := a.UpdateState()
	switch {
	case v.Running:
		return ErrUpdateRunning
	case !v.Available:
		return i18n.Error("There is no newer version")
	case v.Asset == "":
		return i18n.Error("This receiver has neither opkg nor dpkg: update it the way it was installed")
	}
	if !a.updating.CompareAndSwap(false, true) {
		return ErrUpdateRunning
	}
	st := selfupdate.Status{State: "downloading", From: v.Current, To: v.Latest}
	selfupdate.WriteStatus(a.updateStatusFile(), st)
	go func() {
		defer a.updating.Store(false)
		if err := a.installUpdate(a.bg, v, st); err != nil {
			a.log.Printf("update to %s: %v", v.Latest, err)
			st.State, st.Error = "failed", redact.Text(err.Error())
			selfupdate.WriteStatus(a.updateStatusFile(), st)
		}
	}()
	return nil
}

func (a *App) installUpdate(ctx context.Context, v UpdateView, st selfupdate.Status) error {
	dir := filepath.Join(os.TempDir(), updateFolder)
	os.RemoveAll(dir) // what a former update left, its log included
	if err := os.Mkdir(dir, 0o700); err != nil {
		return err
	}
	// The package (5 MB) and a copy of the program (12 MB) go to /tmp, the
	// new program to the flash while the old one is still in use.
	if sp, err := diskSpace(dir); err == nil && sp.Total > 0 && sp.Free < 24<<20 {
		return ErrNoSpace{Dir: dir, Free: sp.Free}
	}
	if sp, err := diskSpace("/usr/bin"); err == nil && sp.Total > 0 && sp.Free < 6<<20 {
		return ErrNoSpace{Dir: "/usr", Free: sp.Free}
	}
	a.log.Printf("update: downloading version %s (%s)", v.Latest, v.Asset)
	last := -1
	file, err := releases.Download(ctx, v.Latest, v.Asset, dir, func(done, total int64) {
		if total <= 0 {
			return
		}
		if p := int(done * 100 / total); p/10 != last/10 {
			last, st.Percent = p, p
			selfupdate.WriteStatus(a.updateStatusFile(), st)
		}
	})
	if err != nil {
		return err
	}
	if err := a.saveCopy(); err != nil {
		a.log.Printf("backup: %v", err)
	}
	a.SaveLibrary()
	st.State, st.Percent = "installing", 0
	selfupdate.WriteStatus(a.updateStatusFile(), st)
	a.log.Printf("update: installing version %s", v.Latest)
	a.updateTried(v.Latest) // first: the package replaces this service
	install, again := selfupdate.InstallCommands(a.manager(), file)
	err = selfupdate.Start(selfupdate.Plan{
		Package: file,
		Install: install,
		Again:   again,
		From:    v.Current,
		To:      v.Latest,
		Summary: "http://127.0.0.1:" + a.cfg.Port + "/api/summary",
		Status:  a.updateStatusFile(),
		Binary:  "/usr/bin/buketmatik",
		Init:    "/etc/init.d/buketmatik",
		Dir:     dir,
	})
	if err != nil {
		a.updateTried("")
	}
	return err
}

func (a *App) updateTried(version string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.st.Update.Tried = version
	a.save()
}
