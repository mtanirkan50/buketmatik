package app

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"buketmatik/internal/i18n"
)

func (a *App) CreateBouquet(name string, refs []ChannelRef) (*Bouquet, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, i18n.Error("Give the list a name")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	b := &Bouquet{ID: newID(), Name: name}
	b.Channels = a.addRefs(nil, refs, nil)
	a.st.Bouquets = append(a.st.Bouquets, b)
	a.touch()
	cp := *b
	return &cp, a.save()
}

// GroupRefs are the channels of a playlist's group in the provider's order.
// A group can have thousands: the page names it instead of sending them.
func (a *App) GroupRefs(source, group string) []ChannelRef {
	var refs []ChannelRef
	for _, c := range a.Channels(source, group, "", 0, 0).Items {
		refs = append(refs, ChannelRef{Source: c.Source, ID: c.ID, Name: c.Name})
	}
	return refs
}

// ListRefs are the channels of a list, for a copy of it.
func (a *App) ListRefs(id string) ([]ChannelRef, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	b := a.bouquet(id)
	if b == nil {
		return nil, ErrNotFound
	}
	return append([]ChannelRef(nil), b.Channels...), nil
}

// SortBouquet puts the channels of a list in the order of their playlists;
// the ones that are gone from them come last.
func (a *App) SortBouquet(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	b := a.bouquet(id)
	if b == nil {
		return ErrNotFound
	}
	place := make(map[string]int, len(b.Channels))
	for _, r := range b.Channels {
		place[r.key()] = math.MaxInt
	}
	n := 0
	for _, s := range a.st.Sources {
		for _, c := range a.channels[s.ID] {
			if key := s.ID + "/" + c.ID; place[key] != 0 {
				n++
				place[key] = n
			}
		}
	}
	b.Channels = slices.Clone(b.Channels)
	slices.SortStableFunc(b.Channels, func(x, y ChannelRef) int { return cmp.Compare(place[x.key()], place[y.key()]) })
	a.touch()
	return a.save()
}

type BouquetPatch struct {
	Name     *string       `json:"name"`
	Channels *[]ChannelRef `json:"channels"`
}

func (a *App) UpdateBouquet(id string, p BouquetPatch) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	b := a.bouquet(id)
	if b == nil {
		return ErrNotFound
	}
	if p.Name != nil {
		name := strings.TrimSpace(*p.Name)
		if name == "" {
			return i18n.Error("The name cannot be empty")
		}
		b.Name = name
	}
	if p.Channels != nil {
		// Refs whose channel vanished from the playlist may stay (they come
		// back if the provider restores the channel) but only if they were
		// already in this bouquet.
		prev := map[string]ChannelRef{}
		for _, r := range b.Channels {
			prev[r.key()] = r
		}
		b.Channels = a.addRefs(nil, *p.Channels, prev)
	}
	a.touch()
	return a.save()
}

// ModifyBouquet adds and removes channels without the client having to send
// (and race on) the full list.
func (a *App) ModifyBouquet(id string, add, remove []ChannelRef) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	b := a.bouquet(id)
	if b == nil {
		return ErrNotFound
	}
	drop := map[string]bool{}
	for _, r := range remove {
		drop[r.key()] = true
	}
	kept := make([]ChannelRef, 0, len(b.Channels))
	for _, r := range b.Channels {
		if !drop[r.key()] {
			kept = append(kept, r)
		}
	}
	b.Channels = a.addRefs(kept, add, nil)
	a.touch()
	return a.save()
}

// addRefs appends refs to list, skipping duplicates and unknown channels and
// filling names from the channel cache. Refs found in keep are accepted even
// when their channel is currently missing.
func (a *App) addRefs(list, refs []ChannelRef, keep map[string]ChannelRef) []ChannelRef {
	seen := map[string]bool{}
	for _, r := range list {
		seen[r.key()] = true
	}
	if list == nil {
		list = []ChannelRef{}
	}
	for _, r := range refs {
		if r.Source == "" || r.ID == "" || seen[r.key()] {
			continue
		}
		if ch := a.channel(r.Source, r.ID); ch != nil {
			r.Name = ch.Name
		} else if old, ok := keep[r.key()]; ok {
			r.Name = old.Name
		} else {
			continue
		}
		seen[r.key()] = true
		list = append(list, r)
	}
	return list
}

func (a *App) DeleteBouquet(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	kept := a.st.Bouquets[:0]
	found := false
	for _, b := range a.st.Bouquets {
		if b.ID == id {
			found = true
			continue
		}
		kept = append(kept, b)
	}
	if !found {
		return ErrNotFound
	}
	a.st.Bouquets = kept
	a.touch()
	return a.save()
}

func (a *App) ReorderBouquets(ids []string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	pos := map[string]int{}
	for i, id := range ids {
		pos[id] = i
	}
	ordered := make([]*Bouquet, 0, len(a.st.Bouquets))
	var rest []*Bouquet
	for _, id := range ids {
		if b := a.bouquet(id); b != nil {
			ordered = append(ordered, b)
		}
	}
	for _, b := range a.st.Bouquets {
		if _, ok := pos[b.ID]; !ok {
			rest = append(rest, b)
		}
	}
	a.st.Bouquets = append(ordered, rest...)
	a.touch()
	return a.save()
}

func (a *App) UpdateSettings(s Settings) error {
	s.normalize()
	s.WebifURL = strings.TrimRight(strings.TrimSpace(s.WebifURL), "/")
	a.mu.Lock()
	prev := a.st.Settings
	defer func() {
		a.mu.Unlock()
		if prev.KeepCopy != s.KeepCopy {
			a.copyWanted(s.KeepCopy)
		}
	}()
	a.st.Settings = s
	if prev.Picons != s.Picons || prev.PiconDir != s.PiconDir {
		go a.SyncPicons(a.bg, false)
	}
	// These change what ends up in the bouquet files.
	if prev.ServiceType != s.ServiceType || prev.BouquetsOnTop != s.BouquetsOnTop {
		a.touch()
	}
	return a.save()
}
