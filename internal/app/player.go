package app

import (
	"context"
	"os"
	"path/filepath"

	"dreaminator/internal/i18n"
)

// Service types 5001 (gstplayer) and 5002 (exteplayer3) only exist when the
// ServiceApp plugin is installed. Without it Enigma2 knows nothing about such
// bouquet entries: OpenWebif lists them as "<n/a>" and they do not play. So
// the bouquets fall back to the built-in player until ServiceApp is there.

const builtinPlayer = 4097

func (a *App) serviceAppInstalled() bool {
	if a.cfg.PluginDir == "" {
		return true // not on a receiver (development): trust the setting
	}
	// PluginDir is .../Plugins/Extensions; ServiceApp is a system plugin.
	_, err := os.Stat(filepath.Join(filepath.Dir(a.cfg.PluginDir), "SystemPlugins", "ServiceApp"))
	return err == nil
}

// playerType is the service type written for IPTV channels.
func (a *App) playerType(s Settings) int {
	if s.ServiceType == builtinPlayer || a.serviceAppInstalled() {
		return s.ServiceType
	}
	return builtinPlayer
}

// playerWarning explains the fallback on the TV and in the web interface.
func (a *App) playerWarning(s Settings) string {
	if a.playerType(s) == s.ServiceType {
		return ""
	}
	return i18n.T("ServiceApp is not installed, so the IPTV channels use the standard player (4097). Install enigma2-plugin-systemplugins-serviceapp and restart the receiver's interface.")
}

// checkPlayer rewrites the bouquets when the usable player changed since
// they were written (ServiceApp installed or removed).
func (a *App) checkPlayer(ctx context.Context) {
	a.mu.Lock()
	want, written := a.playerType(a.st.Settings), a.writtenType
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
