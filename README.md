<h1 align="center">
  <img src="web/static/icon-192.png" width="88" height="88" alt=""><br>
  BuketMatik
</h1>

<p align="center">
  IPTV playlists, Xtream accounts and Stalker portals as Enigma2 bouquets — set up from your phone, tablet or computer.
</p>

<p align="center">
  <a href="https://github.com/mtanirkan50/buketmatik/releases/latest"><img src="https://img.shields.io/github/v/release/mtanirkan50/buketmatik?style=flat-square" alt="Latest release"></a>
  <a href="https://github.com/mtanirkan50/buketmatik/actions/workflows/ci.yml"><img src="https://github.com/mtanirkan50/buketmatik/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-38445b?style=flat-square" alt="License: MIT"></a>
  <img src="https://img.shields.io/badge/Enigma2-opkg%20%7C%20DreamOS-38445b?style=flat-square" alt="Enigma2: opkg images and DreamOS">
</p>

<p align="center">
  <a href="#install">Install</a> ·
  <a href="docs/installation.md">Installation guide</a> ·
  <a href="docs/config-xml.md">config.xml</a> ·
  <a href="docs/features.md">Features</a> ·
  <a href="docs/development.md">Development</a> ·
  <a href="#türkçe">Türkçe</a>
</p>

## What it does

BuketMatik runs on the receiver itself. It has two parts:

- **A small service** (`/usr/bin/buketmatik`, one static program) with a **web interface on port 8088**. Add an **M3U playlist** (link or file), an **Xtream Codes account** or a **Stalker/Ministra portal**, pick channels or whole groups, and press **Send to TV**. The channels appear as ordinary **Enigma2 bouquets** next to your satellite channels — no GUI restart. Playlists and programme guides (XMLTV, Xtream, Stalker) are refreshed every night; the guide goes to the receiver's EPG through EPGImport, channel logos become picons.
- **An Enigma2 plugin** (Python 2.7 and 3) with the address, a QR code and the web password on the TV, a TV catalog for Stalker films and series, a programme guide and M3U catch-up.

Stalker channels in bouquets point to a local resolver (`http://127.0.0.1:8088/stalker/…`) that fetches a fresh stream link from the portal each time you zap. The whole setup can also come from a file: [`/etc/buketmatik/config.xml`](docs/config-xml.md).

## Supported receivers

One package per CPU family; each contains a static program, so it does not depend on the image's libraries.

| Image | Package manager | Receivers (CPU) | Package |
| --- | --- | --- | --- |
| OpenATV, OpenPLi, VTi, OpenViX, OpenBH, Egami, PurE2, OpenHDF and other OE images (Python 2.7 or 3) | opkg | MIPS: Dreambox DM520/DM800 SE V2/DM7020 HD…, Vu+ Solo2/Duo2/Zero…, older Gigablue/Xtrend… | `buketmatik_mipsel.ipk` |
| | | 32-bit ARM: Vu+ 4K models (Zero 4K, Uno 4K SE, Duo 4K…), Dreambox DM900/DM920 with an OE image, HiSilicon boxes… | `buketmatik_armv7.ipk` |
| | | 64-bit ARM images | `buketmatik_aarch64.ipk` |
| Dreambox **DreamOS** (systemd) | dpkg / apt | DM520/DM525/DM820/DM7080 (mipsel) | `buketmatik_mipsel.deb` |
| | | DM900/DM920 (armhf) | `buketmatik_armhf.deb` |
| | | Dreambox One/Two (arm64) | `buketmatik_arm64.deb` |

The [installer](#install) picks the right file by itself. The MIPS program is built soft-float, so it runs on receivers with and without an FPU; the 32-bit ARM package also runs on 64-bit ARM kernels. The receiver needs Linux 3.2 or newer (Go's minimum), which every current image has.

**Hardware so far:** earlier builds (as Dreaminator and BuketMatik) ran on a Dreambox DM520 (OpenHDF 6.4), a Vu+ Uno 4K SE (openATV 7.5) and a Vu+ Zero 4K (openATV, VTi). Every release is checked in CI: the three programs start under QEMU, the ARM64 `.deb` is installed, run, restarted and removed with dpkg and systemd, and the opkg package scripts run under busybox `sh`. The other receivers and images — DreamOS in particular — are expected to work but are not verified on hardware yet; reports are welcome.

**Recommended on the receiver:** OpenWebif (reloads the lists; without it the plugin does it), **EPGImport** for the programme guide in the channel list, **ServiceApp** for the `5001`/`5002` players. On opkg images the package recommends ServiceApp and EPGImport, so opkg installs them from the image's feed when it has them; otherwise it only prints a notice and BuketMatik uses the standard `4097` player.

## Install

Log in to the receiver as root (SSH or Telnet, e.g. with PuTTY) and run:

```sh
wget -qO- https://raw.githubusercontent.com/mtanirkan50/buketmatik/main/installer.sh | sh
```

or, where `curl` is installed:

```sh
curl -fsSL https://raw.githubusercontent.com/mtanirkan50/buketmatik/main/installer.sh | sh
```

The installer detects opkg or dpkg and the CPU (`uname -m`), downloads the matching package from the [latest release](https://github.com/mtanirkan50/buketmatik/releases/latest), checks it against `SHA256SUMS`, installs it and prints the web address. Run it again to update. Then **restart the GUI** so Enigma2 loads the plugin.

- **Old images** whose busybox `wget` cannot open `https://` addresses: the installer says so. Install `wget` or `curl` from the feed (`opkg update && opkg install wget`) and run it again, or install the package by hand (below).
- If the receiver's CA certificates are too old to verify GitHub, the installer warns and downloads again **without certificate verification** (`wget --no-check-certificate` / `curl -k`). The package is still compared with `SHA256SUMS`, but that file comes over the same connection; if you need a verified download, use the manual installation from a computer.
- `BUKETMATIK_VERSION=1.0.0` before `sh` installs a given release instead of the latest.

### Manual installation

Download the package for your receiver from the [latest release](https://github.com/mtanirkan50/buketmatik/releases/latest) (table above), copy it to `/tmp` on the receiver (FTP, SCP or USB stick) and install it:

```sh
opkg install /tmp/buketmatik_armv7.ipk      # OpenATV, OpenPLi, VTi, OpenViX, … (pick your CPU)
dpkg -i /tmp/buketmatik_armhf.deb           # DreamOS (pick your CPU)
```

Most opkg images can also install it from a USB stick through **Menu → Setup → Software management → Install local extension** (names vary per image). Step-by-step instructions per image, checksums and troubleshooting: **[docs/installation.md](docs/installation.md)**.

Upgrading from **Dreaminator** (BuketMatik's former name)? Just install BuketMatik: it removes the old package, stops its service and takes over its playlists, lists and password from `/etc/dreaminator` (the old folder stays).

## Web interface and password

Open `http://<receiver-ip>:8088` in a browser on the same network. The receiver's address, a QR code and the login are also shown on the TV under **Plugins → BuketMatik**.

- User: **admin**
- Password: generated on the first start and stored in **`/etc/buketmatik/web-password`** (`cat /etc/buketmatik/web-password`). Change it by writing a new one into that file and restarting the service (`/etc/init.d/buketmatik restart`).

The receiver itself (the plugin, EPGImport, the player) needs no password. Keep port 8088 in your home network; do not forward it to the internet.

## config.xml

Put a [`config.xml`](docs/config-xml.md) into `/etc/buketmatik/` — or load it in the web interface under **Settings → Settings file** — and BuketMatik adds the suppliers, builds the bouquets and sends them to the TV by itself. A commented template is installed as `/etc/buketmatik/config.xml.example`. Details: **[docs/config-xml.md](docs/config-xml.md)**.

## How the lists reach the TV

After writing the bouquets, BuketMatik asks Enigma2 to reload them through OpenWebif (`/api/servicelistreload`), or through the classic WebInterface (`/web/servicelistreload`) on DreamOS and older images. Where neither is installed, or OpenWebif wants a password, the BuketMatik plugin inside Enigma2 reloads the lists itself within a few seconds. Nothing needs to be configured.

## Uninstall

```sh
wget -qO- https://raw.githubusercontent.com/mtanirkan50/buketmatik/main/installer.sh | sh -s uninstall
```

or directly `opkg remove enigma2-plugin-extensions-buketmatik` (DreamOS: `dpkg -r enigma2-plugin-extensions-buketmatik`). The settings in `/etc/buketmatik` stay (delete the folder to remove them as well); the BuketMatik bouquets stay in the channel list until you delete them there.

## Files on the receiver

| Path | Contents |
| --- | --- |
| `/usr/bin/buketmatik` | the service |
| `/etc/init.d/buketmatik`, `/lib/systemd/system/buketmatik.service` (DreamOS) | start, stop, restart |
| `/etc/buketmatik/` | settings, playlists, guide, `web-password`, `config.xml` |
| `/usr/lib/enigma2/python/Plugins/Extensions/BuketMatik*` | the Enigma2 plugin |
| `/tmp/buketmatik.log` | log (in RAM, cleared on reboot) |

## Building from source

Go **1.26.10 or newer** (old MIPS kernels such as the DM520's Linux 3.4 need at least 1.26.8). No C compiler or receiver SDK is needed.

```sh
make test          # go vet, Go tests (incl. installer and package scripts), Node tests
make plugin-unit   # plugin tests (PYTHON=python2.7 for Python 2)
make packages      # dist/buketmatik_{mipsel,armv7,aarch64}.ipk and _{mipsel,armhf,arm64}.deb
make release       # the same plus installer.sh and SHA256SUMS in dist/release/
make deploy HOST=192.168.1.45 CPU=armv7   # build and install over SSH
```

`make packages` builds the three static programs (`CGO_ENABLED=0`, `-trimpath`) and packs them with `tools/mkipk`, a small Go ar/tar writer that works on Linux, macOS and Windows. GitHub Actions runs all tests (Python 3 and 2.7), builds and checks the packages on every push; a `v*` tag publishes them as a release. More in [docs/development.md](docs/development.md).

## Türkçe

BuketMatik, M3U listelerini, Xtream hesaplarını ve Stalker portallarını Enigma2 buketlerine dönüştürür. Ayarlar telefondan, tabletten veya bilgisayardan web arayüzüyle yapılır; kanallar uydu kanallarının yanında normal buket olarak görünür.

**Kurulum:** Alıcıya root olarak SSH/Telnet ile bağlanın ve şunu çalıştırın:

```sh
wget -qO- https://raw.githubusercontent.com/mtanirkan50/buketmatik/main/installer.sh | sh
```

Kurulum betiği paket yöneticisini (opkg: OpenATV, OpenPLi, VTi, OpenViX, …; dpkg: DreamOS) ve işlemciyi (MIPS, ARMv7, ARM64) kendisi tanır, doğru paketi indirir ve kurar. Ardından arayüzü (GUI) yeniden başlatın.

- Web arayüzü: `http://<alıcı-ip>:8088` — kullanıcı **admin**, şifre **`/etc/buketmatik/web-password`** dosyasında. Adres, QR kodu ve şifre TV'de **Eklentiler → BuketMatik** altında da görünür.
- Eski imajlarda busybox `wget` https açamıyorsa: `opkg update && opkg install wget` ile wget kurun veya paketi bilgisayarda [son sürümden](https://github.com/mtanirkan50/buketmatik/releases/latest) indirip `/tmp` klasörüne kopyalayın ve `opkg install /tmp/buketmatik_<işlemci>.ipk` (DreamOS: `dpkg -i /tmp/buketmatik_<mimari>.deb`) ile kurun.
- Tüm ayarlar bir dosyadan da gelebilir: [`/etc/buketmatik/config.xml`](docs/config-xml.md).
- Kaldırma: `... installer.sh | sh -s uninstall` veya `opkg remove enigma2-plugin-extensions-buketmatik`. Ayarlar `/etc/buketmatik` klasöründe kalır.
- Eski adı **Dreaminator** olan sürüm kuruluysa BuketMatik onu kaldırır ve listelerini, ayarlarını ve şifresini devralır.

## Credits and license

BuketMatik is based on **[Dreaminator](https://github.com/4gray/dreaminator) by 4gray** (MIT). It is MIT licensed as well: see [LICENSE](LICENSE) and the [third-party notices](THIRD_PARTY_NOTICES.md); the bundled Geist font is under the [SIL Open Font License](plugin/BuketMatik/fonts/OFL.txt).

**Content disclaimer.** BuketMatik is a playlist manager and player front end. It does not provide, host or sell TV channels, films, streams, playlists, subscriptions or access credentials. You supply your own sources and must have the right to use them, and you are responsible for complying with applicable laws and your provider's terms.

*This product uses the TMDB API but is not endorsed or certified by TMDB.*
