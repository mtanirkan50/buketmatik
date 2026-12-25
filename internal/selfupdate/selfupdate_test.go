package selfupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const pkg = "!<arch>\nthe package"

func page(t *testing.T, files map[string]string) Source {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/latest" {
			http.Redirect(w, r, "/tag/v1.10.0", http.StatusFound)
			return
		}
		name, ok := strings.CutPrefix(r.URL.Path, "/download/v1.10.0/")
		if text, found := files[name]; ok && found {
			io.WriteString(w, text)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	return Source{Base: srv.URL + "/", Client: srv.Client()}
}

func sums(files map[string]string) string {
	var sb strings.Builder
	for name, text := range files {
		h := sha256.Sum256([]byte(text))
		fmt.Fprintf(&sb, "%s  %s\n", hex.EncodeToString(h[:]), name)
	}
	return sb.String()
}

func TestLatest(t *testing.T) {
	if v, err := page(t, nil).Latest(context.Background()); err != nil || v != "1.10.0" {
		t.Fatalf("latest = %q, %v", v, err)
	}
	// A project without a release leads to the list instead.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/releases", http.StatusFound)
	}))
	defer srv.Close()
	if v, err := (Source{Base: srv.URL}).Latest(context.Background()); err == nil {
		t.Fatalf("latest = %q", v)
	}
}

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"1.1.0", "1.0.9", true}, {"1.10.0", "1.9.0", true}, {"1.1.0", "1.1.0", false}, {"1.1", "1.1.0", false},
		{"1.0.1", "1.1.0", false}, {"1.0.0", "dev", true}, {"", "1.0.0", false}, {"2.0.0-rc1", "1.0.0", false},
	} {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

func TestAsset(t *testing.T) {
	for _, c := range []struct{ manager, arch, deb, want string }{
		{"opkg", "mipsle", "", "buketmatik_mipsel.ipk"}, {"opkg", "arm", "", "buketmatik_armv7.ipk"}, {"opkg", "arm64", "", "buketmatik_aarch64.ipk"},
		{"dpkg", "mipsle", "mipsel", "buketmatik_mipsel.deb"}, {"dpkg", "arm", "armhf", "buketmatik_armhf.deb"}, {"dpkg", "arm64", "arm64", "buketmatik_arm64.deb"},
		// A 64-bit program never runs where dpkg installs 32-bit packages, but
		// dpkg knows best what it accepts.
		{"dpkg", "arm64", "armhf", "buketmatik_armhf.deb"},
	} {
		if got, err := Asset(c.manager, c.arch, c.deb); err != nil || got != c.want {
			t.Errorf("%v: %q, %v", c, got, err)
		}
	}
	if _, err := Asset("opkg", "amd64", ""); err == nil {
		t.Error("a package for a PC")
	}
	if _, err := Asset("", "arm", ""); err == nil {
		t.Error("a package without a package manager")
	}
}

func TestDownload(t *testing.T) {
	const name = "buketmatik_armv7.ipk"
	files := map[string]string{name: pkg}
	files["SHA256SUMS"] = sums(files)
	src, dir := page(t, files), t.TempDir()
	var last, total int64
	file, err := src.Download(context.Background(), "1.10.0", name, dir, func(d, n int64) { last, total = d, n })
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(file); string(data) != pkg || last != int64(len(pkg)) || total != last {
		t.Fatalf("file = %q, progress %d of %d", data, last, total)
	}
	os.Remove(file)

	for what, change := range map[string]func(map[string]string){
		"another content": func(f map[string]string) { f[name] = pkg + "!" },
		"no checksums":    func(f map[string]string) { delete(f, "SHA256SUMS") },
		"not listed":      func(f map[string]string) { f["SHA256SUMS"] = strings.ReplaceAll(f["SHA256SUMS"], name, "other.ipk") },
		"short checksum":  func(f map[string]string) { f["SHA256SUMS"] = "abcd  " + name + "\n" },
		"an error page": func(f map[string]string) {
			f[name] = "<html>sorry</html>"
			f["SHA256SUMS"] = sums(map[string]string{name: f[name]})
		},
		"missing": func(f map[string]string) { delete(f, name) },
	} {
		f := map[string]string{name: pkg, "SHA256SUMS": files["SHA256SUMS"]}
		change(f)
		if got, err := page(t, f).Download(context.Background(), "1.10.0", name, dir, nil); err == nil {
			t.Errorf("%s: accepted as %s", what, got)
		}
		if left, _ := os.ReadDir(dir); len(left) != 0 {
			t.Errorf("%s: left %v behind", what, left)
		}
	}
	if _, err := src.Download(context.Background(), "../../x", name, dir, nil); err == nil {
		t.Error("a version that is a path")
	}
}

// The real source stays on https, wherever it is redirected.
func TestDownloadStaysOnHTTPS(t *testing.T) {
	c := Source{}.client()
	r, _ := http.NewRequest(http.MethodGet, "http://cdn.example/x", nil)
	if c.CheckRedirect(r, nil) == nil {
		t.Fatal("followed to http")
	}
	r, _ = http.NewRequest(http.MethodGet, "https://cdn.example/x", nil)
	if err := c.CheckRedirect(r, nil); err != nil {
		t.Fatal(err)
	}
}

// receiver is a made-up one: the version that answers changes when the
// package manager or the init script says so.
type receiver struct {
	t       *testing.T
	mu      sync.Mutex
	running string
	calls   []string
	plan    Plan
	log     strings.Builder
	install func(n int) (out string, err error, runs string)
}

func newReceiver(t *testing.T, install func(n int) (string, error, string)) (*receiver, *Applier) {
	t.Helper()
	r := &receiver{t: t, running: "1.0.0", install: install}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.running == "" {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		fmt.Fprintf(w, `{"version":%q}`, r.running)
	}))
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	work := filepath.Join(dir, "work")
	os.Mkdir(work, 0o755)
	r.plan = Plan{Package: filepath.Join(work, "p.ipk"), Install: []string{"opkg", "install", filepath.Join(work, "p.ipk")}, From: "1.0.0", To: "1.1.0",
		Summary: srv.URL, Status: filepath.Join(dir, "update.json"), Binary: filepath.Join(dir, "buketmatik"), Init: "/etc/init.d/buketmatik", Dir: work}
	os.WriteFile(r.plan.Package, []byte(pkg), 0o600)
	os.WriteFile(r.plan.Binary, []byte("new and broken"), 0o755)
	self := filepath.Join(work, "updater")
	os.WriteFile(self, []byte("old and good"), 0o755)
	n := 0
	return r, &Applier{Log: log.New(&r.log, "", 0), Sleep: func(time.Duration) {}, Self: self, Tries: 3, Wait: 2, Run: func(name string, args ...string) (string, error) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.calls = append(r.calls, strings.Join(append([]string{name}, args...), " "))
		if name == r.plan.Init {
			if data, _ := os.ReadFile(r.plan.Binary); string(data) == "old and good" {
				r.running = "1.0.0"
			}
			return "", nil
		}
		n++
		out, err, runs := r.install(n)
		r.running = runs
		return out, err
	}}
}

func (r *receiver) status() Status {
	s, ok := ReadStatus(r.plan.Status)
	if !ok {
		r.t.Fatal("no status")
	}
	return s
}

func TestUpdateInstallsAndCleansUp(t *testing.T) {
	r, a := newReceiver(t, func(n int) (string, error, string) {
		if n == 1 {
			return "Could not lock /var/lib/opkg/lock", errors.New("exit status 255"), "1.0.0"
		}
		return "Configuring buketmatik.", nil, "1.1.0"
	})
	if err := a.Apply(r.plan); err != nil {
		t.Fatal(err)
	}
	if s := r.status(); s.State != "done" || s.To != "1.1.0" || s.Error != "" {
		t.Fatalf("status = %+v", s)
	}
	if len(r.calls) != 2 {
		t.Fatalf("calls = %q", r.calls)
	}
	if left, _ := os.ReadDir(r.plan.Dir); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}

// The new version does not start: the old one takes its place again.
func TestUpdatePutsTheOldVersionBack(t *testing.T) {
	r, a := newReceiver(t, func(int) (string, error, string) { return "ok", nil, "" })
	err := a.Apply(r.plan)
	if err == nil || !strings.Contains(err.Error(), "runs again") {
		t.Fatalf("err = %v", err)
	}
	if data, _ := os.ReadFile(r.plan.Binary); string(data) != "old and good" {
		t.Fatalf("binary = %q", data)
	}
	if s := r.status(); s.State != "failed" || s.Error == "" {
		t.Fatalf("status = %+v", s)
	}
	if last := r.calls[len(r.calls)-1]; last != "/etc/init.d/buketmatik restart" {
		t.Fatalf("calls = %q", r.calls)
	}
}

// opkg also ends with an error when another package has a problem. The new
// version runs: it is not taken back.
func TestUpdateThatWorkedInSpiteOfAnError(t *testing.T) {
	r, a := newReceiver(t, func(int) (string, error, string) {
		return "Collected errors:\n * pkg_run_script: package \"other\" postinst script returned status 1.", errors.New("exit status 1"), "1.1.0"
	})
	if err := a.Apply(r.plan); err != nil {
		t.Fatal(err)
	}
	if s := r.status(); s.State != "done" || len(r.calls) != 1 {
		t.Fatalf("status = %+v, calls = %q", s, r.calls)
	}
}

// A flash without room for two programs: the new one goes first. When the
// old one cannot be put back at all, its copy is kept.
func TestOldVersionComesBackWithoutRoom(t *testing.T) {
	r, a := newReceiver(t, func(int) (string, error, string) { return "ok", nil, "" })
	a.Copy = func(from, to string) error {
		if _, err := os.Stat(to); err == nil {
			return errors.New("no space left on device")
		}
		return copyExecutable(from, to)
	}
	if err := a.Apply(r.plan); err == nil || !strings.Contains(err.Error(), "runs again") {
		t.Fatalf("err = %v", err)
	}
	if data, _ := os.ReadFile(r.plan.Binary); string(data) != "old and good" {
		t.Fatalf("binary = %q", data)
	}
	if got := strings.Join(r.calls[1:], ", "); got != "/etc/init.d/buketmatik stop, /etc/init.d/buketmatik restart" {
		t.Fatalf("calls = %q", got)
	}

	r, a = newReceiver(t, func(int) (string, error, string) { return "ok", nil, "" })
	a.Copy = func(string, string) error { return errors.New("no space left on device") }
	if err := a.Apply(r.plan); err == nil || strings.Contains(err.Error(), "runs again") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(a.Self); err != nil {
		t.Fatal("the last copy of the working version is gone")
	}
}

func TestInstallCommands(t *testing.T) {
	install, again := InstallCommands("opkg", "/tmp/x.ipk")
	if got := strings.Join(install, " ") + ", " + strings.Join(again, " "); got != "opkg install /tmp/x.ipk, opkg install --force-reinstall /tmp/x.ipk" {
		t.Errorf("opkg: %q", got)
	}
	install, again = InstallCommands("dpkg", "/tmp/x.deb")
	if got := strings.Join(install, " "); got != "dpkg -i /tmp/x.deb" || again != nil {
		t.Errorf("dpkg: %q, %q", got, again)
	}
}

// Old opkg versions remove the installed package before a forced
// installation: it is forced only for a version that opkg knows already.
func TestForceOnlyForAKnownVersion(t *testing.T) {
	const install, force = "opkg install", "opkg install --force-reinstall"
	for _, tt := range []struct {
		name, says string
		err        error
		want       string
	}{
		{"new version", "", nil, install},
		{"known to an old opkg", "Package enigma2-plugin-extensions-buketmatik (1.1.0) installed in root is up to date.", nil, install + ", " + force},
		{"known to a current opkg", " * opkg_prepare_file_for_install: Refusing to load file 'p.ipk' as it matches the installed version of enigma2-plugin-extensions-buketmatik (1.1.0).",
			errors.New("exit status 255"), install + ", " + force},
		{"refused", "BuketMatik needs about 16 MB on the receiver's flash", errors.New("exit status 255"), install},
	} {
		var r *receiver
		r, a := newReceiver(t, func(n int) (string, error, string) {
			if n == 1 && tt.says != "" {
				return tt.says, tt.err, "1.0.0"
			}
			os.WriteFile(r.plan.Binary, []byte("the new program"), 0o755)
			return "Configuring enigma2-plugin-extensions-buketmatik.", nil, "1.1.0"
		})
		r.plan.Install, r.plan.Again = InstallCommands("opkg", r.plan.Package)
		err := a.Apply(r.plan)
		if (err != nil) != (tt.name == "refused") {
			t.Errorf("%s: %v", tt.name, err)
		}
		if got := strings.ReplaceAll(strings.Join(r.calls, ", "), " "+r.plan.Package, ""); got != tt.want {
			t.Errorf("%s: calls %q, want %q", tt.name, got, tt.want)
		}
	}
}

// The package manager refuses and the old service still runs: hands off.
func TestRefusedUpdateChangesNothing(t *testing.T) {
	r, a := newReceiver(t, func(int) (string, error, string) {
		return "Collected errors:\n * check_data_file_clashes: No space left", errors.New("exit status 255"), "1.0.0"
	})
	err := a.Apply(r.plan)
	if err == nil || !strings.Contains(err.Error(), "No space left") {
		t.Fatalf("err = %v", err)
	}
	if data, _ := os.ReadFile(r.plan.Binary); string(data) != "new and broken" || len(r.calls) != 1 {
		t.Fatalf("binary = %q, calls = %q", data, r.calls)
	}
}

func TestLoadPlan(t *testing.T) {
	file := filepath.Join(t.TempDir(), "plan.json")
	if _, err := LoadPlan(file); err == nil {
		t.Error("no file, but a plan")
	}
	os.WriteFile(file, []byte(`{"install":["opkg"]}`), 0o600)
	if _, err := LoadPlan(file); err == nil {
		t.Error("half a plan was accepted")
	}
}
