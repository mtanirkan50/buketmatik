package app

import (
	"testing"

	"dreaminator/internal/i18n"
)

// Without a TMDB language of its own, film and series texts come in the
// receiver's menu language.
func TestTMDBDefaultLanguageFollowsTheReceiver(t *testing.T) {
	defer i18n.SetOverride("")
	for lang, want := range map[string]string{"tr": "tr-TR", "de": "de-DE", "en": "en-US"} {
		i18n.SetOverride(lang)
		if got := tmdbLanguage(TMDBConfig{}); got != want {
			t.Errorf("%s: %q, want %q", lang, got, want)
		}
	}
	i18n.SetOverride("tr")
	if got := tmdbLanguage(TMDBConfig{Language: "en-GB"}); got != "en-GB" {
		t.Fatalf("an explicit choice must win: %q", got)
	}
}
