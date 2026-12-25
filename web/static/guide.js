// Which channels of the lists have a programme guide, and choosing one by
// hand where the playlist names it differently than the guide does.

const PAGE = 100;

export function guideUI({ h, api, icon, spinner, go, toast, fail, openModal, emptyState, moreButton, programme, t }) {
  let filter = 'unmatched';
  let query = '';

  function guideText(c) {
    if (c.portal) return c.guide ? t('Guide from the portal') : t('The portal sent no programmes for this channel yet');
    if (c.byHand) return t('Chosen by hand: {id}', { id: c.tvgId });
    if (c.guide) return t('Guide: {id}', { id: c.guide });
    if (c.noGuide) return t('The playlist “{name}” has no guide link', { name: c.sourceName });
    return c.tvgId ? t('The guide has no channel “{id}”', { id: c.tvgId }) : t('No guide channel with this name');
  }

  // Resolves to true when another guide was chosen.
  function choose(c) {
    return new Promise((resolve) => {
      let changed = false;
      const save = async (guide) => {
        try {
          await api.put('/api/epg/match', { source: c.source, id: c.id, guide });
          c.byHand = !!guide;
          c.tvgId = guide || '';
          changed = true;
          close();
          toast(t('Saved. The guide is read again in one or two minutes.'));
        } catch (e) { fail(e); }
      };
      const results = h('div', {});
      const input = h('input', { type: 'search', value: c.name, autocomplete: 'off', enterkeyhint: 'search', 'aria-label': t('Search the guide') });
      let asked = 0;
      const search = async () => {
        const my = ++asked;
        results.replaceChildren(h('div', { class: 'loading' }, spinner()));
        let el;
        try {
          const found = await api.get(`/api/epg/ids?q=${encodeURIComponent(input.value.trim())}`);
          el = found.items.length
            ? h('div', { class: 'list' }, found.items.map((g) => h('button', { class: 'row row-button', type: 'button', onclick: () => save(g.id) },
              h('div', { class: 'row-main' }, h('div', { class: 'row-title' }, g.name || g.id), h('div', { class: 'row-sub' }, g.id)), icon('chevron'))))
            : h('p', { class: 'hint' }, t('The guide has no such channel. Try a part of the name.'));
        } catch (e) { el = h('div', { class: 'form-error' }, e.message); }
        if (my === asked) results.replaceChildren(el);
      };
      let timer;
      input.addEventListener('input', () => { clearTimeout(timer); timer = setTimeout(search, 300); });
      const close = openModal(t('Guide for “{name}”', { name: c.name }), h('div', {},
        h('div', { class: 'search field' }, icon('search'), input), results), [
        c.byHand && h('button', { class: 'btn', onclick: () => save('') }, icon('refresh'), t('Back to automatic')),
        h('button', { class: 'btn', onclick: () => close() }, t('Cancel')),
      ], () => resolve(changed));
      search();
    });
  }

  function row(c) {
    const sub = h('div', { class: 'row-sub' });
    const paint = () => sub.replaceChildren(guideText(c));
    paint();
    return h('div', { class: 'row guide-row' },
      h('div', { class: 'row-main' }, h('div', { class: 'row-title' }, c.name), sub),
      c.guide && h('button', { class: 'icon-btn', title: t('Programme'), 'aria-label': t('Programme: {name}', { name: c.name }), onclick: () => programme(c) }, icon('clock')),
      !c.portal && h('button', { class: 'btn btn-sm', 'aria-label': t('Choose a guide for {name}', { name: c.name }),
        onclick: async () => { if (await choose(c)) paint(); } }, t('Choose')));
  }

  async function view() {
    const tabs = h('div', { class: 'segmented three', role: 'tablist' });
    const content = h('div', {});
    let asked = 0;
    const load = async (list) => {
      const my = ++asked;
      const offset = list ? list.children.length : 0;
      let page;
      try {
        page = await api.get(`/api/epg/channels?state=${filter}&q=${encodeURIComponent(query)}&offset=${offset}&limit=${PAGE}`);
      } catch (e) {
        if (my === asked) content.replaceChildren(h('div', { class: 'form-error' }, e.message));
        return;
      }
      if (my !== asked) return;
      tabs.replaceChildren(...[['unmatched', t('Without a guide'), page.unmatched], ['matched', t('With a guide'), page.channels - page.unmatched], ['', t('All'), page.channels]]
        .map(([value, label, n]) => h('button', { type: 'button', role: 'tab', class: filter === value ? 'on' : '', 'aria-selected': String(filter === value), onclick: () => { filter = value; load(); } }, label, h('small', {}, String(n)))));
      const rows = list || h('div', { class: 'list' });
      for (const c of page.items) rows.append(row(c));
      const left = page.total - rows.children.length;
      if (!page.total) {
        content.replaceChildren(!page.channels
          ? emptyState(t('No channels in your lists yet'), t('The guide is loaded for the channels in your lists.'), h('button', { class: 'btn', onclick: () => go('lists') }, t('Go to lists')))
          : query ? emptyState(t('Nothing found'), t('No channels match “{query}”.', { query }))
            : filter === 'unmatched' ? h('div', { class: 'card notice ok' }, icon('check'), h('span', {}, t('Every channel has a guide.')))
              : emptyState(t('No channel has a guide yet'), t('Update the programme guide in Settings, or choose a guide by hand.')));
        return;
      }
      content.replaceChildren(rows, left > 0 && page.items.length ? moreButton(left, () => load(rows)) : '');
    };
    const input = h('input', { type: 'search', placeholder: t('Search channels'), value: query, 'aria-label': t('Search channels') });
    let timer;
    input.addEventListener('input', () => { clearTimeout(timer); timer = setTimeout(() => { query = input.value.trim(); load(); }, 250); });
    await load();
    return h('section', {},
      h('div', { class: 'view-head' },
        h('button', { class: 'icon-btn back', 'aria-label': t('Back'), onclick: () => go('settings') }, icon('back')),
        h('h1', {}, t('Guide by channel'))),
      h('p', { class: 'hint' }, t('Channels are matched with the guide by their ID and name. Where that fails, choose the right one by hand; it stays chosen.')),
      tabs,
      h('div', { class: 'search field' }, icon('search'), input),
      content);
  }

  return { view };
}
