package app

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"

	"buketmatik/internal/i18n"
)

// Service types: which player Enigma2 uses for an entry of a list.
//
//	4097       GStreamer, part of every image
//	1          Enigma2's own playback of MPEG-TS over http: fast zapping,
//	           recording and timeshift like satellite, but no HLS (.m3u8)
//	5001, 5002 gstplayer and exteplayer3, through the ServiceApp plugin
//
// Without ServiceApp Enigma2 knows nothing about 5001 and 5002: OpenWebif
// lists such entries as "<n/a>" and they do not play. So the bouquets fall
// back to the built-in player until ServiceApp is there.

const (
	builtinPlayer = 4097
	tsPlayer      = 1
)

// playerPrograms are what ServiceApp starts for its service types.
var playerPrograms = map[int][]string{
	5001: {"gstplayer_gst-1.0", "gstplayer"},
	5002: {"exteplayer3"},
}

func validPlayer(t int) bool {
	return t == builtinPlayer || t == tsPlayer || playerPrograms[t] != nil
}

// pluginInstalled looks for a folder of Enigma2's plugins, such as
// "SystemPlugins/ServiceApp".
func (a *App) pluginInstalled(name string) bool {
	if a.cfg.PluginDir == "" {
		return false
	}
	// PluginDir is .../Plugins/Extensions.
	_, err := os.Stat(filepath.Join(filepath.Dir(a.cfg.PluginDir), filepath.FromSlash(name)))
	return err == nil
}

func (a *App) serviceAppInstalled() bool {
	if a.cfg.PluginDir == "" {
		return true // not on a receiver (development): trust the setting
	}
	return a.pluginInstalled("SystemPlugins/ServiceApp")
}

// serviceAppReady: Enigma2 loads ServiceApp only when it starts, so right
// after an installation it does not know 5001 and 5002 yet, and lists with
// them would stay black. The plugin's last word counts until the next Enigma2
// process reports; without one the folder has to do.
func (a *App) serviceAppReady() bool {
	if !a.serviceAppInstalled() {
		return false
	}
	a.plugin.mu.Lock()
	defer a.plugin.mu.Unlock()
	loaded := a.plugin.info.ServiceApp
	return loaded == nil || *loaded
}

// playerProgram reports whether the program behind a ServiceApp player is
// on the receiver. Images name and place them differently, so a missing one
// is worth a warning, not a reason to use another player.
func (a *App) playerProgram(t int) bool {
	if a.cfg.PluginDir == "" || playerPrograms[t] == nil {
		return true
	}
	for _, name := range playerPrograms[t] {
		if _, err := exec.LookPath(name); err == nil {
			return true
		}
	}
	return false
}

// playerType is the service type written for IPTV channels.
func (a *App) playerType(s Settings) int {
	if playerPrograms[s.ServiceType] == nil || a.serviceAppReady() {
		return s.ServiceType
	}
	return builtinPlayer
}

// playerWarning explains the fallback on the TV and in the web interface.
func (a *App) playerWarning(s Settings) string { return a.playerTrouble(s).text }

func (a *App) playerTrouble(s Settings) trouble {
	switch {
	case a.playerType(s) != s.ServiceType && a.serviceAppInstalled():
		return trouble{i18n.T("ServiceApp is installed, but Enigma2 loads it only when it starts: restart the receiver's interface (web interface: System). Until then the IPTV channels use the standard player (4097)."), fixRestartGUI}
	case a.playerType(s) != s.ServiceType:
		return trouble{i18n.T("ServiceApp is not installed, so the IPTV channels use the standard player (4097). Install it in the web interface (System) and restart the receiver's interface."), fixServiceApp}
	case !a.playerProgram(s.ServiceType):
		return trouble{i18n.T("The program %s for the chosen player is not on the receiver: if channels stay black, choose the standard player (4097).", playerPrograms[s.ServiceType][0]), fixSettings}
	case s.ServiceType == tsPlayer && s.StreamFormat == "m3u8":
		return trouble{i18n.T("The chosen player (1) plays MPEG-TS only: set the Xtream stream format to MPEG-TS."), fixSettings}
	}
	return trouble{}
}

// checkPlayer rewrites the bouquets when the usable player changed since
// they were written (ServiceApp installed and loaded, or removed).
func (a *App) checkPlayer(ctx context.Context) {
	a.mu.Lock()
	want, written := a.playerType(a.st.Settings), a.st.WrittenType
	if written == 0 || written == want {
		a.mu.Unlock()
		return
	}
	a.touch()
	a.mu.Unlock()
	a.log.Printf("player changed from %d to %d: rewriting the bouquets", written, want)
	if err := a.Apply(ctx); err != nil {
		a.log.Printf("player change: %v", err)
	}
}
