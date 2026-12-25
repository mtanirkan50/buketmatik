# -*- coding: utf-8 -*-
"""The plugin's side of the talk with the BuketMatik service.

Every few seconds, for as long as Enigma2 runs, the plugin asks the service
what there is to do (POST /api/plugin/poll) and does it: reload the channel
lists, play a channel, import the guide, restart the interface. The next
question carries the results. So the service works on images without any web
interface, and does things no web interface offers.

One question at a time, in a background thread; the answers arrive on the
GUI thread. Nothing here blocks the GUI or raises into Enigma2.
"""
from __future__ import absolute_import

try:
    from . import daemon, receiver, timers, ui_api, version
except (ImportError, ValueError):
    import daemon
    import receiver
    import timers
    import ui_api
    import version

INTERVAL = 4000  # ms between two questions; the service may ask for another
FAST = 300  # when a result is waiting to be sent
STARTING = 5000  # while the service does not answer: it is starting …
UNREACHABLE = 30000  # … or stopped
RETRIES = 6


def ask(question):
    """Background thread."""
    return ui_api.request_json("/api/plugin/poll", body=question, timeout=8)


class Link(object):
    def __init__(self, timer, defer, session=None, ask=ask, reload=receiver.reload_lists, watchdog=None, start=None):
        self.timer = timer
        self.defer = defer
        self.known_session = session
        self.ask = ask
        self.reload = reload
        self.watchdog = watchdog or daemon.Watchdog()
        self.start_service = start or (lambda: daemon.run("start"))
        self.asking = False
        self.stopped = False
        self.failures = 0
        self.need_info = True
        self.done = 0  # the reload request carried out last
        self.results = []
        self.after = []  # to do once the results have arrived
        self.connection = timers.connect(timer, self.tick)

    def session(self):
        """Enigma2's session. A plugin loaded while Enigma2 runs is not
        given one; the infobar has it."""
        if self.known_session is None:
            from Screens.InfoBar import InfoBar
            self.known_session = getattr(InfoBar.instance, "session", None)
        return self.known_session

    def start(self, delay=INTERVAL):
        self.stopped = False
        self.timer.start(delay, True)

    def stop(self):
        self.stopped = True
        self.timer.stop()

    def next(self, delay):
        if not self.stopped:
            self.timer.start(delay, True)

    def question(self):
        q = {"done": self.done, "results": list(self.results), "status": {}}
        session = self.session()
        if session is not None:
            q["status"] = receiver.status(session)
        if self.need_info:
            q["info"] = receiver.info(version.VERSION)
        return q

    def tick(self):
        if self.asking or self.stopped:
            return
        self.asking = True
        try:
            question = self.question()
            sent = len(question["results"])
            self.defer(self.ask, question).addCallbacks(lambda answer: self.answered(answer, question, sent), self.unanswered)
        except Exception:
            receiver.note("question")
            self.asking = False
            self.next(UNREACHABLE)

    def answered(self, answer, question, sent):
        self.asking = False
        self.failures = 0
        self.watchdog.answered()
        # The service has them now.
        del self.results[:sent]
        if question["done"] == self.done:
            self.done = 0
        if "info" in question:
            self.need_info = False
        if self.stopped:
            return
        after, self.after = self.after, []
        delay = INTERVAL
        try:
            self.work(answer if isinstance(answer, dict) else {})
            delay = max(1000, min(60000, int(answer.get("interval") or INTERVAL)))
        except Exception:
            receiver.note("answer")
        self.next(FAST if self.results or self.done else delay)
        for fn in after:
            try:
                fn()
            except Exception:
                receiver.note("command")

    def work(self, answer):
        if answer.get("needInfo"):
            self.need_info = True
        pending = int(answer.get("pending") or 0)
        if pending:
            try:
                self.reload()
                self.done = pending
            except Exception:  # not acknowledged, so the service asks again
                receiver.note("reload")
        for command in answer.get("commands") or ():
            session = self.session()
            if session is None:
                code, after = "no session", None
            else:
                code, after = receiver.carry_out(session, command.get("name"), command.get("args"))
            self.results.append({"id": command.get("id"), "ok": not code, "error": code})
            if after is not None:
                self.after.append(after)
            if command.get("name") in ("multibouquet", "epg-import"):
                self.need_info = True

    def unanswered(self, failure):
        self.asking = False
        self.need_info = True  # a service that starts anew knows nothing
        self.failures += 1
        if isinstance(getattr(failure, "value", None), ui_api.HTTPError):
            self.watchdog.answered()  # it runs, whatever is wrong
        elif self.watchdog.due():
            self.defer(self.start_service).addCallbacks(lambda unused: None, lambda unused: None)
        if self.failures > 1 and self.after:
            # The answer did not arrive; what was promised happens anyway.
            after, self.after = self.after, []
            for fn in after:
                try:
                    fn()
                except Exception:
                    receiver.note("command")
        self.next(STARTING if self.failures <= RETRIES else UNREACHABLE)


RUNNING = []


def start(session=None):
    """Called when the session starts, and at once when the plugin is loaded
    into a running Enigma2; the second call only brings the session."""
    if RUNNING:
        if session is not None:
            RUNNING[0].known_session = session
        return RUNNING[0]
    from enigma import eTimer
    from twisted.internet import threads
    link = Link(eTimer(), threads.deferToThread, session)
    link.start()
    RUNNING.append(link)
    return link


def stop():
    while RUNNING:
        RUNNING.pop().stop()
