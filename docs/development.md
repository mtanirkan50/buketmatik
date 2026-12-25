# Development

[Back to the README](../README.md) · [Installation](installation.md) · [Roadmap](../ROADMAP.md)

## Toolchain

- **Go 1.26.10+** for the service and the receiver cross-compilation (no C compiler or SDK).
- **Node.js 20+** for browser-module regression tests.
- **Python 3** for the plugin harness; Python 2.7 is also tested (CI: `python:2.7-slim`).
- **Docker** for the virtual receiver (OrbStack works on macOS).
- A POSIX `sh` for the installer and package-script tests (dash and busybox in CI).

The compiler version matters on old receiver kernels. Go 1.26.0 crashed with `futexwakeup ... returned -89` on the real DM520's Linux 3.4 kernel even though the executable ran in QEMU. Go 1.26.8 was verified on that receiver. Current releases require 1.26.10+ to include the crypto/x509 security fix GO-2026-6809.

## Everyday commands

```sh
make dev          # local service on :8088; receiver files under ./dev
make test         # go vet, Go tests and Node tests
make web-test     # isolated responsive browser regression (Chrome + npx)
make binaries     # dist/{mipsel,armv7,aarch64}/buketmatik, static
make packages     # the six packages in dist/
make ipk-armv7    # one of them (ipk-mipsel, ipk-aarch64, deb-mipsel, deb-armhf, deb-arm64)
make release      # packages, installer.sh and SHA256SUMS in dist/release/
make deploy HOST=192.168.1.45 CPU=armv7  # build and install the opkg package over SSH
make logs HOST=192.168.1.45              # receiver log
make icons        # regenerate application icons
make ui-assets    # regenerate native TV artwork from ui_theme.py
```

`make dev` uses local directories and disables OpenWebif. The web interface is plain HTML, CSS and JavaScript embedded with Go's `embed`; it has no frontend build step. Local tests can load playlists and EPG using `file:///absolute/path` URLs. The package version defaults to the Makefile's `VERSION`; override it explicitly when preparing a different build.

`make web-test` builds the current service and launches an isolated headless Chrome session through `npx agent-browser@0.41.2` (downloaded on first use). It creates temporary invented sources, channels and lists, disables receiver access and nightly refresh, and removes the temporary state afterward. It checks Channels, My lists, Playlists and Settings at 360, 390, 768, 1024 and 1440 CSS pixels, including long Latin/Cyrillic names, empty/missing channels, phone density, menu placement/dismissal/focus, touch target sizes, favorites, search, pointer/keyboard sorting and the floating send panel. Set `BUKETMATIK_WEB_SCREENSHOTS=/absolute/output/path` to retain rendered phone, tablet, desktop and open-menu screenshots. Normal `make test` skips the browser check; CI's fast Node tests need no browser or npm download.

## Packages

There is one static executable per CPU family (`CGO_ENABLED=0`, `-trimpath`, `-s -w`, version via `-X main.version`), with no dependency on the image's libc:

| CPU | Go target | opkg package | DreamOS package |
| --- | --- | --- | --- |
| mipsel | `GOARCH=mipsle GOMIPS=softfloat` (runs with and without FPU) | `buketmatik_mipsel.ipk` | `buketmatik_mipsel.deb` |
| armv7 | `GOARCH=arm GOARM=7` | `buketmatik_armv7.ipk` | `buketmatik_armhf.deb` |
| aarch64 | `GOARCH=arm64` | `buketmatik_aarch64.ipk` | `buketmatik_arm64.deb` |

`tools/mkipk` writes both formats (ar archive of `debian-binary`, `control.tar.gz`, `data.tar.gz`) on any OS and refuses an executable that is not a static little-endian ELF of the package's CPU. The package is `enigma2-plugin-extensions-buketmatik`; `Replaces`/`Conflicts: dreaminator, buketmatik` make opkg and dpkg remove the older packages. The opkg packages say `Architecture: all`, because images name their architecture differently (`mips32el`, `cortexa15hf-neon-vfpv4`, `vuzero4k`, ...); their `preinst` compares `uname -m` with the CPU instead, before anything is unpacked, and looks at the kernel version and the free space. ServiceApp and EPGImport are not named as dependencies, because a feed without them would stop some versions of opkg; the service installs them after the first start (`internal/app/packages.go`). The `.deb` names its Debian architecture, adds `/lib/systemd/system/buketmatik.service` and `md5sums`, and its scripts use systemctl when systemd runs, the init script otherwise. Both keep `/etc/init.d/buketmatik`, which forwards to systemctl when the unit is in charge. All maintainer scripts exit at once when `$D` is set (offline image builds), set an explicit `PATH`, and take over a Dreaminator installation (stop and disable its service, copy `/etc/dreaminator` once). On a real removal `prerm` runs `buketmatik -cleanup`, which takes the lists, logos and guide source off the TV; on an update it does not. With `SOURCE_DATE_EPOCH` set, packages are reproducible.

`make deploy HOST=... CPU=...` builds and installs the opkg package of that CPU over SSH. The simulator emulates the DM520 (MIPS); ARM packages are checked under QEMU and, for ARM64, installed on CI's ARM64 runner.

An update from the web interface (`internal/selfupdate`) downloads the package next to its checksum, then a copy of the service in `/tmp` (`buketmatik -apply-update <plan>`), detached from the service, runs opkg or dpkg, waits for the new version to answer and otherwise puts the old program back. `/etc/buketmatik/update.json` tells the web interface how it went.

`installer.sh` is the one-line installer. `tools/installertest` runs it against fake receivers (fake `uname`, `opkg`, `dpkg`, `curl`, `wget` in a private `PATH`) under every POSIX shell found; `tools/mkipk`'s tests run the maintainer scripts and the init script the same way.

## Virtual Dreambox

```sh
make sim          # build the package and start the Docker simulator
make plugin-test  # Python 3 and 2.7 harness plus simulator API integration
make sim-logs     # container log
make sim-stop     # stop the container
make sim-reset    # remove simulator state and volumes
```

- `http://localhost:8088`: the web interface.
- `http://localhost:8090`: a simulated TV with bouquets, infobar, HLS/MPEG-TS playback proxy, bouquet format validation, EPGImport and logs.
- `dist/plugin-preview.html`: plugin screen previews generated by the harness.

The simulator unpacks the **same `.ipk`**, then runs its MIPS executable through QEMU with `-cpu 4Kc` (MIPS32 without an FPU). It has no system certificates. `tools/fakebox` emulates OpenWebif's `statusinfo`, `servicelistreload`, `zap` and `powerstate`, strictly parses bouquets, and repeats EPGImport's mapping flow.

Add a Stalker source at `http://127.0.0.1/stalker_portal/c/` with a MAC beginning `00:1A:79` for the demo portal. The catalog integration harness uses a separate demo category with 60 movies, metadata, posters and server search. The archive fixture is at `http://127.0.0.1/archive/playlist.m3u` and models sliding HLS and finite VOD recordings. The local `dev/` directory is mounted as `/media/dev`, so fixtures can use `file:///media/dev/demo.m3u`.

The plugin harness replaces Enigma2 modules with stubs, exercises remote actions, stale callbacks, source isolation, all three Stalker series modes, fresh playback links and return navigation. It runs on Python 2.7 and Python 3, against stand-ins for OE images, VTi and DreamOS at HD, Full HD and 4K skin sizes. It cannot certify the receiver's actual player, GUI, Linux 3.4 kernel, codec support, HDMI audio, physical remote or installed EPGImport version. Track those checks separately in the roadmap.

## Architecture

```text
Phone / tablet / computer              TV / remote
          | HTTP :8088                      | Enigma2 plugin
          v                                 v
Receiver: /usr/bin/buketmatik (Go service + embedded web interface)
  |-- M3U / Xtream / Stalker -> source caches and selected lists
  |-- native catalog API -> Python plugin -> Enigma2 MoviePlayer
  |-- bouquets -> /etc/enigma2 -> reload: OpenWebif /api, WebInterface /web,
  |                                  or the plugin (eDVBDB)
  |-- things only Enigma2 can do -> the plugin asks POST /api/plugin/poll
  |-- XMLTV -> filtered EPG + compact guide indexes -> EPGImport
  |-- provider artwork -> picons / native ePicLoad poster decoding
  `-- optional TMDB -> metadata and pre-shaded backdrops
```

The plugin's question every few seconds (`plugin/BuketMatik/link.py`, `internal/app/plugin.go`) carries what the plugin knows (image, model, screen, player, EPGImport, picon folders) and the results of the last commands; the answer carries new ones: reload the lists, zap or play, restart the interface, import the guide, show all bouquets. The plugin names the commands it knows, so service and plugin of different versions get along. Without a web interface on the image everything still works, and nothing needs OpenWebif's password.

The service asks for the password in the web interface with a login page and a signed cookie, and accepts HTTP Basic for programs. Requests from the receiver itself (plugin, EPGImport, player) need none, except for everything under `/api/system`. Requests that change something must come from the page itself (Origin/Referer), and only for addresses of the receiver (Host), which keeps other websites out.

Managed IPTV service references use stable SID/TSID values derived from the source and channel, with ONID `1DE`, so EPGImport can map programmes to them. Synchronization writes `userbouquet.buketmatik_*` files and retains unrelated bouquet index entries. The separate receiver editor changes an external bouquet only when explicitly saved.

Stalker bouquet URLs point to `http://127.0.0.1:8088/stalker/<source>/<channel>`. The service obtains a fresh `create_link` URL and redirects the player; the media stream goes directly to the player. Portal sessions are retained and renewed once on authorization failure; a watchdog reports activity while viewing. HTTPS uses embedded Go root certificates to support images with outdated system roots.

## Source map

| Path | Responsibility |
| --- | --- |
| `cmd/buketmatik` | Service entry point and flags |
| `internal/app` | State, sources, lists, catalog, library, EPG and overnight updates; `plugin.go` (talk with the TV plugin), `schedule.go` (what happens by itself), `backup.go`, `packages.go` (helper plugins), `update.go`, `system.go`, `guide_match.go`, `storage.go` (small flash) |
| `internal/playlist` | M3U parsing, archive URLs and Xtream live TV |
| `internal/stalker` | Portal client; `stalkertest` provides fixtures and the demo portal |
| `internal/tmdb` | Matching, API client and metadata caches |
| `internal/epg` | Streaming XMLTV filter and compact programme indexes |
| `internal/probe` | HTTP/HLS stream checks and MPEG-TS codec detection |
| `internal/picon` | Logo conversion and receiver picon directory selection |
| `internal/enigma` | Bouquets, lamedb, OpenWebif, the classic WebInterface and EPGImport files |
| `internal/box` | Receiver model, image, CPU, memory, disks and clock |
| `internal/selfupdate` | Looking for, downloading and installing a new release |
| `internal/logbuf`, `internal/redact` | Log in RAM and on disk; removing logins from log and diagnostics |
| `internal/i18n` | Texts of the service in Turkish and German |
| `internal/server` | HTTP/JSON API, login and QR code |
| `web/static` | Web interface (`app.js` and one module per page) and application icons |
| `plugin/BuketMatik` | Native Enigma2 plugin, `ui_epgkey` / `ui_bouquet` bouquet integration and TV artwork |
| `plugin/BuketMatikEPG` | Separate EPG event-information/hotkey plugin entry |
| `tools/genicons`, `tools/genui` | Application and TV artwork generators |
| `packaging`, `tools/mkipk` | Init script, systemd unit, config.xml template and the `.ipk`/`.deb` builder |
| `installer.sh`, `tools/installertest`, `tools/ci` | One-line installer, its tests and CI's install test |
| `sim`, `tools/fakebox`, `tools/plugin-harness` | Virtual receiver and Python test harness |
| `docs` | User guides and engineering plans/specifications |

The TV plugin talks to the service in `link` (questions, commands), `receiver` (what it does inside Enigma2) and `daemon` (starting the service). It separates `ui_shell` (catalog), `ui_detail` (cards), `ui_guide` (daily guide), `ui_search`, `ui_widgets`, `ui_images`, `ui_models` (focus/paging without Enigma2) and `ui_theme`. Geist fonts are bundled under the [SIL Open Font License](../plugin/BuketMatik/fonts/OFL.txt). HD/FHD assets live in `ui/hd` and `ui/fhd`.

## Receiver files

| Path | Contents |
| --- | --- |
| `/usr/bin/buketmatik` | Service executable |
| `/etc/init.d/buketmatik` | Boot/service control (forwards to systemctl on DreamOS) |
| `/lib/systemd/system/buketmatik.service` | Service unit (DreamOS `.deb` only) |
| `/etc/buketmatik/` | Settings, source caches, uploads, filtered EPG and guide indexes; `web-password`, `port`, `config.xml`, `update.json`. When the flash is small (under 512 MB) and a disk or stick is connected, the guide files are in its `buketmatik/` folder |
| `/etc/enigma2/buketmatik-backup.zip` | Copy of settings and lists for the image's own backup |
| `/etc/buketmatik/library.json` | Movie/series favorites and recents |
| `/etc/buketmatik/receiver-undo/` | Receiver bouquet recovery snapshots |
| `/usr/lib/enigma2/python/Plugins/Extensions/BuketMatik/` | Enigma2 plugin |
| `/usr/share/enigma2/picon/` or detected picon directory | Managed channel logos |
| `/tmp/buketmatik.log` | RAM-backed log, cleared on reboot |

State is written atomically with file/directory synchronization and a previous-version `.bak`. Corrupt files are retained as `.broken-…` for recovery. Catalog artwork uses bounded memory and `/tmp` files instead of repeated flash writes.

## Contributing

Include the receiver model, image/build, Python version and BuketMatik version in a bug report. Describe how to reproduce the problem and attach redacted logs. Distinguish simulator results from real receiver checks. For changes, run the relevant checks and `make test`; native plugin changes also need `make sim` and `make plugin-test`.

## CI and releases

GitHub Actions (`.github/workflows/ci.yml`) runs on every push and pull request:

- `make test` (go vet, Go tests including the installer and package-script sandboxes under dash and busybox, Node tests), the secret scan and `make plugin-unit` on Python 3;
- the plugin unit tests on Python 2.7 in a `python:2.7-slim` container;
- deterministic artwork regeneration on ARM64 (vector curve coverage can round a few alpha values differently on AMD64, so update artwork on an ARM64 host);
- the Docker MIPS simulator with the Python 2.7/3 API integration;
- `make release`, `tools/check_packages.py`, `dpkg-deb` on all six packages and QEMU start of the three executables (MIPS32 4Kc without FPU, Cortex-A9, ARM64), uploaded as the `release-assets` artifact;
- on an ARM64 runner (`tools/ci/install-test.sh`): install over Dreaminator and over an older BuketMatik, crash, restart, self-update, and removal — of the `.deb` with dpkg and systemd, of the `.ipk` with OpenWrt's opkg and busybox, with opkg 0.6.3 (newer images), and by hand in a container without systemd.

These checks do not replace receiver and player testing.

For a release, update `VERSION` in the Makefile and write `docs/releases/v<version>.md`. After a green CI run on main, push the tag `v<version>`. The release workflow checks that the tag, `VERSION` and the notes match, runs the same CI and publishes the six packages, `installer.sh` and `SHA256SUMS` under stable names, so `https://github.com/mtanirkan50/buketmatik/releases/latest/download/<file>` always points to the newest one. An existing draft for the tag is refreshed and published; an already published release is never overwritten.
