package enigma

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Enigma2 undoes every %xx of a bouquet line, so what it hands the player
// must be the provider's address again, byte for byte.
func TestServiceRefSurvivesEnigma2sDecoding(t *testing.T) {
	for _, u := range []string{
		"http://h:8080/live/u/p/1.ts",
		"http://h/x.m3u8?token=ab%2Bcd%3D%3D&e=1",
		"http://h/a%2Fb%20c/%C3%BC.ts",
		"http://h/100%/x",
		"http://h/ümlaut.ts",
	} {
		ref := ServiceRef(4097, Service{Key: "s/1", URL: u, Name: "100% Hits: Eins"})
		if strings.Count(ref, ":") != 11 {
			t.Errorf("%s: %d fields", ref, strings.Count(ref, ":")+1)
		}
		p, ok := ParseServiceRef(ref)
		if !ok || !p.Ours || p.Stream != u {
			t.Errorf("%q came back as %q (%v)", u, p.Stream, ok)
		}
		if name := StreamPath(ref[strings.LastIndex(ref, ":")+1:]); name != "100% Hits  Eins" {
			t.Errorf("name %q", name)
		}
	}
}

// The tick goes next to Enigma2's settings (where EPGImport looks), keeps the
// owner's other sources and the file's format, and can be taken away again.
func TestTickEPGImportSource(t *testing.T) {
	py := ""
	for _, name := range []string{"python3", "python"} {
		if p, err := exec.LookPath(name); err == nil && exec.Command(p, "-c", "pass").Run() == nil {
			py = p
			break
		}
	}
	if py == "" {
		t.Skip("no Python")
	}
	ctx := context.Background()
	run := func(code string, args ...string) string {
		t.Helper()
		out, err := exec.Command(py, append([]string{"-c", code}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return strings.TrimSpace(string(out))
	}
	show := "import sys,pickle; print(','.join(pickle.load(open(sys.argv[1],'rb'))['sources']))"

	dir := t.TempDir()
	conf := EPGImportConf(dir)
	if conf != filepath.Join(dir, "epgimport.conf") {
		t.Fatal(conf)
	}
	if err := TickEPGImportSource(ctx, dir, false); err != nil {
		t.Fatalf("nothing to untick: %v", err)
	}
	if err := TickEPGImportSource(ctx, dir, true); err != nil {
		t.Fatal(err)
	}
	if got := run(show, conf); got != EPGSourceName {
		t.Fatalf("new file: %q", got)
	}

	run("import sys,pickle; pickle.dump({'sources':['Rytec DE','BuketMatik'],'other':1},open(sys.argv[1],'wb'),2)", conf)
	if err := TickEPGImportSource(ctx, dir, false); err != nil {
		t.Fatal(err)
	}
	if got := run(show, conf); got != "Rytec DE" {
		t.Fatalf("after unticking: %q", got)
	}
	if err := TickEPGImportSource(ctx, dir, true); err != nil {
		t.Fatal(err)
	}
	if got := run(show, conf); got != "Rytec DE,BuketMatik" {
		t.Fatalf("other sources: %q", got)
	}

	os.WriteFile(conf, []byte(`{"sources": ["A"]}`), 0o644)
	if err := TickEPGImportSource(ctx, dir, true); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(conf); !strings.Contains(string(data), `"A"`) || !strings.Contains(string(data), `"BuketMatik"`) {
		t.Fatalf("JSON version: %s", data)
	}
	// Written by Python 2, with a name that Python 3 does not read unasked.
	os.WriteFile(conf, []byte("\x80\x02}q\x00U\x07sourcesq\x01]q\x02U\x08T\xc3\xbcrkSatq\x03as."), 0o644)
	if err := TickEPGImportSource(ctx, dir, true); err != nil {
		t.Fatal(err)
	}
	if got := run("import sys,pickle; s=pickle.load(open(sys.argv[1],'rb'))['sources']; n=s[0] if isinstance(s[0], bytes) else s[0].encode('utf-8'); "+
		"print('%s %d' % (n == b'T\\xc3\\xbcrkSat', len(s)))", conf); got != "True 2" {
		t.Fatalf("Python 2's file: %q", got)
	}

	// Unreadable is not empty: the owner's sources are in there.
	os.WriteFile(conf, []byte("\x80\x02}q\x00U\x07sour"), 0o644)
	if err := TickEPGImportSource(ctx, dir, true); err == nil {
		t.Fatal("a file that cannot be read was replaced")
	}
	if data, _ := os.ReadFile(conf); string(data) != "\x80\x02}q\x00U\x07sour" {
		t.Fatalf("changed: %q", data)
	}
	if left, _ := filepath.Glob(conf + "*"); len(left) != 1 {
		t.Fatalf("temporary files left: %q", left)
	}
}
