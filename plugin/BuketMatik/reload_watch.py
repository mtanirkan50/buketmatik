# -*- coding: utf-8 -*-
"""Reload Enigma2's channel lists when the BuketMatik service asks for it.

The service makes Enigma2 re-read the bouquets through OpenWebif or the
classic WebInterface. Where neither can (not installed, protected by a
password, failing), it leaves a request for this watcher, which runs from
the start of the Enigma2 session: every few seconds it asks the service in a
background thread (GET /api/reload-request), and when a request is pending it
reloads the lists on the GUI thread and acknowledges the request. Nothing
here blocks the GUI or raises into Enigma2. Python 2 and 3.
"""
from __future__ import absolute_import

try:
    from . import timers, ui_api
except (ImportError, ValueError):
    import timers
    import ui_api

INTERVAL = 4000         # ms between two questions to the service
UNREACHABLE = 30000     # while the service does not answer (starting, stopped)


def pending():
    """The request to carry out, 0 = none (background thread)."""
    answer = ui_api.request_json("/api/reload-request", timeout=5)
    try:
        return int(answer.get("pending") or 0)
    except (AttributeError, TypeError, ValueError):
        return 0


def acknowledge(request):
    ui_api.request_json("/api/reload-request", body={"done": request}, timeout=5)


def reload_lists():
    """What OpenWebif's servicelistreload does: lamedb, then the bouquets."""
    from enigma import eDVBDB
    db = eDVBDB.getInstance()
    db.reloadServicelist()
    db.reloadBouquets()


connect = timers.connect


class ReloadWatcher(object):
    """One question at a time: the single-shot timer is started again only
    after the previous answer arrived."""

    def __init__(self, timer, defer, ask=pending, done=acknowledge, reload=reload_lists):
        self.timer = timer
        self.defer = defer
        self.ask = ask
        self.done = done
        self.reload = reload
        self.asking = False
        self.stopped = False
        self.connection = connect(timer, self.tick)

    def start(self, delay=INTERVAL):
        self.stopped = False
        self.timer.start(delay, True)

    def stop(self):
        self.stopped = True
        self.timer.stop()

    def tick(self):
        if self.asking or self.stopped:
            return
        self.asking = True
        try:
            self.defer(self.ask).addCallbacks(self.answered, self.unreachable)
        except Exception:
            self.asking = False
            self.start(UNREACHABLE)

    def answered(self, request):
        self.asking = False
        if request:
            try:
                self.reload()
            except Exception:  # never into Enigma2; asked again next time
                pass
            else:
                self.defer(self.done, request).addCallbacks(lambda unused: None, lambda unused: None)
        if not self.stopped:
            self.start(INTERVAL)

    def unreachable(self, unused):
        self.asking = False
        if not self.stopped:
            self.start(UNREACHABLE)


WATCHER = []


def start():
    """Called once per Enigma2 session (WHERE_SESSIONSTART)."""
    if WATCHER:
        return WATCHER[0]
    try:
        from enigma import eTimer
        from twisted.internet import threads
        watcher = ReloadWatcher(eTimer(), threads.deferToThread)
        watcher.start()
    except Exception:
        return None
    WATCHER.append(watcher)
    return watcher


def stop():
    while WATCHER:
        WATCHER.pop().stop()
