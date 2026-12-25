package app

import (
	"context"
	"io"
	"log"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"buketmatik/internal/box"
	"buketmatik/internal/stalker/stalkertest"
)

// box1 is a service on a made-up receiver: no web interface, one playlist
// with the given channels in its first list.
type box1 struct {
	*App
	t    *testing.T
	dir  string
	now  time.Time
	out  *syncBuffer
	conf Config
}

func newBox(t *testing.T, change func(*Config, *Settings)) *box1 {
	t.Helper()
	b := &box1{t: t, dir: t.TempDir(), now: time.Now(), out: &syncBuffer{}}
	for _, d := range []string{"e2", "epgimport", "Plugins/Extensions/EPGImport", "Plugins/SystemPlugins"} {
		os.MkdirAll(filepath.Join(b.dir, filepath.FromSlash(d)), 0o755)
	}
	s := DefaultSettings()
	s.WebifURL, s.Picons = "", false
	b.conf = Config{DataDir: filepath.Join(b.dir, "data"), E2Dir: filepath.Join(b.dir, "e2"), EPGImportDir: filepath.Join(b.dir, "epgimport"),
		PluginDir: filepath.Join(b.dir, "Plugins", "Extensions"), Port: "8088", Version: "1.1.0", Root: b.dir}
	if change != nil {
		change(&b.conf, &s)
	}
	b.App = b.start(s)
	return b
}

func (b *box1) start(s Settings) *App {
	b.t.Helper()
	a, err := New(b.conf, s, log.New(b.out, "", 0))
	if err != nil {
		b.t.Fatal(err)
	}
	a.clock = func() time.Time { return b.now }
	a.packageManager = func() string { return "" }
	b.t.Cleanup(a.Wait)
	return a
}

// troubles are the summary's lines about the receiver itself.
func troubles(b *box1) string {
	var lines []string
	for _, t := range b.systemProblems() {
		lines = append(lines, t.text)
	}
	return strings.Join(lines, "\n")
}

// playlist adds an M3U playlist whose channels fill the first list.
func (b *box1) playlist(names ...string) *Source {
	b.t.Helper()
	guide := filepath.Join(b.dir, "guide.xml")
	var sb, xml strings.Builder
	sb.WriteString("#EXTM3U url-tvg=\"file://" + filepath.ToSlash(guide) + "\"\n")
	xml.WriteString("<tv>")
	for i, n := range names {
		sb.WriteString("#EXTINF:-1 tvg-id=\"" + n + "\"," + n + "\nhttp://h/" + n + ".ts\n")
		xml.WriteString(`<channel id="` + n + `"><display-name>` + n + `</display-name></channel>`)
		xml.WriteString(`<programme start="` + at(i) + `" stop="` + at(i+1) + `" channel="` + n + `"><title>News</title></programme>`)
	}
	os.WriteFile(guide, []byte(xml.String()+"</tv>"), 0o644)
	src, err := b.AddUploadedSource("P", "", "p.m3u", strings.NewReader(sb.String()))
	if err != nil {
		b.t.Fatal(err)
	}
	var refs []ChannelRef
	for _, c := range b.Channels(src.ID, "", "", 0, 0).Items {
		refs = append(refs, ChannelRef{Source: c.Source, ID: c.ID})
	}
	if err := b.ModifyBouquet(b.st.Bouquets[0].ID, refs, nil); err != nil {
		b.t.Fatal(err)
	}
	return src
}

var allCommands = []string{cmdZap, cmdRestartGUI, cmdGuideImport, cmdMultiBouquet, cmdMessage, cmdPiconFolders, cmdPlay}

func yes() *bool { v := true; return &v }
func no() *bool  { v := false; return &v }

func pluginReport() *PluginInfo {
	return &PluginInfo{Version: "1.1.0", Commands: allCommands, MultiBouquet: yes(), EPGImport: &EPGImportInfo{Source: true}}
}

func commandNames(a PluginAnswer) string {
	var out []string
	for _, c := range a.Commands {
		out = append(out, c.Name)
	}
	return strings.Join(out, " ")
}

func TestPluginAskedForItsDetails(t *testing.T) {
	b := newBox(t, nil)
	if got := b.PluginPoll(PluginPoll{}); !got.NeedInfo || got.Interval != pluginEvery || got.Version != "1.1.0" || got.Commands == nil {
		t.Fatalf("first answer = %+v", got)
	}
	if got := b.PluginPoll(PluginPoll{Info: pluginReport(), Status: PluginStatus{Current: "TRT 1"}}); got.NeedInfo {
		t.Fatal("details asked for although they just came")
	}
	if v := b.Box(context.Background()); !v.OK || v.Control != "plugin" || v.Current != "TRT 1" {
		t.Fatalf("box by the plugin = %+v", v)
	}
	b.ConsoleUsed()
	if got := b.PluginPoll(PluginPoll{}); got.Interval != pluginEveryBusy {
		t.Errorf("interval while somebody uses the web interface = %d", got.Interval)
	}
	b.now = b.now.Add(pluginInfoAge + time.Second)
	if got := b.PluginPoll(PluginPoll{}); !got.NeedInfo || got.Interval != pluginEvery {
		t.Errorf("later answer = %+v", got)
	}
	b.now = b.now.Add(reloadWatcherAlive + time.Second)
	if v := b.Box(context.Background()); v.OK || v.Control != "none" {
		t.Errorf("a plugin that stopped asking still counts: %+v", v)
	}
}

// answerNext lets the plugin carry out the next command with this result.
func (b *box1) answerNext(result string) (got chan PluginCommand) {
	got = make(chan PluginCommand, 1)
	go func() {
		for range 200 {
			if a := b.PluginPoll(PluginPoll{}); len(a.Commands) > 0 {
				c := a.Commands[0]
				b.PluginPoll(PluginPoll{Results: []PluginResult{{ID: c.ID, OK: result == "", Error: result}}})
				got <- c
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		close(got)
	}()
	return got
}

func TestPlayAndRestartThroughThePlugin(t *testing.T) {
	b := newBox(t, nil)
	src := b.playlist("One")
	id := b.Channels(src.ID, "", "", 0, 0).Items[0].ID
	ctx := context.Background()

	if _, err := b.RestartGUI(ctx, false); err != ErrRestartByHand {
		t.Fatalf("restart without any way = %v", err)
	}
	b.PluginPoll(PluginPoll{Info: pluginReport()})

	got := b.answerNext("")
	if err := b.Zap(ctx, src.ID, id); err != nil {
		t.Fatal(err)
	}
	if c := <-got; c.Name != cmdZap || !strings.HasPrefix(c.Args["ref"].(string), "4097:0:") {
		t.Fatalf("zap command = %+v", c)
	}

	got = b.answerNext("recording")
	if _, err := b.RestartGUI(ctx, false); err != ErrRecording {
		t.Fatalf("restart during a recording = %v", err)
	}
	if c := <-got; c.Name != cmdRestartGUI || c.Args["force"] != false {
		t.Fatalf("restart command = %+v", c)
	}
	got = b.answerNext("")
	if via, err := b.RestartGUI(ctx, true); err != nil || via != "plugin" {
		t.Fatalf("restart = %q, %v", via, err)
	}
	<-got
	if v := b.Box(ctx); v.OK {
		t.Fatalf("the plugin counts as running right after the restart: %+v", v)
	}
}

// What is chosen in the web interface plays in the catalog's player on the
// TV; its address reaches the plugin only.
func TestPlayOnTheTVFromTheWebInterface(t *testing.T) {
	portal := httptest.NewServer(&stalkertest.Portal{Path: "/server/load.php", Catalog: true, PageSize: 2, TokenUses: 3})
	defer portal.Close()
	b := newBox(t, nil)
	b.st.Sources = append(b.st.Sources, &Source{ID: "portal", Name: "Portal", Type: "stalker", Server: portal.URL + "/c/", MAC: "00:1A:79:AA:BB:CC"})
	ctx := context.Background()
	films, err := b.CatalogItems(ctx, "portal", "vod", "1", "", 1, false)
	if err != nil || len(films.Items) == 0 {
		t.Fatalf("films = %+v, %v", films, err)
	}
	film := films.Items[0]
	if err := b.PlayOnTV(ctx, "portal", film.Key, "", 0); err != ErrNoPlugin {
		t.Fatalf("without the plugin: %v", err)
	}
	b.PluginPoll(PluginPoll{Info: pluginReport()})

	got := b.answerNext("")
	if err := b.PlayOnTV(ctx, "portal", film.Key, "", 0); err != nil {
		t.Fatal(err)
	}
	c := <-got
	play, _ := c.Args["playback"].(CatalogPlayback)
	if c.Name != cmdPlay || !strings.Contains(play.URL, "film.mp4") || play.Name != film.Name || play.ServiceType != 4097 || play.Headers["User-Agent"] == "" {
		t.Fatalf("command = %+v", c)
	}

	// A channel is switched to, not opened in the player.
	src := b.playlist("One")
	got = b.answerNext("")
	if err := b.PlayOnTV(ctx, src.ID, "", ChannelCatalogID(src.ID, b.Channels(src.ID, "", "", 0, 0).Items[0].ID), 0); err != nil {
		t.Fatal(err)
	}
	if c := <-got; c.Name != cmdZap {
		t.Fatalf("channel: %+v", c)
	}

	got = b.answerNext("busy")
	if err := b.PlayOnTV(ctx, "portal", film.Key, "", 0); err == nil || !strings.Contains(err.Error(), "close it") {
		t.Fatalf("busy TV: %v", err)
	}
	<-got
}

func TestCommandWithoutAnAnswer(t *testing.T) {
	b := newBox(t, nil)
	b.PluginPoll(PluginPoll{Info: pluginReport()})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if err := b.Message(ctx, "hello", 5); err != ErrNoAnswer {
		t.Fatalf("err = %v", err)
	}
	// Nobody waits any more: the message must not appear later.
	if got := b.PluginPoll(PluginPoll{}); len(got.Commands) != 0 {
		t.Fatalf("given up, but handed out: %+v", got.Commands)
	}
	// An older plugin does not know the command.
	b.PluginPoll(PluginPoll{Info: &PluginInfo{Version: "1.0.9", Commands: []string{cmdZap}}})
	if err := b.Message(context.Background(), "hello", 5); err == nil || err == ErrNoAnswer {
		t.Fatalf("err = %v", err)
	}
}

func TestGuideGoesIntoTheTVByItself(t *testing.T) {
	b := newBox(t, nil)
	b.playlist("One", "Two")
	ctx := context.Background()
	if err := b.RebuildEPG(ctx, true); err != nil {
		t.Fatal(err)
	}
	if !b.System(ctx).Guide.Waiting {
		t.Fatal("a new guide does not wait for the TV")
	}
	if v := b.View().Guide; !v.Waiting || !v.Installed || v.Automatic || v.Importer != nil {
		t.Fatalf("what every page knows of it: %+v", v)
	}

	// EPGImport is busy: again with the next question.
	info := pluginReport()
	a := b.PluginPoll(PluginPoll{Info: info})
	if commandNames(a) != cmdGuideImport {
		t.Fatalf("commands = %q", commandNames(a))
	}
	if again := b.PluginPoll(PluginPoll{}); len(again.Commands) != 0 {
		t.Fatalf("asked twice: %+v", again.Commands)
	}
	a = b.PluginPoll(PluginPoll{Results: []PluginResult{{ID: a.Commands[0].ID, Error: "epgimport-running"}}})
	if commandNames(a) != cmdGuideImport {
		t.Fatalf("after a busy EPGImport: %q", commandNames(a))
	}
	b.PluginPoll(PluginPoll{Results: []PluginResult{{ID: a.Commands[0].ID, OK: true}}})
	if v := b.System(ctx).Guide; v.Waiting || v.Imported == nil || !v.Automatic {
		t.Fatalf("after the import: %+v", v)
	}

	// The same guide again is no reason to import it again.
	if err := b.RebuildEPG(ctx, true); err != nil {
		t.Fatal(err)
	}
	if a := b.PluginPoll(PluginPoll{}); len(a.Commands) != 0 {
		t.Fatalf("unchanged guide imported again: %+v", a.Commands)
	}

	// A command that is never answered may have crashed Enigma2: one try
	// per guide, not one after every restart.
	b.mu.Lock()
	b.st.GuideImport = true
	b.mu.Unlock()
	if a := b.PluginPoll(PluginPoll{}); commandNames(a) != cmdGuideImport {
		t.Fatalf("commands = %q", commandNames(a))
	}
	b.now = b.now.Add(resultWait + time.Second)
	if a := b.PluginPoll(PluginPoll{Info: info}); len(a.Commands) != 0 {
		t.Fatalf("tried again after a crash: %+v", a.Commands)
	}
	if b.System(ctx).Guide.Waiting {
		t.Fatal("still waiting")
	}

	// Without EPGImport there is nobody to import it.
	b.mu.Lock()
	b.st.GuideImport = true
	b.mu.Unlock()
	info = pluginReport()
	info.EPGImport = nil
	if a := b.PluginPoll(PluginPoll{Info: info}); len(a.Commands) != 0 {
		t.Fatalf("no EPGImport, but asked: %+v", a.Commands)
	}
}

// DreamOS and Vu+ images show a single list unless "multiple bouquets" is
// on. It is switched on once; an owner who switches it off again is only told.
func TestAllListsBecomeVisibleOnce(t *testing.T) {
	b := newBox(t, nil)
	b.playlist("One")
	one := pluginReport()
	one.MultiBouquet = no()
	if a := b.PluginPoll(PluginPoll{Info: one}); len(a.Commands) != 0 {
		t.Fatalf("before any list was sent: %+v", a.Commands)
	}
	if err := b.Apply(context.Background()); err != nil {
		t.Fatal(err)
	}
	b.Wait()
	a := b.PluginPoll(PluginPoll{})
	if !strings.Contains(commandNames(a), cmdMultiBouquet) {
		t.Fatalf("commands = %q", commandNames(a))
	}
	var results []PluginResult
	for _, c := range a.Commands {
		results = append(results, PluginResult{ID: c.ID, OK: true})
	}
	if a = b.PluginPoll(PluginPoll{Results: results}); !a.NeedInfo {
		t.Error("the new value is not asked for")
	}
	b.PluginPoll(PluginPoll{Info: pluginReport()})
	if len(b.systemProblems()) != 0 {
		t.Fatalf("problems = %v", b.systemProblems())
	}

	b.PluginPoll(PluginPoll{Info: one}) // switched off by the owner
	if a = b.PluginPoll(PluginPoll{}); strings.Contains(commandNames(a), cmdMultiBouquet) {
		t.Fatal("the owner's choice was overruled")
	}
	if p := troubles(b); !strings.Contains(p, "one list") {
		t.Fatalf("problems = %q", p)
	}
	if s := b.Summary(); len(s.Problems) != 1 || s.Fixes[s.Problems[0]] != fixAllLists {
		t.Fatalf("problems %q, fixes %q", s.Problems, s.Fixes)
	}
	got := b.answerNext("")
	if err := b.ShowAllLists(context.Background()); err != nil {
		t.Fatal(err)
	}
	<-got
	if len(b.systemProblems()) != 0 {
		t.Fatalf("problems after the button = %v", b.systemProblems())
	}
}

// ServiceApp was installed while Enigma2 runs: 5002 works only after the
// next restart of the interface, so the lists wait for it.
func TestPlayerWaitsUntilEnigma2LoadedServiceApp(t *testing.T) {
	b := newBox(t, func(c *Config, s *Settings) { s.ServiceType = 5002 })
	b.playlist("One")
	ctx := context.Background()
	if err := b.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	b.Wait()
	list := func() string {
		data, _ := os.ReadFile(filepath.Join(b.dir, "e2", "userbouquet.buketmatik_"+b.st.Bouquets[0].ID+".tv"))
		return string(data)
	}
	info := pluginReport()
	info.ServiceApp = no()
	b.PluginPoll(PluginPoll{Info: info})
	os.MkdirAll(filepath.Join(b.dir, "Plugins", "SystemPlugins", "ServiceApp"), 0o755)
	b.checkPlayer(ctx)
	if !strings.Contains(list(), "#SERVICE 4097:") {
		t.Fatalf("5002 before Enigma2 knows it:\n%s", list())
	}
	if w := b.playerWarning(b.settings()); !strings.Contains(w, "restart") || b.Summary().Fixes[w] != fixRestartGUI {
		t.Fatalf("warning = %q, fixes %q", w, b.Summary().Fixes)
	}
	info = pluginReport()
	info.ServiceApp = yes()
	b.PluginPoll(PluginPoll{Info: info})
	b.Wait()
	if !strings.Contains(list(), "#SERVICE 5002:") {
		t.Fatalf("after the restart:\n%s", list())
	}
}

func TestPiconFolderComesFromThePlugin(t *testing.T) {
	b := newBox(t, nil)
	have, missing := filepath.Join(b.dir, "stick", "picon"), filepath.Join(b.dir, "nowhere", "picon")
	os.MkdirAll(have, 0o755)
	os.WriteFile(filepath.Join(have, "1_0_1_1_1_1_1_0_0_0.png"), []byte("x"), 0o644)
	info := pluginReport()
	info.PiconDirs = []string{missing, have}
	b.PluginPoll(PluginPoll{Info: info})
	if got := b.piconDir(b.settings()); got != have {
		t.Fatalf("folder = %s", got)
	}
	// Known without the plugin after the next start.
	if again := b.start(b.settings()); again.piconDir(again.settings()) != have {
		t.Fatal("forgotten after a restart")
	}
}

func useDisk(t *testing.T, fn func(dir string) (box.Space, error)) {
	t.Helper()
	old := diskSpace
	diskSpace = fn
	t.Cleanup(func() { diskSpace = old })
}

var _ io.Writer = (*syncBuffer)(nil)
