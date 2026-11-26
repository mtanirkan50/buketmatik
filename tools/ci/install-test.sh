#!/bin/sh
# install-test.sh deb|ipk PACKAGE — run as root on an ARM64 Linux machine.
#
# Installs a BuketMatik package the way a receiver does, over a former
# Dreaminator installation, checks the running service and the takeover of
# the old settings, then removes it again:
#   deb  dpkg -i / dpkg -r with the real dpkg (on the CI host: systemd)
#   ipk  unpack the files and run the maintainer scripts by hand, like opkg
#        (in a debian container: sysvinit-style, busybox sh as /bin/sh when
#        available)
set -eu

format=$1
pkg=$2
base=http://127.0.0.1:8088

fail() {
	echo "FAIL: $*" >&2
	tail -n 40 /tmp/buketmatik.log >&2 2>/dev/null || true
	exit 1
}

http() {
	curl -fsS --max-time 10 "$@"
}

wait_for_service() {
	i=0
	until http "$base/api/state" >/dev/null 2>&1; do
		i=$((i + 1))
		[ $i -lt 60 ] || fail "the service does not answer on $base"
		sleep 1
	done
}

# services: how many BuketMatik processes run (also after the binary was
# deleted, "/usr/bin/buketmatik (deleted)").
services() {
	n=0
	for exe in /proc/[0-9]*/exe; do
		case "$(readlink "$exe" 2>/dev/null)" in
		/usr/bin/buketmatik*) n=$((n + 1)) ;;
		esac
	done
	echo $n
}

# A former Dreaminator installation: its settings and an init script that
# notes being stopped.
mkdir -p /etc/dreaminator/channels /etc/init.d
echo '{}' >/etc/dreaminator/state.json
echo oldpassword >/etc/dreaminator/web-password
echo '[]' >/etc/dreaminator/channels/s1.json
cat >/etc/init.d/dreaminator <<'EOF'
#!/bin/sh
echo "$1" >>/tmp/dreaminator-init.log
EOF
chmod 755 /etc/init.d/dreaminator
rm -f /tmp/dreaminator-init.log

case "$format" in
deb)
	dpkg -i "$pkg"
	dpkg -s enigma2-plugin-extensions-buketmatik | grep -q '^Status: install ok installed' || fail "dpkg does not list the package"
	;;
ipk)
	dpkg-deb -x "$pkg" /
	control=$(mktemp -d)
	dpkg-deb -e "$pkg" "$control"
	"$control/postinst" configure
	;;
*)
	fail "unknown format $format"
	;;
esac

wait_for_service
grep -qx stop /tmp/dreaminator-init.log || fail "the old Dreaminator service was not stopped"
[ "$(cat /etc/buketmatik/web-password)" = oldpassword ] || fail "the old web password was not taken over"
[ -f /etc/buketmatik/channels/s1.json ] || fail "the old playlists were not taken over"
[ -f /etc/dreaminator/state.json ] || fail "the old settings folder was not kept"
[ "$(/usr/bin/buketmatik -version)" = "$(sed -n 's/^VERSION ?= //p' Makefile)" ] || fail "wrong version"

if [ -d /run/systemd/system ]; then
	systemctl is-active --quiet buketmatik.service || fail "buketmatik.service is not active"
	systemctl is-enabled --quiet buketmatik.service || fail "buketmatik.service does not start at boot"
fi

# The plugin's restart button runs the init script; on systemd it forwards,
# so there is still exactly one service.
/etc/init.d/buketmatik restart
sleep 2
wait_for_service
[ "$(services)" -eq 1 ] || fail "$(services) services after a restart, want 1"

# Without OpenWebif (nothing on port 80 in the container) the lists are
# reloaded by the Enigma2 plugin: its watcher reads the request.
if [ "$format" = ipk ]; then
	http "$base/api/reload-request" | grep -q '"pending":0' || fail "reload request before apply"
	http -X POST "$base/api/apply" >/dev/null || fail "apply without OpenWebif"
	request=$(http "$base/api/reload-request" | sed -n 's/.*"pending":\([0-9]*\).*/\1/p')
	[ "${request:-0}" -gt 0 ] || fail "no reload request for the plugin"
	http -X POST -H 'Content-Type: application/json' -d "{\"done\":$request}" "$base/api/reload-request" | grep -q '"pending":0' ||
		fail "the plugin's acknowledgement was not taken"
fi

case "$format" in
deb)
	dpkg -r enigma2-plugin-extensions-buketmatik
	if [ -d /run/systemd/system ]; then
		systemctl is-enabled --quiet buketmatik.service 2>/dev/null && fail "buketmatik.service still enabled"
		[ ! -e /lib/systemd/system/buketmatik.service ] || fail "unit left behind"
	fi
	;;
ipk)
	"$control/prerm" remove
	"$control/postrm" remove
	;;
esac
sleep 2
[ "$(services)" -eq 0 ] || fail "the service still runs after removal"
[ -f /etc/buketmatik/web-password ] || fail "removal deleted the settings"
echo "OK: $format package installed, took over Dreaminator, ran, restarted and was removed"
