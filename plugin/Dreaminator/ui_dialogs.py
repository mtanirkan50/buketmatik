# -*- coding: utf-8 -*-
"""About screen of the TV catalog."""
from __future__ import absolute_import, division

from enigma import getDesktop
from twisted.internet import threads
from Components.ActionMap import ActionMap
from Components.Label import Label
from Screens.Screen import Screen

try:
    from . import ui_api, ui_theme as T
    from .i18n import N_, _
except (ImportError, ValueError):
    import ui_api
    import ui_theme as T
    from i18n import N_, _

def _plugin():
    try:
        from . import plugin
    except (ImportError, ValueError):
        import plugin
    return plugin


def _fonts():
    return _plugin().FONTS_READY


def _context():
    if _plugin().load_keymap():
        return ["DreaminatorActions"]
    return ["OkCancelActions", "ColorActions"]


# TMDB's required notice stays in English; a translation follows it.
TMDB_NOTICE = N_("This product uses the TMDB API but is not endorsed or certified by TMDB.")


def about_skin(width):
    s = T.Skin(width, _fonts())
    notice = _(TMDB_NOTICE)
    b = [s.box(0, 0, T.RAIL_W, 1080, T.RAIL),
         s.image(72, 48, 48, 48, "mark", z=1),
         s.text(200, 44, 1200, 56, _("About"), 44, T.TEXT, semi=True),
         s.label("version", 200, 104, 1200, 32, 24, T.MUTED),
         s.text(200, 180, 1500, 40, _("Dreaminator — IPTV catalog and channel lists for Enigma2"), 30, T.TEXT),
         s.text(200, 230, 1500, 34, _("Sources and lists are set up on a tablet or computer: address and QR code under “Settings” in the side panel."),
                24, T.TEXT_2),
         s.text(200, 320, 1500, 40, _("Overviews and posters from TMDB"), 30, T.TEXT, semi=True),
         s.label("tmdb", 200, 370, 1500, 34, 24, T.TEXT_2),
         s.text(200, 420, 1500, 34, TMDB_NOTICE, 24, T.TEXT_2)]
    if notice != TMDB_NOTICE:
        b.append(s.text(200, 458, 1500, 34, notice, 24, T.TEXT_2))
    b += [s.text(200, 496, 1500, 34, _("TMDB data only adds to the overview; videos and episodes always come from the portal."), 22, T.MUTED),
          s.text(200, 580, 1500, 40, _("Fonts and data"), 30, T.TEXT, semi=True),
          s.text(200, 630, 1500, 34, _("Geist font — Vercel, SIL Open Font License 1.1."), 24, T.TEXT_2),
          s.text(200, 668, 1500, 34, _("Catalog, IMDb and Kinopoisk ratings, video links — data from your portal or playlist."), 24, T.TEXT_2),
          s.text(200, 1000, 1500, 32, _("OK or Back — go back"), 22, T.MUTED)]
    return s, s.screen("DreaminatorAbout", b)


ABOUT_SKIN, ABOUT_XML = about_skin(getDesktop(0).size().width())


class AboutScreen(Screen):
    skin = ABOUT_XML

    def __init__(self, session):
        Screen.__init__(self, session)
        self.closed = False
        self["version"] = Label("")
        self["tmdb"] = Label(_("Checking the setting…"))
        self["actions"] = ActionMap(_context(), {"ok": self.close, "back": self.close, "cancel": self.close, "red": self.close}, -1)
        self.onLayoutFinish.append(self.load)
        self.onClose.append(self.cleanup)

    def cleanup(self):
        self.closed = True

    def load(self):
        def summary(s):
            if not self.closed:
                self["version"].setText(_("Version {version}", version=ui_api.text(s.get("version") or "—")))

        def tmdb(t):
            if self.closed:
                return
            if not t.get("keySet"):
                text = _("Not connected: the API key is added in the web interface (Settings → TMDB).")
            elif not t.get("enabled"):
                text = _("Turned off in the web interface — the portal's data is used.")
            elif t.get("language"):
                text = _("Connected, overview language: {language}", language=ui_api.text(t["language"]))
            else:
                text = _("Connected")
            self["tmdb"].setText(text)

        def no_tmdb(failure):
            if not self.closed:
                self["tmdb"].setText(_("Not connected — the portal's data is used."))

        threads.deferToThread(ui_api.request_json, "/api/summary", None, 10).addCallbacks(summary, lambda f: None)
        threads.deferToThread(ui_api.request_json, "/api/tmdb", None, 10).addCallbacks(tmdb, no_tmdb)
