// Package box knows the receiver the service runs on: which model and image
// it is, how much memory and flash are left, and the few system calls the
// service needs. Every source is optional: /proc/stb and the image files
// differ between brands, and a missing one only leaves a field empty.
package box

import (
	"bufio"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// Info describes the receiver. Root is where the file system starts ("/";
// tests use a folder).
type Info struct {
	Brand        string `json:"brand,omitempty"`
	Model        string `json:"model,omitempty"`
	Machine      string `json:"machine,omitempty"` // the image's name for it: vuzero4k
	Image        string `json:"image,omitempty"`   // openATV, OpenPLi, VTi, DreamOS…
	ImageVersion string `json:"imageVersion,omitempty"`
	Kernel       string `json:"kernel,omitempty"`
	Arch         string `json:"arch"` // of the service: arm, arm64, mipsle
	CPU          string `json:"cpu,omitempty"`
	Packages     string `json:"packages,omitempty"` // opkg or dpkg
	Init         string `json:"init,omitempty"`     // systemd or sysvinit
}

func read(root string, name string) string {
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(strings.TrimRight(string(b), "\x00\n "))
}

// pairs reads key=value lines ("brand='Vu+'", "version=8.0.1").
func pairs(text string) map[string]string {
	out := map[string]string{}
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), "=")
		if !ok {
			continue
		}
		out[strings.ToLower(strings.TrimSpace(k))] = strings.Trim(strings.TrimSpace(v), `'"`)
	}
	return out
}

func first(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

// imageNames maps what image files call themselves to their usual spelling.
var imageNames = []struct{ find, name string }{
	{"openatv", "openATV"}, {"openpli", "OpenPLi"}, {"openvix", "OpenViX"}, {"openbh", "OpenBH"},
	{"open black hole", "OpenBH"}, {"openvision", "OpenVision"}, {"openhdf", "OpenHDF"}, {"openspa", "OpenSPA"},
	{"opendroid", "OpenDroid"}, {"opennfr", "OpenNFR"}, {"openeight", "OpenEight"}, {"openld", "OpenLD"},
	{"pure2", "PurE2"}, {"egami", "EGAMI"}, {"teamblue", "teamBlue"}, {"satdreamgr", "SatDreamGr"},
	{"satlodge", "SatLodge"}, {"cobralibero", "CobraLiberoSat"}, {"newnigma", "Newnigma2"}, {"merlin", "Merlin"},
	{"gemini", "GP4"}, {"dream-elite", "Dream-Elite"}, {"black hole", "Black Hole"}, {"blackhole", "Black Hole"},
	{"vti", "VTi"}, {"opendreambox", "DreamOS"}, {"dreambox", "DreamOS"}, {"vuplus", "Vu+"}, {"vu+", "Vu+"},
}

func imageName(s string) string {
	low := strings.ToLower(s)
	for _, n := range imageNames {
		if strings.Contains(low, n.find) {
			return n.name
		}
	}
	return ""
}

// Read collects what the image tells about itself and the receiver.
func Read(root string) Info {
	i := Info{Arch: runtime.GOARCH}

	// openATV 7 and other OE-Alliance images keep everything in one file.
	info := pairs(read(root, "usr/lib/enigma.info"))
	version := pairs(read(root, "etc/image-version"))
	issue := read(root, "etc/issue")
	release := pairs(read(root, "etc/os-release"))

	i.Brand = first(info["displaybrand"], version["machine_brand"], info["brand"])
	i.Machine = first(info["machinebuild"], version["box_type"], read(root, "etc/model"), read(root, "etc/hostname"))
	i.Model = first(info["displaymodel"], version["machine_name"])
	for _, src := range []struct{ file, brand string }{
		{"vumodel", "Vu+"}, {"gbmodel", "GigaBlue"}, {"hwmodel", ""}, {"boxtype", ""}, {"azmodel", "AZBox"}, {"model", ""},
	} {
		if v := read(root, "proc/stb/info/"+src.file); v != "" {
			i.Model = first(i.Model, v)
			i.Brand = first(i.Brand, src.brand)
		}
	}
	if i.Brand == "" && strings.HasPrefix(strings.ToLower(i.Model), "dm") {
		i.Brand = "Dreambox"
	}

	about := strings.Join([]string{info["displaydistro"], info["distro"], version["distro"], version["comment"],
		version["creator"], version["image"], issue, release["pretty_name"], release["name"]}, "\n")
	i.Image = first(info["displaydistro"], imageName(about), release["name"])
	i.ImageVersion = first(info["imageversion"], digits(version["version"]), release["version_id"], digits(issue))

	i.Kernel = read(root, "proc/sys/kernel/osrelease")
	i.CPU = cpuName(read(root, "proc/cpuinfo"))
	switch {
	case exists(root, "usr/bin/opkg"), exists(root, "bin/opkg"), exists(root, "etc/opkg"):
		i.Packages = "opkg"
	case exists(root, "usr/bin/dpkg"), exists(root, "var/lib/dpkg/status"):
		i.Packages = "dpkg"
	}
	i.Init = "sysvinit"
	if exists(root, "run/systemd/system") {
		i.Init = "systemd"
	}
	return i
}

func exists(root, name string) bool {
	_, err := os.Stat(filepath.Join(root, filepath.FromSlash(name)))
	return err == nil
}

// digits is the first version-like word of s: "Welcome to openATV 7.2 \n \l"
// gives 7.2; VTi's and OpenPLi's packed numbers ("0820230101…") give nothing.
func digits(s string) string {
	for _, w := range strings.Fields(s) {
		w = strings.Trim(w, "vV(),")
		if w == "" || w[0] < '0' || w[0] > '9' || len(w) > 12 {
			continue
		}
		if strings.IndexFunc(w, func(r rune) bool { return r != '.' && (r < '0' || r > '9') }) < 0 &&
			(strings.Contains(w, ".") || len(w) <= 2) {
			return w
		}
	}
	return ""
}

func cpuName(cpuinfo string) string {
	names := map[string]string{}
	for _, line := range strings.Split(cpuinfo, "\n") {
		if k, v, ok := strings.Cut(line, ":"); ok {
			k = strings.ToLower(strings.TrimSpace(k))
			if _, dup := names[k]; !dup {
				names[k] = strings.TrimSpace(v)
			}
		}
	}
	return first(names["system type"], names["hardware"], names["model name"], names["cpu model"], names["machine"])
}

// Memory is the RAM in bytes; Available is what programs can still get.
type Memory struct {
	Total     int64 `json:"total"`
	Available int64 `json:"available"`
}

// ReadMemory reads /proc/meminfo; zeros when it cannot.
func ReadMemory(root string) Memory {
	return ParseMemory([]byte(read(root, "proc/meminfo")))
}

// ParseMemory understands /proc/meminfo. Kernels before 3.14 have no
// MemAvailable: free, buffers and cache are the usual estimate there.
func ParseMemory(meminfo []byte) Memory {
	v := map[string]int64{}
	sc := bufio.NewScanner(bytes.NewReader(meminfo))
	for sc.Scan() {
		name, value, ok := strings.Cut(sc.Text(), ":")
		fields := strings.Fields(value)
		if !ok || len(fields) == 0 {
			continue
		}
		n, err := strconv.ParseInt(fields[0], 10, 64)
		if err != nil || n < 0 {
			continue
		}
		if len(fields) > 1 && strings.EqualFold(fields[1], "kB") {
			n <<= 10
		}
		v[name] = n
	}
	m := Memory{Total: v["MemTotal"]}
	if a, ok := v["MemAvailable"]; ok {
		m.Available = a
	} else {
		m.Available = v["MemFree"] + v["Buffers"] + v["Cached"]
	}
	return m
}

// Uptime is how long the receiver has been running, in seconds.
func Uptime(root string) int64 {
	f := strings.Fields(read(root, "proc/uptime"))
	if len(f) == 0 {
		return 0
	}
	s, _ := strconv.ParseFloat(f[0], 64)
	return int64(s)
}

// Mount is one line of /proc/mounts.
type Mount struct {
	Device, Dir, Type string
	ReadOnly          bool
}

// Mounts lists the mounted file systems.
func Mounts(root string) []Mount {
	var out []Mount
	for _, line := range strings.Split(read(root, "proc/mounts"), "\n") {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		m := Mount{Device: f[0], Dir: strings.ReplaceAll(f[1], `\040`, " "), Type: f[2]}
		for _, o := range strings.Split(f[3], ",") {
			if o == "ro" {
				m.ReadOnly = true
			}
		}
		out = append(out, m)
	}
	return out
}

// localDisk: file systems of sticks, cards and disks. Network shares are
// left out on purpose: asking one whose server is off blocks for minutes.
var localDisk = map[string]bool{"ext2": true, "ext3": true, "ext4": true, "vfat": true, "exfat": true, "fuseblk": true,
	"ntfs": true, "ntfs3": true, "xfs": true, "btrfs": true, "f2fs": true}

// Disks are the mounted sticks, cards and hard disks (below /media, /mnt,
// /autofs or DreamOS's /data), not the file system the image runs from.
func Disks(root string) []Mount {
	var out []Mount
	for _, m := range Mounts(root) {
		if !localDisk[m.Type] || !strings.HasPrefix(m.Device, "/dev/") {
			continue
		}
		for _, p := range []string{"/media/", "/mnt/", "/autofs/", "/data"} {
			if strings.HasPrefix(m.Dir+"/", p) {
				if root != "" && root != "/" {
					m.Dir = filepath.Join(root, m.Dir)
				}
				out = append(out, m)
				break
			}
		}
	}
	return out
}

// MAC is the receiver's own network address: the wired one, or on boxes
// without a cable socket the first other card's.
func MAC(root string) string {
	cards, _ := filepath.Glob(filepath.Join(root, "sys/class/net/*/address"))
	best, rank := "", 9
	for _, c := range cards {
		name, r := filepath.Base(filepath.Dir(c)), 9
		switch {
		case name == "eth0":
			r = 0
		case strings.HasPrefix(name, "eth"), strings.HasPrefix(name, "en"):
			r = 1
		case strings.HasPrefix(name, "wl"), strings.HasPrefix(name, "ra"):
			r = 2
		}
		if v := read(filepath.Dir(c), "address"); r < rank && len(v) == 17 && v != "00:00:00:00:00:00" {
			best, rank = strings.ToUpper(v), r
		}
	}
	return best
}

// PackageManager is the image's package manager in PATH: "opkg", "dpkg" or
// "" when there is none.
func PackageManager() string {
	for _, name := range []string{"opkg", "dpkg"} {
		if _, err := exec.LookPath(name); err == nil {
			return name
		}
	}
	return ""
}

// Space is a file system's size in bytes.
type Space struct {
	Total int64 `json:"total"`
	Free  int64 `json:"free"`
}
