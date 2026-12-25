# Security

Use the latest stable release, currently **1.1.0**. Security fixes target the current release and development branch; older versions are not maintained separately. See the [installation guide](docs/installation.md) for supported receivers and package selection.

BuketMatik is intended for a trusted home network. Its web interface asks other devices for a password, slows down guessing, and refuses requests that other websites send through your browser. Requests from the receiver itself need no password, except for the System functions (backup, password, updates, removal, …). The connection is plain HTTP: do not expose port 8088 to the internet.

Provider credentials and playlists are stored in `/etc/buketmatik/` on the receiver, and a copy in `/etc/enigma2/buketmatik-backup.zip` for the image's own backup (can be switched off). Backups and exported settings files contain them too. The log and the diagnostics file leave out passwords, MAC addresses and playlist addresses.

Updates come from this repository's GitHub releases over HTTPS and are compared with the release's `SHA256SUMS`. They are not signed separately. The service does not transcode streams.

Use **Report a vulnerability** on the repository's [Security page](https://github.com/mtanirkan50/buketmatik/security) when private reporting is enabled. If that option is unavailable, ask the maintainer for a private contact channel without disclosing exploit details. Include the version, receiver/image, reproduction steps and impact in the private report. Do not post provider credentials, API keys, MAC addresses or credential-bearing stream URLs in public issues, screenshots or logs.

Receiver firmware, Enigma2 players, OpenWebif and EPGImport are maintained by their respective projects. Include their versions when they affect a report.
