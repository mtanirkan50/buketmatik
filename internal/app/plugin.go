package app

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"buketmatik/internal/i18n"
)

// Some things can only be done inside Enigma2: restarting it without losing
// a recording, starting an EPGImport run, changing one of its settings (it
// rewrites /etc/enigma2/settings from memory, so a file edited from outside
// is lost). The BuketMatik plugin runs there and asks the service every few
// seconds what to do (POST /api/plugin/poll); its next question carries the
// results. That also makes "Play on TV" and the receiver's status work on
// images without any web interface.
//
// The older question, GET /api/reload-request, stays (reload.go): after an
// update the old plugin keeps running until Enigma2 restarts.

// What a plugin can be asked to do. It lists the ones it knows, so a service
// never waits for something an older plugin or an image cannot do.
const (
	cmdZap          = "zap"
	cmdRestartGUI   = "restart-gui"
	cmdGuideImport  = "epg-import"
	cmdMultiBouquet = "multibouquet"
	cmdMessage      = "message"
	cmdPiconFolders = "picon-folders"
	cmdPlay         = "play"
)

const (
	pluginEvery     = 4000 // ms between questions
	pluginEveryBusy = 1500 // … while someone uses the web interface
	consoleInUse    = time.Minute
	pluginInfoAge   = 5 * time.Minute // how often the plugin repeats its details
	commandWait     = 20 * time.Second
	// resultWait: a command handed out and never answered counts as failed.
	// It is not repeated: Enigma2 may have crashed over it.
	resultWait = 5 * time.Minute
)

// PluginInfo is what the plugin knows and the service cannot see from
// outside. Every field may be missing: images differ.
type PluginInfo struct {
	Version      string   `json:"version"` // of the code Enigma2 has loaded
	Python       string   `json:"python,omitempty"`
	Enigma       string   `json:"enigma,omitempty"`
	Image        string   `json:"image,omitempty"`
	ImageVersion string   `json:"imageVersion,omitempty"`
	Model        string   `json:"model,omitempty"`
	Screen       string   `json:"screen,omitempty"` // 1920x1080
	Language     string   `json:"language,omitempty"`
	MultiBouquet *bool    `json:"multiBouquet,omitempty"`
	PiconDirs    []string `json:"piconDirs,omitempty"` // where the skins look, best first
	// ServiceApp: this Enigma2 process has it loaded, so 5001 and 5002 play.
	ServiceApp *bool `json:"serviceApp,omitempty"`
	// EPGImport: nil when it is not installed.
	EPGImport *EPGImportInfo `json:"epgImport,omitempty"`
	Commands  []string       `json:"commands,omitempty"`
}

// EPGImportInfo is the state of the EPGImport plugin.
type EPGImportInfo struct {
	Enabled bool   `json:"enabled"` // its own daily import
	Time    string `json:"time,omitempty"`
	Source  bool   `json:"source"` // ours is ticked
	Running bool   `json:"running"`
	Last    string `json:"last,omitempty"` // events of the last import, as it says
}

// PluginStatus changes all the time and comes with every question.
type PluginStatus struct {
	Standby   bool   `json:"standby"`
	Recording bool   `json:"recording"`
	Current   string `json:"current"`
}

type PluginCommand struct {
	ID   uint64         `json:"id"`
	Name string         `json:"name"`
	Args map[string]any `json:"args,omitempty"`
}

type PluginResult struct {
	ID    uint64 `json:"id"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

type PluginPoll struct {
	Done    uint64         `json:"done"` // the reload request carried out
	Results []PluginResult `json:"results"`
	Status  PluginStatus   `json:"status"`
	Info    *PluginInfo    `json:"info"`
}

type PluginAnswer struct {
	Version  string          `json:"version"` // of the service
	Pending  uint64          `json:"pending"` // reload the lists: number of the request
	Commands []PluginCommand `json:"commands"`
	Interval int             `json:"interval"`
	NeedInfo bool            `json:"needInfo"`
}

type pluginLink struct {
	mu      sync.Mutex
	asked   time.Time
	info    PluginInfo
	infoAt  time.Time
	status  PluginStatus
	last    uint64
	queue   []PluginCommand
	waiting map[uint64]pluginWait
	console time.Time // the web interface's last request
}

// pluginWait is a command whose result is still to come.
type pluginWait struct {
	done  func(PluginResult)
	until time.Time
}

// ConsoleUsed is called for requests from the web interface: the plugin then
// asks more often, so buttons work without a noticeable delay.
func (a *App) ConsoleUsed() {
	a.plugin.mu.Lock()
	a.plugin.console = a.now()
	a.plugin.mu.Unlock()
}

// PluginPoll takes the plugin's report and answers with what there is to do.
func (a *App) PluginPoll(p PluginPoll) PluginAnswer {
	if p.Done != 0 {
		a.ReloadDone(p.Done)
	}
	l := &a.plugin
	now := a.now()
	l.mu.Lock()
	l.asked, l.status = now, p.Status
	if p.Info != nil {
		l.info, l.infoAt = *p.Info, now
	}
	var done []func()
	for _, r := range p.Results {
		if w, ok := l.waiting[r.ID]; ok {
			delete(l.waiting, r.ID)
			done = append(done, func() { w.done(r) })
		}
	}
	for id, w := range l.waiting {
		if now.After(w.until) {
			delete(l.waiting, id)
			done = append(done, func() { w.done(PluginResult{ID: id, Error: "timeout"}) })
		}
	}
	l.mu.Unlock()
	for _, fn := range done {
		fn()
	}
	if p.Info != nil {
		a.pluginTold(*p.Info)
	}

	a.pluginNeeds()

	answer := PluginAnswer{Version: a.cfg.Version, Pending: a.ReloadRequest().Pending, Commands: []PluginCommand{}, Interval: pluginEvery}
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, c := range l.queue {
		if w, ok := l.waiting[c.ID]; ok {
			w.until = now.Add(resultWait)
			l.waiting[c.ID] = w
			answer.Commands = append(answer.Commands, c)
		}
	}
	l.queue = nil
	if now.Sub(l.console) < consoleInUse {
		answer.Interval = pluginEveryBusy
	}
	answer.NeedInfo = l.infoAt.IsZero() || now.Sub(l.infoAt) > pluginInfoAge
	return answer
}

// pluginTold keeps what the service also needs while Enigma2 is off.
func (a *App) pluginTold(info PluginInfo) {
	i18n.SetMenuLanguage(info.Language)
	if info.ServiceApp != nil && *info.ServiceApp {
		// Loaded since the last restart: the lists may use its players now.
		a.bgWork.Add(1)
		go func() {
			defer a.bgWork.Done()
			a.checkPlayer(a.bg)
		}()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(info.PiconDirs) > 0 && !slices.Equal(info.PiconDirs, a.st.PiconDirs) {
		a.st.PiconDirs = info.PiconDirs
		a.save()
	}
}

// alive: a plugin that takes commands asked a moment ago; callers hold l.mu.
func (l *pluginLink) alive(now time.Time) bool {
	return !l.asked.IsZero() && now.Sub(l.asked) <= reloadWatcherAlive
}

func (l *pluginLink) can(name string, now time.Time) bool {
	return l.alive(now) && slices.Contains(l.info.Commands, name)
}

// add queues a command; done is called with the result, never under l.mu.
func (l *pluginLink) add(name string, args map[string]any, until time.Time, done func(PluginResult)) uint64 {
	l.last++
	l.queue = append(l.queue, PluginCommand{ID: l.last, Name: name, Args: args})
	if l.waiting == nil {
		l.waiting = map[uint64]pluginWait{}
	}
	l.waiting[l.last] = pluginWait{done, until}
	return l.last
}

// PluginSeen returns the plugin's last report and whether it still runs.
func (a *App) PluginSeen() (info PluginInfo, status PluginStatus, asked time.Time, alive bool) {
	l := &a.plugin
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.info, l.status, l.asked, l.alive(a.now())
}

func (a *App) pluginCan(name string) bool {
	a.plugin.mu.Lock()
	defer a.plugin.mu.Unlock()
	return a.plugin.can(name, a.now())
}

// ErrNoPlugin: nobody inside Enigma2 can carry out the request.
var ErrNoPlugin = i18n.Error("The BuketMatik plugin is not running on the TV yet: restart the receiver's interface once")

// ErrRecording keeps a restart from cutting a recording.
var ErrRecording = i18n.Error("A recording is running on the receiver")

// ErrNoAnswer: the plugin took the command and did not report back.
var ErrNoAnswer = i18n.Error("The TV did not answer in time")

// pluginProblem words the plugin's short error codes.
func pluginProblem(code string) error {
	switch code {
	case "recording":
		return ErrRecording
	case "epgimport-missing":
		return i18n.Error("EPGImport is not installed on the receiver")
	case "epgimport-running":
		return i18n.Error("EPGImport is importing already")
	case "standby":
		return i18n.Error("The receiver is in standby")
	case "busy":
		return i18n.Error("Something else is open on the TV right now: close it and try again")
	case "timeout":
		return ErrNoAnswer
	case "":
		code = i18n.T("unknown error")
	}
	return errors.New(i18n.T("The TV plugin reports: %s", code))
}

// pluginDo has the plugin carry out a command and waits for the result.
func (a *App) pluginDo(ctx context.Context, name string, args map[string]any) error {
	l := &a.plugin
	result := make(chan PluginResult, 1)
	l.mu.Lock()
	if !l.can(name, a.now()) {
		l.mu.Unlock()
		return ErrNoPlugin
	}
	id := l.add(name, args, a.now().Add(commandWait), func(r PluginResult) { result <- r })
	l.mu.Unlock()

	t := time.NewTimer(commandWait)
	defer t.Stop()
	select {
	case r := <-result:
		if r.OK {
			return nil
		}
		return pluginProblem(r.Error)
	case <-t.C:
	case <-ctx.Done():
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.waiting, id)
	l.queue = slices.DeleteFunc(l.queue, func(c PluginCommand) bool { return c.ID == id })
	return ErrNoAnswer
}

// pluginNeeds queues what should happen by itself: the finished guide goes
// into Enigma2, and the lists become visible where the image shows only one.
func (a *App) pluginNeeds() {
	l := &a.plugin
	l.mu.Lock()
	info := l.info
	canImport := l.can(cmdGuideImport, a.now()) && info.EPGImport != nil && !info.EPGImport.Running
	canShow := l.can(cmdMultiBouquet, a.now()) && info.MultiBouquet != nil && !*info.MultiBouquet
	canPicons := l.can(cmdPiconFolders, a.now())
	l.mu.Unlock()

	a.mu.Lock()
	importGuide := canImport && a.st.GuideImport && !a.guideImporting
	showLists := canShow && a.st.LastApply != nil && !a.st.MultiBouquetSet && !a.showingLists
	piconFolders := canPicons && a.newPiconDir
	a.guideImporting = a.guideImporting || importGuide
	a.showingLists = a.showingLists || showLists
	if piconFolders {
		a.newPiconDir = false
	}
	a.mu.Unlock()

	if importGuide {
		a.queue(cmdGuideImport, nil, a.guideImported)
	}
	if showLists {
		a.queue(cmdMultiBouquet, nil, a.listsShown)
	}
	if piconFolders {
		a.queue(cmdPiconFolders, nil, func(PluginResult) {})
	}
}

func (a *App) queue(name string, args map[string]any, done func(PluginResult)) {
	l := &a.plugin
	l.mu.Lock()
	defer l.mu.Unlock()
	l.add(name, args, a.now().Add(time.Hour), done)
}

// guideImported notes that Enigma2 took the new guide. While EPGImport is
// busy with another import the next question tries again.
func (a *App) guideImported(r PluginResult) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.guideImporting = false
	switch {
	case r.OK:
		now := a.now()
		a.st.GuideImport, a.st.GuideImported = false, &now
		a.log.Print("guide: the TV imports it now")
	case r.Error == "epgimport-running":
		return
	default:
		a.st.GuideImport = false // not again until the next build
		a.log.Printf("guide: the TV did not import it: %v", pluginProblem(r.Error))
	}
	a.save()
}

// listsShown: Enigma2 shows all bouquets now. Done once: an owner who
// switches it off again wants it that way (the console then only warns).
func (a *App) listsShown(r PluginResult) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.showingLists = false
	a.st.MultiBouquetSet = true
	if r.OK {
		a.log.Print("lists: switched on 'multiple bouquets' on the TV; without it only one list is shown")
	} else {
		a.log.Printf("lists: could not switch on 'multiple bouquets': %v", pluginProblem(r.Error))
	}
	a.save()
	a.plugin.mu.Lock()
	a.plugin.infoAt = time.Time{} // ask for the new value
	a.plugin.mu.Unlock()
}

// ShowAllLists switches "multiple bouquets" on from the web interface.
func (a *App) ShowAllLists(ctx context.Context) error {
	err := a.pluginDo(ctx, cmdMultiBouquet, nil)
	a.plugin.mu.Lock()
	a.plugin.infoAt = time.Time{}
	if err == nil {
		on := true
		a.plugin.info.MultiBouquet = &on
	}
	a.plugin.mu.Unlock()
	return err
}

// ImportGuide starts the import on the TV from the web interface.
func (a *App) ImportGuide(ctx context.Context) error {
	err := a.pluginDo(ctx, cmdGuideImport, nil)
	if err == nil {
		a.mu.Lock()
		now := a.now()
		a.st.GuideImport, a.st.GuideImported = false, &now
		a.save()
		a.mu.Unlock()
	}
	return err
}
