# config.xml — setup without the tablet

[Back to the README](../README.md)

BuketMatik can be set up from a file, like e2m3u2bouquet's `config.xml`. This is meant for receiver images and installers: put the file on the box and the IPTV bouquets appear without opening the web interface.

- Location: `/etc/buketmatik/config.xml` (another path: `buketmatik -config <file>`).
- Template: the package installs `/etc/buketmatik/config.xml.example` ([source](../packaging/config.xml.example)).
- Read at start and within 30 seconds after every change. The file is applied only when its content changes, so changes made later on the tablet stay until the file changes again.
- A mistake (broken XML, unknown type, invalid MAC, …) changes nothing; the error is shown on the TV under Plugins → BuketMatik and in the web interface.

## Import, export and entering by hand

No file copying is needed. In the web interface, **Settings → Settings file (import / export)** (or **Quick start** on the overview page):

- **Export (download)** downloads `buketmatik-config.xml` with this receiver's playlists (portals, Xtream accounts, playlist links, automatic bouquets), settings and language. Import it on the next receiver to set it up the same way, or edit it and import it here again.
- **Import** checks the file first. A usable file is kept as `/etc/buketmatik/config.xml` and applied at once: the playlists in it are added or updated, refreshed and sent to the TV. A file with a mistake is refused with the reason, and nothing changes. Importing the same file again adds nothing twice: playlists with the same name are updated.

Everything in the file can also be entered by hand, and both work together:

| In the file | By hand in the web interface |
| --- | --- |
| `<supplier>` with its portal, MAC, account or link | **Playlists → Add** or **Edit** |
| `<allbouquet>`, `<includegroups>`, `<excludegroups>`, `<bouquetprefix>` | **Playlists → Edit → Automatic lists** |
| `<streamtype>`, `<refreshhour>`, `<bouquettop>`, `<picons>` | **Settings** |
| `<language>` | **Settings → Language** (written into config.xml, where the TV plugin reads it too; only that line changes) |

An import only touches the playlists named in the file: playlists added by hand stay. Changes made by hand after an import stay until a changed file is imported or copied to the receiver.

The exported file contains MAC addresses and passwords: keep it private. Playlists uploaded as a file cannot travel in it; upload them again on the new receiver.

The same is available to scripts: `POST /api/config` with the XML as the body, `GET /api/config/export`, and `PUT /api/language` with `{"language": "tr"}` (`auto`, `tr`, `de` or `en`).

## Global settings

| Element | Values | Effect |
| --- | --- | --- |
| `<language>` | `auto`, `tr`, `de`, `en` | Interface language of the web page and the TV plugin. `auto` (or missing) follows the receiver's menu language (`config.misc.locale` on openATV 7+, `config.osd.language` on older images; openATV on a Vu+ starts in German). |
| `<streamtype>` | `4097`, `5001`, `5002` | Player for the IPTV bouquets: GStreamer, ServiceApp gstplayer, ServiceApp exteplayer3. |
| `<refreshhour>` | `-1`, `0`–`23` | Hour of the nightly refresh; `-1` turns it off. |
| `<bouquettop>` | `0`, `1` | IPTV bouquets below (0) or above (1) the existing bouquets. |
| `<picons>` | `0`, `1` | Channel logos as Enigma2 picons. |

A missing element leaves the current setting unchanged.

## `<supplier>`

One element per portal, account or playlist. Suppliers are matched by `<name>`; a supplier removed from the file, or set to `<enabled>0</enabled>`, is removed from BuketMatik together with its bouquets.

| Element | For | Meaning |
| --- | --- | --- |
| `<name>` | all | Required, unique. |
| `<enabled>` | all | `0` removes the supplier. Default `1`. |
| `<type>` | all | `stalker`, `xtream` or `m3u`. |
| `<portal>` | stalker | Portal address as given by the provider (`…/c/`, `…/stalker_portal/c/`, `…/portal.php`). |
| `<mac>` | stalker | MAC registered at the provider, or `auto` for the receiver's own `eth0` MAC. |
| `<serial>`, `<deviceid>`, `<deviceid2>` | stalker | Only when the provider asks for them. |
| `<server>`, `<username>`, `<password>` | xtream | Xtream Codes account. `username`/`password` are also the optional portal login for Stalker. |
| `<m3uurl>` | m3u | Playlist URL. |
| `<epgurl>` | all | Optional XMLTV guide(s), comma separated. |
| `<allbouquet>` | all | `1`: one bouquet per provider group, rebuilt with every refresh (new channels appear, removed ones disappear). |
| `<bouquetprefix>` | all | Optional text in front of the automatic bouquet names (`IPTV - Sport`). |
| `<includegroups>` | all | Only these groups, comma separated, `*` and `?` wildcards, case-insensitive. |
| `<excludegroups>` | all | Leave these groups out (applied after `includegroups`). |

Automatic bouquets follow the provider: edits made to them on the tablet are replaced at the next refresh. Make your own list on the tablet for a hand-picked selection.
