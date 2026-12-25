import { guideUI } from './guide.js';
import { libraryUI } from './library.js';
import { listsUI } from './lists.js';
import { programmeUI } from './programme.js';
import { receiverUI } from './receiver.js';
import { systemUI } from './system.js';

// BuketMatik — tablet UI. Plain ES modules, no build step: the files are
// embedded into the receiver-side binary as they are. Old iPads and the
// browsers of TVs load them too, so the code keeps to what browsers knew in
// 2018 (web/browsers.test.mjs checks that).

window.started = true; // index.html: this browser understands the page

// ---------------------------------------------------------------- helpers

const $ = (sel, root = document) => root.querySelector(sel);

// Browsers from before 2020 lack it.
if (!Element.prototype.replaceChildren) {
  Element.prototype.replaceChildren = function replaceChildren(...nodes) {
    while (this.firstChild) this.removeChild(this.firstChild);
    this.append(...nodes);
  };
}

const PROPS = new Set(['value', 'checked', 'selected', 'disabled', 'type']);

function add(el, child) {
  if (Array.isArray(child)) for (const c of child) add(el, c);
  else if (child != null && child !== false) el.append(child instanceof Node ? child : String(child));
}

function h(tag, props, ...children) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(props || {})) {
    if (v == null || v === false) continue;
    if (k === 'class') el.className = v;
    else if (k.startsWith('on') && typeof v === 'function') el.addEventListener(k.slice(2).toLowerCase(), v);
    else if (PROPS.has(k)) el[k] = v;
    else el.setAttribute(k, v === true ? '' : v);
  }
  add(el, children);
  return el;
}

const ICONS = {
  home: '<path d="M4 11l8-7 8 7v8.5a1.5 1.5 0 0 1-1.5 1.5H15v-6H9v6H5.5A1.5 1.5 0 0 1 4 19.5z"/>',
  sun: '<circle cx="12" cy="12" r="4"/><path d="M12 2.5v2M12 19.5v2M4.6 4.6L6 6M18 18l1.4 1.4M2.5 12h2M19.5 12h2M4.6 19.4L6 18M18 6l1.4-1.4"/>',
  moon: '<path d="M20 14.5A8 8 0 0 1 9.5 4a8 8 0 1 0 10.5 10.5z"/>',
  contrast: '<circle cx="12" cy="12" r="8.5"/><path d="M12 3.5v17a8.5 8.5 0 0 0 0-17z" fill="currentColor"/>',
  download: '<path d="M12 4v12M7 11l5 5 5-5"/><path d="M4 16v3a1 1 0 0 0 1 1h14a1 1 0 0 0 1-1v-3"/>',
  file: '<path d="M14 3.5H7a1.5 1.5 0 0 0-1.5 1.5v14A1.5 1.5 0 0 0 7 20.5h10a1.5 1.5 0 0 0 1.5-1.5V8z"/><path d="M14 3.5V8h4.5"/>',
  tv: '<rect x="3" y="5" width="18" height="12" rx="2.5"/><path d="M8 21h8"/>',
  list: '<path d="M9 6h11M9 12h11M9 18h11"/><circle cx="4.5" cy="6" r="1" fill="currentColor"/><circle cx="4.5" cy="12" r="1" fill="currentColor"/><circle cx="4.5" cy="18" r="1" fill="currentColor"/>',
  link: '<path d="M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1 1"/><path d="M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1"/>',
  sliders: '<path d="M4 6h9M17 6h3M4 12h3M11 12h9M4 18h11M19 18h1"/><circle cx="15" cy="6" r="2"/><circle cx="9" cy="12" r="2"/><circle cx="17" cy="18" r="2"/>',
  play: '<path d="M8 5.5v13l11-6.5z" fill="currentColor" stroke="none"/>',
  star: '<path d="M12 3.5l2.6 5.4 5.9.8-4.3 4.1 1 5.8L12 16.9l-5.2 2.7 1-5.8-4.3-4.1 5.9-.8z"/>',
  starFill: '<path d="M12 3.5l2.6 5.4 5.9.8-4.3 4.1 1 5.8L12 16.9l-5.2 2.7 1-5.8-4.3-4.1 5.9-.8z" fill="currentColor"/>',
  plus: '<path d="M12 5v14M5 12h14"/>',
  trash: '<path d="M4 7h16M9 7V4.5h6V7M6.5 7l1 13h9l1-13"/>',
  edit: '<path d="M4 20h4L19 9l-4-4L4 16z"/><path d="M13.5 6.5l4 4"/>',
  refresh: '<path d="M20 12a8 8 0 1 1-2.4-5.7"/><path d="M20 4v5h-5"/>',
  grip: '<circle cx="9" cy="6" r="1.4" fill="currentColor" stroke="none"/><circle cx="15" cy="6" r="1.4" fill="currentColor" stroke="none"/><circle cx="9" cy="12" r="1.4" fill="currentColor" stroke="none"/><circle cx="15" cy="12" r="1.4" fill="currentColor" stroke="none"/><circle cx="9" cy="18" r="1.4" fill="currentColor" stroke="none"/><circle cx="15" cy="18" r="1.4" fill="currentColor" stroke="none"/>',
  back: '<path d="M15 5l-7 7 7 7"/>',
  chevron: '<path d="M9 5l7 7-7 7"/>',
  search: '<circle cx="11" cy="11" r="6.5"/><path d="M20 20l-4.2-4.2"/>',
  x: '<path d="M6 6l12 12M18 6L6 18"/>',
  check: '<path d="M5 12.5l4.5 4.5L19 7"/>',
  alert: '<circle cx="12" cy="12" r="9"/><path d="M12 7.5v5.5M12 16.5v.01"/>',
  send: '<path d="M4 12l16-8-6 16-2.5-6.5z"/>',
  pulse: '<path d="M3 12h4l2.5-6 4 12 2.5-6H21"/>',
  clock: '<circle cx="12" cy="12" r="8.5"/><path d="M12 7.5V12l3 2"/>',
  upload: '<path d="M12 16V4M7 9l5-5 5 5"/><path d="M4 16v3a1 1 0 0 0 1 1h14a1 1 0 0 0 1-1v-3"/>',
  cpu: '<rect x="6" y="6" width="12" height="12" rx="2"/><path d="M9.5 2.5V6M14.5 2.5V6M9.5 18v3.5M14.5 18v3.5M2.5 9.5H6M2.5 14.5H6M18 9.5h3.5M18 14.5h3.5"/>',
  copy: '<rect x="8.5" y="8.5" width="12" height="12" rx="2"/><path d="M15.5 5.5v-.5a1.5 1.5 0 0 0-1.5-1.5H5A1.5 1.5 0 0 0 3.5 5v9A1.5 1.5 0 0 0 5 15.5h.5"/>',
  key: '<circle cx="8" cy="15" r="4.5"/><path d="M11.5 11.5L20 3M16 7l3 3"/>',
  power: '<path d="M12 3v8"/><path d="M6.5 7a8 8 0 1 0 11 0"/>',
  sort: '<path d="M7 4v16M3.5 16.5L7 20l3.5-3.5M13 6h8M13 12h6M13 18h4"/>',
  top: '<path d="M5 4h14M12 20V8M7 13l5-5 5 5"/>',
  bottom: '<path d="M5 20h14M12 4v12M7 11l5 5 5-5"/>',
  more: '<circle cx="5" cy="12" r="1.6" fill="currentColor" stroke="none"/><circle cx="12" cy="12" r="1.6" fill="currentColor" stroke="none"/><circle cx="19" cy="12" r="1.6" fill="currentColor" stroke="none"/>',
};

function icon(name) {
  const tpl = document.createElement('template');
  tpl.innerHTML = `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${ICONS[name]}</svg>`;
  return tpl.content.firstChild;
}

const spinner = () => h('span', { class: 'spinner', 'aria-hidden': 'true' });

// ---------------------------------------------------------------- i18n

// English is written in the code. Turkish and German come from
// i18n/<lang>.json, keyed by the English text; counted phrases are keyed by
// their English "other" form and hold {"one": …, "other": …} (or one string
// for both). The language follows the receiver (GET /api/lang) unless one
// is chosen in Settings or the settings file (langOverride).
const LOCALES = { en: 'en-GB', tr: 'tr-TR', de: 'de-DE' };
let lang = 'en';
let langOverride = '';
let catalog = {};

const fill = (text, vars) => (vars ? text.replace(/\{(\w+)\}/g, (m, k) => (k in vars ? String(vars[k]) : m)) : text);

const lookup = (text) => (typeof catalog[text] === 'string' && catalog[text] ? catalog[text] : text);

function t(text, vars) {
  return fill(lookup(text), vars);
}

function tn(n, one, other, vars) {
  const v = catalog[other];
  const form = typeof v === 'string' ? v : v && typeof v === 'object' ? (n === 1 && v.one) || v.other : '';
  return fill(form || (n === 1 ? one : other), { n, ...vars });
}

// Like t(), but placeholders may be DOM nodes: returns children for h().
function tx(text, nodes) {
  return lookup(text).split(/(\{\w+\})/).filter(Boolean)
    .map((part) => { const m = /^\{(\w+)\}$/.exec(part); return m && m[1] in nodes ? nodes[m[1]] : part; });
}

async function loadLanguage() {
  try {
    const res = await fetch('/api/lang');
    const info = res.ok ? await res.json() : {};
    const want = info.lang;
    langOverride = info.override || '';
    const known = !Array.isArray(info.languages) || info.languages.includes(want);
    if (want && want !== 'en' && known && /^[a-z]{2,3}$/.test(want)) {
      const cat = await fetch(`i18n/${want}.json`);
      const data = cat.ok ? await cat.json() : null;
      if (data && typeof data === 'object' && !Array.isArray(data)) { catalog = data; lang = want; }
    }
  } catch { /* no language info or catalog: stay in English */ }
  document.documentElement.lang = lang;
}

const locale = () => LOCALES[lang] || 'en-GB';
const num = (x, digits = 1) => x.toLocaleString(locale(), { minimumFractionDigits: digits, maximumFractionDigits: digits });
const channelsWord = (n) => tn(n, '{n} channel', '{n} channels');

function when(iso) {
  if (!iso) return '';
  const d = new Date(iso);
  const diff = (Date.now() - d) / 60000;
  if (diff < 1) return t('just now');
  if (diff < 60) return t('{n} min ago', { n: Math.round(diff) });
  const time = d.toLocaleTimeString(locale(), { hour: '2-digit', minute: '2-digit' });
  const today = new Date();
  const yesterday = new Date(Date.now() - 86400000);
  if (d.toDateString() === today.toDateString()) return t('today at {time}', { time });
  if (d.toDateString() === yesterday.toDateString()) return t('yesterday at {time}', { time });
  return t('{date} at {time}', { date: d.toLocaleDateString(locale(), { day: 'numeric', month: 'long' }), time });
}

const store = {
  get(k) { try { return localStorage.getItem(k); } catch { return null; } },
  set(k, v) { try { localStorage.setItem(k, v); } catch { /* private mode */ } },
};

// ---------------------------------------------------------------- api

// The session ended, or on the receiver itself System asks for the password:
// the login page leads back here.
function logIn() { location.href = `/login${location.hash}`; }

function requestError(res, data) {
  if (res.status === 401 && data && data.login) logIn();
  const err = new Error((data && data.error) || t('Error {status}', { status: res.status }));
  err.status = res.status;
  err.data = data || {};
  err.json = data != null; // false: no such route on this receiver
  return err;
}

// The state is asked for every few seconds; unchanged, it is not sent again.
let stateSeen = { tag: '', body: null };

async function sendRequest(method, path, body) {
  const headers = body ? { 'Content-Type': 'application/json' } : {};
  const state = method === 'GET' && path === '/api/state';
  if (state && stateSeen.tag) headers['If-None-Match'] = stateSeen.tag;
  const res = await fetch(path, { method, headers, body: body ? JSON.stringify(body) : undefined });
  if (state && res.status === 304) return stateSeen.body;
  const text = await res.text();
  let data = null;
  try { data = text ? JSON.parse(text) : null; } catch { /* not json */ }
  if (!res.ok) throw requestError(res, data);
  if (state) stateSeen = { tag: res.headers.get('ETag') || '', body: data };
  return data;
}

let bouquetWrites = Promise.resolve();
function queueBouquetWrite(write) {
  const saved = bouquetWrites.then(write);
  bouquetWrites = saved.catch(() => {});
  return saved;
}

function request(method, path, body) {
  // Send to TV must include all earlier membership and order edits.
  if (method !== 'GET' && (path === '/api/apply' || path === '/api/bouquet-order' || path === '/api/bouquets' || path.startsWith('/api/bouquets/'))) {
    return queueBouquetWrite(() => sendRequest(method, path, body));
  }
  return sendRequest(method, path, body);
}
// Multipart upload: text fields first, the file last (the receiver streams
// the file straight to disk once it reaches it).
async function upload(path, fields, file) {
  const form = new FormData();
  for (const [k, v] of Object.entries(fields)) form.append(k, v);
  form.append('file', file, file.name);
  const res = await fetch(path, { method: 'POST', body: form });
  const data = await res.json().catch(() => null);
  if (!res.ok) throw requestError(res, data);
  return data;
}

const api = {
  get: (p) => request('GET', p),
  post: (p, b) => request('POST', p, b || {}),
  put: (p, b) => request('PUT', p, b),
  del: (p) => request('DELETE', p),
  // Changes the channels a list has now, not the ones on the screen: a stale
  // page cannot undo what was added or removed meanwhile.
  editBouquet: (id, change) => queueBouquetWrite(async () => {
    const state = await sendRequest('GET', '/api/state');
    const bouquet = state.bouquets.find((b) => b.id === id);
    if (!bouquet) throw new Error(t('List not found'));
    return sendRequest('PUT', `/api/bouquets/${id}`, { channels: change(bouquet.channels.map(refOf)) });
  }),
  // ids are the first rows in their new order; the others follow as they are.
  reorderBouquet: (id, ids) => api.editBouquet(id, (channels) => {
    const positions = new Map(ids.map((key, index) => [key, index]));
    const place = channels.map((c, i) => (positions.has(keyOf(c)) ? positions.get(keyOf(c)) : ids.length + i));
    return channels.map((c, i) => [place[i], c]).sort((a, b) => a[0] - b[0]).map((e) => e[1]);
  }),
};

// ---------------------------------------------------------------- state

let S = null;          // server state
let dragging = false;
// Keep optimistic row order visible until the queued saves finish.
const sortingLists = new Set();
const dialogs = []; // how to close the open ones, the top one last
const ui = { target: store.get('target'), q: '' };

// Automatic lists follow the provider: nothing is added to them by hand.
const ownLists = () => (S ? S.bouquets.filter((b) => !b.autoSource) : []);

function targetBouquet() {
  const own = ownLists();
  return own.find((b) => b.id === ui.target) || own[0] || null;
}
function setTarget(id) { ui.target = id; store.set('target', id); }

const keyOf = (ch) => `${ch.source}/${ch.id}`;
const refOf = (ch) => ({ source: ch.source, id: ch.id, name: ch.name });
const sameRef = (a, b) => a.source === b.source && a.id === b.id;
const inBouquet = (b, ch) => !!b && b.channels.some((c) => sameRef(c, ch));

async function refreshState(rerender = true) {
  const wasBusy = busy();
  const next = await api.get('/api/state');
  const changed = next !== S && JSON.stringify(next) !== JSON.stringify(S);
  // The service was updated: this page belongs to the version before.
  if (S && next.version !== S.version) { location.reload(); return; }
  S = next;
  renderChrome();
  if (!changed || !rerender || dragging || dialogs.length || [...sortingLists].some((list) => list.isConnected)) return;
  const [tab, sub] = route();
  if (tab === 'lists' && sub && !lists.outdated(sub)) return;
  if (tab === 'home' || tab === 'sources' || tab === 'lists') await render();
  else if (tab === 'channels' && wasBusy && !busy()) render();
  else if (tab === 'settings' && !sub) {
    const card = $('#epg-card'); if (card) card.replaceWith(epgCard());
    const pcard = $('#picon-card'); if (pcard) pcard.replaceWith(piconCard());
  }
}

const busy = () => !!S && (S.busy || S.sources.some((s) => s.refreshing) || S.epg.running || (S.picons && S.picons.running));

function pollState() {
  setTimeout(async () => {
    try { if (!document.hidden) await refreshState(); } catch { /* receiver busy or offline */ }
    pollState();
  }, busy() ? 2000 : 8000);
}

let boxView = { ok: false }; // the last answer about the receiver itself

async function pollBox() {
  const el = $('#box-status');
  try {
    const box = document.hidden ? boxView : await api.get('/api/box');
    boxView = box;
    if (box.ok) {
      const what = box.standby ? t('Receiver in standby') : box.current ? t('Now playing: {channel}', { channel: box.current }) : t('Receiver online');
      el.replaceChildren(h('i', { class: 'dot ok' }), h('span', {}, what));
    } else {
      el.replaceChildren(h('i', { class: 'dot bad' }), h('span', { title: box.error }, t('No connection to the receiver')));
    }
  } catch {
    el.replaceChildren(h('i', { class: 'dot bad' }), h('span', {}, t('No connection to BuketMatik')));
  }
  setTimeout(pollBox, 20000);
}

// ---------------------------------------------------------------- ui chrome

let toastTimer;
function toast(msg, kind = '') {
  const el = $('#toast');
  el.textContent = msg;
  el.className = `toast show ${kind}`;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { el.className = 'toast'; }, kind === 'error' ? 5000 : 2600);
}
const fail = (e) => toast(e.message || String(e), 'error');

function renderChrome() {
  const bar = $('#applybar');
  if (!S) return;
  if (S.dirty) {
    const btn = h('button', { class: 'btn btn-good btn-lg', onclick: () => applyNow(btn) }, icon('send'), t('Send to TV'));
    bar.replaceChildren(h('div', { class: 'applybar' },
      h('div', { class: 'applybar-text' }, h('strong', {}, t('Unsent changes')), h('span', {}, t('Send them now, or they go out automatically: overnight with the playlist update, or when the catalog on the TV is closed after editing Favorites.'))),
      btn));
  } else if (S.lastApplyError) {
    const btn = h('button', { class: 'btn btn-lg', onclick: () => applyNow(btn) }, icon('refresh'), t('Retry'));
    bar.replaceChildren(h('div', { class: 'applybar error' },
      h('div', { class: 'applybar-text' }, h('strong', {}, t('Could not send to TV')), h('span', {}, S.lastApplyError)),
      btn));
  } else {
    bar.replaceChildren();
  }
}

async function applyNow(btn) {
  btn.disabled = true;
  btn.replaceChildren(spinner(), t('Sending…'));
  try {
    await api.post('/api/apply');
    toast(t('Done! Lists updated on the TV'));
  } catch (e) {
    fail(e);
  }
  await refreshState().catch(() => {});
}

function openModal(title, body, actions, onClose) {
  const previousFocus = document.activeElement;
  const close = () => {
    if (!dialogs.includes(close)) return;
    dialogs.splice(dialogs.indexOf(close), 1);
    overlay.remove();
    document.removeEventListener('keydown', onKey);
    if (previousFocus && previousFocus.isConnected) previousFocus.focus({ preventScroll: true });
    if (onClose) onClose();
  };
  const onKey = (e) => {
    if (e.key === 'Escape') close();
    if (e.key !== 'Tab') return;
    const controls = [...overlay.querySelectorAll('button, input, select, textarea, a[href], [tabindex="0"]')]
      .filter((el) => !el.disabled && el.getClientRects().length);
    const first = controls[0], last = controls[controls.length - 1];
    if (e.shiftKey && (document.activeElement === first || !overlay.contains(document.activeElement))) {
      e.preventDefault(); if (last) last.focus();
    } else if (!e.shiftKey && (document.activeElement === last || !overlay.contains(document.activeElement))) {
      e.preventDefault(); if (first) first.focus();
    }
  };
  const overlay = h('div', { class: 'modal-overlay', onclick: (e) => { if (e.target === overlay) close(); } },
    h('div', { class: 'modal', role: 'dialog', 'aria-modal': 'true', 'aria-label': title },
      h('div', { class: 'modal-head' }, h('h2', {}, title),
        h('button', { class: 'icon-btn', 'aria-label': t('Close'), onclick: close }, icon('x'))),
      body,
      actions && h('div', { class: 'modal-actions' }, actions)));
  dialogs.push(close);
  document.addEventListener('keydown', onKey);
  document.body.append(overlay);
  overlay.querySelector('button').focus();
  return close;
}

function confirmDialog(title, text, okText = t('Delete'), danger = true) {
  return new Promise((resolve) => {
    let answer = false;
    const close = openModal(title, h('p', {}, text), [
      h('button', { class: 'btn', onclick: () => close() }, t('Cancel')),
      h('button', { class: `btn ${danger ? 'btn-danger solid' : 'btn-primary'}`, onclick: () => { answer = true; close(); } }, okText),
    ], () => resolve(answer));
  });
}

function promptDialog(title, label, value = '', okText = t('Save')) {
  return new Promise((resolve) => {
    let answer = null;
    const input = h('input', { type: 'text', value, autocomplete: 'off' });
    const submit = () => { if (input.value.trim()) { answer = input.value.trim(); close(); } };
    input.addEventListener('keydown', (e) => { if (e.key === 'Enter') submit(); });
    const close = openModal(title, h('div', { class: 'field' }, h('label', {}, label), input), [
      h('button', { class: 'btn', onclick: () => close() }, t('Cancel')),
      h('button', { class: 'btn btn-primary', onclick: submit }, okText),
    ], () => resolve(answer));
    setTimeout(() => input.focus(), 50);
  });
}

// Pointer-based drag & drop that works with fingers: grab the ⋮⋮ handle.
function makeSortable(list, onDone) {
  let pending = 0;
  const saveOrder = async (ids, handle) => {
    pending++;
    sortingLists.add(list);
    let restoreFocus = false;
    try { await onDone(ids); } catch (e) { fail(e); }
    finally {
      restoreFocus = !!handle && (document.activeElement === handle || (!list.isConnected && document.activeElement === document.body));
      if (--pending === 0) {
        sortingLists.delete(list);
        if (list.isConnected && !dragging && !dialogs.length) await render();
      }
    }
    return restoreFocus;
  };
  list.addEventListener('keydown', async (e) => {
    const handle = e.target.closest('.grip');
    const item = handle && handle.closest('.sortable-item');
    if (!item || item.parentElement !== list || !['ArrowUp', 'ArrowDown'].includes(e.key)) return;
    closeChannelMenu();
    e.preventDefault();
    const sibling = e.key === 'ArrowUp' ? item.previousElementSibling : item.nextElementSibling;
    if (!sibling) return;
    list.insertBefore(item, e.key === 'ArrowUp' ? sibling : sibling.nextElementSibling);
    handle.focus({ preventScroll: true });
    const path = location.hash;
    const restoreFocus = await saveOrder([...list.children].map((el) => el.dataset.id), handle);
    if (!restoreFocus || location.hash !== path) return;
    const moved = [...document.querySelectorAll('.sortable-item')].find((el) => el.dataset.id === item.dataset.id);
    if (moved) moved.querySelector('.grip').focus();
  });
  list.addEventListener('pointerdown', (e) => {
    const handle = e.target.closest('.grip');
    const item = handle && handle.closest('.sortable-item');
    if (!item || item.parentElement !== list) return;
    closeChannelMenu();
    e.preventDefault();
    dragging = true;
    const before = [...list.children].map((el) => el.dataset.id).join('|');
    const startY = e.clientY + window.scrollY;
    const startTop = item.offsetTop;
    item.classList.add('dragging');
    handle.setPointerCapture(e.pointerId);

    const move = (ev) => {
      const y = ev.clientY;
      let prev = item.previousElementSibling;
      while (prev && y < prev.getBoundingClientRect().top + prev.offsetHeight / 2) {
        list.insertBefore(item, prev);
        prev = item.previousElementSibling;
      }
      let next = item.nextElementSibling;
      while (next && y > next.getBoundingClientRect().top + next.offsetHeight / 2) {
        list.insertBefore(next, item);
        next = item.nextElementSibling;
      }
      if (y < 110) window.scrollBy(0, -14);
      else if (y > window.innerHeight - 170) window.scrollBy(0, 14);
      item.style.transform = `translateY(${startTop + (ev.clientY + window.scrollY - startY) - item.offsetTop}px)`;
    };
    const up = () => {
      handle.removeEventListener('pointermove', move);
      handle.removeEventListener('pointerup', up);
      handle.removeEventListener('pointercancel', up);
      item.classList.remove('dragging');
      item.style.transform = '';
      dragging = false;
      const ids = [...list.children].map((el) => el.dataset.id);
      if (ids.join('|') !== before) saveOrder(ids);
    };
    handle.addEventListener('pointermove', move);
    handle.addEventListener('pointerup', up);
    handle.addEventListener('pointercancel', up);
  });
}

const grip = () => h('button', { type: 'button', class: 'icon-btn grip', 'aria-label': t('Reorder'), title: t('Drag, or use the up and down arrow keys') }, icon('grip'));

function logo(ch) {
  const initials = (ch.name || '?').replace(/[^\p{L}\p{N} ]/gu, ' ').split(/\s+/).filter(Boolean)
    .slice(0, 2).map((w) => w[0]).join('').toUpperCase() || '•';
  const fallback = h('div', { class: 'logo logo-fallback', 'aria-hidden': 'true' }, initials);
  if (!ch.logo) return fallback;
  const img = h('img', { class: 'logo', src: ch.logo, alt: '', loading: 'lazy', referrerpolicy: 'no-referrer' });
  img.addEventListener('error', () => img.replaceWith(fallback));
  return img;
}

// Fetches the next part of a long list; tapped twice it does so once.
function moreButton(left, load) {
  const btn = h('button', { class: 'btn', onclick: async () => {
    btn.disabled = true;
    try { await load(); } catch (e) { fail(e); btn.disabled = false; }
  } }, left ? t('Show more ({n} left)', { n: left }) : t('Show more'));
  return h('div', { class: 'more' }, btn);
}

function emptyState(title, text, action) {
  return h('div', { class: 'empty' }, h('h2', {}, title), h('p', {}, text), action);
}

// ---------------------------------------------------------------- routing

function route() {
  const parts = location.hash.replace(/^#\/?/, '').split('/').filter(Boolean).map(decodeURIComponent);
  return parts.length ? parts : ['home'];
}
function go(...parts) {
  const hash = `#/${parts.map(encodeURIComponent).join('/')}`;
  if (location.hash === hash) render(); else location.hash = hash;
}

// With room for a sidebar System has its own entry; on phones, where five
// entries fit, it shares Settings' one and both pages switch at their top.
const sidebar = matchMedia('(min-width: 900px)');

function markNav() {
  const tab = route()[0];
  const here = tab === 'system' && !sidebar.matches ? 'settings' : tab;
  document.querySelectorAll('.nav a').forEach((a) => {
    const active = a.dataset.tab === here;
    a.classList.toggle('active', active);
    if (active) a.setAttribute('aria-current', 'page');
    else a.removeAttribute('aria-current');
  });
}

const pageSwitch = (here) => h('div', { class: 'segmented page-switch' }, [['settings', t('Settings')], ['system', t('System')]].map(([page, label]) =>
  h('button', { type: 'button', class: page === here ? 'on' : '', 'aria-pressed': String(page === here), onclick: () => { if (page !== here) go(page); } }, label)));

let renderToken = 0;
let shownPage = '';
async function render() {
  if (!S) return; // see start()
  const token = ++renderToken;
  const [tab, ...rest] = route();
  markNav();
  // Another page that takes a moment (a slow receiver, a portal) must not
  // look as if the tap went nowhere.
  const page = location.hash;
  const slow = page !== shownPage && setTimeout(() => {
    if (token === renderToken) $('#view').replaceChildren(h('div', { class: 'loading' }, spinner(), ' ', t('Loading…')));
  }, 300);
  let el;
  try {
    switch (tab) {
      case 'home': el = await viewHome(); break;
      case 'lists': el = await viewLists(rest); break;
      case 'sources': el = viewSources(); break;
      case 'settings': el = rest[0] === 'tmdb' ? await viewTMDBMatch() : rest[0] === 'guide' ? await guide.view() : viewSettings(); break;
      case 'system': el = await system.view(); break;
      default: el = await viewChannels(rest[0], rest[1]);
    }
  } catch (e) {
    el = emptyState(t('Something went wrong'), e.message, h('button', { class: 'btn', onclick: render }, t('Retry')));
  }
  clearTimeout(slow);
  if (token !== renderToken) return;
  shownPage = page;
  $('#view').replaceChildren(el);
  if (tab === 'sources' && rest[0] === 'new') {
    history.replaceState(null, '', '#/sources');
    sourceForm();
  }
}

function viewLists([sub, id]) {
  if (sub === 'receiver' && id) return receiver.detail(id);
  if (sub === 'library') return library.view();
  return sub && sub !== 'receiver' ? lists.detail(sub) : lists.overview();
}

// ---------------------------------------------------------------- channels

async function viewChannels(sourceId, group) {
  if (!S.sources.length) {
    return emptyState(t('No playlists yet'),
      t('Add an M3U playlist link or Xtream login details, and the channels will show up here.'),
      h('button', { class: 'btn btn-primary btn-lg', onclick: () => go('sources', 'new') }, icon('plus'), t('Add playlist')));
  }
  const src = S.sources.find((s) => s.id === sourceId) || S.sources[0];
  const content = h('div', {});
  let token = 0;
  const update = async () => {
    const my = ++token;
    let el;
    try {
      el = ui.q.trim() ? await searchResults(ui.q.trim()) : group ? await groupChannels(src, group) : await groupGrid(src);
    } catch (e) {
      el = emptyState(t('Could not load channels'), e.message);
    }
    if (my === token) content.replaceChildren(el);
  };

  const input = h('input', { type: 'search', placeholder: t('Search channels'), value: ui.q, 'aria-label': t('Search channels') });
  let timer;
  input.addEventListener('input', () => {
    clearTimeout(timer);
    timer = setTimeout(() => { ui.q = input.value; update(); }, 250);
  });

  const chips = S.sources.length > 1 && !ui.q
    ? h('div', { class: 'chips' }, S.sources.map((s) =>
      h('button', { class: `chip ${s.id === src.id ? 'on' : ''}`, onclick: () => go('channels', s.id) }, s.name)))
    : null;

  await update();
  return h('section', {},
    h('div', { class: 'toolbar' }, targetPicker(), h('div', { class: 'search' }, icon('search'), input)),
    chips,
    content);
}

function targetPicker() {
  const current = targetBouquet();
  const select = h('select', { 'aria-label': t('List to add channels to') },
    !current && h('option', { value: '', selected: true }, t('Choose a list')),
    ownLists().map((b) => h('option', { value: b.id, selected: current && b.id === current.id }, `${b.name} · ${b.count}`)),
    h('option', { value: '__new' }, t('+ New list…')));
  select.addEventListener('change', async () => {
    if (select.value === '__new') {
      const b = await lists.create();
      if (b) setTarget(b.id);
    } else {
      setTarget(select.value);
    }
    render();
  });
  return h('label', { class: 'target' }, h('span', { class: 'target-label' }, t('Add to')), select);
}

function updatePickerCounts() {
  const select = $('.target select');
  if (!select) return;
  for (const b of ownLists()) {
    const opt = [...select.options].find((o) => o.value === b.id);
    if (opt) opt.textContent = `${b.name} · ${b.count}`;
  }
}

async function groupGrid(src) {
  const groups = await api.get(`/api/sources/${src.id}/groups`);
  if (!groups.length) {
    if (src.refreshing) return h('div', { class: 'loading' }, spinner(), ' ', t('Loading channels…'));
    return emptyState(t('No channels yet'), src.error || t('The playlist has not loaded yet.'),
      h('button', { class: 'btn', onclick: () => go('sources') }, t('Go to playlists')));
  }
  return h('div', { class: 'groups' }, groups.map((g) =>
    h('button', { class: 'group', onclick: () => go('channels', src.id, g.name) },
      h('span', {}, g.name), h('span', { class: 'count' }, g.count))));
}

async function groupChannels(src, group) {
  const found = await channelList(`source=${encodeURIComponent(src.id)}&group=${encodeURIComponent(group)}`, false);
  const target = targetBouquet();
  const all = { source: src.id, name: group };
  const addAll = async () => {
    const b = targetBouquet() || await lists.create();
    if (!b) return;
    try {
      await api.post(`/api/bouquets/${b.id}/channels`, { group: all });
      await refreshState(false);
      toast(t('Group added to “{name}”', { name: b.name }));
      render();
    } catch (e) { fail(e); }
  };
  const asList = async () => {
    try {
      const b = await api.post('/api/bouquets', { name: group, group: all });
      setTarget(b.id);
      await refreshState(false);
      toast(t('List “{name}” created', { name: group }));
      render();
    } catch (e) { fail(e); }
  };
  // A group that is a list of its own already: a second one would only
  // duplicate it on the TV.
  const autoList = S.bouquets.find((b) => b.autoSource === src.id && b.autoGroup === group);
  return h('div', {},
    h('div', { class: 'view-head' },
      h('button', { class: 'icon-btn back', 'aria-label': t('All groups'), onclick: () => go('channels', src.id) }, icon('back')),
      h('h1', {}, group), h('span', { class: 'count' }, found.total)),
    h('div', { class: 'group-actions' },
      h('button', { class: 'btn btn-sm', onclick: addAll }, icon('plus'), target ? t('Add all to “{name}”', { name: target.name }) : t('Add all')),
      autoList
        ? h('button', { class: 'btn btn-sm', onclick: () => go('lists', autoList.id) }, icon('list'), t('Already a list: “{name}”', { name: autoList.name }))
        : h('button', { class: 'btn btn-sm', onclick: asList }, icon('list'), t('Make it a separate list'))),
    found.el);
}

async function searchResults(q) {
  const found = await channelList(`q=${encodeURIComponent(q)}`, true);
  return found.total ? found.el : emptyState(t('Nothing found'), t('No channels match “{query}”.', { query: q }));
}

// The channels a query finds, a page at a time.
async function channelList(query, showGroup) {
  const srcName = (id) => (S.sources.find((s) => s.id === id) || {}).name || '';
  const rows = h('div', { class: 'list' });
  const rest = h('div', {});
  const load = async () => {
    const page = await api.get(`/api/channels?${query}&offset=${rows.children.length}&limit=300`);
    for (const ch of page.items) rows.append(channelRow(ch, showGroup && `${ch.group}${S.sources.length > 1 ? ` · ${srcName(ch.source)}` : ''}`));
    const left = page.total - rows.children.length;
    rest.replaceChildren(left > 0 && page.items.length ? moreButton(left, load) : '');
    return page.total;
  };
  const total = await load();
  return { total, el: h('div', {}, rows, rest) };
}

function starButton(ch) {
  const btn = h('button', { class: 'icon-btn star' });
  const paint = () => {
    const on = inBouquet(targetBouquet(), ch);
    btn.classList.toggle('on', on);
    btn.setAttribute('aria-label', on ? t('Remove from list: {name}', { name: ch.name }) : t('Add to list: {name}', { name: ch.name }));
    btn.setAttribute('aria-pressed', String(on));
    btn.replaceChildren(icon(on ? 'starFill' : 'star'));
  };
  btn.addEventListener('click', async () => {
    const b = targetBouquet() || await lists.create();
    if (!b) return;
    const had = inBouquet(b, ch);
    try {
      await api.post(`/api/bouquets/${b.id}/channels`, had ? { remove: [refOf(ch)] } : { add: [refOf(ch)] });
      await refreshState(false);
      paint();
      updatePickerCounts();
      toast(had ? t('Removed from “{name}”', { name: b.name }) : t('Added to “{name}”', { name: b.name }));
    } catch (e) { fail(e); }
  });
  paint();
  return btn;
}

function channelRow(ch, sub) {
  return h('div', { class: 'row channel-row' },
    logo(ch),
    h('div', { class: 'row-main' }, h('div', { class: 'row-title' }, ch.name), sub && h('div', { class: 'row-sub' }, sub)),
    channelActions(ch));
}

const onMedia = (query, fn) => (query.addEventListener ? query.addEventListener('change', fn) : query.addListener(fn));
const hasChannelPopovers = 'showPopover' in HTMLElement.prototype;
const channelPhone = matchMedia('(max-width: 640px)');
let channelMenuID = 0;

function closeChannelMenu() {
  const open = hasChannelPopovers && $('.channel-secondary:popover-open');
  if (open) open.hidePopover();
}

function channelActions(ch, remove) {
  const compact = hasChannelPopovers && channelPhone.matches;
  const fullLabel = (text) => h('span', { class: 'channel-action-full' }, text);
  const menu = h('div', { class: 'channel-secondary',
    popover: compact ? 'auto' : null, id: compact ? `channel-menu-${++channelMenuID}` : null,
    role: compact ? 'group' : null, 'aria-label': compact ? t('Actions: {name}', { name: ch.name }) : null },
    !ch.missing && h('button', { class: 'btn btn-sm btn-ghost', onclick: () => zap(ch), 'aria-label': t('Play {name} on the TV', { name: ch.name }) },
      icon('play'), h('span', { class: 'channel-action-short' }, t('On TV')), fullLabel(t('Play on TV'))),
    !ch.missing && h('button', { class: 'icon-btn', title: t('Programme'), 'aria-label': t('Programme: {name}', { name: ch.name }), onclick: () => programme(ch) },
      icon('clock'), fullLabel(t('Programme'))),
    !ch.missing && h('button', { class: 'icon-btn', title: t('Check stream'), 'aria-label': t('Check stream: {name}', { name: ch.name }), onclick: () => probeDialog(ch) },
      icon('pulse'), fullLabel(t('Check stream'))),
    remove && h('button', { class: 'icon-btn danger', 'aria-label': t('Remove {name}', { name: ch.name }), onclick: remove }, icon('x'), fullLabel(t('Remove from list'))));
  const more = compact && h('button', { class: 'icon-btn channel-menu-toggle', type: 'button',
    popovertarget: menu.id, 'aria-label': t('Actions: {name}', { name: ch.name }), 'aria-expanded': 'false', onclick: (e) => {
      e.preventDefault();
      if (menu.matches(':popover-open')) { menu.hidePopover(); return; }
      menu.showPopover();
      const rect = more.getBoundingClientRect();
      const ceiling = $('.topbar').getBoundingClientRect().bottom + 8;
      const floor = Math.min(innerHeight, $('.nav').getBoundingClientRect().top,
        $('#applybar').childElementCount ? $('#applybar').getBoundingClientRect().top : innerHeight);
      menu.style.maxHeight = `${Math.max(48, floor - ceiling - 8)}px`;
      menu.style.left = `${Math.max(12, Math.min(rect.right - menu.offsetWidth, innerWidth - menu.offsetWidth - 12))}px`;
      menu.style.top = `${Math.max(ceiling, Math.min(rect.bottom + 4, floor - menu.offsetHeight - 8))}px`;
      menu.querySelector('button').focus({ preventScroll: true });
    } }, icon('more'));
  if (compact) {
    menu.addEventListener('beforetoggle', (e) => {
      if (e.newState === 'closed' && menu.contains(document.activeElement)) more.focus({ preventScroll: true });
    });
    menu.addEventListener('toggle', () => more.setAttribute('aria-expanded', String(menu.matches(':popover-open'))));
    menu.addEventListener('click', (e) => { if (e.target.closest('button')) menu.hidePopover(); }, true);
  }
  return h('div', { class: 'row-actions' }, menu, !remove && starButton(ch), more);
}

async function probeDialog(ch) {
  const body = h('div', {},
    h('div', { class: 'loading' }, spinner(), ' ', t('Checking “{name}”…', { name: ch.name })),
    h('p', { class: 'hint' }, t('Takes up to 15 seconds. While it runs, the check uses one of your provider connections.')));
  const close = openModal(t('Channel check'), body, [h('button', { class: 'btn', onclick: () => close() }, t('Close'))]);
  try {
    const r = await api.post('/api/probe', { source: ch.source, id: ch.id });
    body.replaceChildren(probeView(ch, r));
  } catch (e) {
    body.replaceChildren(h('div', { class: 'form-error' }, e.message));
  }
}

function probeView(ch, r) {
  const row = (label, value) => value && h('div', { class: 'kv' }, h('span', { class: 'kv-label' }, label), h('span', {}, value));
  return h('div', {},
    r.ok
      ? h('div', { class: 'status-line ok big' }, icon('check'), t('“{name}” is working', { name: ch.name }))
      : h('div', { class: 'form-error' }, r.error || t('The stream did not open')),
    h('div', { class: 'kv-list' },
      row(t('Server response'), r.firstByteMs ? t('{seconds} s', { seconds: num(r.firstByteMs / 1000) }) : ''),
      row(t('Format'), r.format),
      row(t('Video'), r.video),
      row(t('Audio'), (r.audio || []).join(', ')),
      row(t('Download speed'), r.mbps ? `${num(r.mbps)} Mbit/s` : ''),
      row(t('Server'), r.host)),
    (r.warnings || []).map((w) => h('div', { class: 'warn-box' }, icon('alert'), w)),
    r.ok && !(r.warnings || []).length && h('p', { class: 'hint', style: 'margin-top:12px' }, t('All good: the receiver should play this channel.')));
}

async function zap(ch) {
  toast(t('Playing “{name}” on the TV…', { name: ch.name }));
  try {
    await api.post('/api/zap', { source: ch.source, id: ch.id });
  } catch (e) { fail(e); }
}

// ---------------------------------------------------------------- pages of their own

const programme = programmeUI({ h, api, icon, spinner, go, toast, fail, openModal, language: locale, t });

const receiver = receiverUI({ h, api, icon, grip, makeSortable, go, render, toast, fail, promptDialog, confirmDialog, emptyState, t, tn });

const lists = listsUI({ h, api, icon, grip, makeSortable, go, render, toast, fail, promptDialog, confirmDialog, openModal, emptyState, moreButton,
  logo, channelActions, setTarget, editSource: (src) => sourceForm(src), refreshState, receiver, state: () => S, keyOf, refOf, language: locale, t, tn });

const guide = guideUI({ h, api, icon, spinner, go, toast, fail, openModal, emptyState, moreButton, programme, t });

const library = libraryUI({ h, api, icon, spinner, go, toast, fail, openModal, confirmDialog, emptyState, moreButton,
  kindName: (kind) => (kind === 'channel' ? t('channel') : tmdbKind(kind)), state: () => S, t, tn });

const system = systemUI({ h, api, icon, spinner, toast, fail, openModal, confirmDialog, pageSwitch, upload,
  applied: () => refreshState(false), state: () => S, locale, t, tx, num, when });

// ---------------------------------------------------------------- sources

// Guides the playlist or provider advertises; detectedEpgUrl is the v0.1 field.
const detectedGuides = (s) => s.detectedEpgUrls || (s.detectedEpgUrl ? [s.detectedEpgUrl] : []);

// Where a source's guide comes from: the user's own links win over the ones
// the playlist or provider advertises.
function epgLine(s) {
  if (s.type === 'stalker' && !s.epgUrl) return t('Programme guide from the portal');
  const own = s.epgUrl ? s.epgUrl.split(/[,\s]+/).filter(Boolean).length : 0;
  const n = own || detectedGuides(s).length;
  const count = n > 1 ? `: ${tn(n, '{n} source, in order', '{n} sources, in order')}` : '';
  if (own) return t('Programme guide set manually') + count;
  if (n) return (s.type === 'xtream' ? t('Programme guide from the Xtream provider') : t('Programme guide from the playlist')) + count;
  if (s.updatedAt && s.type !== 'xtream') return t('The playlist has no programme guide link. You can add one under “Edit”.');
  return t('No programme guide set');
}

function viewSources() {
  const cards = S.sources.map((s) => {
    let status;
    if (s.refreshing) status = h('div', { class: 'status-line' }, spinner(), t('Loading channels…'));
    else if (s.error) status = h('div', { class: 'status-line error' }, icon('alert'), s.error);
    else if (s.updatedAt) {
      const vars = { channels: channelsWord(s.channelCount), when: when(s.updatedAt) };
      status = h('div', { class: 'status-line ok' }, icon('check'),
        s.type === 'file' ? t('{channels} · uploaded {when}', vars) : t('{channels} · updated {when}', vars));
    }
    const isFile = s.type === 'file';
    const refresh = async (btn) => {
      btn.disabled = true;
      try { await api.post(`/api/sources/${s.id}/refresh`); toast(t('“{name}” updated', { name: s.name })); } catch (e) { fail(e); }
      refreshState().catch(() => {});
    };
    const remove = async () => {
      if (!await confirmDialog(t('Delete playlist?'), t('Channels from “{name}” will disappear from your lists.', { name: s.name }))) return;
      try { await api.del(`/api/sources/${s.id}`); await refreshState(); } catch (e) { fail(e); }
    };
    const refreshBtn = h('button', { class: 'btn btn-sm', disabled: s.refreshing }, icon('refresh'), t('Refresh'));
    refreshBtn.addEventListener('click', () => refresh(refreshBtn));
    const checkBtn = h('button', { class: 'btn btn-sm' }, icon('pulse'), t('Check'));
    checkBtn.addEventListener('click', async () => {
      checkBtn.disabled = true;
      checkBtn.replaceChildren(spinner(), t('Checking…'));
      try {
        const acc = await api.post(`/api/sources/${s.id}/check`);
        if (acc && acc.error) fail(new Error(acc.error));
        else toast(t('“{name}” checked', { name: s.name }));
      } catch (e) { fail(e); }
      refreshState().catch(() => {});
    });
    // Sources with automatic lists make them themselves: no "pick and send" advice.
    const sendHint = s.autoBouquets
      ? t('One list per channel group is on the TV and stays up to date by itself; change which ones under “Edit”.')
      : s.provisioned
        ? `${t('Set up by config.xml: changes made here are replaced when config.xml changes.')} ${t('For a regular channel list, pick channels or groups and tap “Send to TV”.')}`
        : t('For a regular channel list, pick channels or groups and tap “Send to TV”.');
    return h('div', { class: 'card' },
      h('h2', {}, s.name, ' ', h('span', { class: 'badge' }, sourceTypeName(s.type)), s.provisioned && ' ', s.provisioned && h('span', { class: 'badge' }, 'config.xml')),
      status,
      h('div', { class: 'status-line' }, epgLine(s)),
      accountLine(s.account),
      (s.channelCount > 0 || s.type === 'stalker') && h('p', { class: 'hint' }, s.type === 'stalker'
        ? `${t('The portal is available in the BuketMatik plugin on the TV: Live TV, movies and series.')} ${sendHint}`
        : sendHint),
      isFile && h('div', { class: 'status-line' }, t('Does not update by itself: if your provider sends a new file, upload it here.')),
      h('div', { class: 'actions' },
        s.channelCount > 0 && h('button', { class: 'btn btn-sm btn-primary', onclick: () => go('channels', s.id) }, icon('list'), t('Choose groups and channels')),
        isFile
          ? h('button', { class: 'btn btn-sm', onclick: () => sourceForm(s) }, icon('upload'), t('Upload new file'))
          : refreshBtn,
        checkBtn,
        h('button', { class: 'btn btn-sm', onclick: () => sourceForm(s) }, icon('edit'), t('Edit')),
        h('button', { class: 'btn btn-sm btn-danger', onclick: remove }, icon('trash'), t('Delete'))));
  });
  return h('section', {},
    h('div', { class: 'view-head' }, h('h1', {}, t('Playlists')),
      h('button', { class: 'btn btn-primary', onclick: () => sourceForm() }, icon('plus'), t('Add'))),
    S.sources.length
      ? h('div', { class: 'cards' }, cards)
      : emptyState(t('No playlists yet'), t('You will need an M3U link, an M3U file, Xtream login details, or a Stalker portal address and MAC from your IPTV provider.'),
        h('button', { class: 'btn btn-primary btn-lg', onclick: () => sourceForm() }, icon('plus'), t('Add playlist'))));
}

const fmtDate = (iso) => new Date(iso).toLocaleDateString(locale(), { day: 'numeric', month: 'long', year: 'numeric' });

// One line about the subscription: status, until when, plan, connections.
function accountLine(a) {
  if (!a) return null;
  if (a.error) return h('div', { class: 'status-line error' }, icon('alert'), t('Checked {when} · {error}', { when: when(a.checkedAt), error: a.error }));
  if (a.note) return h('div', { class: 'status-line ok' }, icon('check'), t('{note} · checked {when}', { note: a.note, when: when(a.checkedAt) }));
  let kind = 'ok';
  const parts = [a.active === false ? t('Subscription: {status}', { status: a.status || t('inactive') }) : t('Subscription active')];
  if (a.active === false) kind = 'error';
  if (a.unlimited) parts.push(t('no expiry'));
  else if (a.expires) {
    const days = Math.floor((new Date(a.expires) - Date.now()) / 86400000);
    if (days < 0) { kind = 'error'; parts[0] = t('Subscription expired on {date}', { date: fmtDate(a.expires) }); }
    else {
      parts.push(t('until {date}', { date: fmtDate(a.expires) }));
      if (days <= 7) { kind = kind === 'error' ? kind : 'warn'; parts.push(tn(days, '{n} day left', '{n} days left')); }
    }
  } else if (a.rawExpiry) parts.push(t('until {date}', { date: a.rawExpiry }));
  if (a.plan) parts.push(t('plan “{plan}”', { plan: a.plan }));
  if (a.maxConnections) parts.push(t('{used} of {max} connections', { used: a.connections || 0, max: a.maxConnections }));
  if (a.trial) parts.push(t('trial'));
  return h('div', { class: `status-line ${kind}` }, icon(kind === 'ok' ? 'check' : 'alert'), parts.join(' · '));
}

// Recognises Xtream "get.php?username=…&password=…" links pasted as M3U.
function parseXtreamLink(value) {
  try {
    const u = new URL(value.trim());
    const user = u.searchParams.get('username');
    const pass = u.searchParams.get('password');
    if (!user || !pass || !/\/(get|player_api)\.php$/.test(u.pathname)) return null;
    return { server: u.origin, username: user, password: pass };
  } catch { return null; }
}

// Ticking the groups of a playlist instead of typing their names.
function groupTicks(src, auto) {
  const patterns = (text) => text.split(',').map((p) => p.trim()).filter(Boolean)
    .map((p) => new RegExp(`^${p.split('*').map((x) => x.replace(/[.+?^${}()|[\]\\]/g, '\\$&')).join('.*')}$`, 'i'));
  const body = h('div', { class: 'tick-groups' }, h('div', { class: 'loading' }, spinner()));
  const el = h('details', { class: 'howto' }, h('summary', {}, t('Tick the groups')), body);
  el.addEventListener('toggle', async () => {
    if (!el.open) return;
    let groups;
    try { groups = await api.get(`/api/sources/${src.id}/groups`); }
    catch (e) { body.replaceChildren(h('div', { class: 'form-error' }, e.message)); return; }
    const only = patterns(auto.include.value), without = patterns(auto.exclude.value);
    const boxes = groups.map((g) => ({ name: g.name, box: h('input', { type: 'checkbox',
      checked: (!only.length || only.some((p) => p.test(g.name))) && !without.some((p) => p.test(g.name)) }), count: g.count }));
    const write = () => {
      const on = boxes.filter((b) => b.box.checked);
      // A comma separates groups; * stands for it.
      auto.include.value = on.length === boxes.length ? '' : on.map((b) => b.name.replace(/,/g, '*')).join(', ') || '-';
      auto.exclude.value = '';
    };
    const all = (on) => { for (const b of boxes) b.box.checked = on; write(); };
    body.replaceChildren(
      h('div', { class: 'actions', style: 'margin:0 0 8px' },
        h('button', { class: 'btn btn-sm', type: 'button', onclick: () => all(true) }, t('Select all')),
        h('button', { class: 'btn btn-sm', type: 'button', onclick: () => all(false) }, t('Select none'))),
      ...boxes.map((b) => h('label', { class: 'check' }, b.box, h('span', {}, b.name, h('span', { class: 'hint' }, ` · ${b.count}`)))));
    for (const b of boxes) b.box.addEventListener('change', write);
  });
  return el;
}

const sourceTypeName = (type) => ({ m3u: t('M3U link'), file: t('M3U file'), xtream: 'Xtream', stalker: 'Stalker' })[type] || type;

function sourceForm(existing) {
  let type = existing ? existing.type : 'm3u';
  // An uploaded playlist cannot turn into a link (and vice versa): there
  // would be nothing to read.
  const types = !existing ? ['m3u', 'file', 'xtream', 'stalker'] : existing.type === 'file' ? ['file'] : ['m3u', 'xtream', 'stalker'];
  const val = (key, onlyType) => (existing && (!onlyType || existing.type === onlyType) ? existing[key] || '' : '');
  let file = null;
  const f = {
    name: h('input', { type: 'text', value: existing ? existing.name : '', placeholder: t('For example: Main') }),
    url: h('input', { type: 'url', value: existing ? existing.url || '' : '', placeholder: 'http://…/playlist.m3u', inputmode: 'url', autocomplete: 'off' }),
    server: h('input', { type: 'url', value: val('server', 'xtream'), placeholder: 'http://server:8080', inputmode: 'url', autocomplete: 'off' }),
    username: h('input', { type: 'text', value: val('username', 'xtream'), autocomplete: 'off', autocapitalize: 'off' }),
    password: h('input', { type: 'text', value: val('password', 'xtream'), autocomplete: 'off', autocapitalize: 'off' }),
    portal: h('input', { type: 'url', value: val('server', 'stalker'), placeholder: 'http://portal.example/stalker_portal/c/', inputmode: 'url', autocomplete: 'off' }),
    mac: h('input', { type: 'text', value: val('mac', 'stalker'), placeholder: '00:1A:79:XX:XX:XX', autocomplete: 'off', autocapitalize: 'characters', spellcheck: 'false' }),
    slogin: h('input', { type: 'text', value: val('username', 'stalker'), autocomplete: 'off', autocapitalize: 'off' }),
    spassword: h('input', { type: 'text', value: val('password', 'stalker'), autocomplete: 'off', autocapitalize: 'off' }),
    serial: h('input', { type: 'text', value: val('serial', 'stalker'), autocomplete: 'off', autocapitalize: 'characters' }),
    deviceId: h('input', { type: 'text', value: val('deviceId', 'stalker'), autocomplete: 'off', autocapitalize: 'characters' }),
    deviceId2: h('input', { type: 'text', value: val('deviceId2', 'stalker'), autocomplete: 'off', autocapitalize: 'characters' }),
    epgUrl: h('input', { type: 'text', value: existing ? existing.epgUrl || '' : '', placeholder: 'http://…/epg.xml.gz', inputmode: 'url', autocomplete: 'off', autocapitalize: 'off' }),
  };
  const errorBox = h('div', {});
  const suggestBox = h('div', {});

  const m3uFields = h('div', {},
    h('div', { class: 'field' }, h('label', {}, t('Playlist link')), f.url, suggestBox));
  const fileInput = h('input', { type: 'file', class: 'visually-hidden' });
  const fileLabel = h('span', {});
  const paintFile = () => fileLabel.replaceChildren(file
    ? h('span', {}, h('strong', {}, file.name), ` · ${file.size < 1 << 20 ? `${Math.max(1, Math.round(file.size / 1024))} KB` : `${num(file.size / (1 << 20))} MB`}`)
    : (existing ? t('Choose a new file (optional)') : t('Choose an .m3u file')));
  paintFile();
  fileInput.addEventListener('change', () => {
    file = fileInput.files[0] || null;
    paintFile();
    paintEpg();
    if (file && !f.name.value.trim()) f.name.value = file.name.replace(/\.[^.]+$/, '');
  });
  const fileFields = h('div', {},
    h('div', { class: 'field' }, h('span', { class: 'label' }, t('Playlist file')),
      h('label', { class: 'filepick' }, icon('upload'), fileLabel, fileInput),
      h('p', { class: 'hint' }, t('The file is stored on the receiver. It does not update overnight: if your provider sends a new one, upload it here.'))));
  const xtreamFields = h('div', {},
    h('p', { class: 'hint' }, t('Brings the live channels. Movies and series are only available from Stalker portals for now.')),
    h('div', { class: 'field' }, h('label', {}, t('Server address')), f.server),
    h('div', { class: 'field-row' },
      h('div', { class: 'field' }, h('label', {}, t('Username')), f.username),
      h('div', { class: 'field' }, h('label', {}, t('Password')), f.password)));

  const advancedOpen = !!(val('username', 'stalker') || val('serial', 'stalker') || val('deviceId', 'stalker'));
  const stalkerFields = h('div', {},
    h('p', { class: 'hint' }, t('The portal’s live channels come to the TV as lists. Its movies and series are in the BuketMatik plugin on the TV.')),
    h('div', { class: 'field' }, h('label', {}, t('Portal address')), f.portal,
      h('p', { class: 'hint' }, t('Exactly as your provider gave it; it usually ends in /c/.'))),
    h('div', { class: 'field' }, h('label', {}, t('MAC address')), f.mac,
      h('p', { class: 'hint' }, t('The MAC address registered with your provider.')),
      h('div', {}, h('button', { class: 'btn btn-sm', type: 'button', onclick: async (e) => {
        const btn = e.currentTarget;
        btn.disabled = true;
        try {
          const { service } = await api.get('/api/system');
          if (!service.mac) throw new Error(t('The receiver’s MAC address could not be read'));
          f.mac.value = service.mac;
        } catch (err) { fail(err); }
        btn.disabled = false;
      } }, icon('tv'), t('Use this receiver’s MAC')))),
    h('details', { class: 'howto', open: advancedOpen },
      h('summary', {}, t('More: only if your provider gave you these')),
      h('div', { class: 'field-row', style: 'margin-top:10px' },
        h('div', { class: 'field' }, h('label', {}, t('Username')), f.slogin),
        h('div', { class: 'field' }, h('label', {}, t('Password')), f.spassword)),
      h('div', { class: 'field' }, h('label', {}, t('Serial number (SN)')), f.serial),
      h('div', { class: 'field-row' },
        h('div', { class: 'field' }, h('label', {}, 'Device ID'), f.deviceId),
        h('div', { class: 'field' }, h('label', {}, 'Device ID 2'), f.deviceId2)),
      h('p', { class: 'hint' }, t('Only fill in what your provider gave you: the portal remembers the Device ID on first login.'))));

  const epgHint = h('p', { class: 'hint' });
  const paintEpg = () => {
    // The playlist's own guides only stand for the playlist they came from.
    const same = existing && existing.type === type && (type === 'file' ? !file : type === 'm3u' && f.url.value.trim() === existing.url);
    const found = same ? detectedGuides(existing) : [];
    f.epgUrl.placeholder = found.length ? found.join(', ') : 'http://…/epg.xml.gz';
    epgHint.textContent = type === 'xtream'
      ? t('Can be left empty: the guide is taken from the Xtream provider.')
      : type === 'stalker'
      ? t('Can be left empty: the guide is taken from the portal.')
      : !found.length
      ? t('Optional: if the playlist itself has guide links, they are picked up automatically. Separate several links with commas; channels are matched in that order.')
      : f.epgUrl.value.trim()
      ? t('Your own link replaces the guide from the playlist. Clear the field to use the playlist’s guide again.')
      : type === 'file'
      ? tn(found.length, 'Found a guide link in the playlist file, so this field can stay empty.', 'Found guide links in the playlist file, so this field can stay empty.')
      : `${tn(found.length, 'Found a guide link in the playlist, so this field can stay empty.', 'Found guide links in the playlist, so this field can stay empty.')} ${t('If the provider changes the link, the new one is picked up automatically.')}`;
  };
  f.epgUrl.addEventListener('input', paintEpg);

  // How the channels get to the TV. By themselves is what most want; who has
  // picked channels by hand so far keeps doing so. The same as <allbouquet>,
  // <includegroups>, <excludegroups> and <bouquetprefix> in the settings file.
  const autoOn = existing ? !!existing.autoBouquets : !S.sources.length || S.sources.some((s) => s.autoBouquets);
  const auto = {
    on: h('input', { type: 'radio', name: 'auto', checked: autoOn }),
    off: h('input', { type: 'radio', name: 'auto', checked: !autoOn }),
    include: h('input', { type: 'text', value: existing ? (existing.includeGroups || []).join(', ') : '', placeholder: 'TR*, Sport*', autocomplete: 'off', autocapitalize: 'off', spellcheck: 'false' }),
    exclude: h('input', { type: 'text', value: existing ? (existing.excludeGroups || []).join(', ') : '', placeholder: '*Adult*, *Radio*', autocomplete: 'off', autocapitalize: 'off', spellcheck: 'false' }),
    prefix: h('input', { type: 'text', value: existing ? existing.bouquetName || '' : '', placeholder: t('For example: IPTV'), autocomplete: 'off' }),
  };
  const ticks = existing && existing.channelCount > 0 && groupTicks(existing, auto);
  const autoFields = h('details', { class: 'howto', open: !!(auto.include.value || auto.exclude.value || auto.prefix.value) },
    h('summary', {}, t('Only some groups, names')),
    ticks,
    h('div', { class: 'field-row', style: 'margin-top:10px' },
      h('div', { class: 'field' }, h('label', {}, t('Only these groups')), auto.include),
      h('div', { class: 'field' }, h('label', {}, t('Leave out these groups')), auto.exclude)),
    h('p', { class: 'hint' }, t('Separate several groups with commas; * stands for any text, for example TR* for every group that starts with TR. Leave “Only these groups” empty for all groups.')),
    h('div', { class: 'field' }, h('label', {}, t('Name before each list (optional)')), auto.prefix,
      h('p', { class: 'hint' }, t('For example “IPTV” gives lists named “IPTV - Sport”.'))));
  const paintAuto = () => { autoFields.hidden = !auto.on.checked; };
  auto.on.addEventListener('change', paintAuto);
  auto.off.addEventListener('change', paintAuto);
  paintAuto();
  const choice = (input, name, hint) => h('label', { class: 'check choice' }, input,
    h('span', {}, h('strong', {}, name), h('span', { class: 'hint', style: 'display:block;margin:0' }, hint)));
  const autoSection = h('div', { class: 'field' },
    h('span', { class: 'label' }, t('How the channels get to the TV')),
    choice(auto.on, t('By themselves'), t('One list per channel group, always up to date. Nothing else to do.')),
    choice(auto.off, t('I choose them myself'), t('Pick channels or groups on the “Channels” page and send them to the TV.')),
    autoFields);
  const autoBody = () => ({ enabled: auto.on.checked, include: auto.include.value, exclude: auto.exclude.value, prefix: auto.prefix.value });

  const seg = h('div', { class: `segmented${types.length === 3 ? ' three' : ''}`, role: 'tablist' });
  const paint = () => {
    seg.hidden = types.length < 2;
    seg.replaceChildren(...types.map((k) =>
      h('button', { class: type === k ? 'on' : '', type: 'button', onclick: () => { type = k; paint(); } }, sourceTypeName(k))));
    m3uFields.hidden = type !== 'm3u';
    fileFields.hidden = type !== 'file';
    xtreamFields.hidden = type !== 'xtream';
    stalkerFields.hidden = type !== 'stalker';
    paintEpg();
  };
  paint();

  f.url.addEventListener('input', () => {
    paintEpg();
    const x = parseXtreamLink(f.url.value);
    suggestBox.replaceChildren(x ? h('div', { class: 'suggest' }, t('This is an Xtream link. Adding it as Xtream is more reliable.'),
      h('button', { class: 'btn btn-sm', type: 'button', onclick: () => {
        f.server.value = x.server; f.username.value = x.username; f.password.value = x.password;
        type = 'xtream'; suggestBox.replaceChildren(); paint();
      } }, t('Switch to Xtream'))) : '');
  });

  const save = h('button', { class: 'btn btn-primary' }, existing ? t('Save') : t('Add'));
  save.addEventListener('click', async () => {
    save.disabled = true;
    errorBox.replaceChildren();
    const body = type === 'stalker'
      ? {
        type, name: f.name.value, epgUrl: f.epgUrl.value, server: f.portal.value, mac: f.mac.value,
        username: f.slogin.value, password: f.spassword.value, serial: f.serial.value,
        deviceId: f.deviceId.value, deviceId2: f.deviceId2.value, auto: autoBody(),
      }
      : {
        type, name: f.name.value, url: f.url.value, server: f.server.value,
        username: f.username.value, password: f.password.value, epgUrl: f.epgUrl.value, auto: autoBody(),
      };
    try {
      if (type === 'file') {
        if (!existing && !file) throw new Error(t('Choose a playlist file'));
        save.replaceChildren(spinner(), file ? t('Uploading file…') : t('Saving…'));
        let src;
        if (existing) {
          src = await api.put(`/api/sources/${existing.id}`, body);
          if (file) src = await upload(`/api/sources/${existing.id}/upload`, {}, file);
        } else {
          src = await upload('/api/sources/upload', { name: body.name, epgUrl: body.epgUrl }, file);
          // The upload takes the file; the automatic lists follow.
          if (body.auto.enabled) src = await api.put(`/api/sources/${src.id}`, { ...body, name: src.name });
        }
        close();
        toast(!file ? t('Saved') : body.auto.enabled
          ? t('File uploaded: {channels}. The lists go to the TV by themselves.', { channels: channelsWord(src.channelCount) })
          : t('File uploaded: {channels}', { channels: channelsWord(src.channelCount) }));
      } else {
        if (existing) await api.put(`/api/sources/${existing.id}`, body);
        else await api.post('/api/sources', body);
        close();
        toast(existing ? t('Saved. Updating channels…') : body.auto.enabled
          ? t('Playlist added. Its lists go to the TV by themselves.') : t('Playlist added. Loading channels…'));
      }
      await refreshState();
    } catch (e) {
      errorBox.replaceChildren(h('div', { class: 'form-error' }, e.message));
      save.replaceChildren(existing ? t('Save') : t('Add'));
      save.disabled = false;
    }
  });

  const close = openModal(existing ? t('Edit playlist') : t('New playlist'), h('div', {},
    seg,
    errorBox,
    m3uFields,
    fileFields,
    xtreamFields,
    stalkerFields,
    h('div', { class: 'field' }, h('label', {}, t('Programme guide link (EPG)')), f.epgUrl, epgHint),
    h('div', { class: 'field' }, h('label', {}, t('Name')), f.name),
    autoSection),
  [h('button', { class: 'btn', onclick: () => close() }, t('Cancel')), save]);
  setTimeout(() => { if (type !== 'file') ({ m3u: f.url, xtream: f.server, stalker: f.portal })[type].focus(); }, 50);
}

// ---------------------------------------------------------------- settings

function epgCard() {
  const e = S.epg;
  let status;
  if (e.running) status = h('div', { class: 'status-line' }, spinner(), t('Updating the programme guide…'));
  else if (e.updatedAt) {
    // No wanted channels means either empty lists or no guide link for them.
    const listed = S.bouquets.reduce((n, b) => n + b.count, 0);
    const text = e.wanted
      ? t('Updated {when} · guide data for {matched} of {channels}', { when: when(e.updatedAt), matched: e.matched, channels: channelsWord(e.wanted) })
      : listed
        ? t('Updated {when} · no guide link for the channels in your lists yet — add one to the playlist under “Edit”', { when: when(e.updatedAt) })
        : t('Updated {when} · no channels in the lists yet', { when: when(e.updatedAt) });
    const ok = !e.error && e.wanted > 0;
    status = h('div', {},
      h('div', { class: `status-line ${e.error ? 'error' : ok ? 'ok' : ''}` }, icon(ok ? 'check' : 'alert'), text),
      e.error && h('div', { class: 'status-line error' }, e.error));
  } else status = h('div', { class: 'status-line' }, t('Not updated yet. It updates after the first send to the TV.'));

  const btn = h('button', { class: 'btn btn-sm', disabled: e.running }, icon('refresh'), t('Update now'));
  btn.addEventListener('click', async () => {
    btn.disabled = true;
    try { await api.post('/api/epg/refresh'); } catch (err) { fail(err); }
    setTimeout(() => refreshState().catch(() => {}), 500);
  });

  const toTV = h('button', { class: 'btn btn-sm', onclick: async () => {
    toTV.disabled = true;
    try { await api.post('/api/system/tv', { action: 'guide' }); toast(t('The TV is reading the guide now')); } catch (err) { fail(err); }
    toTV.disabled = false;
  } }, icon('tv'), t('Read it on the TV now'));

  return h('div', { class: 'card section-card', id: 'epg-card' },
    h('h2', {}, t('Programme guide')),
    !S.epgImportInstalled && h('div', { class: 'form-error' },
      t('EPGImport is not on the receiver. Without it, the programme guide does not reach the TV.'), ' ',
      h('button', { class: 'btn btn-sm', onclick: () => installHelper('epgimport') }, icon('download'), t('Install EPGImport'))),
    status,
    S.epgImportInstalled && guideOnTV(),
    h('div', { class: 'actions' }, btn, S.guide.automatic && toTV,
      h('button', { class: 'btn btn-sm', onclick: () => go('settings', 'guide') }, icon('list'),
        e.wanted > e.matched ? t('Channels without a guide: {n}', { n: e.wanted - e.matched }) : t('Guide by channel'))));
}

// How the guide gets from BuketMatik into Enigma2. The plugin on the TV does
// that by itself; where it cannot, EPGImport's own daily import has to.
function guideOnTV() {
  const g = S.guide;
  if (!g.automatic) {
    return h('details', { class: 'howto' },
      h('summary', {}, t('One-time setup on the receiver')),
      h('ol', {},
        h('li', {}, t('Menu → Plugins → EPG-Importer → blue button “Sources”.')),
        h('li', {}, t('Make sure “BuketMatik” is ticked, then save.')),
        h('li', {}, t('In the EPG-Importer settings, turn on the automatic daily import, for example at 05:00, after the overnight playlist update.'))));
  }
  return h('div', { class: `status-line ${g.waiting ? '' : 'ok'}` }, icon(g.waiting ? 'refresh' : 'check'),
    g.waiting ? t('A newer guide is ready. The TV reads it by itself in a moment.')
      : g.imported ? t('The TV read the guide {when}. It does that by itself after every update.', { when: when(g.imported) })
        : t('The TV reads the guide by itself after every update.'));
}

async function installHelper(id) {
  try { await system.installHelper(id); go('system'); } catch (e) { fail(e); }
}

function piconCard() {
  const p = S.picons || {};
  let status;
  if (!S.settings.picons) status = h('div', { class: 'status-line' }, t('Off: no channel logos on the TV.'));
  else if (p.running) status = h('div', { class: 'status-line' }, spinner(), t('Updating logos…'));
  else if (p.updatedAt) {
    const failed = (p.failed || []).length;
    status = h('div', {},
      h('div', { class: `status-line ${p.error ? 'error' : 'ok'}` }, icon(p.error ? 'alert' : 'check'),
        t('Logos for {done} of {channels}, updated {when}', { done: p.done, channels: channelsWord(p.channels), when: when(p.updatedAt) })),
      p.noLogo > 0 && h('div', { class: 'status-line' }, tn(p.noLogo, '{n} channel has no logo in the playlist.', '{n} channels have no logo in the playlist.')),
      p.error && h('div', { class: 'status-line error' }, p.error),
      failed > 0 && h('details', { class: 'howto' },
        h('summary', {}, t('Failed: {n}', { n: failed })),
        h('ul', { style: 'margin:6px 0 0;padding-left:20px;color:var(--muted);font-size:14px' }, p.failed.map((f) => h('li', {}, f)))),
      p.dir && h('div', { class: 'status-line' }, t('Folder: {dir}', { dir: p.dir })));
  } else status = h('div', { class: 'status-line' }, t('Logos appear after the first send to the TV.'));
  const btn = h('button', { class: 'btn btn-sm', disabled: p.running || !S.settings.picons }, icon('refresh'), t('Update logos'));
  btn.addEventListener('click', async () => {
    btn.disabled = true;
    try { await api.post('/api/picons/refresh'); } catch (e) { fail(e); }
    setTimeout(() => refreshState().catch(() => {}), 500);
  });
  return h('div', { class: 'card section-card', id: 'picon-card' },
    h('h2', {}, t('Channel logos on the TV')),
    h('p', { class: 'hint' }, t('Logos from the playlist are turned into picons, which the channel list and info bar on the TV display.')),
    status,
    h('div', { class: 'actions' }, btn));
}

// What BuketMatik calls itself when it loads playlists and guides. Portals
// always see a MAG box, which they expect.
const USER_AGENTS = () => [
  ['VLC/3.0.20 LibVLC/3.0.20', t('VLC player (standard)')],
  ['Mozilla/5.0 (QtEmbedded; U; Linux; C) AppleWebKit/533.3 (KHTML, like Gecko) MAG250', t('MAG box')],
  ['Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36', t('Web browser')],
];

// Changes on this page wait here until they are saved, also while another
// page is open.
let unsaved = {};

function viewSettings() {
  const now = (key) => (key in unsaved ? unsaved[key] : S.settings[key]);
  const bar = h('div', { class: 'save-bar' });
  const paintBar = () => {
    if (!Object.keys(unsaved).length) { bar.replaceChildren(); return; }
    const save = h('button', { class: 'btn btn-primary', onclick: async () => {
      save.disabled = true;
      try {
        await api.put('/api/settings', unsaved);
        unsaved = {};
        await refreshState(false);
        toast(t('Settings saved'));
        render();
      } catch (e) { fail(e); save.disabled = false; }
    } }, t('Save settings'));
    bar.replaceChildren(h('div', { class: 'save-bar-in' }, h('strong', {}, t('Not saved yet')),
      h('button', { class: 'btn', onclick: () => { unsaved = {}; render(); } }, t('Discard')), save));
  };
  const set = (key, value) => {
    if (value === S.settings[key]) delete unsaved[key];
    else unsaved[key] = value;
    paintBar();
  };
  const sel = (value, options, onchange) => {
    const el = h('select', {}, options.map(([v, label]) => h('option', { value: String(v), selected: String(v) === String(value) }, label)));
    el.addEventListener('change', () => onchange(el.value));
    return el;
  };
  const text = (key, props = {}) => {
    const el = h('input', { type: 'text', value: now(key) || '', autocomplete: 'off', autocapitalize: 'off', ...props });
    el.addEventListener('input', () => set(key, el.value));
    return el;
  };
  const check = (key) => {
    const el = h('input', { type: 'checkbox', checked: now(key) });
    el.addEventListener('change', () => set(key, el.checked));
    return el;
  };
  const hours = [[-1, t('Off')], ...Array.from({ length: 24 }, (_, i) => [i, t('Daily at {time}', { time: `${String(i).padStart(2, '0')}:00` })])];
  const days = Array.from({ length: 14 }, (_, i) => [i + 1, tn(i + 1, '{n} day', '{n} days')]);

  // 5001/5002 need ServiceApp; without it the receiver falls back to 4097.
  const playerWarn = h('div', {});
  const showPlayerWarn = () => {
    const missing = (now('serviceType') === 5001 || now('serviceType') === 5002) && !S.serviceAppInstalled;
    playerWarn.replaceChildren(missing
      ? h('p', { class: 'hint warn' }, t('ServiceApp is not on the receiver, so the channels play with the standard player (4097) for now.'), ' ',
        h('button', { class: 'btn btn-sm', type: 'button', onclick: () => installHelper('serviceapp') }, icon('download'), t('Install ServiceApp')))
      : S.playerWarning && !('serviceType' in unsaved) ? h('p', { class: 'hint warn' }, S.playerWarning) : '');
  };
  showPlayerWarn();

  const agents = USER_AGENTS();
  const agentText = text('userAgent', { spellcheck: 'false', 'aria-label': t('Name sent to the provider') });
  const known = agents.some(([v]) => v === now('userAgent'));
  agentText.hidden = known;
  const agent = sel(known ? now('userAgent') : '', [...agents, ['', t('Another one…')]], (v) => {
    agentText.hidden = v !== '';
    if (v) { agentText.value = v; set('userAgent', v); } else agentText.focus();
  });

  paintBar();
  return h('section', {},
    h('div', { class: 'view-head' }, h('h1', {}, t('Settings'))),
    pageSwitch('settings'),
    languageCard(),
    h('div', { class: 'card section-card' },
      h('h2', {}, t('Playback')),
      h('div', { class: 'field' }, h('label', {}, t('Player on the receiver')),
        sel(now('serviceType'), [[4097, t('Standard (GStreamer, 4097)')], [5001, 'ServiceApp: GStreamer (5001)'], [5002, 'ServiceApp: exteplayer3 (5002)'], [1, t('Enigma2’s own, like satellite (1)')]],
          (v) => { set('serviceType', Number(v)); showPlayerWarn(); }),
        playerWarn,
        h('p', { class: 'hint' }, t('If channels do not start or they stutter, try another player. 5001 and 5002 need the ServiceApp plugin. 1 zaps fast and records like satellite, but plays MPEG-TS only.'))),
      h('div', { class: 'field' }, h('label', {}, t('Xtream stream format')),
        sel(now('streamFormat'), [['ts', t('MPEG-TS (usually better)')], ['m3u8', 'HLS (m3u8)']], (v) => set('streamFormat', v)),
        h('p', { class: 'hint' }, t('Takes effect after the next playlist update.'))),
      h('div', { class: 'field' }, h('label', {}, t('Where lists appear on the TV')),
        sel(now('bouquetsOnTop') ? 'top' : 'bottom', [['top', t('Before the others (satellite below)')], ['bottom', t('After the others')]],
          (v) => set('bouquetsOnTop', v === 'top')))),
    h('div', { class: 'card section-card' },
      h('h2', {}, t('Playlist updates')),
      h('div', { class: 'field' }, h('label', {}, t('Update automatically')), sel(now('refreshHour'), hours, (v) => set('refreshHour', Number(v))),
        h('p', { class: 'hint' }, t('The receiver downloads the playlists and the guide by itself and updates the lists on the TV. Works as long as the receiver is not fully switched off.'))),
      h('div', { class: 'field' }, h('label', {}, t('Days of the programme guide')), sel(now('epgDays'), days, (v) => set('epgDays', Number(v))),
        h('p', { class: 'hint' }, t('Fewer days keep the guide small, which helps receivers with little memory.'))),
      h('div', { class: 'field' }, h('label', {}, t('Name sent to the provider')), agent, agentText,
        h('p', { class: 'hint' }, t('Change it only if the provider refuses the playlist or the guide (error 403).'))),
      h('label', { class: 'check' }, check('insecureTls'),
        h('span', {}, t('Do not verify HTTPS certificates'), h('span', { class: 'hint', style: 'display:block;margin:2px 0 0' },
          t('Turn on only if a playlist fails to download because of a certificate error.'))))),
    epgCard(),
    piconCard(),
    h('div', { class: 'card section-card' },
      h('h2', {}, t('Logo settings')),
      h('label', { class: 'check', style: 'margin-bottom:14px' }, check('picons'), h('span', {}, t('Show channel logos on the TV'))),
      h('div', { class: 'field' }, h('label', {}, t('Picon folder')), text('piconDir', { placeholder: (S.picons && S.picons.dir) || t('detected automatically') }),
        h('p', { class: 'hint' }, t('Usually leave this empty: BuketMatik puts the logos where Enigma2 already looks for picons (for example next to the satellite picons on a USB stick).')))),
    tmdbCard(),
    h('div', { class: 'card section-card' },
      h('h2', {}, t('Receiver connection')),
      S.tabletUrl && h('p', { class: 'hint' }, tx('Address for tablets and computers: {url}. You can also find it with a QR code on the TV: Menu → Plugins → BuketMatik.',
        { url: h('strong', {}, S.tabletUrl) })),
      h('div', { class: 'field' }, h('label', {}, t('Address of the receiver’s own web interface')), text('webifUrl', { type: 'url', placeholder: 'http://127.0.0.1' }),
        h('p', { class: 'hint' }, t('OpenWebif, or the web interface of DreamOS. Usually no need to change: {url}', { url: 'http://127.0.0.1' }))),
      h('div', { class: 'field-row' },
        h('div', { class: 'field' }, h('label', {}, t('Its username')), text('webifUser', { placeholder: t('if login is enabled') })),
        h('div', { class: 'field' }, h('label', {}, t('Its password')), text('webifPassword', { type: 'password' })))),
    settingsFileCard(),
    h('p', { class: 'hint', style: 'margin-top:24px' }, `BuketMatik ${S.version}`),
    bar);
}

// ---------------------------------------------------------------- TMDB

// The key never comes back from the receiver: the card only knows whether one
// is stored and its last characters.
// Description languages TMDB can deliver; their names follow the UI language.
const TMDB_LANGUAGES = ['en-US', 'tr-TR', 'de-DE', 'fr-FR', 'es-ES', 'it-IT', 'pl-PL', 'ro-RO',
  'ru-RU', 'uk-UA', 'be-BY', 'kk-KZ', 'lv-LV', 'lt-LT', 'et-EE', 'he-IL'];

function languageName(code) {
  try { return new Intl.DisplayNames([locale()], { type: 'language' }).of(code.split('-')[0]) || code; } catch { return code; }
}

const tmdbKind = (kind) => ({ movie: t('movie'), series: t('series'), season: t('season'), episode: t('episode') })[kind];

function tmdbNotice() {
  // TMDB asks for this exact English notice; a translation goes underneath.
  return h('div', { class: 'tmdb-notice' },
    h('p', { lang: 'en' }, 'This product uses the TMDB API but is not endorsed or certified by TMDB.'),
    lang !== 'en' && h('p', {}, t('This product uses the TMDB API but is not endorsed or certified by TMDB.')));
}

function tmdbCard() {
  const card = h('div', { class: 'card section-card', id: 'tmdb-card' },
    h('h2', {}, t('TMDB descriptions and posters')), h('div', { class: 'status-line' }, spinner(), t('Loading…')));
  api.get('/api/tmdb')
    .then((st) => fillTMDBCard(card, st))
    .catch((e) => card.replaceChildren(h('h2', {}, t('TMDB descriptions and posters')), h('div', { class: 'form-error' }, e.message)));
  return card;
}

function tmdbTestLine(res) {
  return res.ok
    ? h('div', { class: 'status-line ok' }, icon('check'), t('Connected: TMDB accepted the key'))
    : h('div', { class: 'status-line error' }, icon('alert'), res.error || t('Could not check'));
}

function fillTMDBCard(card, st, note) {
  const paint = (next, n) => fillTMDBCard(card, next, n);
  const langName = languageName(st.language || '');

  const enabled = h('input', { type: 'checkbox', checked: st.enabled });
  const language = h('select', {}, TMDB_LANGUAGES.map((v) => h('option', { value: v, selected: v === st.language }, languageName(v))));
  if (!TMDB_LANGUAGES.includes(st.language)) language.prepend(h('option', { value: st.language, selected: true }, st.language));
  // Never pre-filled: the receiver does not hand the key out.
  const key = h('input', {
    type: 'password', autocomplete: 'off', autocapitalize: 'off', spellcheck: 'false',
    placeholder: st.keySet ? t('Saved key {hint}', { hint: st.keyHint || '' }) : t('Paste the “API Key” (v3)'),
  });
  const result = h('div', {}, note);

  const put = async (body, okText) => {
    try {
      const next = await api.put('/api/tmdb', body);
      paint(next);
      if (okText) toast(okText);
      return next;
    } catch (e) {
      fail(e);
      paint(st);
      return null;
    }
  };
  enabled.addEventListener('change', () => put({ enabled: enabled.checked }, enabled.checked ? t('TMDB turned on') : t('TMDB turned off')));
  language.addEventListener('change', () => put({ language: language.value }, t('Description language: {language}', { language: language.selectedOptions[0].textContent })));

  const saveKey = h('button', { class: 'btn btn-sm btn-primary' }, t('Save key'));
  saveKey.addEventListener('click', async () => {
    const value = key.value.trim();
    if (!value) { key.focus(); return; }
    saveKey.disabled = true;
    saveKey.replaceChildren(spinner(), t('Saving…'));
    let next;
    try { next = await api.put('/api/tmdb', { apiKey: value }); } catch (e) {
      fail(e);
      saveKey.disabled = false;
      saveKey.replaceChildren(t('Save key'));
      return;
    }
    const res = await api.post('/api/tmdb/test', {}).catch((e) => ({ ok: false, error: e.message }));
    paint(next, tmdbTestLine(res));
    toast(res.ok ? t('Key saved, TMDB connected') : t('Key saved, but the check failed'), res.ok ? '' : 'error');
  });

  const test = h('button', { class: 'btn btn-sm' }, icon('pulse'), t('Test connection'));
  test.addEventListener('click', async () => {
    const value = key.value.trim();
    if (!value && !st.keySet) { key.focus(); return; }
    test.disabled = true;
    test.replaceChildren(spinner(), t('Checking…'));
    const res = await api.post('/api/tmdb/test', value ? { apiKey: value } : {}).catch((e) => ({ ok: false, error: e.message }));
    result.replaceChildren(tmdbTestLine(res));
    test.disabled = false;
    test.replaceChildren(icon('pulse'), t('Test connection'));
  });

  const remove = st.keySet && h('button', { class: 'btn btn-sm btn-danger' }, icon('trash'), t('Delete key'));
  if (remove) remove.addEventListener('click', async () => {
    if (!await confirmDialog(t('Delete the TMDB key?'), t('TMDB descriptions and posters will no longer be shown. Movies and series keep the provider’s data.'))) return;
    put({ clearKey: true }, t('Key deleted'));
  });

  let status;
  if (!st.keySet) status = h('div', { class: 'status-line' }, t('No key set, so TMDB is not used.'));
  else if (!st.enabled) status = h('div', { class: 'status-line' }, t('Off. Key {hint} is saved.', { hint: st.keyHint || '' }));
  else status = h('div', { class: 'status-line ok' }, icon('check'), t('On · key {hint} · {language}', { hint: st.keyHint || '', language: langName }));

  // Native replaceChildren would print `false`; h() skips it.
  card.replaceChildren(...[
    h('h2', {}, t('TMDB descriptions and posters')),
    h('p', { class: 'hint' }, t('BuketMatik can add descriptions, posters and ratings from TMDB (The Movie Database) to portal movies and series.'), ' ',
      t('The data is only used for descriptions, posters and ratings; movies and series can be watched without a key too.')),
    status,
    h('label', { class: 'check', style: 'margin:14px 0' }, enabled,
      h('span', {}, t('Show TMDB descriptions and posters'), h('span', { class: 'hint', style: 'display:block;margin:2px 0 0' },
        t('If TMDB is unavailable or a movie is not found, the provider’s data stays.')))),
    h('div', { class: 'field' }, h('label', {}, t('TMDB API key')), key,
      h('p', { class: 'hint' }, tx('Free: sign up at {link} → Settings → API and copy the “API Key”. The key is stored only on the receiver and is never shown here again.',
        { link: h('a', { href: 'https://www.themoviedb.org/settings/api', target: '_blank', rel: 'noopener noreferrer' }, 'themoviedb.org') }),
        st.keySet ? ` ${t('To replace it, paste a new one.')}` : '')),
    h('div', { class: 'field' }, h('label', {}, t('Description language')), language),
    result,
    h('div', { class: 'actions' }, saveKey, test, remove),
    st.enabled && st.keySet && h('details', { class: 'howto' },
      h('summary', {}, t('Wrong movie matched?')),
      h('p', { class: 'hint', style: 'margin:8px 0' }, t('BuketMatik only picks a TMDB entry when the title and year match unambiguously. Otherwise, or if the pick is wrong, match it manually.')),
      h('button', { class: 'btn btn-sm', onclick: () => go('settings', 'tmdb') }, icon('search'), t('Match manually'))),
    tmdbNotice(),
  ].filter(Boolean));
}

function posterThumb(url) {
  const empty = h('div', { class: 'poster-thumb empty', 'aria-hidden': 'true' });
  if (!url) return empty;
  const img = h('img', { class: 'poster-thumb', src: url, alt: '', loading: 'lazy', referrerpolicy: 'no-referrer' });
  img.addEventListener('error', () => img.replaceWith(empty));
  return img;
}

async function viewTMDBMatch() {
  const [st, all] = await Promise.all([api.get('/api/tmdb'), api.get('/api/catalog/sources')]);
  // Playlists have Live TV only; films and series come from Stalker portals.
  const sources = all.filter((s) => (s.sections || []).includes('vod'));
  const head = h('div', { class: 'view-head' },
    h('button', { class: 'icon-btn back', 'aria-label': t('Back'), onclick: () => go('settings') }, icon('back')),
    h('h1', {}, t('TMDB matching')));
  if (!st.enabled || !st.keySet) {
    return h('section', {}, head, emptyState(t('TMDB is not connected'), t('Turn on TMDB and save an API key in Settings.'),
      h('button', { class: 'btn btn-primary', onclick: () => go('settings') }, t('Go to Settings'))));
  }
  if (!sources.length) {
    return h('section', {}, head, emptyState(t('No Stalker portals'), t('Matching works for movies and series from Stalker portals. Add a portal on the “Playlists” tab.')));
  }

  let source = sources.some((s) => s.id === store.get('tmdbSource')) ? store.get('tmdbSource') : sources[0].id;
  let type = store.get('tmdbType') === 'series' ? 'series' : 'vod';
  let token = 0; // only the latest search or entry may paint
  const results = h('div', {});
  const detail = h('div', { class: 'tmdb-detail' });
  const q = h('input', { type: 'search', placeholder: t('Movie or series title on the portal'), autocomplete: 'off', enterkeyhint: 'search' });
  const portal = h('select', {}, sources.map((s) => h('option', { value: s.id, selected: s.id === source }, s.name)));
  portal.addEventListener('change', () => {
    source = portal.value;
    store.set('tmdbSource', source);
    token++;
    results.replaceChildren();
    detail.replaceChildren();
  });
  const seg = h('div', { class: 'segmented', role: 'tablist' });
  const paintSeg = () => seg.replaceChildren(...[['vod', t('Movies')], ['series', t('Series')]].map(([k, label]) =>
    h('button', { type: 'button', class: type === k ? 'on' : '', onclick: () => {
      type = k;
      store.set('tmdbType', k);
      paintSeg();
      if (q.value.trim()) find();
    } }, label)));
  paintSeg();

  const reasonLine = (v) => {
    const matched = v.current && { manual: t('Matched manually'), explicit: t('Matched by the TMDB ID from the portal'), auto: t('Matched automatically') }[v.current.match];
    switch (v.reason) {
      case 'matched': return h('div', { class: 'status-line ok' }, icon('check'), matched || t('Matched'));
      case 'ambiguous': return h('div', { class: 'status-line warn' }, icon('alert'), t('Several similar results. Pick the right one.'));
      case 'none': return h('div', { class: 'status-line' }, t('No automatic match. Pick a result or search under a different title.'));
      case 'disabled': return h('div', { class: 'status-line' }, t('TMDB is off.'));
      default: return h('div', { class: 'status-line error' }, icon('alert'), v.error || t('TMDB is unavailable right now. Try again later.'));
    }
  };

  const currentCard = (cur, poster) => {
    const meta = [cur.year, tmdbKind(cur.type === 'tv' ? 'series' : 'movie'), (cur.genres || []).join(', '),
      cur.runtime && t('{n} min', { n: cur.runtime }), cur.rating && `★ ${cur.rating}`].filter(Boolean).join(' · ');
    return h('div', { class: 'tmdb-current' }, posterThumb(poster),
      h('div', { class: 'row-main' },
        h('div', { class: 'row-title' }, cur.title),
        cur.originalTitle && h('div', { class: 'row-sub' }, cur.originalTitle),
        h('div', { class: 'row-sub' }, meta),
        cur.overview && h('div', { class: 'tmdb-overview' }, cur.overview)));
  };

  const matchPanel = (it, v) => {
    const isCurrent = (c) => !!v.current && v.current.id === c.id && v.current.type === c.type;
    const cands = h('div', {});
    const candRow = (c) => {
      const choose = h('button', { class: `btn btn-sm${isCurrent(c) ? '' : ' btn-primary'}`, disabled: isCurrent(c) }, isCurrent(c) ? t('Selected') : t('Select'));
      choose.addEventListener('click', async () => {
        choose.disabled = true;
        try {
          await api.put('/api/tmdb/match', { source, key: it.key, id: c.id, type: c.type });
          toast(t('Selected: {title}', { title: c.title }));
          openEntry(it);
        } catch (e) {
          fail(e);
          choose.disabled = false;
        }
      });
      return h('div', { class: 'row tmdb-row' }, posterThumb(c.poster),
        h('div', { class: 'row-main' },
          h('div', { class: 'row-title' }, c.title, c.year ? ` (${c.year})` : ''),
          h('div', { class: 'row-sub' }, [c.originalTitle, tmdbKind(c.type === 'tv' ? 'series' : 'movie'), t('match {score}', { score: c.score })].filter(Boolean).join(' · ')),
          c.overview && h('div', { class: 'tmdb-overview' }, c.overview)),
        choose);
    };
    const paintCands = (list, title) => cands.replaceChildren(
      h('h3', { class: 'tmdb-subhead' }, title),
      list.length ? h('div', { class: 'list' }, list.map(candRow)) : h('p', { class: 'hint' }, t('TMDB had no suggestions.')));
    paintCands(v.candidates, t('TMDB suggestions'));

    const fq = h('input', { type: 'search', value: v.item.originalName || v.item.name, autocomplete: 'off', enterkeyhint: 'search', placeholder: t('Title or themoviedb.org link') });
    const ftype = h('select', { 'aria-label': t('What to search for') },
      h('option', { value: 'movie', selected: v.item.kind === 'movie' }, t('Movie')),
      h('option', { value: 'tv', selected: v.item.kind !== 'movie' }, t('TV series')));
    const fbtn = h('button', { class: 'btn' }, icon('search'), t('Search TMDB…'));
    const tmdbFind = async () => {
      const text = fq.value.trim();
      if (!text) { fq.focus(); return; }
      fbtn.disabled = true;
      try {
        const res = await api.get(`/api/tmdb/search?q=${encodeURIComponent(text)}&type=${ftype.value}&year=${encodeURIComponent(v.item.year || '')}`);
        paintCands(res.candidates || [], t('TMDB results for “{query}”', { query: text }));
      } catch (e) { fail(e); }
      fbtn.disabled = false;
    };
    fbtn.addEventListener('click', tmdbFind);
    fq.addEventListener('keydown', (e) => { if (e.key === 'Enter') tmdbFind(); });

    const reset = v.manual && h('button', { class: 'btn btn-sm' }, icon('refresh'), t('Reset to automatic'));
    if (reset) reset.addEventListener('click', async () => {
      reset.disabled = true;
      try {
        await api.del(`/api/tmdb/match?source=${encodeURIComponent(source)}&key=${encodeURIComponent(it.key)}`);
        toast(t('Back to the automatic match'));
        openEntry(it);
      } catch (e) {
        fail(e);
        reset.disabled = false;
      }
    });
    const poster = v.current && (v.candidates.find(isCurrent) || {}).poster;
    return h('div', { class: 'card' },
      h('h2', {}, v.item.name),
      h('div', { class: 'row-sub' }, [v.item.originalName, v.item.year, tmdbKind(v.item.kind)].filter(Boolean).join(' · ')),
      reasonLine(v),
      v.reason !== 'error' && v.error && h('div', { class: 'status-line error' }, icon('alert'), v.error),
      v.current && currentCard(v.current, poster),
      reset && h('div', { class: 'actions' }, reset),
      cands,
      h('div', { class: 'tmdb-search' }, fq, ftype, fbtn));
  };

  const openEntry = async (it) => {
    const my = ++token;
    detail.replaceChildren(h('div', { class: 'loading' }, spinner()));
    try {
      const v = await api.get(`/api/tmdb/match?source=${encodeURIComponent(source)}&key=${encodeURIComponent(it.key)}`);
      if (my !== token) return;
      detail.replaceChildren(matchPanel(it, v));
    } catch (e) {
      if (my !== token) return;
      detail.replaceChildren(h('div', { class: 'form-error' }, e.status === 410 ? t('The portal list has changed. Search for the movie again.') : e.message));
    }
    if (detail.scrollIntoView) detail.scrollIntoView({ behavior: 'smooth', block: 'start' });
  };

  const find = async () => {
    const text = q.value.trim();
    const my = ++token;
    detail.replaceChildren();
    if (text.length < 2) { results.replaceChildren(h('p', { class: 'hint' }, t('Type at least two letters.'))); q.focus(); return; }
    results.replaceChildren(h('div', { class: 'loading' }, spinner()));
    try {
      const res = await api.get(`/api/catalog/${encodeURIComponent(source)}/search?type=${type}&q=${encodeURIComponent(text)}`);
      if (my !== token) return;
      const items = (res && res.items) || [];
      results.replaceChildren(items.length
        ? h('div', { class: 'list' }, items.map((it) => h('button', { class: 'row row-button', type: 'button', onclick: () => openEntry(it) },
          h('div', { class: 'row-main' },
            h('div', { class: 'row-title' }, it.name),
            h('div', { class: 'row-sub' }, [tmdbKind(it.kind), it.year].filter(Boolean).join(' · '))),
          icon('chevron'))))
        : h('p', { class: 'hint' }, t('Nothing found on the portal. Try part of the title.')));
    } catch (e) {
      if (my !== token) return;
      results.replaceChildren(h('div', { class: 'form-error' }, e.status === 404 && !e.json
        ? t('Portal search comes with the next BuketMatik version on the receiver.')
        : e.message));
    }
  };
  q.addEventListener('keydown', (e) => { if (e.key === 'Enter') find(); });

  return h('section', {}, head,
    h('p', { class: 'hint' }, t('Find a movie or series from the portal and pick its TMDB entry. The choice is stored on the receiver and survives a restart.')),
    h('div', { class: 'card section-card' },
      sources.length > 1 && h('div', { class: 'field' }, h('label', {}, t('Portal')), portal),
      seg,
      h('div', { class: 'tmdb-search' }, q, h('button', { class: 'btn btn-primary', onclick: find }, icon('search'), t('Search')))),
    results,
    detail,
    tmdbNotice());
}

// ---------------------------------------------------------------- boot

document.documentElement.classList.toggle('channel-popovers', hasChannelPopovers);
window.addEventListener('scroll', closeChannelMenu, { passive: true });
window.addEventListener('resize', closeChannelMenu);
onMedia(channelPhone, () => {
  closeChannelMenu();
  const [tab, sub] = route();
  if (S && hasChannelPopovers && (tab === 'channels' || (tab === 'lists' && sub && sub !== 'receiver'))) render();
});
onMedia(sidebar, markNav);

// Reserve the actual panel height, including wrapped copy and safe-area padding.
const reservePanel = () => document.documentElement.style.setProperty('--apply-h', `${$('#applybar').getBoundingClientRect().height}px`);
if (window.ResizeObserver) new ResizeObserver(reservePanel).observe($('#applybar'));
else new MutationObserver(reservePanel).observe($('#applybar'), { childList: true });

for (const a of document.querySelectorAll('.nav a')) a.prepend(icon(a.dataset.icon));
// A stale search would hide the group or playlist the user just opened.
window.addEventListener('hashchange', () => { closeChannelMenu(); for (const close of [...dialogs]) close(); ui.q = ''; window.scrollTo(0, 0); render(); });

// index.html carries the English text; translate it once the language is known.
// ---------------------------------------------------------------- theme

// Follows the device unless chosen here; the choice stays in this browser.
const THEMES = ['auto', 'light', 'dark'];
function applyTheme(mode) {
  if (mode === 'auto') delete document.documentElement.dataset.theme;
  else document.documentElement.dataset.theme = mode;
  const btn = $('#theme-toggle');
  if (!btn) return;
  const label = { auto: t('Theme: automatic'), light: t('Theme: light'), dark: t('Theme: dark') }[mode];
  btn.replaceChildren(icon({ auto: 'contrast', light: 'sun', dark: 'moon' }[mode]));
  btn.setAttribute('aria-label', label);
  btn.title = label;
}
function initTheme() {
  let mode = THEMES.includes(store.get('theme')) ? store.get('theme') : 'auto';
  applyTheme(mode);
  $('#theme-toggle').addEventListener('click', () => {
    mode = THEMES[(THEMES.indexOf(mode) + 1) % THEMES.length];
    store.set('theme', mode);
    applyTheme(mode);
  });
}

// ---------------------------------------------------------------- overview

function tile(iconName, label, value, sub, tone, onclick) {
  return h(onclick ? 'button' : 'div', { class: `card tile ${tone || ''}`, type: onclick ? 'button' : null, onclick },
    h('div', { class: 'tile-icon' }, icon(iconName)),
    h('div', { class: 'tile-body' },
      h('div', { class: 'tile-label' }, label),
      h('div', { class: 'tile-value' }, value),
      sub && h('div', { class: 'tile-sub' }, sub)));
}

// The button next to a problem (Summary.Fixes in app/info.go).
function fixButton(fix) {
  const run = {
    apply: [t('Send to TV'), 'send', async () => { await api.post('/api/apply'); toast(t('Done! Lists updated on the TV')); }],
    'all-lists': [t('Show all lists'), 'list', system.showAllLists],
    'restart-gui': [t('Restart interface'), 'power', system.restartGUI],
    serviceapp: [t('Install ServiceApp'), 'download', async () => { await system.installHelper('serviceapp'); go('system'); }],
    sources: [t('Playlists'), 'link', () => go('sources')],
    settings: [t('Settings'), 'sliders', () => go('settings')],
    system: [t('System'), 'cpu', () => go('system')],
  }[fix];
  if (!run) return null;
  const btn = h('button', { class: 'btn btn-sm', onclick: async () => {
    btn.disabled = true;
    try { await run[2](); } catch (e) { fail(e); }
    btn.disabled = false;
    await refreshState(false).catch(() => {});
    if (route()[0] === 'home') render();
  } }, icon(run[1]), run[0]);
  return btn;
}

// The summary is the same one the TV plugin shows; its texts and problems
// (playlist errors, expiring subscriptions, the player, send to TV) come
// from the receiver already worded.
async function viewHome() {
  const sum = await api.get('/api/summary').catch(() => null) || {};
  const problems = sum.problems || [];
  const fixes = sum.fixes || {};
  const st = S.settings.serviceType;
  const player = { 1: 'Enigma2', 4097: 'GStreamer', 5001: 'ServiceApp GStreamer', 5002: 'exteplayer3' }[st];
  const playerMissing = (st === 5001 || st === 5002) && !S.serviceAppInstalled;
  const refreshAll = async (btn) => {
    btn.disabled = true;
    try { await api.post('/api/refresh-all'); toast(t('Refreshing playlists…')); } catch (e) { fail(e); }
    btn.disabled = false;
    refreshState().catch(() => {});
  };
  const empty = S.sources.length === 0;
  const listed = S.bouquets.reduce((n, b) => n + b.count, 0);
  const noImporter = !S.epgImportInstalled && listed > 0;
  return h('section', { class: 'home' },
    h('div', { class: 'hero card' },
      h('div', { class: 'hero-text' },
        h('h1', {}, t('Overview')),
        h('p', { class: 'hint' }, empty
          ? t('Add a playlist or load a settings file to get started.')
          : t('{lists} with {channels} on the receiver.', { lists: tn(S.bouquets.length, '{n} list', '{n} lists'), channels: channelsWord(sum.channels || 0) }))),
      // Send to TV is in the bar at the bottom whenever there is something to send.
      h('div', { class: 'actions' }, empty
        ? h('button', { class: 'btn btn-primary', onclick: () => go('sources', 'new') }, icon('plus'), t('Add playlist'))
        : h('button', { class: 'btn', disabled: !!sum.refreshing, onclick: (ev) => refreshAll(ev.currentTarget) }, icon('refresh'), t('Refresh playlists')))),
    S.update && h('div', { class: 'card notice update', role: 'status' }, icon('download'), h('span', {}, t('BuketMatik {version} is available.', { version: S.update })),
      h('button', { class: 'btn btn-sm', onclick: () => go('system') }, t('Update'))),
    problems.length
      ? h('div', { class: 'card notice warn', role: 'status' },
        h('div', { class: 'notice-head' }, icon('alert'), h('strong', {}, t('Needs attention'))),
        h('ul', {}, problems.map((p) => h('li', {}, h('span', {}, p), fixes[p] && fixButton(fixes[p])))))
      : !empty && h('div', { class: 'card notice ok', role: 'status' }, icon('check'), h('span', {}, t('Everything looks fine.'))),
    h('div', { class: 'tiles' },
      tile('link', t('Playlists'), String(S.sources.length),
        sum.subscription || (empty ? t('None yet') : sum.lastRefreshText ? t('Updated {when}', { when: sum.lastRefreshText }) : channelsWord(S.sources.reduce((n, s) => n + (s.channelCount || 0), 0))), '', () => go('sources')),
      tile('list', t('My lists'), String(S.bouquets.length), channelsWord(sum.channels || 0), '', () => go('lists')),
      tile('tv', t('On the TV'), S.dirty ? t('Changes are waiting') : sum.lastApplyText ? t('Up to date') : t('Not sent yet'),
        sum.lastApplyText ? t('Sent {when}', { when: sum.lastApplyText }) : '', S.dirty || sum.lastApplyError ? 'warn' : sum.lastApplyText ? 'ok' : ''),
      tile('pulse', t('Programme guide'), S.epg && S.epg.wanted ? `${S.epg.matched} / ${S.epg.wanted}` : '—',
        noImporter ? t('EPGImport is missing on the receiver') : sum.epgText || '', noImporter ? 'warn' : '', () => (S.epg && S.epg.wanted > S.epg.matched ? go('settings', 'guide') : go('settings'))),
      tile('play', t('Player'), player || String(st), `${st}${playerMissing ? ` · ${t('falls back to 4097')}` : ''}`, playerMissing ? 'warn' : '', () => go('settings')),
      tile('cpu', t('System'), `BuketMatik ${S.version}`, S.update ? t('Version {version} is available', { version: S.update }) : t('Receiver, backup, updates, log'), S.update ? 'warn' : '', () => go('system'))),
    empty && h('div', { class: 'card section-card' },
      h('h2', {}, t('Quick start')),
      h('ol', { class: 'steps' },
        h('li', {}, t('Add your provider’s playlist: a link, a file, Xtream login or a Stalker portal with its MAC address.')),
        h('li', {}, t('BuketMatik loads the channels, makes one list per group and sends them to the TV by itself.')),
        h('li', {}, t('On the TV, press the channel list button and choose a list.'))),
      h('div', { class: 'actions' },
        h('button', { class: 'btn btn-primary', onclick: () => go('sources', 'new') }, icon('plus'), t('Add playlist')),
        h('button', { class: 'btn', onclick: () => pickSettingsFile() }, icon('upload'), t('Import settings file')),
        h('button', { class: 'btn', onclick: () => go('system') }, icon('refresh'), t('Restore a backup')))));
}

// ---------------------------------------------------------------- settings file

// The same file as /etc/buketmatik/config.xml: loaded here it is kept and
// applied at once, and any receiver's setup can be saved as one.
function pickSettingsFile() {
  const input = h('input', { type: 'file', accept: '.xml,application/xml,text/xml' });
  input.hidden = true;
  input.addEventListener('change', async () => {
    const file = input.files[0];
    input.remove();
    if (!file) return;
    try {
      const res = await fetch('/api/config', { method: 'POST', headers: { 'Content-Type': 'application/xml' }, body: file });
      const data = await res.json().catch(() => null);
      if (!res.ok) throw requestError(res, data);
      toast(t('Settings imported: the playlists are refreshed and sent to the TV.'));
      await refreshState();
    } catch (e) { fail(e); }
  });
  document.body.append(input);
  input.click();
}

function settingsFileCard() {
  return h('div', { class: 'card section-card' },
    h('h2', {}, t('Settings file (import / export)')),
    h('p', { class: 'hint' }, t('Export downloads all playlists, automatic lists and settings of this receiver as buketmatik-config.xml. Import it on the next receiver, or here after editing it.')),
    h('p', { class: 'hint' }, t('Everything can also be entered by hand on these pages. An import adds and updates the playlists in the file; playlists added by hand stay.'), ' ',
      tx('Lists you made by hand are not in this file: for those, use the {backup}.', { backup: h('a', { href: '#/system' }, t('backup under System')) })),
    h('p', { class: 'hint warn-text' }, t('The file contains MAC addresses and passwords: keep it private.')),
    h('div', { class: 'actions' },
      h('a', { class: 'btn btn-primary', href: '/api/config/export', download: 'buketmatik-config.xml' }, icon('download'), t('Export (download)')),
      h('button', { class: 'btn', onclick: () => pickSettingsFile() }, icon('upload'), t('Import'))));
}

// Language of the web interface and the TV, kept in the settings file.
function languageCard() {
  const select = h('select', {},
    [['', t('Same as the receiver’s menu')], ['tr', 'Türkçe'], ['de', 'Deutsch'], ['en', 'English']]
      .map(([v, label]) => h('option', { value: v, selected: v === langOverride }, label)));
  select.addEventListener('change', async () => {
    select.disabled = true;
    try {
      await api.put('/api/language', { language: select.value || 'auto' });
      location.reload();
    } catch (e) { fail(e); select.disabled = false; }
  });
  return h('div', { class: 'card section-card' },
    h('h2', {}, t('Language')),
    h('div', { class: 'field' }, h('label', {}, t('Language of this page and the TV plugin')), select,
      h('p', { class: 'hint' }, t('Saved as <language> in the settings file; the playlists stay as they are.'))));
}

function translatePage() {
  const tabs = { home: t('Overview'), channels: t('Channels'), lists: t('My lists'), sources: t('Playlists'), settings: t('Settings'), system: t('System') };
  for (const a of document.querySelectorAll('.nav a')) {
    if (tabs[a.dataset.tab]) a.replaceChildren(icon(a.dataset.icon), tabs[a.dataset.tab]);
  }
  const loading = $('#view > .loading');
  if (loading) loading.textContent = t('Loading…');
}

// Keeps trying: the receiver may still be starting.
async function start() {
  try {
    await refreshState(false);
  } catch (e) {
    $('#view').replaceChildren(emptyState(t('No connection to BuketMatik'), t('Check that the receiver is on and the tablet is on the same Wi-Fi network.'),
      h('button', { class: 'btn btn-primary', onclick: () => location.reload() }, t('Retry'))));
    setTimeout(start, 5000);
    return;
  }
  render();
  pollState();
  pollBox();
}

(async function boot() {
  await loadLanguage();
  translatePage();
  initTheme();
  start();
})();
