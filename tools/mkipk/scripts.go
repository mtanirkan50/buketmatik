package main

import "strings"

// Maintainer scripts. They run on busybox ash (opkg images) or dash
// (DreamOS), and when an image is built offline with $D set to the target
// root, where they must not touch the build machine. Noninteractive SSH
// shells on some images lack /sbin and /usr/sbin (start-stop-daemon,
// update-rc.d, ip), hence the explicit PATH.

type script struct{ name, text string }

const scriptHead = `#!/bin/sh
[ -n "$D" ] && exit 0
PATH=/usr/local/sbin:/usr/local/bin:/sbin:/bin:/usr/sbin:/usr/bin
export PATH
`

// systemdRunning is true on DreamOS: systemd runs and the package's unit
// is used instead of the init script.
const systemdRunning = `systemd_running() {
	[ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1
}
`

// checkCPU refuses a package built for another processor: opkg accepts
// every BuketMatik package (Architecture: all). The kernel's machine name
// tells, not running the binary: busybox ash would read a foreign
// executable as a shell script.
const checkCPU = `case "$(uname -m)" in
@MACHINES@) ;;
*)
	echo "BuketMatik: this package is built for @CPU@ receivers and cannot run on this one ($(uname -m))." >&2
	echo "Install the package for this receiver instead: https://github.com/mtanirkan50/buketmatik#installation" >&2
	exit 1
	;;
esac
`

// machines are the uname -m names of the kernels that run a CPU's binary:
// 64-bit ARM kernels also run 32-bit ARM programs.
var machines = map[string]string{
	"mipsel":  "mips*",
	"armv7":   "arm*|aarch64",
	"aarch64": "aarch64|arm64",
}

// migrate takes over from Dreaminator, BuketMatik's former name: its
// service must free port 8088 and must not start again at boot, and its
// settings, playlists and web password move once to /etc/buketmatik. The
// old folder stays as it is. (Its userbouquet.dreaminator_* lists are
// removed by the service itself.)
const migrate = `if [ -x /etc/init.d/dreaminator ]; then
	/etc/init.d/dreaminator stop >/dev/null 2>&1
fi
if systemd_running; then
	systemctl stop dreaminator.service >/dev/null 2>&1
	systemctl disable dreaminator.service >/dev/null 2>&1
fi
killall dreaminator >/dev/null 2>&1
for i in 1 2 3 4 5; do
	pidof dreaminator >/dev/null 2>&1 || break
	sleep 1
done
update-rc.d -f dreaminator remove >/dev/null 2>&1
rm -f /etc/rc[0-6S].d/[SK][0-9][0-9]dreaminator
if [ -d /etc/dreaminator ] && [ ! -e /etc/buketmatik/state.json ]; then
	mkdir -p /etc/buketmatik
	for old in /etc/dreaminator/* /etc/dreaminator/.[!.]*; do
		[ -e "$old" ] || continue
		name=${old##*/}
		[ "$name" = config.xml.example ] && continue
		[ -e "/etc/buketmatik/$name" ] || cp -Rp "$old" "/etc/buketmatik/$name"
	done
	echo "BuketMatik: settings taken over from /etc/dreaminator (the old folder is kept)."
fi
`

const startSysv = `update-rc.d buketmatik defaults 95 >/dev/null 2>&1
/etc/init.d/buketmatik restart
`

const startDeb = `if systemd_running; then
	systemctl daemon-reload >/dev/null 2>&1
	systemctl enable buketmatik.service >/dev/null 2>&1
	systemctl restart buketmatik.service
else
	update-rc.d buketmatik defaults 95 >/dev/null 2>&1
	/etc/init.d/buketmatik restart
fi
`

const welcome = `IP=$(ip -4 addr show 2>/dev/null | sed -n 's/.*inet \([0-9.]*\).*/\1/p' | grep -v '^127\.' | head -n1)
[ -n "$IP" ] || IP=$(ifconfig 2>/dev/null | sed -n 's/.*inet addr:\([0-9.]*\).*/\1/p' | grep -v '^127\.' | head -n1)
echo ""
echo "BuketMatik is installed. Open http://${IP:-<receiver-ip>}:8088 in a browser."
echo "User: admin   Password: in /etc/buketmatik/web-password"
echo "Restart the GUI to see BuketMatik in the plugin list (address and password are shown there too)."
echo "BuketMatik kuruldu. Tarayicida acin: http://${IP:-<kutu-ip>}:8088"
echo "Kullanici adi: admin  Sifre: /etc/buketmatik/web-password dosyasinda"
exit 0
`

func maintainerScripts(format string, cpu CPU) []script {
	check := strings.NewReplacer("@CPU@", cpu.Name, "@MACHINES@", machines[cpu.Name]).Replace(checkCPU)
	if format == "deb" {
		return []script{
			{"postinst", scriptHead + systemdRunning + check + migrate + startDeb + welcome},
			{"prerm", scriptHead + systemdRunning + `if systemd_running; then
	systemctl stop buketmatik.service >/dev/null 2>&1
	case "$1" in
	remove|deconfigure) systemctl disable buketmatik.service >/dev/null 2>&1 ;;
	esac
else
	/etc/init.d/buketmatik stop
fi
exit 0
`},
			{"postrm", scriptHead + systemdRunning + `case "$1" in
remove|purge)
	update-rc.d -f buketmatik remove >/dev/null 2>&1
	if systemd_running; then
		systemctl daemon-reload >/dev/null 2>&1
	fi
	;;
esac
exit 0
`},
		}
	}
	return []script{
		{"postinst", scriptHead + systemdRunning + check + migrate + startSysv + welcome},
		{"prerm", scriptHead + `/etc/init.d/buketmatik stop
exit 0
`},
		// opkg calls postrm with "remove"; old versions without an argument.
		{"postrm", scriptHead + `case "$1" in
upgrade) exit 0 ;;
esac
update-rc.d -f buketmatik remove >/dev/null 2>&1
exit 0
`},
	}
}
