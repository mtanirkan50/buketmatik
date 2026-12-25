// Always trust Go's bundled root certificates: the receiver's own CA bundle
// is years out of date and rejects many modern HTTPS playlist hosts.
//go:debug x509usefallbackroots=1

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"syscall"
	"time"

	_ "golang.org/x/crypto/x509roots/fallback"

	"buketmatik/internal/app"
	"buketmatik/internal/box"
	"buketmatik/internal/i18n"
	"buketmatik/internal/logbuf"
	"buketmatik/internal/selfupdate"
	"buketmatik/internal/server"
	"buketmatik/web"
)

// Set by the linker: the version, and when it was built (Unix seconds).
var version, buildDate = "dev", ""

func main() {
	listen := flag.String("listen", "", "address of the web interface (default: the port in <data>/port, else :8088)")
	dataDir := flag.String("data", "/etc/buketmatik", "folder for settings and cache")
	e2Dir := flag.String("e2dir", "/etc/enigma2", "folder with the Enigma2 bouquets")
	epgDir := flag.String("epgimport-dir", "/etc/epgimport", "EPGImport settings folder")
	pluginDir := flag.String("plugin-dir", findPluginDir(), "Enigma2 plugin folder")
	publicURL := flag.String("public-url", "", "address EPGImport fetches the guide from (default: it reads the file)")
	webif := flag.String("webif", "http://127.0.0.1", "default OpenWebif address (empty: do not contact the receiver)")
	logFile := flag.String("log", "", "log file (default stderr)")
	piconDir := flag.String("picon-dir", "", "picon folder (default: the one Enigma2 uses)")
	passwordFile := flag.String("password-file", "", "web password file, created with a random password if missing (default <data>/web-password)")
	configFile := flag.String("config", "", "config.xml with suppliers, language and settings, applied when it changes (default <data>/config.xml)")
	settingsFile := flag.String("e2settings", i18n.DefaultSettingsPath, "Enigma2 settings file; the interface follows its menu language")
	showVersion := flag.Bool("version", false, "print the version")
	ping := flag.Bool("ping", false, "wait for the running service, print its version and web address, and exit")
	cleanup := flag.Bool("cleanup", false, "take the lists, the guide source and the logos out of Enigma2 again (before removing the package)")
	applyUpdate := flag.String("apply-update", "", "install the update described in this file (used by the service itself)")
	flag.Parse()

	if *showVersion {
		os.Stdout.WriteString(version + "\n")
		return
	}
	if *applyUpdate != "" {
		os.Exit(runUpdate(*applyUpdate))
	}
	if *ping {
		os.Exit(runPing(*listen, *dataDir))
	}
	// Receivers have little RAM to spare next to Enigma2: a share of it,
	// see memlimit.go. When it runs out all the same, this process should go
	// and not Enigma2; it is started again. Its work (guide, logos, portal
	// pages) must not take the CPU from the picture either.
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(receiverMemoryLimit())
	}
	box.PreferAsVictim(500)
	box.LowerPriority(10)

	var also io.Writer = os.Stderr
	if *logFile != "" {
		also = nil
	}
	logs, err := logbuf.Open(*logFile, also)
	if err != nil {
		log.Printf("log: %v", err)
	}
	logger := log.New(logs, "", log.LstdFlags)
	keepCrash(*dataDir, logger)

	defaults := app.DefaultSettings()
	defaults.WebifURL = *webif
	cfg := app.Config{
		DataDir:      *dataDir,
		E2Dir:        *e2Dir,
		EPGImportDir: *epgDir,
		PluginDir:    *pluginDir,
		PublicURL:    *publicURL,
		Version:      version,
		BuildDate:    builtAt(),
		Logs:         logs,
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

	if *cleanup {
		cfg.Port = "0"
		a, err := app.New(cfg, defaults, log.New(os.Stderr, "BuketMatik: ", 0))
		if err != nil {
			logger.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := a.CleanTV(ctx); err != nil {
			fmt.Fprintln(os.Stderr, "BuketMatik:", err)
			os.Exit(1)
		}
		return
	}

	// The port first: the lists carry it, for Stalker channels.
	listener, port, err := openPort(*listen, *dataDir, logger)
	if err != nil {
		logger.Fatal(err)
	}
	cfg.Port = port
	a, err := app.New(cfg, defaults, logger)
	if err != nil {
		logger.Fatal(err)
	}

	if *passwordFile == "" {
		*passwordFile = filepath.Join(*dataDir, "web-password")
	}
	guard, err := server.NewGuard(server.New(a, web.Static()), *passwordFile, a.ConsoleUsed)
	if guard == nil {
		logger.Fatalf("web password: %v", err)
	}
	if err != nil {
		logger.Printf("web password: %v; every start makes a new one until it can be saved", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	srv := &http.Server{
		Handler:           guard,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		ErrorLog:          logger,
	}
	// A restart in place keeps the process id, so the init script's pid file
	// and systemd stay right; see box.Reexec.
	again := make(chan struct{}, 1)
	a.SetRestart(func() {
		select {
		case again <- struct{}{}:
		default:
		}
	})
	restart := false
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		select {
		case <-ctx.Done():
		case <-again:
			restart = true
		}
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(shutdown)
		// After the last request: favorites and recents of the last minute reach the flash too.
		a.SaveLibrary()
	}()
	a.Start(ctx)
	go a.WatchProvision(ctx, *configFile, 30*time.Second)

	logger.Printf("buketmatik %s listening on port %s", version, port)
	if err := srv.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Fatal(err)
	}
	<-stopped
	if restart {
		logger.Print("starting again")
		logs.Close()
		if err := box.Reexec(); err != nil {
			// Better ended than half alive: the init script or systemd starts
			// the service again.
			log.New(os.Stderr, "", log.LstdFlags).Printf("restart: %v", err)
			os.Exit(3)
		}
	}
}

func builtAt() time.Time {
	n, err := strconv.ParseInt(buildDate, 10, 64)
	if err != nil || n <= 0 {
		return time.Time{}
	}
	return time.Unix(n, 0)
}

// findPluginDir: some 64-bit images keep Enigma2 in /usr/lib64.
func findPluginDir() string {
	const dir = "/enigma2/python/Plugins/Extensions"
	for _, lib := range []string{"/usr/lib", "/usr/lib64"} {
		if st, err := os.Stat(lib + dir); err == nil && st.IsDir() {
			return lib + dir
		}
	}
	return "/usr/lib" + dir
}

// keepCrash writes the trace of a crash to a small file that survives a
// reboot: the log is in RAM, and the init script discards the output.
func keepCrash(dir string, logger *log.Logger) {
	path := filepath.Join(dir, "last-crash.log")
	if st, err := os.Stat(path); err == nil && st.Size() > 0 {
		logger.Printf("the service crashed before, on %s: see %s", st.ModTime().Format("2006-01-02 15:04"), path)
		if st.Size() > 128<<10 {
			os.Remove(path)
		}
	}
	os.MkdirAll(dir, 0o755)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close() // the runtime keeps its own copy
	debug.SetCrashOutput(f, debug.CrashOptions{})
}

func runUpdate(planFile string) int {
	l := log.New(os.Stderr, "", log.LstdFlags)
	plan, err := selfupdate.LoadPlan(planFile)
	if err != nil {
		l.Print(err)
		return 1
	}
	applier, err := selfupdate.NewApplier(l)
	if err == nil {
		err = applier.Apply(plan)
	}
	if err != nil {
		return 1
	}
	return 0
}

// pingPatience: seconds a service gets to answer. A first start on a slow
// receiver, with the port taken by another program (openPort), needs a while.
var pingPatience = 40

// runPing is for the package's scripts and installer.sh: does the service
// answer, and where?
func runPing(listen, dataDir string) int {
	c := &http.Client{Timeout: 3 * time.Second}
	for i := 0; i < pingPatience; i++ {
		// Looked up each time: the service may be moving to a free port.
		port := configuredPort(listen, dataDir)
		version, address := selfupdate.Running(context.Background(), c, "http://127.0.0.1:"+port+"/api/summary")
		if version != "" {
			if address == "" {
				address = "http://<receiver>:" + port
			}
			fmt.Println(version, address)
			return 0
		}
		time.Sleep(time.Second)
	}
	return 1
}

// ---- port ----

const defaultPort = "8088"

func portFile(dataDir string) string { return filepath.Join(dataDir, "port") }

// configuredPort is -listen's port, the one chosen before, or 8088.
func configuredPort(listen, dataDir string) string {
	if _, port, err := net.SplitHostPort(listen); err == nil && port != "" {
		return port
	}
	if b, err := os.ReadFile(portFile(dataDir)); err == nil {
		if n, err := strconv.Atoi(string(trimSpace(b))); err == nil && n > 0 && n < 65536 {
			return strconv.Itoa(n)
		}
	}
	return defaultPort
}

func trimSpace(b []byte) []byte {
	for len(b) > 0 && (b[len(b)-1] == '\n' || b[len(b)-1] == '\r' || b[len(b)-1] == ' ') {
		b = b[:len(b)-1]
	}
	return b
}

// portPatience is how often a port in use is tried, twice a second.
var portPatience = 20

// openPort opens the web interface's port. When another program has it, the
// next free one is taken and kept: the plugin, EPGImport and the lists read
// it from the file, and an address that changed with every start would be
// useless as a bookmark.
func openPort(listen, dataDir string, logger *log.Logger) (net.Listener, string, error) {
	port := configuredPort(listen, dataDir)
	address := listen
	if address == "" {
		address = ":" + port
	}
	var l net.Listener
	var err error
	// The service before this one may still be closing.
	for i := 0; i < portPatience; i++ {
		if l, err = net.Listen("tcp", address); err == nil {
			return l, port, nil
		}
		if !portTaken(err) {
			return nil, "", err
		}
		time.Sleep(500 * time.Millisecond)
	}
	if listen != "" {
		return nil, "", err // asked for by hand
	}
	taken := port
	for n := 8089; n < 8100; n++ {
		if l, err = net.Listen("tcp", ":"+strconv.Itoa(n)); err == nil {
			port = strconv.Itoa(n)
			if err := os.WriteFile(portFile(dataDir), []byte(port+"\n"), 0o644); err != nil {
				logger.Print(err)
			}
			logger.Printf("port %s belongs to another program: the web interface is on port %s from now on", taken, port)
			return l, port, nil
		}
	}
	return nil, "", fmt.Errorf("no free port for the web interface: %w", err)
}
