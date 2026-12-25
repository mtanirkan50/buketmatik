# -*- coding: utf-8 -*-
"""What only code inside Enigma2 can see and do, for the BuketMatik service
(link.py carries it back and forth).

Images differ: every fact is read on its own and left out when the image
does not have it, and every command answers with a short code when it cannot
be carried out. All of it runs on the GUI thread, so nothing here waits.
Python 2.7 and 3.
"""
from __future__ import absolute_import

import os
import sys
import time

try:
    from . import timers, ui_api
    from .catalog_state import playback_url, service_type
    from .i18n import menu_language
except (ImportError, ValueError):
    import timers
    import ui_api
    from catalog_state import playback_url, service_type
    from i18n import menu_language

LOG = "/tmp/buketmatik-plugin.log"
GUIDE_SOURCE = "BuketMatik"  # our source's name in EPGImport's list
RESTART_GUI = 3  # Enigma2's exit code for "start again"
PLAY, PIN_ASKED, PIN_LATER = "play", "asked", "later"


class Refused(Exception):
    """A command that cannot be carried out; code is for the service."""

    def __init__(self, code):
        Exception.__init__(self, code)
        self.code = code


# ---------------------------------------------------------------- facts

def in_standby():
    from Screens import Standby
    return Standby.inStandby is not None


def recording(session, soon=360):
    """A recording runs, or a timer starts within some seconds: what
    Enigma2 itself asks about before it restarts."""
    if session.nav.getRecordings():
        return True
    timer = getattr(session.nav, "RecordTimer", None)
    if timer is None:
        return False
    begins = timer.getNextRecordingTime()
    return begins > 0 and begins - time.time() < soon


def playing(session):
    """The name of what is on, without its address."""
    ref = session.nav.getCurrentlyPlayingServiceReference()
    if not ref:
        return ""
    from ServiceReference import ServiceReference
    name = ui_api.unicode_text(ServiceReference(ref).getServiceName() or "")
    # DVB marks the short form of a name with two control characters.
    return name.replace(u"\x86", u"").replace(u"\x87", u"")


def _brand(names):
    """openATV and its relatives name the image in boxbranding, newer ones
    in BoxInfo."""
    try:
        from Components.SystemInfo import BoxInfo
        words = [str(BoxInfo.getItem(n) or "") for n in names[0]]
    except Exception:
        import boxbranding
        words = [str(getattr(boxbranding, n)() or "") for n in names[1]]
    return " ".join(w for w in words if w)


def image():
    return _brand((("displaydistro",), ("getImageDistro",)))


def image_version():
    return _brand((("imgversion",), ("getImageVersion",)))


def model():
    try:
        found = _brand((("displaybrand", "displaymodel"), ("getMachineBrand", "getMachineName")))
    except Exception:
        found = ""
    if found:
        return found
    from Tools.HardwareInfo import HardwareInfo
    return HardwareInfo().get_device_name()


def enigma_version():
    from enigma import getEnigmaVersionString
    return getEnigmaVersionString()


def screen():
    from enigma import getDesktop
    size = getDesktop(0).size()
    return "%dx%d" % (size.width(), size.height())


def multi_bouquet():
    from Components.config import config
    return bool(config.usage.multibouquet.value)


def picon_dirs():
    """Where the skins of this image look for channel logos, best first."""
    from Components.Renderer import Picon as module
    found = []
    for owner in (getattr(module, "piconLocator", None), module, getattr(module, "Picon", None)):
        active = getattr(owner, "activePiconPath", None) or getattr(owner, "lastPiconPath", None)
        if active:
            found.append(active)
        found.extend(getattr(owner, "searchPaths", None) or ())
    dirs = []
    for path in found:
        path = str(path)
        if "%s" in path:  # DreamOS and Vu+: a pattern with the skin's folder name
            path = path.replace("%s", "picon")
        path = ui_api.unicode_text(path.rstrip("/"))
        if path.startswith(u"/") and path not in dirs:
            dirs.append(path)
    return dirs


def service_app():
    """Whether this Enigma2 process has ServiceApp loaded: only then do
    services of the types 5001 and 5002 play."""
    with open("/proc/self/maps", "rb") as f:
        return b"serviceapp" in f.read().lower()


def guide_importer():
    """The EPGImport plugin, None while Enigma2 has not loaded it."""
    module = sys.modules.get("Plugins.Extensions.EPGImport.plugin")
    return module if getattr(module, "epgimport", None) is not None else None


def guide_import():
    module = guide_importer()
    if module is None:
        return None
    from Components.config import config
    settings = config.plugins.epgimport
    state = {"enabled": bool(settings.enabled.value), "running": bool(module.epgimport.isImportRunning())}
    try:
        clock = settings.wakeup.value
        state["time"] = "%02d:%02d" % (clock[0], clock[1])
    except Exception:
        pass
    state["source"] = GUIDE_SOURCE in (module.EPGConfig.loadUserSettings().get("sources") or ())
    last = getattr(module, "lastImportResult", None)
    if last:
        state["last"] = str(last[1])
    return state


def info(version):
    facts = {"version": version, "python": "%d.%d.%d" % tuple(sys.version_info[:3]), "commands": sorted(COMMANDS)}
    for name, read in (("enigma", enigma_version), ("image", image), ("imageVersion", image_version), ("model", model),
                       ("screen", screen), ("language", menu_language), ("multiBouquet", multi_bouquet),
                       ("piconDirs", picon_dirs), ("serviceApp", service_app), ("epgImport", guide_import)):
        try:
            value = read()
        except Exception:  # this image does not have it
            continue
        if value is not None and value != "":
            facts[name] = ui_api.unicode_text(value)
    return facts


def status(session):
    now = {}
    for name, read in (("standby", in_standby), ("recording", lambda: recording(session)), ("current", lambda: playing(session))):
        try:
            now[name] = read()
        except Exception:
            continue
    return now


# ---------------------------------------------------------------- commands

def reload_lists():
    """What OpenWebif's servicelistreload does: lamedb, then the bouquets."""
    from enigma import eDVBDB
    db = eDVBDB.getInstance()
    db.reloadServicelist()
    db.reloadBouquets()


def zap(session, args):
    from enigma import eServiceReference
    from Screens import Standby
    ref = eServiceReference(ui_api.text(args["ref"]))
    if Standby.inStandby is not None:
        # The receiver wakes first, and Enigma2 then returns to the channel
        # before standby: ours has to come after it.
        Standby.inStandby.Power()
        later(1500, lambda: session.nav.playService(ref))
        return
    session.nav.playService(ref)


def play(session, args):
    """A movie, an episode or a recording chosen in the web interface, in
    the catalog's player: the remote control does what it does there, and
    the channel from before comes back afterwards."""
    from enigma import eServiceReference
    from Screens import Standby
    try:
        from .catalog_player import CatalogPlayer
    except (ImportError, ValueError):
        from catalog_player import CatalogPlayer
    playback = args["playback"]
    ref = eServiceReference(service_type(playback), 0, playback_url(playback))
    ref.setName(ui_api.text(playback.get("name") or "BuketMatik"))

    def start():
        dialog = session.current_dialog
        if isinstance(dialog, CatalogPlayer):
            dialog.play_other(ref)
        else:
            session.open(CatalogPlayer, ref)

    if Standby.inStandby is not None:
        Standby.inStandby.Power()
        later(1500, start)
        return
    try:
        start()
    except RuntimeError:  # a dialog that lets no other one open above it
        raise Refused("busy")


def message(session, args):
    from Screens.MessageBox import MessageBox
    from Tools import Notifications
    Notifications.AddNotification(MessageBox, ui_api.text(args["text"]), MessageBox.TYPE_INFO, timeout=int(args.get("timeout") or 10))


def multibouquet(session, args):
    """Enigma2 rebuilds its channel list when this setting changes."""
    from Components.config import config, configfile
    setting = config.usage.multibouquet
    if not setting.value:
        setting.value = True
        setting.save()
        configfile.save()


def epg_import(session, args):
    """Our source only: the owner's other sources keep their own times. When
    EPGImport empties the guide first, all of them are read again."""
    module = guide_importer()
    if module is None:
        raise Refused("epgimport-missing")
    if module.epgimport.isImportRunning():
        raise Refused("epgimport-running")
    from Components.config import config
    names = [GUIDE_SOURCE]
    if config.plugins.epgimport.clear_oldepg.value:
        names.extend(module.EPGConfig.loadUserSettings().get("sources") or ())
    sources = list(module.EPGConfig.enumSources(module.CONFIG_PATH, filter=names))
    if not sources:
        raise Refused("no source")
    sources.reverse()
    module.epgimport.sources = sources
    module.startImport()


def picon_folders(session, args):
    """The skins look only in folders that had logos when Enigma2 started."""
    from Components.Renderer import Picon as module
    for name in ("initPiconPaths", "resetPiconPath"):
        fn = getattr(module, name, None)
        if callable(fn):
            fn()


def restart_gui(session, args=None):
    """Never cuts a recording unless told to. Returns what is left to do:
    the service gets the answer first."""
    force = bool((args or {}).get("force"))
    if not force and recording(session):
        raise Refused("recording")

    def leave():
        from enigma import quitMainloop
        if force:
            session.nav.stopService()
            quitMainloop(RESTART_GUI)
            return
        from Screens.Standby import TryQuitMainloop
        try:
            session.open(TryQuitMainloop, RESTART_GUI)
        except Exception:  # another dialog is opening right now
            from Tools import Notifications
            Notifications.AddNotification(TryQuitMainloop, RESTART_GUI)

    return leave


COMMANDS = {
    "zap": zap,
    "play": play,
    "message": message,
    "multibouquet": multibouquet,
    "epg-import": epg_import,
    "picon-folders": picon_folders,
    "restart-gui": restart_gui,
}


def carry_out(session, name, args):
    """Runs one command; returns (error code or "", what to do after the
    answer went out or None)."""
    command = COMMANDS.get(name)
    if command is None:
        return "unknown command", None
    try:
        return "", command(session, args or {})
    except Refused as e:
        return e.code, None
    except Exception as e:
        # The kind of error only: its text may hold an address with a login.
        return type(e).__name__, None


# ---------------------------------------------------------------- helpers

_waiting = []  # timers of later(): they stop when nothing holds them


def later(ms, fn):
    """Runs fn once, some milliseconds from now."""
    from enigma import eTimer
    timer = eTimer()
    entry = [timer, None]

    def fire():
        timer.stop()
        if entry in _waiting:
            _waiting.remove(entry)
        try:
            fn()
        except Exception:
            note("later")

    entry[1] = timers.connect(timer, fire)
    _waiting.append(entry)
    timer.start(ms, True)


def may_play(session, ref, allowed):
    """Parental control before a protected channel. PLAY: go on. Otherwise
    allowed() is called once the PIN was right: PIN_ASKED, the PIN dialog is
    on the screen; PIN_LATER, DreamOS and older images show it only when the
    viewer is back at live TV."""
    from Components.ParentalControl import parentalControl
    check = parentalControl.isServicePlayable
    code = getattr(check, "__code__", None) or getattr(getattr(check, "__func__", None), "__code__", None)
    if code is not None and "session" in code.co_varnames[:code.co_argcount]:
        return PLAY if check(ref, allowed, session=session) else PIN_ASKED
    return PLAY if check(ref, allowed) else PIN_LATER


def note(where):
    """Keeps the current exception for the diagnostics; never raises. /tmp
    is memory, so only a little of it."""
    try:
        import traceback
        mode = "a" if os.path.exists(LOG) and os.path.getsize(LOG) < 50000 else "w"
        with open(LOG, mode) as f:
            f.write("%s %s\n%s\n" % (time.strftime("%Y-%m-%d %H:%M:%S"), where, traceback.format_exc()))
    except Exception:
        pass
