package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// The maintainer scripts and the init script, run with fake receiver
// commands and with the receiver's folders moved into a sandbox.

// TestMain: the test program also plays the service in the init script's
// tests, because the script finds the service by its program file.
func TestMain(m *testing.M) {
	if notes := os.Getenv("FAKE_SERVICE"); notes != "" {
		f, _ := os.OpenFile(notes, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		fmt.Fprintln(f, "started", strings.Join(os.Args[1:], " "))
		f.Close()
		time.Sleep(time.Minute)
		return
	}
	os.Exit(m.Run())
}

// shPath is a path as the shell sees it: Git Bash on Windows wants /c/….
func shPath(p string) string {
	p = filepath.ToSlash(p)
	if runtime.GOOS == "windows" && len(p) > 1 && p[1] == ':' {
		p = "/" + strings.ToLower(p[:1]) + p[2:]
	}
	return p
}

type sandbox struct {
	t    *testing.T
	root string // stands for / in the scripts
	sh   string // the same as the shell and /proc name it
	bin  string
	log  string
	env  []string
}

func newSandbox(t *testing.T, machine string) *sandbox {
	t.Helper()
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	dir := t.TempDir()
	s := &sandbox{t: t, root: filepath.Join(dir, "root"), bin: filepath.Join(dir, "bin"), log: filepath.Join(dir, "calls")}
	for _, d := range []string{"etc/init.d", "etc/buketmatik", "etc/rc3.d", "etc/rc6.d", "var/run", "tmp"} {
		os.MkdirAll(filepath.Join(s.root, d), 0o755)
	}
	os.MkdirAll(s.bin, 0o755)
	os.WriteFile(s.log, nil, 0o644)
	where, err := exec.Command("sh", "-c", `command -v cygpath >/dev/null && exec cygpath -u "$1"; cd "$1" && pwd -P`, "sh", s.root).Output()
	if err != nil {
		t.Fatal(err)
	}
	s.sh = strings.TrimSpace(string(where))
	// Everything with an effect outside the sandbox is a fake that notes its call.
	for _, name := range []string{"update-rc.d", "systemctl", "killall", "start-stop-daemon"} {
		s.fake(name, "")
	}
	s.fake("pidof", "exit 1")
	s.fake("uname", `case "$1" in -r) echo "${FAKE_KERNEL:-4.1.37-dm}" ;; *) echo `+machine+` ;; esac`)
	s.fake("df", `echo "Filesystem 1024-blocks Used Available Capacity Mounted on"; echo "ubi0:rootfs 200000 1 ${FAKE_FREE:-100000} 1% /"`)
	s.file("etc/init.d/buketmatik", 0o755, "#!/bin/sh\necho \"buketmatik-init $*\" >> \"$FAKELOG\"\n")
	s.file("etc/buketmatik/config.xml.example", 0o644, "new example")
	return s
}

// installed adds what the package brings; the service answers.
func (s *sandbox) installed() {
	s.file("usr/bin/buketmatik", 0o755, "#!/bin/sh\necho \"service $*\" >> \"$FAKELOG\"\n[ -z \"$FAKE_SILENT\" ] || exit 1\necho 1.1.0 http://192.168.1.50:8088\n")
	s.file(ext+"BuketMatik/plugin.py", 0o644, "")
	s.file(ext+"BuketMatikEPG/plugin.py", 0o644, "")
}

const ext = "usr/lib/enigma2/python/Plugins/Extensions/"

func (s *sandbox) fake(name, body string) {
	os.WriteFile(filepath.Join(s.bin, name), []byte("#!/bin/sh\necho \"${0##*/} $*\" >> \"$FAKELOG\"\n"+body+"\n"), 0o755)
}

func (s *sandbox) path(name string) string { return filepath.Join(s.root, filepath.FromSlash(name)) }

func (s *sandbox) file(name string, mode os.FileMode, content string) {
	os.MkdirAll(filepath.Dir(s.path(name)), 0o755)
	if err := os.WriteFile(s.path(name), []byte(content), mode); err != nil {
		s.t.Fatal(err)
	}
}

func (s *sandbox) read(name string) string {
	b, err := os.ReadFile(s.path(name))
	if err != nil {
		return missing
	}
	return strings.TrimSpace(string(b))
}

const missing = "<missing>"

func (s *sandbox) exists(name string) bool {
	_, err := os.Lstat(s.path(name))
	return err == nil
}

// moved puts the receiver's absolute paths into the sandbox and the fakes
// first in PATH.
func (s *sandbox) moved(text string) string {
	var pairs []string
	for _, p := range []string{"/etc/", "/run/systemd/", "/lib/systemd/", "/usr/lib", "/usr/bin/buketmatik", "/var/run", "/tmp/buketmatik"} {
		pairs = append(pairs, p, s.sh+p)
	}
	return strings.Replace(strings.NewReplacer(pairs...).Replace(text), "\nPATH=", "\nPATH="+shPath(s.bin)+":", 1)
}

// run runs a script and returns its output and the noted calls.
func (s *sandbox) run(text string, args ...string) (string, []string, error) {
	s.t.Helper()
	file := filepath.Join(s.t.TempDir(), "script")
	os.WriteFile(file, []byte(s.moved(text)), 0o755)
	os.WriteFile(s.log, nil, 0o644)
	cmd := exec.Command("sh", append([]string{shPath(file)}, args...)...)
	cmd.Env = append(append(os.Environ(), "FAKELOG="+shPath(s.log), "D=", "BUKETMATIK_QUIET="), s.env...)
	out, err := cmd.CombinedOutput()
	calls, _ := os.ReadFile(s.log)
	return string(out), strings.Split(strings.TrimSpace(string(calls)), "\n"), err
}

func scriptText(t *testing.T, format, cpuName, name string) string {
	t.Helper()
	for _, s := range maintainerScripts(format, cpu(t, cpuName), 12800) {
		if s.name == name {
			return s.text
		}
	}
	t.Fatalf("no %s %s", format, name)
	return ""
}

func hasCall(calls []string, want string) bool {
	for _, c := range calls {
		if c == want {
			return true
		}
	}
	return false
}

func TestMaintainerScriptsAreValidShell(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	dir := t.TempDir()
	for _, format := range []string{"ipk", "deb"} {
		for _, c := range CPUs {
			for _, s := range maintainerScripts(format, c, 12800) {
				file := filepath.Join(dir, format+"-"+c.Name+"-"+s.name)
				os.WriteFile(file, []byte(s.text), 0o755)
				if out, err := exec.Command("sh", "-n", shPath(file)).CombinedOutput(); err != nil {
					t.Errorf("%s %s %s: %v\n%s", format, c.Name, s.name, err, out)
				}
				if strings.Contains(s.text, "\r") || strings.Contains(s.text, "@SIZE") || strings.Contains(s.text, "@CPU") ||
					strings.Contains(s.text, "@MACHINES") || strings.Contains(s.text, "@PACKAGE") || strings.Contains(s.text, "@RELEASES") {
					t.Errorf("%s %s %s: CR or an unreplaced placeholder", format, c.Name, s.name)
				}
			}
		}
	}
	if out, err := exec.Command("sh", "-n", "../../packaging/buketmatik.init").CombinedOutput(); err != nil {
		t.Errorf("init script: %v\n%s", err, out)
	}
}

// ---- preinst: refused before anything is unpacked ----

func TestPreinstRefusesAnotherCPU(t *testing.T) {
	for _, tt := range []struct{ cpu, machine, want string }{
		{"mipsel", "armv7l", "buketmatik_armv7.ipk"},
		{"armv7", "mips", "buketmatik_mipsel.ipk"},
		{"aarch64", "armv7l", "buketmatik_armv7.ipk"},
		{"mipsel", "aarch64", "buketmatik_aarch64.ipk"},
		{"armv7", "armv6l", "armv6l"},
		{"armv7", "armv5tejl", "armv5tejl"},
		{"mipsel", "sh4", "sh4"},
	} {
		s := newSandbox(t, tt.machine)
		out, calls, err := s.run(scriptText(t, "ipk", tt.cpu, "preinst"), "install")
		if err == nil || !strings.Contains(out, tt.want) {
			t.Errorf("%s package on %s: %v\n%s", tt.cpu, tt.machine, err, out)
		}
		if strings.HasSuffix(tt.want, ".ipk") && !strings.Contains(out, "opkg remove "+PackageName) {
			t.Errorf("%s package on %s: no way out:\n%s", tt.cpu, tt.machine, out)
		}
		if hasCall(calls, "buketmatik-init start") {
			t.Errorf("%s package on %s: started a service that is not there", tt.cpu, tt.machine)
		}
	}
	// 64-bit ARM kernels run 32-bit ARM programs.
	for _, tt := range []struct{ cpu, machine string }{{"mipsel", "mips"}, {"mipsel", "mips64"}, {"armv7", "armv7l"},
		{"armv7", "armv8l"}, {"armv7", "aarch64"}, {"aarch64", "aarch64"}} {
		for _, format := range []string{"ipk", "deb"} {
			s := newSandbox(t, tt.machine)
			if out, _, err := s.run(scriptText(t, format, tt.cpu, "preinst"), "install"); err != nil || out != "" {
				t.Errorf("%s %s package on %s: %v\n%s", tt.cpu, format, tt.machine, err, out)
			}
		}
	}
}

func TestPreinstLooksAtKernelAndSpace(t *testing.T) {
	for _, tt := range []struct {
		kernel, free string
		old          bool // an older version is installed
		want         string
		refused      bool
	}{
		{"2.6.18-7.4-dm800", "", false, "Linux 3.2", true},
		{"3.1.10", "", false, "Linux 3.2", true},
		{"3.2.0-dm500hd", "", false, "", false},
		{"3.14-1.17-dm", "", false, "", false},
		{"4.1.37_hi3798mv200", "", false, "", false},
		{"10.0", "", false, "", false},
		{"unknown", "", false, "", false},
		{"", "5000", false, "4 MB are free", true},
		{"", "9000", false, "almost full (8 MB free)", false},
		{"", "none", false, "", false}, // a df that says something else
		{"", "5000", true, "almost full", false},
	} {
		s := newSandbox(t, "mips")
		if tt.old {
			s.installed()
			s.fake("du", `echo "4000 $2"`)
		}
		s.env = []string{"FAKE_KERNEL=" + tt.kernel, "FAKE_FREE=" + tt.free}
		out, calls, err := s.run(scriptText(t, "ipk", "mipsel", "preinst"), "install")
		if (err != nil) != tt.refused || !strings.Contains(out, tt.want) || tt.want == "" && out != "" {
			t.Errorf("%+v: %v\n%s\n%q", tt, err, out, calls)
		}
	}
}

// A refused update: the package manager has stopped the old version already.
func TestPreinstLetsTheOldVersionRunOn(t *testing.T) {
	s := newSandbox(t, "armv7l")
	s.installed()
	_, calls, err := s.run(scriptText(t, "ipk", "mipsel", "preinst"), "upgrade", "1.0.1")
	if err == nil || !hasCall(calls, "buketmatik-init start") {
		t.Errorf("%v %q", err, calls)
	}
	// dpkg then calls the installed version's own script.
	_, calls, err = s.run(scriptText(t, "deb", "armv7", "postinst"), "abort-upgrade", "1.2.0")
	if err != nil || strings.Join(calls, ";") != "buketmatik-init start" {
		t.Errorf("abort-upgrade: %v %q", err, calls)
	}
}

func TestScriptsSpeakTheReceiversLanguage(t *testing.T) {
	for setting, want := range map[string]string{
		"config.osd.language=tr_TR": "gerekir", "config.misc.locale=de_DE": "braucht", "config.osd.language=ru_RU": "needs", "": "needs"} {
		s := newSandbox(t, "mips")
		s.file("etc/enigma2/settings", 0o644, "config.a=1\n"+setting+"\nconfig.z=2\n")
		s.env = []string{"FAKE_KERNEL=2.6.18"}
		if out, _, err := s.run(scriptText(t, "ipk", "mipsel", "preinst"), "install"); err == nil || !strings.Contains(out, want) {
			t.Errorf("%q: %v\n%s", setting, err, out)
		}
	}
}

// ---- postinst ----

func TestPostinstStartsTheServiceAndTakesOverDreaminator(t *testing.T) {
	s := newSandbox(t, "mips")
	s.installed()
	s.file("etc/init.d/dreaminator", 0o755, "#!/bin/sh\necho \"dreaminator-init $*\" >> \"$FAKELOG\"\n")
	s.file("etc/rc3.d/S95dreaminator", 0o644, "")
	s.file("etc/dreaminator/state.json", 0o644, `{"sources":[]}`)
	s.file("etc/dreaminator/web-password", 0o600, "oldpass")
	s.file("etc/dreaminator/channels/s1.json", 0o644, "[]")
	s.file("etc/dreaminator/config.xml.example", 0o644, "old example")
	out, calls, err := s.run(scriptText(t, "ipk", "mipsel", "postinst"), "configure")
	if err != nil {
		t.Fatalf("postinst: %v\n%s", err, out)
	}
	for _, want := range []string{"dreaminator-init stop", "killall dreaminator", "update-rc.d -f dreaminator remove",
		"update-rc.d buketmatik defaults 95", "buketmatik-init restart", "service -ping"} {
		if !hasCall(calls, want) {
			t.Errorf("no %q in %q", want, calls)
		}
	}
	if hasCall(calls, "systemctl daemon-reload") {
		t.Error("systemctl on a sysvinit image")
	}
	for name, want := range map[string]string{
		"etc/buketmatik/state.json": `{"sources":[]}`, "etc/buketmatik/web-password": "oldpass",
		"etc/buketmatik/channels/s1.json": "[]", "etc/buketmatik/config.xml.example": "new example",
		"etc/dreaminator/state.json": `{"sources":[]}`, "etc/buketmatik/.installed": "update",
	} {
		if got := s.read(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if s.exists("etc/rc3.d/S95dreaminator") {
		t.Error("the old service still starts at boot")
	}
	if !strings.Contains(out, "BuketMatik 1.1.0 is running") || !strings.Contains(out, "http://192.168.1.50:8088") || strings.Contains(out, "oldpass") {
		t.Errorf("no address, or the password itself:\n%s", out)
	}

	// Once BuketMatik has its own settings they are never overwritten.
	s.file("etc/buketmatik/web-password", 0o600, "newpass")
	s.file("etc/dreaminator/web-password", 0o600, "older")
	os.Remove(s.path("etc/buketmatik/channels/s1.json"))
	if out, _, err := s.run(scriptText(t, "ipk", "mipsel", "postinst"), "configure"); err != nil {
		t.Fatalf("postinst: %v\n%s", err, out)
	}
	if s.read("etc/buketmatik/web-password") != "newpass" || s.exists("etc/buketmatik/channels/s1.json") {
		t.Error("settings taken over again")
	}
}

// update-rc.d is missing, fails, or does nothing: the links are made here.
func TestPostinstStartsAtBootOnEveryImage(t *testing.T) {
	s := newSandbox(t, "armv7l")
	s.installed()
	if out, _, err := s.run(scriptText(t, "ipk", "armv7", "postinst"), "configure"); err != nil {
		t.Fatalf("postinst: %v\n%s", err, out)
	}
	if !s.exists("etc/rc3.d/S95buketmatik") || !s.exists("etc/rc6.d/K05buketmatik") || s.exists("etc/rc5.d") {
		t.Error("boot links missing, or folders the image does not have")
	}
	if s.read("etc/buketmatik/.installed") != "new" {
		t.Errorf("mark = %q", s.read("etc/buketmatik/.installed"))
	}
	// Links that are there stay as they are.
	s = newSandbox(t, "armv7l")
	s.installed()
	s.file("etc/rc3.d/S42buketmatik", 0o644, "")
	s.run(scriptText(t, "ipk", "armv7", "postinst"), "configure")
	if s.exists("etc/rc3.d/S95buketmatik") {
		t.Error("two start links")
	}
}

func TestPostinstTellsWhenTheServiceDoesNotAnswer(t *testing.T) {
	s := newSandbox(t, "armv7l")
	s.installed()
	s.file("tmp/buketmatik.log", 0o644, "2026/12/25 10:00:00 no free port\n")
	s.env = []string{"FAKE_SILENT=1"}
	out, _, err := s.run(scriptText(t, "ipk", "armv7", "postinst"), "configure")
	if err != nil || !strings.Contains(out, "does not answer") || !strings.Contains(out, "no free port") {
		t.Errorf("postinst: %v\n%s", err, out) // failing would leave the package half installed
	}
	s.env = []string{"BUKETMATIK_QUIET=1"} // installer.sh talks itself
	if out, calls, err := s.run(scriptText(t, "ipk", "armv7", "postinst"), "configure"); err != nil || strings.TrimSpace(out) != "" || hasCall(calls, "service -ping") {
		t.Errorf("quiet: %v %q\n%s", err, calls, out)
	}
}

func TestPostinstPluginFolders(t *testing.T) {
	s := newSandbox(t, "aarch64")
	s.installed()
	for _, name := range []string{"BuketMatik/reload_watch.pyo", "BuketMatik/plugin.pyc", "BuketMatik/__pycache__/plugin.cpython-39.pyc", "BuketMatikEPG/plugin.pyo"} {
		s.file(ext+name, 0o644, "old")
	}
	const ext64 = "usr/lib64/enigma2/python/Plugins/Extensions/"
	os.MkdirAll(s.path(ext64), 0o755)
	if out, _, err := s.run(scriptText(t, "ipk", "aarch64", "postinst"), "configure"); err != nil {
		t.Fatalf("postinst: %v\n%s", err, out)
	}
	for _, name := range []string{"BuketMatik/reload_watch.pyo", "BuketMatik/plugin.pyc", "BuketMatik/__pycache__", "BuketMatikEPG/plugin.pyo"} {
		if s.exists(ext + name) {
			t.Errorf("%s of the old version is still there", name)
		}
	}
	for _, plugin := range []string{"BuketMatik", "BuketMatikEPG"} {
		if !s.exists(ext + plugin + "/plugin.py") {
			t.Errorf("%s lost its files", plugin)
		}
		if !s.exists(ext64 + plugin + "/plugin.py") {
			t.Errorf("%s is not where a lib64 image looks", plugin)
		}
	}
}

// An image built offline runs the scripts with $D set to its root: they
// must leave the build machine alone, but BuketMatik has to start at boot.
func TestScriptsInOfflineImageBuilds(t *testing.T) {
	for _, format := range []string{"ipk", "deb"} {
		s := newSandbox(t, "x86_64")
		image := filepath.Join(t.TempDir(), "image")
		os.MkdirAll(filepath.Join(image, "etc", "rc3.d"), 0o755)
		os.MkdirAll(filepath.Join(image, "etc", "init.d"), 0o755)
		os.WriteFile(filepath.Join(image, "etc", "init.d", "buketmatik"), nil, 0o755)
		os.MkdirAll(filepath.Join(image, "lib", "systemd", "system"), 0o755)
		os.WriteFile(filepath.Join(image, "lib", "systemd", "system", "buketmatik.service"), nil, 0o644)
		s.env = []string{"D=" + shPath(image)}
		for _, name := range []string{"preinst", "postinst", "prerm", "postrm"} {
			text := scriptText(t, format, "armv7", name)
			// The paths behind $D belong to the image, not to the sandbox.
			text = strings.ReplaceAll(text, "$D/etc", "$D/e''tc")
			text = strings.ReplaceAll(text, "$1/etc", "$1/e''tc")
			out, calls, err := s.run(text, "configure")
			if name == "postinst" && runtime.GOOS == "windows" {
				out = "" // no symbolic links to files that are not there
			}
			if err != nil || strings.Join(calls, "") != "" || out != "" {
				t.Errorf("%s %s with $D: %v %q %q", format, name, err, calls, out)
			}
		}
		if s.exists("etc/rc3.d/S95buketmatik") {
			t.Errorf("%s: link on the build machine", format)
		}
	}
}

func TestDebScriptsUseSystemd(t *testing.T) {
	s := newSandbox(t, "aarch64")
	s.installed()
	os.MkdirAll(s.path("run/systemd/system"), 0o755)
	out, calls, err := s.run(scriptText(t, "deb", "aarch64", "postinst"), "configure")
	if err != nil {
		t.Fatalf("postinst: %v\n%s", err, out)
	}
	for _, want := range []string{"systemctl daemon-reload", "systemctl enable buketmatik.service", "systemctl restart buketmatik.service"} {
		if !hasCall(calls, want) {
			t.Errorf("no %q in %q", want, calls)
		}
	}
	if hasCall(calls, "buketmatik-init restart") || hasCall(calls, "update-rc.d buketmatik defaults 95") {
		t.Errorf("init script used next to systemd: %q", calls)
	}
	_, calls, _ = s.run(scriptText(t, "deb", "aarch64", "prerm"), "upgrade", "1.0.1")
	if strings.Join(calls, ";") != "systemctl stop buketmatik.service" {
		t.Errorf("prerm upgrade: %q", calls)
	}
	_, calls, _ = s.run(scriptText(t, "deb", "aarch64", "prerm"), "remove")
	if strings.Join(calls, ";") != "systemctl stop buketmatik.service;systemctl disable buketmatik.service;service -cleanup" {
		t.Errorf("prerm remove: %q", calls)
	}
	_, calls, _ = s.run(scriptText(t, "deb", "aarch64", "postrm"), "upgrade", "1.0.1")
	if strings.Join(calls, "") != "" || !s.exists(ext+"BuketMatik/plugin.py") {
		t.Errorf("postrm upgrade: %q", calls)
	}
	os.Remove(s.path("usr/bin/buketmatik"))
	_, calls, _ = s.run(scriptText(t, "deb", "aarch64", "postrm"), "remove")
	if !hasCall(calls, "systemctl daemon-reload") || s.exists(ext+"BuketMatik") || !s.exists("etc/buketmatik") {
		t.Errorf("postrm remove: %q", calls)
	}
	s.file("etc/enigma2/buketmatik-backup.zip", 0o600, "")
	if s.run(scriptText(t, "deb", "aarch64", "postrm"), "purge"); s.exists("etc/buketmatik") || s.exists("etc/enigma2/buketmatik-backup.zip") {
		t.Error("purge left the settings")
	}
}

// Without systemd (a DreamOS-like image on sysvinit) the .deb falls back
// to the init script like the opkg package.
func TestDebScriptsWithoutSystemd(t *testing.T) {
	s := newSandbox(t, "armv7l")
	s.installed()
	out, calls, err := s.run(scriptText(t, "deb", "armv7", "postinst"), "configure")
	if err != nil {
		t.Fatalf("postinst: %v\n%s", err, out)
	}
	if !hasCall(calls, "update-rc.d buketmatik defaults 95") || !hasCall(calls, "buketmatik-init restart") || hasCall(calls, "systemctl restart buketmatik.service") {
		t.Errorf("postinst: %q", calls)
	}
	_, calls, _ = s.run(scriptText(t, "deb", "armv7", "prerm"), "remove")
	if !hasCall(calls, "buketmatik-init stop") {
		t.Errorf("prerm: %q", calls)
	}
}

// Removing takes the lists off the TV and every trace out of the image; an
// update does neither. Old opkg versions call postrm without an argument.
func TestIpkRemoveScripts(t *testing.T) {
	for _, arg := range []string{"remove", ""} {
		s := newSandbox(t, "mips")
		s.installed()
		s.file("etc/rc3.d/S95buketmatik", 0o644, "")
		s.file("etc/buketmatik/state.json", 0o644, "{}")
		s.file("var/run/buketmatik.stopped", 0o644, "")
		args := []string{arg}
		if arg == "" {
			args = nil
		}
		s.run(scriptText(t, "ipk", "mipsel", "postrm"), args...)
		if !s.exists("etc/rc3.d/S95buketmatik") || !s.exists(ext+"BuketMatik/plugin.py") {
			t.Fatalf("postrm %q cleaned up while the program is there", arg)
		}
		_, calls, _ := s.run(scriptText(t, "ipk", "mipsel", "prerm"), "remove")
		if strings.Join(calls, ";") != "buketmatik-init stop;service -cleanup" {
			t.Errorf("prerm: %q", calls)
		}
		// opkg removes its own files; Python's stay.
		os.Remove(s.path("usr/bin/buketmatik"))
		os.Remove(s.path(ext + "BuketMatik/plugin.py"))
		s.file(ext+"BuketMatik/plugin.pyo", 0o644, "")
		_, calls, err := s.run(scriptText(t, "ipk", "mipsel", "postrm"), args...)
		if err != nil || !hasCall(calls, "update-rc.d -f buketmatik remove") {
			t.Errorf("postrm %q: %v %q", arg, err, calls)
		}
		for _, name := range []string{ext + "BuketMatik", ext + "BuketMatikEPG", "etc/rc3.d/S95buketmatik", "var/run/buketmatik.stopped"} {
			if s.exists(name) {
				t.Errorf("postrm %q left %s", arg, name)
			}
		}
		if !s.exists("etc/buketmatik/state.json") {
			t.Errorf("postrm %q removed the settings", arg)
		}
	}
	s := newSandbox(t, "mips")
	s.installed()
	if _, calls, _ := s.run(scriptText(t, "ipk", "mipsel", "prerm"), "upgrade", "1.2.0"); strings.Join(calls, ";") != "buketmatik-init stop" {
		t.Errorf("prerm upgrade: %q", calls)
	}
}

// ---- init script ----

func initScript(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("../../packaging/buketmatik.init")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// On systemd the init script only forwards, so the plugin does not start a
// second service next to the one systemd runs.
func TestInitScriptForwardsToSystemd(t *testing.T) {
	s := newSandbox(t, "armv7l")
	want := "start-stop-daemon -S -b -x " + s.sh + "/etc/init.d/buketmatik -- keep"
	if _, calls, _ := s.run(initScript(t), "start"); strings.Join(calls, ";") != want {
		t.Errorf("sysvinit start: %q", calls)
	}
	os.MkdirAll(s.path("run/systemd/system"), 0o755)
	if _, calls, _ := s.run(initScript(t), "start"); strings.Join(calls, ";") != want {
		t.Errorf("systemd without BuketMatik's unit (opkg image): %q", calls)
	}
	s.file("lib/systemd/system/buketmatik.service", 0o644, "[Unit]\n")
	for _, verb := range []string{"start", "stop", "restart", "status"} {
		_, calls, _ := s.run(initScript(t), verb)
		if strings.Join(calls, ";") != "systemctl "+verb+" buketmatik.service" {
			t.Errorf("%s on systemd: %q", verb, calls)
		}
	}
}

// The service is started again when it ends, exactly one runs after a
// restart, and "stop" is final.
func TestInitScriptKeepsTheServiceRunning(t *testing.T) {
	s := newSandbox(t, "armv7l")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	program, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	s.file("usr/bin/buketmatik", 0o755, string(program))
	os.Remove(filepath.Join(s.bin, "start-stop-daemon")) // the real one, or none
	text := strings.Replace(initScript(t), "pause=5", "pause=0", 2)
	s.file("etc/init.d/buketmatik", 0o755, s.moved(text))
	notes := filepath.Join(s.root, "tmp", "notes")
	s.env = []string{"FAKE_SERVICE=" + notes}
	starts := func() int { return strings.Count(s.read("tmp/notes"), "started -data") }
	status := func() string {
		out, _, _ := s.run(text, "status")
		return strings.TrimSpace(out)
	}
	eventually := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
			if ok() {
				return
			}
		}
		t.Fatalf("%s: %q, %d starts", what, status(), starts())
	}
	const running, stopped = "buketmatik is running: ", "buketmatik is not running"
	if got := status(); got != stopped {
		t.Skipf("the script cannot see processes here: %q", got)
	}
	defer s.run(text, "stop")

	if out, _, err := s.run(text, "start"); err != nil {
		t.Fatalf("start: %v\n%s", err, out)
	}
	eventually("started", func() bool { return strings.HasPrefix(status(), running) && starts() == 1 })
	if out, _, _ := s.run(text, "start"); !strings.Contains(out, "already running") {
		t.Errorf("second start: %s", out)
	}
	if notes := s.read("tmp/notes"); !strings.Contains(notes, "started -data "+s.sh+"/etc/buketmatik -log ") && runtime.GOOS != "windows" {
		t.Errorf("started with %q", notes)
	}

	// It crashes: the script starts it again.
	first := strings.TrimPrefix(status(), running)
	if out, err := exec.Command("sh", "-c", "kill -9 "+first).CombinedOutput(); err != nil {
		t.Fatalf("kill: %v %s", err, out)
	}
	eventually("started again", func() bool {
		now := strings.TrimPrefix(status(), running)
		return starts() == 2 && now != first && now != stopped
	})

	if out, _, err := s.run(text, "restart"); err != nil {
		t.Fatalf("restart: %v\n%s", err, out)
	}
	eventually("restarted", func() bool { return starts() == 3 && strings.HasPrefix(status(), running) })
	if pids := strings.Fields(strings.TrimPrefix(status(), running)); len(pids) != 1 {
		t.Errorf("%d services after a restart", len(pids))
	}

	if out, _, err := s.run(text, "stop"); err != nil {
		t.Fatalf("stop: %v\n%s", err, out)
	}
	time.Sleep(1500 * time.Millisecond)
	if got := status(); got != stopped || starts() != 3 {
		t.Errorf("after stop: %q, %d starts", got, starts())
	}
	if !s.exists("var/run/buketmatik.stopped") {
		t.Error("no mark for the TV plugin that it was stopped on purpose")
	}
}
