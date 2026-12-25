#!/bin/sh
# install-test.sh deb|opkg|ipk PACKAGE [OLDER-PACKAGE] — run as root on an
# ARM64 Linux machine or in a container that may be thrown away.
#
# Installs a BuketMatik package the way a receiver does, over a former
# Dreaminator installation and, when given, over an older BuketMatik; checks
# the running service, the settings taken over, a crash, a restart and a
# self-update, then removes it again:
#   deb   the real dpkg, the update by installer.sh (on the CI host: systemd)
#   opkg  a real opkg (OpenWrt's with busybox, or one built from source)
#   ipk   unpack the files and run the maintainer scripts by hand (in a
#         Debian container: sysvinit, busybox sh as /bin/sh)
set -eu

format=$1
pkg=$2
older=${3:-}
base=http://127.0.0.1:8088
name=enigma2-plugin-extensions-buketmatik
version=$(sed -n 's/^VERSION ?= //p' Makefile)
extensions=/usr/lib/enigma2/python/Plugins/Extensions

fail() {
	echo "FAIL: $*" >&2
	tail -n 40 /tmp/buketmatik.log >&2 2>/dev/null || true
	exit 1
}

step() {
	echo "== $*"
}

have() {
	command -v "$1" >/dev/null 2>&1
}

# get PATH: OpenWrt has only a small wget.
get() {
	if have curl; then curl -fsS --max-time 10 "$base$1"; else wget -q -T 10 -O - "$base$1"; fi
}

post() {
	curl -fsS --max-time 20 -X POST -H 'Content-Type: application/json' -d "$2" "$base$1"
}

# wait_for VERSION: the service answers, and it is this one.
wait_for() {
	i=0
	until get /api/summary 2>/dev/null | grep -q "\"version\":\"$1\""; do
		i=$((i + 1))
		[ $i -lt 60 ] || fail "version $1 does not answer on $base"
		sleep 1
	done
}

# services: how many BuketMatik processes run (also after the program was
# deleted, "/usr/bin/buketmatik (deleted)").
services() {
	n=0
	for process in /proc/[0-9]*; do
		case "$(readlink "$process/exe" 2>/dev/null)" in
		/usr/bin/buketmatik*)
			n=$((n + 1))
			pid=${process#/proc/}
			;;
		esac
	done
}

one_service() {
	services
	[ $n -eq 1 ] || fail "$n services $1, want 1"
}

# lists_on_tv: Enigma2's list of lists names ours.
lists_on_tv() {
	i=0
	until grep -q buketmatik /etc/enigma2/bouquets.tv; do
		i=$((i + 1))
		[ $i -lt 90 ] || fail "no lists on the TV $1"
		sleep 1
	done
}

# by_hand: what opkg does with a package, in its order.
by_hand() {
	control=$(mktemp -d)
	dpkg-deb -e "$1" "$control"
	"$control/preinst" install
	dpkg-deb -x "$1" /
	"$control/postinst" configure
}

install_package() {
	case "$format" in
	deb) dpkg -i "$1" ;;
	opkg) opkg install "$1" ;;
	ipk) by_hand "$1" ;;
	*) fail "unknown format $format" ;;
	esac
}

# A former Dreaminator installation: its settings and an init script that
# notes being stopped. And the receiver's own channel lists.
mkdir -p /etc/dreaminator/channels /etc/init.d /etc/rc3.d /etc/enigma2 /etc/epgimport
echo '{}' >/etc/dreaminator/state.json
echo oldpassword >/etc/dreaminator/web-password
echo '[]' >/etc/dreaminator/channels/s1.json
cat >/etc/init.d/dreaminator <<'END'
#!/bin/sh
echo "$1" >>/tmp/dreaminator-init.log
END
chmod 755 /etc/init.d/dreaminator
rm -f /tmp/dreaminator-init.log
cat >/etc/enigma2/bouquets.tv <<'END'
#NAME User - bouquets (TV)
#SERVICE 1:7:1:0:0:0:0:0:0:0:FROM BOUQUET "userbouquet.favourites.tv" ORDER BY bouquet
END
cp /etc/enigma2/bouquets.tv /tmp/bouquets.before
mkdir -p /var/run /var/lock /var/lib/opkg/lists # made by the boot scripts, which do not run in a container

if [ -n "$older" ]; then
	step "the version before"
	install_package "$older"
	before=$(/usr/bin/buketmatik -version)
	case "$before" in
	1.0.*)
		# Its init script wants a start-stop-daemon with -N, which a small
		# busybox does not have: there it never ran, and the update has to
		# make it work.
		start-stop-daemon --help 2>&1 | grep -q -e -N || before=
		;;
	esac
	if [ -n "$before" ]; then
		wait_for "$before"
		one_service "of the version before"
	else
		services
		[ $n -eq 0 ] || fail "$n services of the version before, which cannot start here"
	fi
	step "update to $version"
	if [ "$format" = deb ]; then
		echo '<config><language>de</language></config>' >/tmp/my-config.xml
		(cd "$(dirname "$pkg")" && exec python3 -m http.server 9000 --bind 127.0.0.1 >/dev/null 2>&1) &
		server=$!
		sleep 2
		BUKETMATIK_BASE_URL=http://127.0.0.1:9000 sh installer.sh --config /tmp/my-config.xml >/tmp/installer.log 2>&1 || {
			cat /tmp/installer.log
			fail "installer.sh"
		}
		kill $server
		cat /tmp/installer.log
		grep -q "BuketMatik $version is installed and running" /tmp/installer.log || fail "installer.sh does not tell the version"
		grep -q oldpassword /tmp/installer.log || fail "installer.sh does not tell the password"
		[ "$(stat -c %a /etc/buketmatik/config.xml)" = 600 ] || fail "others can read the settings file"
	else
		install_package "$pkg"
	fi
else
	step "install $version"
	install_package "$pkg"
fi
wait_for "$version"
one_service "after the installation"
grep -qx stop /tmp/dreaminator-init.log || fail "the old Dreaminator service was not stopped"
[ "$(cat /etc/buketmatik/web-password)" = oldpassword ] || fail "the old web password was not taken over"
[ -f /etc/buketmatik/channels/s1.json ] || fail "the old playlists were not taken over"
[ -f /etc/dreaminator/state.json ] || fail "the old settings folder was not kept"
grep -q "^VERSION = \"$version\"" $extensions/BuketMatik/version.py || fail "the plugin does not know its version"
case "$(/usr/bin/buketmatik -ping)" in
"$version http://"*:8088) ;;
*) fail "-ping says: $(/usr/bin/buketmatik -ping)" ;;
esac

systemd=
if [ -d /run/systemd/system ] && [ "$format" = deb ]; then
	systemd=1
	systemctl is-active --quiet buketmatik.service || fail "buketmatik.service is not active"
	systemctl is-enabled --quiet buketmatik.service || fail "buketmatik.service does not start at boot"
else
	ls /etc/rc3.d/S[0-9][0-9]buketmatik >/dev/null || fail "the service does not start at boot"
fi
[ "$(awk '{ print $19 }' "/proc/$pid/stat")" = 10 ] || fail "the service runs with priority $(awk '{ print $19 }' "/proc/$pid/stat"), want 10"

step "a crash"
kill -9 "$pid"
sleep 1
wait_for "$version"
one_service "after a crash"

step "restart"
/etc/init.d/buketmatik restart
wait_for "$version"
one_service "after a restart"
/etc/init.d/buketmatik status >/dev/null || fail "status"

step "a playlist whose lists reach the TV by themselves"
cat >/tmp/list.m3u <<'END'
#EXTM3U
#EXTINF:-1 group-title="News",One
http://127.0.0.1:9/one.ts
END
if have curl; then
	# Without OpenWebif the lists are reloaded by the Enigma2 plugin: it
	# asks for its tasks all the time.
	post /api/plugin/poll '{}' | grep -q '"pending":0' || fail "tasks for the plugin before anything was sent"
	post /api/sources '{"type":"m3u","name":"Test","url":"file:///tmp/list.m3u","auto":{"enabled":true}}' >/dev/null || fail "adding a playlist"
	task=0
	i=0
	until [ "${task:-0}" -gt 0 ]; do
		i=$((i + 1))
		[ $i -lt 30 ] || fail "the plugin is not asked to load the lists"
		sleep 1
		task=$(post /api/plugin/poll '{}' | sed -n 's/.*"pending":\([0-9]*\).*/\1/p')
	done
	grep -q buketmatik /etc/enigma2/bouquets.tv || fail "no lists on the TV"
	post /api/plugin/poll "{\"done\":$task}" | grep -q '"pending":0' || fail "the plugin's answer was not taken"
else
	# OpenWrt's wget sends no JSON: the playlist comes with a settings file.
	cat >/etc/buketmatik/config.xml <<'END'
<config><supplier><name>Test</name><type>m3u</type><m3uurl>file:///tmp/list.m3u</m3uurl><allbouquet>1</allbouquet></supplier></config>
END
	lists_on_tv "from a settings file"
fi

if [ "$format" != ipk ]; then
	# opkg knows this version already, so it is installed by force. Some
	# opkg versions then remove the old package first: the lists come back.
	step "a version that installs itself"
	dir=$(mktemp -d)
	file=$dir/${pkg##*/}
	cp "$pkg" "$file"
	cp /usr/bin/buketmatik "$dir/updater"
	commands="\"install\":[\"dpkg\",\"-i\",\"$file\"]"
	[ "$format" = deb ] || commands="\"install\":[\"opkg\",\"install\",\"$file\"],\"again\":[\"opkg\",\"install\",\"--force-reinstall\",\"$file\"]"
	cat >"$dir/plan.json" <<END
{"package":"$file",$commands,"from":"$version","to":"$version","summary":"$base/api/summary",
 "status":"/etc/buketmatik/update.json","binary":"/usr/bin/buketmatik","init":"/etc/init.d/buketmatik","dir":"$dir"}
END
	echo "# from before" >>$extensions/BuketMatik/version.py
	"$dir/updater" -apply-update "$dir/plan.json" || fail "the update did not install itself"
	grep -q '"state":"done"' /etc/buketmatik/update.json || fail "update: $(cat /etc/buketmatik/update.json)"
	if grep -q "from before" $extensions/BuketMatik/version.py; then fail "the update installed nothing"; fi
	one_service "after a self-update"
	lists_on_tv "after a self-update"

	if [ "$format" = opkg ] && have curl; then
		step "the installer, for the version that is installed already"
		echo "# from before" >>$extensions/BuketMatik/version.py
		BUKETMATIK_BASE_URL=file://$PWD/$(dirname "$pkg") sh installer.sh >/tmp/installer.log 2>&1 || {
			cat /tmp/installer.log
			fail "installer.sh"
		}
		cat /tmp/installer.log
		if grep -q "from before" $extensions/BuketMatik/version.py; then fail "the installer installed nothing"; fi
		one_service "after the installer"
	fi
fi

step "stop"
/etc/init.d/buketmatik stop
sleep 7
services
[ $n -eq 0 ] || fail "the service came back after stop"
/etc/init.d/buketmatik start
wait_for "$version"

step "remove"
# Enigma2 on Python 2 keeps compiled files next to the sources.
touch $extensions/BuketMatik/plugin.pyo
case "$format" in
deb) dpkg -r $name ;;
opkg) opkg remove $name ;;
ipk)
	"$control/prerm" remove
	rm -f /usr/bin/buketmatik
	"$control/postrm" remove
	;;
esac
sleep 2
services
[ $n -eq 0 ] || fail "the service still runs after the removal"
[ ! -e $extensions/BuketMatik ] || fail "Enigma2 still finds the plugin: $(ls $extensions/BuketMatik)"
[ -f /etc/buketmatik/web-password ] || fail "the removal deleted the settings"
cmp /etc/enigma2/bouquets.tv /tmp/bouquets.before || fail "the receiver's own channel lists changed: $(cat /etc/enigma2/bouquets.tv)"
if ls /etc/enigma2/*buketmatik* 2>/dev/null | grep -v backup; then fail "lists left on the TV"; fi
if ls /etc/rc3.d/*buketmatik 2>/dev/null; then fail "still started at boot"; fi
if [ -n "$systemd" ]; then
	if systemctl is-enabled --quiet buketmatik.service 2>/dev/null; then fail "buketmatik.service still enabled"; fi
	[ ! -e /lib/systemd/system/buketmatik.service ] || fail "unit left behind"
fi
echo "OK: $format package installed, updated, restarted and removed"
