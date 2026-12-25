package enigma

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"buketmatik/internal/i18n"
)

const EPGSourceName = "BuketMatik"

var ErrNoEPGImport = i18n.Error("The EPGImport plugin is not installed on the receiver")

func xmlEscape(s string) string {
	var b strings.Builder
	xml.EscapeText(&b, []byte(s))
	return b.String()
}

// The files of our source in EPGImport's folder.
const (
	epgSourcesFile  = "buketmatik.sources.xml"
	epgChannelsFile = "buketmatik.channels.xml"
)

// WriteEPGImport publishes our filtered XMLTV as an EPGImport source.
// guide is the path of the XMLTV file on the receiver (EPGImport reads a
// path directly, without copying the whole guide into RAM first) or an http
// address; mapping is XMLTV channel id -> service refs.
func WriteEPGImport(dir, guide string, mapping map[string][]string) error {
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return ErrNoEPGImport
	}
	ids := make([]string, 0, len(mapping))
	for id := range mapping {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	var b strings.Builder
	b.WriteString("<?xml version=\"1.0\" encoding=\"utf-8\"?>\n<channels>\n")
	for _, id := range ids {
		seen := map[string]bool{}
		for _, ref := range mapping[id] {
			if seen[ref] {
				continue
			}
			seen[ref] = true
			fmt.Fprintf(&b, "  <channel id=\"%s\">%s</channel>\n", xmlEscape(id), xmlEscape(ref))
		}
	}
	b.WriteString("</channels>\n")
	if err := WriteFileAtomic(filepath.Join(dir, epgChannelsFile), []byte(b.String())); err != nil {
		return err
	}

	sources := fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<sources>
  <sourcecat sourcecatname="BuketMatik">
    <source type="gen_xmltv" nocheck="1" channels="%s">
      <description>%s</description>
      <url>%s</url>
    </source>
  </sourcecat>
</sources>
`, epgChannelsFile, EPGSourceName, xmlEscape(guide))
	// The guide source of the project's former name would import the same
	// programmes a second time.
	for _, old := range []string{"dreaminator.sources.xml", "dreaminator.channels.xml"} {
		os.Remove(filepath.Join(dir, old))
	}
	return WriteFileAtomic(filepath.Join(dir, epgSourcesFile), []byte(sources))
}

// RemoveEPGImport takes our source out of EPGImport's folder again.
func RemoveEPGImport(dir string) {
	os.Remove(filepath.Join(dir, epgSourcesFile))
	os.Remove(filepath.Join(dir, epgChannelsFile))
}

// EPGImportConf is where EPGImport keeps which sources are ticked: next to
// Enigma2's own settings, not in EPGImport's folder (EPGConfig.py,
// SETTINGS_FILE = "/etc/enigma2/epgimport.conf", in every fork).
func EPGImportConf(e2Dir string) string { return filepath.Join(e2Dir, "epgimport.conf") }

// tickScript ticks our source in that file, or takes the tick away. The
// file is a pickle or, in some versions, JSON; whatever format is there
// stays. It also holds the owner's other sources, so it is replaced in one
// step: a power cut leaves the old or the new file, never an empty one. One
// that this Python cannot read is not touched (exit code 3): Python 2 wrote
// names in a way that Python 3 has to be told about.
const tickScript = `
import sys, os, pickle, json
p, name, on = sys.argv[1], sys.argv[2], sys.argv[3] == 'on'
how = dict(encoding=sys.argv[4]) if len(sys.argv) > 4 else {}
fmt = 'pickle'
d = {}
if os.path.exists(p) and os.path.getsize(p):
    try:
        d = pickle.load(open(p, 'rb'), **how)
    except Exception:
        try:
            d = json.load(open(p))
            fmt = 'json'
        except Exception:
            sys.exit(3)
    if not isinstance(d, dict):
        sys.exit(3)
s = list(d.get('sources') or [])
if (name in s) != on:
    if on:
        s.append(name)
    else:
        s = [x for x in s if x != name]
    d['sources'] = s
    t = p + '.buketmatik'
    if fmt == 'json':
        f = open(t, 'w')
        json.dump(d, f)
    else:
        f = open(t, 'wb')
        pickle.dump(d, f, 2)
    f.flush()
    os.fsync(f.fileno())
    f.close()
    getattr(os, 'replace', os.rename)(t, p)
`

// TickEPGImportSource ticks our source in EPGImport's list of sources to
// import (on), or removes the tick. e2Dir is Enigma2's settings folder.
func TickEPGImportSource(ctx context.Context, e2Dir string, on bool) error {
	conf := EPGImportConf(e2Dir)
	state := "on"
	if !on {
		if _, err := os.Stat(conf); err != nil {
			return nil // nothing is ticked
		}
		state = "off"
	}
	problem := error(i18n.Error("Python was not found"))
	for _, py := range [][]string{{"python3"}, {"python"}, {"python3", "utf-8"}} {
		bin, err := exec.LookPath(py[0])
		if err != nil {
			continue
		}
		args := append([]string{"-c", tickScript, conf, EPGSourceName, state}, py[1:]...)
		out, err := exec.CommandContext(ctx, bin, args...).CombinedOutput()
		var exit *exec.ExitError
		switch {
		case err == nil:
			return nil
		case errors.As(err, &exit) && exit.ExitCode() == 3:
			problem = i18n.Error("EPGImport's list of sources could not be read")
		default:
			return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
		}
	}
	return problem
}
