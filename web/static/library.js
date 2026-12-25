// What the catalog on the TV keeps: favorites and recently watched. Movies
// and series of the portals can be put on the favorites from here too, and
// started on the TV.

export function libraryUI({ h, api, icon, spinner, go, toast, fail, openModal, confirmDialog, emptyState, moreButton, kindName, state, t, tn }) {
  let list = 'favorites';
  let type = 'vod';
  let portal = '';

  const back = () => h('button', { class: 'icon-btn back', 'aria-label': t('All lists'), onclick: () => go('lists') }, icon('back'));

  // Everything but a series, which has episodes to choose from.
  function playButton(source, section, it) {
    if (it.missing) return '';
    if (it.kind === 'series') {
      return h('button', { class: 'btn btn-sm btn-ghost', type: 'button', 'aria-label': t('Episodes: {name}', { name: it.name }), onclick: () => episodes(source, section, it) },
        icon('list'), t('Episodes'));
    }
    const btn = h('button', { class: 'icon-btn', type: 'button', title: t('Play on TV'), 'aria-label': t('Play {name} on the TV', { name: it.name }) }, icon('play'));
    btn.addEventListener('click', async () => {
      btn.disabled = true;
      toast(t('Playing “{name}” on the TV…', { name: it.name }));
      try { await api.post('/api/tv/play', { source, key: it.key, id: it.id }); } catch (e) { fail(e); }
      btn.disabled = false;
    });
    return btn;
  }

  function episodes(source, section, series) {
    const all = async (parent) => {
      const items = [];
      for (let page = 1; page <= 20; page++) {
        const v = await api.get(`/api/catalog/${encodeURIComponent(source)}/items?type=${encodeURIComponent(section)}&parent=${encodeURIComponent(parent)}&page=${page}`);
        items.push(...v.items);
        if (!v.hasMore) break;
      }
      return items;
    };
    const content = h('div', {}, h('div', { class: 'loading' }, spinner()));
    const rows = h('div', {});
    let asked = 0;
    const season = async (key) => {
      const my = ++asked;
      rows.replaceChildren(h('div', { class: 'loading' }, spinner()));
      let el;
      try {
        const found = await all(key);
        el = found.length
          ? h('div', { class: 'list' }, found.map((it) => h('div', { class: 'row library-row' },
            h('div', { class: 'row-main' },
              h('div', { class: 'row-title' }, [it.number, it.name].filter(Boolean).join('. ')),
              it.duration && h('div', { class: 'row-sub' }, it.duration)),
            playButton(source, section, it))))
          : h('p', { class: 'hint' }, t('This season has no episodes.'));
      } catch (e) { el = h('div', { class: 'form-error' }, e.message); }
      if (my === asked) rows.replaceChildren(el);
    };
    const close = openModal(series.name, content, [h('button', { class: 'btn', onclick: () => close() }, t('Close'))]);
    all(series.key).then((seasons) => {
      if (!seasons.length) { content.replaceChildren(h('p', { class: 'hint' }, t('The portal sent no seasons for this series.'))); return; }
      const name = (s, i) => (!s.number && s.name) || t('Season {number}', { number: s.number || i + 1 });
      const pick = h('select', { 'aria-label': t('Season'), onchange: () => season(pick.value) },
        seasons.map((s, i) => h('option', { value: s.key }, name(s, i))));
      content.replaceChildren(h('div', { class: 'field' }, pick), rows);
      season(seasons[0].key);
    }).catch((e) => content.replaceChildren(h('div', { class: 'form-error' }, e.message)));
  }

  function entry(it, remove) {
    return h('div', { class: `row library-row ${it.missing ? 'missing' : ''}` },
      h('div', { class: 'row-main' },
        h('div', { class: 'row-title' }, it.name),
        h('div', { class: 'row-sub' }, [kindName(it.kind), it.year, it.missing && t('no longer offered by the provider')].filter(Boolean).join(' · '))),
      playButton(it.source, it.type || 'vod', it),
      h('button', { class: 'icon-btn danger', 'aria-label': t('Remove {name}', { name: it.name }), onclick: remove }, icon('x')));
  }

  // One part of a list: channels, or movies and series.
  function part(category, name, redraw) {
    const rows = h('div', { class: 'list' });
    const rest = h('div', {}, h('div', { class: 'loading' }, spinner()));
    let page = 0;
    const load = async () => {
      let v;
      try { v = await api.get(`/api/catalog/home/items?list=${list}&category=${category}&page=${page + 1}`); }
      catch (e) { rest.replaceChildren(h('div', { class: 'form-error' }, e.message)); return; }
      page++;
      for (const it of v.items) {
        rows.append(entry(it, async () => {
          try {
            await api.del(`/api/catalog/${list === 'recent' ? 'recent' : 'favorites'}?id=${encodeURIComponent(it.id)}`);
            redraw();
          } catch (e) { fail(e); }
        }));
      }
      rest.replaceChildren(v.hasMore ? moreButton(0, load) : '');
    };
    load();
    return h('div', { class: 'library-part' }, h('h2', {}, name), rows, rest);
  }

  // Favorite channels are one of the own lists, which has a page of its own.
  function favoriteChannels(name) {
    const b = state().bouquets.find((x) => !x.autoSource && x.name === name);
    return b && h('div', { class: 'card list-card library-card' },
      h('button', { class: 'list-open', onclick: () => go('lists', b.id) },
        icon('star'),
        h('div', { class: 'row-main' },
          h('div', { class: 'row-title' }, t('Channels: the list “{name}”', { name })),
          h('div', { class: 'row-sub' }, tn(b.count, '{n} channel', '{n} channels'))),
        icon('chevron')));
  }

  // A title of a portal, with a star that puts it on the TV's favorites.
  function title(source, section, it, redraw) {
    const star = h('button', { class: 'icon-btn star' });
    const paint = () => {
      star.className = `icon-btn star ${it.fav ? 'on' : ''}`;
      star.setAttribute('aria-label', it.fav ? t('Remove from favorites: {name}', { name: it.name }) : t('Add to favorites: {name}', { name: it.name }));
      star.setAttribute('aria-pressed', String(!!it.fav));
      star.replaceChildren(icon(it.fav ? 'starFill' : 'star'));
    };
    star.addEventListener('click', async () => {
      const id = `?source=${encodeURIComponent(source)}&key=${encodeURIComponent(it.key)}&id=${encodeURIComponent(it.id)}`;
      try {
        if (it.fav) await api.del(`/api/catalog/favorites${id}`);
        else await api.post('/api/catalog/favorites', { source, key: it.key, id: it.id });
        it.fav = !it.fav;
        paint();
        toast(it.fav ? t('On the TV under Favorites now') : t('Removed from the favorites'));
        redraw(true);
      } catch (e) { fail(e); }
    });
    paint();
    return h('div', { class: 'row library-row' },
      h('div', { class: 'row-main' },
        h('div', { class: 'row-title' }, it.name),
        h('div', { class: 'row-sub' }, [kindName(it.kind), it.year].filter(Boolean).join(' · '))),
      playButton(source, section, it), star);
  }

  // Finding a movie or series on a portal, by its title or in a category.
  function finder(sources, redraw) {
    if (!sources.some((s) => s.id === portal)) portal = sources[0].id;
    const results = h('div', { class: 'library-results' });
    let asked = 0;

    // The titles of a search or a category, page by page.
    const show = (path, nothing) => {
      const [source, section, my] = [portal, type, ++asked];
      const rows = h('div', { class: 'list' });
      const rest = h('div', {}, h('div', { class: 'loading' }, spinner()));
      results.replaceChildren(rest);
      let page = 0;
      const load = async () => {
        let v;
        try { v = await api.get(`/api/catalog/${encodeURIComponent(source)}/${path}&type=${section}&page=${page + 1}`); }
        catch (e) {
          if (my !== asked) return;
          if (page) throw e; // the button for more stays and says so
          rest.replaceChildren(h('div', { class: 'form-error' }, e.message));
          return;
        }
        if (my !== asked) return;
        page++;
        const items = v.items || [];
        rows.append(...items.map((it) => title(source, section, it, redraw)));
        if (rows.childElementCount) results.replaceChildren(rows, rest);
        rest.replaceChildren(v.hasMore ? moreButton(0, load) : rows.childElementCount ? '' : h('p', { class: 'hint' }, nothing(v)));
      };
      load();
    };

    const input = h('input', { type: 'search', placeholder: t('Movie or series title on the portal'), autocomplete: 'off', enterkeyhint: 'search', 'aria-label': t('Movie or series title on the portal') });
    const find = () => {
      const text = input.value.trim();
      if (text.length < 2) { asked++; results.replaceChildren(h('p', { class: 'hint' }, t('Type at least two letters.'))); input.focus(); return; }
      category.value = '';
      show(`search?q=${encodeURIComponent(text)}`, (v) => (v.scope === 'loaded'
        ? t('This portal cannot search by title: choose a category instead.')
        : t('Nothing found on the portal. Try part of the title.')));
    };
    input.addEventListener('keydown', (e) => { if (e.key === 'Enter') find(); });

    const category = h('select', { class: 'wide', hidden: true, 'aria-label': t('Category'), onchange: () => {
      if (!category.value) return;
      input.value = '';
      show(`items?category=${encodeURIComponent(category.value)}`, () => t('This category is empty for now'));
    } });
    const categories = async () => {
      const [source, section] = [portal, type];
      category.hidden = true;
      let all;
      try { all = await api.get(`/api/catalog/${encodeURIComponent(source)}/categories?type=${section}`); } catch (e) { return; }
      if (source !== portal || section !== type || !all.length) return;
      category.replaceChildren(h('option', { value: '' }, t('Or choose a category…')), ...all.map((c) => h('option', { value: c.id }, c.name)));
      category.hidden = false;
    };
    const changed = () => { asked++; results.replaceChildren(); categories(); };

    const kind = h('select', { 'aria-label': t('What to search for'), onchange: () => { type = kind.value; changed(); } },
      h('option', { value: 'vod', selected: type === 'vod' }, t('Movies')), h('option', { value: 'series', selected: type === 'series' }, t('Series')));
    const where = sources.length > 1 && h('select', { 'aria-label': t('Portal'), onchange: () => { portal = where.value; changed(); } },
      sources.map((s) => h('option', { value: s.id, selected: s.id === portal }, s.name)));
    categories();
    return h('div', { class: 'card section-card' },
      h('h2', {}, t('Find movies and series')),
      h('p', { class: 'hint' }, t('Search the portal, then play a title on the TV or tap its star: it is then in the BuketMatik catalog on the TV under Favorites.')),
      h('div', { class: 'tmdb-search' }, input, where, kind, h('button', { class: 'btn btn-primary', onclick: find }, icon('search'), t('Search')), category),
      results);
  }

  async function view() {
    const sources = (await api.get('/api/catalog/sources').catch(() => [])).filter((s) => (s.sections || []).includes('vod'));
    const tabs = h('div', { class: 'segmented', role: 'tablist' });
    const content = h('div', {});
    const redraw = async (quiet) => {
      if (quiet && list !== 'favorites') return;
      let home;
      try { home = await api.get('/api/catalog/home'); }
      catch (e) { content.replaceChildren(h('div', { class: 'form-error' }, e.message)); return; }
      tabs.replaceChildren(...[['favorites', t('Favorites')], ['recent', t('Recently watched')]].map(([value, label]) =>
        h('button', { type: 'button', role: 'tab', class: list === value ? 'on' : '', 'aria-selected': String(list === value), onclick: () => { list = value; redraw(); } }, label)));
      const favorites = list === 'favorites';
      const parts = home[list].filter((c) => c.count > 0 && !(favorites && c.id === 'itv'));
      const clear = async () => {
        if (!await confirmDialog(t('Clear “Recently watched”?'), t('The list is emptied on the TV too. Favorites stay.'), t('Clear'))) return;
        try { await api.del('/api/catalog/recent'); redraw(); } catch (e) { fail(e); }
      };
      content.replaceChildren((favorites && favoriteChannels(home.list)) || '', ...(parts.length
        ? [...parts.map((c) => part(c.id, `${c.name} (${c.count})`, redraw)),
          favorites ? '' : h('div', { class: 'actions' }, h('button', { class: 'btn btn-danger', onclick: clear }, icon('trash'), t('Clear the list')))]
        : [favorites
          ? emptyState(t('No movies or series yet'), sources.length ? t('Mark them with the star in the search below or on the TV.') : t('They come from Stalker portals.'))
          : emptyState(t('Nothing watched yet'), t('What is watched in the BuketMatik catalog on the TV appears here.'))]));
    };
    await redraw();
    return h('section', {},
      h('div', { class: 'view-head' }, back(), h('h1', {}, t('TV library'))),
      h('p', { class: 'hint' }, t('What the BuketMatik catalog on the TV shows under Favorites and Recent.')),
      tabs, content,
      sources.length > 0 && finder(sources, redraw));
  }

  return { view };
}
