#!/bin/sh
# BuketMatik installer for Enigma2 receivers.
#
#   wget -qO- https://github.com/mtanirkan50/buketmatik/releases/latest/download/installer.sh | sh
#   curl -fsSL https://github.com/mtanirkan50/buketmatik/releases/latest/download/installer.sh | sh
#
#   sh installer.sh                    install or update
#   sh installer.sh --config FILE      the same with a settings file (config.xml), also an address
#   sh installer.sh uninstall          remove; the settings in /etc/buketmatik stay
#   sh installer.sh uninstall --purge  remove everything
#   ... | sh -s -- --config FILE       the same, piped
#
# It picks the package for the receiver's package manager (opkg: OpenATV,
# OpenPLi, VTi, OpenViX, OpenBH, Egami, PurE2, OpenHDF, ...; dpkg: Dreambox
# DreamOS) and CPU (MIPS, ARMv7, ARM64), downloads it from the latest GitHub
# release, checks it against SHA256SUMS and installs it. The service does
# the rest by itself: it applies the settings file, sends the lists to the
# TV and installs ServiceApp and EPGImport from the image's feed.
#
# Environment:
#   BUKETMATIK_CONFIG    like --config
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
CONFIG=$BUKETMATIK_CONFIG

language=$(sed -n -e 's/^config\.osd\.language=//p' -e 's/^config\.misc\.locale=//p' /etc/enigma2/settings 2>/dev/null | tail -n 1)

# say ENGLISH TURKISH GERMAN: in the language of the TV menus.
say() {
	case "$language" in
	tr*) printf '%s\n' "${2-$1}" ;;
	de*) printf '%s\n' "${3-$1}" ;;
	*) printf '%s\n' "$1" ;;
	esac
}

die() {
	say "BuketMatik: $1" "BuketMatik: ${2-$1}" "BuketMatik: ${3-$1}" >&2
	exit 1
}

have() {
	command -v "$1" >/dev/null 2>&1
}

usage() {
	say "usage: sh installer.sh [install] [--config FILE]
       sh installer.sh uninstall [--purge]"
}

need_root() {
	uid=$(id -u 2>/dev/null) || uid=0
	[ "$uid" = 0 ] || die "please run the installer as root (log in to the receiver as root)." \
		"kurulumu root olarak çalıştırın (kutuya root olarak bağlanın)." \
		"bitte als root ausführen (als root am Receiver anmelden)."
}

# FORMAT: ipk for opkg images, deb for DreamOS.
detect_format() {
	if have opkg; then
		FORMAT=ipk
	elif have dpkg; then
		FORMAT=deb
	else
		die "neither opkg nor dpkg was found: this does not look like an Enigma2 receiver." \
			"opkg de dpkg de yok: bu bir Enigma2 kutusuna benzemiyor." \
			"weder opkg noch dpkg gefunden: Das sieht nicht nach einem Enigma2-Receiver aus."
	fi
}

# ASSET: the release file for this receiver. The service is one static
# program, so the kernel's CPU decides; dpkg only installs packages of its
# own architecture, so DreamOS asks dpkg.
detect_asset() {
	machine=$(uname -m 2>/dev/null)
	case "$machine" in
	mips*) cpu=mipsel deb=mipsel ;;
	armv[789]*) cpu=armv7 deb=armhf ;;
	aarch64 | arm64) cpu=aarch64 deb=arm64 ;;
	*) die "this receiver's CPU ($machine) is not supported; BuketMatik runs on MIPS, ARMv7 and ARM64 receivers." \
		"bu kutunun işlemcisi ($machine) desteklenmiyor; BuketMatik MIPS, ARMv7 ve ARM64 kutularda çalışır." \
		"der Prozessor dieses Receivers ($machine) wird nicht unterstützt; BuketMatik läuft auf MIPS, ARMv7 und ARM64." ;;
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

# download TOOL URL FILE [insecure]
download() {
	case "$1" in
	curl) curl -fsSL --retry 2 ${4:+-k} -o "$3" "$2" </dev/null ;;
	wget) wget -q ${4:+--no-check-certificate} -O "$3" "$2" </dev/null ;;
	*)
		"$1" - "$2" "$3" "$4" <<'PYTHON'
import shutil, sys
try:
    from urllib.request import urlopen
except ImportError:
    from urllib2 import urlopen
options = {}
if sys.argv[3]:
    import ssl
    options["context"] = ssl._create_unverified_context()
source = urlopen(sys.argv[1], timeout=60, **options)
with open(sys.argv[2], "wb") as f:
    shutil.copyfileobj(source, f)
PYTHON
		;;
	esac 2>"$WORK/error"
}

# certificate TOOL CODE: the receiver could not verify the server, mostly
# because its CA certificates are years old.
certificate() {
	case "$1:$2" in
	curl:35 | curl:51 | curl:58 | curl:60 | curl:77 | curl:83 | wget:5) return 0 ;;
	esac
	grep -qi 'certificate' "$WORK/error" 2>/dev/null
}

# no_tls: this tool cannot speak https, or no version of it that the server
# still accepts (busybox wget of older images, curl or Python without TLS).
no_tls() {
	grep -qi -e 'not an http or ftp url' -e 'ssl_client' -e 'openssl' -e 'https support not compiled' \
		-e 'protocol.*https.*not supported' -e 'unsupported scheme' -e 'unknown url type' -e '[^a-z]ssl[^a-z]' \
		"$WORK/error" 2>/dev/null
}

# fetch URL FILE with the first tool that can. When the receiver cannot
# verify the server, this and later downloads go without verification (the
# documented fallback).
fetch() {
	TOOLS=
	for tool in curl wget python3 python python2; do
		have "$tool" || continue
		TOOLS=1
		rm -f "$2"
		download "$tool" "$1" "$2" $INSECURE
		rc=$?
		[ $rc = 0 ] && return 0
		if [ -z "$INSECURE" ] && certificate "$tool" $rc; then
			say "Warning: the receiver could not verify GitHub's certificate (its CA certificates are probably out of date).
         Downloading again without certificate verification." \
				"Uyarı: kutu, GitHub'ın sertifikasını doğrulayamadı (kutudaki kök sertifikalar büyük olasılıkla eski).
       Sertifika denetimi olmadan yeniden indiriliyor." \
				"Warnung: Der Receiver konnte das Zertifikat von GitHub nicht prüfen (seine Stammzertifikate sind wohl veraltet).
         Es wird ohne Zertifikatsprüfung noch einmal geladen."
			INSECURE=insecure
			download "$tool" "$1" "$2" insecure && return 0
		fi
		no_tls || return 1
		NO_TLS=1 # perhaps the next tool can
	done
	return 1
}

explain_download_failure() {
	if [ "$FORMAT" = ipk ]; then
		install_tool="opkg update && opkg install wget"
		install_file="opkg install /tmp/$ASSET"
	else
		install_tool="apt-get update && apt-get install wget"
		install_file="dpkg -i /tmp/$ASSET"
	fi
	if [ -z "$TOOLS" ]; then
		say "Neither curl nor wget is installed on this receiver." "Bu kutuda curl da wget de yok." "Auf diesem Receiver fehlen curl und wget." >&2
	elif [ -n "$NO_TLS" ]; then
		say "The download tools of this receiver cannot open https:// addresses, and GitHub only serves those." \
			"Bu kutunun indirme araçları https:// adreslerini açamıyor; GitHub yalnızca onları sunuyor." \
			"Die Download-Programme dieses Receivers können keine https://-Adressen öffnen, und GitHub bietet nur diese an." >&2
	else
		[ -s "$WORK/error" ] && tail -n 3 "$WORK/error" | sed 's/^/    /' >&2
		say "Check the receiver's internet connection and try again." "Kutunun internet bağlantısını kontrol edip yeniden deneyin." \
			"Bitte die Internetverbindung des Receivers prüfen und erneut versuchen." >&2
	fi
	say "Without a download on the receiver: get $ASSET on a computer from
    $RELEASES
copy it to /tmp on the receiver (FTP, SCP or USB stick) and run:
    $install_file" \
		"Kutuda indirmeden kurmak için: $ASSET dosyasını bilgisayarda şu adresten indirin:
    $RELEASES
kutunun /tmp klasörüne kopyalayın (FTP, SCP veya USB bellek) ve şunu çalıştırın:
    $install_file" \
		"Ohne Download am Receiver: $ASSET am Computer laden von
    $RELEASES
nach /tmp auf dem Receiver kopieren (FTP, SCP oder USB-Stick) und ausführen:
    $install_file" >&2
	if [ -z "$TOOLS" ] || [ -n "$NO_TLS" ]; then
		say "Or install a download tool with https and run the installer again:
    $install_tool" \
			"Ya da https destekleyen bir indirme aracı kurup kurulumu yeniden çalıştırın:
    $install_tool" \
			"Oder ein Download-Programm mit https installieren und den Installer noch einmal starten:
    $install_tool" >&2
	fi
	exit 1
}

# sha256 FILE prints the checksum, nothing when no tool can.
sha256() {
	if have sha256sum; then
		sha256sum "$1" | awk '{ print $1; exit }'
	elif have openssl; then
		openssl dgst -sha256 "$1" 2>/dev/null | sed 's/.*= *//'
	else
		for python in python3 python python2; do
			have $python || continue
			$python -c 'import hashlib, sys; print(hashlib.sha256(open(sys.argv[1], "rb").read()).hexdigest())' "$1" 2>/dev/null && break
		done
	fi
}

# verify FILE: the download is a package, and the one SHA256SUMS lists.
verify() {
	magic=$(dd if="$1" bs=7 count=1 2>/dev/null)
	[ "$magic" = '!<arch>' ] || die "the download is not a package (an error page?); please try again." \
		"indirilen dosya bir paket değil (hata sayfası olabilir); lütfen yeniden deneyin." \
		"der Download ist kein Paket (eine Fehlerseite?); bitte erneut versuchen."
	if ! fetch "$BASE/SHA256SUMS" "$WORK/SHA256SUMS"; then
		say "Note: this release has no SHA256SUMS; the checksum is not checked." \
			"Not: bu sürümde SHA256SUMS yok; dosyanın sağlaması denetlenmedi." \
			"Hinweis: Diese Version hat keine SHA256SUMS; die Prüfsumme wird nicht geprüft."
		return 0
	fi
	want=$(awk -v f="$ASSET" '$2 == f || $2 == "*" f { print $1; exit }' "$WORK/SHA256SUMS")
	found=$(sha256 "$1")
	if [ -z "$want" ] || [ -z "$found" ]; then
		say "Note: the checksum of $ASSET cannot be checked here." \
			"Not: $ASSET dosyasının sağlaması burada denetlenemiyor." \
			"Hinweis: Die Prüfsumme von $ASSET lässt sich hier nicht prüfen."
		return 0
	fi
	[ "$found" = "$want" ] || die "the checksum of $ASSET does not match SHA256SUMS: the download is damaged; please try again." \
		"$ASSET dosyasının sağlaması SHA256SUMS ile uyuşmuyor: dosya bozuk indi; lütfen yeniden deneyin." \
		"die Prüfsumme von $ASSET passt nicht zu SHA256SUMS: Der Download ist beschädigt; bitte erneut versuchen."
	say "Checksum OK." "Sağlama doğru." "Prüfsumme in Ordnung."
}

# check_config gets the settings file, before anything is installed.
check_config() {
	[ -n "$CONFIG" ] || return 0
	case "$CONFIG" in
	http://* | https://*) fetch "$CONFIG" "$WORK/config.xml" || explain_config ;;
	*) cat "$CONFIG" >"$WORK/config.xml" 2>/dev/null || explain_config ;;
	esac
	grep -q '<config' "$WORK/config.xml" || explain_config
}

# take_config puts it where the service looks for it. It holds logins: only
# root may read it.
take_config() {
	[ -n "$CONFIG" ] || return 0
	mkdir -p "$DATA"
	[ -e "$DATA/config.xml" ] && mv "$DATA/config.xml" "$DATA/config.xml.old"
	(umask 077 && cat "$WORK/config.xml" >"$DATA/config.xml") || die "cannot write $DATA/config.xml."
	say "The settings file is in $DATA/config.xml." "Ayar dosyası $DATA/config.xml olarak kopyalandı." "Die Einstellungsdatei liegt in $DATA/config.xml."
}

explain_config() {
	die "$CONFIG is not a BuketMatik settings file (config.xml), or cannot be read. Nothing was installed." \
		"$CONFIG bir BuketMatik ayar dosyası (config.xml) değil ya da okunamıyor. Hiçbir şey kurulmadı." \
		"$CONFIG ist keine BuketMatik-Einstellungsdatei (config.xml) oder nicht lesbar. Es wurde nichts installiert."
}

# replaced: the program is another file than before.
replaced() {
	[ "$(ls -li /usr/bin/buketmatik 2>/dev/null)" != "$BEFORE" ]
}

# installed_anyway: opkg also ends with an error when another package has a
# problem. Ours is there when its program is a new file and the service
# answers.
installed_anyway() {
	replaced && /usr/bin/buketmatik -ping >/dev/null 2>&1
}

# opkg_install OPTION...: what opkg says goes to a file, its result to rc.
opkg_install() {
	opkg install "$@" "$FILE" </dev/null >"$WORK/opkg.log" 2>&1
	rc=$?
}

could_not_install() {
	die "$1 could not install $ASSET (see the messages above)." "$1, $ASSET paketini kuramadı (yukarıdaki iletilere bakın)." \
		"$1 konnte $ASSET nicht installieren (siehe Meldungen oben)."
}

receiver_ip() {
	{ ip -4 addr show 2>/dev/null || ifconfig 2>/dev/null; } |
		sed -n 's/.*inet \(addr:\)\{0,1\}\([0-9.]*\).*/\2/p' | grep -v '^127\.' | head -n 1
}

# report asks the service itself: which version answers, and where.
report() {
	running=$(/usr/bin/buketmatik -ping 2>/dev/null)
	rc=$?
	if [ $rc = 2 ]; then # before 1.1.0 the program did not know the question
		address=$(receiver_ip)
		running="$(/usr/bin/buketmatik -version 2>/dev/null) http://${address:-<receiver-ip>}:8088"
	elif [ $rc != 0 ]; then
		tail -n 5 /tmp/buketmatik.log >&2 2>/dev/null
		die "the package is installed, but its service does not answer. Its last messages are above; all of them: /tmp/buketmatik.log" \
			"paket kuruldu, ama servisi yanıt vermiyor. Son iletileri yukarıda; hepsi: /tmp/buketmatik.log" \
			"das Paket ist installiert, aber sein Dienst antwortet nicht. Seine letzten Meldungen stehen oben, alle in /tmp/buketmatik.log"
	fi
	version=${running%% *}
	address=${running#* }
	if [ -e "$DATA/web-password.own" ]; then
		password=$(say "the one you chose" "sizin belirlediğiniz şifre" "das von Ihnen gewählte")
	else
		password=$(head -n 1 "$DATA/web-password" 2>/dev/null)
	fi
	say "
BuketMatik $version is installed and running.
    Web interface: $address
    User:          admin
    Password:      $password
On the TV: Plugins, BuketMatik. It shows the address and the password too." \
		"
BuketMatik $version kuruldu ve çalışıyor.
    Web arayüzü:   $address
    Kullanıcı adı: admin
    Şifre:         $password
TV'de: Eklentiler, BuketMatik. Adres ve şifre orada da yazar." \
		"
BuketMatik $version ist installiert und läuft.
    Weboberfläche: $address
    Benutzer:      admin
    Passwort:      $password
Am Fernseher: Erweiterungen, BuketMatik. Dort stehen Adresse und Passwort auch."
	[ -z "$BEFORE" ] || say "Restart the TV's interface once (web interface: System): until then the TV runs the plugin from before the update." \
		"TV arayüzünü bir kez yeniden başlatın (web arayüzü: Sistem): TV o zamana kadar güncellemeden önceki eklentiyi kullanır." \
		"Die Oberfläche des Receivers einmal neu starten (Weboberfläche: System): Bis dahin läuft am Fernseher das Plugin von vor dem Update."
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

	say "Downloading $BASE/$ASSET" "İndiriliyor: $BASE/$ASSET" "Wird geladen: $BASE/$ASSET"
	FILE=$WORK/$ASSET
	fetch "$BASE/$ASSET" "$FILE" || explain_download_failure
	verify "$FILE"
	check_config
	# The first start finds the settings file. A service that runs already
	# must not: it would apply the file, and the new version would then find
	# nothing new in it.
	BEFORE=$(ls -li /usr/bin/buketmatik 2>/dev/null)
	[ -n "$BEFORE" ] || take_config

	BUKETMATIK_QUIET=1 # the package's script leaves the talking to report
	export BUKETMATIK_QUIET
	if [ "$FORMAT" = ipk ]; then
		# Fresh lists: the service installs ServiceApp and EPGImport next.
		say "Updating the package lists (opkg update)..." "Paket listeleri güncelleniyor (opkg update)..." "Paketlisten werden aktualisiert (opkg update)..."
		opkg update </dev/null >/dev/null 2>&1 || say "Note: opkg update failed." "Not: opkg update başarısız oldu." "Hinweis: opkg update ist fehlgeschlagen."
		say "Installing..." "Kuruluyor..." "Wird installiert..."
		# An older release only when it was asked for.
		opkg_install ${BUKETMATIK_VERSION:+--force-downgrade}
		# opkg wants force for the release that is installed already: without
		# it old versions do nothing, and current ones refuse the file. Not
		# for anything else: with force old versions remove the installed
		# package first, lists and logos included, and one that is refused
		# then would leave nothing.
		if ! replaced && { [ $rc = 0 ] || grep -q "matches the installed version" "$WORK/opkg.log"; }; then
			say "This release is installed already; it is installed once more." "Bu sürüm zaten kurulu; bir kez daha kuruluyor." \
				"Diese Version ist schon installiert; sie wird noch einmal installiert."
			opkg_install --force-reinstall
		fi
		cat "$WORK/opkg.log"
		[ $rc = 0 ] || installed_anyway || could_not_install opkg
	else
		dpkg -i "$FILE" </dev/null || installed_anyway || could_not_install dpkg
	fi
	if [ -n "$BEFORE" ] && [ -n "$CONFIG" ]; then
		take_config
		/etc/init.d/buketmatik restart </dev/null >/dev/null 2>&1
	fi
	report
}

do_uninstall() {
	need_root
	detect_format
	if [ "$FORMAT" = ipk ]; then
		opkg remove "$PACKAGE" </dev/null || die "opkg could not remove $PACKAGE." "opkg, $PACKAGE paketini kaldıramadı." "opkg konnte $PACKAGE nicht entfernen."
	else
		how=-r
		[ -z "$PURGE" ] || how=-P
		dpkg $how "$PACKAGE" </dev/null || die "dpkg could not remove $PACKAGE." "dpkg, $PACKAGE paketini kaldıramadı." "dpkg konnte $PACKAGE nicht entfernen."
	fi
	if [ -n "$PURGE" ]; then
		rm -rf "$DATA" /etc/enigma2/buketmatik-backup.zip
		say "BuketMatik is removed, with its playlists and settings." "BuketMatik, listeleri ve ayarlarıyla birlikte kaldırıldı." \
			"BuketMatik ist entfernt, samt Wiedergabelisten und Einstellungen."
	else
		say "BuketMatik is removed. Its playlists and settings stay in $DATA for the next installation; \"uninstall --purge\" removes them too." \
			"BuketMatik kaldırıldı. Listeleriniz ve ayarlarınız sonraki kurulum için $DATA klasöründe duruyor; \"uninstall --purge\" onları da siler." \
			"BuketMatik ist entfernt. Wiedergabelisten und Einstellungen bleiben für die nächste Installation in $DATA; \"uninstall --purge\" entfernt sie mit."
	fi
	say "Restart the GUI to remove the plugin from the menus." "Eklentinin menülerden de kalkması için arayüzü yeniden başlatın." \
		"Nach einem Neustart der Oberfläche ist das Plugin auch aus den Menüs verschwunden."
}

action=install PURGE= INSECURE= NO_TLS=
while [ $# -gt 0 ]; do
	case "$1" in
	install | update) action=install ;;
	uninstall | remove) action=uninstall ;;
	--purge) PURGE=1 ;;
	--config=*) CONFIG=${1#*=} ;;
	--config)
		[ $# -gt 1 ] || { usage >&2; exit 2; }
		CONFIG=$2
		shift
		;;
	-h | --help | help)
		usage
		exit 0
		;;
	*)
		usage >&2
		exit 2
		;;
	esac
	shift
done
do_$action
