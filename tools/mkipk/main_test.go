package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/md5"
	"debug/elf"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func elfFixture(machine elf.Machine, class elf.Class, order elf.Data, dynamic bool) []byte {
	data := make([]byte, 128)
	copy(data, "\x7fELF")
	data[elf.EI_CLASS] = byte(class)
	data[elf.EI_DATA] = byte(order)
	data[elf.EI_VERSION] = byte(elf.EV_CURRENT)
	var endian binary.ByteOrder = binary.LittleEndian
	if order == elf.ELFDATA2MSB {
		endian = binary.BigEndian
	}
	endian.PutUint16(data[16:], uint16(elf.ET_EXEC))
	endian.PutUint16(data[18:], uint16(machine))
	endian.PutUint32(data[20:], uint32(elf.EV_CURRENT))
	if class == elf.ELFCLASS64 {
		endian.PutUint16(data[52:], 64)
		endian.PutUint16(data[54:], 56)
		endian.PutUint16(data[58:], 64)
		if dynamic {
			endian.PutUint64(data[32:], 64)
			endian.PutUint16(data[56:], 1)
			endian.PutUint32(data[64:], uint32(elf.PT_INTERP))
		}
	} else {
		endian.PutUint16(data[40:], 52)
		endian.PutUint16(data[42:], 32)
		endian.PutUint16(data[46:], 40)
		if dynamic {
			endian.PutUint32(data[28:], 52)
			endian.PutUint16(data[44:], 1)
			endian.PutUint32(data[52:], uint32(elf.PT_INTERP))
		}
	}
	return data
}

func cpu(t *testing.T, name string) CPU {
	t.Helper()
	c, err := LookupCPU(name)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// staticBinary is what the Makefile builds for each CPU.
func staticBinary(c CPU) []byte {
	return elfFixture(c.Machine, c.Class, elf.ELFDATA2LSB, false)
}

func TestLookupCPU(t *testing.T) {
	for name, want := range map[string]string{"mipsel": "mipsel", "armv7": "armv7", "armhf": "armv7", "aarch64": "aarch64", "arm64": "aarch64"} {
		if c, err := LookupCPU(name); err != nil || c.Name != want {
			t.Errorf("LookupCPU(%q) = %v, %v; want %s", name, c.Name, err, want)
		}
	}
	for _, name := range []string{"", "all", "vuzero4k", "mips", "armv7\nDepends: injected"} {
		if _, err := LookupCPU(name); err == nil {
			t.Errorf("LookupCPU(%q) accepted", name)
		}
	}
}

func TestValidateBinary(t *testing.T) {
	tests := []struct {
		name    string
		cpu     string
		binary  []byte
		wantErr string
	}{
		{"MIPS", "mipsel", elfFixture(elf.EM_MIPS, elf.ELFCLASS32, elf.ELFDATA2LSB, false), ""},
		{"ARMv7", "armv7", elfFixture(elf.EM_ARM, elf.ELFCLASS32, elf.ELFDATA2LSB, false), ""},
		{"ARM64", "aarch64", elfFixture(elf.EM_AARCH64, elf.ELFCLASS64, elf.ELFDATA2LSB, false), ""},
		{"MIPS in ARM package", "armv7", elfFixture(elf.EM_MIPS, elf.ELFCLASS32, elf.ELFDATA2LSB, false), "EM_ARM"},
		{"ARM in MIPS package", "mipsel", elfFixture(elf.EM_ARM, elf.ELFCLASS32, elf.ELFDATA2LSB, false), "EM_MIPS"},
		{"ARM64 in ARMv7 package", "armv7", elfFixture(elf.EM_AARCH64, elf.ELFCLASS64, elf.ELFDATA2LSB, false), "32-bit"},
		{"ARMv7 in ARM64 package", "aarch64", elfFixture(elf.EM_ARM, elf.ELFCLASS32, elf.ELFDATA2LSB, false), "64-bit"},
		{"big endian MIPS", "mipsel", elfFixture(elf.EM_MIPS, elf.ELFCLASS32, elf.ELFDATA2MSB, false), "little-endian"},
		{"big endian ARM", "armv7", elfFixture(elf.EM_ARM, elf.ELFCLASS32, elf.ELFDATA2MSB, false), "little-endian"},
		{"dynamic ARM", "armv7", elfFixture(elf.EM_ARM, elf.ELFCLASS32, elf.ELFDATA2LSB, true), "static"},
		{"dynamic ARM64", "aarch64", elfFixture(elf.EM_AARCH64, elf.ELFCLASS64, elf.ELFDATA2LSB, true), "static"},
		{"dynamic MIPS", "mipsel", elfFixture(elf.EM_MIPS, elf.ELFCLASS32, elf.ELFDATA2LSB, true), "static"},
		{"not ELF", "armv7", []byte("not an executable"), "ELF"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateBinary(tt.binary, cpu(t, tt.cpu))
			if tt.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %v; want it to contain %q", err, tt.wantErr)
			}
		})
	}
	if err := validateBinary(staticBinary(CPUs[0]), CPU{}); err == nil {
		t.Fatal("unknown CPU accepted")
	}
}

func TestPackageFile(t *testing.T) {
	var got []string
	for _, format := range []string{"ipk", "deb"} {
		for _, c := range CPUs {
			got = append(got, PackageFile(format, c))
		}
	}
	want := "buketmatik_mipsel.ipk buketmatik_armv7.ipk buketmatik_aarch64.ipk buketmatik_mipsel.deb buketmatik_armhf.deb buketmatik_arm64.deb"
	if strings.Join(got, " ") != want {
		t.Fatalf("release assets %v, want %s (installer.sh downloads these names)", got, want)
	}
}

// opkg packages say Architecture: all, which every image accepts whatever
// it calls its CPU, and pull the players and the guide importer from the
// receiver's feed; DreamOS packages name their Debian architecture.
func TestControlFile(t *testing.T) {
	for _, c := range CPUs {
		ipk := controlFile("ipk", "1.0.0", c, 1)
		for _, want := range []string{
			"Package: enigma2-plugin-extensions-buketmatik\n", "Version: 1.0.0\n", "Architecture: all\n",
			"Recommends: enigma2-plugin-systemplugins-serviceapp, enigma2-plugin-extensions-epgimport\n",
			"Replaces: dreaminator, buketmatik\n", "Conflicts: dreaminator, buketmatik\n", "\nDescription: ",
		} {
			if !strings.Contains(ipk, want) {
				t.Errorf("%s ipk control lacks %q:\n%s", c.Name, want, ipk)
			}
		}
		deb := controlFile("deb", "1.0.0", c, 12345)
		for _, want := range []string{
			"Package: enigma2-plugin-extensions-buketmatik\n", "Architecture: " + c.Deb + "\n", "Maintainer: ",
			"Section: ", "Priority: optional\n", "Installed-Size: 12345\n", "Replaces: dreaminator, buketmatik\n",
			"Conflicts: dreaminator, buketmatik\n", "\nDescription: ",
		} {
			if !strings.Contains(deb, want) {
				t.Errorf("%s deb control lacks %q:\n%s", c.Name, want, deb)
			}
		}
		for name, control := range map[string]string{"ipk": ipk, "deb": deb} {
			if strings.Contains(control, "Depends:") {
				t.Errorf("a hard dependency would fail the install without the feed:\n%s", control)
			}
			if !strings.HasSuffix(control, "\n") || strings.Contains(control, "\n\n") {
				t.Errorf("%s control must be one block ending in a newline:\n%q", name, control)
			}
			// Continuation lines start with a space; every other line is a field.
			for _, line := range strings.Split(strings.TrimSuffix(control, "\n"), "\n") {
				if !strings.HasPrefix(line, " ") && !strings.Contains(line, ": ") {
					t.Errorf("%s control line %q is not a field", name, line)
				}
			}
		}
		if strings.Contains(deb, "Recommends") {
			t.Errorf("DreamOS feeds name their plugins differently:\n%s", deb)
		}
	}
}

// fixture writes the inputs of a package build into a temporary folder,
// with the repository's real init script, unit, plugin and notices.
func fixture(t *testing.T, c CPU) Options {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "buketmatik")
	if err := os.WriteFile(bin, staticBinary(c), 0o755); err != nil {
		t.Fatal(err)
	}
	return Options{Format: "ipk", CPU: c, Version: "1.0.0", Binary: bin,
		InitScript: "../../packaging/buketmatik.init", SystemdUnit: "../../packaging/buketmatik.service",
		PluginDir: "../../plugin", ConfigExample: "../../packaging/config.xml.example",
		Notices: []string{"../../LICENSE", "../../THIRD_PARTY_NOTICES.md"}}
}

type archiveFile struct {
	mode int64
	dir  bool
	data []byte
}

// unpack reads an ipk/deb: the ar members in order and the files of both tars.
func unpack(t *testing.T, pkg []byte) (members []string, control, data map[string]archiveFile, dataOrder []string) {
	t.Helper()
	if !bytes.HasPrefix(pkg, []byte("!<arch>\n")) {
		t.Fatal("not an ar archive")
	}
	raw := map[string][]byte{}
	for off := 8; off < len(pkg); {
		hdr := pkg[off : off+60]
		if string(hdr[58:60]) != "`\n" {
			t.Fatalf("bad ar header at %d", off)
		}
		name := strings.TrimRight(string(hdr[:16]), " /")
		size, err := strconv.Atoi(strings.TrimSpace(string(hdr[48:58])))
		if err != nil {
			t.Fatal(err)
		}
		off += 60
		members = append(members, name)
		raw[name] = pkg[off : off+size]
		off += size + size%2
	}
	if string(raw["debian-binary"]) != "2.0\n" {
		t.Fatalf("debian-binary %q", raw["debian-binary"])
	}
	read := func(b []byte, order *[]string) map[string]archiveFile {
		gz, err := gzip.NewReader(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		tr := tar.NewReader(gz)
		files := map[string]archiveFile{}
		for {
			h, err := tr.Next()
			if err == io.EOF {
				return files
			}
			if err != nil {
				t.Fatal(err)
			}
			if h.Uid != 0 || h.Gid != 0 || h.Uname != "root" {
				t.Errorf("%s is not owned by root", h.Name)
			}
			content, _ := io.ReadAll(tr)
			files[h.Name] = archiveFile{mode: h.Mode, dir: h.Typeflag == tar.TypeDir, data: content}
			if order != nil {
				*order = append(*order, h.Name)
			}
		}
	}
	return members, read(raw["control.tar.gz"], nil), read(raw["data.tar.gz"], &dataOrder), dataOrder
}

func TestBuildPackages(t *testing.T) {
	plugin, err := pluginEntries("../../plugin/BuketMatik", extensionsDest+"BuketMatik/")
	if err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"ipk", "deb"} {
		for _, c := range CPUs {
			t.Run(format+"/"+c.Name, func(t *testing.T) {
				o := fixture(t, c)
				o.Format = format
				pkg, err := Build(o)
				if err != nil {
					t.Fatal(err)
				}
				members, control, data, order := unpack(t, pkg)
				if strings.Join(members, " ") != "debian-binary control.tar.gz data.tar.gz" {
					t.Fatalf("ar members %v", members)
				}
				ctl := string(control["./control"].data)
				if ctl != controlFile(format, "1.0.0", c, installedKB(data)) {
					t.Errorf("control:\n%s", ctl)
				}
				for _, name := range []string{"./postinst", "./prerm", "./postrm"} {
					s := control[name]
					if s.mode != 0o755 || !strings.HasPrefix(string(s.data), "#!/bin/sh\n[ -n \"$D\" ] && exit 0\n") {
						t.Errorf("%s: mode %o, must start with the offline-build guard:\n%s", name, s.mode, s.data)
					}
				}

				if got := data["./usr/bin/buketmatik"]; got.mode != 0o755 || !bytes.Equal(got.data, staticBinary(c)) {
					t.Errorf("binary mode %o, %d bytes", got.mode, len(got.data))
				}
				initScript, _ := os.ReadFile("../../packaging/buketmatik.init")
				if got := data["./etc/init.d/buketmatik"]; got.mode != 0o755 || !bytes.Equal(got.data, initScript) {
					t.Error("init script missing or changed (both formats keep it)")
				}
				unit, hasUnit := data["./lib/systemd/system/buketmatik.service"]
				if hasUnit != (format == "deb") {
					t.Errorf("systemd unit in %s: %v", format, hasUnit)
				}
				if hasUnit && (unit.mode != 0o644 || !strings.Contains(string(unit.data), "ExecStart=/usr/bin/buketmatik -listen :8088 -data /etc/buketmatik -log /tmp/buketmatik.log\n")) {
					t.Errorf("unit %o:\n%s", unit.mode, unit.data)
				}
				for _, name := range []string{"./etc/buketmatik/config.xml.example", "./usr/share/doc/buketmatik/LICENSE", "./usr/share/doc/buketmatik/THIRD_PARTY_NOTICES.md",
					extensionsDest + "BuketMatik/plugin.py", extensionsDest + "BuketMatik/reload_watch.py", extensionsDest + "BuketMatikEPG/plugin.py"} {
					if f, ok := data[name]; !ok || f.dir || f.mode != 0o644 {
						t.Errorf("%s missing or not a plain file", name)
					}
				}
				for _, e := range plugin {
					if f := data[e.name]; e.data != nil && !bytes.Equal(f.data, e.data) {
						t.Errorf("stale plugin file %s", e.name)
					}
				}
				// Old opkg builds do not create missing parents while
				// unpacking: every folder comes before what it holds.
				seen := map[string]bool{}
				for _, name := range order {
					if strings.HasSuffix(name, ".pyc") || strings.Contains(name, "__pycache__") {
						t.Errorf("compiled leftover %s", name)
					}
					if name != "./" {
						parent := name[:strings.LastIndex(strings.TrimSuffix(name, "/"), "/")+1]
						if !seen[parent] {
							t.Errorf("%s comes before its folder %s", name, parent)
						}
					}
					seen[name] = true
				}

				sums, hasSums := control["./md5sums"]
				if hasSums != (format == "deb") {
					t.Errorf("md5sums in %s: %v", format, hasSums)
				}
				if hasSums {
					lines := strings.Split(strings.TrimSuffix(string(sums.data), "\n"), "\n")
					files := 0
					for name, f := range data {
						if f.dir {
							continue
						}
						files++
						want := fmt.Sprintf("%x  %s", md5.Sum(f.data), strings.TrimPrefix(name, "./"))
						if !strings.Contains(string(sums.data), want+"\n") {
							t.Errorf("md5sums lacks %q", want)
						}
					}
					if len(lines) != files {
						t.Errorf("md5sums lists %d files, the package has %d", len(lines), files)
					}
				}
			})
		}
	}
}

func installedKB(data map[string]archiveFile) int64 {
	var size int64
	for _, f := range data {
		size += int64(len(f.data))
	}
	return (size + 1023) / 1024
}

func TestBuildRefuses(t *testing.T) {
	c := cpu(t, "armv7")
	for name, change := range map[string]func(o *Options){
		"unknown format":      func(o *Options) { o.Format = "rpm" },
		"version injection":   func(o *Options) { o.Version = "1.0\nDepends: injected" },
		"empty version":       func(o *Options) { o.Version = "" },
		"tag as version":      func(o *Options) { o.Version = "v1.0.0" },
		"binary of other CPU": func(o *Options) { o.CPU = cpu(t, "aarch64") },
		"missing binary":      func(o *Options) { o.Binary += ".missing" },
		"CRLF init script": func(o *Options) {
			crlf := filepath.Join(t.TempDir(), "init")
			os.WriteFile(crlf, []byte("#!/bin/sh\r\nexit 0\r\n"), 0o755)
			o.InitScript = crlf
		},
		"CRLF systemd unit": func(o *Options) {
			crlf := filepath.Join(t.TempDir(), "unit")
			os.WriteFile(crlf, []byte("[Unit]\r\n"), 0o644)
			o.Format, o.SystemdUnit = "deb", crlf
		},
	} {
		t.Run(name, func(t *testing.T) {
			o := fixture(t, c)
			change(&o)
			if _, err := Build(o); err == nil {
				t.Fatal("built anyway")
			}
		})
	}
}

func TestReproducibleWithSourceDateEpoch(t *testing.T) {
	t.Setenv("SOURCE_DATE_EPOCH", "1767225600")
	o := fixture(t, cpu(t, "mipsel"))
	a, err := Build(o)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Build(o)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, b) {
		t.Fatal("two builds of the same sources differ")
	}
}

func TestReceiverBuildsStaySeparate(t *testing.T) {
	for _, target := range []struct {
		name, env, output, pack, cpu string
	}{
		{"ipk-mipsel", "GOOS=linux GOARCH=mipsle GOMIPS=softfloat CGO_ENABLED=0", "dist/mipsel/buketmatik", "dist/buketmatik_mipsel.ipk", "-format ipk -cpu mipsel"},
		{"ipk-armv7", "GOOS=linux GOARCH=arm GOARM=7 CGO_ENABLED=0", "dist/armv7/buketmatik", "dist/buketmatik_armv7.ipk", "-format ipk -cpu armv7"},
		{"ipk-aarch64", "GOOS=linux GOARCH=arm64 CGO_ENABLED=0", "dist/aarch64/buketmatik", "dist/buketmatik_aarch64.ipk", "-format ipk -cpu aarch64"},
		{"deb-mipsel", "GOOS=linux GOARCH=mipsle GOMIPS=softfloat CGO_ENABLED=0", "dist/mipsel/buketmatik", "dist/buketmatik_mipsel.deb", "-format deb -cpu mipsel"},
		{"deb-armhf", "GOOS=linux GOARCH=arm GOARM=7 CGO_ENABLED=0", "dist/armv7/buketmatik", "dist/buketmatik_armhf.deb", "-format deb -cpu armv7"},
		{"deb-arm64", "GOOS=linux GOARCH=arm64 CGO_ENABLED=0", "dist/aarch64/buketmatik", "dist/buketmatik_arm64.deb", "-format deb -cpu aarch64"},
	} {
		t.Run(target.name, func(t *testing.T) {
			cmd := exec.Command("make", "-n", "SIM_ARCH=arm64", "VERSION=1.2.3", target.name)
			cmd.Dir = "../.."
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("make: %v\n%s", err, out)
			}
			for _, want := range []string{target.env + " go build -trimpath", `-ldflags "-s -w -X main.version=1.2.3"`,
				"-o " + target.output + " ./cmd/buketmatik", target.cpu + " -version 1.2.3 -binary " + target.output, "-out " + target.pack} {
				if !strings.Contains(string(out), want) {
					t.Errorf("build commands lack %q:\n%s", want, out)
				}
			}
		})
	}
}

// ---- maintainer scripts, run with fake receiver commands ----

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
	bin  string
	log  string
}

func newSandbox(t *testing.T, machine string) *sandbox {
	t.Helper()
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	dir := t.TempDir()
	s := &sandbox{t: t, root: filepath.Join(dir, "root"), bin: filepath.Join(dir, "bin"), log: filepath.Join(dir, "calls")}
	for _, d := range []string{s.bin, "etc/init.d", "etc/buketmatik", "etc/rc3.d"} {
		if !filepath.IsAbs(d) {
			d = filepath.Join(s.root, d)
		}
		os.MkdirAll(d, 0o755)
	}
	os.WriteFile(s.log, nil, 0o644)
	// Everything with an effect outside the sandbox is a fake that notes its call.
	for _, name := range []string{"update-rc.d", "systemctl", "killall", "start-stop-daemon", "ifconfig"} {
		s.fake(name, "")
	}
	s.fake("pidof", "exit 1")
	s.fake("uname", "echo "+machine)
	s.fake("ip", `echo "    inet 127.0.0.1/8 scope host lo"; echo "    inet 192.168.1.50/24 brd 192.168.1.255 scope global eth0"`)
	s.file("etc/init.d/buketmatik", 0o755, "#!/bin/sh\necho \"buketmatik-init $*\" >> \"$FAKELOG\"\n")
	s.file("etc/buketmatik/config.xml.example", 0o644, "new example")
	return s
}

func (s *sandbox) fake(name, body string) {
	os.WriteFile(filepath.Join(s.bin, name), []byte("#!/bin/sh\necho \"${0##*/} $*\" >> \"$FAKELOG\"\n"+body+"\n"), 0o755)
}

func (s *sandbox) file(name string, mode os.FileMode, content string) {
	p := filepath.Join(s.root, filepath.FromSlash(name))
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(content), mode); err != nil {
		s.t.Fatal(err)
	}
}

func (s *sandbox) read(name string) string {
	b, err := os.ReadFile(filepath.Join(s.root, filepath.FromSlash(name)))
	if err != nil {
		return "<missing>"
	}
	return string(b)
}

// run runs a script with the receiver's absolute paths moved into the
// sandbox and the fakes first in its PATH.
func (s *sandbox) run(text string, env []string, args ...string) (string, []string, error) {
	s.t.Helper()
	root := shPath(s.root)
	text = strings.NewReplacer("/etc/", root+"/etc/", "/run/systemd/", root+"/run/systemd/", "/lib/systemd/", root+"/lib/systemd/").Replace(text)
	text = strings.Replace(text, "\nPATH=", "\nPATH="+shPath(s.bin)+":", 1)
	file := filepath.Join(s.t.TempDir(), "script")
	os.WriteFile(file, []byte(text), 0o755)
	os.WriteFile(s.log, nil, 0o644)
	cmd := exec.Command("sh", append([]string{shPath(file)}, args...)...)
	cmd.Env = append(append(os.Environ(), "FAKELOG="+shPath(s.log), "D="), env...)
	out, err := cmd.CombinedOutput()
	calls, _ := os.ReadFile(s.log)
	return string(out), strings.Split(strings.TrimSpace(string(calls)), "\n"), err
}

func scriptText(t *testing.T, format, cpuName, name string) string {
	t.Helper()
	for _, s := range maintainerScripts(format, cpu(t, cpuName)) {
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
			for _, s := range maintainerScripts(format, c) {
				file := filepath.Join(dir, format+"-"+c.Name+"-"+s.name)
				os.WriteFile(file, []byte(s.text), 0o755)
				if out, err := exec.Command("sh", "-n", shPath(file)).CombinedOutput(); err != nil {
					t.Errorf("%s %s %s: %v\n%s", format, c.Name, s.name, err, out)
				}
				if strings.Contains(s.text, "\r") || strings.Contains(s.text, "@") {
					t.Errorf("%s %s %s: CR or an unreplaced placeholder", format, c.Name, s.name)
				}
			}
		}
	}
	if out, err := exec.Command("sh", "-n", "../../packaging/buketmatik.init").CombinedOutput(); err != nil {
		t.Errorf("init script: %v\n%s", err, out)
	}
}

func TestPostinstStartsTheServiceAndTakesOverDreaminator(t *testing.T) {
	s := newSandbox(t, "mips")
	s.file("etc/init.d/dreaminator", 0o755, "#!/bin/sh\necho \"dreaminator-init $*\" >> \"$FAKELOG\"\n")
	s.file("etc/rc3.d/S95dreaminator", 0o644, "")
	s.file("etc/dreaminator/state.json", 0o644, `{"sources":[]}`)
	s.file("etc/dreaminator/web-password", 0o600, "oldpass")
	s.file("etc/dreaminator/channels/s1.json", 0o644, "[]")
	s.file("etc/dreaminator/config.xml.example", 0o644, "old example")
	out, calls, err := s.run(scriptText(t, "ipk", "mipsel", "postinst"), nil, "configure")
	if err != nil {
		t.Fatalf("postinst: %v\n%s", err, out)
	}
	for _, want := range []string{"dreaminator-init stop", "killall dreaminator", "update-rc.d -f dreaminator remove",
		"update-rc.d buketmatik defaults 95", "buketmatik-init restart"} {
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
		"etc/dreaminator/state.json": `{"sources":[]}`,
	} {
		if got := s.read(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if s.read("etc/rc3.d/S95dreaminator") != "<missing>" {
		t.Error("the old service still starts at boot")
	}
	if !strings.Contains(out, "http://192.168.1.50:8088") || !strings.Contains(out, "/etc/buketmatik/web-password") {
		t.Errorf("no address or password hint:\n%s", out)
	}

	// Once BuketMatik has its own settings they are never overwritten.
	s.file("etc/buketmatik/web-password", 0o600, "newpass")
	s.file("etc/dreaminator/web-password", 0o600, "older")
	os.Remove(filepath.Join(s.root, "etc", "buketmatik", "channels", "s1.json"))
	if out, _, err := s.run(scriptText(t, "ipk", "mipsel", "postinst"), nil, "configure"); err != nil {
		t.Fatalf("postinst: %v\n%s", err, out)
	}
	if s.read("etc/buketmatik/web-password") != "newpass" || s.read("etc/buketmatik/channels/s1.json") != "<missing>" {
		t.Error("settings taken over again")
	}
}

func TestPostinstRefusesAnotherCPU(t *testing.T) {
	for _, tt := range []struct{ cpu, machine string }{{"mipsel", "armv7l"}, {"armv7", "mips"}, {"aarch64", "armv7l"}, {"aarch64", "mips"}} {
		s := newSandbox(t, tt.machine)
		out, calls, err := s.run(scriptText(t, "ipk", tt.cpu, "postinst"), nil, "configure")
		if err == nil || !strings.Contains(out, "built for "+tt.cpu) {
			t.Errorf("%s package on %s: %v\n%s", tt.cpu, tt.machine, err, out)
		}
		if hasCall(calls, "buketmatik-init restart") {
			t.Errorf("%s package started on %s", tt.cpu, tt.machine)
		}
	}
	// 64-bit ARM kernels run 32-bit ARM programs.
	for _, machine := range []string{"armv7l", "armv8l", "aarch64"} {
		s := newSandbox(t, machine)
		if out, _, err := s.run(scriptText(t, "ipk", "armv7", "postinst"), nil, "configure"); err != nil {
			t.Errorf("armv7 package on %s: %v\n%s", machine, err, out)
		}
	}
}

// An image built offline runs the scripts with $D set to its root: they
// must leave the build machine alone.
func TestScriptsDoNothingInOfflineImageBuilds(t *testing.T) {
	s := newSandbox(t, "x86_64")
	for _, format := range []string{"ipk", "deb"} {
		for _, name := range []string{"postinst", "prerm", "postrm"} {
			out, calls, err := s.run(scriptText(t, format, "armv7", name), []string{"D=/build/image"}, "configure")
			if err != nil || strings.Join(calls, "") != "" || out != "" {
				t.Errorf("%s %s with $D: %v %q %q", format, name, err, calls, out)
			}
		}
	}
}

func TestDebScriptsUseSystemd(t *testing.T) {
	s := newSandbox(t, "aarch64")
	os.MkdirAll(filepath.Join(s.root, "run", "systemd", "system"), 0o755)
	out, calls, err := s.run(scriptText(t, "deb", "aarch64", "postinst"), nil, "configure")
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
	_, calls, _ = s.run(scriptText(t, "deb", "aarch64", "prerm"), nil, "upgrade", "1.0.1")
	if !hasCall(calls, "systemctl stop buketmatik.service") || hasCall(calls, "systemctl disable buketmatik.service") {
		t.Errorf("prerm upgrade: %q", calls)
	}
	_, calls, _ = s.run(scriptText(t, "deb", "aarch64", "prerm"), nil, "remove")
	if !hasCall(calls, "systemctl stop buketmatik.service") || !hasCall(calls, "systemctl disable buketmatik.service") {
		t.Errorf("prerm remove: %q", calls)
	}
	_, calls, _ = s.run(scriptText(t, "deb", "aarch64", "postrm"), nil, "remove")
	if !hasCall(calls, "systemctl daemon-reload") {
		t.Errorf("postrm remove: %q", calls)
	}
	_, calls, _ = s.run(scriptText(t, "deb", "aarch64", "postrm"), nil, "upgrade", "1.0.1")
	if strings.Join(calls, "") != "" {
		t.Errorf("postrm upgrade: %q", calls)
	}
}

// Without systemd (a DreamOS-like image on sysvinit) the .deb falls back
// to the init script like the opkg package.
func TestDebScriptsWithoutSystemd(t *testing.T) {
	s := newSandbox(t, "armv7l")
	out, calls, err := s.run(scriptText(t, "deb", "armv7", "postinst"), nil, "configure")
	if err != nil {
		t.Fatalf("postinst: %v\n%s", err, out)
	}
	if !hasCall(calls, "update-rc.d buketmatik defaults 95") || !hasCall(calls, "buketmatik-init restart") || hasCall(calls, "systemctl restart buketmatik.service") {
		t.Errorf("postinst: %q", calls)
	}
	_, calls, _ = s.run(scriptText(t, "deb", "armv7", "prerm"), nil, "remove")
	if !hasCall(calls, "buketmatik-init stop") {
		t.Errorf("prerm: %q", calls)
	}
	_, calls, _ = s.run(scriptText(t, "deb", "armv7", "postrm"), nil, "purge")
	if !hasCall(calls, "update-rc.d -f buketmatik remove") {
		t.Errorf("postrm: %q", calls)
	}
}

func TestIpkRemoveScripts(t *testing.T) {
	s := newSandbox(t, "mips")
	_, calls, _ := s.run(scriptText(t, "ipk", "mipsel", "prerm"), nil, "remove")
	if !hasCall(calls, "buketmatik-init stop") {
		t.Errorf("prerm: %q", calls)
	}
	_, calls, _ = s.run(scriptText(t, "ipk", "mipsel", "postrm"), nil, "remove")
	if !hasCall(calls, "update-rc.d -f buketmatik remove") {
		t.Errorf("postrm: %q", calls)
	}
	_, calls, _ = s.run(scriptText(t, "ipk", "mipsel", "postrm"), nil)
	if !hasCall(calls, "update-rc.d -f buketmatik remove") {
		t.Errorf("postrm without argument (old opkg): %q", calls)
	}
}

// On systemd the init script only forwards, so the plugin's restart button
// does not start a second service next to the one systemd runs.
func TestInitScriptForwardsToSystemd(t *testing.T) {
	initScript, err := os.ReadFile("../../packaging/buketmatik.init")
	if err != nil {
		t.Fatal(err)
	}
	s := newSandbox(t, "armv7l")
	_, calls, _ := s.run(string(initScript), nil, "restart")
	if !hasCall(calls, "start-stop-daemon -S -b -m -N 10 -p /var/run/buketmatik.pid -x /usr/bin/buketmatik -- -listen :8088 -data "+shPath(s.root)+"/etc/buketmatik -log /tmp/buketmatik.log") {
		t.Errorf("sysvinit restart: %q", calls)
	}
	os.MkdirAll(filepath.Join(s.root, "run", "systemd", "system"), 0o755)
	_, calls, _ = s.run(string(initScript), nil, "restart")
	if !hasCall(calls, "start-stop-daemon -S -b -m -N 10 -p /var/run/buketmatik.pid -x /usr/bin/buketmatik -- -listen :8088 -data "+shPath(s.root)+"/etc/buketmatik -log /tmp/buketmatik.log") {
		t.Errorf("systemd without BuketMatik's unit (opkg image): %q", calls)
	}
	s.file("lib/systemd/system/buketmatik.service", 0o644, "[Unit]\n")
	for _, verb := range []string{"start", "stop", "restart"} {
		_, calls, _ = s.run(string(initScript), nil, verb)
		if strings.Join(calls, ";") != "systemctl "+verb+" buketmatik.service" {
			t.Errorf("%s on systemd: %q", verb, calls)
		}
	}
}
