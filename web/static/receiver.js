// Existing Enigma2 bouquets stay outside BuketMatik playlist state. Keep a
// draft per file so polling/navigation cannot silently discard an edit.

// English stand-ins for app.js's t()/tn(), used when none are passed in
// (e.g. by tests): only fill the {name} placeholders.
const fill = (text, vars) => (vars ? text.replace(/\{(\w+)\}/g, (m, k) => (k in vars ? String(vars[k]) : m)) : text);
const english = (text, vars) => fill(text, vars);
const englishN = (n, one, other, vars) => fill(n === 1 ? one : other, { n, ...vars });

export function receiverUI({ h, api, icon, grip, makeSortable, go, render, toast, fail, promptDialog, confirmDialog, emptyState, t = english, tn = englishN }) {
  const drafts = new Map();
  const views = new Map();
  const entries = (n) => tn(n, '{n} entry', '{n} entries');
  const path = (id) => `/api/receiver-bouquets/${encodeURIComponent(id)}`;
  const changed = (d) => d.name !== d.saved.name || JSON.stringify(d.channels.map((c) => c.id)) !== JSON.stringify((d.saved.channels || []).map((c) => c.id));
  const draft = (b, warning = '') => ({ saved: b, name: b.name, channels: [...(b.channels || [])], warning, busy: false });
  // Set when a list action changed files but Enigma2 did not re-read them.
  let listWarning = '';
  window.addEventListener('beforeunload', (event) => {
    if ([...drafts.values()].some(changed)) { event.preventDefault(); event.returnValue = ''; }
  });

  const confirmRemove = (b) => {
    const d = drafts.get(b.id);
    return confirmDialog(t('Delete the bouquet from the receiver?'), b.error
      ? t('The bouquet file for “{name}” cannot be read. If it is gone from the receiver, its entry is removed from the bouquet list.', { name: b.name })
      : t('The bouquet “{name}” ({entries}) will disappear from the TV. If a provider plugin created it, that plugin may bring it back on its next update.', { name: b.name, entries: entries(b.count) })
        + (d && changed(d) ? ` ${t('The unsaved draft will be lost too.')}` : ''));
  };
  // Resolves to true once the bouquet is gone from the receiver.
  const remove = async (b) => {
    try {
      const result = await api.del(`${path(b.id)}?revision=${encodeURIComponent(b.revision || '')}`);
      drafts.delete(b.id);
      views.delete(b.id);
      listWarning = result.warning || '';
      toast(listWarning ? t('Deleted. The TV refresh needs to be retried.') : t('Bouquet “{name}” deleted', { name: b.name }));
      return true;
    } catch (e) { fail(e); return false; }
  };
  const rename = async (b) => {
    const name = await promptDialog(t('Rename bouquet'), t('New name'), b.name);
    if (!name || name === b.name) return;
    try {
      const result = await api.post(`${path(b.id)}/rename`, { revision: b.revision, name });
      // Renaming keeps entry ids, so a draft of the same revision stays valid.
      const d = drafts.get(b.id);
      if (d && d.saved.revision === b.revision) { d.saved = result.bouquet; d.name = result.bouquet.name; }
      listWarning = result.warning || '';
      toast(listWarning ? t('Renamed. The TV refresh needs to be retried.') : t('Bouquet renamed'));
    } catch (e) { fail(e); }
    render();
  };

  async function list() {
    let bouquets;
    try { bouquets = await api.get('/api/receiver-bouquets'); }
    catch (e) { return h('div', { class: 'warn-box' }, t('Could not read the receiver bouquets: {error}', { error: e.message })); }
    const retry = h('button', { class: 'btn', onclick: async () => {
      retry.disabled = true;
      try { await api.post('/api/receiver-bouquets/reload'); listWarning = ''; toast(t('Lists updated on the TV')); }
      catch (e) { fail(e); }
      render();
    } }, t('Retry TV refresh'));
    return h('div', { class: 'receiver-section' },
      h('h2', {}, t('Receiver bouquets')),
      h('p', { class: 'hint' }, t('Existing lists from OpenWebif and other plugins. Open a bouquet to edit it or to make your own copy.')),
      listWarning && h('div', { class: 'warn-box' }, h('span', {}, listWarning), retry),
      bouquets.length ? h('div', { class: 'cards' }, bouquets.map((b) =>
        h('div', { class: 'card list-card' },
          h('button', { class: 'list-open', disabled: !!b.error, onclick: () => go('lists', 'receiver', b.id) },
            h('div', { class: 'row-main' },
              h('div', { class: 'row-title' }, b.name),
              h('div', { class: 'row-sub' }, b.error || `${entries(b.count)}${drafts.has(b.id) && changed(drafts.get(b.id)) ? ` · ${t('unsaved draft')}` : ''}`)), icon('chevron')),
          !b.error && h('button', { class: 'icon-btn', 'aria-label': t('Rename {name}', { name: b.name }), onclick: () => rename(b) }, icon('edit')),
          h('button', { class: 'icon-btn danger', 'aria-label': t('Delete {name}', { name: b.name }), onclick: async () => {
            if (!await confirmRemove(b)) return;
            await remove(b);
            render();
          } }, icon('trash')))))
        : h('p', { class: 'hint' }, t('There are no other TV bouquets on the receiver yet.')));
  }

  async function detail(id) {
    if (!drafts.has(id)) drafts.set(id, draft(await api.get(path(id))));
    const d = drafts.get(id);
    const redraw = () => { if (views.has(id)) views.get(id)(); };
    const section = h('section', { class: 'receiver-editor' });
    const reloadDraft = async () => {
      if (d.busy) return;
      if (changed(d) && !await confirmDialog(t('Discard the draft?'), t('The changes in this tab have not been saved to the TV yet.'), t('Discard'))) return;
      d.busy = true; redraw();
      try { Object.assign(d, draft(await api.get(path(id)), d.warning)); }
      catch (e) { fail(e); }
      finally { d.busy = false; redraw(); }
    };
    const run = async (action, message) => {
      if (d.busy) return;
      d.busy = true; redraw();
      try {
        const result = await action();
        // Save succeeded even when OpenWebif could not reload. Keep that
        // distinction visible; retry only the reload, never the mutation.
        let b = result.bouquet;
        try { b = await api.get(path(b.id)); } catch { /* use saved response */ }
        const next = draft(b, result.warning || '');
        if (b.id === id) Object.assign(d, next);
        else drafts.set(b.id, next);
        toast(result.warning ? t('Saved. The TV refresh needs to be retried.') : message);
        if (b.id !== id) { d.busy = false; go('lists', 'receiver', b.id); }
      } catch (e) { fail(e); }
      finally { d.busy = false; redraw(); }
    };
    const save = () => run(() => api.put(path(id), { revision: d.saved.revision, name: d.name, order: d.channels.map((c) => c.id) }), t('Bouquet saved on the TV'));
    const copy = async () => {
      if (d.busy || changed(d)) return;
      const name = await promptDialog(t('Make a copy'), t('Name of the separate bouquet'), t('{name} (copy)', { name: d.saved.name }), t('Create on TV'));
      if (name) await run(() => api.post(`${path(id)}/copy`, { revision: d.saved.revision, name }), t('Copy created on the TV'));
    };
    const removeBouquet = async () => {
      if (d.busy || !await confirmRemove(d.saved)) return;
      d.busy = true; redraw();
      if (await remove(d.saved)) { go('lists'); return; }
      d.busy = false; redraw();
    };
    const undo = async () => {
      if (d.busy || changed(d)) return;
      if (await confirmDialog(t('Undo the last save?'), t('The previous version of this bouquet will be restored on the TV. Other bouquets stay unchanged.'), t('Restore'))) {
        await run(() => api.post(`${path(id)}/undo`, { revision: d.saved.revision }), t('Previous version restored'));
      }
    };
    const draw = () => {
      const dirty = changed(d);
      const saveBtn = h('button', { class: 'btn btn-good', disabled: d.busy || !dirty, onclick: save }, icon('send'), d.busy ? t('Saving…') : t('Save to TV'));
      const status = h('span', { class: 'hint' }, dirty ? t('The draft has unsaved changes') : t('All changes saved'));
      const copyBtn = h('button', { class: 'btn', disabled: d.busy || dirty, onclick: copy }, icon('plus'), t('Make a copy'));
      const undoBtn = h('button', { class: 'btn', disabled: d.busy || dirty || !d.saved.canUndo, onclick: undo }, icon('back'), t('Undo last save'));
      const nameInput = h('input', { id: 'receiver-name', type: 'text', value: d.name, maxlength: 512, disabled: d.busy, oninput: (e) => {
        d.name = e.target.value;
        const dirty = changed(d);
        saveBtn.disabled = d.busy || !dirty;
        copyBtn.disabled = d.busy || dirty;
        undoBtn.disabled = d.busy || dirty || !d.saved.canUndo;
        status.textContent = dirty ? t('The draft has unsaved changes') : t('All changes saved');
      } });
      const rows = h('div', { class: 'list', inert: d.busy }, d.channels.map((c) =>
        h('div', { class: 'row sortable-item', 'data-id': c.id }, grip(),
          h('div', { class: 'row-main' }, h('div', { class: 'row-title' }, c.name),
            c.kind !== 'channel' && h('div', { class: 'row-sub' }, c.kind === 'marker' ? t('Separator') : t('Nested bouquet'))),
          h('button', { class: 'icon-btn danger', disabled: d.busy, 'aria-label': t('Remove {name}', { name: c.name }), onclick: () => {
            d.channels = d.channels.filter((x) => x.id !== c.id); redraw();
          } }, icon('x')))));
      makeSortable(rows, (ids) => {
        if (!d.busy) {
          const byID = new Map(d.channels.map((c) => [c.id, c]));
          d.channels = ids.map((key) => byID.get(key));
        }
        redraw();
      });
      section.replaceChildren(
        h('div', { class: 'view-head' },
          h('button', { class: 'icon-btn back', 'aria-label': t('All lists'), onclick: () => go('lists') }, icon('back')),
          h('h1', {}, d.saved.name),
          h('button', { class: 'icon-btn danger', disabled: d.busy, 'aria-label': t('Delete bouquet'), onclick: removeBouquet }, icon('trash'))),
        h('p', { class: 'hint' }, t('A receiver bouquet. Another plugin may replace it when it updates; make a copy if you want to keep your own list.')),
        h('div', { class: 'card' },
          h('label', { for: 'receiver-name', class: 'field' }, h('span', {}, t('Bouquet name')), nameInput),
          h('div', { class: 'actions' }, copyBtn, undoBtn),
          dirty && h('p', { class: 'hint' }, t('To copy or undo, first save or discard the draft.'))),
        d.warning ? h('div', { class: 'warn-box' }, h('span', {}, d.warning),
          h('button', { class: 'btn', disabled: d.busy, onclick: async () => {
            d.busy = true; redraw();
            try { await api.post('/api/receiver-bouquets/reload'); d.warning = ''; toast(t('Lists updated on the TV')); }
            catch (e) { fail(e); }
            finally { d.busy = false; redraw(); }
          } }, t('Retry TV refresh'))) : h('span'),
        h('div', { class: 'receiver-save actions' }, saveBtn,
          h('button', { class: 'btn', disabled: d.busy, onclick: reloadDraft }, icon('refresh'), dirty ? t('Discard draft') : t('Reload from receiver')), status),
        h('p', { class: 'hint' }, `${entries(d.channels.length)}. ${t('Drag ⋮⋮ to change the order; × removes an entry from the draft.')}`),
        d.channels.length ? rows : emptyState(t('The bouquet is empty'), t('After saving, it will have no channels left.')));
    };
    views.set(id, draw);
    redraw();
    return section;
  }
  return { list, detail };
}
