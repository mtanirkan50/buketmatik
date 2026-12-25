package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"buketmatik/internal/i18n"
	"buketmatik/internal/selfupdate"
)

// Two plugins of the image complete BuketMatik: EPGImport brings the
// programme guide into Enigma2, ServiceApp the players 5001 and 5002. Each
// image builds its own, so they come from the image's feed. They are not
// dependencies of the package: with an unreachable feed opkg would then
// refuse to install BuketMatik itself.

// Helper is one of them. The names are fixed; a request only picks one.
type Helper struct {
	ID        string `json:"id"`
	Package   string `json:"package"`
	Folder    string `json:"-"`
	Installed bool   `json:"installed"`
	// Restart: Enigma2 finds it only after its interface was restarted.
	Restart bool `json:"restart,omitempty"`
	// needs is the flash it takes with its libraries.
	needs int64
}

var helpers = []Helper{
	{ID: "epgimport", Package: "enigma2-plugin-extensions-epgimport", Folder: "Extensions/EPGImport", needs: 3 << 20},
	{ID: "serviceapp", Package: "enigma2-plugin-systemplugins-serviceapp", Folder: "SystemPlugins/ServiceApp", Restart: true, needs: 25 << 20}, // with exteplayer3 and ffmpeg
}

type HelpersView struct {
	Manager string   `json:"manager"` // opkg, dpkg or ""
	Items   []Helper `json:"items"`
	Players []string `json:"players"` // programs ServiceApp can start here
	Job     *Job     `json:"job,omitempty"`
}

func (a *App) Helpers() HelpersView {
	v := HelpersView{Manager: a.manager(), Players: []string{}, Job: a.jobs.view()}
	for _, h := range helpers {
		h.Installed = a.pluginInstalled(h.Folder)
		v.Items = append(v.Items, h)
	}
	for _, t := range []int{5001, 5002} {
		if a.playerProgram(t) {
			v.Players = append(v.Players, playerPrograms[t][0])
		}
	}
	return v
}

var unknownPackage = regexp.MustCompile(`(?i)unknown package|unable to locate package|no packages found|cannot find package|has no installation candidate`)

// InstallHelper installs a helper from the image's feed in the background.
func (a *App) InstallHelper(id string) error {
	var h Helper
	for _, c := range helpers {
		if c.ID == id {
			h = c
		}
	}
	if h.ID == "" {
		return ErrNotFound
	}
	manager := a.manager()
	if manager == "" {
		return i18n.Error("This receiver has neither opkg nor dpkg")
	}
	if err := checkRoom("/usr", h.needs); err != nil {
		return err
	}
	return a.jobs.start(h.ID, func(run func(args ...string) (string, error)) error {
		a.log.Printf("installing %s", h.Package)
		update, install := []string{"opkg", "update"}, []string{"opkg", "install", h.Package}
		if manager == "dpkg" {
			update, install = []string{"apt-get", "update"}, []string{"apt-get", "install", "-y", "--no-remove", h.Package}
		}
		// An unreachable feed may still have the package in its old lists.
		patiently(run, update)
		out, err := patiently(run, install)
		switch {
		case a.pluginInstalled(h.Folder):
			err = nil // some opkg versions report other packages' problems
		case unknownPackage.MatchString(out):
			err = errors.New(i18n.T("The image's feed does not have %s", h.Package))
		case selfupdate.Busy(out):
			err = i18n.Error("Another installation is running on the receiver; try again later")
		case err == nil:
			err = errors.New(i18n.T("%s was not installed", h.Package))
		default:
			err = fmt.Errorf("%s: %s", h.Package, lastWords(out, err))
		}
		if err != nil {
			a.log.Printf("installing %s: %v", h.Package, err)
			return err
		}
		a.log.Printf("%s is installed", h.Package)
		a.helperInstalled(h)
		return nil
	})
}

// patiently repeats a command while another installation holds the lock.
func patiently(run func(args ...string) (string, error), args []string) (out string, err error) {
	for try := 0; try < 12; try++ {
		if out, err = run(args...); err == nil || !selfupdate.Busy(out) {
			break
		}
		time.Sleep(lockPause)
	}
	return out, err
}

var lockPause = 10 * time.Second

func lastWords(out string, err error) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if l := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(lines[len(lines)-1]), "* ")); l != "" {
		return l
	}
	return err.Error()
}

// helperInstalled makes Enigma2 load a plugin that can be loaded without a
// restart, and gives EPGImport the guide.
func (a *App) helperInstalled(h Helper) {
	if !h.Restart {
		a.loadPlugins(a.bg)
	}
	if h.ID == "epgimport" {
		a.bgWork.Add(1)
		go func() {
			defer a.bgWork.Done()
			a.RebuildEPG(a.bg, true)
		}()
	}
}

// loadPlugins makes Enigma2 look for new plugins without a restart.
func (a *App) loadPlugins(ctx context.Context) {
	w := a.webif(a.settings())
	if !w.Enabled() {
		return
	}
	if err := w.ReloadPlugins(ctx); err != nil {
		a.log.Printf("plugins: %v", err)
		return
	}
	a.log.Print("plugins: Enigma2 looked for new ones")
}

// freshMark is written by the package's installation script: this start is
// the first of a new installation (or of a new version).
const freshMark = ".installed"

// freshInstall does what used to be left to the owner: the TV loads the new
// plugin, and the helpers come from the image's feed.
func (a *App) freshInstall(ctx context.Context) {
	mark := filepath.Join(a.cfg.DataDir, freshMark)
	data, err := os.ReadFile(mark)
	if err != nil {
		return
	}
	if _, _, _, alive := a.PluginSeen(); !alive {
		a.loadPlugins(ctx)
	}
	kind, count, _ := strings.Cut(strings.TrimSpace(string(data)), " ")
	if kind != "new" || a.cfg.PluginDir == "" || a.manager() == "" {
		os.Remove(mark)
		return
	}
	round, _ := strconv.Atoi(count)
	a.bgWork.Add(1)
	go func() {
		defer a.bgWork.Done()
		// The mark stays until both are there: the receiver may be switched
		// off meanwhile, or have no internet connection yet.
		for ; round >= 0 && round < len(helpersAfter); round++ {
			if !pause(ctx, helpersAfter[round]) {
				return
			}
			os.WriteFile(mark, []byte(fmt.Sprintf("new %d\n", round+1)), 0o644)
			if a.installHelpers(ctx) {
				break
			}
			if ctx.Err() != nil {
				return
			}
		}
		os.Remove(mark)
	}()
}

// helpersAfter: when a new installation looks for its helpers. At first the
// package manager is still busy with BuketMatik itself.
var helpersAfter = []time.Duration{time.Minute, 10 * time.Minute, time.Hour}

// installHelpers installs the helpers that are not there, one after the
// other, and tells whether both are there then.
func (a *App) installHelpers(ctx context.Context) bool {
	all := true
	for _, h := range helpers {
		for !a.pluginInstalled(h.Folder) {
			err := a.InstallHelper(h.ID)
			if err != nil && !errors.Is(err, ErrBusy) {
				a.log.Printf("%s: %v", h.Package, err)
			}
			if !pause(ctx, helperPause) {
				return false
			}
			if !errors.Is(err, ErrBusy) {
				break
			}
		}
		for a.jobs.running() {
			if !pause(ctx, helperPause) {
				return false
			}
		}
		all = all && a.pluginInstalled(h.Folder)
	}
	return all
}

var helperPause = 3 * time.Second

// playerWanted installs ServiceApp when a player that needs it was chosen,
// once per start of the service.
func (a *App) playerWanted() {
	s := a.settings()
	if a.helperTried || playerPrograms[s.ServiceType] == nil || a.serviceAppInstalled() || a.manager() == "" {
		return
	}
	err := a.InstallHelper("serviceapp")
	if errors.Is(err, ErrBusy) {
		return
	}
	a.helperTried = true
	if err != nil {
		a.log.Printf("ServiceApp for the chosen player: %v", err)
	}
}

func (j *jobRunner) running() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.job != nil && j.job.State == "running"
}
