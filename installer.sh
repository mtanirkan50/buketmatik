#!/bin/sh
# BuketMatik installer for Enigma2 receivers.
#
#   wget -qO- https://raw.githubusercontent.com/mtanirkan50/buketmatik/main/installer.sh | sh
#   curl -fsSL https://raw.githubusercontent.com/mtanirkan50/buketmatik/main/installer.sh | sh
#
#   sh installer.sh              install or update
#   sh installer.sh uninstall    remove (the settings in /etc/buketmatik stay)
#   ... | sh -s uninstall        the same, piped
#
# It picks the package for the receiver's package manager (opkg: OpenATV,
# OpenPLi, VTi, OpenViX, OpenBH, Egami, PurE2, OpenHDF, ...; dpkg: Dreambox
# DreamOS) and CPU (MIPS, ARMv7, ARM64), downloads it from the latest GitHub
# release, checks it against SHA256SUMS and installs it.
#
# Environment:
#   BUKETMATIK_VERSION   install this release (1.0.0) instead of the latest
#   BUKETMATIK_BASE_URL  download the packages from this address instead
#
# Plain POSIX sh: runs on busybox ash and dash.

PATH="${PATH:+$PATH:}/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
export PATH

REPO=mtanirkan50/buketmatik
PACKAGE=enigma2-plugin-extensions-buketmatik
RELEASES=https://github.com/$REPO/releases/latest
DATA=/etc/buketmatik

say() {
	printf '%s\n' "$*"
}

die() {
	printf 'BuketMatik: %s\n' "$*" >&2
	exit 1
}

have() {
	command -v "$1" >/dev/null 2>&1
}

usage() {
	say "usage: sh installer.sh [install|uninstall]"
}

need_root() {
	uid=$(id -u 2>/dev/null) || uid=0
	[ "$uid" = 0 ] || die "please run the installer as root (log in to the receiver as root)."
}

# FORMAT: ipk for opkg images, deb for DreamOS.
detect_format() {
	if have opkg; then
		FORMAT=ipk
	elif have dpkg; then
		FORMAT=deb
	else
		die "neither opkg nor dpkg was found: this does not look like an Enigma2 receiver."
	fi
}

# ASSET: the release file for this receiver. The service is one static
# program, so the kernel's CPU decides; dpkg only installs packages of its
# own architecture, so DreamOS asks dpkg.
detect_asset() {
	machine=$(uname -m 2>/dev/null)
	case "$machine" in
	mips*) cpu=mipsel deb=mipsel ;;
	armv6* | armv7* | armv8l | arm) cpu=armv7 deb=armhf ;;
	aarch64 | arm64) cpu=aarch64 deb=arm64 ;;
	*) die "this receiver's CPU ($machine) is not supported; BuketMatik runs on MIPS, ARMv7 and ARM64 receivers." ;;
	esac
	if [ "$FORMAT" = deb ]; then
		arch=$(dpkg --print-architecture 2>/dev/null)
		case "$arch" in
		mipsel | armhf | arm64) deb=$arch ;;
		'') ;;
		*) die "dpkg architecture $arch is not supported; BuketMatik has packages for mipsel, armhf and arm64." ;;
		esac
		ASSET=buketmatik_$deb.deb
	else
		ASSET=buketmatik_$cpu.ipk
	fi
}

base_url() {
	if [ -n "$BUKETMATIK_BASE_URL" ]; then
		BASE=${BUKETMATIK_BASE_URL%/}
	elif [ -n "$BUKETMATIK_VERSION" ]; then
		BASE=https://github.com/$REPO/releases/download/v${BUKETMATIK_VERSION#v}
	else
		BASE=$RELEASES/download
	fi
}

# no_tls: the downloader cannot speak https at all (busybox wget of older
# images, curl without TLS).
no_tls() {
	grep -qi -e 'not an http or ftp url' -e 'ssl_client' -e 'openssl' -e 'https support not compiled' \
		-e 'protocol.*https.*not supported' -e 'unsupported scheme' "$WORK/error" 2>/dev/null
}

insecure_warning() {
	say "Warning: the receiver could not verify GitHub's certificate (its CA certificates are probably out of date)."
	say "         Downloading again without certificate verification."
}

# fetch URL FILE: curl, else wget. When the receiver's CA certificates are too
# old to verify GitHub, the download is repeated without verification (the
# documented fallback); a downloader without https support is reported.
fetch() {
	rm -f "$2"
	tried=
	if have curl; then
		tried=1
		curl -fsSL --retry 2 -o "$2" "$1" 2>"$WORK/error" </dev/null
		rc=$?
		[ $rc = 0 ] && return 0
		case $rc in
		35 | 51 | 58 | 60 | 77 | 83)
			insecure_warning
			curl -fsSL --retry 2 -k -o "$2" "$1" 2>"$WORK/error" </dev/null && return 0
			;;
		esac
		no_tls || return 1
		NO_TLS=1 # perhaps wget can
	fi
	if have wget; then
		tried=1
		wget -q -O "$2" "$1" 2>"$WORK/error" </dev/null
		rc=$?
		[ $rc = 0 ] && return 0
		if no_tls; then
			NO_TLS=1
			return 1
		fi
		if [ $rc = 5 ] || grep -qi certificate "$WORK/error" 2>/dev/null; then
			insecure_warning
			wget -q --no-check-certificate -O "$2" "$1" 2>"$WORK/error" </dev/null && return 0
		fi
		return 1
	fi
	[ -n "$tried" ] || NO_DOWNLOADER=1
	return 1
}

explain_download_failure() {
	if [ -n "$NO_TLS" ] || [ -n "$NO_DOWNLOADER" ]; then
		if [ -n "$NO_DOWNLOADER" ]; then
			say "Neither curl nor wget is installed on this receiver." >&2
		else
			say "The download tool of this receiver (often busybox wget on older images) cannot open" >&2
			say "https:// addresses, and GitHub only serves those." >&2
		fi
		say "Either install a downloader with https support from the image's feed and run the installer again:" >&2
		if [ "$FORMAT" = ipk ]; then
			say "    opkg update && opkg install wget      (or: opkg install curl)" >&2
		else
			say "    apt-get update && apt-get install wget" >&2
		fi
		say "or download $ASSET on a computer from $RELEASES," >&2
		say "copy it to /tmp on the receiver (FTP, SCP or USB) and install it with:" >&2
		if [ "$FORMAT" = ipk ]; then
			say "    opkg install /tmp/$ASSET" >&2
		else
			say "    dpkg -i /tmp/$ASSET" >&2
		fi
	else
		[ -s "$WORK/error" ] && sed 's/^/    /' "$WORK/error" >&2
		say "Check the receiver's internet connection, or download $ASSET from $RELEASES by hand." >&2
	fi
	exit 1
}

# verify FILE: the download is a package, and the one SHA256SUMS lists.
verify() {
	magic=$(dd if="$1" bs=7 count=1 2>/dev/null)
	[ "$magic" = '!<arch>' ] || die "the download is not a package (an error page?); please try again."
	have sha256sum || return 0
	if ! fetch "$BASE/SHA256SUMS" "$WORK/SHA256SUMS"; then
		say "Note: this release has no SHA256SUMS; the checksum is not checked."
		return 0
	fi
	want=$(awk -v f="$ASSET" '$2 == f || $2 == "*" f { print $1; exit }' "$WORK/SHA256SUMS")
	if [ -z "$want" ]; then
		say "Note: SHA256SUMS does not list $ASSET; the checksum is not checked."
		return 0
	fi
	set -- $(sha256sum "$1")
	[ "$1" = "$want" ] || die "the checksum of $ASSET does not match SHA256SUMS: the download is damaged; please try again."
	say "Checksum OK."
}

receiver_ip() {
	ip -4 addr show 2>/dev/null | sed -n 's/.*inet \([0-9.]*\).*/\1/p' | grep -v '^127\.' | head -n 1
}

do_install() {
	need_root
	detect_format
	detect_asset
	base_url
	WORK=$(mktemp -d "${TMPDIR:-/tmp}/buketmatik.XXXXXX" 2>/dev/null) || {
		WORK=${TMPDIR:-/tmp}/buketmatik.$$
		mkdir -p "$WORK" || die "cannot create a temporary folder in ${TMPDIR:-/tmp}."
	}
	trap 'rm -rf "$WORK"' EXIT
	trap 'exit 1' INT TERM HUP

	say "BuketMatik: $FORMAT package for $(uname -m) receivers: $ASSET"
	say "Downloading $BASE/$ASSET"
	FILE=$WORK/$ASSET
	fetch "$BASE/$ASSET" "$FILE" || explain_download_failure
	verify "$FILE"

	if [ "$FORMAT" = ipk ]; then
		# The package recommends ServiceApp and EPGImport from the image's
		# feed; opkg finds them only with fresh package lists.
		say "Updating the package lists (opkg update)..."
		opkg update </dev/null >/dev/null 2>&1 || say "Note: opkg update failed; ServiceApp and EPGImport may be skipped."
		opkg install --force-reinstall "$FILE" </dev/null || die "opkg could not install $ASSET (see the messages above)."
	else
		if ! dpkg -i "$FILE" </dev/null; then
			have apt-get || die "dpkg could not install $ASSET (see the messages above)."
			apt-get -f -y install </dev/null || die "dpkg could not install $ASSET (see the messages above)."
		fi
	fi

	# The service writes its web password when it first starts.
	i=0
	while [ ! -s "$DATA/web-password" ] && [ $i -lt 10 ]; do
		sleep 1
		i=$((i + 1))
	done
	version=$(/usr/bin/buketmatik -version 2>/dev/null)
	address=$(receiver_ip)
	say ""
	say "BuketMatik ${version:+$version }is installed."
	say "Web interface: http://${address:-<receiver-ip>}:8088"
	say "User: admin   Password: in $DATA/web-password  (show it with: cat $DATA/web-password)"
	say "Restart the GUI to see BuketMatik in the plugin list; it shows the address and password too."
	say "BuketMatik kuruldu. Web arayuzu: http://${address:-<kutu-ip>}:8088"
	say "Kullanici: admin   Sifre: $DATA/web-password dosyasinda. Eklenti listesi icin arayuzu yeniden baslatin."
}

do_uninstall() {
	need_root
	detect_format
	if [ "$FORMAT" = ipk ]; then
		opkg remove "$PACKAGE" </dev/null || die "opkg could not remove $PACKAGE."
	else
		dpkg -r "$PACKAGE" </dev/null || die "dpkg could not remove $PACKAGE."
	fi
	say "BuketMatik is removed. Its settings stay in $DATA (delete the folder to remove them too);"
	say "its channel lists stay in the TV's channel list until you delete them there."
	say "Restart the GUI to remove the plugin from the menus."
}

case "${1:-install}" in
install | update) do_install ;;
uninstall | remove) do_uninstall ;;
-h | --help | help) usage ;;
*)
	usage >&2
	exit 2
	;;
esac
