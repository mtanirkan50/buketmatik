package enigma

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
)

// A DVB service, as bouquets and Enigma2's service database both name it.
type dvbService struct{ sid, tsid, onid, namespace uint64 }

func hexFields(fields ...string) (out [4]uint64, ok bool) {
	for i, f := range fields {
		n, err := strconv.ParseUint(f, 16, 64)
		if err != nil {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

// 1:0:19:283D:3FB:1:C00000:0:0:0: is flags, type, sid, tsid, onid, namespace.
func dvbReference(ref string) (dvbService, bool) {
	p := strings.Split(ref, ":")
	if len(p) < 10 || p[0] != "1" {
		return dvbService{}, false
	}
	n, ok := hexFields(p[3], p[4], p[5], p[6])
	return dvbService{n[0], n[1], n[2], n[3]}, ok && n[0] != 0
}

// 283d:00c00000:03fb:0001:25:0 is sid, namespace, tsid, onid, type, number.
func lamedbService(line string) (dvbService, bool) {
	p := strings.Split(line, ":")
	if len(p) < 6 {
		return dvbService{}, false
	}
	n, ok := hexFields(p[0], p[1], p[2], p[3])
	return dvbService{n[0], n[2], n[3], n[1]}, ok
}

// ServiceNames looks up satellite, cable and terrestrial channels in
// Enigma2's own database: most bouquets hold only their references. The
// answer is keyed by reference; what is not found is missing from it.
func ServiceNames(dir string, refs []string) map[string]string {
	wanted := map[dvbService][]string{}
	for _, ref := range refs {
		if svc, ok := dvbReference(ref); ok {
			wanted[svc] = append(wanted[svc], ref)
		}
	}
	names := map[string]string{}
	for _, file := range []string{"lamedb", "lamedb5"} {
		if len(wanted) == 0 {
			break
		}
		f, err := os.Open(filepath.Join(dir, file))
		if err != nil {
			continue
		}
		scanLamedb(f, func(line, name string) {
			svc, ok := lamedbService(line)
			if !ok || wanted[svc] == nil {
				return
			}
			// Broadcasters mark the short form of a name with control characters.
			name = strings.TrimSpace(strings.Map(func(r rune) rune {
				if unicode.IsControl(r) || r == unicode.ReplacementChar {
					return -1
				}
				return r
			}, name))
			if name == "" {
				return
			}
			for _, ref := range wanted[svc] {
				names[ref] = name
			}
			delete(wanted, svc)
		})
		f.Close()
	}
	return names
}

// scanLamedb calls service for every entry of the database: version 4 has
// three lines each (service, name, provider), version 5 has one.
func scanLamedb(r io.Reader, service func(line, name string)) {
	sc := bufio.NewScanner(r)
	if !sc.Scan() {
		return
	}
	if strings.Contains(sc.Text(), "/5/") {
		for sc.Scan() {
			line, ok := strings.CutPrefix(sc.Text(), "s:")
			if !ok {
				continue
			}
			if id, rest, ok := strings.Cut(line, `,"`); ok {
				name, _, _ := strings.Cut(rest, `",`)
				service(id, strings.TrimSuffix(name, `"`))
			}
		}
		return
	}
	for sc.Scan() && sc.Text() != "services" {
	}
	for sc.Scan() {
		id := sc.Text()
		if id == "end" || !sc.Scan() {
			return
		}
		service(id, sc.Text())
		sc.Scan() // provider and cached PIDs
	}
}
