package enigma

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Receivers that ran the project under its former name (Dreaminator) keep
// those bouquets and guide sources; the first send under the new name
// removes them so the TV does not list every channel twice.
func TestFormerNameIsCleanedUp(t *testing.T) {
	dir := t.TempDir()
	old := "userbouquet.dreaminator_abc.tv"
	os.WriteFile(filepath.Join(dir, old), []byte("#NAME Old\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "userbouquet.favourites.tv"), []byte("#NAME Favourites\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "bouquets.tv"), []byte("#NAME User - bouquets (TV)\n"+
		`#SERVICE 1:7:1:0:0:0:0:0:0:0:FROM BOUQUET "`+old+`" ORDER BY bouquet`+"\n"+
		`#SERVICE 1:7:1:0:0:0:0:0:0:0:FROM BOUQUET "userbouquet.favourites.tv" ORDER BY bouquet`+"\n"), 0o644)

	err := WriteBouquets(dir, 4097, []Bouquet{{ID: "n1", Name: "New", Services: []Service{{Key: "s/1", URL: "http://h/1.ts", Name: "One"}}}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, old)); !os.IsNotExist(err) {
		t.Fatal("the bouquet file of the former name is still there")
	}
	index, _ := os.ReadFile(filepath.Join(dir, "bouquets.tv"))
	if strings.Contains(string(index), "dreaminator") {
		t.Fatalf("bouquets.tv still lists the former name:\n%s", index)
	}
	if !strings.Contains(string(index), "userbouquet.favourites.tv") || !strings.Contains(string(index), filePrefix) {
		t.Fatalf("own and foreign bouquets must stay listed:\n%s", index)
	}

	epg := t.TempDir()
	for _, f := range []string{"dreaminator.sources.xml", "dreaminator.channels.xml"} {
		os.WriteFile(filepath.Join(epg, f), []byte("<x/>"), 0o644)
	}
	if err := WriteEPGImport(epg, "http://127.0.0.1:8088/epg.xml", map[string][]string{}); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"dreaminator.sources.xml", "dreaminator.channels.xml"} {
		if _, err := os.Stat(filepath.Join(epg, f)); !os.IsNotExist(err) {
			t.Fatalf("%s of the former name is still there", f)
		}
	}
}
