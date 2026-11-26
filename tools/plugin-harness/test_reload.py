# -*- coding: utf-8 -*-
"""The channel-list reload the plugin carries out for the service on images
without OpenWebif; no receiver or network required. Python 2.7 and 3."""
from __future__ import absolute_import

import os
import sys
import unittest

import run as harness

harness.install_fakes()
sys.path.insert(0, os.path.join(harness.ROOT, "plugin", "BuketMatik"))
import plugin  # noqa: E402
import reload_watch  # noqa: E402
import ui_api  # noqa: E402


class Timer(object):
    """eTimer with a callback list (most images)."""

    def __init__(self):
        self.callback = []
        self.active = None

    def start(self, ms, single=False):
        self.active = (ms, single)

    def stop(self):
        self.active = None

    def fire(self):
        self.active = None
        for fn in list(self.callback):
            fn()


class Signal(object):
    def __init__(self):
        self.handlers = []

    def connect(self, fn):
        self.handlers.append(fn)
        return ("connection", fn)


class DreamTimer(object):
    """DreamOS's eTimer: no callback list, a timeout signal instead."""

    def __init__(self):
        self.timeout = Signal()
        self.active = None

    def start(self, ms, single=False):
        self.active = (ms, single)

    def stop(self):
        self.active = None

    def fire(self):
        self.active = None
        for fn in list(self.timeout.handlers):
            fn()


class Job(object):
    def __init__(self, fn, args):
        self.fn, self.args = fn, args
        self.callbacks = None

    def addCallbacks(self, ok, failed):
        self.callbacks = (ok, failed)
        return self

    def run(self):
        """Run in the 'thread', answer on the 'GUI thread'."""
        try:
            value = self.fn(*self.args)
        except Exception as e:  # noqa: BLE001
            self.callbacks[1](harness.Failure(e))
        else:
            self.callbacks[0](value)


class Threads(object):
    def __init__(self):
        self.jobs = []

    def defer(self, fn, *args):
        job = Job(fn, args)
        self.jobs.append(job)
        return job

    def run_all(self):
        while self.jobs:
            self.jobs.pop(0).run()


class Service(object):
    """The service's side: the pending request and the acknowledgements."""

    def __init__(self, pending=0):
        self.pending = pending
        self.asked = 0
        self.acks = []
        self.down = False

    def ask(self):
        self.asked += 1
        if self.down:
            raise IOError("connection refused")
        return self.pending

    def done(self, request):
        self.acks.append(request)
        if request == self.pending:
            self.pending = 0


def watcher(service, timer=None, reload=None):
    threads = Threads()
    reloads = []
    w = reload_watch.ReloadWatcher(timer or Timer(), threads.defer, service.ask, service.done,
                                   reload or (lambda: reloads.append(1)))
    return w, threads, reloads


class ReloadWatcherTest(unittest.TestCase):
    def test_nothing_pending_reloads_nothing(self):
        service = Service()
        w, threads, reloads = watcher(service)
        w.start()
        self.assertEqual(w.timer.active, (reload_watch.INTERVAL, True))
        w.timer.fire()
        threads.run_all()
        self.assertEqual((service.asked, reloads, service.acks), (1, [], []))
        self.assertEqual(w.timer.active, (reload_watch.INTERVAL, True))

    def test_pending_request_is_reloaded_once_and_acknowledged(self):
        service = Service(pending=3)
        w, threads, reloads = watcher(service)
        w.start()
        w.timer.fire()
        threads.run_all()
        self.assertEqual((reloads, service.acks, service.pending), ([1], [3], 0))
        w.timer.fire()
        threads.run_all()
        self.assertEqual(reloads, [1], "OpenWebif's own reloads leave nothing pending")

    def test_one_question_at_a_time(self):
        service = Service()
        w, threads, unused = watcher(service)
        w.tick()
        w.tick()  # the answer has not arrived: no second request
        self.assertEqual(len(threads.jobs), 1)
        self.assertIsNone(w.timer.active, "the timer waits for the answer")
        threads.run_all()
        self.assertEqual(service.asked, 1)

    def test_unreachable_service_is_asked_less_often(self):
        service = Service(pending=1)
        service.down = True
        w, threads, reloads = watcher(service)
        w.tick()
        threads.run_all()
        self.assertEqual(reloads, [])
        self.assertEqual(w.timer.active, (reload_watch.UNREACHABLE, True))
        service.down = False
        w.timer.fire()
        threads.run_all()
        self.assertEqual(reloads, [1])
        self.assertEqual(w.timer.active, (reload_watch.INTERVAL, True))

    def test_failed_reload_is_not_acknowledged_and_never_raises(self):
        service = Service(pending=2)

        def broken():
            raise RuntimeError("eDVBDB busy")
        w, threads, unused = watcher(service, reload=broken)
        w.tick()
        threads.run_all()
        self.assertEqual(service.acks, [])
        self.assertEqual(w.timer.active, (reload_watch.INTERVAL, True), "asked again later")

    def test_stopped_watcher_stays_quiet(self):
        service = Service(pending=1)
        w, threads, reloads = watcher(service)
        w.tick()
        w.stop()
        threads.run_all()  # an answer after the stop
        self.assertIsNone(w.timer.active)
        w.tick()
        self.assertEqual(threads.jobs, [])

    def test_dreamos_timer_signal(self):
        service = Service(pending=5)
        timer = DreamTimer()
        w, threads, reloads = watcher(service, timer=timer)
        self.assertEqual(w.connection, ("connection", w.tick), "the connection is kept")
        w.start()
        timer.fire()
        threads.run_all()
        self.assertEqual((reloads, service.acks), ([1], [5]))


class EnigmaSideTest(unittest.TestCase):
    def setUp(self):
        import enigma
        calls = self.calls = []

        class DB(object):
            def reloadServicelist(self):
                calls.append("servicelist")

            def reloadBouquets(self):
                calls.append("bouquets")

        class eDVBDB(object):
            @staticmethod
            def getInstance():
                return DB()
        enigma.eDVBDB = eDVBDB
        self.requests = []
        self.original = ui_api.request_json

        def request_json(path, body=None, timeout=35, convert=True, method=None):
            self.requests.append((path, body))
            return self.answer
        ui_api.request_json = request_json
        self.answer = {"pending": 0}
        reload_watch.stop()

    def tearDown(self):
        ui_api.request_json = self.original
        reload_watch.stop()

    def test_reload_like_openwebif(self):
        reload_watch.reload_lists()
        self.assertEqual(self.calls, ["servicelist", "bouquets"])

    def test_service_answers(self):
        self.answer = {"pending": 7}
        self.assertEqual(reload_watch.pending(), 7)
        self.answer = {}
        self.assertEqual(reload_watch.pending(), 0)
        self.answer = []
        self.assertEqual(reload_watch.pending(), 0)
        reload_watch.acknowledge(7)
        self.assertEqual(self.requests[-1], ("/api/reload-request", {"done": 7}))

    def test_session_start_runs_one_watcher(self):
        entry = plugin.Plugins()[-1]
        self.assertEqual(entry.where, "sessionstart")
        entry.fnc(reason=0, session=object())
        entry.fnc(reason=0, session=object())  # a second session start
        self.assertEqual(len(reload_watch.WATCHER), 1)
        w = reload_watch.WATCHER[0]
        self.assertEqual(w.timer.active, reload_watch.INTERVAL)
        # The harness runs deferred jobs at once: ask, reload, acknowledge.
        self.answer = {"pending": 4}
        w.tick()
        self.assertEqual(self.calls, ["servicelist", "bouquets"])
        self.assertEqual(self.requests[-1], ("/api/reload-request", {"done": 4}))
        entry.fnc(reason=1)
        self.assertEqual(reload_watch.WATCHER, [])
        self.assertIsNone(w.timer.active)


class TimersOnEveryImage(unittest.TestCase):
    def test_dreamos_timer_gets_a_kept_connection(self):
        import timers
        fired = []
        timer = DreamTimer()
        conn = timers.connect(timer, lambda: fired.append(1))
        self.assertIsNotNone(conn)
        timer.fire()
        self.assertEqual(fired, [1])
        self.assertIsNone(timers.connect(Timer(), lambda: None))

    def test_no_screen_uses_the_callback_list_directly(self):
        # DreamOS's eTimer has no callback list: every timer goes through
        # timers.connect, which knows both kinds.
        folder = os.path.join(harness.ROOT, "plugin", "BuketMatik")
        found = []
        for name in sorted(os.listdir(folder)):
            if not name.endswith(".py") or name == "timers.py":
                continue
            with open(os.path.join(folder, name), "rb") as f:
                for number, line in enumerate(f, 1):
                    if b".callback.append(" in line:
                        found.append("%s:%d" % (name, number))
        self.assertEqual(found, [])


if __name__ == "__main__":
    unittest.main()
