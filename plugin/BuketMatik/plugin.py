# -*- coding: utf-8 -*-
# BuketMatik plugin for Enigma2: shows the tablet address (with a QR code)
# and the service status on the TV, plus a few actions.
#
# It runs inside Enigma2, so it is deliberately small: every request goes to
# the local BuketMatik service in a background thread, results come back on
# the reactor thread, and nothing here raises into Enigma2. Works on Python 2
# (OpenHDF 6.x, OE-Alliance 4.x) and Python 3 images.
from __future__ import absolute_import

import json
import os
import re
import sys

try:  # Python 2
    from urllib2 import HTTPError, Request, urlopen
except ImportError:  # Python 3
    from urllib.error import HTTPError
    from urllib.request import Request, urlopen

from enigma import eTimer, getDesktop
from twisted.internet import threads

from Components.ActionMap import ActionMap
from Components.Label import Label
from Components.Pixmap import Pixmap
from Plugins.Plugin import PluginDescriptor
from Screens.Screen import Screen
from Tools.LoadPixmap import LoadPixmap

try:
    from .i18n import _, _n
    from .timers import connect as connect_timer
except (ImportError, ValueError):
    from i18n import _, _n
    from timers import connect as connect_timer

BASE = "http://127.0.0.1:8088"
QR_PATH = "/tmp/buketmatik-qr.png"
PY2 = sys.version_info[0] == 2
HERE = os.path.dirname(os.path.abspath(__file__))
FONTS_READY = False


def register_fonts():
    """Geist for the TV catalog; the skin's own font when it is missing."""
    global FONTS_READY
    if FONTS_READY:
        return True
    try:
        from enigma import addFont
        for name, filename in (("DreamSans", "Geist-Regular.ttf"), ("DreamSansSemi", "Geist-SemiBold.ttf")):
            path = os.path.join(HERE, "fonts", filename)
            if not os.path.exists(path):
                return False
            addFont(path, name, 100, False)
        FONTS_READY = True
    except Exception:
        FONTS_READY = False
    return FONTS_READY


def load_keymap():
    """Read keymap.xml once per Enigma2 run, even if the plugin is reloaded.

    Reading it twice would bind every key twice and move the focus by two.
    """
    try:
        import keymapparser
    except ImportError:
        return False
    state = getattr(keymapparser, "buketmatik_keymap", None)
    if state is None:
        try:
            keymapparser.readKeymap(os.path.join(HERE, "keymap.xml"))
            state = True
        except Exception:
            state = False
        keymapparser.buketmatik_keymap = state
    return state


def native(value):
    """Enigma2 on Python 2 wants UTF-8 byte strings; JSON gives unicode."""
    if PY2:
        if isinstance(value, dict):
            return dict((native(k), native(v)) for k, v in value.items())
        if isinstance(value, list):
            return [native(v) for v in value]
        if isinstance(value, unicode):  # noqa: F821 (Python 2 only)
            return value.encode("utf-8")
    return value


def api(path, post=False, timeout=10):
    req = Request(BASE + path, data=b"" if post else None)
    resp = urlopen(req, timeout=timeout)
    try:
        return resp.read()
    finally:
        resp.close()


def summary():
    s = native(json.loads(api("/api/summary", timeout=5)))
    # The web interface asks for a password from other devices; the box
    # itself may read it, so the TV can show it next to the address.
    try:
        s["login"] = native(json.loads(api("/api/web-login", timeout=5)))
    except Exception:
        pass
    return s


def error_text(failure):
    err = getattr(failure, "value", failure)
    if isinstance(err, HTTPError):
        try:
            return native(json.loads(err.read())["error"])
        except Exception:
            return _("Error {code}", code=err.code)
    reason = getattr(err, "reason", None) or err
    return "%s" % reason


# Written for 1920x1080 skins and scaled for HD ones.
SKIN = """
<screen name="BuketMatikScreen" position="center,center" size="1400,780" title="BuketMatik" backgroundColor="#10141a">
	<eLabel position="40,40" size="500,500" backgroundColor="#ffffff" zPosition="1" />
	<widget name="qr" position="50,50" size="480,480" alphatest="on" zPosition="2" />
	<widget name="qrhint" position="40,555" size="500,90" font="Regular;28" halign="center" foregroundColor="#a8adb6" backgroundColor="#10141a" transparent="1" />
	<widget name="urllabel" position="590,45" size="770,40" font="Regular;30" foregroundColor="#a8adb6" backgroundColor="#10141a" transparent="1" />
	<widget name="url" position="590,90" size="770,70" font="Regular;50" foregroundColor="#ffffff" backgroundColor="#10141a" transparent="1" />
	<eLabel position="590,185" size="770,2" backgroundColor="#2c323d" />
	<widget name="status" position="590,210" size="770,440" font="Regular;31" foregroundColor="#e3e5e8" backgroundColor="#10141a" transparent="1" />
	<widget name="key_red" position="40,690" size="315,56" font="Regular;28" halign="center" valign="center" foregroundColor="#ffffff" backgroundColor="#9f1313" />
	<widget name="key_green" position="375,690" size="315,56" font="Regular;28" halign="center" valign="center" foregroundColor="#ffffff" backgroundColor="#1f771f" />
	<widget name="key_yellow" position="710,690" size="315,56" font="Regular;28" halign="center" valign="center" foregroundColor="#1a1a1a" backgroundColor="#c9a400" />
	<widget name="key_blue" position="1045,690" size="315,56" font="Regular;28" halign="center" valign="center" foregroundColor="#ffffff" backgroundColor="#18188b" />
</screen>"""


def scale_skin(skin, width):
    if width >= 1920:
        return skin
    f = width / 1920.0

    def dims(m):
        return '%s="%d,%d"' % (m.group(1), int(int(m.group(2)) * f), int(int(m.group(3)) * f))

    def font(m):
        return 'font="Regular;%d"' % max(12, int(int(m.group(1)) * f))

    skin = re.sub(r'(position|size)="(\d+),(\d+)"', dims, skin)
    return re.sub(r'font="Regular;(\d+)"', font, skin)


def describe(s, busy):
    """Status lines; the service's own texts (times, problems) arrive translated."""
    lines = []
    login = s.get("login") or {}
    if login.get("password"):
        lines.append(_("Login: {user} / {password}", user=login.get("user") or "admin", password=login["password"]))
        lines.append("")
    if busy:
        lines.append(busy)
    elif s.get("refreshing"):
        lines.append(_("Refreshing playlists…"))
    if not s.get("sources"):
        lines.append(_("No playlists yet — add them from your tablet."))
    else:
        if s.get("lastRefreshText"):
            lines.append(_n(s["sources"], "{n} playlist, refreshed {when}", "{n} playlists, refreshed {when}",
                            when=s["lastRefreshText"]))
        else:
            lines.append(_n(s["sources"], "{n} playlist, not loaded yet", "{n} playlists, not loaded yet"))
        lines.append(_("Channels in your lists: {n}", n=s.get("channels", 0)))
    if s.get("subscription"):
        lines.append(_("Subscription: {text}", text=s["subscription"]))
    if s.get("dirty"):
        lines.append(_("Some changes are not on the TV yet — press green."))
    elif s.get("lastApplyText"):
        lines.append(_("Lists sent to the TV: {when}", when=s["lastApplyText"]))
    lines.append(_("Programme guide: {status}", status=s.get("epgText", "")))
    problems = s.get("problems") or []
    if problems:
        lines.append("")
        lines.append(_("Attention:"))
        for p in problems[:3]:
            lines.append("• " + p)
    return "\n".join(lines)


class BuketMatikScreen(Screen):
    skin = scale_skin(SKIN, getDesktop(0).size().width())

    def __init__(self, session):
        Screen.__init__(self, session)
        self.setTitle("BuketMatik")
        self["qr"] = Pixmap()
        self["qrhint"] = Label(_("Point the tablet's camera here\nto open BuketMatik"))
        self["urllabel"] = Label(_("Address for tablet and computer:"))
        self["url"] = Label("…")
        self["status"] = Label(_("Connecting to BuketMatik…"))
        self["key_red"] = Label(_("Close"))
        self["key_green"] = Label(_("Send to TV"))
        self["key_yellow"] = Label(_("Refresh playlists"))
        self["key_blue"] = Label(_("Restart"))
        self["actions"] = ActionMap(["OkCancelActions", "ColorActions"], {
            "ok": self.close,
            "cancel": self.close,
            "red": self.close,
            "green": self.apply,
            "yellow": self.refresh,
            "blue": self.restart,
        }, -1)
        self.busy = None
        self.closed = False
        self.qr_url = None
        self.timer = eTimer()
        self.timer_conn = connect_timer(self.timer, self.poll)
        self.onLayoutFinish.append(self.poll)
        self.onClose.append(self.cleanup)

    def cleanup(self):
        self.closed = True
        self.timer.stop()

    def later(self, ms):
        if not self.closed:
            self.timer.start(ms, True)

    # ---- status ----

    def poll(self):
        self.timer.stop()
        threads.deferToThread(summary).addCallbacks(self.show_summary, self.unreachable)

    def show_summary(self, s):
        if self.closed:
            return
        url = s.get("url") or ""
        self["url"].setText(url or _("no address — check the network"))
        if url and url != self.qr_url:
            self.load_qr(url)
        self["status"].setText(describe(s, self.busy))
        self.later(3000 if (s.get("busy") or self.busy) else 10000)

    def unreachable(self, failure):
        if self.closed:
            return
        self["status"].setText("\n".join((_("The BuketMatik service is not responding"),
                                          _("Press the blue button to restart it."), "",
                                          _("Technical details: {error}", error=error_text(failure)))))
        self.later(5000)

    def load_qr(self, url):
        size = self["qr"].instance.size().width()

        def fetch():
            data = api("/api/qr.png?size=%d" % size)
            with open(QR_PATH, "wb") as f:
                f.write(data)

        threads.deferToThread(fetch).addCallbacks(lambda unused: self.show_qr(url), lambda unused: None)

    def show_qr(self, url):
        if self.closed:
            return
        pixmap = LoadPixmap(QR_PATH, cached=False)
        if pixmap:
            self["qr"].instance.setPixmap(pixmap)
            self.qr_url = url

    # ---- actions ----

    def run(self, busy, path, timeout, done_text):
        if self.busy:
            return
        self.busy = busy
        self["status"].setText(busy)

        def ok(unused):
            self.busy = None
            if not self.closed:
                self["status"].setText(done_text)
                self.later(1500)

        def fail(failure):
            self.busy = None
            if not self.closed:
                self["status"].setText(_("That did not work: {error}", error=error_text(failure)))
                self.later(8000)

        threads.deferToThread(api, path, True, timeout).addCallbacks(ok, fail)

    def apply(self):
        self.run(_("Sending the lists to the TV…"), "/api/apply", 90, _("Done! The lists on the TV are up to date."))

    def refresh(self):
        self.run(_("Refreshing playlists…"), "/api/refresh-all", 10, _("Refreshing playlists…"))

    def restart(self):
        if self.busy:
            return
        self.busy = _("Restarting the BuketMatik service…")
        self["status"].setText(self.busy)

        def restarted(unused):
            self.busy = None
            self.later(3000)

        threads.deferToThread(os.system, "/etc/init.d/buketmatik restart >/dev/null 2>&1").addBoth(restarted)


DEV_RELOAD = "/tmp/buketmatik-ui-reload"


def dev_reload():
    """Developer aid: re-read the interface modules without restarting
    Enigma2. Only while /tmp/buketmatik-ui-reload exists."""
    if not os.path.exists(DEV_RELOAD):
        return
    try:
        from importlib import reload as again
    except ImportError:
        again = reload  # noqa: F821 (Python 2 builtin)
    # keymap.xml is not read again: long OK needs an Enigma2 restart.
    for name in ("i18n", "ui_theme", "ui_models", "ui_api", "ui_trace", "ui_library", "ui_images", "ui_widgets", "ui_dialogs", "ui_detail",
                 "ui_guide", "ui_search", "ui_shell", "ui_epgkey", "ui_bouquet"):
        for prefix in (__name__.rpartition(".")[0] + ".", ""):
            module = sys.modules.get(prefix + name if prefix != "." else name)
            if module is not None:
                again(module)


def main(session, **kwargs):
    register_fonts()
    dev_reload()
    try:
        from .ui_shell import Shell
    except (ImportError, ValueError):
        from ui_shell import Shell
    session.open(Shell)


def epg(session, service=None, event=None, **kwargs):
    """The EPG key on a channel list's line (ui_epgkey), registered by the
    BuketMatikEPG plugin folder."""
    register_fonts()
    dev_reload()
    try:
        from . import ui_epgkey
    except (ImportError, ValueError):
        import ui_epgkey
    ui_epgkey.epg(session, service=service, event=event, **kwargs)


def archive(session, **kwargs):
    register_fonts()
    dev_reload()
    try:
        from .ui_bouquet import open_archive
    except (ImportError, ValueError):
        from ui_bouquet import open_archive
    open_archive(session, **kwargs)


def archive_session(reason, **kwargs):
    try:
        from .ui_bouquet import install_legacy_menu
    except (ImportError, ValueError):
        from ui_bouquet import install_legacy_menu
    install_legacy_menu(reason, **kwargs)


def reload_session(reason, **kwargs):
    """Start of the Enigma2 session: reload the channel lists whenever the
    service asks for it (images without OpenWebif, see reload_watch)."""
    try:
        from . import reload_watch
    except (ImportError, ValueError):
        import reload_watch
    if reason == 0:
        reload_watch.start()
    else:
        reload_watch.stop()


def Plugins(**kwargs):
    description = _("Stalker catalog and IPTV control from your tablet")
    entries = [
        PluginDescriptor(name="BuketMatik", description=description,
                         where=PluginDescriptor.WHERE_PLUGINMENU, icon="plugin.png", fnc=main),
        PluginDescriptor(name="BuketMatik", description=description,
                         where=PluginDescriptor.WHERE_EXTENSIONSMENU, fnc=main),
    ]
    where = getattr(PluginDescriptor, "WHERE_CHANNEL_CONTEXT_MENU", None)
    if where is not None:
        entries.append(PluginDescriptor(name=_("BuketMatik catch-up"), description=_("Catch-up of the selected channel"),
                                        where=where, fnc=archive))
    else:
        entries.append(PluginDescriptor(where=PluginDescriptor.WHERE_SESSIONSTART, fnc=archive_session))
    # Last, so the entries before it keep their Hotkey numbers.
    entries.append(PluginDescriptor(where=PluginDescriptor.WHERE_SESSIONSTART, fnc=reload_session))
    return entries
