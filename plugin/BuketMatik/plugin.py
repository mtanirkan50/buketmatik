# -*- coding: utf-8 -*-
# BuketMatik plugin for Enigma2: shows the web address (with a QR code) and
# the service status on the TV, plus a few actions, and starts the talk with
# the service (link.py).
#
# It runs inside Enigma2, so it is deliberately small: every request goes to
# the local BuketMatik service in a background thread, results come back on
# the reactor thread, and nothing here raises into Enigma2. Works on Python 2
# (OpenHDF 6.x, OE-Alliance 4.x) and Python 3 images.
from __future__ import absolute_import

import os
import re
import sys
import time

from enigma import eTimer, getDesktop
from twisted.internet import threads

from Components.ActionMap import ActionMap
from Components.Label import Label
from Components.Pixmap import Pixmap
from Plugins.Plugin import PluginDescriptor
from Screens.Screen import Screen
from Tools.LoadPixmap import LoadPixmap

try:
    from . import daemon, receiver, ui_api, ui_epgkey, version
    from .i18n import _, _n
    from .timers import connect as connect_timer
except (ImportError, ValueError):
    import daemon
    import receiver
    import ui_api
    import ui_epgkey
    import version
    from i18n import _, _n
    from timers import connect as connect_timer

QR_PATH = "/tmp/buketmatik-qr.png"
QR_LASTS = 480  # seconds: its sign-in works for ten minutes
CATALOG_WIDTH = 1280  # below, the catalog's texts are too small to read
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
        import keymapparser as reader
        read = reader.readKeymap
    except (ImportError, AttributeError):
        try:  # where the newest images keep it
            from Components import ActionMap as reader
            read = reader.loadKeymap
        except (ImportError, AttributeError):
            return False
    state = getattr(reader, "buketmatik_keymap", None)
    if state is None:
        try:
            read(os.path.join(HERE, "keymap.xml"))
            state = True
        except Exception:
            state = False
        reader.buketmatik_keymap = state
    return state


def summary():
    s = ui_api.request_json("/api/summary", timeout=5)
    # The web interface asks for a password from other devices; the box
    # itself may read it, so the TV can show it next to the address.
    try:
        s["login"] = ui_api.request_json("/api/web-login", timeout=5)
    except Exception:
        pass
    return s


def post(path, timeout=10):
    return ui_api.request_json(path, body={}, timeout=timeout)


def new_password():
    """A forgotten password: whoever sits in front of the TV gets a new one."""
    return ui_api.request_json("/api/web-login", body={}, timeout=5)


# Written for 1920x1080 skins and scaled for HD ones.
SKIN = """
<screen name="BuketMatikScreen" position="center,center" size="1400,780" title="BuketMatik" backgroundColor="#10141a">
	<eLabel position="40,40" size="500,500" backgroundColor="#ffffff" zPosition="1" />
	<widget name="qr" position="50,50" size="480,480" alphatest="on" zPosition="2" />
	<widget name="qrhint" position="40,552" size="500,76" font="Regular;28" halign="center" foregroundColor="#a8adb6" backgroundColor="#10141a" transparent="1" />
	<widget name="menuhint" position="40,634" size="500,40" font="Regular;24" halign="center" foregroundColor="#a8adb6" backgroundColor="#10141a" transparent="1" />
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
    elif login.get("own"):
        lines.append(_("Login: {user} and your own password", user=login.get("user") or "admin"))
    if lines:
        lines.append("")
    if s.get("update"):
        lines.append(_("Version {version} is available: install it in the web interface under System.", version=s["update"]))
    if busy:
        lines.append(busy)
    elif s.get("refreshing"):
        lines.append(_("Refreshing playlists…"))
    if not s.get("sources"):
        lines.append(_("No playlists yet — add them with your phone or computer."))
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
        self["qrhint"] = Label(_("Point your phone's camera here:\nit opens BuketMatik, signed in"))
        self["menuhint"] = Label(_("MENU — make a new password"))
        self["urllabel"] = Label(_("Address for phone, tablet and computer:"))
        self["url"] = Label("…")
        self["status"] = Label(_("Connecting to BuketMatik…"))
        self["key_red"] = Label(_("Close"))
        self["key_green"] = Label(_("Send to TV"))
        self["key_yellow"] = Label(_("Refresh playlists"))
        self["key_blue"] = Label(_("Restart"))
        self["actions"] = ActionMap(["OkCancelActions", "ColorActions", "MenuActions"], {
            "ok": self.close,
            "cancel": self.close,
            "red": self.close,
            "green": self.apply,
            "yellow": self.refresh,
            "blue": self.restart,
            "menu": self.ask_password,
        }, -1)
        self.busy = None
        self.closed = False
        self.qr_url = None
        self.qr_time = 0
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
        if url and (url != self.qr_url or not 0 <= time.time() - self.qr_time < QR_LASTS):
            self.load_qr(url)
        self["status"].setText(describe(s, self.busy))
        self.later(3000 if (s.get("busy") or self.busy) else 10000)

    def unreachable(self, failure):
        if self.closed:
            return
        self["status"].setText("\n".join((_("The BuketMatik service is not responding"),
                                          _("Press the blue button to restart it."), "",
                                          _("Details: {error}", error=ui_api.problem(failure).message))))
        self.later(5000)

    def load_qr(self, url):
        size = self["qr"].instance.size().width()

        def fetch():
            data = ui_api.fetch("/api/qr.png?login=1&size=%d" % size)
            with open(QR_PATH, "wb") as f:
                f.write(data)

        threads.deferToThread(fetch).addCallbacks(lambda unused: self.show_qr(url), lambda unused: None)

    def show_qr(self, url):
        if self.closed:
            return
        pixmap = LoadPixmap(QR_PATH, cached=False)
        try:
            os.remove(QR_PATH)  # it signs in whoever reads it
        except (IOError, OSError):
            pass
        if pixmap:
            self["qr"].instance.setPixmap(pixmap)
            self.qr_url = url
            self.qr_time = time.time()

    # ---- actions ----

    def ask_password(self):
        from Screens.MessageBox import MessageBox

        def answered(yes=False):
            if yes and not self.closed:
                threads.deferToThread(new_password).addCallbacks(lambda unused: self.poll(), self.password_failed)

        self.session.openWithCallback(answered, MessageBox,
                                      _("Make a new password for the web interface? The old one stops working and all devices are signed out."),
                                      MessageBox.TYPE_YESNO)

    def password_failed(self, failure):
        if not self.closed:
            self["status"].setText(_("That did not work: {error}", error=ui_api.problem(failure).message))
            self.later(8000)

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
                self["status"].setText(_("That did not work: {error}", error=ui_api.problem(failure).message))
                self.later(8000)

        threads.deferToThread(post, path, timeout).addCallbacks(ok, fail)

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

        threads.deferToThread(daemon.run, "restart").addBoth(restarted)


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
    for name in ("i18n", "receiver", "ui_theme", "ui_models", "ui_api", "ui_trace", "ui_library", "ui_images", "ui_widgets", "ui_dialogs", "ui_detail",
                 "ui_guide", "ui_search", "ui_shell", "ui_epgkey", "ui_bouquet"):
        for prefix in (__name__.rpartition(".")[0] + ".", ""):
            module = sys.modules.get(prefix + name if prefix != "." else name)
            if module is not None:
                again(module)


def open_catalog(session):
    register_fonts()
    dev_reload()
    if getDesktop(0).size().width() < CATALOG_WIDTH:
        session.open(BuketMatikScreen)
        return
    try:
        try:
            from .ui_shell import Shell
        except (ImportError, ValueError):
            from ui_shell import Shell
    except Exception:  # something the catalog needs is missing on this image
        receiver.note("catalog")
        session.open(BuketMatikScreen)
        return
    session.open(Shell)


def ask_restart(session, otherwise):
    """After an update the files are newer than the code Enigma2 has loaded:
    never mix them."""
    from Screens.MessageBox import MessageBox

    def answered(yes=False):
        if yes:
            try:
                receiver.restart_gui(session)()
            except receiver.Refused:
                ui_epgkey.show_message(session, _("A recording is running: restart the interface afterwards."))
        else:
            otherwise()

    session.openWithCallback(answered, MessageBox,
                             _("BuketMatik was updated to version {version}. Restart the TV's interface now?", version=version.installed()),
                             MessageBox.TYPE_YESNO)


def main(session, **kwargs):
    if version.updated():
        ask_restart(session, lambda: session.open(BuketMatikScreen))
    else:
        open_catalog(session)


def epg(session, service=None, event=None, **kwargs):
    """The EPG key on a channel list's line (ui_epgkey), registered by the
    BuketMatikEPG plugin folder."""
    if version.updated():
        # The key keeps working: the image's own guide needs none of our files.
        if service is not None or not ui_epgkey.open_native(getattr(session, "current_dialog", None)):
            ask_restart(session, lambda: None)
        return
    register_fonts()
    dev_reload()
    ui_epgkey.epg(session, service=service, event=event, **kwargs)


def archive(session, service=None, *args, **kwargs):
    """The channel list's menu: most images call it with service=…, DreamOS
    with the service as the second argument."""
    if version.updated():
        ask_restart(session, lambda: None)
        return
    register_fonts()
    dev_reload()
    try:
        from .ui_bouquet import open_archive
    except (ImportError, ValueError):
        from ui_bouquet import open_archive
    open_archive(session, service=service, **kwargs)


def archive_wanted(csel):
    """DreamOS asks this before it shows the entry; without it, the menu of
    IPTV channels has no plugins at all."""
    try:
        return ui_epgkey.is_stream(csel.getCurrentSelection().toString())
    except Exception:
        return False


def archive_session(reason, **kwargs):
    # Older images start Enigma2 anew when a plugin fails here, again and
    # again: nothing may get out.
    try:
        try:
            from .ui_bouquet import install_legacy_menu
        except (ImportError, ValueError):
            from ui_bouquet import install_legacy_menu
        install_legacy_menu(reason, **kwargs)
    except Exception:
        receiver.note("channel menu")


def link_session(reason, session=None, **kwargs):
    """Starts the talk with the service: with the Enigma2 session, and at
    once when the plugin is loaded into a running Enigma2 (WHERE_AUTOSTART
    entries are called then), so a new installation works without a restart."""
    try:
        try:
            from . import link
        except (ImportError, ValueError):
            import link
        if reason == 0:
            link.start(session)
        else:
            link.stop()
    except Exception:
        receiver.note("link")


def link_autostart(reason, **kwargs):
    link_session(reason, **kwargs)


def Plugins(**kwargs):
    description = _("IPTV channel lists and catalog, set up from your phone or computer")

    def entry(**values):
        # needsRestart: usable right after the installation.
        return PluginDescriptor(needsRestart=False, **values)

    entries = [
        entry(name="BuketMatik", description=description, where=PluginDescriptor.WHERE_PLUGINMENU, icon="plugin.png", fnc=main),
        entry(name="BuketMatik", description=description, where=PluginDescriptor.WHERE_EXTENSIONSMENU, fnc=main),
    ]
    where = getattr(PluginDescriptor, "WHERE_CHANNEL_CONTEXT_MENU", None)
    if where is not None:
        name = _("BuketMatik catch-up")
        try:  # DreamOS: shows the description, and only entries with a helper
            entries.append(entry(name=name, description=name, where=where, fnc=archive, helperfnc=archive_wanted))
        except TypeError:
            entries.append(entry(name=name, description=_("Catch-up of the selected channel"), where=where, fnc=archive))
    else:
        entries.append(entry(where=PluginDescriptor.WHERE_SESSIONSTART, fnc=archive_session))
    # Last, so the entries before them keep their Hotkey numbers.
    entries.append(entry(where=PluginDescriptor.WHERE_SESSIONSTART, fnc=link_session))
    entries.append(entry(where=PluginDescriptor.WHERE_AUTOSTART, fnc=link_autostart))
    return entries
