package box

import (
	"os"
	"path/filepath"
	"testing"
)

func tree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, text := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestReadKnowsTheImages(t *testing.T) {
	for name, c := range map[string]struct {
		files map[string]string
		want  Info
	}{
		"openATV 8": {map[string]string{
			"usr/lib/enigma.info":       "brand='vuplus'\ndisplaybrand='Vu+'\ndisplaydistro='openATV'\ndisplaymodel='Zero 4K'\ndistro='openatv'\nimageversion='8.0.1'\nmachinebuild='vuzero4k'\n",
			"proc/stb/info/vumodel":     "zero4k\n",
			"proc/sys/kernel/osrelease": "4.1.20-1.9\n",
			"proc/cpuinfo":              "processor\t: 0\nmodel name\t: ARMv7 Processor rev 3 (v7l)\nHardware\t: Broadcom STB (Flattened Device Tree)\n",
			"usr/bin/opkg":              "x",
		}, Info{Brand: "Vu+", Model: "Zero 4K", Machine: "vuzero4k", Image: "openATV", ImageVersion: "8.0.1", Kernel: "4.1.20-1.9",
			CPU: "Broadcom STB (Flattened Device Tree)", Packages: "opkg", Init: "sysvinit"}},
		"openATV 6.4": {map[string]string{
			"etc/image-version": "box_type=vuzero4k\nmachine_brand=Vu+\nmachine_name=Zero 4K\nversion=6.4\nbuild=000\ncomment=openATV\ndistro=openatv\n",
			"etc/opkg/x.conf":   "",
		}, Info{Brand: "Vu+", Model: "Zero 4K", Machine: "vuzero4k", Image: "openATV", ImageVersion: "6.4", Packages: "opkg", Init: "sysvinit"}},
		"OpenPLi": {map[string]string{
			"etc/image-version":     "version=0820230715123456\ncomment=OpenPLi\n",
			"etc/issue":             "Welcome to openpli 9.0 \\n \\l\n",
			"proc/stb/info/hwmodel": "sf8008\n",
			"usr/bin/opkg":          "x",
		}, Info{Model: "sf8008", Image: "OpenPLi", ImageVersion: "9.0", Packages: "opkg", Init: "sysvinit"}},
		"VTi": {map[string]string{
			"etc/image-version":     "box_type=vuzero4k\nversion=0150202301011200\ncomment=VTi - Vu+ Team Image Release\ncreator=VTi-Team <info@vuplus-support.org>\n",
			"proc/stb/info/vumodel": "zero4k\n",
			"usr/bin/opkg":          "x",
		}, Info{Brand: "Vu+", Model: "zero4k", Machine: "vuzero4k", Image: "VTi", Packages: "opkg", Init: "sysvinit"}},
		"DreamOS": {map[string]string{
			"etc/issue":             "opendreambox 2.6.0 \\n \\l\n",
			"proc/stb/info/model":   "dm920\n",
			"var/lib/dpkg/status":   "",
			"run/systemd/system/.x": "",
		}, Info{Brand: "Dreambox", Model: "dm920", Image: "DreamOS", ImageVersion: "2.6.0", Packages: "dpkg", Init: "systemd"}},
		"nothing known": {map[string]string{}, Info{Init: "sysvinit"}},
	} {
		got := Read(tree(t, c.files))
		got.Arch = ""
		if got != c.want {
			t.Errorf("%s:\n got %+v\nwant %+v", name, got, c.want)
		}
	}
}

func TestParseMemory(t *testing.T) {
	m := ParseMemory([]byte("MemTotal:        1004560 kB\nMemFree:          100000 kB\nMemAvailable:     400000 kB\nBuffers: 1 kB\nCached: 2 kB\n"))
	if m.Total != 1004560<<10 || m.Available != 400000<<10 {
		t.Fatalf("%+v", m)
	}
	old := ParseMemory([]byte("MemTotal: 250000 kB\nMemFree: 1000 kB\nBuffers: 200 kB\nCached: 30000 kB\n"))
	if old.Available != 31200<<10 {
		t.Fatalf("without MemAvailable: %+v", old)
	}
	if zero := ParseMemory(nil); zero != (Memory{}) {
		t.Fatalf("%+v", zero)
	}
}

func TestDisksAreLocalOnes(t *testing.T) {
	root := tree(t, map[string]string{"proc/mounts": `ubi0:rootfs / ubifs rw,relatime 0 0
/dev/root /media/root ext4 ro,relatime 0 0
/dev/sda1 /media/hdd ext4 rw,relatime 0 0
/dev/sdb1 /media/usb\040stick vfat rw 0 0
nas:/movies /media/net/nas nfs rw 0 0
//pc/share /media/net/pc cifs rw 0 0
tmpfs /tmp tmpfs rw 0 0
/dev/mmcblk0p12 /data ext4 rw 0 0
`})
	var dirs []string
	for _, m := range Disks(root) {
		if !m.ReadOnly {
			dirs = append(dirs, m.Dir)
		}
	}
	want := []string{filepath.Join(root, "media/hdd"), filepath.Join(root, "media/usb stick"), filepath.Join(root, "data")}
	if len(dirs) != len(want) {
		t.Fatalf("%q", dirs)
	}
	for i := range want {
		if dirs[i] != want[i] {
			t.Fatalf("%q, want %q", dirs, want)
		}
	}
}
