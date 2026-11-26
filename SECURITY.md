# Security

Use the latest stable release, currently **1.0.0**. Security fixes target the current release and development branch; older versions are not maintained separately. See the [installation guide](docs/installation.md) for supported receivers and package selection.

BuketMatik is intended for a trusted home network. Its HTTP interface asks other devices for a password (user `admin`, password in `/etc/buketmatik/web-password`); requests from the receiver itself need none. Do not expose port 8088 to the internet. Provider credentials and playlists are stored in `/etc/buketmatik/` on the receiver. The service does not transcode streams.

Use **Report a vulnerability** on the repository's [Security page](https://github.com/mtanirkan50/buketmatik/security) when private reporting is enabled. If that option is unavailable, ask the maintainer for a private contact channel without disclosing exploit details. Include the version, receiver/image, reproduction steps and impact in the private report. Do not post provider credentials, API keys, MAC addresses or credential-bearing stream URLs in public issues, screenshots or logs.

Receiver firmware, Enigma2 players, OpenWebif and EPGImport are maintained by their respective projects. Include their versions when they affect a report.
