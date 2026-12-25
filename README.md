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

- **A small service** (`/usr/bin/buketmatik`, one static program) with a **web interface on port 8088**. Add an **M3U playlist** (link or file), an **Xtream Codes account** or a **Stalker/Ministra portal**, and its channel groups appear on the TV as ordinary **Enigma2 bouquets** next to your satellite channels — without a restart of the GUI.
- **An Enigma2 plugin** (Python 2.7 and 3) with the address, a QR code and the web password on the TV, a TV catalog for the films and series of Stalker portals, a programme guide and catch-up.

**It looks after itself.** One command (or one package) installs everything. After that BuketMatik

- keeps one bouquet per channel group up to date, or the lists you make yourself;
- refreshes playlists, programme guides (XMLTV, Xtream, Stalker) and channel logos every night, and catches up when the receiver was off;
- installs **ServiceApp** and **EPGImport** from the image's feed and has the TV read the guide after every update;
- is loaded into the running Enigma2, starts again after a crash and sets a wrong clock right (receivers without a satellite signal);
- keeps a copy of its settings in the image's own settings folder, so that it finds everything again after a new image;
- tells you about a new version and installs it with one click — or by itself at night — and goes back to the old one if the new one does not start.

**Everything can be done in the browser**: playlists, lists (sort, move, copy, select many), playing channels, films, series and recordings on the TV, the programme of every channel, the guide of single channels, backup and restore, updates, helper plugins, password, port, log, diagnostics, restarting the receiver's interface and removing BuketMatik. No terminal and no FTP are needed. It works on phones, tablets and computers, in English, Turkish and German.

Stalker channels in bouquets point to a local resolver (`http://127.0.0.1:8088/stalker/…`) that fetches a fresh stream link from the portal each time you zap. The whole setup can also come from a file: [config.xml](docs/config-xml.md).

## Supported receivers

One package per CPU family; each contains a static program, so it does not depend on the image's libraries.

| Image | Package manager | Receivers (CPU) | Package |
| --- | --- | --- | --- |
| OpenATV, OpenPLi, VTi, OpenViX, OpenBH, OpenVision, Egami, PurE2, OpenHDF and other OE images (Python 2.7 or 3) | opkg | MIPS: Dreambox DM520/DM800 SE V2/DM7020 HD…, Vu+ Solo2/Duo2/Zero…, older Gigablue/Xtrend… | `buketmatik_mipsel.ipk` |
| | | 32-bit ARM: Vu+ 4K models (Zero 4K, Uno 4K SE, Duo 4K…), Dreambox DM900/DM920 with an OE image, HiSilicon boxes… | `buketmatik_armv7.ipk` |
| | | 64-bit ARM images | `buketmatik_aarch64.ipk` |
| Dreambox **DreamOS** (systemd) | dpkg / apt | DM520/DM525/DM820/DM7080 (mipsel) | `buketmatik_mipsel.deb` |
| | | DM900/DM920 (armhf) | `buketmatik_armhf.deb` |
| | | Dreambox One/Two (arm64) | `buketmatik_arm64.deb` |

The [installer](#install) picks the right file by itself. The MIPS program is built soft-float, so it runs on receivers with and without an FPU; the 32-bit ARM package also runs on 64-bit ARM kernels. The receiver needs Linux 3.2 or newer (Go's minimum), which every image of the last decade has.

**Not possible:** receivers with an **SH4** processor (older Kathrein, Fortis, Spark boxes…): Go, the language of the service, does not support it.

**Tested how?** Earlier builds (as Dreaminator and BuketMatik) ran on a Dreambox DM520 (OpenHDF 6.4), a Vu+ Uno 4K SE (openATV 7.5) and a Vu+ Zero 4K (openATV, VTi). Every version is checked in CI: the plugin's screens run against stand-ins for OE images, VTi and DreamOS on Python 2.7 and 3, the three programs start under QEMU, and the packages are really installed, updated and removed on ARM64 with dpkg and systemd, and with opkg and busybox. Most other receivers and images — DreamOS in particular — are expected to work but have not been tried on real hardware yet; [reports are welcome](https://github.com/mtanirkan50/buketmatik/issues).

## Install

Log in to the receiver as root (SSH or Telnet, e.g. with PuTTY) and run:

```sh
wget -qO- https://github.com/mtanirkan50/buketmatik/releases/latest/download/installer.sh | sh
```

or, where `curl` is installed:

```sh
curl -fsSL https://github.com/mtanirkan50/buketmatik/releases/latest/download/installer.sh | sh
```

The installer detects opkg or dpkg and the CPU, downloads the matching package from the [latest release](https://github.com/mtanirkan50/buketmatik/releases/latest), checks it against `SHA256SUMS`, installs it and prints the web address and the password — in the language of the TV menus. Nothing else has to be done on the receiver. Run it again to update, or use **System** in the web interface.

- **Set up from a file in one step:** `… | sh -s -- --config /media/usb/config.xml` (also an `http(s)://` address).
- **`wget` cannot open `https://`** (busybox on older images)? [Other ways to fetch the installer](docs/installation.md#old-images-and-certificates), also with the Python every image has.
- If the receiver's CA certificates are too old to verify GitHub, the installer warns and downloads again **without certificate verification**. The package is still compared with `SHA256SUMS`, but that file comes over the same connection; if you need a verified download, use the manual installation from a computer.

### Without a terminal

Download the package for your receiver from the [latest release](https://github.com/mtanirkan50/buketmatik/releases/latest) (table above), copy it to a USB stick and install it with the image's own menu, for example **Menu → Setup → Software management → Install local extension** (names vary per image). A `buketmatik-config.xml` or `buketmatik-backup.zip` on the same stick sets BuketMatik up by itself.

Or copy it to `/tmp` on the receiver and install it by hand:

```sh
opkg install /tmp/buketmatik_armv7.ipk      # OpenATV, OpenPLi, VTi, OpenViX, … (pick your CPU)
dpkg -i /tmp/buketmatik_armhf.deb           # DreamOS (pick your CPU)
```

Step-by-step instructions per image, checksums and troubleshooting: **[docs/installation.md](docs/installation.md)**.

Upgrading from **Dreaminator** (BuketMatik's former name)? Just install BuketMatik: it removes the old package, stops its service and takes over its playlists, lists and password from `/etc/dreaminator` (the old folder stays).

## Web interface and password

Open `http://<receiver-ip>:8088` in a browser on the same network, or scan the QR code on the TV under **Plugins → BuketMatik**: it logs you in without typing. The address and the login are shown there too.

- User: **admin** (only asked by programs; the login page wants just the password)
- Password: generated on the first start, on the TV under **Plugins → BuketMatik** and in `/etc/buketmatik/web-password`. Change it in the web interface under **System → Access**; the TV can make a new one with its Menu key.

The receiver itself (the plugin, EPGImport, the player) needs no password. Keep port 8088 in your home network; do not forward it to the internet.

## config.xml

Put a [`config.xml`](docs/config-xml.md) into `/etc/buketmatik/`, on a USB stick as `buketmatik-config.xml`, or load it in the web interface under **Settings → Settings file** — and BuketMatik adds the suppliers, builds the bouquets and sends them to the TV by itself. A commented template is installed as `/etc/buketmatik/config.xml.example`. Details: **[docs/config-xml.md](docs/config-xml.md)**.

## How the lists reach the TV

After writing the bouquets, BuketMatik asks Enigma2 to reload them through OpenWebif (`/api/servicelistreload`), or through the classic WebInterface (`/web/servicelistreload`) on DreamOS and older images. Where neither is installed, or OpenWebif wants a password, the BuketMatik plugin inside Enigma2 reloads the lists itself within a few seconds. Nothing needs to be configured.

## Uninstall

In the web interface: **System → Remove BuketMatik**. Or in a terminal:

```sh
wget -qO- https://github.com/mtanirkan50/buketmatik/releases/latest/download/installer.sh | sh -s uninstall
```

or directly `opkg remove enigma2-plugin-extensions-buketmatik` (DreamOS: `dpkg -r enigma2-plugin-extensions-buketmatik`). BuketMatik takes its lists, logos and guide source off the TV. The settings in `/etc/buketmatik` stay, and the lists come back when it is installed again; `uninstall --purge` (or the tick in the web interface) deletes them too.

## Files on the receiver

| Path | Contents |
| --- | --- |
| `/usr/bin/buketmatik` | the service |
| `/etc/init.d/buketmatik`, `/lib/systemd/system/buketmatik.service` (DreamOS) | start, stop, restart |
| `/etc/buketmatik/` | settings, playlists, `web-password`, `config.xml`; on receivers with little flash the guide files go to a disk or stick |
| `/etc/enigma2/buketmatik-backup.zip` | copy of the settings and lists for the image's own backup (can be switched off) |
| `/usr/lib/enigma2/python/Plugins/Extensions/BuketMatik*` | the Enigma2 plugin |
| `/tmp/buketmatik.log` | log (in RAM, cleared on reboot; without passwords and MAC addresses) |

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
wget -qO- https://github.com/mtanirkan50/buketmatik/releases/latest/download/installer.sh | sh
```

Kurulum betiği paket yöneticisini (opkg: OpenATV, OpenPLi, VTi, OpenViX, …; dpkg: DreamOS) ve işlemciyi (MIPS, ARMv7, ARM64) kendisi tanır, doğru paketi kurar, web adresini ve şifreyi ekrana yazar. Alıcıda başka bir şey yapmanız gerekmez.

**Gerisi kendiliğinden olur:** her kanal grubu için güncel kalan bir buket, gece güncellemesi, yayın akışı ve kanal logoları, ServiceApp ile EPGImport'un imajın deposundan kurulması, yeni imajdan sonra ayarların geri gelmesi ve yeni sürümlerin tek tıkla (isterseniz gece kendiliğinden) kurulması. Çalışmayan bir güncelleme geri alınır.

- **Web arayüzü:** `http://<alıcı-ip>:8088`. En kolayı TV'de **Eklentiler → BuketMatik** altındaki QR kodunu telefonla okutmak: şifre yazmadan girilir. Şifre de orada yazar; **Sistem → Erişim** altında değiştirebilirsiniz.
- **Terminal kullanmadan:** paketi [son sürümden](https://github.com/mtanirkan50/buketmatik/releases/latest) indirip USB belleğe kopyalayın ve imajın yazılım yönetimi menüsünden kurun (menünün adı imaja göre değişir). Aynı bellekte `buketmatik-config.xml` veya `buketmatik-backup.zip` varsa ayarlar da kendiliğinden gelir.
- **Eski imajlarda** busybox `wget` https açamıyorsa [Python ile indirme satırını](docs/installation.md#old-images-and-certificates) kullanın.
- **Ayar dosyası:** bütün ayarlar bir [config.xml](docs/config-xml.md) dosyasından da gelebilir; web arayüzünde **Ayarlar → Ayar dosyası** ile içe ve dışa aktarılır. **Sistem → Yedek** ise buketleriniz dahil her şeyi tek dosyaya koyar.
- **Kaldırma:** web arayüzünde **Sistem → BuketMatik'i kaldır** veya `… installer.sh | sh -s uninstall`. Buketleri TV'den de kalkar; ayarlar `/etc/buketmatik` klasöründe kalır (`uninstall --purge` onları da siler).
- Eski adı **Dreaminator** olan sürüm kuruluysa BuketMatik onu kaldırır ve listelerini, ayarlarını ve şifresini devralır.
- **Çalışmayan kutular:** SH4 işlemcili eski modeller (bazı Kathrein, Fortis, Spark kutuları). Servisin yazıldığı Go dili bu işlemciyi desteklemiyor.

## Credits and license

BuketMatik is based on **[Dreaminator](https://github.com/4gray/dreaminator) by 4gray** (MIT). It is MIT licensed as well: see [LICENSE](LICENSE) and the [third-party notices](THIRD_PARTY_NOTICES.md); the bundled Geist font is under the [SIL Open Font License](plugin/BuketMatik/fonts/OFL.txt).

**Content disclaimer.** BuketMatik is a playlist manager and player front end. It does not provide, host or sell TV channels, films, streams, playlists, subscriptions or access credentials. You supply your own sources and must have the right to use them, and you are responsible for complying with applicable laws and your provider's terms.

*This product uses the TMDB API but is not endorsed or certified by TMDB.*
