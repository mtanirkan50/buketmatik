package app

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"time"

	"buketmatik/internal/box"
	"buketmatik/internal/enigma"
	"buketmatik/internal/i18n"
	"buketmatik/internal/logbuf"
	"buketmatik/internal/redact"
)

// The receiver is reached through its web interface (OpenWebif, or the
// classic one of DreamOS) or through the BuketMatik plugin inside Enigma2,
// whichever is there.

func (a *App) settings() Settings {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.st.Settings
}

type BoxView struct {
	OK        bool   `json:"ok"`
	Standby   bool   `json:"standby"`
	Recording bool   `json:"recording,omitempty"`
	Current   string `json:"current,omitempty"`
	Error     string `json:"error,omitempty"`
	// Control is how the TV is reached: openwebif, webinterface, plugin or
	// none. None is normal right after installing: the plugin is loaded with
	// the next start of Enigma2.
	Control string `json:"control"`
}

// Box is the receiver's state for the interface's header.
func (a *App) Box(ctx context.Context) BoxView {
	_, plugin, _, alive := a.PluginSeen()
	w := a.webif(a.settings())
	if w.Enabled() {
		st, err := w.Status(ctx)
		if err == nil {
			return BoxView{OK: true, Standby: st.Standby, Recording: st.Recording, Current: st.Current, Control: w.LastKind()}
		}
		if !alive {
			return BoxView{Error: err.Error(), Control: "none"}
		}
	}
	if alive {
		return BoxView{OK: true, Standby: plugin.Standby, Recording: plugin.Recording, Current: plugin.Current, Control: "plugin"}
	}
	return BoxView{Error: i18n.T("The OpenWebif address is not set in the settings"), Control: "none"}
}

// Zap plays a playlist channel on the TV.
func (a *App) Zap(ctx context.Context, sourceID, channelID string) error {
	a.mu.Lock()
	ch := a.channel(sourceID, channelID)
	s := a.st.Settings
	var svc enigma.Service
	if ch != nil {
		svc = enigma.Service{Key: sourceID + "/" + channelID, URL: ch.URL, Name: ch.Name}
	}
	a.mu.Unlock()
	if ch == nil {
		return ErrNotFound
	}
	ref := enigma.ServiceRef(a.playerType(s), svc)
	err := a.webif(s).Zap(ctx, ref)
	if err != nil && a.pluginCan(cmdZap) {
		return a.pluginDo(ctx, cmdZap, map[string]any{"ref": ref})
	}
	return err
}

// PlayOnTV starts a movie, an episode or, with start, a recording of a
// channel in the catalog's player on the TV: the remote control does what it
// does there, and the channel from before comes back afterwards. The address
// goes from the service to the plugin only, never to a browser.
func (a *App) PlayOnTV(ctx context.Context, source, key, id string, start int64) error {
	if _, section, rest, ok := parseCatalogID(id); ok && section == "itv" && len(rest) == 1 && start == 0 {
		return a.Zap(ctx, source, rest[0])
	}
	if !a.pluginCan(cmdPlay) {
		return ErrNoPlugin
	}
	var play CatalogPlayback
	if start != 0 {
		rec, err := a.CatalogPlayArchive(ctx, source, key, id, start)
		if err != nil {
			return err
		}
		play = rec.CatalogPlayback
		play.Name = rec.Archive.Title + " · " + rec.Name
	} else {
		var err error
		if play, err = a.CatalogPlayEntry(ctx, source, key, id); err != nil {
			return err
		}
	}
	return a.pluginDo(ctx, cmdPlay, map[string]any{"playback": play})
}

// Message shows a text on the TV.
func (a *App) Message(ctx context.Context, text string, seconds int) error {
	err := a.webif(a.settings()).Message(ctx, text, seconds)
	if err != nil && a.pluginCan(cmdMessage) {
		return a.pluginDo(ctx, cmdMessage, map[string]any{"text": text, "timeout": seconds})
	}
	return err
}

// ErrRestartByHand: nothing on this receiver can restart its interface.
var ErrRestartByHand = i18n.Error("This receiver's interface cannot be restarted from here: restart it with the remote control (Menu → Standby / Restart → Restart GUI)")

// RestartGUI restarts Enigma2 (not the receiver), which loads new plugins
// and code. It never cuts a recording unless force is set. via tells how.
func (a *App) RestartGUI(ctx context.Context, force bool) (via string, err error) {
	if b := a.Box(ctx); b.Recording && !force {
		return "", ErrRecording
	}
	if a.pluginCan(cmdRestartGUI) {
		switch err := a.pluginDo(ctx, cmdRestartGUI, map[string]any{"force": force}); err {
		case nil:
			a.guiGone()
			return "plugin", nil
		case ErrRecording:
			return "", err
		}
	}
	if w := a.webif(a.settings()); w.Enabled() {
		if err := w.RestartGUI(ctx); err == nil {
			a.guiGone()
			return "webinterface", nil
		}
	}
	cmd := guiRestartCommand(a.root(), force)
	if cmd == nil {
		return "", ErrRestartByHand
	}
	box.Detach(cmd)
	if err := cmd.Start(); err != nil {
		return "", err
	}
	go cmd.Wait()
	a.guiGone()
	return "system", nil
}

// guiGone forgets the plugin until it asks again: the interface should say
// "restarting", not talk to a plugin that is no longer there.
func (a *App) guiGone() {
	a.plugin.mu.Lock()
	a.plugin.asked, a.plugin.infoAt = time.Time{}, time.Time{}
	a.plugin.mu.Unlock()
}

// guiRestartCommand is the last way, without any help of Enigma2 (right
// after the first installation on an image without a web interface): systemd
// runs it on DreamOS; elsewhere it belongs to runlevel 3. Both end Enigma2
// the regular way, so it saves its settings; but nothing can ask about a
// recording first, so it needs force.
func guiRestartCommand(root string, force bool) *exec.Cmd {
	if !force {
		return nil
	}
	if _, err := os.Stat(root + "/run/systemd/system"); err == nil {
		if exec.Command("systemctl", "cat", "enigma2.service").Run() == nil {
			return exec.Command("systemctl", "restart", "enigma2.service")
		}
		return nil
	}
	inittab, err := os.ReadFile(root + "/etc/inittab")
	if err != nil {
		return nil
	}
	for _, line := range strings.Split(string(inittab), "\n") {
		f := strings.SplitN(strings.TrimSpace(line), ":", 4)
		if len(f) == 4 && !strings.HasPrefix(f[0], "#") && f[1] == "3" && strings.Contains(f[3], "enigma2") {
			return exec.Command("/bin/sh", "-c", "init 4; sleep 4; init 3")
		}
	}
	return nil
}

func (a *App) root() string {
	if a.cfg.Root != "" {
		return a.cfg.Root
	}
	return "/"
}

// CanForceGUIRestart: the interface can be restarted, but only without
// asking the TV about recordings first.
func (a *App) CanForceGUIRestart() bool { return guiRestartCommand(a.root(), true) != nil }

// Settings returns the current settings.
func (a *App) Settings() Settings { return a.settings() }

// Log returns the service's log lines after seq, without logins: lines from
// here end up in forums.
func (a *App) Log(seq uint64, limit int) ([]logbuf.Line, uint64) {
	if a.cfg.Logs == nil {
		return []logbuf.Line{}, 0
	}
	lines, next := a.cfg.Logs.After(seq, limit)
	secrets := a.secrets()
	for i := range lines {
		lines[i].Text = redact.Values(lines[i].Text, secrets...)
	}
	return lines, next
}

// LogText is the whole kept log.
func (a *App) LogText() string {
	if a.cfg.Logs == nil {
		return ""
	}
	return redact.Values(a.cfg.Logs.Text(), a.secrets()...)
}
