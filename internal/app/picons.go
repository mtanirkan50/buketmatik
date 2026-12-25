package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"buketmatik/internal/enigma"
	"buketmatik/internal/fetch"
	"buketmatik/internal/i18n"
	"buketmatik/internal/picon"
)

// Picons: channel logos as Enigma2 picon files, for the channels in the
// user's bouquets. Only files listed in our manifest are ever replaced or
// removed, so satellite picons next to them are safe.

type PiconStatus struct {
	Running   bool       `json:"running"`
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
	Dir       string     `json:"dir,omitempty"`
	Channels  int        `json:"channels"` // in bouquets
	Done      int        `json:"done"`     // have a picon
	NoLogo    int        `json:"noLogo"`   // playlist has no logo for them
	Failed    []string   `json:"failed,omitempty"`
	Error     string     `json:"error,omitempty"`
}

type piconManifest struct {
	Dir   string            `json:"dir"`
	Files map[string]string `json:"files"` // file name -> logo URL it came from
}

func (a *App) manifestPath() string { return filepath.Join(a.cfg.DataDir, "picons.json") }

func (a *App) loadManifest() piconManifest {
	m := piconManifest{Files: map[string]string{}}
	if data, err := os.ReadFile(a.manifestPath()); err == nil {
		json.Unmarshal(data, &m)
	}
	if m.Files == nil {
		m.Files = map[string]string{}
	}
	return m
}

func (a *App) piconDir(s Settings) string {
	if s.PiconDir != "" {
		return s.PiconDir
	}
	// The plugin knows where this image's skins look; without its word the
	// usual places are searched.
	a.mu.Lock()
	told := a.st.PiconDirs
	a.mu.Unlock()
	if len(told) > 0 {
		return picon.DetectDir(told)
	}
	cands := a.cfg.PiconCandidates
	if len(cands) == 0 {
		cands = picon.Candidates
	}
	return picon.DetectDir(cands)
}

type piconJob struct {
	file, url, name string
}

// SyncPicons brings the picon folder in line with the bouquets. Unchanged
// logos are not downloaded again unless force is set.
func (a *App) SyncPicons(ctx context.Context, force bool) error {
	if force {
		a.piconMu.Lock()
	} else if !a.piconMu.TryLock() {
		return nil
	}
	defer a.piconMu.Unlock()

	a.mu.Lock()
	s := a.st.Settings
	var jobs []piconJob
	seen := map[string]bool{}
	status := PiconStatus{Running: true}
	for _, b := range a.st.Bouquets {
		for _, r := range b.Channels {
			ch := a.channel(r.Source, r.ID)
			if ch == nil || seen[r.key()] {
				continue
			}
			seen[r.key()] = true
			status.Channels++
			if ch.Logo == "" {
				status.NoLogo++
				continue
			}
			jobs = append(jobs, piconJob{file: picon.FileName(enigma.EPGRef(r.key())), url: ch.Logo, name: ch.Name})
		}
	}
	if !s.Picons {
		a.mu.Unlock()
		a.removePicons()
		a.mu.Lock()
		a.st.Picons = PiconStatus{}
		a.save()
		a.mu.Unlock()
		return nil
	}
	a.st.Picons.Running = true
	a.mu.Unlock()

	dir := a.piconDir(s)
	status.Dir = dir
	err := a.syncPicons(ctx, dir, jobs, force, s, &status)
	now := time.Now()
	status.Running, status.UpdatedAt = false, &now
	if err != nil {
		status.Error = err.Error()
		a.log.Printf("picons: %v", err)
	} else {
		a.log.Printf("picons: %d of %d channels in %s", status.Done, status.Channels, dir)
	}
	a.mu.Lock()
	a.st.Picons = status
	a.save()
	a.mu.Unlock()
	return err
}

// removePicons takes our picons away and leaves everyone else's.
func (a *App) removePicons() {
	m := a.loadManifest()
	for f := range m.Files {
		os.Remove(filepath.Join(m.Dir, f))
	}
	if len(m.Files) > 0 {
		data, _ := json.Marshal(piconManifest{Dir: m.Dir, Files: map[string]string{}})
		enigma.WriteFileAtomic(a.manifestPath(), data)
	}
}

// piconBytes is what a logo takes on average, for the look at the space.
const piconBytes = 12 << 10

func (a *App) syncPicons(ctx context.Context, dir string, jobs []piconJob, force bool, s Settings, status *PiconStatus) error {
	m := a.loadManifest()
	if m.Dir != "" && m.Dir != dir && len(m.Files) > 0 && !force && s.PiconDir == "" {
		// The stick or disk with the logos is not there right now (or not
		// yet, after a start). Loading them all again onto the flash would
		// fill it, only to move back the next night.
		if _, err := os.Stat(m.Dir); err != nil {
			status.Dir = m.Dir
			return errors.New(i18n.T("The channel logos are in %s, which is not connected right now", m.Dir))
		}
	}
	missing := 0
	for _, j := range jobs {
		if m.Dir != dir || m.Files[j.file] != j.url {
			missing++
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf(i18n.T("The channel logo folder %s is not available: %w"), dir, err)
	}
	if err := checkRoom(dir, int64(missing)*piconBytes); err != nil {
		return err
	}
	if found, _ := filepath.Glob(filepath.Join(dir, "*.png")); len(found) == 0 && len(jobs) > 0 {
		// Enigma2 only searches folders that had a picture when it started.
		defer func() {
			a.mu.Lock()
			a.newPiconDir = status.Done > 0
			a.mu.Unlock()
		}()
	}
	if m.Dir != "" && m.Dir != dir {
		// The picon folder moved (e.g. a USB stick with picons appeared):
		// take ours out of the old one.
		for f := range m.Files {
			os.Remove(filepath.Join(m.Dir, f))
		}
		m.Files = map[string]string{}
	}
	m.Dir = dir

	var mu sync.Mutex
	want := map[string]bool{}
	for _, j := range jobs {
		want[j.file] = true
	}
	queue := make(chan piconJob)
	var wg sync.WaitGroup
	opts := a.fetchOptions(s, 30*time.Second)
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range queue {
				path := filepath.Join(dir, j.file)
				mu.Lock()
				have := m.Files[j.file] == j.url
				mu.Unlock()
				if _, err := os.Stat(path); err == nil && have && !force {
					mu.Lock()
					status.Done++
					mu.Unlock()
					continue
				}
				err := a.makePicon(ctx, opts, j.url, path)
				mu.Lock()
				if err != nil {
					status.Failed = append(status.Failed, fmt.Sprintf("%s: %v", j.name, err))
				} else {
					m.Files[j.file] = j.url
					status.Done++
				}
				mu.Unlock()
			}
		}()
	}
	for _, j := range jobs {
		select {
		case queue <- j:
		case <-ctx.Done():
		}
	}
	close(queue)
	wg.Wait()

	for f := range m.Files {
		if !want[f] {
			os.Remove(filepath.Join(dir, f))
			delete(m.Files, f)
		}
	}
	sort.Strings(status.Failed)
	if len(status.Failed) > 10 {
		status.Failed = append(status.Failed[:10], i18n.T("… and %d more", len(status.Failed)-10))
	}
	data, _ := json.MarshalIndent(m, "", "  ")
	return enigma.WriteFileAtomic(a.manifestPath(), data)
}

func (a *App) makePicon(ctx context.Context, opts fetch.Options, url, path string) error {
	rc, err := fetch.Open(ctx, opts, url)
	if err != nil {
		return err
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, 3<<20))
	if err != nil {
		return err
	}
	png, err := picon.Render(data)
	if err != nil {
		return err
	}
	return enigma.WriteFileAtomic(path, png)
}
