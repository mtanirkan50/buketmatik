package app

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"buketmatik/internal/enigma"
	"buketmatik/internal/epg"
	"buketmatik/internal/i18n"
)

// Which channels have a guide, and choosing one by hand: a playlist's
// tvg-id often differs a little from the id in the XMLTV file.

// maxGuideIDs bounds the list kept for the search; the largest public
// guides have about 20 000 channels.
const maxGuideIDs = 60000

// guideIDs collects the channels of all guides while they are read.
type guideIDs struct {
	seen map[string]bool
	buf  bytes.Buffer
	zw   *gzip.Writer
}

func newGuideIDs() *guideIDs {
	g := &guideIDs{seen: map[string]bool{}}
	g.zw, _ = gzip.NewWriterLevel(&g.buf, gzip.BestSpeed)
	return g
}

var oneLine = strings.NewReplacer("\t", " ", "\n", " ", "\r", " ")

func (g *guideIDs) add(id, name string) {
	id = strings.TrimSpace(id)
	if id == "" || g.seen[id] || len(g.seen) >= maxGuideIDs || strings.ContainsAny(id, "\t\r\n") {
		return
	}
	g.seen[id] = true
	g.zw.Write([]byte(id + "\t" + strings.TrimSpace(oneLine.Replace(name)) + "\n"))
}

// save replaces the list; a pass that read no guide keeps the old one.
func (g *guideIDs) save(path string) error {
	if len(g.seen) == 0 {
		return nil
	}
	if err := g.zw.Close(); err != nil {
		return err
	}
	return enigma.WriteFileAtomic(path, g.buf.Bytes())
}

// GuideID is a channel of the guides, as the search answers it.
type GuideID struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// SearchGuideIDs finds guide channels by id or name; without a query the
// ones that look like name come first.
func (a *App) SearchGuideIDs(query string, limit int) ([]GuideID, error) {
	out := []GuideID{}
	f, err := os.Open(a.cacheFile("guide-ids.gz"))
	if os.IsNotExist(err) {
		return out, i18n.Error("No guide has been read yet: update the programme guide first")
	}
	if err != nil {
		return out, err
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return out, err
	}
	low, norm := strings.ToLower(strings.TrimSpace(query)), epg.Normalize(query)
	type hit struct {
		GuideID
		rank int
	}
	var hits []hit
	sc := bufio.NewScanner(zr)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		id, name, _ := strings.Cut(sc.Text(), "\t")
		lowID, lowName, normName := strings.ToLower(id), strings.ToLower(name), epg.Normalize(name)
		rank := -1
		switch {
		case low == "" || lowID == low || norm != "" && normName == norm:
			rank = 0
		case strings.HasPrefix(lowName, low), strings.HasPrefix(lowID, low):
			rank = 1
		case norm != "" && strings.HasPrefix(normName, norm):
			rank = 2
		case strings.Contains(lowName, low), strings.Contains(lowID, low):
			rank = 3
		case len(norm) >= 3 && strings.Contains(normName, norm):
			rank = 4
		}
		if rank >= 0 {
			hits = append(hits, hit{GuideID{id, name}, rank})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].rank != hits[j].rank {
			return hits[i].rank < hits[j].rank
		}
		return hits[i].Name < hits[j].Name
	})
	for i, h := range hits {
		if i >= limit {
			break
		}
		out = append(out, h.GuideID)
	}
	return out, sc.Err()
}

// GuideChannel is a channel of the lists and the guide it got.
type GuideChannel struct {
	Source     string `json:"source"`
	SourceName string `json:"sourceName"`
	ID         string `json:"id"`
	Name       string `json:"name"`
	TvgID      string `json:"tvgId,omitempty"` // what the playlist says
	Guide      string `json:"guide,omitempty"` // the guide channel, empty: none
	ByHand     bool   `json:"byHand,omitempty"`
	// Portal: the guide comes from the Stalker portal, by its own numbers.
	Portal bool `json:"portal,omitempty"`
	// NoGuide: the playlist has no guide link at all.
	NoGuide bool `json:"noGuide,omitempty"`
}

type GuideChannels struct {
	Items     []GuideChannel `json:"items"`
	Total     int            `json:"total"`     // that match the filter
	Channels  int            `json:"channels"`  // in the lists
	Unmatched int            `json:"unmatched"` // without a guide
}

// jobPrefix is what buildEPG puts before a guide's channel ids.
var jobPrefix = regexp.MustCompile(`^[es]\d+\.`)

// GuideChannels lists the channels of the lists with the guide they got;
// state is "" (all), "matched" or "unmatched".
func (a *App) GuideChannels(state, query string, offset, limit int) GuideChannels {
	gi := &a.guide
	gi.mu.Lock()
	keys := gi.listKeys
	gi.mu.Unlock()

	a.mu.Lock()
	defer a.mu.Unlock()
	out := GuideChannels{Items: []GuideChannel{}}
	low := strings.ToLower(strings.TrimSpace(query))
	seen := map[string]bool{}
	for _, b := range a.st.Bouquets {
		for _, r := range b.Channels {
			key := r.key()
			ch, src := a.channel(r.Source, r.ID), a.source(r.Source)
			if seen[key] || ch == nil || src == nil {
				continue
			}
			seen[key] = true
			c := GuideChannel{Source: r.Source, SourceName: src.Name, ID: r.ID, Name: ch.Name, TvgID: ch.TvgID}
			c.Portal = src.Type == "stalker" && src.EPGURL == ""
			c.NoGuide = !c.Portal && len(src.epgURLs()) == 0
			c.Guide = jobPrefix.ReplaceAllString(keys[key], "")
			if hand := a.st.GuideMatches[key]; hand != "" {
				c.ByHand, c.TvgID = true, hand // in effect with the next build
			}
			out.Channels++
			if c.Guide == "" {
				out.Unmatched++
			}
			if state == "unmatched" && c.Guide != "" || state == "matched" && c.Guide == "" ||
				low != "" && !strings.Contains(strings.ToLower(c.Name), low) {
				continue
			}
			if out.Total++; out.Total > offset && len(out.Items) < limit {
				out.Items = append(out.Items, c)
			}
		}
	}
	return out
}

// matchPause: someone who chooses guides usually chooses several.
const matchPause = 90 * time.Second

// matchIfDue reads the guides again after channels were chosen by hand.
func (a *App) matchIfDue(ctx context.Context) {
	a.mu.Lock()
	due := !a.matched.IsZero() && a.now().Sub(a.matched) >= matchPause
	if due {
		a.matched = time.Time{}
	}
	a.mu.Unlock()
	if due {
		a.RebuildEPG(ctx, false)
	}
}

// SetGuideMatch gives a channel the guide channel tvgID, or with "" lets
// the playlist's own data decide again. The guide follows a little later.
func (a *App) SetGuideMatch(sourceID, channelID, tvgID string) error {
	tvgID = strings.TrimSpace(tvgID)
	if len(tvgID) > 300 {
		return i18n.Error("Not found")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	src := a.source(sourceID)
	if src == nil || a.channel(sourceID, channelID) == nil {
		return ErrNotFound
	}
	if src.Type == "stalker" && src.EPGURL == "" {
		return i18n.Error("This channel's guide comes from the portal itself")
	}
	key := sourceID + "/" + channelID
	a.matched = a.now()
	if tvgID == "" {
		delete(a.st.GuideMatches, key)
		return a.save()
	}
	if a.st.GuideMatches == nil {
		a.st.GuideMatches = map[string]string{}
	}
	a.st.GuideMatches[key] = tvgID
	return a.save()
}
