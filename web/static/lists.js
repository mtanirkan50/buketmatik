// "My lists": the lists BuketMatik sends to the TV, own ones and automatic
// ones. The receiver's other bouquets are in receiver.js.

const PAGE = 200; // rows drawn at once: a list can have thousands

export function listsUI({ h, api, icon, grip, makeSortable, go, render, toast, fail, promptDialog, confirmDialog, openModal, emptyState, moreButton,
  logo, channelActions, setTarget, editSource, refreshState, receiver, state, keyOf, refOf, language, t, tn }) {
  const count = (n) => tn(n, '{n} channel', '{n} channels');
  const find = (id) => state().bouquets.find((b) => b.id === id);
  const update = () => refreshState().catch(() => {});

  // ---- making, renaming, deleting ----

  async function create() {
    const name = await promptDialog(t('New list'), t('Name of the list on the TV'), '', t('Create'));
    if (!name) return null;
    try {
      const b = await api.post('/api/bouquets', { name, channels: [] });
      await refreshState(false);
      toast(t('List “{name}” created', { name }));
      return find(b.id) || null;
    } catch (e) { fail(e); return null; }
  }

  async function rename(b) {
    const name = await promptDialog(t('Rename list'), t('New name'), b.name);
    if (!name || name === b.name) return;
    try { await api.put(`/api/bouquets/${b.id}`, { name }); await refreshState(); } catch (e) { fail(e); }
  }

  // Resolves to true once the list is deleted.
  async function remove(b) {
    if (!await confirmDialog(t('Delete list?'), t('The list “{name}” disappears from the TV after the next send. The channels stay in the playlist.', { name: b.name }))) return false;
    try { await api.del(`/api/bouquets/${b.id}`); await refreshState(false); return true; } catch (e) { fail(e); return false; }
  }

  async function copy(b) {
    const name = await promptDialog(t('Make my own copy'), t('Name of the list on the TV'), t('{name} (copy)', { name: b.name }), t('Create'));
    if (!name) return;
    try {
      const made = await api.post('/api/bouquets', { name, from: b.id });
      await refreshState(false);
      toast(t('List “{name}” created', { name }));
      go('lists', made.id);
    } catch (e) { fail(e); }
  }

  // Asks for one of the own lists or makes a new one.
  async function pick(title, except) {
    const answer = await new Promise((resolve) => {
      let chosen = null;
      const row = (value, name, sub) => h('button', { class: 'row row-button', type: 'button', onclick: () => { chosen = value; close(); } },
        h('div', { class: 'row-main' }, h('div', { class: 'row-title' }, name), sub && h('div', { class: 'row-sub' }, sub)), icon(sub ? 'chevron' : 'plus'));
      const close = openModal(title, h('div', { class: 'list' },
        state().bouquets.filter((b) => !b.autoSource && b.id !== except).map((b) => row(b, b.name, count(b.count))),
        row('new', t('New list'))), null, () => resolve(chosen));
    });
    return answer === 'new' ? create() : answer;
  }

  // ---- all lists ----

  function card(b) {
    const auto = !!b.autoSource;
    const missing = b.channels.filter((c) => c.missing).length;
    return h('div', { class: 'card list-card sortable-item', 'data-id': b.id },
      grip(),
      h('button', { class: 'list-open', onclick: () => go('lists', b.id) },
        h('div', { class: 'row-main' },
          h('div', { class: 'row-title' }, b.name, auto && h('span', { class: 'badge' }, t('Automatic'))),
          h('div', { class: 'row-sub' }, b.count ? count(b.count) : t('empty, not shown on the TV'),
            missing ? ` · ${t('{n} unavailable', { n: missing })}` : '')),
        icon('chevron')),
      !auto && h('button', { class: 'icon-btn', 'aria-label': t('Rename {name}', { name: b.name }), onclick: () => rename(b) }, icon('edit')),
      !auto && h('button', { class: 'icon-btn danger', 'aria-label': t('Delete {name}', { name: b.name }), onclick: async () => { if (await remove(b)) render(); } }, icon('trash')));
  }

  async function overview() {
    selection = { id: '', keys: new Set() };
    const native = await receiver.list();
    const lists = state().bouquets;
    const cards = h('div', { class: 'cards' }, lists.map(card));
    makeSortable(cards, async (ids) => {
      try { await api.put('/api/bouquet-order', { ids }); } catch (e) { fail(e); }
      await update();
    });
    const make = async () => { const b = await create(); if (b) go('lists', b.id); };
    return h('section', {},
      h('div', { class: 'view-head' }, h('h1', {}, t('My lists')),
        h('div', { class: 'actions' },
          h('button', { class: 'btn', onclick: () => native.scrollIntoView({ behavior: 'smooth', block: 'start' }) }, icon('tv'), t('Receiver bouquets')),
          h('button', { class: 'btn', onclick: make }, icon('plus'), t('New list')))),
      h('h2', {}, 'BuketMatik'),
      h('p', { class: 'hint' }, t('Lists built from your playlists. After making changes, tap “Send to TV”.'), ' ', t('Drag ⋮⋮ to change the order.')),
      lists.length ? cards : emptyState(t('No lists yet'), t('Create your first list, for example “Favorites”.')),
      h('div', { class: 'card list-card library-card' },
        h('button', { class: 'list-open', onclick: () => go('lists', 'library') },
          icon('star'),
          h('div', { class: 'row-main' },
            h('div', { class: 'row-title' }, t('TV library')),
            h('div', { class: 'row-sub' }, t('Favorites and recently watched: movies, series and channels'))),
          icon('chevron'))),
      native);
  }

  // ---- one list ----

  let drawn = ''; // what the list on the screen was drawn from
  // Rows ticked in the list whose rows can be ticked right now.
  let selection = { id: '', keys: new Set() };
  // How far that list was unfolded: drawn again, it stays so.
  let unfolded = { id: '', rows: PAGE };

  // Whether the list on the screen has changed since it was drawn; the pages
  // "library" and "receiver" look after themselves.
  const outdated = (id) => id !== 'library' && id !== 'receiver' && JSON.stringify(find(id)) !== drawn;

  function detail(id) {
    const b = find(id);
    if (!b) {
      return emptyState(t('List not found'), t('It may have been deleted.'), h('button', { class: 'btn', onclick: () => go('lists') }, t('Back to lists')));
    }
    drawn = JSON.stringify(b);
    return b.autoSource ? automatic(b) : own(b);
  }

  const title = (c) => h('div', { class: 'row-main' }, h('div', { class: 'row-title' }, c.name),
    c.missing && h('div', { class: 'row-sub' }, t('Not in the playlist, will not reach the TV')));
  const back = () => h('button', { class: 'icon-btn back', 'aria-label': t('All lists'), onclick: () => go('lists') }, icon('back'));

  // The provider's own list: it can be watched and copied, not changed.
  function automatic(b) {
    const src = state().sources.find((s) => s.id === b.autoSource);
    const rows = h('div', { class: 'list' });
    const rest = h('div', {}, h('div', { class: 'loading' }, t('Loading channels…')));
    const load = async () => {
      try {
        const page = await api.get(`/api/bouquets/${b.id}/channels?offset=${rows.children.length}&limit=${PAGE}`);
        for (const c of page.items) rows.append(h('div', { class: `row channel-row ${c.missing ? 'missing' : ''}` }, logo(c), title(c), channelActions(c, false)));
        const left = page.total - rows.children.length;
        rest.replaceChildren(left > 0 && page.items.length ? moreButton(left, load) : '');
      } catch (e) { rest.replaceChildren(h('div', { class: 'form-error' }, e.message)); }
    };
    load();
    return h('section', {},
      h('div', { class: 'view-head' }, back(), h('h1', {}, b.name), h('span', { class: 'badge' }, t('Automatic'))),
      h('p', { class: 'hint' }, `${count(b.count)}. ${t('Kept up to date automatically from “{source}”. To change the channels, make your own copy.', { source: src ? src.name : '' })}`),
      h('div', { class: 'group-actions' },
        h('button', { class: 'btn btn-sm', onclick: () => copy(b) }, icon('copy'), t('Make my own copy')),
        src && h('button', { class: 'btn btn-sm', onclick: () => editSource(src) }, icon('sliders'), t('Choose which lists are made'))),
      rows, rest);
  }

  function own(b) {
    const selecting = selection.id === b.id;
    if (!selecting) selection = { id: '', keys: new Set() };
    const { keys } = selection;
    const chosen = () => b.channels.filter((c) => keys.has(keyOf(c)));
    const change = async (fn, done) => {
      try { await api.editBouquet(b.id, fn); if (done) toast(done); } catch (e) { fail(e); }
      await update();
    };

    const list = h('div', { class: 'list' });
    const rest = h('div', {});
    const row = (c) => {
      const key = keyOf(c);
      if (!selecting) {
        return h('div', { class: `row channel-row sortable-item ${c.missing ? 'missing' : ''}`, 'data-id': key },
          grip(), logo(c), title(c), channelActions(c, async () => {
            try { await api.post(`/api/bouquets/${b.id}/channels`, { remove: [refOf(c)] }); await refreshState(); } catch (e) { fail(e); }
          }));
      }
      const box = h('input', { type: 'checkbox', checked: keys.has(key), onchange: () => { keys[box.checked ? 'add' : 'delete'](key); paintBar(); } });
      return h('label', { class: `row select-row ${c.missing ? 'missing' : ''}` }, box, logo(c), title(c));
    };
    const draw = (upTo) => {
      for (const c of b.channels.slice(list.children.length, upTo)) list.append(row(c));
      unfolded = { id: b.id, rows: Math.max(PAGE, upTo) };
      const left = b.channels.length - list.children.length;
      rest.replaceChildren(left > 0 ? moreButton(left, () => draw(upTo + PAGE)) : '');
    };
    if (!selecting) makeSortable(list, async (ids) => {
      try { await api.reorderBouquet(b.id, ids); } catch (e) { fail(e); }
      await update();
    });

    // ---- the bar over ticked rows ----
    const toggle = () => { selection = selecting ? { id: '', keys: new Set() } : { id: b.id, keys: new Set() }; render(); };
    const transfer = async (move) => {
      const refs = chosen().map(refOf);
      const to = await pick(move ? t('Move to list') : t('Copy to list'), b.id);
      if (!to) return;
      try {
        await api.post(`/api/bouquets/${to.id}/channels`, { add: refs });
        if (move) { await api.post(`/api/bouquets/${b.id}/channels`, { remove: refs }); keys.clear(); }
        toast(move ? t('Moved to “{name}”', { name: to.name }) : t('Copied to “{name}”', { name: to.name }));
      } catch (e) { fail(e); }
      await update();
    };
    const drop = async () => {
      const refs = chosen().map(refOf);
      if (!await confirmDialog(t('Remove from the list?'), tn(refs.length, '{n} channel is taken off “{name}”. It stays in the playlist.', '{n} channels are taken off “{name}”. They stay in the playlist.', { name: b.name }), t('Remove'))) return;
      try { await api.post(`/api/bouquets/${b.id}/channels`, { remove: refs }); keys.clear(); } catch (e) { fail(e); }
      await update();
    };
    const split = (all) => [all.filter((c) => keys.has(keyOf(c))), all.filter((c) => !keys.has(keyOf(c)))];
    const bar = h('div', { class: 'select-bar' });
    const paintBar = () => {
      const n = chosen().length;
      const tool = (name, label, onclick, kind = '') => h('button', { class: `btn btn-sm ${kind}`, disabled: !n, onclick }, icon(name), label);
      bar.replaceChildren(
        h('div', { class: 'select-head' },
          h('strong', { role: 'status' }, t('{n} selected', { n })),
          h('button', { class: 'btn btn-sm', onclick: () => {
            const all = n < b.channels.length;
            keys.clear();
            if (all) for (const c of b.channels) keys.add(keyOf(c));
            for (const box of list.querySelectorAll('input')) box.checked = all;
            paintBar();
          } }, n < b.channels.length ? t('Select all') : t('Select none')),
          h('button', { class: 'btn btn-sm btn-primary', onclick: toggle }, t('Done'))),
        h('div', { class: 'select-tools' },
          tool('top', t('To the top'), () => change((all) => { const [a, z] = split(all); return [...a, ...z]; })),
          tool('bottom', t('To the bottom'), () => change((all) => { const [a, z] = split(all); return [...z, ...a]; })),
          tool('send', t('Move…'), () => transfer(true)),
          tool('copy', t('Copy…'), () => transfer(false)),
          tool('trash', t('Remove'), drop, 'btn-danger')));
    };

    const sort = () => {
      const byName = () => {
        close();
        change((all) => all.sort((x, y) => x.name.localeCompare(y.name, language(), { numeric: true, sensitivity: 'base' })), t('Sorted by name'));
      };
      const asInPlaylist = async () => {
        close();
        try { await api.post(`/api/bouquets/${b.id}/sort`, { by: 'playlist' }); toast(t('Sorted as in the playlist')); } catch (e) { fail(e); }
        await update();
      };
      const choice = (label, onclick) => h('button', { class: 'row row-button', type: 'button', onclick }, h('div', { class: 'row-main' }, h('div', { class: 'row-title' }, label)), icon('chevron'));
      const close = openModal(t('Sort the list'), h('div', { class: 'list' },
        choice(t('By name, A to Z'), byName), choice(t('As in the playlist'), asInPlaylist)));
    };

    const add = () => { setTarget(b.id); go('channels'); };
    draw(unfolded.id === b.id ? unfolded.rows : PAGE);
    if (selecting) paintBar();
    return h('section', {},
      h('div', { class: 'view-head' }, back(), h('h1', {}, b.name),
        h('button', { class: 'icon-btn', 'aria-label': t('Rename'), onclick: () => rename(b) }, icon('edit')),
        h('button', { class: 'icon-btn danger', 'aria-label': t('Delete list'), onclick: async () => { if (await remove(b)) go('lists'); } }, icon('trash'))),
      b.channels.length
        ? [h('p', { class: 'hint' }, `${count(b.channels.length)}. ${selecting ? t('Tick the channels you want to move, copy or remove.') : t('Drag ⋮⋮ to change the order.')}`),
          selecting ? bar : h('div', { class: 'group-actions list-tools' },
            h('button', { class: 'btn btn-sm', onclick: toggle }, icon('check'), t('Select')),
            h('button', { class: 'btn btn-sm', onclick: sort }, icon('sort'), t('Sort')),
            h('button', { class: 'btn btn-sm', onclick: () => copy(b) }, icon('copy'), t('Copy'))),
          list, rest,
          h('div', { class: 'actions' }, h('button', { class: 'btn', onclick: add }, icon('plus'), t('Add channels')))]
        : emptyState(t('This list is empty'), t('Open Channels and tap the star next to the ones you want in this list.'),
          h('button', { class: 'btn btn-primary btn-lg', onclick: add }, icon('plus'), t('Choose channels'))));
  }

  return { overview, detail, create, outdated };
}
