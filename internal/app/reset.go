package app

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"buketmatik/internal/box"
	"buketmatik/internal/enigma"
	"buketmatik/internal/i18n"
)

// ResetWhat names the parts to start over with.
type ResetWhat struct {
	Lists     bool `json:"lists"`     // the lists made here, also on the TV
	Playlists bool `json:"playlists"` // the playlists with their logins
	Library   bool `json:"library"`   // favorites and recents of the TV catalog
	Settings  bool `json:"settings"`
}

// Reset removes the chosen parts. The web password and the language stay.
func (a *App) Reset(ctx context.Context, what ResetWhat) error {
	if what == (ResetWhat{}) {
		return i18n.Error("Choose what to remove")
	}
	lang := i18n.Override()
	if what.Playlists {
		a.mu.Lock()
		var ids []string
		for _, s := range a.st.Sources {
			ids = append(ids, s.ID)
		}
		a.mu.Unlock()
		for _, id := range ids {
			if err := a.DeleteSource(id); err != nil {
				return err
			}
		}
		// Kept for the owner, but no longer read: it names the playlists.
		if a.cfg.ConfigFile != "" {
			os.Rename(a.cfg.ConfigFile, a.cfg.ConfigFile+".old")
		}
	}
	a.mu.Lock()
	if what.Playlists {
		a.st.ProvisionHash, a.st.ProvisionError, a.st.GuideMatches = "", "", nil
	}
	if what.Lists {
		a.st.Bouquets = []*Bouquet{{ID: newID(), Name: FavoritesList()}}
		a.touch()
	}
	if what.Settings {
		s := DefaultSettings()
		s.WebifURL = a.st.Settings.WebifURL
		a.st.Settings = s
		a.st.TMDB = TMDBConfig{}
		a.touch()
	}
	a.save()
	a.mu.Unlock()
	if what.Playlists && lang != "" {
		if err := a.SetLanguage(lang); err != nil { // was in the file moved away
			a.log.Printf("language: %v", err)
		}
	}
	if what.Library {
		a.clearLibrary()
	}
	if what.Lists || what.Playlists {
		a.copy.mu.Lock()
		os.Remove(a.copyPath()) // written again when there is something to keep
		a.copy.sum = ""
		a.copy.mu.Unlock()
		if err := a.Apply(ctx); err != nil {
			return err
		}
	}
	a.log.Printf("reset: lists %v, playlists %v, library %v, settings %v", what.Lists, what.Playlists, what.Library, what.Settings)
	return nil
}

// CleanTV takes everything BuketMatik put into the image out again: the
// lists, the guide source, the logos. The package runs it before it is
// removed. The settings stay, and with them the wish to see the lists: when
// the package is installed again, they are sent to the TV by themselves.
func (a *App) CleanTV(ctx context.Context) error {
	a.applyMu.Lock()
	defer a.applyMu.Unlock()
	err := enigma.WriteBouquets(a.cfg.E2Dir, builtinPlayer, nil, false)
	enigma.RemoveEPGImport(a.cfg.EPGImportDir)
	if tickErr := enigma.TickEPGImportSource(ctx, a.cfg.E2Dir, false); tickErr != nil {
		a.log.Printf("EPGImport: %v", tickErr)
	}
	a.removePicons()
	a.mu.Lock()
	a.st.BouquetFormat = 0
	a.save()
	s := a.st.Settings
	a.mu.Unlock()
	if w := a.webif(s); w.Enabled() {
		if reloadErr := w.ReloadBouquets(ctx); reloadErr != nil {
			a.log.Printf("lists: %v", reloadErr)
		}
	}
	return err
}

// PackageName is the package's name in every package manager.
const PackageName = "enigma2-plugin-extensions-buketmatik"

// Uninstall removes the package. Its scripts stop this service first, so
// the package manager runs on its own; purge also deletes the settings.
func (a *App) Uninstall(purge bool) error {
	var remove string
	switch a.manager() {
	case "opkg":
		remove = "opkg remove " + PackageName
	case "dpkg":
		remove = "dpkg -r " + PackageName
	default:
		return i18n.Error("This receiver has neither opkg nor dpkg")
	}
	if box.StoppedWithUnit() {
		return i18n.Error("This version cannot remove itself: please run the installer with “uninstall”")
	}
	script := "sleep 2; " + remove
	if purge {
		script += `; [ -e /usr/bin/buketmatik ] || rm -rf "$1" "$2"`
	}
	out, err := os.OpenFile(filepath.Join(os.TempDir(), "buketmatik-remove.log"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()
	cmd := exec.Command("/bin/sh", "-c", script, "sh", a.cfg.DataDir, a.copyPath())
	cmd.Stdout, cmd.Stderr, cmd.Dir = out, out, "/"
	box.Detach(cmd)
	a.log.Printf("removing the package (settings too: %v)", purge)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// SetRestart tells the app how to replace the running service (main.go).
func (a *App) SetRestart(fn func()) { a.restart = fn }

// Restart starts the service again, a moment later so the answer to the
// request still gets out. It reports whether that is possible here.
func (a *App) Restart() bool {
	if a.restart == nil {
		return false
	}
	go func() {
		time.Sleep(300 * time.Millisecond)
		a.restart()
	}()
	return true
}
