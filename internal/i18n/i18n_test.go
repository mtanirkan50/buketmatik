package i18n

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func useSettings(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "settings")
	if content != "" {
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	SetSettingsPath(p)
	SetImageVersionPath(filepath.Join(filepath.Dir(p), "image-version"))
	SetOverride("")
	t.Cleanup(func() {
		SetSettingsPath(DefaultSettingsPath)
		SetImageVersionPath("/etc/image-version")
		SetOverride("")
	})
	return p
}

func useImage(t *testing.T, settings, content string) {
	t.Helper()
	p := useSettings(t, settings)
	if err := os.WriteFile(filepath.Join(filepath.Dir(p), "image-version"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// openATV 7+ keeps the menu language in config.misc.locale.
func TestLangOnOpenATV(t *testing.T) {
	useImage(t, "config.misc.locale=tr_TR\nconfig.misc.language=tr\n", "distro=openatv\nmachine_brand=Vu+\n")
	if got := Lang(); got != "tr" {
		t.Fatalf("misc.locale tr_TR: %q", got)
	}
	useImage(t, "config.osd.language=en_US\nconfig.misc.locale=tr_TR\n", "distro=openatv\nmachine_brand=Vu+\n")
	if got := Lang(); got != "tr" {
		t.Fatalf("misc.locale must win over an old osd.language: %q", got)
	}
}

// Enigma2 writes no line for a setting at its default; openATV's default
// is German on a Vu+, English on a few other brands.
func TestLangUsesTheImageDefault(t *testing.T) {
	for _, c := range []struct{ settings, image, want string }{
		{"config.misc.firstrun=false\n", "distro=openatv\nmachine_brand=Vu+\n", "de"},
		{"", "distro=openatv\nmachine_brand=Vu+\n", "de"},
		{"config.misc.firstrun=false\n", "distro=openatv\nmachine_brand=Zgemma\n", "en"},
		{"config.misc.firstrun=false\n", "distro=openpli\nmachine_brand=Vu+\n", "en"},
	} {
		useImage(t, c.settings, c.image)
		if got := Lang(); got != c.want {
			t.Errorf("settings %q image %q: %q, want %q", c.settings, c.image, got, c.want)
		}
	}
}

func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{
		"tr_TR": "tr", "de_DE": "de", "de_AT": "de", "en_GB": "en", "en_US": "en",
		"ru_RU": "en", "": "en", "TR": "tr", "de-CH": "de", "tr_TR.UTF-8": "tr",
	} {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLangFollowsTheReceiverSettings(t *testing.T) {
	p := useSettings(t, "config.misc.firstrun=false\nconfig.osd.language=tr_TR\nconfig.usage.x=1\n")
	if got := Lang(); got != "tr" {
		t.Fatalf("Lang() = %q, want tr", got)
	}

	// The user switches the menu to German; Enigma2 rewrites the file.
	if err := os.WriteFile(p, []byte("config.osd.language=de_DE\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour)
	os.Chtimes(p, later, later)
	defer func() { now = time.Now }()
	now = func() time.Time { return later.Add(time.Minute) }
	if got := Lang(); got != "de" {
		t.Fatalf("after the change Lang() = %q, want de", got)
	}
}

func TestLangWithoutSettingsIsEnglish(t *testing.T) {
	useSettings(t, "")
	if got := Lang(); got != "en" {
		t.Fatalf("Lang() = %q", got)
	}
	useSettings(t, "config.misc.firstrun=false\n")
	if got := Lang(); got != "en" {
		t.Fatalf("no language line: Lang() = %q", got)
	}
}

func TestOverrideWins(t *testing.T) {
	useSettings(t, "config.osd.language=tr_TR\n")
	SetOverride("de")
	if got := Lang(); got != "de" {
		t.Fatalf("override: %q", got)
	}
	SetOverride("auto")
	if got := Lang(); got != "tr" {
		t.Fatalf("auto: %q", got)
	}
}

func TestTranslate(t *testing.T) {
	useSettings(t, "")
	SetOverride("tr")
	if got := MonthName(time.March); got != "Mart" {
		t.Fatalf("March in Turkish = %q", got)
	}
	if got := T("Not in any catalog %d", 7); got != "Not in any catalog 7" {
		t.Fatalf("fallback = %q", got)
	}
	SetOverride("en")
	if got := N(1, "%d channel", "%d channels", 1); got != "1 channel" {
		t.Fatalf("en one = %q", got)
	}
	if got := N(3, "%d channel", "%d channels", 3); got != "3 channels" {
		t.Fatalf("en other = %q", got)
	}
}

// Every translation must keep the fmt verbs of its English text, or the
// service would print "%!d(MISSING)" in the user's language only.
func TestCatalogsKeepFormatVerbs(t *testing.T) {
	// %w included: translated fmt.Errorf formats must keep the wrapped error.
	verbs := regexp.MustCompile(`%(\[\d+\])?[-+# 0]*\d*(\.\d+)?[vTtbcdoOqxXUeEfFgGspw]`)
	count := func(s string) map[string]int {
		m := map[string]int{}
		for _, v := range verbs.FindAllString(s, -1) {
			v = regexp.MustCompile(`\[\d+\]`).ReplaceAllString(v, "")
			m[v]++
		}
		return m
	}
	same := func(a, b map[string]int) bool {
		if len(a) != len(b) {
			return false
		}
		for k, v := range a {
			if b[k] != v {
				return false
			}
		}
		return true
	}
	err := fs.WalkDir(locales, "locales", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, _ := locales.ReadFile(path)
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(b, &raw); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		for key, val := range raw {
			var e entry
			if err := json.Unmarshal(val, &e); err != nil {
				t.Errorf("%s: %q: %v", path, key, err)
				continue
			}
			want := count(key)
			for _, form := range []string{e.one, e.other} {
				if strings.TrimSpace(form) == "" {
					t.Errorf("%s: %q has an empty translation", path, key)
				} else if !same(count(form), want) {
					t.Errorf("%s: %q -> %q changes the format verbs", path, key, form)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
