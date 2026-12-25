package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"buketmatik/internal/box"
)

// feed stands for opkg or apt-get and the image's feed: packages it has
// install a plugin folder.
type feed struct {
	mu    sync.Mutex
	dir   string // …/Plugins
	has   map[string]string
	calls []string
	busy  int // so many commands meet a lock first
}

func useFeed(t *testing.T, b *box1, manager string, has map[string]string) *feed {
	t.Helper()
	f := &feed{dir: filepath.Join(b.dir, "Plugins"), has: has}
	oldRun, oldPause := runCommand, lockPause
	lockPause = time.Millisecond
	runCommand = func(out *os.File, args ...string) (string, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.calls = append(f.calls, strings.Join(args, " "))
		answer := func(text string, err error) (string, error) {
			out.WriteString(text + "\n")
			return text, err
		}
		if f.busy > 0 {
			f.busy--
			return answer("E: Could not get lock /var/lib/dpkg/lock-frontend - open (11: Resource temporarily unavailable)", errors.New("exit status 100"))
		}
		if len(args) < 3 {
			return answer("Updated source", nil)
		}
		folder, ok := f.has[args[len(args)-1]]
		if !ok {
			return answer(" * Unknown package '"+args[len(args)-1]+"'.", errors.New("exit status 255"))
		}
		os.MkdirAll(filepath.Join(f.dir, filepath.FromSlash(folder)), 0o755)
		return answer("Configuring "+args[len(args)-1], nil)
	}
	b.packageManager = func() string { return manager }
	t.Cleanup(func() { runCommand, lockPause = oldRun, oldPause })
	return f
}

func (b *box1) jobDone(t *testing.T) *Job {
	t.Helper()
	for range 500 {
		if j := b.jobs.view(); j != nil && j.State != "running" {
			return j
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("job = %+v", b.jobs.view())
	return nil
}

const serviceAppPackage = "enigma2-plugin-systemplugins-serviceapp"

func TestHelperFromTheFeed(t *testing.T) {
	b := newBox(t, nil)
	f := useFeed(t, b, "opkg", map[string]string{serviceAppPackage: "SystemPlugins/ServiceApp"})
	f.busy = 2 // the image installs something itself right now
	if err := b.InstallHelper("rm -rf /"); err != ErrNotFound {
		t.Fatalf("anything can be installed: %v", err)
	}
	if err := b.InstallHelper("serviceapp"); err != nil {
		t.Fatal(err)
	}
	if j := b.jobDone(t); j.State != "done" || !strings.Contains(strings.Join(j.Output, "\n"), "Configuring") {
		t.Fatalf("job = %+v", j)
	}
	if v := b.Helpers(); !v.Items[1].Installed || !v.Items[1].Restart {
		t.Fatalf("helpers = %+v", v.Items)
	}
	if last := f.calls[len(f.calls)-1]; last != "opkg install "+serviceAppPackage {
		t.Fatalf("calls = %q", f.calls)
	}
}

func TestHelperTheFeedDoesNotHave(t *testing.T) {
	b := newBox(t, nil)
	f := useFeed(t, b, "dpkg", nil)
	if err := b.InstallHelper("serviceapp"); err != nil {
		t.Fatal(err)
	}
	if j := b.jobDone(t); j.State != "failed" || !strings.Contains(j.Error, "does not have "+serviceAppPackage) {
		t.Fatalf("job = %+v", j)
	}
	if !strings.Contains(strings.Join(f.calls, "\n"), "--no-remove") {
		t.Fatalf("apt may remove other packages: %q", f.calls)
	}
	useDisk(t, func(string) (box.Space, error) { return box.Space{Total: 64 << 20, Free: 20 << 20}, nil })
	var full ErrNoSpace
	if err := b.InstallHelper("serviceapp"); !errors.As(err, &full) {
		t.Fatalf("25 MB onto a flash with 20: %v", err)
	}
	b.packageManager = func() string { return "" }
	if err := b.InstallHelper("serviceapp"); err == nil || errors.As(err, &full) {
		t.Fatalf("without a package manager: %v", err)
	}
}

func quickHelpers(t *testing.T) {
	t.Helper()
	oldAfter, oldPause := helpersAfter, helperPause
	helpersAfter, helperPause = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}, time.Millisecond
	t.Cleanup(func() { helpersAfter, helperPause = oldAfter, oldPause })
}

// Switched off or without a network right after the installation: the
// helpers come later, also after another start, but not for ever.
func TestHelpersAreTriedAgain(t *testing.T) {
	quickHelpers(t)
	b := newBox(t, nil)
	os.RemoveAll(filepath.Join(b.dir, "Plugins", "Extensions", "EPGImport"))
	f := useFeed(t, b, "opkg", nil)
	mark := filepath.Join(b.conf.DataDir, freshMark)
	tries := func() int {
		f.mu.Lock()
		defer f.mu.Unlock()
		return strings.Count(strings.Join(f.calls, "\n"), "install enigma2-plugin-extensions-epgimport")
	}

	os.WriteFile(mark, []byte("new\n"), 0o644)
	helpersAfter[0] = time.Hour
	ctx, off := context.WithCancel(context.Background())
	b.freshInstall(ctx)
	off()
	b.Wait()
	if data, _ := os.ReadFile(mark); string(data) != "new\n" || tries() != 0 {
		t.Fatalf("switched off in the first minute: mark %q, %d tries", data, tries())
	}

	helpersAfter[0], helpersAfter[1] = time.Millisecond, time.Hour
	ctx, off = context.WithCancel(context.Background())
	b.freshInstall(ctx)
	for i := 0; i < 1000; i++ {
		if data, _ := os.ReadFile(mark); string(data) == "new 1\n" && tries() == 1 && !b.jobs.running() {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	off()
	b.Wait()
	if data, _ := os.ReadFile(mark); string(data) != "new 1\n" || tries() != 1 {
		t.Fatalf("after the first try: mark %q, %d tries", data, tries())
	}

	helpersAfter[1] = time.Millisecond
	b.freshInstall(context.Background())
	b.Wait()
	if _, err := os.Stat(mark); err == nil || tries() != 3 {
		t.Fatalf("not given up after three tries: %d", tries())
	}
}

// A new installation completes itself; an update leaves the owner's choice.
func TestFreshInstallBringsItsHelpers(t *testing.T) {
	quickHelpers(t)
	for mark, want := range map[string]bool{"new\n": true, "update\n": false} {
		b := newBox(t, nil)
		os.RemoveAll(filepath.Join(b.dir, "Plugins", "Extensions", "EPGImport"))
		f := useFeed(t, b, "opkg", map[string]string{"enigma2-plugin-extensions-epgimport": "Extensions/EPGImport"})
		os.WriteFile(filepath.Join(b.conf.DataDir, freshMark), []byte(mark), 0o644)
		b.freshInstall(context.Background())
		b.Wait()
		f.mu.Lock()
		calls := strings.Join(f.calls, "\n")
		f.mu.Unlock()
		if got := strings.Contains(calls, "install enigma2-plugin-extensions-epgimport"); got != want {
			t.Errorf("%q: calls = %q", mark, calls)
		}
		if _, err := os.Stat(filepath.Join(b.conf.DataDir, freshMark)); err == nil {
			t.Errorf("%q: would run again at the next start", mark)
		}
	}
}

func TestChosenPlayerBringsServiceApp(t *testing.T) {
	b := newBox(t, nil)
	f := useFeed(t, b, "opkg", nil)
	b.playerWanted()
	if len(f.calls) != 0 {
		t.Fatalf("installed for the standard player: %q", f.calls)
	}
	s := b.settings()
	s.ServiceType = 5002
	b.UpdateSettings(s)
	b.playerWanted()
	if j := b.jobDone(t); j.Item != "serviceapp" {
		t.Fatalf("job = %+v", j)
	}
	n := len(f.calls)
	b.playerWanted()
	time.Sleep(20 * time.Millisecond)
	if len(f.calls) != n {
		t.Fatalf("tried again every minute: %q", f.calls)
	}
}
