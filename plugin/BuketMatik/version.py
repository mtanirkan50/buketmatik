# -*- coding: utf-8 -*-
"""The plugin's version; the package build writes the number (tools/mkipk)."""
from __future__ import absolute_import

import io
import os
import re

VERSION = "dev"
HERE = os.path.dirname(os.path.abspath(__file__))


def installed():
    """The version of the files on the disk. After an update it differs from
    VERSION, the code Enigma2 has loaded, until Enigma2 restarts."""
    try:
        with io.open(os.path.join(HERE, "version.py"), encoding="utf-8") as f:
            found = re.search(u'^VERSION = "([^"]+)"', f.read(), re.M)
    except (IOError, OSError, ValueError):
        found = None
    return str(found.group(1)) if found else VERSION


def updated():
    return installed() != VERSION
