---
name: Bug report
about: Report a reproducible problem with BuketMatik
title: ''
labels: ''
assignees: ''
---

**Setup**

Open the web interface, choose System → Log and diagnostics → Download diagnostics, and attach the file. It names the receiver, the image and the versions, and holds no passwords, MAC addresses or playlist links.

If the web interface does not open, fill in:
- Receiver model:
- Image and version:
- BuketMatik version and package file:
- Output of `ls -d /usr/lib*/enigma2; python3 -V; python -V`:
- Output of `/etc/init.d/buketmatik status` (DreamOS: `systemctl status buketmatik`):

**Steps to reproduce**
1.
2.

**Expected and actual behavior**

**Screenshots or crash log**

Remove provider credentials, API keys, MAC addresses and stream URLs. Report vulnerabilities privately using SECURITY.md.
