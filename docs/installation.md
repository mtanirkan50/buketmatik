# Installation and setup

[Back to the README](../README.md) · [config.xml](config-xml.md) · [Features and remote control](features.md) · [Development](development.md)

## Requirements

- An Enigma2 receiver in your home network, with an **opkg** image (OpenATV, OpenPLi, VTi, OpenViX, OpenBH, Egami, PurE2, OpenHDF, …; Python 2.7 or 3) or Dreambox **DreamOS** (dpkg/apt, systemd).
- A **MIPS** (little-endian), **32-bit ARM** (ARMv7) or **64-bit ARM** processor and Linux 3.2 or newer (`uname -r`) — practically every Enigma2 image of the last decade.
- About 12 MB of free flash.
- SSH or Telnet access as root for the one-line installer (PuTTY on Windows), or a USB stick / FTP for the manual installation.
- A browser on a phone, tablet or computer in the same network.
- Your provider's M3U playlist, Xtream login or Stalker/Ministra portal address and MAC.
- Recommended: **OpenWebif** (reloads the channel lists; without it the BuketMatik plugin does it), **EPGImport** (programme guide in the channel list and infobar), **ServiceApp** (players 5001/5002).

## Install with the installer

Log in to the receiver as root and run:

```sh
wget -qO- https://raw.githubusercontent.com/mtanirkan50/buketmatik/main/installer.sh | sh
```

or with curl:

```sh
curl -fsSL https://raw.githubusercontent.com/mtanirkan50/buketmatik/main/installer.sh | sh
```

The installer

1. checks that it runs as root and finds **opkg** or **dpkg**;
2. reads the CPU with `uname -m` (`mips*` → mipsel; `armv6*`, `armv7*`, `armv8l` → ARMv7; `aarch64` → ARM64) and, on DreamOS, the architecture dpkg accepts (`dpkg --print-architecture`);
3. downloads `https://github.com/mtanirkan50/buketmatik/releases/latest/download/<package>` with curl or wget, and compares it with the release's `SHA256SUMS`;
4. installs it: `opkg update` (so the recommended ServiceApp and EPGImport can come from the feed) and `opkg install --force-reinstall`, or `dpkg -i` (with `apt-get -f install` if dpkg needs help);
5. prints the web address and where the password is.

Run it again at any time to update to the latest release. Afterwards **restart the GUI** (Menu → Standby/Restart → Restart GUI) so that Enigma2 loads the plugin.

Options, set before `sh`:

| Variable | Effect |
| --- | --- |
| `BUKETMATIK_VERSION=1.0.0` | install this release instead of the latest |
| `BUKETMATIK_BASE_URL=http://…/` | download the packages and `SHA256SUMS` from this folder (a local mirror) |

For example `wget -qO- https://raw.githubusercontent.com/mtanirkan50/buketmatik/main/installer.sh | BUKETMATIK_VERSION=1.0.0 sh`.

### Old images and certificates

- **No https in wget.** The busybox `wget` of older images cannot open `https://` addresses (`not an http or ftp url`, missing `ssl_client`), and GitHub only serves those. The installer detects this and explains the two ways out: install a downloader with https support from the image's feed (`opkg update && opkg install wget`, or `curl`) and run the installer again — or use the [manual installation](#manual-installation) from a computer.
- **Outdated CA certificates.** If curl or wget cannot verify GitHub's certificate, the installer prints a warning and downloads again **without verification** (`curl -k` / `wget --no-check-certificate`). The package is still compared with `SHA256SUMS`, which protects against damaged downloads but not against a tampered connection, because that file comes the same way. When that matters, download the package and `SHA256SUMS` on a computer, check them there and install manually.

## Which package?

| Image | Receiver CPU (`uname -m`) | Package |
| --- | --- | --- |
| opkg images | `mips` | `buketmatik_mipsel.ipk` |
| opkg images | `armv7l`, `armv6l`, `armv8l` | `buketmatik_armv7.ipk` |
| opkg images | `aarch64` | `buketmatik_aarch64.ipk` |
| DreamOS | `mips` (DM520, DM525, DM820, DM7080) | `buketmatik_mipsel.deb` |
| DreamOS | `armv7l` (DM900, DM920) | `buketmatik_armhf.deb` |
| DreamOS | `aarch64` (Dreambox One, Two) | `buketmatik_arm64.deb` |

The opkg packages declare `Architecture: all`, which every opkg accepts whatever name the image gives its CPU (`mips32el`, `cortexa15hf-neon-vfpv4`, `vuzero4k`, …); the program inside decides the CPU. Installing the package of another CPU stops with a message naming the right one. On a 64-bit ARM kernel the ARMv7 package works as well. DreamOS's dpkg only accepts its own architecture (`dpkg --print-architecture`).

All packages are called `enigma2-plugin-extensions-buketmatik` and contain the same plugin; the `.deb` adds a systemd unit.

## Manual installation

Download the package from the table above and `SHA256SUMS` from the [latest release](https://github.com/mtanirkan50/buketmatik/releases/latest). Check the file: on Linux `sha256sum --ignore-missing -c SHA256SUMS`, on macOS `shasum -a 256 -c SHA256SUMS` (ignore the lines of files you did not download), on Windows `Get-FileHash .\buketmatik_armv7.ipk -Algorithm SHA256` and compare with the matching line.

### opkg images from a USB stick

1. Copy the `.ipk` to the root of a FAT32 USB stick and connect it to the receiver.
2. Open **Menu → Setup → Software management → Install local extension** (OpenATV; other images: *Software management → Install local IPK*, *Plugin browser → green → local*, …).
3. Select the stick and the BuketMatik package and confirm.
4. Restart the GUI when asked.

### opkg images over SSH or FTP

Copy the package to `/tmp` (FTP with FileZilla, `scp`, or from the USB stick) and run:

```sh
opkg install /tmp/buketmatik_armv7.ipk
```

The service starts at once and at every boot (`/etc/init.d/buketmatik`). Restart the GUI to load the plugin.

### DreamOS

Copy the `.deb` to `/tmp` and run:

```sh
dpkg -i /tmp/buketmatik_armhf.deb
```

On DreamOS the service runs as the systemd unit `buketmatik.service` (`systemctl status buketmatik`); `/etc/init.d/buketmatik` forwards to systemctl, so the plugin's restart button works the same. Restart the GUI (`systemctl restart enigma2`, or from the menu) to load the plugin.

### Updating and moving from Dreaminator

Installing a newer package over an older one keeps playlists, lists and settings (they live in `/etc/buketmatik/`). For safety, back up `/etc/buketmatik/` and `/etc/enigma2/` before an update.

BuketMatik was called **Dreaminator** before. Its package (`dreaminator`) is replaced automatically: BuketMatik stops and disables the old service, which would otherwise block port 8088, and copies `/etc/dreaminator/` to `/etc/buketmatik/` once if BuketMatik has no settings yet. The old folder is kept; old `userbouquet.dreaminator_*` lists are removed at the next **Send to TV**.

## Open BuketMatik

1. On the TV, open **Menu → Plugins → BuketMatik**: it shows the address, a QR code and the login.
2. On the phone, tablet or computer, open `http://<receiver-address>:8088` (or scan the QR code).
3. Log in as **admin** with the password from `/etc/buketmatik/web-password` (`cat /etc/buketmatik/web-password`). The password is created at the first start; to change it, write a new one into the file and run `/etc/init.d/buketmatik restart`.
4. Bookmark the page. Reserve the receiver's IP address in your router, so the bookmark keeps working.

Requests from the receiver itself (the plugin, EPGImport, the player) need no password. Keep port 8088 in your home network and do not forward it to the internet. Provider logins are stored on the receiver in `/etc/buketmatik/`; remove them from logs and screenshots before you share them.

## From a playlist to your channel list

1. Open **Playlists → Add** and choose M3U link, M3U file, Xtream or Stalker.
2. For a portal, enter the address and the MAC from your provider. Login, password, serial number and device ID only if the provider requires them.
3. Open **Choose groups and channels**. Star a channel to add it to a list, or turn a whole group into its own list.
4. Reorder lists and channels by dragging them in **My lists**.
5. Press **Send to TV**. The lists appear as ordinary Enigma2 bouquets next to your existing channels, without a GUI restart.

Instead of steps 1–3 you can load a [config.xml](config-xml.md) under **Settings → Settings file**, or copy it to `/etc/buketmatik/config.xml`.

BuketMatik refreshes playlists and guides every night (04:00 by default) and sends pending changes to the TV. Leave the receiver in standby for that; after a full power-off it catches up at the next start.

### How the lists are reloaded

After writing the bouquets, BuketMatik asks Enigma2 to re-read them:

1. through OpenWebif: `http://127.0.0.1/api/servicelistreload?mode=2`;
2. where that page does not exist (DreamOS, older images with the classic WebInterface): `http://127.0.0.1/web/servicelistreload?mode=2`;
3. where neither works — no web interface installed, or a password on it — the BuketMatik plugin inside Enigma2 reloads the lists itself. It starts with the GUI, asks the service every few seconds whether a reload is due, and then calls Enigma2's own `reloadServicelist()` and `reloadBouquets()`.

So nothing has to be set up. If OpenWebif has a password and you want the zap and status functions of the web interface too, enter it under **Settings → Receiver connection**.

## Programme guide

BuketMatik reads XMLTV `.xml` and `.gz` guides, also several in order of priority, and matches them by `tvg-id`, channel name and `tvg-name` (with `tvg-shift`). Xtream and Stalker sources bring their own guide when no XMLTV link is set.

For the guide in the receiver's channel list and infobar, after the first **Send to TV**:

1. Install **EPGImport / EPG-Importer** (Plugins → Download → Extensions) if it is missing; on opkg images the BuketMatik package already asks for it.
2. Open EPG-Importer and press **blue** for **Sources**.
3. Make sure **BuketMatik** is selected and save with **green**.
4. Turn on the automatic import at **05:00**, after BuketMatik's nightly refresh.
5. Start an import with **yellow** to fill the guide right away.

On openATV, EPG-Importer is hidden from the plugin browser by default: **Menu → Setup → EPG → EPG-Importer**, where **Show EPG-Importer in plugins list** brings it back.

The TV catalog has its own guide and needs no EPGImport.

## Players

`<streamtype>` in [config.xml](config-xml.md) or **Settings → Player on the receiver** chooses the Enigma2 player for the IPTV bouquets: `4097` (GStreamer, always available), `5001` (ServiceApp gstplayer) or `5002` (ServiceApp exteplayer3). Without ServiceApp BuketMatik uses 4097, whatever is set.

## Existing receiver bouquets

**My lists → Receiver bouquets** shows bouquets made by OpenWebif or other plugins. Rename, reorder or remove entries in a draft, then **Save to TV** for that bouquet. A revision check refuses to save over a file another plugin changed meanwhile; **Undo** restores the last save. Deleted bouquets can be recovered from `/etc/buketmatik/receiver-undo/`.

## Optional TMDB descriptions

Under **Settings → TMDB descriptions and posters**, enter your own [TMDB v3 API key](https://www.themoviedb.org/settings/api) and choose the language. TMDB then supplies titles, descriptions, ratings and pictures for the films and series of Stalker portals. Playback does not depend on it.

## Catch-up

Select an IPTV channel in a bouquet, press **Menu** and choose **BuketMatik catch-up** (on images without that menu hook the same entry is added to the channel-list menu). **CH− / CH+** change the day; **OK** plays a past programme. The EPG key can open it too: on OpenHDF/OpenATV assign **Plugins/Extensions/BuketMatikEPG/1** under **Menu → Setup → Remote control → HotKey settings → EPG/Guide**. Catch-up needs M3U archive attributes from the provider; Xtream and Stalker archives are planned.

## Service control and log

```sh
/etc/init.d/buketmatik restart      # opkg images (DreamOS: forwards to systemctl)
systemctl status buketmatik         # DreamOS
tail -n 100 /tmp/buketmatik.log     # log, in RAM, cleared on reboot
/usr/bin/buketmatik -version
```

The service leaves Enigma2 most of the memory: it limits its own heap to a fifth of the RAM (64–256 MB); set `GOMEMLIMIT` in the init script or unit to override.

## Troubleshooting

<details>
<summary>The web interface does not open</summary>

Find the receiver's address under **Menu → Information → Network** or in **Plugins → BuketMatik** and use `http://<address>:8088` from a device in the same network. An address starting with `169.254` means the receiver got no address from the router. Then restart the service and look at the log:

```sh
/etc/init.d/buketmatik restart
tail -n 100 /tmp/buketmatik.log
```

The browser asks for a login: user `admin`, password from `/etc/buketmatik/web-password`.

</details>

<details>
<summary>The package does not install</summary>

- *"this package is built for … receivers"*: you picked the package of another CPU. `uname -m` tells which one you need (table above), or use the installer.
- DreamOS *"package architecture (…) does not match system"*: take the `.deb` matching `dpkg --print-architecture`.
- Notices about `enigma2-plugin-systemplugins-serviceapp` or `enigma2-plugin-extensions-epgimport`: the image's feed does not have them (or `opkg update` was not run); BuketMatik still installs and uses the 4097 player.
- The service does not start: `/usr/bin/buketmatik -version` must print the version. On very old MIPS kernels a build with an old Go version crashed (`futexwakeup … returned -89`); release packages are built with Go 1.26.10 or newer.

</details>

<details>
<summary>The plugin is missing, or the lists do not appear on the TV</summary>

Restart the **GUI** after installing: a service restart does not load the plugin. The plugin also reloads the lists on images without OpenWebif; until the GUI has been restarted once, the new lists appear at the next GUI start. A **Send to TV** error in the web interface shows what went wrong.

</details>

<details>
<summary>A channel does not play</summary>

Use the channel's stream check in the web interface: it shows the response time, container, codecs and speed (it briefly uses one provider connection). Playback, seeking, subtitles and audio tracks depend on the receiver, the image, the player (4097/5001/5002) and the provider. Try another player under **Settings → Player on the receiver**.

</details>

## Remove BuketMatik

```sh
wget -qO- https://raw.githubusercontent.com/mtanirkan50/buketmatik/main/installer.sh | sh -s uninstall
```

or `opkg remove enigma2-plugin-extensions-buketmatik` (DreamOS: `dpkg -r enigma2-plugin-extensions-buketmatik`). The service and the plugin are removed; the settings stay in `/etc/buketmatik/` (delete the folder to remove them too). The BuketMatik bouquets stay in the channel list until you delete them with the remote; the original `bouquets.tv` was backed up as `bouquets.tv.buketmatik-backup`.
