# -*- coding: utf-8 -*-
"""The BuketMatik service as a program: restart it, and start it again when
nothing else does.

The init script keeps the service running. This is the second net: an image
that never calls the script at boot, or a receiver that ran out of memory
and lost the script as well.
"""
from __future__ import absolute_import

import os
import time

INIT = "/etc/init.d/buketmatik"
PROGRAM = "/usr/bin/buketmatik"
STOPPED = "/var/run/buketmatik.stopped"  # written by "stop": the owner wants it off
SYSTEMD = "/run/systemd/system"  # systemd looks after its services itself
SILENT = 90  # seconds without an answer before it is started
PAUSE = 600  # seconds between two attempts


def run(action):
    """Calls the init script and waits for it: not on the GUI thread.

    The service must not inherit the files Enigma2 has open, or a tuner and
    the web interface's port stay taken after Enigma2 has gone."""
    try:
        import subprocess
    except ImportError:  # a slim Python 2 image
        return os.system("%s %s </dev/null >/dev/null 2>&1" % (INIT, action))
    with open(os.devnull, "r+b") as null:
        return subprocess.call([INIT, action], stdin=null, stdout=null, stderr=null, close_fds=True)


class Watchdog(object):
    def __init__(self, clock=time.time):
        self.clock = clock
        self.since = None  # when it stopped answering
        self.tried = None

    def answered(self):
        self.since = None

    def due(self):
        """True when the service should be started now. Called after every
        question it did not answer."""
        now = self.clock()
        if self.since is None or now < self.since:  # the clock was set back
            self.since = now
        if now - self.since < SILENT or self.tried is not None and 0 <= now - self.tried < PAUSE:
            return False
        if os.path.exists(STOPPED) or os.path.isdir(SYSTEMD) or not os.access(INIT, os.X_OK) or not os.path.exists(PROGRAM):
            return False
        self.tried = now
        return True
