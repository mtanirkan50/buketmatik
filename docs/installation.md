# Installation and setup

[Back to the README](../README.md) · [config.xml](config-xml.md) · [Features and remote control](features.md) · [Development](development.md)

## Requirements

- An Enigma2 receiver in your home network, with an **opkg** image (OpenATV, OpenPLi, VTi, OpenViX, OpenBH, OpenVision, Egami, PurE2, OpenHDF, …; Python 2.7 or 3) or Dreambox **DreamOS** (dpkg/apt, systemd).
- A **MIPS** (little-endian), **32-bit ARM** (ARMv7) or **64-bit ARM** processor and Linux 3.2 or newer (`uname -r`) — practically every Enigma2 image of the last decade. Receivers with an SH4 processor cannot run BuketMatik.
- About 12 MB of free flash. The package checks processor, kernel and free space first and installs nothing when something does not fit.
- SSH or Telnet access as root for the one-line installer (PuTTY on Windows), or a USB stick / FTP for the manual installation.
- A browser on a phone, tablet or computer in the same network.
- Your provider's M3U playlist, Xtream login or Stalker/Ministra portal address and MAC.
- Nice to have: **OpenWebif** (reloads the channel lists; without it the BuketMatik plugin does it). **EPGImport** (programme guide in the channel list and infobar) and **ServiceApp** (players 5001/5002) are installed by BuketMatik itself when the image's feed has them.

## Install with the installer

Log in to the receiver as root and run:

```sh
wget -qO- https://github.com/mtanirkan50/buketmatik/releases/latest/download/installer.sh | sh
```

or with curl:

```sh
curl -fsSL https://github.com/mtanirkan50/buketmatik/releases/latest/download/installer.sh | sh
```

The installer

1. checks that it runs as root and finds **opkg** or **dpkg**;
2. reads the CPU with `uname -m` (`mips*` → mipsel; `armv7*`, `armv8l` → ARMv7; `aarch64` → ARM64) and, on DreamOS, the architecture dpkg accepts (`dpkg --print-architecture`);
3. downloads `https://github.com/mtanirkan50/buketmatik/releases/latest/download/<package>` with curl, wget or Python, and compares it with the release's `SHA256SUMS`;
4. with `--config`, fetches the settings file and checks it too, before anything is installed;
5. installs the package with `opkg install` (after `opkg update`; with `--force-reinstall` only when this version is installed already) or `dpkg -i`;
6. asks the running service for its address and prints it with the password. If the service does not answer, it says so and shows its last messages.

It speaks the language of the TV menus (English, Turkish, German). Run it again at any time to update to the latest release.

| Option | Variable | Effect |
| --- | --- | --- |
| `--config FILE` | `BUKETMATIK_CONFIG` | set BuketMatik up from this [config.xml](config-xml.md): a file on the receiver or an `http(s)://` address. An existing one is kept as `config.xml.old` |
| | `BUKETMATIK_VERSION=1.0.1` | install this release instead of the latest |
| | `BUKETMATIK_BASE_URL=http://…/` | download the packages and `SHA256SUMS` from this folder (a local mirror) |
| `uninstall` | | remove BuketMatik; settings and playlists stay |
| `uninstall --purge` | | remove it with everything |

Options go after `sh -s --`, variables before `sh`:

```sh
wget -qO- https://github.com/mtanirkan50/buketmatik/releases/latest/download/installer.sh | sh -s -- --config /media/usb/config.xml
wget -qO- https://github.com/mtanirkan50/buketmatik/releases/latest/download/installer.sh | BUKETMATIK_VERSION=1.0.1 sh
```

### What happens by itself afterwards

- The plugin is loaded into the running Enigma2 through its web interface. On an image without one it appears after the next start of the GUI.
- About a minute after the first start BuketMatik installs **ServiceApp** and **EPGImport** from the image's feed, if it has them. If the feed cannot be reached, it tries again after ten minutes and after an hour; later, **System → Helper plugins** installs them. Enigma2 loads ServiceApp only when it starts: until then the channels use the standard player, and the web interface offers to restart the GUI.
- Until it has been set up once, BuketMatik looks for `buketmatik-config.xml` or `buketmatik-backup.zip` in the top folder of USB sticks and disks, also of those connected later, and sets itself up from the first one it finds. After that it leaves sticks alone: use **Settings → Settings file** or **System → Backup** then.
- After a **new image**, BuketMatik finds the copy of its settings that it keeps in `/etc/enigma2/buketmatik-backup.zip`: restore the image's settings, install BuketMatik, and the playlists and lists are back.

### Old images and certificates

- **No https in wget.** The busybox `wget` of older images cannot open `https://` addresses (`not an http or ftp url`, missing `ssl_client`), and GitHub only serves those. Let Python fetch the installer; it is on every image, because Enigma2 needs it. The installer then downloads the package the same way:

  ```sh
  # newer images (Python 3)
  python3 -c "import sys, urllib.request as u; sys.stdout.buffer.write(u.urlopen('https://github.com/mtanirkan50/buketmatik/releases/latest/download/installer.sh').read())" | sh
  # older images (Python 2)
  python -c "import sys, urllib2 as u; sys.stdout.write(u.urlopen('https://github.com/mtanirkan50/buketmatik/releases/latest/download/installer.sh').read())" | sh
  ```

  Where that does not work either, install a downloader with https support from the image's feed (`opkg update && opkg install wget`, or `curl`), or use the [manual installation](#manual-installation) from a computer.
- **Outdated CA certificates.** If the receiver cannot verify GitHub's certificate, the installer prints a warning and downloads again **without verification**. The package is still compared with `SHA256SUMS`, which protects against damaged downloads but not against a tampered connection, because that file comes the same way. When that matters, download the package and `SHA256SUMS` on a computer, check them there and install manually.

## Which package?

| Image | Receiver CPU (`uname -m`) | Package |
| --- | --- | --- |
| opkg images | `mips` | `buketmatik_mipsel.ipk` |
| opkg images | `armv7l`, `armv8l` | `buketmatik_armv7.ipk` |
| opkg images | `aarch64` | `buketmatik_aarch64.ipk` |
| DreamOS | `mips` (DM520, DM525, DM820, DM7080) | `buketmatik_mipsel.deb` |
| DreamOS | `armv7l` (DM900, DM920) | `buketmatik_armhf.deb` |
| DreamOS | `aarch64` (Dreambox One, Two) | `buketmatik_arm64.deb` |

The opkg packages declare `Architecture: all`, which every opkg accepts whatever name the image gives its CPU (`mips32el`, `cortexa15hf-neon-vfpv4`, `vuzero4k`, …); the program inside decides the CPU. Installing the package of another CPU stops before anything is unpacked, with a message naming the right one. On a 64-bit ARM kernel the ARMv7 package works as well. DreamOS's dpkg only accepts its own architecture (`dpkg --print-architecture`).

All packages are called `enigma2-plugin-extensions-buketmatik` and contain the same plugin; the `.deb` adds a systemd unit.

## Manual installation

Download the package from the table above and `SHA256SUMS` from the [latest release](https://github.com/mtanirkan50/buketmatik/releases/latest). Check the file: on Linux `sha256sum --ignore-missing -c SHA256SUMS`, on macOS `shasum -a 256 -c SHA256SUMS` (ignore the lines of files you did not download), on Windows `Get-FileHash .\buketmatik_armv7.ipk -Algorithm SHA256` and compare with the matching line.

### opkg images from a USB stick

1. Copy the `.ipk` to the root of a FAT32 USB stick and connect it to the receiver.
2. Open **Menu → Setup → Software management → Install local extension** (OpenATV; other images: *Software management → Install local IPK*, *Plugin browser → green → local*, …).
3. Select the stick and the BuketMatik package and confirm.

If a `buketmatik-config.xml` (exported from another receiver, or [written by hand](config-xml.md)) or a `buketmatik-backup.zip` (from **System → Backup**, renamed) is on the same stick, BuketMatik sets itself up from it. Otherwise open **Plugins → BuketMatik** on the TV and scan the QR code.

### opkg images over SSH or FTP

Copy the package to `/tmp` (FTP with FileZilla, `scp`, or from the USB stick) and run:

```sh
opkg install /tmp/buketmatik_armv7.ipk
```

The service starts at once and at every boot (`/etc/init.d/buketmatik`), and again by itself if it ever crashes.

### DreamOS

Copy the `.deb` to `/tmp` and run:

```sh
dpkg -i /tmp/buketmatik_armhf.deb
```

On DreamOS the service runs as the systemd unit `buketmatik.service` (`systemctl status buketmatik`); `/etc/init.d/buketmatik` forwards to systemctl, so the plugin's restart button works the same.

### Updating and moving from Dreaminator

BuketMatik looks once a day whether there is a new version and says so on the overview page. **System → Install version …** downloads the package for the receiver, checks it against `SHA256SUMS`, installs it and starts the new version; if that one does not answer, the old one comes back. **System → New versions** can also be set to install them by itself at night, or never to look. Restart the GUI once afterwards (**System → Restart interface**): Enigma2 keeps the old plugin in memory until then. The overview page says so, and the plugin on the TV asks for it.

Installing a newer package by hand, or running the installer again, works as well. Playlists, lists, settings and the password stay (they live in `/etc/buketmatik/`).

BuketMatik was called **Dreaminator** before. Its package (`dreaminator`) is replaced automatically: BuketMatik stops and disables the old service, which would otherwise block port 8088, and copies `/etc/dreaminator/` to `/etc/buketmatik/` once if BuketMatik has no settings yet. The old folder is kept; old `userbouquet.dreaminator_*` lists are removed at the next **Send to TV**.

## Open BuketMatik

1. On the TV, open **Menu → Plugins → BuketMatik**: it shows the address, a QR code and the password.
2. Scan the QR code with the phone: the page opens, already logged in. Or open `http://<receiver-address>:8088` on any phone, tablet or computer and type the password.
3. Bookmark the page. Reserve the receiver's IP address in your router, so the bookmark keeps working. A device you use stays logged in; a new password logs all the others out.

The password is created at the first start. **System → Access** in the web interface sets your own or a new random one, and changes the port if another program needs 8088. Forgotten? The QR code always works, and the **Menu** key in the plugin makes a new password. Programs log in with HTTP Basic authentication: user `admin` and the password (also in `/etc/buketmatik/web-password`).

Requests from the receiver itself (the plugin, EPGImport, the player) need no password, except for the System functions. Keep port 8088 in your home network and do not forward it to the internet. Provider logins are stored on the receiver in `/etc/buketmatik/`; remove them from logs and screenshots before you share them.

## From a playlist to your channel list

1. Open **Playlists → Add** and choose M3U link, M3U file, Xtream or Stalker.
2. For a portal, enter the address and the MAC from your provider. Login, password, serial number and device ID only if the provider requires them.
3. **How the channels get to the TV**:
   - **By themselves** (the default): one list per channel group, always up to date. Under **Only some groups, names** you choose the groups and a name in front of the lists. That is all: the lists appear on the TV as soon as the playlist is loaded.
   - **I choose them myself**: open **Channels**, star a channel to add it to a list, or turn a whole group into its own list. Then press **Send to TV**.
4. Reorder, rename and mix lists and channels in **My lists**; several channels at once with **Select**.

The lists appear as ordinary Enigma2 bouquets next to your existing channels, without a GUI restart. Instead of steps 1–3 you can also load a [config.xml](config-xml.md) under **Settings → Settings file**.

BuketMatik refreshes playlists and guides every night (04:00 by default) and brings the TV up to date. Leave the receiver in standby for that; after a full power-off it catches up at the next start, and a download that failed because the network was not there is tried again.

### How the lists are reloaded

After writing the bouquets, BuketMatik asks Enigma2 to re-read them:

1. through OpenWebif: `http://127.0.0.1/api/servicelistreload?mode=2`;
2. where that page does not exist (DreamOS, older images with the classic WebInterface): `http://127.0.0.1/web/servicelistreload?mode=2`;
3. where neither works — no web interface installed, or a password on it — the BuketMatik plugin inside Enigma2 reloads the lists itself. It asks the service every few seconds what there is to do, and then calls Enigma2's own `reloadServicelist()` and `reloadBouquets()`.

So nothing has to be set up. **Play on TV**, restarting the GUI and the guide import go through the plugin too, so they work without OpenWebif. If the receiver is set to show a single bouquet only, the overview page says so, and **Show all lists** changes that Enigma2 setting.

## Programme guide

BuketMatik reads XMLTV `.xml` and `.gz` guides, also several in order of priority, and matches them by `tvg-id`, channel name and `tvg-name` (with `tvg-shift`). Xtream and Stalker sources bring their own guide when no XMLTV link is set. A channel without a guide, or with the wrong one, can be given another in **Settings → Guide by channel** or in the channel's menu.

The guide in the receiver's channel list and infobar comes through **EPGImport / EPG-Importer**. BuketMatik installs it when the image's feed has it, enters itself as a source, and has the TV read the guide after every update. **Settings → Programme guide** shows when that last happened and starts it by hand.

Only on images where the plugin cannot reach EPGImport the page says so and shows the manual way: in EPG-Importer press **blue** for **Sources**, select **BuketMatik**, save with **green**, and turn on the automatic import at **05:00**. (On openATV, EPG-Importer is under **Menu → Setup → EPG → EPG-Importer**.)

The TV catalog and the programme in the web interface have their own guide and need no EPGImport.

## Players

**Settings → Player on the receiver** or `<streamtype>` in [config.xml](config-xml.md) chooses the Enigma2 player for the IPTV bouquets:

| Value | Player |
| --- | --- |
| `4097` | the image's own (GStreamer; on some receivers the hardware player). Works everywhere and is the default |
| `5001` | ServiceApp with gstplayer |
| `5002` | ServiceApp with exteplayer3 (ffmpeg); often the best for HLS and unusual streams |
| `1` | the receiver's DVB player, for plain MPEG-TS streams only: quick zapping, recording and timeshift like a satellite channel |

For `5001` and `5002` BuketMatik installs ServiceApp by itself if the image's feed has it. As long as ServiceApp or its player is missing, or Enigma2 has not been restarted since, the channels use `4097`, and the overview page says so.

## Existing receiver bouquets

**My lists → Receiver bouquets** shows bouquets made by OpenWebif or other plugins. Rename, reorder or remove entries in a draft, then **Save to TV** for that bouquet. A revision check refuses to save over a file another plugin changed meanwhile; **Undo** restores the last save. Deleted bouquets can be recovered from `/etc/buketmatik/receiver-undo/`.

## Backup, restore and other receivers

- **System → Backup → Download backup** puts everything into one file: playlists with their logins, all lists with your own order, the TV library and the settings. **Restore a backup** reads it on this or another receiver.
- BuketMatik also keeps a small copy in the image's settings folder (`/etc/enigma2/buketmatik-backup.zip`), so the image's own backup includes it. After a new image, restore the image's settings and install BuketMatik: it finds the copy and is set up again. The tick under **System → Backup** turns it off.
- **Settings → Settings file** exports and imports a [config.xml](config-xml.md) with the playlists and settings only: readable, editable, and the same for a whole set of receivers.

All three contain logins and MAC addresses: keep them private.

## Optional TMDB descriptions

Under **Settings → TMDB descriptions and posters**, enter your own [TMDB v3 API key](https://www.themoviedb.org/settings/api) and choose the language. TMDB then supplies titles, descriptions, ratings and pictures for the films and series of Stalker portals. Playback does not depend on it.

## Catch-up

Select an IPTV channel in a bouquet, press **Menu** and choose **BuketMatik catch-up** (on images without that menu hook the same entry is added to the channel-list menu). **CH− / CH+** change the day; **OK** plays a past programme. The EPG key can open it too: on OpenHDF/OpenATV assign **Plugins/Extensions/BuketMatikEPG/1** under **Menu → Setup → Remote control → HotKey settings → EPG/Guide**. Catch-up needs M3U archive attributes from the provider; Xtream and Stalker archives are planned.

## Service control and log

The **System** page of the web interface restarts BuketMatik and the receiver's interface, shows the log and saves it. In a terminal:

```sh
/etc/init.d/buketmatik restart      # opkg images (DreamOS: forwards to systemctl)
systemctl status buketmatik         # DreamOS
tail -n 100 /tmp/buketmatik.log     # log, in RAM, cleared on reboot
/usr/bin/buketmatik -version
```

The service leaves Enigma2 most of the memory: it limits its own heap to a fifth of the RAM (64–256 MB); set `GOMEMLIMIT` in the init script or unit to override.

## Troubleshooting

The overview page lists what needs attention, usually with a button that fixes it. For a [problem report](https://github.com/mtanirkan50/buketmatik/issues), **System → Log and diagnostics → Download diagnostics** saves receiver, image, log and settings in one file, without passwords and MAC addresses; of a playlist's address only the server is left.

<details>
<summary>The web interface does not open</summary>

Find the receiver's address under **Menu → Information → Network** or in **Plugins → BuketMatik** and use `http://<address>:8088` from a device in the same network. An address starting with `169.254` means the receiver got no address from the router. Then restart the service and look at the log:

```sh
/etc/init.d/buketmatik restart
tail -n 100 /tmp/buketmatik.log
```

If another program already uses port 8088, BuketMatik takes the next free one (8089–8099) and keeps it: **Plugins → BuketMatik** shows the address. You can choose one yourself under **System → Access**, or in the file `/etc/buketmatik/port` (restart the service afterwards).

</details>

<details>
<summary>The password is not accepted</summary>

**Plugins → BuketMatik** on the TV shows it; its **Menu** key makes a new one, and the QR code logs in without it. Capital and small letters count. After five wrong passwords you have to wait before the next one, up to a minute.

</details>

<details>
<summary>The package does not install</summary>

- *"this package is built for … receivers"*: you picked the package of another CPU. `uname -m` tells which one you need (table above), or use the installer.
- *Too little free space*: `df -h /` shows how much is left. Remove plugins you do not use, or give an old receiver with 64 MB flash a USB stick as flash extension.
- DreamOS *"package architecture (…) does not match system"*: take the `.deb` matching `dpkg --print-architecture`.
- ServiceApp or EPGImport stay *missing* under **System → Helper plugins**: the image's feed does not have them. BuketMatik works without them, with the 4097 player and without a guide in the channel list.
- The service does not start: `/usr/bin/buketmatik -version` must print the version. On very old MIPS kernels a build with an old Go version crashed (`futexwakeup … returned -89`); release packages are built with Go 1.26.10 or newer.

</details>

<details>
<summary>The plugin is missing, or the lists do not appear on the TV</summary>

Usually the plugin appears right after the installation. On an image without OpenWebif or WebInterface nobody can tell the running Enigma2 about it: restart the GUI once (Menu → Standby/Restart → Restart GUI). After that BuketMatik does it itself, also from **System → Restart interface**. A **Send to TV** error in the web interface shows what went wrong.

</details>

<details>
<summary>A channel does not play</summary>

Use the channel's stream check in the web interface: it shows the response time, container, codecs and speed (it briefly uses one provider connection). Playback, seeking, subtitles and audio tracks depend on the receiver, the image, the player (4097/5001/5002) and the provider. Try another player under **Settings → Playback**; for an Xtream account also the other **Xtream stream format**. If the provider refuses the playlist or the guide with *403*, choose another **Name sent to the provider** under **Settings → Playlist updates**.

</details>

<details>
<summary>No channel logos</summary>

**Settings → Channel logos on the TV** shows the folder and how many logos are there. BuketMatik asks the plugin where the image's skins look for picons and writes them there. Some skins show picons only after they have been turned on in the skin's settings.

</details>

## Remove BuketMatik

In the web interface: **System → Remove BuketMatik…**, with a tick for deleting playlists, lists and settings too. Or in a terminal:

```sh
wget -qO- https://github.com/mtanirkan50/buketmatik/releases/latest/download/installer.sh | sh -s uninstall
wget -qO- https://github.com/mtanirkan50/buketmatik/releases/latest/download/installer.sh | sh -s -- uninstall --purge   # with all settings
```

or `opkg remove enigma2-plugin-extensions-buketmatik` (DreamOS: `dpkg -r`, or `dpkg -P` with all settings).

BuketMatik takes its lists, logos and its guide source off the TV; satellite lists and those of other plugins stay as they are. Playlists, lists and settings stay in `/etc/buketmatik/` unless you delete them too, and are back on the TV when BuketMatik is installed again. The original `bouquets.tv` from before the first installation is kept as `bouquets.tv.buketmatik-backup`.
