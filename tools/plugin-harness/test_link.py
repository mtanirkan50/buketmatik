# -*- coding: utf-8 -*-
"""The plugin's talk with the service (link.py), what it does inside Enigma2
for it (receiver.py), and starting the service (daemon.py); no receiver or
network required. Python 2.7 and 3, IMAGE=oea|dreamos|vuplus."""
from __future__ import absolute_import

import json
import os
import shutil
import sys
import tempfile
import types
import unittest

import run as harness

harness.install_fakes()
sys.path.insert(0, os.path.join(harness.ROOT, "plugin", "BuketMatik"))
import daemon  # noqa: E402
import enigma  # noqa: E402
import link  # noqa: E402
import plugin  # noqa: E402
import receiver  # noqa: E402
import ui_api  # noqa: E402
import version  # noqa: E402
from Components.config import config  # noqa: E402
from Screens.MessageBox import MessageBox  # noqa: E402

SECRET = "http://portal.test/live/user/secret-password/1.ts"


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
        self.jobs.append(Job(fn, args))
        return self.jobs[-1]

    def run_all(self):
        while self.jobs:
            self.jobs.pop(0).run()


class Service(object):
    """The service's side: keeps the questions, gives prepared answers."""

    def __init__(self, *answers):
        self.answers = list(answers)
        self.questions = []
        self.down = None

    def ask(self, question):
        json.dumps(question)  # what the real request does with it
        self.questions.append(question)
        if self.down is not None:
            raise self.down
        return dict({"version": "1", "pending": 0, "commands": [], "interval": 4000, "needInfo": False},
                    **(self.answers.pop(0) if self.answers else {}))


class RecordTimer(object):
    next = -1

    def getNextRecordingTime(self):
        return self.next


class Nav(object):
    def __init__(self):
        self.recordings = []
        self.played = []
        self.RecordTimer = RecordTimer()

    def getRecordings(self):
        return self.recordings

    def getCurrentlyPlayingServiceReference(self):
        return self.played[-1] if self.played else None

    getCurrentlyPlayingServiceOrGroup = getCurrentlyPlayingServiceReference

    def playService(self, ref):
        self.played.append(ref)

    def stopService(self):
        self.played.append(None)


class Session(object):
    def __init__(self):
        self.nav = Nav()
        self.opened = []
        self.busy = False
        self.current_dialog = None

    def open(self, cls, *args, **kwargs):
        if self.busy:
            raise RuntimeError("modal open are allowed only from a screen which is modal!")
        self.opened.append((cls.__name__, args))

    def openWithCallback(self, callback, cls, *args):
        self.callback = callback
        self.opened.append((cls.__name__, args))


def talk(service, session=None, **kwargs):
    threads = Threads()
    kwargs.setdefault("reload", lambda: None)
    kwargs.setdefault("watchdog", daemon.Watchdog(lambda: 0))
    return link.Link(enigma.eTimer(), threads.defer, session or Session(), service.ask, **kwargs), threads


def turn(talk, threads):
    """The timer's time has come, and the answer arrives."""
    harness.fire(talk.timer)
    threads.run_all()


class Enigma(unittest.TestCase):
    """Enigma2's modules the commands and facts need, as this image has them."""

    def setUp(self):
        calls = self.calls = []
        self.session = Session()
        self.saved_modules = dict(sys.modules)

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
        enigma.getEnigmaVersionString = lambda: "2026-11-02"
        enigma.quitMainloop = lambda code: calls.append(("quit", code))

        standby = harness.module("Screens.Standby")
        standby.inStandby = None

        class TryQuitMainloop(object):
            pass
        standby.TryQuitMainloop = TryQuitMainloop
        self.standby = standby
        notifications = harness.module("Tools.Notifications")
        notifications.AddNotification = lambda screen, *args, **kwargs: calls.append((screen.__name__, args, kwargs))

        class HardwareInfo(object):
            def get_device_name(self):
                return "dm900"
        harness.module("Tools.HardwareInfo").HardwareInfo = HardwareInfo

        class ServiceReference(object):
            def __init__(self, ref):
                self.ref = ref

            def getServiceName(self):
                return self.ref.name
        harness.module("ServiceReference").ServiceReference = ServiceReference

        class Setting(object):
            def __init__(self, value):
                self.value = value

            def save(self):
                calls.append(("saved", self.value))
        config.usage.multibouquet = Setting(False)
        self.setting = Setting
        module = sys.modules["Components.config"]
        module.configfile = types.ModuleType("configfile")
        module.configfile.save = lambda: calls.append("settings written")

        harness.module("Components.Renderer")
        picon = harness.module("Components.Renderer.Picon")
        if harness.DREAMOS:
            class Picon(object):
                searchPaths = ("/data/%s/", "/usr/share/enigma2/%s/")
        elif harness.OLD:
            class Picon(object):
                searchPaths = ("/usr/share/enigma2/%s/", "/media/cf/%s/", "/media/usb/%s/")
        else:
            class Picon(object):
                pass
            picon.searchPaths = ["/usr/share/enigma2/", "/media/hdd/picon/"]
            picon.lastPiconPath = "/media/hdd/picon/"
            picon.initPiconPaths = lambda: calls.append("picon folders")
        picon.Picon = Picon
        if not harness.OLD:
            system = harness.module("Components.SystemInfo")

            class BoxInfo(object):
                @staticmethod
                def getItem(name):
                    return {"displaydistro": "openATV", "imgversion": "7.6", "displaybrand": "Vu+", "displaymodel": "Zero 4K"}.get(name)
            system.BoxInfo = BoxInfo

    def tearDown(self):
        for name in set(sys.modules) - set(self.saved_modules):
            self.forget(name)
        del receiver._waiting[:]

    def forget(self, name, missing=False):
        """Enigma2 without this module; missing: importing it fails."""
        parent, _, child = name.rpartition(".")
        if parent and hasattr(sys.modules.get(parent), child):
            delattr(sys.modules[parent], child)
        if missing:
            sys.modules[name] = None
        else:
            sys.modules.pop(name, None)


class LinkTest(Enigma):
    def test_the_first_question_introduces_this_enigma(self):
        service = Service({}, {}, {"needInfo": True})
        t, threads = talk(service)
        t.start()
        self.assertEqual(t.timer.active, link.INTERVAL)
        for _ in range(4):
            turn(t, threads)
        self.assertEqual(["info" in q for q in service.questions], [True, False, False, True], "again only when asked")
        info = service.questions[0]["info"]
        self.assertEqual(info["version"], version.VERSION)
        self.assertEqual(info["commands"], sorted(receiver.COMMANDS))
        self.assertEqual(t.timer.active, 4000)

    def test_lists_are_reloaded_once_and_acknowledged_at_once(self):
        reloads = []
        service = Service({"pending": 3}, {})
        t, threads = talk(service, reload=lambda: reloads.append(1))
        turn(t, threads)
        self.assertEqual(reloads, [1])
        self.assertEqual(t.timer.active, link.FAST, "the service waits for the acknowledgement")
        turn(t, threads)
        self.assertEqual([q["done"] for q in service.questions], [0, 3])
        turn(t, threads)
        self.assertEqual(service.questions[-1]["done"], 0, "acknowledged once")
        self.assertEqual(reloads, [1])

    def test_a_failed_reload_is_not_acknowledged(self):
        def broken():
            raise RuntimeError("eDVBDB busy")
        service = Service({"pending": 2}, {"pending": 2})
        t, threads = talk(service, reload=broken)
        turn(t, threads)
        turn(t, threads)
        self.assertEqual([q["done"] for q in service.questions], [0, 0])
        self.assertEqual(t.timer.active, 4000, "asked again later")

    def test_results_travel_with_the_next_question_and_survive_a_failure(self):
        service = Service({"commands": [{"id": 7, "name": "message", "args": {"text": "Hi", "timeout": 5}},
                                        {"id": 8, "name": "dance", "args": {}}]})
        t, threads = talk(service)
        turn(t, threads)
        self.assertEqual(t.timer.active, link.FAST)
        service.down = IOError("connection refused")
        turn(t, threads)
        service.down = None
        turn(t, threads)
        turn(t, threads)
        expected = [{"id": 7, "ok": True, "error": ""}, {"id": 8, "ok": False, "error": "unknown command"}]
        self.assertEqual([q["results"] for q in service.questions], [[], expected, expected, []])

    def test_the_restart_waits_until_its_answer_has_arrived(self):
        service = Service({"commands": [{"id": 1, "name": "restart-gui", "args": {"force": False}}]})
        session = Session()
        t, threads = talk(service, session)
        turn(t, threads)
        self.assertEqual(session.opened, [])
        turn(t, threads)
        self.assertEqual(service.questions[-1]["results"], [{"id": 1, "ok": True, "error": ""}])
        self.assertEqual(session.opened, [("TryQuitMainloop", (3,))])
        turn(t, threads)
        self.assertEqual(len(session.opened), 1, "once")

    def test_a_promised_restart_happens_without_the_service_too(self):
        service = Service({"commands": [{"id": 1, "name": "restart-gui", "args": {}}]})
        session = Session()
        t, threads = talk(service, session)
        turn(t, threads)
        service.down = IOError("connection refused")
        turn(t, threads)
        turn(t, threads)
        self.assertEqual(session.opened, [("TryQuitMainloop", (3,))])

    def test_one_question_at_a_time(self):
        service = Service()
        t, threads = talk(service)
        t.tick()
        t.tick()  # the answer has not arrived: no second request
        self.assertEqual(len(threads.jobs), 1)
        self.assertIsNone(t.timer.active, "the timer waits for the answer")
        threads.run_all()
        self.assertEqual(len(service.questions), 1)

    def test_an_unreachable_service_is_asked_less_often(self):
        service = Service()
        service.down = IOError("connection refused")
        t, threads = talk(service)
        waits = []
        for _ in range(link.RETRIES + 2):
            turn(t, threads)
            waits.append(t.timer.active)
        self.assertEqual(waits, [link.STARTING] * link.RETRIES + [link.UNREACHABLE] * 2)
        service.down = None
        turn(t, threads)
        self.assertEqual(t.timer.active, 4000)
        self.assertIn("info", service.questions[-1], "a service that starts anew knows nothing")

    def test_a_stopped_talk_stays_quiet(self):
        reloads = []
        service = Service({"pending": 1})
        t, threads = talk(service, reload=lambda: reloads.append(1))
        t.tick()
        t.stop()
        threads.run_all()  # an answer after the stop
        self.assertEqual((t.timer.active, reloads), (None, []))
        t.tick()
        self.assertEqual(threads.jobs, [])

    def test_strange_answers_do_no_harm(self):
        for answer in ({"interval": 5}, {"interval": 10 ** 9}, {"interval": "soon"}, {"pending": None, "commands": None}):
            t, threads = talk(Service(answer))
            turn(t, threads)
            self.assertTrue(1000 <= t.timer.active <= 60000, (answer, t.timer.active))
        t, threads = talk(Service())
        t.ask = lambda question: ["no", "object"]
        turn(t, threads)
        self.assertEqual(t.timer.active, link.INTERVAL)

    def test_the_service_is_started_when_it_stays_away(self):
        started = []

        class Watchdog(object):
            answers = 0
            asked = 0

            def answered(self):
                self.answers += 1

            def due(self):
                self.asked += 1
                return self.asked == 3
        dog = Watchdog()
        service = Service()
        t, threads = talk(service, watchdog=dog, start=lambda: started.append(1))
        service.down = IOError("connection refused")
        for _ in range(4):
            turn(t, threads)
        self.assertEqual((started, dog.asked), ([1], 4))
        service.down = ui_api.HTTPError("http://127.0.0.1/x", 500, "err", {}, None)
        turn(t, threads)
        self.assertEqual((dog.asked, dog.answers), (4, 1), "a service that answers with an error runs")

    def test_a_plugin_loaded_later_finds_the_session(self):
        from Screens.InfoBar import InfoBar
        service = Service({"commands": [{"id": 1, "name": "message", "args": {"text": "a"}}]},
                          {"commands": [{"id": 2, "name": "message", "args": {"text": "b"}}]})
        threads = Threads()
        t = link.Link(enigma.eTimer(), threads.defer, None, service.ask, reload=lambda: None)
        turn(t, threads)
        self.assertEqual(t.results, [{"id": 1, "ok": False, "error": "no session"}])
        InfoBar.instance = InfoBar(Session())
        try:
            turn(t, threads)
            self.assertEqual(t.results, [{"id": 2, "ok": True, "error": ""}])
        finally:
            InfoBar.instance = None


class ReceiverTest(Enigma):
    def epg_import(self, running=False, clear=False, ticked=("BuketMatik", "Rytec")):
        calls = self.calls
        harness.module("Plugins.Extensions")
        harness.module("Plugins.Extensions.EPGImport")
        module = harness.module("Plugins.Extensions.EPGImport.plugin")
        module.CONFIG_PATH = "/etc/epgimport"
        module.lastImportResult = (1700000000, 1234)

        class Importer(object):
            sources = None

            def isImportRunning(self):
                return running
        module.epgimport = Importer()

        class EPGConfig(object):
            @staticmethod
            def loadUserSettings():
                return {"sources": list(ticked)}

            @staticmethod
            def enumSources(path, filter=None):
                for name in ("Rytec", "BuketMatik", "Other"):
                    if name in filter:
                        yield name
        module.EPGConfig = EPGConfig
        module.startImport = lambda: calls.append(("import", module.epgimport.sources))
        config.plugins.epgimport = types.ModuleType("epgimport")
        config.plugins.epgimport.enabled = self.setting(True)
        config.plugins.epgimport.wakeup = self.setting([6, 5])
        config.plugins.epgimport.clear_oldepg = self.setting(clear)
        return module

    def do(self, name, **args):
        return receiver.carry_out(self.session, name, args)

    def test_reload_like_openwebif(self):
        receiver.reload_lists()
        self.assertEqual(self.calls, ["servicelist", "bouquets"])

    def test_what_the_service_learns(self):
        info = receiver.info("1.1.0")
        json.dumps(info)
        self.assertEqual((info["version"], info["enigma"], info["screen"], info["multiBouquet"]),
                         ("1.1.0", "2026-11-02", "%dx%d" % (harness.WIDTH, harness.WIDTH * 9 // 16), False))
        self.assertEqual(info["python"], "%d.%d.%d" % sys.version_info[:3])
        self.assertNotIn("epgImport", info, "not installed")
        if harness.DREAMOS:
            self.assertEqual(info["piconDirs"], ["/data/picon", "/usr/share/enigma2/picon"])
        elif harness.OLD:
            self.assertEqual(info["piconDirs"], ["/usr/share/enigma2/picon", "/media/cf/picon", "/media/usb/picon"])
        else:
            self.assertEqual(info["piconDirs"], ["/media/hdd/picon", "/usr/share/enigma2"], "the one in use first")
            self.assertEqual((info["image"], info["imageVersion"], info["model"]), ("openATV", "7.6", "Vu+ Zero 4K"))
        if harness.OLD:
            self.assertNotIn("image", info)
            self.assertEqual(info["model"], "dm900")
        self.epg_import()
        info = receiver.info("1.1.0")
        self.assertEqual(info["epgImport"], {"enabled": True, "running": False, "time": "06:05", "source": True, "last": "1234"})

    def test_an_image_without_any_of_it_still_gets_an_answer(self):
        for name in ("Components.Renderer.Picon", "Tools.HardwareInfo", "Screens.Standby", "ServiceReference"):
            self.forget(name, missing=True)
        del enigma.getEnigmaVersionString
        info = receiver.info("1")
        self.assertEqual(info["commands"], sorted(receiver.COMMANDS))
        self.assertNotIn("enigma", info)
        self.assertNotIn("standby", receiver.status(self.session))

    def test_the_state_of_the_tv(self):
        self.assertEqual(receiver.status(self.session), {"standby": False, "recording": False, "current": ""})
        ref = enigma.eServiceReference(SECRET)
        ref.setName(b"Das \xc2\x86Erste\xc2\x87" if sys.version_info[0] == 2 else u"Das \x86Erste\x87")
        self.session.nav.playService(ref)
        self.standby.inStandby = object()
        self.session.nav.RecordTimer.next = receiver.time.time() + 100
        now = receiver.status(self.session)
        self.assertEqual(now, {"standby": True, "recording": True, "current": u"Das Erste"})
        self.session.nav.RecordTimer.next = receiver.time.time() + 4000
        self.assertFalse(receiver.status(self.session)["recording"], "a timer in an hour does not count")
        self.session.nav.recordings = [object()]
        self.assertTrue(receiver.status(self.session)["recording"])

    def test_play_a_channel(self):
        self.assertEqual(self.do("zap", ref=SECRET), ("", None))
        self.assertEqual([r.toString() for r in self.session.nav.played], [SECRET])

    def test_play_wakes_the_receiver_first(self):
        class Standby(object):
            def Power(self):
                calls.append("wake")
        calls = self.calls
        self.standby.inStandby = Standby()
        self.assertEqual(self.do("zap", ref=SECRET), ("", None))
        self.assertEqual((self.calls, self.session.nav.played), (["wake"], []), "after Enigma2 returned to the old channel")
        harness.fire(receiver._waiting[0][0])
        self.assertEqual(len(self.session.nav.played), 1)
        self.assertEqual(receiver._waiting, [])

    def test_a_film_from_the_web_interface(self):
        def film(name):
            return {"url": "http://provider.example/%s.mp4?token=abc" % name, "name": name, "serviceType": 4097, "headers": {"User-Agent": "MAG"}}
        self.assertEqual(self.do("play", playback=film("one")), ("", None))
        (name, args), = self.session.opened
        self.assertEqual(name, "CatalogPlayer")
        self.assertIn("one.mp4?token=abc#User-Agent=MAG", args[0].toString())

        # Another one while it plays takes its place: the player stays.
        from catalog_player import CatalogPlayer
        self.session.nav.playService("TRT 1")
        player = self.session.current_dialog = CatalogPlayer(self.session, args[0])
        self.assertEqual(self.do("play", playback=film("two")), ("", None))
        self.assertEqual(len(self.session.opened), 1)
        self.assertIn("two.mp4", self.session.nav.played[-1].toString())
        player.close()
        self.assertEqual(self.session.nav.played[-1], "TRT 1", "the channel from before")
        self.session.current_dialog = None

        self.session.busy = True
        self.assertEqual(self.do("play", playback=film("three")), ("busy", None))
        self.assertEqual(self.do("play", playback={"url": "file:///etc/passwd"}), ("ValueError", None))

    def test_a_film_wakes_the_receiver_first(self):
        class Standby(object):
            def Power(self):
                pass
        self.standby.inStandby = Standby()
        self.assertEqual(self.do("play", playback={"url": "http://provider.example/film.mp4"}), ("", None))
        self.assertEqual(self.session.opened, [])
        harness.fire(receiver._waiting[0][0])
        self.assertEqual([name for name, args in self.session.opened], ["CatalogPlayer"])
        self.session.busy = True  # nothing gets out of the timer
        self.do("play", playback={"url": "http://provider.example/film.mp4"})
        harness.fire(receiver._waiting[0][0])

    def test_message(self):
        self.assertEqual(self.do("message", text=u"Grüße", timeout=5), ("", None))
        name, args, kwargs = self.calls[0]
        self.assertEqual((name, harness.to_text(args[0]), args[1], kwargs), ("MessageBox", u"Grüße", MessageBox.TYPE_INFO, {"timeout": 5}))

    def test_several_bouquets_are_switched_on_once(self):
        self.assertEqual(self.do("multibouquet"), ("", None))
        self.assertEqual(self.calls, [("saved", True), "settings written"])
        self.do("multibouquet")
        self.assertEqual(len(self.calls), 2, "nothing to change")

    def test_guide_import(self):
        self.assertEqual(self.do("epg-import"), ("epgimport-missing", None))
        self.epg_import()
        self.assertEqual(self.do("epg-import"), ("", None))
        self.assertEqual(self.calls, [("import", ["BuketMatik"])], "the owner's other sources keep their times")
        self.epg_import(clear=True)
        self.do("epg-import")
        self.assertEqual(sorted(self.calls[-1][1]), ["BuketMatik", "Rytec"], "it empties the guide first")
        self.epg_import(running=True)
        self.assertEqual(self.do("epg-import"), ("epgimport-running", None))

    def test_new_logo_folders(self):
        self.assertEqual(self.do("picon-folders"), ("", None))
        self.assertEqual(self.calls, [] if harness.OLD else ["picon folders"])

    def test_restart_never_cuts_a_recording(self):
        self.session.nav.recordings = [object()]
        self.assertEqual(self.do("restart-gui"), ("recording", None))
        self.assertEqual(self.do("restart-gui", force=False), ("recording", None))
        code, leave = self.do("restart-gui", force=True)
        self.assertEqual((code, self.calls), ("", []))
        leave()
        self.assertEqual((self.calls, self.session.nav.played), ([("quit", 3)], [None]))

    def test_restart_waits_for_another_dialog(self):
        unused, leave = self.do("restart-gui")
        self.session.busy = True
        leave()
        self.assertEqual(self.calls, [("TryQuitMainloop", (3,), {})])

    def test_errors_never_carry_addresses(self):
        def broken(ref):
            raise RuntimeError("cannot play " + SECRET)
        self.session.nav.playService = broken
        self.assertEqual(self.do("zap", ref=SECRET), ("RuntimeError", None))
        self.assertEqual(self.do("zap"), ("KeyError", None))

    def test_the_parental_pin_on_every_image(self):
        from Components.ParentalControl import parentalControl
        ref, asked = enigma.eServiceReference("1:0:1"), []
        self.assertEqual(receiver.may_play(self.session, ref, None), receiver.PLAY)

        def modern(ref, callback, session=None):
            asked.append(session)
            return False

        def older(ref, callback):
            asked.append(callback)
            return False
        original = parentalControl.isServicePlayable
        try:
            parentalControl.isServicePlayable = modern
            self.assertEqual(receiver.may_play(self.session, ref, None), receiver.PIN_ASKED)
            parentalControl.isServicePlayable = older
            callback = object()
            self.assertEqual(receiver.may_play(self.session, ref, callback), receiver.PIN_LATER)
            self.assertEqual(asked, [self.session, callback])
        finally:
            parentalControl.isServicePlayable = original

    def test_exceptions_are_noted_and_the_note_stays_small(self):
        folder = tempfile.mkdtemp()
        original, receiver.LOG = receiver.LOG, os.path.join(folder, "plugin.log")
        try:
            for _ in range(400):
                try:
                    raise ValueError("broken")
                except ValueError:
                    receiver.note("test")
            size = os.path.getsize(receiver.LOG)
            self.assertTrue(200 < size < 52000, size)
            with open(receiver.LOG) as f:
                self.assertIn("ValueError: broken", f.read())
            receiver.LOG = os.path.join(folder, "missing", "plugin.log")
            receiver.note("nowhere to write")
        finally:
            receiver.LOG = original
            shutil.rmtree(folder)


class DaemonTest(unittest.TestCase):
    def setUp(self):
        self.folder = tempfile.mkdtemp()
        self.original = (daemon.INIT, daemon.PROGRAM, daemon.STOPPED, daemon.SYSTEMD, os.access)
        daemon.INIT, daemon.PROGRAM, daemon.STOPPED, daemon.SYSTEMD = [
            os.path.join(self.folder, n) for n in ("init", "program", "stopped", "systemd")]
        for name in (daemon.INIT, daemon.PROGRAM):
            open(name, "w").close()
        os.access = lambda path, mode: os.path.exists(path)
        self.now = 1000.0
        self.dog = daemon.Watchdog(lambda: self.now)

    def tearDown(self):
        daemon.INIT, daemon.PROGRAM, daemon.STOPPED, daemon.SYSTEMD, os.access = self.original
        shutil.rmtree(self.folder)

    def silent(self, seconds):
        """No answer for some time, asked every five seconds."""
        due = 0
        for _ in range(int(seconds // 5)):
            due += self.dog.due()
            self.now += 5
        return due

    def test_started_after_a_while_and_then_seldom(self):
        self.assertEqual(self.silent(90), 0, "it may just be starting")
        self.assertEqual(self.silent(10), 1)
        self.assertEqual(self.silent(500), 0)
        self.assertEqual(self.silent(200), 1)
        self.dog.answered()
        self.assertEqual(self.silent(90), 0)

    def test_a_clock_that_jumps_is_no_reason(self):
        self.silent(20)
        self.now -= 500000  # the receiver learned the time
        self.assertEqual(self.silent(80), 0)

    def test_never_against_the_owner_or_systemd(self):
        for prepare, undo in ((lambda: open(daemon.STOPPED, "w").close(), lambda: os.remove(daemon.STOPPED)),
                              (lambda: os.mkdir(daemon.SYSTEMD), lambda: os.rmdir(daemon.SYSTEMD)),
                              (lambda: os.remove(daemon.PROGRAM), lambda: open(daemon.PROGRAM, "w").close()),
                              (lambda: os.remove(daemon.INIT), lambda: open(daemon.INIT, "w").close())):
            prepare()
            self.assertEqual(self.silent(300), 0)
            undo()
        self.assertEqual(self.silent(10), 1)

    def test_the_service_inherits_nothing(self):
        import subprocess
        seen = []
        original = subprocess.call
        subprocess.call = lambda args, **kwargs: seen.append((args, kwargs)) or 0
        try:
            self.assertEqual(daemon.run("restart"), 0)
        finally:
            subprocess.call = original
        args, kwargs = seen[0]
        self.assertEqual(args, [daemon.INIT, "restart"])
        self.assertTrue(kwargs["close_fds"], "or the web interface's port and a tuner stay taken")
        self.assertTrue(all(kwargs[n].name == os.devnull for n in ("stdin", "stdout", "stderr")))


class VersionTest(Enigma):
    def setUp(self):
        Enigma.setUp(self)
        self.folder = tempfile.mkdtemp()
        self.original = version.HERE
        version.HERE = self.folder

    def tearDown(self):
        version.HERE = self.original
        shutil.rmtree(self.folder)
        Enigma.tearDown(self)

    def write(self, number):
        with open(os.path.join(self.folder, "version.py"), "w") as f:
            f.write('# -*- coding: utf-8 -*-\nVERSION = "%s"\n' % number)

    def test_the_files_on_the_disk_are_compared(self):
        self.assertEqual((version.installed(), version.updated()), ("dev", False), "no file: nothing to say")
        self.write("9.9.9")
        self.assertEqual((version.installed(), version.updated()), ("9.9.9", True))

    def test_the_loaded_plugin_never_mixes_with_newer_files(self):
        self.write("9.9.9")
        plugin.main(self.session)
        name, args = self.session.opened[0]
        self.assertEqual(name, "MessageBox")
        self.assertIn("9.9.9", args[0])
        self.session.callback(False)
        self.assertEqual(self.session.opened[-1][0], "BuketMatikScreen")
        self.session.nav.recordings = [object()]
        self.session.callback(True)
        self.assertIn("recording", self.session.opened[-1][1][0])

    def test_after_an_update_the_epg_key_opens_the_receivers_guide(self):
        class Dialog(object):
            opened = 0

            def openSingleServiceEPG(self):
                self.opened += 1
        self.write("9.9.9")
        dialog = self.session.current_dialog = Dialog()
        plugin.epg(self.session)
        self.assertEqual((dialog.opened, self.session.opened), (1, []))
        # Chosen in the event info menu, or no such guide: say why.
        plugin.epg(self.session, service=object())
        self.session.current_dialog = None
        plugin.epg(self.session)
        plugin.archive(self.session, object())
        self.assertEqual([name for name, args in self.session.opened], ["MessageBox"] * 3)
        self.session.callback(False)
        self.assertEqual((dialog.opened, len(self.session.opened)), (1, 3), "back to the channel")


class EntriesTest(unittest.TestCase):
    def tearDown(self):
        link.stop()

    def test_the_entries_of_this_image(self):
        entries = plugin.Plugins()
        menu = "channelmenu" if harness.DREAMOS else "sessionstart"
        self.assertEqual([e.where for e in entries], ["pluginmenu", "extensionsmenu", menu, "sessionstart", "autostart"])
        self.assertEqual([e.needsRestart for e in entries], [False] * 5, "usable right after the installation")
        if harness.DREAMOS:
            self.assertEqual(entries[2].description, entries[2].name, "its menu shows the description")
        self.assertIsNot(entries[3].fnc, entries[4].fnc)

    def test_the_talk_starts_with_the_session_and_only_once(self):
        session_start, autostart = plugin.Plugins()[-2:]
        autostart.fnc(reason=0)  # before there is a session, or loaded later
        self.assertEqual(len(link.RUNNING), 1)
        t = link.RUNNING[0]
        self.assertEqual(t.timer.active, link.INTERVAL)
        session = Session()
        session_start.fnc(reason=0, session=session)
        self.assertEqual((len(link.RUNNING), t.session()), (1, session))
        autostart.fnc(reason=1)
        self.assertEqual((link.RUNNING, t.timer.active), ([], None))

    def test_nothing_gets_out_of_the_start_hooks(self):
        # Without a try around them, Enigma2 would start anew, for ever.
        saved = dict(sys.modules)
        originals = (receiver.LOG, link.start)
        folder = tempfile.mkdtemp()
        receiver.LOG = os.path.join(folder, "plugin.log")

        def broken(*args, **kwargs):
            raise RuntimeError("broken")
        try:
            link.start = broken
            sys.modules["Screens.ChannelSelection"] = None
            for entry in plugin.Plugins():
                if entry.where in ("sessionstart", "autostart"):
                    entry.fnc(reason=0, session=Session()) if entry.where == "sessionstart" else entry.fnc(reason=0)
            with open(receiver.LOG) as f:
                self.assertIn("RuntimeError: broken", f.read())
        finally:
            receiver.LOG, link.start = originals
            sys.modules.clear()
            sys.modules.update(saved)
            shutil.rmtree(folder)

    def test_small_screens_get_the_status_screen(self):
        session = Session()
        original = plugin.getDesktop
        try:
            for width, name in ((720, "BuketMatikScreen"), (1024, "BuketMatikScreen"), (1280, "Shell"), (3840, "Shell")):
                plugin.getDesktop = lambda n: Desktop(width)
                plugin.main(session)
                self.assertEqual(session.opened[-1][0], name, width)
        finally:
            plugin.getDesktop = original

    def test_a_catalog_that_cannot_be_loaded_leaves_the_status_screen(self):
        saved = sys.modules.get("ui_shell")
        folder = tempfile.mkdtemp()
        original, receiver.LOG = receiver.LOG, os.path.join(folder, "plugin.log")
        sys.modules["ui_shell"] = None
        try:
            session = Session()
            plugin.main(session)
            self.assertEqual(session.opened[-1][0], "BuketMatikScreen")
        finally:
            receiver.LOG = original
            shutil.rmtree(folder)
            if saved is None:
                del sys.modules["ui_shell"]
            else:
                sys.modules["ui_shell"] = saved


class Desktop(object):
    def __init__(self, width):
        self.width = width

    def size(self):
        return harness.Size(self.width, 576)


class AddressTest(unittest.TestCase):
    def test_the_port_file_names_another_port(self):
        folder = tempfile.mkdtemp()
        original, ui_api.PORT_FILE = ui_api.PORT_FILE, os.path.join(folder, "port")
        try:
            self.assertEqual(ui_api.base(), "http://127.0.0.1:8088")
            for content, port in (("8091\n", 8091), ("", 8088), ("nonsense", 8088)):
                with open(ui_api.PORT_FILE, "w") as f:
                    f.write(content)
                self.assertEqual(ui_api.base(), "http://127.0.0.1:%d" % port)
        finally:
            ui_api.PORT_FILE = original
            shutil.rmtree(folder)


class TimersOnEveryImage(unittest.TestCase):
    def test_a_timer_fires_for_as_long_as_the_connection_is_kept(self):
        import timers
        fired = []
        timer = enigma.eTimer()
        conn = timers.connect(timer, lambda: fired.append(1))
        self.assertEqual(conn is None, not harness.DREAMOS)
        harness.fire(timer)
        self.assertEqual(fired, [1])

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
