package main

import (
	"strconv"
	"strings"
)

// Maintainer scripts. They run on busybox ash (opkg images) or dash
// (DreamOS), and when an image is built offline with $D set to the target
// root, where they must not touch the build machine. Noninteractive SSH
// shells on some images lack /sbin and /usr/sbin (start-stop-daemon,
// update-rc.d), hence the explicit PATH.

type script struct{ name, text string }

const scriptHead = `#!/bin/sh
PATH=/usr/local/sbin:/usr/local/bin:/sbin:/bin:/usr/sbin:/usr/bin
export PATH
`

// offline: nothing to do while an image is built.
const offline = `[ -n "$D" ] && exit 0
`

// sayFunction prints a text in the language of the TV menus.
const sayFunction = `language=$(sed -n -e 's/^config\.osd\.language=//p' -e 's/^config\.misc\.locale=//p' /etc/enigma2/settings 2>/dev/null | tail -n 1)
# say ENGLISH TURKISH GERMAN
say() {
	case "$language" in
	tr*) printf '%s\n' "$2" ;;
	de*) printf '%s\n' "$3" ;;
	*) printf '%s\n' "$1" ;;
	esac
}
`

// refuseFunction ends an installation before anything was unpacked. The
// package manager has already stopped an older version: it runs on.
const refuseFunction = `refuse() {
	say "$@" >&2
	[ -x /usr/bin/buketmatik ] && /etc/init.d/buketmatik start >/dev/null 2>&1
	exit 1
}
`

// checkCPU refuses a package built for another processor: opkg accepts
// every BuketMatik package (Architecture: all). The kernel's machine name
// tells, not running the binary: busybox ash would read a foreign
// executable as a shell script. opkg may remember the refused package, and
// then takes the right one only after a removal.
const checkCPU = `machine=$(uname -m)
case "$machine" in
@MACHINES@) ;;
mips* | armv[789]* | aarch64 | arm64)
	case "$machine" in
	mips*) right=mipsel ;;
	armv*) right=armv7 ;;
	*) right=aarch64 ;;
	esac
	refuse "BuketMatik: this package is built for @CPU@ receivers and cannot run on this one ($machine).
Nothing was installed. Remove it from the list: opkg remove @PACKAGE@
and install buketmatik_$right.ipk from @RELEASES@" \
"BuketMatik: bu paket @CPU@ işlemcili kutular içindir, bu kutuda ($machine) çalışmaz.
Hiçbir şey kurulmadı. Paketi listeden kaldırın: opkg remove @PACKAGE@
ve şu paketi kurun: buketmatik_$right.ipk, adres: @RELEASES@" \
"BuketMatik: Dieses Paket ist für @CPU@-Receiver gebaut und läuft auf diesem ($machine) nicht.
Es wurde nichts installiert. Aus der Liste entfernen: opkg remove @PACKAGE@
und buketmatik_$right.ipk installieren, von @RELEASES@"
	;;
*)
	refuse "BuketMatik does not run on this receiver's processor ($machine). It needs MIPS, ARMv7 or ARM64." \
"BuketMatik bu kutunun işlemcisinde ($machine) çalışmaz. MIPS, ARMv7 veya ARM64 gerekir." \
"BuketMatik läuft nicht auf dem Prozessor dieses Receivers ($machine). Es braucht MIPS, ARMv7 oder ARM64."
	;;
esac
`

// checkKernel: Go programs need Linux 3.2. A kernel that counts in a way
// not understood here gets its chance.
const checkKernel = `kernel=$(uname -r)
major=${kernel%%.*}
minor=${kernel#*.}
minor=${minor%%[!0-9]*}
case "$major:$minor" in
[0-9]*:[0-9]*)
	if [ "$major" -lt 3 ] 2>/dev/null || { [ "$major" -eq 3 ] && [ "$minor" -lt 2 ]; } 2>/dev/null; then
		refuse "BuketMatik needs an image with Linux 3.2 or newer; this one has $kernel. Nothing was installed." \
"BuketMatik için Linux 3.2 veya daha yeni bir imaj gerekir; bu imajda $kernel var. Hiçbir şey kurulmadı." \
"BuketMatik braucht ein Image mit Linux 3.2 oder neuer; dieses hat $kernel. Es wurde nichts installiert."
	fi
	;;
esac
`

// checkSpace: a flash that runs full in the middle of unpacking leaves a
// broken installation, and Enigma2 loses its settings the next time it
// saves them. Most images compress their flash, so df promises less than
// fits: only half of the size is insisted on.
const checkSpace = `kilobytes() {
	case "$1" in
	'' | *[!0-9]*) echo "$2" ;;
	*) echo "$1" ;;
	esac
}
free=$(kilobytes "$(df -k -P /usr 2>/dev/null | tail -n 1 | awk '{ print $4 }')" 999999)
old=$(kilobytes "$(du -k /usr/bin/buketmatik 2>/dev/null | awk '{ print $1 }')" 0)
free=$((free + old))
if [ $free -lt $((@SIZE@ / 2)) ]; then
	refuse "BuketMatik needs about $((@SIZE@ / 1024)) MB on the receiver's flash, but only $((free / 1024)) MB are free. Nothing was installed. Remove plugins you do not use and try again." \
"BuketMatik için kutunun belleğinde yaklaşık $((@SIZE@ / 1024)) MB gerekir, ama yalnızca $((free / 1024)) MB boş. Hiçbir şey kurulmadı. Kullanmadığınız eklentileri kaldırıp yeniden deneyin." \
"BuketMatik braucht etwa $((@SIZE@ / 1024)) MB im Flash-Speicher des Receivers, frei sind nur $((free / 1024)) MB. Es wurde nichts installiert. Bitte nicht benutzte Plugins entfernen und erneut versuchen."
elif [ $free -lt $((@SIZE@ + 2048)) ]; then
	say "BuketMatik: the receiver's flash is almost full ($((free / 1024)) MB free)." \
"BuketMatik: kutunun belleği neredeyse dolu ($((free / 1024)) MB boş)." \
"BuketMatik: Der Flash-Speicher des Receivers ist fast voll ($((free / 1024)) MB frei)."
fi
`

// bootLinks: started at boot and stopped at shutdown, also on images
// without update-rc.d and in one that is being built.
const bootLinks = `boot_links() {
	for link in 2/S95 3/S95 4/S95 5/S95 0/K05 1/K05 6/K05; do
		folder=$1/etc/rc${link%/*}.d
		[ -d "$folder" ] || continue
		found=
		for l in "$folder"/[SK][0-9][0-9]buketmatik; do
			{ [ -h "$l" ] || [ -e "$l" ]; } && found=1
		done
		[ -n "$found" ] || ln -s ../init.d/buketmatik "$folder/${link#*/}buketmatik"
	done
}
`

// systemdRunning is true on DreamOS: systemd runs and the package's unit
// is used instead of the init script.
const systemdRunning = `systemd_running() {
	[ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1
}
`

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
	say "BuketMatik: settings taken over from /etc/dreaminator (the old folder is kept)." \
"BuketMatik: ayarlar /etc/dreaminator klasöründen alındı (eski klasör duruyor)." \
"BuketMatik: Einstellungen aus /etc/dreaminator übernommen (der alte Ordner bleibt)."
fi
`

const extensions = `/enigma2/python/Plugins/Extensions`

// pluginFolders: modules Python compiled for an older version would be
// loaded in place of ones that are gone. Some 64-bit images look for
// plugins in /usr/lib64.
const pluginFolders = `for plugin in BuketMatik BuketMatikEPG; do
	folder=/usr/lib` + extensions + `/$plugin
	rm -rf "$folder"/*.pyc "$folder"/*.pyo "$folder"/__pycache__
	if [ -d /usr/lib64` + extensions + ` ] && [ ! -e /usr/lib64` + extensions + `/$plugin/plugin.py ]; then
		ln -s "$folder" /usr/lib64` + extensions + `/$plugin
	fi
done
`

// installedMark tells the service that this is its first start after an
// installation: it then makes Enigma2 load the plugin, and on a new one
// installs ServiceApp and EPGImport from the image's feed.
const installedMark = `mkdir -p /etc/buketmatik
kind=new
[ -e /etc/buketmatik/state.json ] && kind=update
echo $kind >/etc/buketmatik/.installed
`

const startSysv = `update-rc.d buketmatik defaults 95 >/dev/null 2>&1
boot_links ""
/etc/init.d/buketmatik restart
`

const startDeb = `if systemd_running; then
	systemctl daemon-reload >/dev/null 2>&1
	systemctl enable buketmatik.service >/dev/null 2>&1
	systemctl restart buketmatik.service
else
	update-rc.d buketmatik defaults 95 >/dev/null 2>&1
	boot_links ""
	/etc/init.d/buketmatik restart
fi
`

// welcome tells what really runs. The password stays out of it: graphical
// installers keep this output in log files. installer.sh says all this
// itself (BUKETMATIK_QUIET).
const welcome = `[ -n "$BUKETMATIK_QUIET" ] && exit 0
if running=$(/usr/bin/buketmatik -ping 2>/dev/null); then
	address=${running#* }
	say "BuketMatik ${running%% *} is running. Open $address in a browser.
User: admin. The password is on the TV: Plugins, BuketMatik (and in /etc/buketmatik/web-password)." \
"BuketMatik ${running%% *} çalışıyor. Tarayıcıda açın: $address
Kullanıcı adı: admin. Şifre TV'de: Eklentiler, BuketMatik (ve /etc/buketmatik/web-password dosyasında)." \
"BuketMatik ${running%% *} läuft. Im Browser öffnen: $address
Benutzer: admin. Das Passwort steht auf dem Fernseher: Erweiterungen, BuketMatik (und in /etc/buketmatik/web-password)."
	[ $kind = new ] || say "Restart the TV's interface once: until then the TV runs the plugin from before the update." \
"TV arayüzünü bir kez yeniden başlatın: TV o zamana kadar güncellemeden önceki eklentiyi kullanır." \
"Die Oberfläche des Receivers einmal neu starten: Bis dahin läuft am Fernseher das Plugin von vor dem Update."
else
	say "BuketMatik is installed, but its service does not answer yet. The last lines of /tmp/buketmatik.log:" \
"BuketMatik kuruldu, ama servisi henüz yanıt vermiyor. /tmp/buketmatik.log dosyasının son satırları:" \
"BuketMatik ist installiert, aber sein Dienst antwortet noch nicht. Die letzten Zeilen von /tmp/buketmatik.log:"
	tail -n 5 /tmp/buketmatik.log 2>/dev/null
fi
exit 0
`

// removed cleans up behind the package manager. Python's compiled files are
// not in its list, and Enigma2 on Python 2 still loads a plugin of which
// only they are left. Old opkg versions call postrm without an argument,
// for an upgrade as well: there the program is still in place.
const removed = `case "$1" in
remove | purge | '') ;;
*) exit 0 ;;
esac
[ -e /usr/bin/buketmatik ] && exit 0
update-rc.d -f buketmatik remove >/dev/null 2>&1
rm -f /etc/rc[0-6S].d/[SK][0-9][0-9]buketmatik
for lib in /usr/lib /usr/lib64; do
	rm -rf $lib` + extensions + `/BuketMatik $lib` + extensions + `/BuketMatikEPG
done
rm -f /var/run/buketmatik.pid /var/run/buketmatik.stopped /tmp/buketmatik.log
`

// takeOut is run before the files go: the lists, the guide source and the
// logos leave the TV, and dead entries with them. The settings stay, and
// with them the wish to see the lists: installed again, BuketMatik sends
// them back to the TV.
const takeOut = `	/usr/bin/buketmatik -cleanup >/dev/null 2>&1
`

func maintainerScripts(format string, cpu CPU, sizeKB int64) []script {
	fill := strings.NewReplacer("@CPU@", cpu.Name, "@MACHINES@", cpu.Machines, "@PACKAGE@", PackageName,
		"@RELEASES@", homepage+"/releases/latest", "@SIZE@", strconv.FormatInt(sizeKB, 10)).Replace
	start, inOfflineImage := startSysv, ""
	stop := `/etc/init.d/buketmatik stop
if [ "$1" = remove ]; then
` + takeOut + `fi
exit 0
`
	after := "exit 0\n"
	if format == "deb" {
		start = startDeb
		inOfflineImage = `	mkdir -p "$D/etc/systemd/system/multi-user.target.wants"
	ln -sf /lib/systemd/system/buketmatik.service "$D/etc/systemd/system/multi-user.target.wants/buketmatik.service"
`
		stop = systemdRunning + `if systemd_running; then
	systemctl stop buketmatik.service >/dev/null 2>&1
	case "$1" in
	remove | deconfigure) systemctl disable buketmatik.service >/dev/null 2>&1 ;;
	esac
else
	/etc/init.d/buketmatik stop
fi
if [ "$1" = remove ]; then
` + takeOut + `fi
exit 0
`
		after = systemdRunning + `if systemd_running; then
	systemctl daemon-reload >/dev/null 2>&1
fi
[ "$1" = purge ] && rm -rf /etc/buketmatik /etc/enigma2/buketmatik-backup.zip
exit 0
`
	}
	return []script{
		{"preinst", scriptHead + offline + sayFunction + refuseFunction + fill(checkCPU+checkKernel+checkSpace) + "exit 0\n"},
		{"postinst", scriptHead + bootLinks + `if [ -n "$D" ]; then
	boot_links "$D"
` + inOfflineImage + `	exit 0
fi
` + systemdRunning + sayFunction + `case "$1" in
abort-*) # another package's or our own installation failed: go on as before
	/etc/init.d/buketmatik start
	exit 0
	;;
esac
` + migrate + pluginFolders + installedMark + start + welcome},
		{"prerm", scriptHead + offline + stop},
		{"postrm", scriptHead + offline + removed + after},
	}
}
