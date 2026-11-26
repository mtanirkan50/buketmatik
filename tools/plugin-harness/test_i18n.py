# -*- coding: utf-8 -*-
"""Languages of the TV plugin: every English text has a Turkish and a German
entry with the same placeholders, no Russian is left in plugin/, the bundled
fonts draw every translated letter, and the language follows config.xml or
else the receiver's menu."""
from __future__ import absolute_import

import ast
import glob
import io
import json
import os
import re
import shutil
import string
import struct
import sys
import tempfile
import unittest

import run as harness

harness.install_fakes()
PLUGIN = os.path.join(harness.ROOT, "plugin", "BuketMatik")
sys.path.insert(0, PLUGIN)
import i18n  # noqa: E402

SOURCES = sorted(glob.glob(os.path.join(PLUGIN, "*.py"))) + [os.path.join(harness.ROOT, "plugin", "BuketMatikEPG", "plugin.py")]
LANGS = ("tr", "de")
CYRILLIC = re.compile(u"[\u0400-\u04FF]")
TEXT = (type(u""), str)


def u(value):
    """Shown text as unicode: on Python 2 the plugin hands Enigma2 UTF-8
    byte strings, on Python 3 str."""
    return value.decode("utf-8") if isinstance(value, bytes) else value


def literal(node):
    """The string of a literal argument (Python 2: Str, 3: Constant)."""
    kind = type(node).__name__
    value = getattr(node, "value", None) if kind == "Constant" else getattr(node, "s", None) if kind == "Str" else None
    if isinstance(value, bytes):
        value = value.decode("utf-8")
    return value if isinstance(value, TEXT) else None


def parse(path):
    with open(path, "rb") as f:
        return ast.parse(f.read(), path)


def collect():
    """English keys: {text: where} for _() and N_(), {plural: (singular, where)} for _n()."""
    plain, plural, problems = {}, {}, []
    for path in SOURCES:
        for node in ast.walk(parse(path)):
            if not (isinstance(node, ast.Call) and isinstance(node.func, ast.Name)):
                continue
            name, args = node.func.id, [literal(a) for a in node.args]
            where = "%s:%d" % (os.path.basename(path), node.lineno)
            if name in ("_", "N_") and args and args[0] is not None:
                plain.setdefault(args[0], where)
            elif name == "N_":
                problems.append("%s: N_ needs a literal" % where)
            elif name == "_n":
                if len(args) >= 3 and args[1] is not None and args[2] is not None:
                    plural.setdefault(args[2], (args[1], where))
                else:
                    problems.append("%s: _n needs literal singular and plural" % where)
    return plain, plural, problems


def fields(text):
    return set(f[1].split(".")[0].split("[")[0] for f in string.Formatter().parse(text) if f[1])


def catalog(lang):
    with io.open(os.path.join(PLUGIN, "locale", lang + ".json"), encoding="utf-8") as f:
        return json.load(f)


class Font(object):
    """A TrueType font's character map (cmap formats 4 and 12) and advance
    widths (hmtx): enough to tell whether a label fits its widget."""

    def __init__(self, path):
        with open(path, "rb") as f:
            data = f.read()
        tables = dict((data[12 + 16 * i:16 + 16 * i], struct.unpack(">I", data[20 + 16 * i:24 + 16 * i])[0])
                      for i in range(struct.unpack(">H", data[4:6])[0]))
        self.glyphs = cmap(data, tables[b"cmap"])
        self.units = struct.unpack(">H", data[tables[b"head"] + 18:tables[b"head"] + 20])[0]
        count = struct.unpack(">H", data[tables[b"hhea"] + 34:tables[b"hhea"] + 36])[0]
        # hmtx: (advance width, left side bearing) per glyph; the last width repeats.
        self.advance = struct.unpack(">" + "Hxx" * count, data[tables[b"hmtx"]:tables[b"hmtx"] + 4 * count])

    def width(self, text, size):
        last = len(self.advance) - 1
        return sum(self.advance[min(self.glyphs.get(ord(c), 0), last)] for c in text) * size / float(self.units)


def cmap(data, base):
    """{code point: glyph} of a font's cmap table."""
    out = {}
    for i in range(struct.unpack(">H", data[base + 2:base + 4])[0]):
        sub = base + struct.unpack(">I", data[base + 8 + 8 * i:base + 12 + 8 * i])[0]
        fmt = struct.unpack(">H", data[sub:sub + 2])[0]
        if fmt == 4:
            n = struct.unpack(">H", data[sub + 6:sub + 8])[0] // 2
            ends = struct.unpack(">%dH" % n, data[sub + 14:sub + 14 + 2 * n])
            starts = struct.unpack(">%dH" % n, data[sub + 16 + 2 * n:sub + 16 + 4 * n])
            deltas = struct.unpack(">%dh" % n, data[sub + 16 + 4 * n:sub + 16 + 6 * n])
            offsets = sub + 16 + 6 * n
            for s, (a, b) in enumerate(zip(starts, ends)):
                ro = struct.unpack(">H", data[offsets + 2 * s:offsets + 2 * s + 2])[0]
                for c in range(a, b + 1):
                    if ro:  # glyph ids from the array after the offsets; 0 is "missing"
                        at = offsets + 2 * s + ro + 2 * (c - a)
                        glyph = struct.unpack(">H", data[at:at + 2])[0]
                        glyph = glyph and (glyph + deltas[s]) & 0xFFFF
                    else:
                        glyph = (c + deltas[s]) & 0xFFFF
                    if glyph and c != 0xFFFF:
                        out.setdefault(c, glyph)
        elif fmt == 12:
            for k in range(struct.unpack(">I", data[sub + 12:sub + 16])[0]):
                a, b, g = struct.unpack(">III", data[sub + 16 + 12 * k:sub + 28 + 12 * k])
                for c in range(a, b + 1):
                    out.setdefault(c, g + c - a)
    return out


# Labels of a fixed size in the catalog skins (1920 canvas, Geist): English
# text, width, font size, semibold. The translations must fit as well.
FIXED = [(key, 248, 28, False) for key in ("Favorites", "Recents", "Portal", "Live TV", "Movies", "Series", "Search", "Settings", "About")]
FIXED += [("Pages", 114, 22, False), ("Search", 78, 22, False), ("Refresh", 116, 22, False), ("Sources", 124, 22, False),
          ("Sort", 136, 22, False), ("catalog on your TV", 280, 20, False), ("Sort", 560, 34, True), ("Sources", 560, 34, True),
          ("Order of movies and series in the categories", 560, 22, False), ("Portals and playlists from the web interface", 560, 22, False),
          ("OK — select · Back — cancel", 560, 22, False), ("Portal", 220, 22, False), ("Title…", 504, 34, False),
          ("Space", 179, 24, False), ("Delete", 179, 24, False), ("TV series", 104, 18, False), ("Seasons", 140, 24, False),
          ("Cast", 400, 22, False), ("‹ › or CH± — other days", 600, 22, False), ("No guide after this day", 600, 22, False),
          ("No guide before this day", 600, 22, False), ("The guide did not load", 400, 22, False)]
FIXED += [(key, 528, 28, False) for key in ("Newest", "Popular", "By rating", "By title")]
FIXED += [(key, 176, 22, True) for key in ("Movies", "Series", "Live TV")]
FIXED += [(key, 200, 28, True) for key in ("Watch", "Overview", "Favorite", "In favorites")]
# Several texts on one line: the channel preview's hint (two lines, wrapped
# at 400 px) and the card's hint.
JOINED = [(("OK — watch", " · ", "EPG — guide & catch-up"), 400, 22), (("OK — watch", " · ", "EPG — guide"), 400, 22),
          (("Hold OK — remove from favorites",), 400, 22), (("Hold OK — add to favorites",), 400, 22),
          (("Hold OK — remove from favorites", " · ", "Back — go back"), 600, 22)]


class CatalogTest(unittest.TestCase):
    def test_every_text_is_translated_with_the_same_placeholders(self):
        plain, plural, problems = collect()
        self.assertEqual(problems, [])
        self.assertGreater(len(plain), 150, "the scan found the plugin's texts")
        self.assertFalse(set(plain) & set(plural), "a key is both a text and a counted phrase")
        for lang in LANGS:
            cat = catalog(lang)
            for key, where in sorted(plain.items()):
                self.assertIn(key, cat, "%s: %r has no %s translation" % (where, key, lang))
                value = cat[key]
                self.assertTrue(isinstance(value, TEXT) and value.strip(), "%s: %s %r" % (lang, key, value))
                self.assertEqual(fields(value), fields(key), "%s placeholders of %r: %r" % (lang, key, value))
            for key, (one, where) in sorted(plural.items()):
                self.assertIn(key, cat, "%s: %r has no %s translation" % (where, key, lang))
                value = cat[key]
                self.assertTrue(isinstance(value, dict) and sorted(value) == ["one", "other"], "%s: %r" % (lang, key))
                self.assertTrue(value["one"].strip() and value["other"].strip())
                self.assertEqual(fields(value["other"]), fields(key), "%s placeholders of %r" % (lang, key))
                self.assertTrue(fields(value["one"]) <= fields(key) | fields(one), "%s placeholders of %r" % (lang, one))
            unused = sorted(set(cat) - set(plain) - set(plural))
            self.assertEqual(unused, [], "%s.json keys no code uses" % lang)

    def test_no_russian_is_left_in_the_plugin(self):
        found = []
        for dirpath, dirnames, filenames in os.walk(os.path.join(harness.ROOT, "plugin")):
            dirnames[:] = [d for d in dirnames if d != "__pycache__"]
            for name in filenames:
                if not name.endswith((".py", ".xml", ".json", ".txt")):
                    continue
                path = os.path.join(dirpath, name)
                with io.open(path, encoding="utf-8") as f:
                    for number, line in enumerate(f, 1):
                        if CYRILLIC.search(line):
                            found.append("%s:%d" % (os.path.relpath(path, harness.ROOT), number))
        self.assertEqual(found, [])

    def test_translating_modules_never_rebind_the_underscore(self):
        """A loop or lambda variable named _ would hide the translation (and
        Python 2 leaks list comprehension variables into the module)."""
        bad = []
        for path in SOURCES:
            tree = parse(path)
            if not any(isinstance(n, ast.ImportFrom) and (n.module or "").endswith("i18n") and
                       any(a.name == "_" for a in n.names) for n in ast.walk(tree)):
                continue
            for node in ast.walk(tree):
                store = isinstance(node, ast.Name) and node.id == "_" and not isinstance(node.ctx, ast.Load)
                if store or type(node).__name__ == "arg" and node.arg == "_":
                    bad.append("%s:%d" % (os.path.basename(path), node.lineno))
        self.assertEqual(bad, [])

    def test_fonts_draw_every_translated_letter(self):
        plain, plural, problems = collect()
        needed = set(u"ÇçĞğİıÖöŞşÜüÄäß")
        for text in list(plain) + list(plural) + [one for one, where in plural.values()]:
            needed.update(text)
        for lang in LANGS:
            for value in catalog(lang).values():
                for text in (value.values() if isinstance(value, dict) else [value]):
                    needed.update(text)
        needed.discard(u"\n")
        for name in ("Geist-Regular.ttf", "Geist-SemiBold.ttf"):
            mapped = Font(os.path.join(PLUGIN, "fonts", name)).glyphs
            missing = sorted(c for c in needed if ord(c) not in mapped)
            self.assertEqual(missing, [], name)

    def test_fixed_size_labels_fit_in_every_language(self):
        regular = Font(os.path.join(PLUGIN, "fonts", "Geist-Regular.ttf"))
        semi = Font(os.path.join(PLUGIN, "fonts", "Geist-SemiBold.ttf"))
        cats = dict((lang, catalog(lang)) for lang in LANGS)

        def text(lang, key):
            return u(key) if lang == "en" or key == " · " else cats[lang][u(key)]

        too_wide = []
        for lang in ("en",) + LANGS:
            for key, width, size, bold in FIXED:
                shown = text(lang, key)
                if (semi if bold else regular).width(shown, size) > width:
                    too_wide.append("%s %r > %d px" % (lang, shown, width))
            for keys, width, size in JOINED:
                shown = u"".join(text(lang, key) for key in keys)
                if regular.width(shown, size) > width:
                    too_wide.append("%s %r > %d px" % (lang, shown, width))
        self.assertEqual(too_wide, [])


class Obj(object):
    def __init__(self, **kwargs):
        self.__dict__.update(kwargs)


class LanguageTest(unittest.TestCase):
    def setUp(self):
        from Components.config import config
        self.config = config
        self.tmp = tempfile.mkdtemp()
        self.saved = i18n.CONFIG_PATH
        i18n.CONFIG_PATH = os.path.join(self.tmp, "missing.xml")

    def tearDown(self):
        i18n.CONFIG_PATH = self.saved
        if hasattr(self.config, "osd"):
            del self.config.osd
        if hasattr(self.config, "misc"):
            del self.config.misc
        shutil.rmtree(self.tmp)

    def menu(self, value):
        self.config.osd = Obj(language=Obj(value=value))

    def override(self, name, text):
        path = os.path.join(self.tmp, name)
        with io.open(path, "w", encoding="utf-8") as f:
            f.write(text)
        i18n.CONFIG_PATH = path
        return path

    def test_openatv_locale_setting(self):
        # openATV 7+: config.misc.locale, which wins over a leftover osd.language.
        self.config.misc = Obj(locale=Obj(value="tr_TR"))
        self.assertEqual(i18n.language(), "tr")
        self.menu("de_DE")
        self.assertEqual(i18n.language(), "tr")
        self.config.misc = Obj(locale=Obj(value="de_DE"))
        self.assertEqual(i18n._("Movies"), "Filme")
        # An image without misc.locale falls back to osd.language.
        self.config.misc = Obj()
        self.menu("tr_TR")
        self.assertEqual(i18n.language(), "tr")

    def test_without_settings_the_tv_speaks_english(self):
        self.assertEqual(i18n.language(), "en")
        self.assertEqual(i18n._("Movies"), "Movies")
        self.assertEqual(i18n._("Channel {number}", number=7), "Channel 7")
        self.assertEqual(i18n._n(1, "{n} day", "{n} days"), "1 day")
        self.assertEqual(i18n._n(3, "{n} day", "{n} days"), "3 days")

    def test_the_menu_language_picks_the_catalog(self):
        import ui_guide
        import ui_widgets
        self.menu("de_DE")
        self.assertEqual(i18n.language(), "de")
        self.assertEqual(i18n._("Movies"), "Filme")
        self.assertEqual(ui_widgets.days_text(1), "1 Tag")
        self.assertEqual(ui_widgets.days_text(7), "7 Tage")
        self.assertEqual(ui_widgets.duration(136), "2 Std. 16 Min.")
        self.assertEqual(u(ui_guide.day_label(0, "2026-10-05")), u"Heute, Montag, 5. Oktober")
        self.assertEqual(i18n._("Not a text of the plugin"), "Not a text of the plugin")
        self.menu("tr_TR")
        self.assertEqual(i18n.language(), "tr")
        self.assertEqual(i18n._("Movies"), "Filmler")
        self.assertEqual(u(ui_guide.day_label(2, "2026-10-07")), u"7 Ekim Çarşamba")
        self.assertEqual(u(ui_widgets.days_text(7)), u"7 gün")
        for other in ("en_GB", "fr_FR", "ru_RU", ""):
            self.menu(other)
            self.assertEqual(i18n.language(), "en", other)
            self.assertEqual(i18n._("Movies"), "Movies")

    def test_config_xml_overrides_the_menu(self):
        self.menu("de_DE")
        path = self.override("tr.xml", u"<config><language>tr</language><port>8088</port></config>")
        self.assertEqual(i18n.language(), "tr")
        self.assertEqual(u(i18n._("Live TV")), u"Canlı TV")
        # The file is read again when it changes (same size: the time tells).
        stamp = os.stat(path).st_mtime
        with io.open(path, "w", encoding="utf-8") as f:
            f.write(u"<config><language>en</language><port>8088</port></config>")
        os.utime(path, (stamp + 10, stamp + 10))
        self.assertEqual(i18n.language(), "en")
        for name, text in (("auto.xml", u"<config><language>auto</language></config>"),
                           ("none.xml", u"<config><port>8088</port></config>"),
                           ("broken.xml", u"<config><language>tr"),
                           ("unknown.xml", u"<config><language>xx</language></config>")):
            self.override(name, text)
            self.assertEqual(i18n.language(), "de", name)
        i18n.CONFIG_PATH = os.path.join(self.tmp, "gone.xml")
        self.assertEqual(i18n.language(), "de")
        self.override("de.xml", u"<config>\n  <language> de </language>\n</config>\n")
        self.menu("tr_TR")
        self.assertEqual(i18n.language(), "de")

    def test_a_broken_translation_falls_back_to_english(self):
        self.assertEqual(i18n._finish(u"{missing} x", u"{n} item", {"n": 2}), "2 item")

    def test_any_placeholder_name_can_be_filled(self):
        # _("Subscription: {text}", text=...) once clashed with _()'s own
        # parameter and broke the status screen of every Stalker/Xtream user.
        self.assertEqual(u(i18n._(u"{text} / {english}", text=u"a", english=u"b")), u"a / b")
        self.assertEqual(u(i18n._n(2, u"{one}", u"{other} {n}", one=u"x", other=u"y")), u"y 2")
        import plugin
        for lang in ("en", "tr", "de"):
            self.override(lang + ".xml", u"<config><language>%s</language></config>" % lang)
            status = u(plugin.describe({"sources": 1, "channels": 5, "subscription": u"until 5 March 2027"}, None))
            self.assertIn(u"until 5 March 2027", status, lang)

    def test_screens_build_in_every_language(self):
        import plugin
        import ui_detail
        import ui_dialogs
        import ui_guide
        import ui_shell
        for lang, about in (("tr", u"Hakkında"), ("de", u"Info")):
            self.override(lang + ".xml", u"<config><language>%s</language></config>" % lang)
            for width in (1920, 1280):
                harness.check_bounds(ui_shell.build_skin(width)[1])
                harness.check_bounds(ui_detail.build_skin(width, True)[1])
                harness.check_bounds(ui_guide.build_skin(width, True)[1])
                skin = ui_dialogs.about_skin(width)[1]
                harness.check_bounds(skin)
                self.assertIn(about, harness.to_text(skin))
                harness.check_bounds(plugin.scale_skin(plugin.SKIN, width))
            screen = plugin.BuketMatikScreen(session=None)
            self.assertEqual(u(screen["key_green"].getText()), {"tr": u"TV'ye gönder", "de": u"An TV senden"}[lang])
            screen.close()

    def test_search_keyboard_has_the_language_letters(self):
        import ui_models
        import ui_search
        room = ui_search.KEY_ROWS * ui_search.K["cols"]
        for name, keys in ui_models.LAYOUTS.items():
            self.assertLessEqual(len(keys), room, name)
            self.assertEqual(len(set(keys)), len(keys), name)
        k = ui_models.Keyboard(7, "tr")
        self.assertTrue(set(u"çğıiöşü") <= set(k.keys()))
        self.assertEqual((k.label(u"i"), k.label(u"ı"), k.label(u"ş")), (u"İ", u"I", u"Ş"))
        k.focus = k.special_start() + 2
        k.press()
        self.assertEqual((k.layout, k.layout_label()), ("num", u"ABC"))
        k.press()
        self.assertEqual(k.layout, "tr")
        self.menu("de_DE")
        k = ui_models.Keyboard()
        self.assertTrue(set(u"äöüß") <= set(k.keys()))
        self.assertEqual((k.label(u"ß"), k.label(u"ä"), k.label(u"i")), (u"ß", u"Ä", u"I"))

    def test_long_translated_texts_are_clipped(self):
        # Turkish and German texts are longer; clipping them must work on the
        # receiver's Python 2 (VTi) as on Python 3, for unicode and UTF-8 bytes.
        import ui_theme
        title = u"Çok uzun bir başlık — Spor kanalları, geçmiş yayınlar ve dahası"
        for value in (title, title.encode("utf-8")):
            clipped = u(ui_theme.clip(value, 24))
            self.assertTrue(clipped.endswith(u"…"), clipped)
            self.assertLessEqual(len(clipped), 24)
            self.assertTrue(title.startswith(clipped[:-1].rstrip()), clipped)
        self.assertEqual(u(ui_theme.clip(u"Kısa — tamam", 24)), u"Kısa — tamam")


if __name__ == "__main__":
    unittest.main()
