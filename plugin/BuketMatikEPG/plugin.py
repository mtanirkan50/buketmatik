# -*- coding: utf-8 -*-
# The EPG key entry of BuketMatik (BuketMatik/ui_epgkey.py). It lives in its
# own plugin folder: OpenHDF's Hotkey numbers plugin entries per folder
# (Plugins/Extensions/<folder>/<n>, event info entries first), so a second
# entry in BuketMatik's folder would take the number that buttons already
# given to the catalog use.
from __future__ import absolute_import

from Plugins.Plugin import PluginDescriptor


def _buketmatik():
    try:
        from Plugins.Extensions.BuketMatik import plugin
    except ImportError:  # the test harness puts BuketMatik on sys.path
        import plugin
    return plugin


def epg(session, service=None, event=None, **kwargs):
    """No "servicelist" or "selectedevent" among the names here: with them
    OpenHDF leaves the entry out of the event info menu or the Hotkey list."""
    _buketmatik().epg(session, service=service, event=event, **kwargs)


def Plugins(**kwargs):
    try:
        from Plugins.Extensions.BuketMatik import ui_epgkey
        from Plugins.Extensions.BuketMatik.i18n import _
    except ImportError:
        import ui_epgkey
        from i18n import _
    ui_epgkey.register_config()
    return [PluginDescriptor(name=_(ui_epgkey.NAME), description=_("Past programmes from the provider's catch-up"),
                             where=PluginDescriptor.WHERE_EVENTINFO, needsRestart=False, fnc=epg)]
