package app

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"buketmatik/internal/enigma"
	"buketmatik/internal/epg"
	"buketmatik/internal/fetch"
	"buketmatik/internal/i18n"
)

func (a *App) webif(s Settings) enigma.WebIf {
	return enigma.WebIf{BaseURL: s.WebifURL, User: s.WebifUser, Password: s.WebifPassword}
}

// buildBouquets resolves bouquet refs against the channel cache; callers hold a.mu.
func (a *App) buildBouquets() []enigma.Bouquet {
	out := make([]enigma.Bouquet, 0, len(a.st.Bouquets))
	for _, b := range a.st.Bouquets {
		eb := enigma.Bouquet{ID: b.ID, Name: b.Name}
		for _, r := range b.Channels {
			if ch := a.channel(r.Source, r.ID); ch != nil {
				eb.Services = append(eb.Services, enigma.Service{Key: r.key(), URL: ch.URL, Name: ch.Name})
			}
		}
		out = append(out, eb)
	}
	return out
}

// Apply writes the bouquets to Enigma2 and asks it to reload them.
func (a *App) Apply(ctx context.Context) error {
	a.applyMu.Lock()
	defer a.applyMu.Unlock()

	a.mu.Lock()
	seq := a.seq
	bouquets := a.buildBouquets()
	s := a.st.Settings
	player := a.playerType(s)
	a.mu.Unlock()

	err := enigma.WriteBouquets(a.cfg.E2Dir, player, bouquets, s.BouquetsOnTop)
	if err != nil {
		err = fmt.Errorf(i18n.T("Could not write the lists: %w"), err)
	} else if err = a.reloadLists(ctx, s); err != nil && !a.webif(s).Enabled() {
		err = nil // no receiver to tell (development, tests): the files are written
	}

	a.mu.Lock()
	now := time.Now()
	if err != nil {
		a.st.LastApplyError = err.Error()
	} else {
		a.st.LastApplyError = ""
		a.st.LastApply = &now
		a.st.WrittenType, a.st.WrittenPort = player, a.cfg.Port
		a.st.BouquetFormat = enigma.BouquetFormat
		if a.seq == seq {
			a.st.Dirty = false
		}
	}
	a.save()
	a.mu.Unlock()

	if err == nil {
		a.bgWork.Add(1)
		go func() {
			defer a.bgWork.Done()
			a.RebuildEPG(a.bg, false)
			a.SyncPicons(a.bg, false)
		}()
	}
	return err
}

// ---- EPG ----

type epgJob struct {
	URL     string     // XMLTV guide, or
	Stalker string     // the Stalker source whose portal guide to use
	Wants   []epg.Want // for Stalker jobs TvgID holds the portal channel id
	// Index: playlist channels outside the lists whose programmes the TV
	// catalog shows (name and time only, see guide.go). Ref is the
	// "source/channel" key.
	Index []epg.Want
	// Archive: playlist channels with an archive, in lists or not; their
	// past days are kept for the catalog (guide_archive.go).
	Archive []epg.Want
}

// epgJobs groups the channels in bouquets by guide URL. A channel whose
// source lists several guides appears in each of them; buildEPG takes the
// first guide that knows it. The other channels of M3U playlists ride along
// for the catalog's index. keys maps each EPG reference back to its
// "source/channel" keys.
func (a *App) epgJobs() (jobs []epgJob, keys map[string][]string) {
	pos := map[string]int{}
	seen := map[string]bool{}
	keys = map[string][]string{}
	job := func(u string) int {
		i, ok := pos[u]
		if !ok {
			i = len(jobs)
			pos[u] = i
			jobs = append(jobs, epgJob{URL: u})
		}
		return i
	}
	for _, b := range a.st.Bouquets {
		for _, r := range b.Channels {
			if seen[r.key()] {
				continue
			}
			ch, src := a.channel(r.Source, r.ID), a.source(r.Source)
			if ch == nil || src == nil {
				continue
			}
			seen[r.key()] = true
			want := epg.Want{
				Ref:   enigma.EPGRef(r.key()),
				TvgID: ch.TvgID,
				Names: []string{ch.Name, ch.TvgName},
				Shift: time.Duration(ch.TvgShift * float64(time.Hour)),
			}
			byHand := a.st.GuideMatches[r.key()]
			if byHand != "" {
				want.TvgID, want.Names = byHand, nil // chosen in the web interface
			}
			keys[want.Ref] = append(keys[want.Ref], r.key())
			if src.Type == "stalker" && src.EPGURL == "" {
				key := "stalker:" + src.ID
				i, ok := pos[key]
				if !ok {
					i = len(jobs)
					pos[key] = i
					jobs = append(jobs, epgJob{Stalker: src.ID})
				}
				portal := want
				portal.TvgID = ch.ID
				jobs[i].Wants = append(jobs[i].Wants, portal)
				continue
			}
			for _, u := range src.epgURLs() {
				i := job(u)
				jobs[i].Wants = append(jobs[i].Wants, want)
			}
		}
	}
	for _, src := range a.st.Sources {
		if src.Type != "m3u" && src.Type != "file" {
			continue // Xtream and Stalker answer short guides on request
		}
		urls := src.epgURLs()
		for _, ch := range a.channels[src.ID] {
			key := src.ID + "/" + ch.ID
			if len(urls) == 0 {
				break
			}
			want := epg.Want{Ref: key, TvgID: ch.TvgID, Names: []string{ch.Name, ch.TvgName},
				Shift: time.Duration(ch.TvgShift * float64(time.Hour))}
			for _, u := range urls {
				i := job(u)
				if ch.Catchup != nil {
					jobs[i].Archive = append(jobs[i].Archive, want)
				}
				if !seen[key] {
					jobs[i].Index = append(jobs[i].Index, want)
				}
			}
		}
	}
	return jobs, keys
}

func jobsSig(jobs []epgJob) string {
	// Index channels are left out: a playlist refresh must not trigger a rebuild.
	h := sha1.New()
	for _, j := range jobs {
		fmt.Fprintf(h, "%s|%s\n", j.URL, j.Stalker)
		for _, w := range j.Wants {
			fmt.Fprintf(h, "%s|%s|%q|%s\n", w.Ref, w.TvgID, w.Names, w.Shift)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (a *App) EPGPath() string { return a.cacheFile("epg.xml") }

// guideAddress is how EPGImport gets the guide: as a file, which it reads
// straight from the disk. Over http it would hold the whole guide in memory
// and a second copy in /tmp.
func (a *App) guideAddress() string {
	if a.cfg.PublicURL != "" {
		return a.cfg.PublicURL + "/epg.xml"
	}
	path := a.EPGPath()
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	return filepath.ToSlash(path)
}

// RebuildEPG downloads the guides of all sources in use, keeps only our
// channels and publishes the result to EPGImport. Unless forced it is skipped
// when nothing changed since the last successful build today.
func (a *App) RebuildEPG(ctx context.Context, force bool) error {
	// An explicit request waits for a build in progress; an automatic one just
	// skips, since the running build already covers it.
	if force {
		a.epgMu.Lock()
	} else if !a.epgMu.TryLock() {
		return nil
	}
	defer a.epgMu.Unlock()

	a.mu.Lock()
	jobs, keys := a.epgJobs()
	s := a.st.Settings
	// The guide names the channels as the lists do, player included.
	sig := fmt.Sprintf("%s-%d-%d", jobsSig(jobs), s.EPGDays, a.playerType(s))
	e := a.st.EPG
	if !force && e.Error == "" && e.Sig == sig && e.UpdatedAt != nil && time.Since(*e.UpdatedAt) < 20*time.Hour {
		a.mu.Unlock()
		return nil
	}
	a.st.EPG.Running = true
	a.mu.Unlock()

	status, err := a.buildEPG(ctx, jobs, keys, s)
	status.Sig = sig

	a.mu.Lock()
	defer a.mu.Unlock()
	if err != nil {
		status.Error = err.Error()
		a.log.Printf("guide: %v", err)
	}
	a.st.EPG = status
	a.save()
	return err
}

func hostOf(u string) string {
	if p, err := url.Parse(u); err == nil && p.Host != "" {
		return p.Host
	}
	return u
}

func (a *App) buildEPG(ctx context.Context, jobs []epgJob, keys map[string][]string, s Settings) (EPGStatus, error) {
	now := a.now()
	status := EPGStatus{UpdatedAt: &now}
	wanted := map[string]bool{}
	for _, j := range jobs {
		for _, w := range j.Wants {
			wanted[w.Ref] = true
		}
	}
	status.Wanted = len(wanted)

	path := a.EPGPath()
	if err := checkRoom(filepath.Dir(path), 1<<20); err != nil {
		return status, err
	}
	f, err := os.Create(path + ".tmp")
	if err != nil {
		return status, err
	}
	defer os.Remove(path + ".tmp") // gone already when all went well
	sum := sha1.New()
	bw := bufio.NewWriterSize(io.MultiWriter(newRoomWriter(f, filepath.Dir(path)), sum), 256<<10)
	bw.WriteString(epg.Header)
	until := now.Add(time.Duration(max(s.EPGDays, 1)) * 24 * time.Hour)
	ids := newGuideIDs()

	mapping := map[string][]string{}
	matched := map[string]bool{}
	// Playlist channels outside the lists: one index for all guides.
	index := &epg.Index{Builder: epg.NewGuideBuilder(now.Add(-2*time.Hour), now.Add(playlistGuideAhead)), Refs: map[string]epg.GuideRef{}}
	archive := newArchiveIndex(now, jobs)
	var problems []string
	var failedIndex []epg.Want // playlist channels whose guide failed this time
	for i, j := range jobs {
		// Channels an earlier guide already covered are not looked up again,
		// so backup guides never duplicate programmes.
		var wants []epg.Want
		for _, w := range j.Wants {
			if !matched[w.Ref] {
				wants = append(wants, w)
			}
		}
		index.Wants = index.Wants[:0]
		for _, w := range j.Index {
			if _, ok := index.Refs[w.Ref]; !ok {
				index.Wants = append(index.Wants, w)
			}
		}
		archive.Wants = archive.Wants[:0]
		for _, w := range j.Archive {
			if _, ok := archive.Refs[w.Ref]; !ok {
				archive.Wants = append(archive.Wants, w)
			}
		}
		if len(wants) == 0 && len(index.Wants) == 0 && len(archive.Wants) == 0 {
			continue
		}
		if j.Stalker != "" {
			n, err := a.stalkerGuide(ctx, j.Stalker, fmt.Sprintf("s%d.", i), wants, bw, until, mapping, matched)
			if err != nil {
				problems = append(problems, i18n.T("Stalker portal: %v", err))
			}
			status.Programmes += n
			continue
		}
		// A guide read only for the catalog's index is not the lists'
		// programme: its failure is logged, not shown as an EPG error.
		problem := func(err error) {
			failedIndex = append(failedIndex, index.Wants...)
			if len(wants) > 0 {
				problems = append(problems, fmt.Sprintf("%s: %v", hostOf(j.URL), err))
			} else {
				a.log.Printf("guide for the catalog: %s: %v", hostOf(j.URL), err)
			}
		}
		rc, err := fetch.Open(ctx, a.fetchOptions(s, 20*time.Minute), j.URL)
		if err != nil {
			problem(err)
			continue
		}
		var idx, arch *epg.Index
		if len(index.Wants) > 0 {
			idx = index
		}
		if len(archive.Wants) > 0 {
			arch = archive
		}
		res, err := epg.Run(rc, fmt.Sprintf("e%d.", i), wants, bw, epg.Pass{Now: now, Until: until, Indexes: []*epg.Index{idx, arch}, Seen: ids.add})
		rc.Close()
		if err != nil {
			problem(err)
		}
		for id, refs := range res.Map {
			mapping[id] = append(mapping[id], refs...)
			for _, r := range refs {
				matched[r] = true
			}
		}
		status.Programmes += res.Programmes
	}
	status.Matched = len(matched)

	bw.WriteString(epg.Footer)
	if err := bw.Flush(); err != nil {
		f.Close()
		return status, err
	}
	if err := f.Close(); err != nil {
		return status, err
	}
	a.guideReplacing()
	if err := os.Rename(path+".tmp", path); err != nil {
		return status, err
	}
	// The catalog's index of epg.xml needs to know whose programmes are
	// whose. Ids as epg.xml has them: trimmed (the escaping is undone on read).
	byGuide := map[string][]string{}
	for id, refs := range mapping {
		for _, r := range refs {
			byGuide[strings.TrimSpace(id)] = append(byGuide[strings.TrimSpace(id)], keys[r]...)
		}
	}
	if err := a.writeGuideMap(byGuide); err != nil {
		a.log.Printf("guide: could not save the channel mapping: %v", err)
	}
	if err := ids.save(a.cacheFile("guide-ids.gz")); err != nil {
		a.log.Printf("guide: could not save its channel names: %v", err)
	}
	a.keepPlaylistProgrammes(index.Builder, index.Refs, failedIndex)
	a.archiveBuilt(archive, now) // before guideBuilt replaces the live indexes it reads
	a.guideBuilt(index.Builder.Build(), index.Refs)

	// The guide must name the same service references as the bouquets.
	if err := enigma.WriteEPGImport(a.cfg.EPGImportDir, a.guideAddress(), a.epgImportMapping(mapping, a.playerType(s))); err != nil {
		problems = append(problems, err.Error())
	} else if err := enigma.TickEPGImportSource(ctx, a.cfg.E2Dir, true); err != nil {
		a.log.Printf("could not enable the source in EPGImport: %v", err)
	}
	a.guideWritten(hex.EncodeToString(sum.Sum(nil)), status.Programmes)
	a.log.Printf("guide: %d of %d channels, %d programmes; %d more playlist channels in the catalog", status.Matched, status.Wanted, status.Programmes, len(index.Refs))
	if len(problems) > 0 {
		return status, errors.New(strings.Join(problems, "; "))
	}
	return status, nil
}

// guideWritten asks for an import on the TV when the guide changed; the
// plugin takes care of it with its next question (plugin.go).
func (a *App) guideWritten(sum string, programmes int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if sum != a.st.GuideSum && programmes > 0 {
		a.st.GuideImport = true
	}
	a.st.GuideSum = sum
}

// Wait blocks until background work started by Apply has finished.
func (a *App) Wait() { a.bgWork.Wait() }
