# -*- coding: utf-8 -*-
"""Archive entry for a selected native bouquet service, on old and new images."""
from __future__ import absolute_import

from twisted.internet import threads
from Components.ActionMap import ActionMap
from Components.Label import Label
from Screens.Screen import Screen

try:
    from . import receiver, ui_api, ui_epgkey
    from .i18n import N_, _
except (ImportError, ValueError):
    import receiver
    import ui_api
    import ui_epgkey
    from i18n import N_, _

NAME = N_("BuketMatik catch-up")  # English; translated where shown


def xml_text(value):
    return value.replace("&", "&amp;").replace('"', "&quot;").replace("<", "&lt;").replace(">", "&gt;")


def open_archive(session, service=None, serviceref=None, **kwargs):
    selected = service if service is not None else serviceref
    ref = ui_epgkey.played_ref(session, selected) if selected is not None else ""
    csel = getattr(getattr(session, "current_dialog", None), "csel", None)

    def closed(*unused):
        if csel is None:
            return

        def restore():
            if restore in csel.onExecBegin:
                csel.onExecBegin.remove(restore)
            if getattr(session, "current_dialog", None) is csel:
                csel.setCurrentSelection(getattr(selected, "ref", selected))

        # Native hooks close their context menu after opening the loader.
        # That menu may still need one exec/close cycle before csel resumes.
        if getattr(session, "current_dialog", None) is csel:
            restore()
        else:
            csel.onExecBegin.append(restore)

    session.openWithCallback(closed, BouquetArchiveScreen, ref)


class BouquetArchiveScreen(Screen):
    # Kept small while the local service resolves the selected channel.
    # GuideScreen and CatalogPlayer provide the actual archive interface.
    def __init__(self, session, ref):
        try:
            from . import plugin
        except (ImportError, ValueError):
            import plugin
        from enigma import getDesktop
        self.skin = plugin.scale_skin('''<screen name="BuketMatikBouquetArchive" position="center,center" size="1100,240" title="%s" backgroundColor="#10141a">
            <widget name="status" position="40,30" size="1020,110" font="Regular;32" foregroundColor="#ffffff" backgroundColor="#10141a" />
            <widget name="hint" position="40,165" size="1020,40" font="Regular;25" foregroundColor="#a8adb6" backgroundColor="#10141a" />
        </screen>''' % xml_text(_(NAME)), getDesktop(0).size().width())
        Screen.__init__(self, session)
        self.setTitle(_(NAME))
        self.ref = ref
        self.closed = False
        self.loading = False
        self["status"] = Label(_("Opening the channel's catch-up…"))
        self["hint"] = Label(_("Back — return to the channel list"))
        self["actions"] = ActionMap(["OkCancelActions", "ColorActions"], {
            "cancel": self.close, "red": self.close, "yellow": self.load,
        }, -1)
        self.onLayoutFinish.append(self.load)
        self.onClose.append(self.cleanup)

    def cleanup(self):
        self.closed = True

    def load(self):
        if self.closed or self.loading:
            return
        if not ui_epgkey.is_stream(self.ref):
            self["status"].setText(_("Choose an IPTV channel from the BuketMatik playlists"))
            return
        self.loading = True
        self["status"].setText(_("Opening the channel's catch-up…"))
        path = ui_api.query_path("/api/catalog/service", ref=self.ref)
        threads.deferToThread(ui_api.request_json, path, None, 5, True).addCallbacks(self.resolved, self.failed)

    def resolved(self, found):
        self.loading = False
        if self.closed:
            return
        source, item = (found or {}).get("source") or {}, (found or {}).get("item") or {}
        if not source.get("id") or not item.get("key"):
            self["status"].setText(_("This channel is not in the BuketMatik playlists"))
            return
        if not item.get("archive"):
            self["status"].setText(_("The provider's playlist has no catch-up for this channel"))
            return
        try:
            from .ui_guide import GuideScreen
        except (ImportError, ValueError):
            from ui_guide import GuideScreen
        from enigma import eServiceReference
        answer = []

        def allowed(*unused, **unused_too):
            if not self.closed:
                self.session.openWithCallback(self.close, GuideScreen, source, item, _(NAME), None, True)
            elif answer == [receiver.PIN_LATER]:
                self.session.open(GuideScreen, source, item, _(NAME), None, True)

        # Authorize from the loader, which stays modal while the native
        # context menu waits to close. A PIN callback can then safely open
        # the guide, without racing the context menu's deferred close.
        try:
            answer.append(receiver.may_play(self.session, eServiceReference(self.ref), allowed))
        except Exception:
            receiver.note("parental control")
            self["status"].setText(_("Could not open the channel's catch-up"))
            return
        if answer == [receiver.PLAY]:
            allowed()
            return
        self["status"].setText(_("This channel is protected by a PIN"))
        if answer == [receiver.PIN_LATER]:
            self["hint"].setText(_("Go back to live TV: the PIN is asked there"))
        else:
            self["hint"].setText(_("Yellow — retry · Back — return to the channel list"))

    def failed(self, failure):
        self.loading = False
        if self.closed:
            return
        problem = ui_api.problem(failure)
        self["status"].setText(_("This channel is not in the BuketMatik playlists") if problem.kind == "missing" else problem.message)
        self["hint"].setText(_("Yellow — retry · Back — return to the channel list"))


def install_legacy_menu(reason, **kwargs):
    """OpenHDF 6.x has no WHERE_CHANNEL_CONTEXT_MENU. Extend its menu once,
    leaving the original constructor and all existing actions intact."""
    if reason != 0:
        return
    from Screens import ChannelSelection
    ChannelContextMenu = getattr(ChannelSelection, "ChannelContextMenu", None)
    if ChannelContextMenu is None:
        return
    from Components.ChoiceList import ChoiceEntryComponent
    original = ChannelContextMenu.__init__
    if getattr(original, "buketmatik_archive", False):
        return

    def init(context, session, csel, *args, **kw):
        original(context, session, csel, *args, **kw)
        try:
            extend(context, session, csel)
        except Exception:  # another image's menu: it stays as it was
            receiver.note("channel menu")

    def extend(context, session, csel):
        if getattr(csel, "bouquet_mark_edit", 0) or getattr(csel, "movemode", False):
            return
        service = csel.getCurrentSelection()
        ref = ui_epgkey.played_ref(session, service) if service is not None else ""
        parts = ref.split(":")
        if len(parts) < 11 or parts[1] != "0" or not ui_epgkey.is_stream(ref):
            return

        def launch():
            # Match the native hook's ordering: open the child, close this menu.
            try:
                from . import plugin
            except (ImportError, ValueError):
                import plugin
            plugin.archive(session, service=service)
            context.close()

        menu = context["menu"]
        menu.setList([ChoiceEntryComponent(text=(_(NAME), launch))] + list(menu.list))

    init.buketmatik_archive = True
    ChannelContextMenu.__init__ = init
