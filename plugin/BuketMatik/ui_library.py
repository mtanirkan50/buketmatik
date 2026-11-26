# -*- coding: utf-8 -*-
"""Favorites and recents of the TV catalog: requests and words, no widgets.

Favorite channels are the favorites channel list of the service (the same
list the tablet edits); favorite films and series and the recents live in
the service's library. Rows of these lists come from every source and carry
their own source id, persistent id and navigation key.
"""
from __future__ import absolute_import

try:
    from . import ui_api, ui_theme as T
    from .i18n import N_, _
except (ImportError, ValueError):
    import ui_api
    import ui_theme as T
    from i18n import N_, _

SECTIONS = ("favorites", "recent")
# Enigma2 reads keymap.xml once per run. Until a press arrives as "okDown",
# the loaded keymap may be an older one (OK on the press, no "okDown"): then
# a release must not be taken for a press that went to another screen.
OK_DOWN_SEEN = [False]
# English; translated where shown.
TITLES = {"favorites": N_("Favorites"), "recent": N_("Recents")}
HOME = "/api/catalog/home"
FAVORITES = "/api/catalog/favorites"
EMPTY = {
    "favorites": (N_("No favorites yet"), N_("Hold OK on a channel, movie or series to add it here")),
    "recent": (N_("Nothing from the catalog watched yet"), N_("The last 30 channels, movies and series will appear here")),
}


def categories(home, section):
    """Non-empty categories of one list (channels; movies and series), named
    by the service."""
    return [c for c in (home or {}).get(section) or [] if c.get("count")]


def items_path(section, category, page):
    return ui_api.catalog_path("home", "items", list=section, category=category, page=page)


def entry(item):
    """How the service finds a row: the persistent id (it survives list
    refreshes) and the navigation key as the fallback."""
    out = {"key": item.get("key")}
    if item.get("id"):
        out["id"] = item["id"]
    return out


def favorite_request(source, item):
    """(method, path, body) that flips the favorite state of a row."""
    body = dict(entry(item), source=source)
    return ("DELETE" if item.get("fav") else "POST"), FAVORITES, body


def name_of(item, limit=24):
    return ui_api.text(T.clip(ui_api.unicode_text(item.get("name") or ""), limit))


def favorite_message(item, result):
    """Toast after a change: where the row went and when the TV sees it."""
    added = bool(result.get("fav"))
    if not result.get("channel"):
        if added:
            return (_("“{name}” added to favorites", name=name_of(item)),
                    _("“Favorites” is at the top of the panel on the left"))
        return _("“{name}” removed from favorites", name=name_of(item)), ""
    # The service names the list (in the TV's language).
    lst = name_of({"name": result.get("list") or _("Favorites")}, 20)
    if added:
        text = _("“{name}” added to “{list}”", name=name_of(item, 20), list=lst)
        hint = _("On the TV's channel list once the catalog closes")
    else:
        text = _("“{name}” removed from “{list}”", name=name_of(item, 18), list=lst)
        hint = _("The TV's channel list updates once the catalog closes")
    if result.get("created"):
        hint = _("List “{list}” created again · on the TV once the catalog closes", list=lst)
    elif result.get("unsent"):
        # Sending the list also sends what the tablet has not sent yet.
        hint = _("Closing also sends the tablet's unsent changes to the TV")
    return text, hint


def missing_message(item):
    return (_("“{name}” is not in the playlist", name=name_of(item)),
            _("The provider removed the channel · hold OK — remove from the list"))


def close_catalog(apply_channels):
    """Run off the GUI thread when the catalog closes: the library reaches
    the flash now, and changed favorite channels reach Enigma2's channel
    list (POST /api/apply also sends the tablet's unsent changes)."""
    try:
        ui_api.request_json("/api/catalog/close", {}, 10)
    finally:
        if apply_channels:
            ui_api.request_json("/api/apply", {}, 60)
