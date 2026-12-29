// The Backups page: lists what each harness has backed up, and opens one in the browser with the key typed here.
(() => {
  const $ = (id) => document.getElementById(id);
  const el = (tag, text, cls) => { const e = document.createElement(tag); if (text != null) e.textContent = text; if (cls) e.className = cls; return e; };
  const when = (s) => s.replace('T', ' ').replace(/:\d\dZ$/, '').replace('Z', '');
  const kb = (n) => (n < 1024 ? n + ' B' : n < 1 << 20 ? (n / 1024).toFixed(1) + ' KB' : (n / (1 << 20)).toFixed(1) + ' MB');
  const toast = (m) => { const t = $('toast'); t.textContent = m; t.classList.add('show'); clearTimeout(toast.t); toast.t = setTimeout(() => t.classList.remove('show'), 2400); };
  const get = async (path) => { const r = await fetch(path, { credentials: 'same-origin' }); if (!r.ok) throw new Error('Request failed (' + r.status + ')'); return r; };
  let project = '', picked = null, archive = null;

  async function pick(p) {
    project = p; picked = null; archive = null; $('reader').hidden = true; $('go').disabled = true;
    $('which').textContent = p;
    const list = await (await get('/api/backups/' + encodeURIComponent(p))).json();
    $('backups').replaceChildren(...(list.length ? list.map((b) => {
      const tr = el('tr'), act = el('td'), radio = el('input');
      radio.type = 'radio'; radio.name = 'bk'; radio.id = 'bk' + b.id; radio.setAttribute('aria-label', 'Backup made ' + when(b.at));
      radio.onchange = () => { picked = b; $('go').disabled = false; $('curl').textContent = 'curl -u any:$HARNESS_STORE_TOKEN ' + location.origin + '/api/backups/' + encodeURIComponent(p) + '/' + b.id + ' -o backup.hbk'; };
      act.append(radio);
      tr.append(el('td', when(b.at)), el('td', kb(b.size), 'num'), act);
      return tr;
    }) : [Object.assign(el('tr'), { innerHTML: '<td colspan="3" class="empty">None.</td>' })]));
    if (list.length) { document.querySelector('#backups input').click(); }
  }

  async function load() {
    let ps;
    try { ps = await (await get('/api/backups')).json(); } catch (e) { toast(e.message); return; }
    $('count').textContent = ps.length + (ps.length === 1 ? ' project' : ' projects');
    $('projects').replaceChildren(...(ps.length ? ps.map((p) => {
      const li = el('li'), a = el('button', p.project, 'linkish');
      a.type = 'button'; a.onclick = () => pick(p.project).catch((e) => toast(e.message));
      li.append(a, el('span', p.count + ' · ' + kb(p.bytes) + ' · ' + when(p.latest), 'meta small'));
      return li;
    }) : [el('li', 'No backups yet. In a harness, Settings › History and backups › Back up now.', 'empty')]));
  }

  const show = (hits) => $('hits').replaceChildren(...(hits.length ? hits.map((h) => {
    const li = el('li'); li.append(el('span', h.kind === 'chats' ? 'chat' : 'event', 'chip'), el('code', JSON.stringify(h.item).slice(0, 400)));
    return li;
  }) : [el('li', 'Nothing matches.', 'empty')]));

  $('open').addEventListener('submit', async (e) => {
    e.preventDefault(); $('err').textContent = ''; if (!picked) return;
    $('go').disabled = true;
    try {
      const sealed = await (await get('/api/backups/' + encodeURIComponent(project) + '/' + picked.id)).arrayBuffer();
      archive = await HarnessBackup.openBackup(sealed, project, $('key').value);
      $('key').value = '';
      $('summary').textContent = 'Made ' + when(archive.made && !archive.made.startsWith('0001') ? archive.made : picked.at) + ': ' + (archive.chats || []).length + ' chats, ' + (archive.events || []).length + ' events.';
      $('reader').hidden = false; show(HarnessBackup.search(archive, ''));
    } catch (x) { $('err').textContent = x.message; archive = null; $('reader').hidden = true; }
    $('go').disabled = false;
  });
  $('find').addEventListener('submit', (e) => { e.preventDefault(); if (archive) show(HarnessBackup.search(archive, $('q').value)); });
  $('dl').addEventListener('click', () => {
    if (!archive) return;
    const a = el('a'); a.href = URL.createObjectURL(new Blob([JSON.stringify(archive, null, 2)], { type: 'application/json' }));
    a.download = project + '-' + (archive.made || 'backup').slice(0, 10) + '.json'; a.click(); setTimeout(() => URL.revokeObjectURL(a.href), 1000);
    toast('Downloaded: this file is not encrypted');
  });
  load();
})();
