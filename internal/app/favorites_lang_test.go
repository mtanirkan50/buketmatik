package app

import (
	"io"
	"log"
	"path/filepath"
	"testing"

	"dreaminator/internal/i18n"
)

// The default channel list carries the interface language from the first
// start and follows a later change of the menu language; a name the user
// chose stays.
func TestFavoritesListFollowsTheLanguage(t *testing.T) {
	defer i18n.SetOverride("")
	i18n.SetOverride("tr")
	dir := t.TempDir()
	defaults := DefaultSettings()
	defaults.WebifURL = ""
	a, err := New(Config{DataDir: filepath.Join(dir, "data"), E2Dir: filepath.Join(dir, "e2"),
		EPGImportDir: filepath.Join(dir, "epg")}, defaults, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	name := func() string {
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.st.Bouquets[0].Name
	}
	if got := name(); got != "Favoriler" {
		t.Fatalf("first start in Turkish: %q", got)
	}

	i18n.SetOverride("de")
	a.mu.Lock()
	a.localizeFavoritesLocked()
	a.mu.Unlock()
	if got := name(); got != "Favoriten" {
		t.Fatalf("after switching to German: %q", got)
	}

	a.mu.Lock()
	a.st.Bouquets[0].Name = "Maçlar"
	a.mu.Unlock()
	i18n.SetOverride("en")
	a.mu.Lock()
	a.localizeFavoritesLocked()
	a.mu.Unlock()
	if got := name(); got != "Maçlar" {
		t.Fatalf("a renamed list must keep its name: %q", got)
	}
}
