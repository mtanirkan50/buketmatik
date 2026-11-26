// Always trust Go's bundled root certificates: the receiver's own CA bundle
// is years out of date and rejects many modern HTTPS playlist hosts.
//go:debug x509usefallbackroots=1

package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"syscall"
	"time"

	_ "golang.org/x/crypto/x509roots/fallback"

	"buketmatik/internal/app"
	"buketmatik/internal/i18n"
	"buketmatik/internal/server"
	"buketmatik/web"
)

var version = "dev"

func main() {
	listen := flag.String("listen", ":8088", "address of the web interface")
	dataDir := flag.String("data", "/etc/buketmatik", "folder for settings and cache")
	e2Dir := flag.String("e2dir", "/etc/enigma2", "folder with the Enigma2 bouquets")
	epgDir := flag.String("epgimport-dir", "/etc/epgimport", "EPGImport settings folder")
	pluginDir := flag.String("plugin-dir", "/usr/lib/enigma2/python/Plugins/Extensions", "Enigma2 plugin folder")
	publicURL := flag.String("public-url", "", "address EPGImport fetches the guide from (default http://127.0.0.1:<port>)")
	webif := flag.String("webif", "http://127.0.0.1", "default OpenWebif address (empty: do not contact the receiver)")
	logFile := flag.String("log", "", "log file (default stderr)")
	piconDir := flag.String("picon-dir", "", "picon folder (default: the one Enigma2 uses)")
	passwordFile := flag.String("password-file", "", "web password file, created with a random password if missing (default <data>/web-password)")
	configFile := flag.String("config", "", "config.xml with suppliers, language and settings, applied when it changes (default <data>/config.xml)")
	settingsFile := flag.String("e2settings", i18n.DefaultSettingsPath, "Enigma2 settings file; the interface follows its menu language")
	showVersion := flag.Bool("version", false, "print the version")
	flag.Parse()

	if *showVersion {
		os.Stdout.WriteString(version + "\n")
		return
	}
	// Receivers have little RAM to spare next to Enigma2: a share of it,
	// see memlimit.go.
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(receiverMemoryLimit())
	}

	var out io.Writer = os.Stderr
	if *logFile != "" {
		if st, err := os.Stat(*logFile); err == nil && st.Size() > 1<<20 {
			os.Remove(*logFile)
		}
		f, err := os.OpenFile(*logFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			log.Fatal(err)
		}
		defer f.Close()
		out = f
	}
	logger := log.New(out, "", log.LstdFlags)

	_, port, err := net.SplitHostPort(*listen)
	if err != nil {
		logger.Fatalf("invalid -listen: %v", err)
	}
	if *publicURL == "" {
		*publicURL = "http://127.0.0.1:" + port
	}

	defaults := app.DefaultSettings()
	defaults.WebifURL = *webif
	cfg := app.Config{
		DataDir:      *dataDir,
		E2Dir:        *e2Dir,
		EPGImportDir: *epgDir,
		PluginDir:    *pluginDir,
		PublicURL:    *publicURL,
		Port:         port,
		Version:      version,
	}
	if *piconDir != "" {
		cfg.PiconCandidates = []string{*piconDir}
	}
	// The language must be known before the state is loaded: the first
	// start names the default channel list in it.
	i18n.SetSettingsPath(*settingsFile)
	if *configFile == "" {
		*configFile = filepath.Join(*dataDir, "config.xml")
	}
	if data, err := os.ReadFile(*configFile); err == nil {
		if c, err := app.ParseProvision(data); err == nil {
			i18n.SetOverride(c.Language)
		}
	}
	cfg.ConfigFile = *configFile
	a, err := app.New(cfg, defaults, logger)
	if err != nil {
		logger.Fatal(err)
	}

	if *passwordFile == "" {
		*passwordFile = filepath.Join(*dataDir, "web-password")
	}
	password, err := server.LoadOrCreatePassword(*passwordFile)
	if err != nil {
		logger.Fatalf("web password: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	a.Start(ctx)
	go a.WatchProvision(ctx, *configFile, 30*time.Second)

	srv := &http.Server{
		Addr:              *listen,
		Handler:           server.Protect(server.New(a, web.Static()), password),
		ReadHeaderTimeout: 10 * time.Second,
	}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(shutdown)
		// After the last request: favorites and recents of the last minute reach the flash too.
		a.SaveLibrary()
	}()

	logger.Printf("buketmatik %s listening on %s", version, *listen)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Fatal(err)
	}
	<-stopped
}
