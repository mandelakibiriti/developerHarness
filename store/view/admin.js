// The People page: invites and account controls. Requests carry a header that
// another site cannot add, so the browser's saved store password cannot be
// used against this page from elsewhere.
(() => {
  const $ = (id) => document.getElementById(id);
  const toast = (m) => { const t = $('toast'); t.textContent = m; t.classList.add('show'); clearTimeout(toast.t); toast.t = setTimeout(() => t.classList.remove('show'), 2200); };
  const when = (s) => (s ? s.replace('T', ' ').replace(/:\d\dZ$/, '').replace('Z', '') : 'never');
  const cell = (text, cls) => { const td = document.createElement('td'); td.textContent = text; if (cls) td.className = cls; return td; };
  const btn = (label, onclick, cls = 'btn small') => { const b = document.createElement('button'); b.type = 'button'; b.className = cls; b.textContent = label; b.addEventListener('click', onclick); return b; };

  async function call(path, body) {
    const r = await fetch('/api/admin/' + path, { method: body ? 'POST' : 'GET', credentials: 'same-origin',
      headers: body ? { 'Content-Type': 'application/json', 'X-Harness-Admin': '1' } : {}, body: body ? JSON.stringify(body) : undefined });
    const out = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(out.error || 'Request failed (' + r.status + ')');
    return out;
  }

  async function act(u, action, extra = {}) {
    try { await call('user', { id: u.id, action, ...extra }); toast({ disable: 'Disabled', enable: 'Enabled', revoke: 'Signed out everywhere', 'reset-2fa': 'Authenticator reset', delete: 'Deleted' }[action]); load(); }
    catch (e) { toast(e.message); }
  }

  let deleting = null;
  $('del-cancel').addEventListener('click', () => $('del').close());
  $('del-form').addEventListener('submit', (e) => {
    e.preventDefault();
    if ($('del-confirm').value.trim() !== deleting.username) { $('del-confirm').setCustomValidity('Type the name exactly'); $('del-confirm').reportValidity(); return; }
    $('del').close(); act(deleting, 'delete', { username: deleting.username });
  });
  $('del-confirm').addEventListener('input', (e) => e.target.setCustomValidity(''));

  async function load() {
    let d;
    try { d = await call('users'); } catch (e) { toast(e.message); return; }
    $('count').textContent = d.users.length + (d.users.length === 1 ? ' account' : ' accounts');
    $('users').replaceChildren(...(d.users.length ? d.users.map((u) => {
      const tr = document.createElement('tr');
      const status = document.createElement('td');
      const chip = document.createElement('span'); chip.className = 'chip';
      chip.textContent = u.disabled ? 'Disabled' : u.locked ? 'Locked for 15 min' : 'Active';
      status.append(chip);
      if (u.two_factor) { const c2 = document.createElement('span'); c2.className = 'chip'; c2.textContent = '2FA'; status.append(' ', c2); }
      const acts = document.createElement('td'); const wrap = document.createElement('div'); wrap.className = 'row'; acts.append(wrap);
      wrap.append(btn('Sign out everywhere', () => act(u, 'revoke'), 'btn small ghost'),
        ...(u.two_factor ? [btn('Reset 2FA', () => act(u, 'reset-2fa'), 'btn small ghost')] : []),
        btn(u.disabled ? 'Enable' : 'Disable', () => act(u, u.disabled ? 'enable' : 'disable'), 'btn small ghost'),
        btn('Delete', () => { deleting = u; $('del-name').textContent = u.username; $('del-confirm').value = ''; $('del').showModal(); }, 'btn small ghost danger'));
      tr.append(cell(u.username), status, cell(when(u.created_at)), cell(when(u.last_login)), cell(String(u.sessions), 'num'), cell(String(u.sync_tokens), 'num'), acts);
      return tr;
    }) : [Object.assign(document.createElement('tr'), { innerHTML: '<td colspan="7" class="empty">No accounts yet. Invite yourself first to start your own planner.</td>' })]));
    $('invites').replaceChildren(...(d.invites.length ? d.invites.map((i) => {
      const tr = document.createElement('tr'); const a = document.createElement('td');
      a.append(btn('Cancel', async () => { try { await call('user', { action: 'cancel-invite', username: i.username }); toast('Invite cancelled'); load(); } catch (e) { toast(e.message); } }, 'btn small ghost'));
      tr.append(cell(i.username), cell(when(i.created_at)), cell(when(i.expires_at)), a); return tr;
    }) : [Object.assign(document.createElement('tr'), { innerHTML: '<td colspan="4" class="empty">None.</td>' })]));
    $('audit').replaceChildren(...d.audit.map((a) => { const tr = document.createElement('tr'); tr.append(cell(when(a.at)), cell(a.actor), cell(a.action), cell(a.target || '')); return tr; }));
  }

  $('invite').addEventListener('submit', async (e) => {
    e.preventDefault(); $('inv-err').textContent = '';
    try {
      const r = await call('invite', { username: $('name').value.trim().toLowerCase() });
      $('link-text').textContent = location.origin + '/planner/#invite=' + r.token; // a fragment: never sent to the server or in referrers
      $('link').hidden = false; $('name').value = ''; load();
    } catch (x) { $('inv-err').textContent = x.message; }
  });
  $('copy').addEventListener('click', async () => { await navigator.clipboard.writeText($('link-text').textContent); toast('Copied'); });
  load();
})();
