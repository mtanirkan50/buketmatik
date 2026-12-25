// Package i18n picks the interface language and translates the service's
// own texts (status lines, errors) into it.
//
// The language follows the receiver: Enigma2 keeps the menu language in
// /etc/enigma2/settings as "config.misc.locale=tr_TR" (openATV 7+) or
// "config.osd.language=tr_TR" (older images, OpenPLi). Turkish and German
// are translated, everything else is shown in English. A <language> entry in
// config.xml overrides the receiver (see SetOverride).
//
// Texts are written in English in the code and looked up by that English
// text in locales/<lang>.json. A value is either a string or, for counted
// phrases, {"one": "...", "other": "..."}. Go texts keep their fmt verbs;
// translations may reorder them with %[n]d.
package i18n

import (
	"bufio"
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

// Languages with a translation. English is the source language.
var Languages = []string{"en", "tr", "de"}

const DefaultSettingsPath = "/etc/enigma2/settings"

//go:embed locales/*.json
var locales embed.FS

type entry struct {
	one, other string
}

func (e *entry) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		e.one, e.other = s, s
		return nil
	}
	var forms struct {
		One   string `json:"one"`
		Other string `json:"other"`
	}
	if err := json.Unmarshal(b, &forms); err != nil {
		return err
	}
	e.one, e.other = forms.One, forms.Other
	if e.one == "" {
		e.one = e.other
	}
	return nil
}

var (
	loadOnce sync.Once
	catalogs map[string]map[string]entry
)

func catalog(lang string) map[string]entry {
	loadOnce.Do(func() {
		catalogs = map[string]map[string]entry{}
		for _, l := range Languages {
			b, err := locales.ReadFile("locales/" + l + ".json")
			if err != nil {
				continue
			}
			m := map[string]entry{}
			if err := json.Unmarshal(b, &m); err != nil {
				panic(fmt.Sprintf("i18n: locales/%s.json: %v", l, err))
			}
			catalogs[l] = m
		}
	})
	return catalogs[lang]
}

// Normalize maps an Enigma2 locale ("tr_TR", "de_AT", "en_GB") or a plain
// code to a supported language; unknown ones become English.
func Normalize(locale string) string {
	l := strings.ToLower(strings.TrimSpace(locale))
	if i := strings.IndexAny(l, "_-."); i >= 0 {
		l = l[:i]
	}
	for _, s := range Languages {
		if l == s {
			return s
		}
	}
	return "en"
}

// state of the language detection; the settings file is re-read at most
// every few seconds and only when it changed.
var (
	mu           sync.Mutex
	settingsPath = DefaultSettingsPath
	override     string
	menu         string // as the plugin inside Enigma2 reports it
	cached       = "en"
	cachedMod    time.Time
	cachedSize   int64
	checked      time.Time
	checkEvery   = 3 * time.Second
	now          = time.Now
)

// SetSettingsPath points the detection at another Enigma2 settings file.
func SetSettingsPath(p string) {
	mu.Lock()
	defer mu.Unlock()
	settingsPath = p
	checked = time.Time{}
	cachedMod = time.Time{}
}

// SetOverride fixes the language regardless of the receiver ("tr", "de",
// "en"); "" or "auto" follows the receiver again.
func SetOverride(lang string) {
	mu.Lock()
	defer mu.Unlock()
	lang = strings.ToLower(strings.TrimSpace(lang))
	if lang == "" || lang == "auto" {
		override = ""
		return
	}
	override = Normalize(lang)
}

// Override is the language fixed by SetOverride, "" when the receiver's
// menu language is followed.
func Override() string {
	mu.Lock()
	defer mu.Unlock()
	return override
}

// SetMenuLanguage takes the menu language from the plugin inside Enigma2,
// which knows it; the settings file only tells when it is not the image's
// default. "" changes nothing.
func SetMenuLanguage(locale string) {
	if strings.TrimSpace(locale) == "" {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	menu = Normalize(locale)
}

// Lang is the current interface language.
func Lang() string {
	mu.Lock()
	defer mu.Unlock()
	if override != "" {
		return override
	}
	if menu != "" {
		return menu
	}
	t := now()
	if !checked.IsZero() && t.Sub(checked) < checkEvery {
		return cached
	}
	checked = t
	st, err := os.Stat(settingsPath)
	if err != nil {
		// A receiver that never saved its settings runs on the defaults.
		cached, cachedMod, cachedSize = Normalize(imageDefaultLocale(imageVersionPath)), time.Time{}, 0
		return cached
	}
	if st.ModTime().Equal(cachedMod) && st.Size() == cachedSize {
		return cached
	}
	cachedMod, cachedSize = st.ModTime(), st.Size()
	cached = Normalize(receiverLocale(settingsPath))
	return cached
}

// imageVersionPath tells which image runs, for its default menu language.
var imageVersionPath = "/etc/image-version"

// SetImageVersionPath points the detection at another image-version file.
func SetImageVersionPath(p string) {
	mu.Lock()
	defer mu.Unlock()
	imageVersionPath = p
	checked = time.Time{}
	cachedMod = time.Time{}
}

// receiverLocale is the menu locale of the receiver. openATV 7+ keeps it in
// config.misc.locale, older images and OpenPLi in config.osd.language.
// Enigma2 writes a setting only when it differs from its default, so a
// missing line means the image's default language.
func receiverLocale(path string) string {
	misc, osd := "", ""
	if f, err := os.Open(path); err == nil {
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			line := sc.Text()
			if v, ok := strings.CutPrefix(line, "config.misc.locale="); ok {
				misc = strings.TrimSpace(v)
			} else if v, ok := strings.CutPrefix(line, "config.osd.language="); ok {
				osd = strings.TrimSpace(v)
			}
		}
		f.Close()
	}
	switch {
	case misc != "":
		return misc
	case osd != "":
		return osd
	}
	return imageDefaultLocale(imageVersionPath)
}

// imageDefaultLocale mirrors the default of config.misc.locale in openATV's
// StartEnigma.py: German, except for a few brands. Other images start in
// English.
func imageDefaultLocale(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return "en_US"
	}
	var distro, brand string
	for _, line := range strings.Split(string(b), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch k {
		case "distro":
			distro = strings.TrimSpace(v)
		case "machine_brand":
			brand = strings.TrimSpace(v)
		}
	}
	if !strings.EqualFold(distro, "openatv") {
		return "en_US"
	}
	switch brand {
	case "Zgemma":
		return "en_US"
	case "Beyonwiz":
		return "en_AU"
	case "Atto.TV":
		return "pt_BR"
	}
	return "de_DE"
}

func lookup(lang, key string, n int, counted bool) string {
	e, ok := catalog(lang)[key]
	if !ok {
		return ""
	}
	if counted && n == 1 {
		return e.one
	}
	return e.other
}

// T translates an English text (a fmt format when args are given).
func T(format string, args ...any) string {
	if s := lookup(Lang(), format, 0, false); s != "" {
		format = s
	}
	if len(args) == 0 {
		return format
	}
	return fmt.Sprintf(format, args...)
}

// N translates a counted phrase: one and other are the English forms (for
// example "%d channel", "%d channels"); the catalog is keyed by other.
func N(n int, one, other string, args ...any) string {
	format := other
	if n == 1 {
		format = one
	}
	if s := lookup(Lang(), other, n, true); s != "" {
		format = s
	}
	if len(args) == 0 {
		return format
	}
	return fmt.Sprintf(format, args...)
}

// MonthName is the genitive month name used in dates ("5 March").
func MonthName(m time.Month) string {
	return T(m.String())
}
