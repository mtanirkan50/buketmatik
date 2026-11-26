# -*- coding: utf-8 -*-
"""Words on the TV in the receiver's language: English, Turkish or German.

English is written in the code and is the key of every translation:
locale/tr.json and locale/de.json map the English text to its translation
(a counted phrase maps its English plural form to {"one": ..., "other": ...}).
Text missing from a catalog shows in English.

The language is worked out on every call, so a change takes effect on the
next text drawn: <language> in /etc/buketmatik/config.xml (tr, de, en or
auto) wins over the Enigma2 menu language (config.osd.language, "tr_TR").
Words inside skin XML (the catalog header's key hints, the About screen) are
built when the module loads and change with the next Enigma2 start. Texts
the BuketMatik service sends (status lines, errors) arrive translated.

Pure Python (no Enigma2 needed); Python 2.7 and 3. On Python 2 the result is
a UTF-8 byte string, as Enigma2 widgets expect there.
"""
from __future__ import absolute_import

import io
import json
import os
import sys
import xml.etree.ElementTree as ET

PY2 = sys.version_info[0] == 2
HERE = os.path.dirname(os.path.abspath(__file__))
LOCALE_DIR = os.path.join(HERE, "locale")
# The service's settings; tests point this elsewhere.
CONFIG_PATH = "/etc/buketmatik/config.xml"
LANGUAGES = ("en", "tr", "de")

_catalogs = {}  # language -> {english: translation}
_override = [None, None]  # [(path, mtime, size), language or None]


def N_(text):
    """Marks English text kept in a constant; _() translates it when shown."""
    return text


def _unicode(value):
    if isinstance(value, bytes):
        return value.decode("utf-8", "replace")
    return value


def _native(value):
    if PY2 and not isinstance(value, bytes):
        return value.encode("utf-8")
    return value


def normalize(value):
    """'tr_TR' -> 'tr', 'de_DE' -> 'de', anything else -> 'en'."""
    code = _unicode(value or u"").strip().lower().replace(u"-", u"_").split(u"_")[0]
    return str(code) if code in LANGUAGES else "en"


def _override_value(text):
    """A language named in config.xml; None for auto, empty or unknown."""
    code = _unicode(text or u"").strip().lower().replace(u"-", u"_").split(u"_")[0]
    return str(code) if code in LANGUAGES else None


def config_language(path=None):
    """<config><language> of the service's config.xml, read again only when
    the file changes; None when there is no usable override."""
    path = path or CONFIG_PATH
    try:
        st = os.stat(path)
    except (OSError, IOError):
        return None
    key = (path, st.st_mtime, st.st_size)
    if _override[0] == key:
        return _override[1]
    value = None
    try:
        element = ET.parse(path).getroot().find("language")
        if element is not None:
            value = _override_value(element.text)
    except Exception:  # a broken file is no override
        value = None
    _override[0], _override[1] = key, value
    return value


def menu_language():
    """The Enigma2 menu language ('de_DE'), or '' outside Enigma2.

    openATV 7+ keeps it in config.misc.locale, older images and OpenPLi in
    config.osd.language. Reading the config object (not the settings file)
    also gives the image's default when the user never changed it."""
    try:
        from Components.config import config
    except Exception:  # no Enigma2
        config = None
    if config is not None:
        for section, name in (("misc", "locale"), ("osd", "language")):
            try:
                value = getattr(getattr(config, section), name).value
            except Exception:  # AttributeError, KeyError: no such setting on this image
                continue
            if value:
                return value
    try:
        from Components.Language import language as enigma_language
        return enigma_language.getLanguage() or ""
    except Exception:
        return ""


def language(path=None):
    """'en', 'tr' or 'de' for the text drawn now."""
    return config_language(path) or normalize(menu_language())


def catalog(lang):
    """Translations of one language, read once (English has none)."""
    if lang not in ("tr", "de"):
        return {}
    found = _catalogs.get(lang)
    if found is None:
        try:
            with io.open(os.path.join(LOCALE_DIR, lang + ".json"), encoding="utf-8") as f:
                found = json.load(f)
            if not isinstance(found, dict):
                found = {}
        except Exception:  # a missing or broken catalog shows English
            found = {}
        _catalogs[lang] = found
    return found


def _finish(text, english, values):
    """Fill {placeholders}; a broken translation falls back to English."""
    if values:
        values = dict((k, _unicode(v)) for k, v in values.items())
        for candidate in (text, english):
            try:
                return _native(candidate.format(**values))
            except (KeyError, IndexError, ValueError, AttributeError):
                continue
        return _native(english)
    return _native(text)


def _(_english, **values):
    """Translation of the English text, with {name} placeholders filled.
    (The parameter's odd name keeps every ordinary name free for a
    placeholder: _("Subscription: {text}", text=...).)"""
    english = _unicode(_english)
    found = catalog(language()).get(english)
    if not isinstance(found, type(u"")):
        found = english
    return _finish(found, english, values)


def _n(n, _one, _other, **values):
    """Counted phrase: the English singular and plural; {n} is the count.
    The catalogs key it by the English plural."""
    english = _unicode(_one if n == 1 else _other)
    found = catalog(language()).get(_unicode(_other))
    text = english
    if isinstance(found, dict):
        text = _unicode(found.get("one" if n == 1 else "other") or found.get("other") or english)
    values.setdefault("n", n)
    return _finish(text, english, values)
