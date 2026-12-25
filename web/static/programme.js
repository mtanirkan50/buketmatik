// What a channel shows on a day. Past programmes the provider keeps
// (catch-up) can be started on the TV from here.

export function programmeUI({ h, api, icon, spinner, go, toast, fail, openModal, language, t }) {
  const clock = (seconds) => new Date(seconds * 1000).toLocaleTimeString(language(), { hour: '2-digit', minute: '2-digit' });
  const zone = () => -new Date().getTimezoneOffset();

  function dayName(offset) {
    if (offset === 0) return t('Today');
    if (offset === 1) return t('Tomorrow');
    if (offset === -1) return t('Yesterday');
    const d = new Date();
    d.setDate(d.getDate() + offset);
    return d.toLocaleDateString(language(), { weekday: 'long', day: 'numeric', month: 'long' });
  }

  async function record(ch, p, btn) {
    btn.disabled = true;
    toast(t('Playing “{name}” on the TV…', { name: p.title }));
    try { await api.post('/api/tv/play', { source: ch.source, channel: ch.id, start: p.start }); } catch (e) { fail(e); }
    btn.disabled = false;
  }

  function row(ch, p, now) {
    const seconds = Date.now() / 1000;
    const on = !!now && now.start === p.start;
    const play = p.rec && h('button', { class: 'icon-btn', type: 'button', title: t('Play on TV'),
      'aria-label': t('Play “{name}” from the archive on the TV', { name: p.title }) }, icon('play'));
    if (play) play.addEventListener('click', () => record(ch, p, play));
    return h('div', { class: `programme-row${on ? ' on' : p.stop <= seconds ? ' past' : ''}` },
      h('time', { datetime: new Date(p.start * 1000).toISOString() }, clock(p.start)),
      h('div', { class: 'row-main' },
        h('div', { class: 'row-title' }, p.title),
        on && h('div', { class: 'row-sub' }, t('On now, until {time}', { time: clock(p.stop) })),
        on && now.desc && h('p', {}, now.desc)),
      play);
  }

  return function programme(ch) {
    const content = h('div', { class: 'programme' });
    let asked = 0;
    const load = async (day) => {
      const my = ++asked;
      let v;
      try {
        v = await api.get(`/api/catalog/${encodeURIComponent(ch.source)}/epg?channel=${encodeURIComponent(ch.id)}&day=${day}&tz=${zone()}`);
      } catch (e) {
        if (my === asked) content.replaceChildren(h('div', { class: 'form-error' }, e.message));
        return;
      }
      if (my !== asked) return;
      if (!v.days.length) {
        content.replaceChildren(
          h('p', {}, t('There is no programme guide for this channel yet.')),
          h('p', { class: 'hint' }, t('It is loaded for the channels in your lists. If it stays empty, choose the guide by hand under Settings → Guide by channel.')),
          h('button', { class: 'btn', onclick: () => go('settings', 'guide') }, t('Guide by channel')));
        return;
      }
      const days = [...new Set([...v.days, day])].sort((a, b) => a - b);
      const pick = h('select', { 'aria-label': t('Day'), onchange: () => load(Number(pick.value)) },
        days.map((d) => h('option', { value: String(d), selected: d === day }, dayName(d))));
      const rows = v.programmes.map((p) => row(ch, p, day === 0 && v.now));
      content.replaceChildren(
        pick,
        v.programmes.some((p) => p.rec) ? h('p', { class: 'hint' }, t('The provider keeps recordings of this channel: the button plays them on the TV.')) : '',
        rows.length ? h('div', { class: 'programme-rows' }, rows) : h('p', { class: 'hint' }, t('No programmes on this day.')));
      const current = content.querySelector('.programme-row.on');
      if (current) current.scrollIntoView({ block: 'center' });
    };
    content.append(h('div', { class: 'loading' }, spinner()));
    const close = openModal(ch.name, content, [h('button', { class: 'btn', onclick: () => close() }, t('Close'))]);
    load(0);
  };
}
