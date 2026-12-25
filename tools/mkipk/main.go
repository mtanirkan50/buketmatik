// mkipk builds BuketMatik's receiver packages without Linux tools. The opkg
// package (.ipk, OpenATV, OpenPLi, VTi, OpenViX, …) and the Debian package
// (.deb, DreamOS) are both an ar archive of debian-binary, control.tar.gz and
// data.tar.gz; they differ in the control file, the maintainer scripts and
// the systemd unit the .deb adds.
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/md5"
	"debug/elf"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// PackageName follows the Enigma2 plugin convention.
const PackageName = "enigma2-plugin-extensions-buketmatik"

const homepage = "https://github.com/mtanirkan50/buketmatik"

// extensionsDest is where Enigma2 looks for extension plugins; every folder
// of the plugin directory (BuketMatik, BuketMatikEPG) becomes one there.
const extensionsDest = "./usr/lib/enigma2/python/Plugins/Extensions/"

// CPU is a family of receiver processors. The service is one static
// executable, so a package fits every receiver of its CPU, whatever the
// image calls its architecture.
type CPU struct {
	Name     string // in the file name: buketmatik_<name>.ipk
	Deb      string // Debian (DreamOS) architecture
	Machine  elf.Machine
	Class    elf.Class
	Machines string // what uname -m says on receivers that run it (shell pattern)
}

// CPUs: mipsel is built soft-float, so it runs with and without an FPU;
// armv7 runs on 32-bit ARM receivers and on 64-bit ones that run 32-bit
// programs too, but not on ARMv5 and ARMv6 (first Raspberry Pi).
var CPUs = []CPU{
	{"mipsel", "mipsel", elf.EM_MIPS, elf.ELFCLASS32, "mips*"},
	{"armv7", "armhf", elf.EM_ARM, elf.ELFCLASS32, "armv[789]* | aarch64 | arm64"},
	{"aarch64", "arm64", elf.EM_AARCH64, elf.ELFCLASS64, "aarch64 | arm64"},
}

// LookupCPU accepts the package names and the Debian ones (armhf, arm64).
func LookupCPU(name string) (CPU, error) {
	for _, c := range CPUs {
		if name == c.Name || name == c.Deb {
			return c, nil
		}
	}
	return CPU{}, fmt.Errorf("unsupported CPU %q (want mipsel, armv7 or aarch64)", name)
}

// The package replaces Dreaminator, which BuketMatik was called, and the
// first BuketMatik packages, which were called buketmatik: with Conflicts
// and Replaces both opkg and dpkg remove those packages while installing
// this one, and their files (same paths) may be taken over.
const formerPackages = "dreaminator, buketmatik"

const description = "IPTV playlists, Stalker portals and bouquets for Enigma2 (web interface on port 8088)"

// versionPattern keeps the version a valid opkg/dpkg version and the control
// file one block.
var versionPattern = regexp.MustCompile(`^[0-9][A-Za-z0-9.+~-]*$`)

// controlFile names no dependencies, and no recommendations either: opkg
// gives up the whole installation when a recommended package that its lists
// name cannot be downloaded. ServiceApp and EPGImport are installed by the
// service itself after its first start.
//
// The .ipk has no Installed-Size: opkg versions disagree on its unit; its
// preinst looks at the free space itself.
func controlFile(format, version string, cpu CPU, installedKB int64) string {
	var b strings.Builder
	arch := "all" // every opkg accepts it, whatever the image calls its CPU
	if format == "deb" {
		arch = cpu.Deb
	}
	fmt.Fprintf(&b, "Package: %s\nVersion: %s\nArchitecture: %s\nMaintainer: BuketMatik\n", PackageName, version, arch)
	if format == "deb" {
		fmt.Fprintf(&b, "Installed-Size: %d\n", installedKB)
	}
	fmt.Fprintf(&b, "Section: extra\nPriority: optional\nHomepage: %s\n", homepage)
	if format == "ipk" {
		b.WriteString("License: MIT\n")
	}
	fmt.Fprintf(&b, "Replaces: %s\nConflicts: %s\n", formerPackages, formerPackages)
	fmt.Fprintf(&b, "Description: %s\n", description)
	if format == "deb" {
		fmt.Fprintf(&b, " Static %s build. Plugin for Python 2.7 and 3; service started by systemd.\n", cpu.Name)
	}
	return b.String()
}

type entry struct {
	name string
	mode int64
	data []byte // nil for directories
}

// Options name everything a package is made of.
type Options struct {
	Format        string // ipk or deb
	CPU           CPU
	Version       string
	Binary        string // static receiver executable
	InitScript    string
	SystemdUnit   string // .deb only
	PluginDir     string // folders of the Enigma2 plugins
	ConfigExample string
	Notices       []string // LICENSE, THIRD_PARTY_NOTICES.md
}

func main() {
	format := flag.String("format", "ipk", "package format: ipk (opkg images) or deb (DreamOS)")
	cpuName := flag.String("cpu", "mipsel", "receiver CPU: mipsel, armv7 or aarch64 (deb also takes armhf, arm64)")
	version := flag.String("version", "0.0.0", "package version")
	binary := flag.String("binary", "dist/mipsel/buketmatik", "static receiver executable")
	initScript := flag.String("init", "packaging/buketmatik.init", "init script")
	unit := flag.String("service", "packaging/buketmatik.service", "systemd unit (deb)")
	pluginDir := flag.String("plugins", "plugin", "directory of the Enigma2 plugin folders")
	configExample := flag.String("config-example", "packaging/config.xml.example", "config.xml template shipped as /etc/buketmatik/config.xml.example")
	out := flag.String("out", "", "output file (default dist/buketmatik_<cpu>.<format>)")
	flag.Parse()

	cpu, err := LookupCPU(*cpuName)
	if err != nil {
		log.Fatal(err)
	}
	if *out == "" {
		*out = filepath.Join("dist", PackageFile(*format, cpu))
	}
	pkg, err := Build(Options{
		Format: *format, CPU: cpu, Version: *version, Binary: *binary, InitScript: *initScript,
		SystemdUnit: *unit, PluginDir: *pluginDir, ConfigExample: *configExample,
		Notices: []string{"LICENSE", "THIRD_PARTY_NOTICES.md"},
	})
	if err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(*out, pkg, 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%s (%d KB)\n", *out, len(pkg)/1024)
}

// PackageFile is the stable release asset name the installer downloads:
// buketmatik_mipsel.ipk, buketmatik_armhf.deb, …
func PackageFile(format string, cpu CPU) string {
	if format == "deb" {
		return "buketmatik_" + cpu.Deb + ".deb"
	}
	return "buketmatik_" + cpu.Name + ".ipk"
}

// Build makes the package in memory.
func Build(o Options) ([]byte, error) {
	if o.Format != "ipk" && o.Format != "deb" {
		return nil, fmt.Errorf("unsupported package format %q (want ipk or deb)", o.Format)
	}
	if !versionPattern.MatchString(o.Version) {
		return nil, fmt.Errorf("invalid package version %q", o.Version)
	}
	bin, err := os.ReadFile(o.Binary)
	if err != nil {
		return nil, err
	}
	if err := validateBinary(bin, o.CPU); err != nil {
		return nil, err
	}
	initData, err := readScript(o.InitScript)
	if err != nil {
		return nil, err
	}

	data := append(rootFolder(o.Format),
		entry{name: "./usr/", mode: 0o755},
		entry{name: "./usr/bin/", mode: 0o755},
		entry{name: "./usr/bin/buketmatik", mode: 0o755, data: bin},
		entry{name: "./etc/", mode: 0o755},
		entry{name: "./etc/init.d/", mode: 0o755},
		entry{name: "./etc/init.d/buketmatik", mode: 0o755, data: initData})
	if o.Format == "deb" {
		// DreamOS starts services with systemd; the init script stays for
		// the plugin's restart button and forwards to systemctl.
		unit, err := readScript(o.SystemdUnit)
		if err != nil {
			return nil, err
		}
		data = append(data, entry{name: "./lib/", mode: 0o755}, entry{name: "./lib/systemd/", mode: 0o755},
			entry{name: "./lib/systemd/system/", mode: 0o755},
			entry{name: "./lib/systemd/system/buketmatik.service", mode: 0o644, data: unit})
	}
	// Binary distributions retain the project's and dependencies' notices.
	data = append(data, entry{name: "./usr/share/", mode: 0o755},
		entry{name: "./usr/share/doc/", mode: 0o755},
		entry{name: "./usr/share/doc/buketmatik/", mode: 0o755})
	for _, name := range o.Notices {
		notice, err := os.ReadFile(name)
		if err != nil {
			return nil, err
		}
		data = append(data, entry{name: "./usr/share/doc/buketmatik/" + filepath.Base(name), mode: 0o644, data: notice})
	}
	// The config.xml template sits where the real file goes; BuketMatik only
	// reads /etc/buketmatik/config.xml, so the example changes nothing.
	example, err := os.ReadFile(o.ConfigExample)
	if err != nil {
		return nil, err
	}
	data = append(data, entry{name: "./etc/buketmatik/", mode: 0o755},
		entry{name: "./etc/buketmatik/config.xml.example", mode: 0o644, data: example})
	for _, dir := range []string{"./usr/lib/", "./usr/lib/enigma2/", "./usr/lib/enigma2/python/",
		"./usr/lib/enigma2/python/Plugins/", extensionsDest} {
		data = append(data, entry{name: dir, mode: 0o755})
	}
	folders, err := os.ReadDir(o.PluginDir)
	if err != nil {
		return nil, err
	}
	for _, f := range folders {
		if !f.IsDir() || strings.HasPrefix(f.Name(), ".") {
			continue
		}
		dest := extensionsDest + f.Name() + "/"
		plugin, err := pluginEntries(filepath.Join(o.PluginDir, f.Name()), dest)
		if err == nil && f.Name() == "BuketMatik" {
			err = stampVersion(plugin, dest+"version.py", o.Version)
		}
		if err != nil {
			return nil, err
		}
		data = append(append(data, entry{name: dest, mode: 0o755}), plugin...)
	}

	var size int64
	for _, e := range data {
		size += int64(len(e.data))
	}
	sizeKB := (size + 1023) / 1024
	control := append(rootFolder(o.Format),
		entry{name: "./control", mode: 0o644, data: []byte(controlFile(o.Format, o.Version, o.CPU, sizeKB))})
	for _, s := range maintainerScripts(o.Format, o.CPU, sizeKB) {
		control = append(control, entry{name: "./" + s.name, mode: 0o755, data: []byte(s.text)})
	}
	if o.Format == "deb" {
		control = append(control, entry{name: "./md5sums", mode: 0o644, data: md5sums(data)})
	}

	mtime := buildTime()
	var ar bytes.Buffer
	ar.WriteString("!<arch>\n")
	arMember(&ar, "debian-binary", []byte("2.0\n"), mtime)
	arMember(&ar, "control.tar.gz", tarGz(control, mtime), mtime)
	arMember(&ar, "data.tar.gz", tarGz(data, mtime), mtime)
	return ar.Bytes(), nil
}

// rootFolder is what Debian's archives begin with. OpenEmbedded's do not:
// opkg 0.6 takes the folder for a file without a name and complains about
// it at every update.
func rootFolder(format string) []entry {
	if format != "deb" {
		return nil
	}
	return []entry{{name: "./", mode: 0o755}}
}

// stampVersion writes the version into the plugin: after an update it
// notices that Enigma2 still runs the code of the version before.
func stampVersion(plugin []entry, file, version string) error {
	const line = "\nVERSION = \"dev\"\n"
	for i, e := range plugin {
		if e.name != file {
			continue
		}
		if bytes.Count(e.data, []byte(line)) != 1 {
			return fmt.Errorf("%s: no line VERSION = \"dev\"", file)
		}
		plugin[i].data = bytes.Replace(e.data, []byte(line), []byte("\nVERSION = \""+version+"\"\n"), 1)
		return nil
	}
	return errors.New(file + " is missing")
}

// readScript reads a file the receiver runs or parses as it is packed. A
// Windows checkout can turn LF into CRLF; /bin/sh on the box then fails on
// the "#!/bin/sh\r" line and the service never starts.
func readScript(name string) ([]byte, error) {
	b, err := os.ReadFile(name)
	if err != nil {
		return nil, err
	}
	if bytes.Contains(b, []byte("\r")) {
		return nil, fmt.Errorf("%s has CRLF line endings; check it out with LF (see .gitattributes)", name)
	}
	return b, nil
}

// buildTime is the time stamp of every file: SOURCE_DATE_EPOCH for
// reproducible packages, otherwise now.
func buildTime() time.Time {
	if s := os.Getenv("SOURCE_DATE_EPOCH"); s != "" {
		if n, err := strconv.ParseInt(s, 10, 64); err == nil && n > 0 {
			return time.Unix(n, 0)
		}
	}
	return time.Now()
}

func md5sums(data []entry) []byte {
	var lines []string
	for _, e := range data {
		if e.data != nil {
			lines = append(lines, fmt.Sprintf("%x  %s", md5.Sum(e.data), strings.TrimPrefix(e.name, "./")))
		}
	}
	sort.Strings(lines)
	return []byte(strings.Join(lines, "\n") + "\n")
}

// validateBinary makes sure the package for a CPU carries a static
// executable for that CPU, so ARM, ARM64 and MIPS builds cannot be mixed up.
func validateBinary(data []byte, cpu CPU) error {
	if _, err := LookupCPU(cpu.Name); err != nil || cpu.Machine == elf.EM_NONE {
		return fmt.Errorf("unsupported CPU %q", cpu.Name)
	}
	f, err := elf.NewFile(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("receiver binary must be ELF: %w", err)
	}
	defer f.Close()
	bits := map[elf.Class]string{elf.ELFCLASS32: "32-bit", elf.ELFCLASS64: "64-bit"}
	if f.Class != cpu.Class {
		return fmt.Errorf("%s requires a %s ELF executable", cpu.Name, bits[cpu.Class])
	}
	if f.Data != elf.ELFDATA2LSB {
		return fmt.Errorf("%s requires a little-endian ELF executable", cpu.Name)
	}
	if f.Machine != cpu.Machine {
		return fmt.Errorf("%s requires %s, got %s", cpu.Name, cpu.Machine, f.Machine)
	}
	if f.Type != elf.ET_EXEC {
		return fmt.Errorf("%s requires a static ELF executable", cpu.Name)
	}
	for _, p := range f.Progs {
		if p.Type == elf.PT_INTERP || p.Type == elf.PT_DYNAMIC {
			return fmt.Errorf("%s requires a static executable without shared library dependencies", cpu.Name)
		}
	}
	return nil
}

// pluginEntries packs a plugin folder's sources into dest, skipping
// compiled leftovers.
func pluginEntries(dir, dest string) ([]entry, error) {
	var out []entry
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if name == "__pycache__" {
				return filepath.SkipDir
			}
			// Fonts and UI artwork live in subfolders; old opkg builds do not
			// create missing parents while unpacking.
			if rel, _ := filepath.Rel(dir, path); rel != "." {
				out = append(out, entry{name: dest + filepath.ToSlash(rel) + "/", mode: 0o755})
			}
			return nil
		}
		if strings.HasSuffix(name, ".pyc") || strings.HasSuffix(name, ".pyo") || strings.HasPrefix(name, ".") {
			return nil
		}
		rel, _ := filepath.Rel(dir, path)
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		out = append(out, entry{name: dest + filepath.ToSlash(rel), mode: 0o644, data: b})
		return nil
	})
	if len(out) == 0 && err == nil {
		err = errors.New("no plugin files in " + dir)
	}
	return out, err
}

func tarGz(entries []entry, mtime time.Time) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		hdr := &tar.Header{Name: e.name, Mode: e.mode, ModTime: mtime, Uname: "root", Gname: "root", Format: tar.FormatGNU}
		if e.data == nil {
			hdr.Typeflag = tar.TypeDir
		} else {
			hdr.Typeflag = tar.TypeReg
			hdr.Size = int64(len(e.data))
		}
		if err := tw.WriteHeader(hdr); err != nil {
			log.Fatal(err)
		}
		if e.data != nil {
			if _, err := tw.Write(e.data); err != nil {
				log.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		log.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		log.Fatal(err)
	}
	return buf.Bytes()
}

func arMember(w *bytes.Buffer, name string, data []byte, mtime time.Time) {
	fmt.Fprintf(w, "%-16s%-12d%-6d%-6d%-8o%-10d`\n", name, mtime.Unix(), 0, 0, 0o100644, len(data))
	w.Write(data)
	if len(data)%2 == 1 {
		w.WriteByte('\n')
	}
}
