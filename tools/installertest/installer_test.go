package installertest

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The release assets installer.sh downloads (see tools/mkipk PackageFile).
var assets = []string{"buketmatik_mipsel.ipk", "buketmatik_armv7.ipk", "buketmatik_aarch64.ipk",
	"buketmatik_mipsel.deb", "buketmatik_armhf.deb", "buketmatik_arm64.deb"}

const systemPath = `PATH="${PATH:+$PATH:}/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"`

// realTools are the ordinary commands installer.sh and the fakes use; the
// private PATH reaches them through wrappers, so the machine's own opkg,
// dpkg, curl and wget stay out of sight.
var realTools = []string{"awk", "cat", "cp", "dd", "grep", "head", "ls", "mkdir", "mktemp", "mv", "rm", "sed", "sha256sum", "tail"}

// shPath is a path as the shell sees it: Git Bash on Windows wants /c/….
func shPath(p string) string {
	p = filepath.ToSlash(p)
	if runtime.GOOS == "windows" && len(p) > 1 && p[1] == ':' {
		p = "/" + strings.ToLower(p[:1]) + p[2:]
	}
	return p
}

// shells: every POSIX shell on this machine; CI has dash and busybox ash.
func shells(t *testing.T) [][]string {
	t.Helper()
	var out [][]string
	if _, err := exec.LookPath("sh"); err == nil {
		out = append(out, []string{"sh"})
	}
	if _, err := exec.LookPath("dash"); err == nil {
		out = append(out, []string{"dash"})
	}
	if _, err := exec.LookPath("busybox"); err == nil && findsFakes(t, "busybox", "sh") {
		out = append(out, []string{"busybox", "sh"})
	}
	if len(out) == 0 {
		t.Skip("no POSIX shell")
	}
	return out
}

// findsFakes: a busybox built to prefer its own applets would run its uname
// and wget instead of the fakes in PATH; such a shell cannot be tested here.
func findsFakes(t *testing.T, shell ...string) bool {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "uname"), "#!/bin/sh\necho fake\n")
	out, err := exec.Command(shell[0], append(shell[1:], "-c", `PATH="`+shPath(dir)+`"; uname -m`)...).Output()
	if err != nil || strings.TrimSpace(string(out)) != "fake" {
		t.Logf("%v runs its own applets before PATH; not tested with it", shell)
		return false
	}
	return true
}

type receiver struct {
	t       *testing.T
	shell   []string
	root    string // stands for / of the receiver
	bin     string // the fakes
	tools   string // wrappers of the real tools
	release string // what the fake GitHub serves
	tmp     string
	log     string
	env     []string
}

// newReceiver is a receiver with the given CPU and commands; the fakes not
// listed are missing.
func newReceiver(t *testing.T, shell []string, machine string, commands ...string) *receiver {
	t.Helper()
	dir := t.TempDir()
	r := &receiver{t: t, shell: shell, root: filepath.Join(dir, "root"), bin: filepath.Join(dir, "bin"),
		tools: filepath.Join(dir, "tools"), release: filepath.Join(dir, "release"), tmp: filepath.Join(dir, "tmp"),
		log: filepath.Join(dir, "calls")}
	for _, d := range []string{r.root, r.bin, r.tools, r.release, r.tmp} {
		os.MkdirAll(d, 0o755)
	}
	for _, name := range realTools {
		path, err := exec.LookPath(name)
		if err != nil {
			t.Skipf("no %s", name)
		}
		write(t, filepath.Join(r.tools, name), "#!/bin/sh\nexec \""+shPath(path)+"\" \"$@\"\n")
	}
	var sums strings.Builder
	for _, a := range assets {
		data := "!<arch>\n" + a + "\n"
		write(t, filepath.Join(r.release, a), data)
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256([]byte(data)), a)
	}
	write(t, filepath.Join(r.release, "SHA256SUMS"), sums.String())
	// The program as the package brings it, and an installation from before.
	for _, name := range []string{"program", "usr/bin/buketmatik"} {
		write(t, filepath.Join(r.root, name), `#!/bin/sh
case "$1" in
-ping)
	[ -z "$FAKE_OLD" ] || exit 2 # flag provided but not defined
	[ -z "$FAKE_SILENT" ] || exit 1
	echo 1.1.0 http://192.168.1.50:8090
	;;
-version) echo 1.0.1 ;;
esac
`)
	}
	write(t, filepath.Join(r.root, "etc", "init.d", "buketmatik"), "#!/bin/sh\necho \"init $*\" >> \"$FAKELOG\"\n")

	r.fake("id", `echo "${FAKE_UID:-0}"`)
	r.fake("uname", `echo "`+machine+`"`)
	r.fake("sleep", ":")
	r.fake("ip", `echo "    inet 127.0.0.1/8 scope host lo"; echo "    inet 192.168.1.50/24 brd 192.168.1.255 scope global eth0"`)
	for _, c := range commands {
		r.fake(c, fakes[c])
	}
	return r
}

// unpack puts the program in place, as another file than the one before.
// FAKE_FAIL=other: an error all the same, about another package.
// FAKE_KNOWN=old or new: opkg, an old or a current one, knows the version.
const unpack = `[ "${FAKE_FAIL:-other}" = other ] || exit 1
	[ ! -e "$FAKE_ROOT/etc/buketmatik/config.xml" ] || echo "first start with $(cat "$FAKE_ROOT/etc/buketmatik/config.xml")" >> "$FAKELOG"
	mkdir -p "$FAKE_ROOT/etc/buketmatik"
	echo secret > "$FAKE_ROOT/etc/buketmatik/web-password"
	cp "$file" "$FAKE_ROOT/installed"
	cp "$FAKE_ROOT/program" "$FAKE_ROOT/usr/bin/buketmatik.new"
	mv "$FAKE_ROOT/usr/bin/buketmatik.new" "$FAKE_ROOT/usr/bin/buketmatik"
	[ -z "$FAKE_FAIL" ] || exit 1`

// fakes of the package managers and downloaders. FAKE_* variables choose
// their behaviour; installing creates the web password like the service.
var fakes = map[string]string{
	"opkg": `case "$1" in
install)
	for file; do :; done
	case "$FAKE_KNOWN $*" in
	*force-reinstall* | " "*) ;;
	old*) echo "Package enigma2-plugin-extensions-buketmatik (1.1.0) installed in root is up to date."; exit 0 ;;
	*) echo " * opkg_prepare_file_for_install: Refusing to load file '$file' as it matches the installed version of enigma2-plugin-extensions-buketmatik (1.1.0)." >&2; exit 255 ;;
	esac
	` + unpack + `
	;;
esac`,
	"dpkg": `case "$1" in
--print-architecture) echo "$FAKE_DPKG_ARCH" ;;
-i)
	file=$2
	` + unpack + `
	;;
esac`,
	"apt-get": ``,
	"curl": `out= url= insecure=
while [ $# -gt 0 ]; do
	case "$1" in
	-o) out=$2; shift ;;
	-k) insecure=1 ;;
	--retry) shift ;;
	-*) ;;
	*) url=$1 ;;
	esac
	shift
done
case "$FAKE_CURL" in
notls) echo 'curl: (1) Protocol "https" not supported or disabled in libcurl' >&2; exit 1 ;;
cert) [ -n "$insecure" ] || { echo 'curl: (60) SSL certificate problem: unable to get local issuer certificate' >&2; exit 60; } ;;
down) echo 'curl: (6) Could not resolve host: github.com' >&2; exit 6 ;;
esac
file=$FAKE_RELEASE/${url##*/}
[ -f "$file" ] || { echo 'curl: (22) The requested URL returned error: 404' >&2; exit 22; }
cat "$file" > "$out"`,
	"wget": `out= url= insecure=
while [ $# -gt 0 ]; do
	case "$1" in
	-O) out=$2; shift ;;
	--no-check-certificate) insecure=1 ;;
	-*) ;;
	*) url=$1 ;;
	esac
	shift
done
case "$FAKE_WGET" in
notls) echo "wget: not an http or ftp url: $url" >&2; exit 1 ;;
cert) [ -n "$insecure" ] || exit 5 ;;
html) echo '<html>sign in</html>' > "$out"; exit 0 ;;
esac
file=$FAKE_RELEASE/${url##*/}
[ -f "$file" ] || { echo 'wget: server returned error: HTTP/1.1 404 Not Found' >&2; exit 1; }
cat "$file" > "$out"`,
}

func write(t *testing.T, path, content string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}

func (r *receiver) fake(name, body string) {
	write(r.t, filepath.Join(r.bin, name), "#!/bin/sh\necho \"${0##*/} $*\" >> \"$FAKELOG\"\n"+body+"\n")
}

func installer(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("../../installer.sh")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "\r") {
		t.Fatal("installer.sh has CRLF line endings")
	}
	return string(b)
}

// run runs installer.sh on the fake receiver, its paths moved into root and
// its PATH limited to the fakes and the real tools.
func (r *receiver) run(args ...string) (string, []string, error) {
	r.t.Helper()
	text := installer(r.t)
	if !strings.Contains(text, "\n"+systemPath+"\n") {
		r.t.Fatalf("installer.sh no longer sets %s", systemPath)
	}
	text = strings.Replace(text, systemPath, `PATH="`+shPath(r.bin)+":"+shPath(r.tools)+`"`, 1)
	root := shPath(r.root)
	text = strings.NewReplacer("/etc/buketmatik", root+"/etc/buketmatik", "/etc/enigma2", root+"/etc/enigma2", "/etc/init.d", root+"/etc/init.d",
		"/usr/bin/buketmatik", root+"/usr/bin/buketmatik", "/tmp/buketmatik.log", root+"/buketmatik.log").Replace(text)
	script := filepath.Join(r.t.TempDir(), "installer.sh")
	write(r.t, script, text)
	os.WriteFile(r.log, nil, 0o644)
	cmd := exec.Command(r.shell[0], append(append(r.shell[1:], shPath(script)), args...)...)
	cmd.Env = append(os.Environ(), "FAKELOG="+shPath(r.log), "FAKE_ROOT="+root, "FAKE_RELEASE="+shPath(r.release),
		"TMPDIR="+shPath(r.tmp), "BUKETMATIK_VERSION=", "BUKETMATIK_BASE_URL=", "BUKETMATIK_CONFIG=")
	cmd.Env = append(cmd.Env, r.env...)
	out, err := cmd.CombinedOutput()
	calls, _ := os.ReadFile(r.log)
	return string(out), strings.Split(strings.TrimSpace(string(calls)), "\n"), err
}

func (r *receiver) installed() string {
	b, err := os.ReadFile(filepath.Join(r.root, "installed"))
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.TrimSpace(string(b)), "!<arch>\n")
}

func called(calls []string, prefix, suffix string) bool {
	for _, c := range calls {
		if strings.HasPrefix(c, prefix) && strings.HasSuffix(c, suffix) {
			return true
		}
	}
	return false
}

func exists(name string) bool {
	_, err := os.Stat(name)
	return err == nil
}

func (r *receiver) cleanedUp() bool {
	left, _ := os.ReadDir(r.tmp)
	return len(left) == 0
}

func TestSyntax(t *testing.T) {
	installer(t)
	for _, sh := range shells(t) {
		cmd := exec.Command(sh[0], append(sh[1:], "-n", "../../installer.sh")...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%v -n: %v\n%s", sh, err, out)
		}
	}
}

func TestInstallPicksThePackage(t *testing.T) {
	for _, sh := range shells(t) {
		for _, tt := range []struct {
			machine, debArch string
			commands         []string
			want             string
		}{
			{"mips", "", []string{"opkg", "curl", "wget"}, "buketmatik_mipsel.ipk"},
			{"armv7l", "", []string{"opkg", "wget"}, "buketmatik_armv7.ipk"},
			{"armv8l", "", []string{"opkg", "curl"}, "buketmatik_armv7.ipk"},
			{"aarch64", "", []string{"opkg", "curl"}, "buketmatik_aarch64.ipk"},
			{"mips", "mipsel", []string{"dpkg", "apt-get", "curl"}, "buketmatik_mipsel.deb"},
			{"armv7l", "armhf", []string{"dpkg", "wget"}, "buketmatik_armhf.deb"},
			{"aarch64", "arm64", []string{"dpkg", "curl"}, "buketmatik_arm64.deb"},
			// A 64-bit kernel under a 32-bit DreamOS: dpkg decides.
			{"aarch64", "armhf", []string{"dpkg", "curl"}, "buketmatik_armhf.deb"},
		} {
			t.Run(fmt.Sprintf("%s/%s-%s", strings.Join(sh, " "), tt.machine, tt.want), func(t *testing.T) {
				r := newReceiver(t, sh, tt.machine, tt.commands...)
				r.env = []string{"FAKE_DPKG_ARCH=" + tt.debArch}
				out, calls, err := r.run()
				if err != nil {
					t.Fatalf("installer: %v\n%s\n%q", err, out, calls)
				}
				if r.installed() != tt.want {
					t.Fatalf("installed %q, want %s\n%s", r.installed(), tt.want, out)
				}
				downloader := "wget"
				for _, c := range tt.commands {
					if c == "curl" {
						downloader = "curl" // preferred when both are there
					}
				}
				if !called(calls, downloader+" ", "https://github.com/mtanirkan50/buketmatik/releases/latest/download/"+tt.want) {
					t.Errorf("not downloaded with %s from the latest release: %q", downloader, calls)
				}
				if strings.HasSuffix(tt.want, ".ipk") {
					if !called(calls, "opkg update", "") || !called(calls, "opkg install ", "/"+tt.want) || called(calls, "opkg install --force-reinstall", "") {
						t.Errorf("opkg calls: %q", calls)
					}
				} else if !called(calls, "dpkg -i ", "/"+tt.want) || called(calls, "apt-get", "") {
					t.Errorf("dpkg calls: %q", calls)
				}
				for _, want := range []string{"Checksum OK", "http://192.168.1.50:8090\n", "admin\n", "secret\n", "BuketMatik 1.1.0 is installed and running"} {
					if !strings.Contains(out, want) {
						t.Errorf("output lacks %q:\n%s", want, out)
					}
				}
				if !r.cleanedUp() {
					t.Error("temporary download left behind")
				}
			})
		}
	}
}

func TestInstallOptions(t *testing.T) {
	sh := shells(t)[0]
	r := newReceiver(t, sh, "mips", "opkg", "curl")
	r.env = []string{"BUKETMATIK_VERSION=v1.2.3"}
	if out, calls, err := r.run("install"); err != nil || !called(calls, "curl ", "https://github.com/mtanirkan50/buketmatik/releases/download/v1.2.3/buketmatik_mipsel.ipk") {
		t.Errorf("BUKETMATIK_VERSION: %v %q\n%s", err, calls, out)
	}
	r.env = []string{"BUKETMATIK_BASE_URL=http://mirror.example/bm/"}
	if out, calls, err := r.run("update"); err != nil || !called(calls, "curl ", " http://mirror.example/bm/buketmatik_mipsel.ipk") ||
		!called(calls, "curl ", " http://mirror.example/bm/SHA256SUMS") {
		t.Errorf("BUKETMATIK_BASE_URL: %v %q\n%s", err, calls, out)
	}
	if out, _, err := r.run("--help"); err != nil || !strings.Contains(out, "usage:") {
		t.Errorf("--help: %v\n%s", err, out)
	}
	if out, _, err := r.run("bogus"); err == nil || !strings.Contains(out, "usage:") {
		t.Errorf("unknown command: %v\n%s", err, out)
	}
}

func TestOldCertificatesFallBackWithoutVerification(t *testing.T) {
	for _, tt := range []struct {
		tool, env string
	}{{"wget", "FAKE_WGET=cert"}, {"curl", "FAKE_CURL=cert"}} {
		r := newReceiver(t, shells(t)[0], "armv7l", "opkg", tt.tool)
		r.env = []string{tt.env}
		out, calls, err := r.run()
		if err != nil || r.installed() != "buketmatik_armv7.ipk" {
			t.Fatalf("%s: %v\n%s\n%q", tt.tool, err, out, calls)
		}
		insecure := map[string]string{"wget": "wget -q --no-check-certificate ", "curl": "curl -fsSL --retry 2 -k "}[tt.tool]
		if !strings.Contains(out, "could not verify GitHub's certificate") || !called(calls, insecure, "buketmatik_armv7.ipk") {
			t.Errorf("%s: no warned retry without verification: %q\n%s", tt.tool, calls, out)
		}
	}
}

// Old images: busybox wget without TLS cannot reach GitHub at all.
func TestBusyboxWgetWithoutTLSIsExplained(t *testing.T) {
	for _, sh := range shells(t) {
		r := newReceiver(t, sh, "mips", "opkg", "wget")
		r.env = []string{"FAKE_WGET=notls"}
		out, calls, err := r.run()
		if err == nil || r.installed() != "" {
			t.Fatalf("%v: installed without a download: %v\n%s", sh, err, out)
		}
		for _, want := range []string{"cannot open https://", "opkg update && opkg install wget", "opkg install /tmp/buketmatik_mipsel.ipk",
			"https://github.com/mtanirkan50/buketmatik/releases/latest"} {
			if !strings.Contains(out, want) {
				t.Errorf("%v: explanation lacks %q:\n%s", sh, want, out)
			}
		}
		if called(calls, "wget -q --no-check-certificate ", "") {
			t.Errorf("%v: retried a downloader without TLS: %q", sh, calls)
		}
		if !r.cleanedUp() {
			t.Error("temporary folder left behind")
		}
	}
	// curl without TLS, wget with: wget downloads.
	r := newReceiver(t, shells(t)[0], "mips", "opkg", "curl", "wget")
	r.env = []string{"FAKE_CURL=notls"}
	if out, _, err := r.run(); err != nil || r.installed() != "buketmatik_mipsel.ipk" {
		t.Errorf("curl without TLS next to wget: %v\n%s", err, out)
	}
	// DreamOS: the explanation names its tools.
	r = newReceiver(t, shells(t)[0], "armv7l", "dpkg", "wget")
	r.env = []string{"FAKE_WGET=notls", "FAKE_DPKG_ARCH=armhf"}
	if out, _, err := r.run(); err == nil || !strings.Contains(out, "apt-get install wget") || !strings.Contains(out, "dpkg -i /tmp/buketmatik_armhf.deb") {
		t.Errorf("DreamOS without TLS: %v\n%s", err, out)
	}
}

func TestRefusals(t *testing.T) {
	sh := shells(t)[0]
	for _, tt := range []struct {
		name, machine string
		commands      []string
		env           []string
		want          string
	}{
		{"not root", "mips", []string{"opkg", "curl"}, []string{"FAKE_UID=1000"}, "as root"},
		{"PC", "x86_64", []string{"opkg", "curl"}, nil, "x86_64) is not supported"},
		{"old ARM", "armv6l", []string{"opkg", "curl"}, nil, "armv6l) is not supported"},
		{"no package manager", "mips", []string{"curl"}, nil, "neither opkg nor dpkg"},
		{"no downloader", "mips", []string{"opkg"}, nil, "Neither curl nor wget"},
		{"offline", "mips", []string{"opkg", "curl"}, []string{"FAKE_CURL=down"}, "Could not resolve host"},
		{"other dpkg architecture", "aarch64", []string{"dpkg", "curl"}, []string{"FAKE_DPKG_ARCH=powerpc"}, "dpkg architecture powerpc is not supported"},
		{"error page", "mips", []string{"opkg", "wget"}, []string{"FAKE_WGET=html"}, "not a package"},
		{"opkg fails", "mips", []string{"opkg", "curl"}, []string{"FAKE_FAIL=1"}, "opkg could not install"},
		{"service does not answer", "mips", []string{"opkg", "curl"}, []string{"FAKE_SILENT=1"}, "does not answer"},
		{"no settings file", "mips", []string{"opkg", "curl"}, []string{"BUKETMATIK_CONFIG=/nonexistent/config.xml"}, "not a BuketMatik settings file"},
		{"other file as settings", "mips", []string{"opkg", "curl"}, []string{"BUKETMATIK_CONFIG=https://example.com/SHA256SUMS"}, "not a BuketMatik settings file"},
		{"missing release asset", "mips", []string{"opkg", "curl"}, []string{"BUKETMATIK_VERSION=0.0.1-missing", "FAKE_RELEASE=/nonexistent"}, "404"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := newReceiver(t, sh, tt.machine, tt.commands...)
			r.env = tt.env
			out, calls, err := r.run()
			if err == nil || !strings.Contains(out, tt.want) {
				t.Fatalf("error %v, output lacks %q:\n%s\n%q", err, tt.want, out, calls)
			}
			if tt.name != "opkg fails" && tt.name != "service does not answer" && (called(calls, "opkg install", "") || called(calls, "dpkg -i", "")) {
				t.Errorf("installed anyway: %q", calls)
			}
			// Old opkg versions would first remove the version that runs.
			if called(calls, "opkg install --force-reinstall", "") {
				t.Errorf("forced: %q", calls)
			}
		})
	}
}

func TestDamagedDownloadIsRefused(t *testing.T) {
	r := newReceiver(t, shells(t)[0], "mips", "opkg", "curl")
	write(t, filepath.Join(r.release, "buketmatik_mipsel.ipk"), "!<arch>\ntruncated")
	out, calls, err := r.run()
	if err == nil || !strings.Contains(out, "checksum") || called(calls, "opkg install", "") {
		t.Fatalf("damaged package: %v %q\n%s", err, calls, out)
	}
	// A release without SHA256SUMS still installs, with a note.
	os.Remove(filepath.Join(r.release, "SHA256SUMS"))
	out, _, err = r.run()
	if err != nil || !strings.Contains(out, "no SHA256SUMS") || r.installed() != "truncated" {
		t.Fatalf("without SHA256SUMS: %v\n%s", err, out)
	}
}

// The package has no dependencies, so "apt-get -f install" could only do
// something about other packages, even remove them.
func TestDpkgFailureLeavesOtherPackagesAlone(t *testing.T) {
	r := newReceiver(t, shells(t)[0], "aarch64", "dpkg", "apt-get", "curl")
	r.env = []string{"FAKE_DPKG_ARCH=arm64", "FAKE_FAIL=1"}
	out, calls, err := r.run()
	if err == nil || !strings.Contains(out, "dpkg could not install") || called(calls, "apt-get", "") {
		t.Fatalf("%v %q\n%s", err, calls, out)
	}
}

// opkg reports another package's problem, but BuketMatik is installed.
func TestErrorAboutAnotherPackage(t *testing.T) {
	for _, sh := range shells(t) {
		for _, first := range []bool{true, false} {
			r := newReceiver(t, sh, "mips", "opkg", "curl")
			if first {
				os.Remove(filepath.Join(r.root, "usr", "bin", "buketmatik"))
			}
			r.env = []string{"FAKE_FAIL=other"}
			out, calls, err := r.run()
			if err != nil || !strings.Contains(out, "BuketMatik 1.1.0 is installed and running") {
				t.Errorf("%v, first installation %v: %v %q\n%s", sh, first, err, calls, out)
			}
			if hint := strings.Contains(out, "Restart the TV's interface"); hint == first {
				t.Errorf("%v, first installation %v: hint about the TV's interface %v", sh, first, hint)
			}
		}
	}
}

// Python stands in on images whose curl and wget have no TLS or are missing.
func TestPythonDownloads(t *testing.T) {
	r := newReceiver(t, shells(t)[0], "mips", "opkg", "wget")
	r.fake("python3", `cat > /dev/null; cat "$FAKE_RELEASE/${2##*/}" > "$3"`)
	r.env = []string{"FAKE_WGET=notls"}
	out, calls, err := r.run()
	if err != nil || r.installed() != "buketmatik_mipsel.ipk" || !called(calls, "python3 - https://github.com/", "buketmatik_mipsel.ipk ") {
		t.Fatalf("%v %q\n%s", err, calls, out)
	}
	if !strings.Contains(out, "Checksum OK") {
		t.Errorf("not checked:\n%s", out)
	}
}

// The real Python code against a server, with every Python here.
func TestPythonDownloadCode(t *testing.T) {
	text := installer(t)
	start := strings.Index(text, "<<'PYTHON'\n")
	end := strings.Index(text, "\nPYTHON\n")
	if start < 0 || end < start {
		t.Fatal("no Python code in installer.sh")
	}
	srv := httptest.NewServer(http.FileServer(http.Dir("testdata")))
	defer srv.Close()
	tried := false
	for _, python := range []string{"python3", "python", "python2"} {
		if err := exec.Command(python, "-c", "import ssl").Run(); err != nil {
			continue // none, or the Windows store's placeholder
		}
		tried = true
		file := filepath.Join(t.TempDir(), "out")
		for _, insecure := range []string{"", "insecure"} {
			cmd := exec.Command(python, "-", srv.URL+"/hello.txt", file, insecure)
			cmd.Stdin = strings.NewReader(text[start+len("<<'PYTHON'\n") : end+1])
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("%s %q: %v\n%s", python, insecure, err, out)
			}
			if b, _ := os.ReadFile(file); string(b) != "hello\n" {
				t.Errorf("%s %q: got %q", python, insecure, b)
			}
		}
	}
	if !tried {
		t.Skip("no Python")
	}
}

// A settings file is in place, readable for root only, before the service
// starts for the first time. In an update the old service never sees it.
func TestSettingsFile(t *testing.T) {
	for _, sh := range shells(t) {
		r := newReceiver(t, sh, "mips", "opkg", "curl")
		os.Remove(filepath.Join(r.root, "usr", "bin", "buketmatik"))
		file := filepath.Join(t.TempDir(), "my config.xml")
		write(t, file, "<config><language>tr</language></config>\n")
		out, calls, err := r.run("--config", shPath(file))
		kept := filepath.Join(r.root, "etc", "buketmatik", "config.xml")
		if b, _ := os.ReadFile(kept); err != nil || !strings.Contains(string(b), "<language>tr") {
			t.Fatalf("%v: %v %q\n%s", sh, err, b, out)
		}
		if !called(calls, "first start with", "<language>tr</language></config>") || called(calls, "init ", "") {
			t.Errorf("%v: first installation: %q", sh, calls)
		}
		if st, _ := os.Stat(kept); runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
			t.Errorf("mode %v", st.Mode())
		}
		// An address, and the file that was there is kept.
		write(t, filepath.Join(r.release, "mine.xml"), "<config><language>de</language></config>\n")
		out, calls, err = r.run("install", "--config=https://example.com/mine.xml")
		if err != nil {
			t.Fatalf("%v: %v\n%s", sh, err, out)
		}
		if called(calls, "first start with", "<language>de</language></config>") || !called(calls, "init restart", "") {
			t.Errorf("%v: update: %q", sh, calls)
		}
		now, _ := os.ReadFile(kept)
		old, _ := os.ReadFile(kept + ".old")
		if !strings.Contains(string(now), "<language>de") || !strings.Contains(string(old), "<language>tr") {
			t.Errorf("%v: now %q, before %q", sh, now, old)
		}
	}
}

func TestReport(t *testing.T) {
	sh := shells(t)[0]
	// The own password is not printed; the texts follow the TV's language.
	r := newReceiver(t, sh, "mips", "opkg", "curl")
	write(t, filepath.Join(r.root, "etc", "buketmatik", "web-password.own"), "")
	write(t, filepath.Join(r.root, "etc", "enigma2", "settings"), "config.osd.language=tr_TR\n")
	out, _, err := r.run()
	if err != nil || strings.Contains(out, "secret") || !strings.Contains(out, "sizin belirlediğiniz") || !strings.Contains(out, "http://192.168.1.50:8090") {
		t.Errorf("%v\n%s", err, out)
	}
	// Release 1.0.1 has no -ping.
	r = newReceiver(t, sh, "mips", "opkg", "curl")
	r.env = []string{"FAKE_OLD=1", "BUKETMATIK_VERSION=1.0.1"}
	out, calls, err := r.run()
	if err != nil || !strings.Contains(out, "BuketMatik 1.0.1 is installed") || !strings.Contains(out, "http://192.168.1.50:8088") {
		t.Errorf("%v\n%s", err, out)
	}
	if !called(calls, "opkg install --force-downgrade ", ".ipk") {
		t.Errorf("an older version on request: %q", calls)
	}
	// The release that is installed already: put in place once more.
	for _, opkg := range []string{"old", "new"} {
		r.env = []string{"FAKE_KNOWN=" + opkg}
		os.Remove(filepath.Join(r.root, "installed"))
		out, calls, err = r.run()
		if err != nil || r.installed() == "" || !called(calls, "opkg install --force-reinstall ", ".ipk") ||
			!strings.Contains(out, "installed already") || strings.Contains(out, "Refusing") {
			t.Errorf("the same version again, %s opkg: %v %q\n%s", opkg, err, calls, out)
		}
	}
}

func TestUninstall(t *testing.T) {
	for _, sh := range shells(t) {
		r := newReceiver(t, sh, "mips", "opkg")
		out, calls, err := r.run("uninstall")
		if err != nil || !called(calls, "opkg remove enigma2-plugin-extensions-buketmatik", "") || !strings.Contains(out, "removed") {
			t.Errorf("%v opkg: %v %q\n%s", sh, err, calls, out)
		}
		r = newReceiver(t, sh, "armv7l", "dpkg")
		out, calls, err = r.run("remove")
		if err != nil || !called(calls, "dpkg -r enigma2-plugin-extensions-buketmatik", "") {
			t.Errorf("%v dpkg: %v %q\n%s", sh, err, calls, out)
		}
		data := filepath.Join(r.root, "etc", "buketmatik")
		write(t, filepath.Join(data, "state.json"), "{}")
		if r.run("uninstall"); !exists(data) {
			t.Error("the settings are gone")
		}
		if out, calls, err = r.run("uninstall", "--purge"); err != nil || exists(data) || !called(calls, "dpkg -P ", "buketmatik") {
			t.Errorf("%v purge: %v %q\n%s", sh, err, calls, out)
		}
	}
}
