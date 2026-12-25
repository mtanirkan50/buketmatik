// The System page: what used to need a shell on the receiver. Everything it
// shows comes from /api/system, which also asks for the password on the
// receiver itself (server/system.go).

export function systemUI({ h, api, icon, spinner, toast, fail, openModal, confirmDialog, pageSwitch, upload, applied, state, locale, t, tx, num, when }) {
  let sys = null; // the last answers
  let upd = null;

  const size = (bytes) => (bytes >= 1 << 30 ? `${num(bytes / (1 << 30))} GB` : `${Math.round(bytes / (1 << 20))} MB`);
  function duration(seconds) {
    const minutes = Math.floor(seconds / 60), hours = Math.floor(minutes / 60), days = Math.floor(hours / 24);
    if (days) return t('{days} d {hours} h', { days, hours: hours % 24 });
    if (hours) return t('{hours} h {minutes} min', { hours, minutes: minutes % 60 });
    return t('{n} min', { n: minutes });
  }
  const facts = (rows) => h('div', { class: 'kv-list' }, rows.filter((r) => r && r[1]).map(([label, value]) =>
    h('div', { class: 'kv' }, h('span', { class: 'kv-label' }, label), h('span', {}, value))));
  const line = (kind, name, ...text) => h('div', { class: `status-line ${kind}` }, name === 'spinner' ? spinner() : name && icon(name), h('span', {}, text));
  const warning = (text, ...actions) => h('div', { class: 'warn-box' }, icon('alert'), h('div', {}, h('div', {}, text), actions.length > 0 && h('div', { class: 'actions' }, actions)));
  const notHere = () => !sys.service.canManage && h('p', { class: 'hint' }, t('This works only on a receiver.'));

  // A card that is drawn again only when what it shows has changed, so the
  // page's regular questions do not take the focus or close an open menu.
  function live(pick, draw, el = h('div', { class: 'card section-card' })) {
    let shown;
    const paint = () => {
      const now = JSON.stringify(pick());
      if (now === shown) return;
      shown = now;
      const key = el.contains(document.activeElement) && document.activeElement.getAttribute('data-key');
      const open = [...el.querySelectorAll('details')].map((d) => d.open);
      el.replaceChildren(...h('div', {}, draw()).childNodes);
      [...el.querySelectorAll('details')].forEach((d, i) => { if (open[i]) d.open = true; });
      for (const log of el.querySelectorAll('.log')) log.scrollTop = log.scrollHeight;
      const again = key && el.querySelector(`[data-key="${key}"]`);
      if (again) again.focus({ preventScroll: true });
    };
    paint();
    return { el, paint };
  }

  // Runs what a button starts and keeps it from being pressed twice.
  const button = (key, name, label, action, kind = '', disabled = false) => {
    const btn = h('button', { class: `btn ${kind}`, 'data-key': key, disabled, onclick: async () => {
      btn.disabled = true;
      try { await action(); } catch (e) { fail(e); }
      btn.disabled = false;
    } }, icon(name), label);
    return btn;
  };

  async function ask() {
    [sys, upd] = await Promise.all([api.get('/api/system'), api.get('/api/system/update')]);
  }

  // Changes single settings; the others stay as they are.
  async function set(values) {
    await api.put('/api/settings', values);
    await applied();
    toast(t('Settings saved'));
  }

  // The service starts again: wait for the new one, then load the page anew.
  function comeBack(title, address) {
    const note = h('p', { class: 'hint' }, t('This takes up to a minute. The page comes back by itself.'));
    openModal(title, h('div', {}, h('div', { class: 'loading' }, spinner()), note));
    const started = sys && sys.service.started;
    const until = Date.now() + 180000;
    const look = async () => {
      try {
        if (address) {
          await fetch(address, { mode: 'no-cors' }); // fails until it is there
          location.href = address;
          return;
        }
        const res = await fetch('/api/system');
        const now = res.ok ? await res.json() : null;
        if (res.status === 401 || (now && now.service.started !== started)) { location.reload(); return; }
      } catch (e) { /* not there yet */ }
      if (Date.now() < until) setTimeout(look, 1500);
      else note.textContent = t('BuketMatik does not answer. Check the receiver, then load this page again.');
    };
    setTimeout(look, 2000);
  }

  // ---- what other pages use too ----

  // Restarts Enigma2, never a recording without asking.
  async function restartGUI() {
    if (!await confirmDialog(t('Restart the receiver’s interface?'), t('The TV shows no picture for about half a minute. BuketMatik keeps running.'), t('Restart'), false)) return false;
    for (let force = false; ; force = true) {
      try {
        await api.post('/api/system/restart-gui', { force });
        toast(t('The interface restarts. The TV is back in about half a minute.'));
        return true;
      } catch (e) {
        if (force || !(e.data && (e.data.recording || e.data.ask))) { fail(e); return false; }
        const text = e.data.recording
          ? t('A recording is running. Restarting the interface ends it.')
          : t('BuketMatik cannot see whether a recording is running. Restarting the interface would end it.');
        if (!await confirmDialog(t('Restart anyway?'), text, t('Restart anyway'))) return false;
      }
    }
  }

  async function showAllLists() {
    await api.post('/api/system/tv', { action: 'all-lists' });
    toast(t('The receiver shows all lists now'));
  }

  async function installHelper(id) {
    await api.post(`/api/system/packages/${id}/install`);
    toast(t('The installation is running'));
  }

  // ---- new versions ----

  const MODES = () => [['notify', t('Tell me when there is one')], ['install', t('Install it by itself at night')], ['off', t('Never look')]];

  function drawUpdate() {
    const job = upd.job || {};
    const mode = h('select', { 'data-key': 'update-mode', onchange: () => set({ autoUpdate: mode.value }).catch(fail) },
      MODES().map(([v, label]) => h('option', { value: v, selected: v === upd.mode }, label)));
    let status;
    if (upd.running) {
      status = [line('', 'spinner', job.state === 'installing'
        ? t('Version {version} is being installed. BuketMatik starts again by itself.', { version: job.to })
        : t('Downloading version {version}: {percent} %', { version: job.to || upd.latest, percent: job.percent || 0 })),
      h('p', { class: 'hint' }, t('Playlists, lists and settings stay. Leave the receiver switched on.'))];
    } else {
      status = [
        job.state === 'failed' && h('div', { class: 'form-error' }, t('The update to {version} did not work: {error}', { version: job.to, error: job.error || '?' })),
        job.state === 'done' && line('ok', 'check', t('Updated from {from} to {to}', { from: job.from, to: job.to })),
        upd.available ? line('warn', 'alert', t('Version {version} is available', { version: upd.latest }))
          : upd.latest && job.state !== 'done' && line('ok', 'check', t('This is the newest version')),
        upd.error ? line('error', 'alert', t('The last look for a new version failed: {error}', { error: upd.error }))
          : upd.checkedAt && line('', '', t('Looked for a new version {when}', { when: when(upd.checkedAt) })),
        upd.available && !upd.asset && h('p', { class: 'hint' }, t('This receiver has neither opkg nor dpkg: install the update the way you installed BuketMatik.')),
      ];
    }
    return [
      h('h2', {}, `BuketMatik ${upd.current}`),
      status,
      h('div', { class: 'actions' },
        upd.available && upd.asset && button('update', 'download', t('Install version {version}', { version: upd.latest }), async () => { upd = await api.post('/api/system/update'); paintAll(); }, 'btn-primary', upd.running),
        button('check', 'refresh', t('Look for a new version'), async () => { upd = await api.post('/api/system/update/check'); paintAll(); }, '', upd.running),
        upd.notesUrl && upd.available && h('a', { class: 'btn', href: upd.notesUrl, target: '_blank', rel: 'noopener noreferrer' }, icon('link'), t('What is new'))),
      h('div', { class: 'field', style: 'margin:16px 0 0' }, h('label', {}, t('New versions')), mode,
        h('p', { class: 'hint' }, t('An update that does not start is undone by itself.'))),
    ];
  }

  // ---- the receiver ----

  function drawReceiver() {
    const { receiver: r, software: s, memory: m, tv } = sys;
    return [
      h('h2', {}, t('Receiver')),
      sys.clock.wrong && warning(t('The clock is wrong. Playlists and the guide cannot be loaded until it is right: connect a satellite signal or switch on network time in the receiver’s settings.')),
      tv.pluginOld && warning(t('The TV still runs the plugin from before the update. It changes when the interface restarts.')),
      tv.oneListOnly && warning(t('The receiver shows only one list on the TV instead of all.'), button('all-lists', 'list', t('Show all lists'), showAllLists, 'btn-sm')),
      !tv.plugin && !tv.pluginOld && warning(t('The BuketMatik plugin on the TV has not answered yet. It is loaded when the receiver’s interface restarts.')),
      facts([
        [t('Receiver'), [r.brand, r.model || r.machine].filter(Boolean).join(' ')],
        [t('Image'), [r.image, r.imageVersion].filter(Boolean).join(' ')],
        [t('TV plugin'), tv.plugin ? t('connected, version {version}', { version: tv.pluginVersion || '?' }) : t('not connected')],
        ['Enigma2', [s.enigma, s.python && `Python ${s.python}`].filter(Boolean).join(' · ')],
        [t('Processor'), [r.cpu, r.arch].filter(Boolean).join(' · ')],
        [t('System'), [r.kernel && `Linux ${r.kernel}`, r.packages, r.init].filter(Boolean).join(' · ')],
        [t('Screen'), s.screen],
        [t('Memory'), m.total > 0 && t('{free} of {total} free', { free: size(m.available), total: size(m.total) })],
        [t('Switched on for'), sys.uptime > 0 && duration(sys.uptime)],
      ]),
      h('div', { class: 'actions' },
        button('gui', 'power', t('Restart interface'), restartGUI, tv.pluginOld || !tv.plugin ? 'btn-primary' : ''),
        button('message', 'send', t('Show a test message on the TV'), async () => {
          await api.post('/api/system/tv', { action: 'message' });
          toast(t('The message is on the TV'));
        })),
    ];
  }

  // ---- plugins of the image ----

  function helperText(id) {
    return id === 'epgimport'
      ? t('EPGImport brings the programme guide into the TV.')
      : t('ServiceApp brings more players (5001 and 5002) for channels that stutter or do not start.');
  }

  function drawHelpers() {
    const { manager, items, players, job } = sys.helpers;
    const running = !!job && job.state === 'running';
    return [
      h('h2', {}, t('Helper plugins')),
      h('p', { class: 'hint' }, t('They come from the image’s own feed. BuketMatik installs them by itself after the first start when it can.')),
      items.map((p) => h('div', { class: 'helper' },
        h('div', { class: 'row-main' },
          line(p.installed ? 'ok' : 'warn', p.installed ? 'check' : 'alert', `${p.id === 'epgimport' ? 'EPGImport' : 'ServiceApp'}: `, p.installed ? t('installed') : t('missing')),
          h('p', { class: 'hint' }, helperText(p.id),
            p.id === 'serviceapp' && p.installed && players.length > 0 ? ` ${t('Players found: {players}', { players: players.join(', ') })}` : '')),
        !p.installed && button(`install-${p.id}`, 'download', t('Install'), async () => { await installHelper(p.id); await ask(); paintAll(); }, 'btn-sm', running || !manager))),
      !manager && h('p', { class: 'hint' }, t('This receiver has neither opkg nor dpkg: install them with the image’s own plugin menu.')),
      job && h('div', { class: 'job' },
        running ? line('', 'spinner', t('Installing {name}…', { name: job.item }))
          : job.state === 'failed' ? h('div', { class: 'form-error' }, job.error)
            : line('ok', 'check', t('{name} is installed', { name: job.item })),
        job.state === 'done' && items.some((p) => p.id === job.item && p.restart) && warning(t('The TV finds the new players after the interface was restarted.'), button('gui-job', 'power', t('Restart interface'), restartGUI, 'btn-sm')),
        job.output.length > 0 && h('details', { class: 'howto', open: job.state === 'failed' }, h('summary', {}, t('What the installation said')), h('pre', { class: 'log' }, job.output.join('\n')))),
    ];
  }

  // ---- storage ----

  const PLACES = () => ({ data: t('Settings and playlists'), cache: t('Files of the programme guide'), picons: t('Channel logos'), tmp: t('Temporary files') });

  function drawStorage() {
    return sys.storage.map((s) => {
      const used = Math.min(100, Math.round(((s.total - s.free) * 100) / s.total));
      return h('div', { class: `storage ${s.low ? 'low' : ''}` },
        h('div', { class: 'storage-head' }, h('strong', {}, PLACES()[s.name] || s.name), h('span', {}, t('{free} of {total} free', { free: size(s.free), total: size(s.total) }))),
        h('div', { class: 'meter', role: 'img', 'aria-label': t('{n} % used', { n: used }) }, h('span', { style: `width:${used}%` })),
        h('div', { class: 'row-sub' }, s.dir),
        s.low && h('div', { class: 'status-line error' }, icon('alert'), t('Almost full')));
    });
  }

  function drawCacheFolder() {
    const dir = h('input', { type: 'text', value: state().settings.cacheDir || '', placeholder: sys.service.cacheDir, autocomplete: 'off', autocapitalize: 'off', spellcheck: 'false', 'aria-label': t('Another folder for the guide files') });
    return h('details', { class: 'howto' }, h('summary', {}, t('Another folder for the guide files')),
      h('div', { class: 'field', style: 'margin-top:10px' }, dir,
        h('p', { class: 'hint' }, t('Usually leave this empty: BuketMatik uses a disk or stick when the receiver’s own storage is small. A change needs a restart of BuketMatik.'))),
      h('div', { class: 'actions' }, button('cache-save', 'check', t('Save and restart'), async () => {
        await set({ cacheDir: dir.value.trim() });
        await restart();
      }, 'btn-sm', !sys.service.canManage)));
  }

  // The measured part changes every few seconds, the folder's field must not.
  function storageCard() {
    const bars = live(() => sys.storage.map((s) => [s.name, s.dir, size(s.free), s.low]), drawStorage, h('div', {}));
    const folder = live(() => [state().settings.cacheDir, sys.service.cacheDir, sys.service.canManage], drawCacheFolder, h('div', {}));
    return { el: h('div', { class: 'card section-card' }, h('h2', {}, t('Storage')), bars.el, folder.el), paint() { bars.paint(); folder.paint(); } };
  }

  // ---- backup ----

  function drawBackup() {
    const keep = h('input', { type: 'checkbox', checked: state().settings.keepCopy, 'data-key': 'keep', onchange: () => set({ keepCopy: keep.checked }).catch(fail) });
    const restore = () => {
      const input = h('input', { type: 'file', accept: '.zip,application/zip', hidden: true });
      input.addEventListener('change', async () => {
        const file = input.files[0];
        input.remove();
        if (!file || !await confirmDialog(t('Restore this backup?'), t('“{name}” replaces all playlists, lists and settings of this receiver.', { name: file.name }), t('Restore'))) return;
        try {
          const res = await upload('/api/system/restore', {}, file);
          if (res.restarting) comeBack(t('The backup is restored'));
          else toast(t('The backup is restored. Restart BuketMatik now.'));
        } catch (e) { fail(e); }
      });
      document.body.append(input);
      input.click();
    };
    return [
      h('h2', {}, t('Backup')),
      h('p', { class: 'hint' }, t('Everything in one file: playlists with their logins, all lists with your own order, the TV library and the settings. Restore it on this receiver or on another one.')),
      h('p', { class: 'hint warn-text' }, t('The file contains MAC addresses and passwords: keep it private.')),
      h('div', { class: 'actions' },
        h('a', { class: 'btn btn-primary', href: '/api/system/backup', download: '' }, icon('download'), t('Download backup')),
        h('button', { class: 'btn', 'data-key': 'restore', onclick: restore }, icon('upload'), t('Restore a backup'))),
      h('label', { class: 'check', style: 'margin-top:16px' }, keep,
        h('span', {}, t('Keep a copy in the image’s settings folder'), h('span', { class: 'hint', style: 'display:block;margin:2px 0 0' },
          t('The image’s own backup then includes BuketMatik: after a new image it finds its playlists and lists again.')))),
    ];
  }

  // ---- access ----

  function drawAccess() {
    const address = sys.service.address;
    const password = h('input', { type: 'password', autocomplete: 'new-password', minlength: 6, 'data-key': 'password' });
    const port = h('input', { type: 'number', min: 1024, max: 65535, value: sys.service.port, inputmode: 'numeric', 'data-key': 'port' });
    const save = async () => {
      if (!password.value.trim()) { password.focus(); return; }
      await api.put('/api/system/password', { new: password.value });
      password.value = '';
      toast(t('Password changed. Other devices have to log in again.'));
    };
    const random = async () => {
      if (!await confirmDialog(t('Make a new password?'), t('Other devices have to log in again. The TV shows the new password: Menu → Plugins → BuketMatik.'), t('Make a new one'), false)) return;
      const res = await api.put('/api/system/password', { random: true });
      const close = openModal(t('The new password'), h('p', { class: 'password' }, res.password), [h('button', { class: 'btn btn-primary', onclick: () => close() }, t('OK'))]);
    };
    const move = async () => {
      const n = Number(port.value);
      if (String(n) === String(sys.service.port)) return;
      const res = await api.put('/api/system/port', { port: n });
      const where = `${location.protocol}//${location.hostname}:${n}/#/system`;
      if (res.restarting) comeBack(t('New address: {address}', { address: `${location.hostname}:${n}` }), where);
      else toast(t('The new port is used after the next start of BuketMatik.'));
    };
    return [
      h('h2', {}, t('Access')),
      address && h('div', { class: 'access' },
        h('img', { class: 'qr', src: `/api/qr.png?size=320&for=${encodeURIComponent(address)}`, width: 132, height: 132, alt: t('QR code of the address') }),
        h('p', {}, tx('Address for phones, tablets and computers in the home network: {url}', { url: h('strong', {}, address) }))),
      h('div', { class: 'field' }, h('label', {}, t('New password (at least 6 characters)')),
        h('div', { class: 'inline' }, password, button('password-save', 'check', t('Save'), save)),
        h('p', { class: 'hint' }, t('Forgotten? The QR code in the BuketMatik plugin on the TV logs in without it.'))),
      h('div', { class: 'field' }, h('label', {}, t('Port')),
        h('div', { class: 'inline' }, port, button('port-save', 'check', t('Change'), move, '', !sys.service.canManage)),
        h('p', { class: 'hint' }, t('Only needed when another program uses the same one. The lists are sent to the TV again by themselves.'))),
      h('div', { class: 'actions' },
        button('random', 'key', t('Random password'), random),
        button('logout', 'back', t('Log out'), async () => { await api.post('/api/logout'); location.href = '/login'; })),
    ];
  }

  // ---- log ----

  function logCard() {
    const lines = h('pre', { class: 'log', tabindex: '0', 'aria-label': t('Log') });
    const box = h('details', { class: 'howto' }, h('summary', {}, t('Show the log')), lines);
    let next = 0;
    let waiting = false;
    const read = async () => {
      waiting = false;
      if (!box.open || !box.isConnected) return;
      try {
        const page = document.hidden ? { lines: [], next } : await api.get(`/api/system/log?after=${next}`);
        const end = lines.scrollHeight - lines.scrollTop - lines.clientHeight < 40;
        for (const l of page.lines) lines.append(h('span', { class: /error|failed|refused|cannot/i.test(l.text) ? 'bad' : null }, `${l.text}\n`));
        while (lines.children.length > 2000) lines.firstChild.remove();
        if (page.lines.length && end) lines.scrollTop = lines.scrollHeight;
        next = page.next;
      } catch (e) { /* the service restarts */ }
      if (!waiting) { waiting = true; setTimeout(read, 2500); }
    };
    box.addEventListener('toggle', () => { if (box.open && !waiting) read(); });
    return h('div', { class: 'card section-card' },
      h('h2', {}, t('Log and diagnostics')),
      h('p', { class: 'hint' }, t('For help with a problem, download the diagnostics and attach them to your report: receiver, image, log and settings, without passwords and MAC addresses.')),
      h('div', { class: 'actions' },
        h('a', { class: 'btn', href: '/api/system/diagnostics', download: '' }, icon('download'), t('Download diagnostics')),
        h('a', { class: 'btn', href: '/api/system/log/download', download: '' }, icon('file'), t('Download log'))),
      box);
  }

  // ---- restart, reset, remove ----

  async function restart() {
    await api.post('/api/system/restart');
    comeBack(t('BuketMatik restarts'));
  }

  function resetDialog() {
    const parts = [
      ['lists', t('Lists'), t('all lists; an empty “Favorites” stays')],
      ['playlists', t('Playlists'), t('with their logins and automatic lists; config.xml is set aside')],
      ['library', t('TV library'), t('favorites and recently watched of the catalog')],
      ['settings', t('Settings'), t('back to how they were after the installation')],
    ].map(([key, name, hint]) => ({ key, box: h('input', { type: 'checkbox' }), name, hint }));
    const go2 = h('button', { class: 'btn btn-danger solid', disabled: true, onclick: async () => {
      const what = {};
      for (const p of parts) what[p.key] = p.box.checked;
      go2.disabled = true;
      try {
        await api.post('/api/system/reset', what);
        close();
        toast(t('Done. The TV is up to date.'));
        await applied();
      } catch (e) { fail(e); go2.disabled = false; }
    } }, t('Remove'));
    const close = openModal(t('What should be removed?'), h('div', { class: 'check-list' },
      parts.map((p) => h('label', { class: 'check' }, p.box, h('span', {}, h('strong', {}, p.name), h('span', { class: 'hint', style: 'display:block;margin:0' }, p.hint)))),
      h('p', { class: 'hint' }, t('This cannot be undone. Download a backup first if you are not sure.'))),
    [h('button', { class: 'btn', onclick: () => close() }, t('Cancel')), go2]);
    for (const p of parts) p.box.addEventListener('change', () => { go2.disabled = !parts.some((x) => x.box.checked); });
  }

  function removeDialog() {
    const purge = h('input', { type: 'checkbox' });
    const yes = h('button', { class: 'btn btn-danger solid', onclick: async () => {
      yes.disabled = true;
      try { await api.post('/api/system/uninstall', { purge: purge.checked }); } catch (e) { fail(e); yes.disabled = false; return; }
      close();
      const note = h('p', {}, t('BuketMatik takes its lists off the TV and removes itself…'));
      const wait = h('div', { class: 'loading' }, spinner());
      openModal(t('Remove BuketMatik'), h('div', {}, wait, note));
      let silent = 0;
      const look = async () => {
        try { await fetch('/api/lang'); silent = 0; } catch (e) { silent++; }
        if (silent < 3) { setTimeout(look, 2000); return; }
        wait.remove();
        note.textContent = t('BuketMatik is removed. You can close this page.');
      };
      setTimeout(look, 4000);
    } }, t('Remove'));
    const close = openModal(t('Remove BuketMatik from the receiver?'), h('div', {},
      h('p', {}, t('Its lists, logos and guide source disappear from the TV. Other lists and plugins stay.')),
      h('label', { class: 'check', style: 'margin:16px 0' }, purge, h('span', {}, t('Also delete playlists, lists and settings'),
        h('span', { class: 'hint', style: 'display:block;margin:2px 0 0' }, t('Otherwise they come back when BuketMatik is installed again.'))))),
    [h('button', { class: 'btn', onclick: () => close() }, t('Cancel')), yes]);
  }

  function drawService() {
    const s = sys.service;
    const off = !s.canManage;
    return [
      h('h2', {}, t('Service')),
      facts([
        [t('Running for'), duration(s.uptime)],
        [t('Memory'), `${Math.round(s.memoryMB)} MB`],
        [t('Data folder'), s.dataDir],
        [t('Next playlist update'), sys.refresh.next ? new Date(sys.refresh.next).toLocaleString(locale(), { weekday: 'long', hour: '2-digit', minute: '2-digit' }) : t('switched off')],
      ]),
      notHere(),
      h('div', { class: 'actions' },
        button('restart', 'refresh', t('Restart BuketMatik'), restart, '', off),
        h('button', { class: 'btn', 'data-key': 'reset', onclick: resetDialog }, icon('trash'), t('Reset…')),
        h('button', { class: 'btn btn-danger', 'data-key': 'remove', disabled: off, onclick: removeDialog }, icon('x'), t('Remove BuketMatik…'))),
    ];
  }

  // ---- the page ----

  let cards = [];
  function paintAll() { for (const c of cards) c.paint(); }

  async function view() {
    await ask();
    const minutes = (s) => Math.floor(s / 60);
    cards = [
      live(() => upd, drawUpdate),
      live(() => [sys.receiver, sys.software, sys.tv.plugin, sys.tv.pluginOld, sys.tv.pluginVersion, sys.tv.oneListOnly, sys.clock.wrong, minutes(sys.uptime), size(sys.memory.available)], drawReceiver),
      live(() => sys.helpers, drawHelpers),
      storageCard(),
      live(() => [state().settings.keepCopy], drawBackup),
      live(() => [sys.service.address, sys.service.port, sys.service.canManage], drawAccess),
      { el: logCard(), paint() {} },
      live(() => [minutes(sys.service.uptime), sys.refresh.next, sys.service.canManage], drawService),
    ];
    const section = h('section', { class: 'system' },
      h('div', { class: 'view-head' }, h('h1', {}, t('System'))),
      pageSwitch('system'),
      cards.map((c) => c.el));
    const mine = cards;
    const poll = () => {
      const hurry = (upd && upd.running) || (sys.helpers.job && sys.helpers.job.state === 'running');
      setTimeout(async () => {
        if (cards !== mine || !section.isConnected) return;
        // A dialog belongs to what the page shows: leave it alone.
        if (!document.hidden && !document.querySelector('.modal-overlay')) {
          try {
            await ask();
            if (cards === mine) paintAll();
          } catch (e) { /* the service restarts, or the network is gone */ }
        }
        poll();
      }, hurry ? 2000 : 8000);
    };
    poll();
    return section;
  }

  return { view, restartGUI, showAllLists, installHelper };
}
