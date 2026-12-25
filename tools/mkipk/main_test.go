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
// it calls its CPU; DreamOS packages name their Debian architecture.
func TestControlFile(t *testing.T) {
	for _, c := range CPUs {
		ipk := controlFile("ipk", "1.0.0", c, 1)
		for _, want := range []string{
			"Package: enigma2-plugin-extensions-buketmatik\n", "Version: 1.0.0\n", "Architecture: all\n",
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
			if strings.Contains(control, "Depends:") || strings.Contains(control, "Recommends:") {
				t.Errorf("without the feed a dependency, and with some opkg versions a recommendation, fails the install:\n%s", control)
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
		if strings.Contains(ipk, "Installed-Size") {
			t.Errorf("opkg versions disagree on the unit:\n%s", ipk)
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
				for _, name := range []string{"./preinst", "./postinst", "./prerm", "./postrm"} {
					s := control[name]
					if s.mode != 0o755 || !strings.HasPrefix(string(s.data), scriptHead) || !strings.Contains(string(s.data), "[ -n \"$D\" ]") {
						t.Errorf("%s: mode %o, or without the offline-build guard:\n%s", name, s.mode, s.data)
					}
				}
				if size := fmt.Sprintf("-lt $((%d / 2))", installedKB(data)); !strings.Contains(string(control["./preinst"].data), size) {
					t.Errorf("preinst does not ask for the package's size (%s)", size)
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
				if hasUnit && (unit.mode != 0o644 || !strings.Contains(string(unit.data), "ExecStart=/usr/bin/buketmatik -data /etc/buketmatik -log /tmp/buketmatik.log\n")) {
					t.Errorf("unit %o:\n%s", unit.mode, unit.data)
				}
				for _, name := range []string{"./etc/buketmatik/config.xml.example", "./usr/share/doc/buketmatik/LICENSE", "./usr/share/doc/buketmatik/THIRD_PARTY_NOTICES.md",
					extensionsDest + "BuketMatik/plugin.py", extensionsDest + "BuketMatik/link.py", extensionsDest + "BuketMatikEPG/plugin.py"} {
					if f, ok := data[name]; !ok || f.dir || f.mode != 0o644 {
						t.Errorf("%s missing or not a plain file", name)
					}
				}
				for _, e := range plugin {
					want := e.data
					if strings.HasSuffix(e.name, "/version.py") {
						want = bytes.Replace(want, []byte(`VERSION = "dev"`), []byte(`VERSION = "1.0.0"`), 1)
						if bytes.Equal(want, e.data) {
							t.Error("version.py has no line to stamp")
						}
					}
					if f := data[e.name]; e.data != nil && !bytes.Equal(f.data, want) {
						t.Errorf("stale plugin file %s", e.name)
					}
				}
				// Old opkg builds do not create missing parents while
				// unpacking: every folder comes before what it holds.
				seen := map[string]bool{"./": format == "ipk"}
				for _, archive := range []map[string]archiveFile{control, data} {
					if _, hasRoot := archive["./"]; hasRoot != (format == "deb") {
						t.Errorf("root folder in %s: %v", format, hasRoot)
					}
				}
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
		"plugin without a version": func(o *Options) {
			dir := t.TempDir()
			os.MkdirAll(filepath.Join(dir, "BuketMatik"), 0o755)
			os.WriteFile(filepath.Join(dir, "BuketMatik", "plugin.py"), []byte("pass\n"), 0o644)
			o.PluginDir = dir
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
			cmd.Env = append(os.Environ(), "SOURCE_DATE_EPOCH=1767225600")
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("make: %v\n%s", err, out)
			}
			for _, want := range []string{target.env + " go build -trimpath", `-ldflags "-s -w -X main.version=1.2.3 -X main.buildDate=1767225600"`,
				"-o " + target.output + " ./cmd/buketmatik", target.cpu + " -version 1.2.3 -binary " + target.output, "-out " + target.pack} {
				if !strings.Contains(string(out), want) {
					t.Errorf("build commands lack %q:\n%s", want, out)
				}
			}
		})
	}
}
