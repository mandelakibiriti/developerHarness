// The planner: day, week, month and year plans across work, learning,
// fitness and budget, run like a small business with yourself as the
// business. Everything is encrypted in this browser before it is saved
// (vault.js); the server holds ciphertext it cannot read.
//
// Text from the planner is only ever set as textContent, never as HTML.
import * as V from '/vault.js';

const AREAS = [
  { id: 'work', name: 'Work' },
  { id: 'learning', name: 'Learning' },
  { id: 'fitness', name: 'Fitness' },
  { id: 'budget', name: 'Budget' },
];
const AREA = Object.fromEntries(AREAS.map((a) => [a.id, a]));
const DEFAULT_TARGETS = { work: 40, learning: 6, fitness: 4, budget: 1 }; // hours a week
const app = document.getElementById('app');
const S = { user: '', dataKey: null, version: 0, data: null, view: 'overview', date: today(), pending: [], saving: false, saveState: '' };

// ---------- tiny DOM helpers ----------
function h(tag, attrs = {}, ...kids) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v == null || v === false) continue;
    if (k === 'class') el.className = v;
    else if (k.startsWith('on')) el.addEventListener(k.slice(2), v);
    else if (k === 'text') el.textContent = v;
    else el.setAttribute(k, v === true ? '' : v);
  }
  for (const kid of kids.flat()) if (kid != null && kid !== false) el.append(kid.nodeType ? kid : document.createTextNode(String(kid)));
  return el;
}
const svg = (path) => { const s = document.createElementNS('http://www.w3.org/2000/svg', 'svg'); s.setAttribute('width', '16'); s.setAttribute('height', '16'); s.setAttribute('viewBox', '0 0 24 24'); s.setAttribute('fill', 'none'); s.setAttribute('stroke', 'currentColor'); s.setAttribute('stroke-width', '2'); s.setAttribute('stroke-linecap', 'round'); s.setAttribute('aria-hidden', 'true'); const p = document.createElementNS('http://www.w3.org/2000/svg', 'path'); p.setAttribute('d', path); s.append(p); return s; };
const ICON = { plus: 'M12 5v14M5 12h14', check: 'M5 12l5 5 9-11', x: 'M6 6l12 12M18 6L6 18', left: 'M15 6l-6 6 6 6', right: 'M9 6l6 6-6 6', trash: 'M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13' };
function toast(msg) { const t = document.getElementById('toast'); t.textContent = msg; t.classList.add('show'); clearTimeout(toast.t); toast.t = setTimeout(() => t.classList.remove('show'), 2200); }
function areaDot(id) { return h('span', { class: 'area-dot a-' + id, 'aria-hidden': 'true' }); }
function field(label, input, hint, id) {
  input.id = input.id || id || 'f-' + Math.random().toString(36).slice(2, 8);
  return h('div', { class: 'field' }, h('label', { for: input.id }, label), input, hint ? h('span', { class: 'hint' }, hint) : null);
}
function busy(btn, on) { btn.toggleAttribute('disabled', on); btn.setAttribute('aria-busy', String(on)); }

// ---------- dates (local time: plans follow your day) ----------
function iso(d) { return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`; }
function today() { return iso(new Date()); }
function parse(s) { const [y, m, d] = s.split('-').map(Number); return new Date(y, m - 1, d || 1); }
function addDays(s, n) { const d = parse(s); d.setDate(d.getDate() + n); return iso(d); }
function weekStart(s) { const d = parse(s); const wd = (d.getDay() + 6) % 7; d.setDate(d.getDate() - wd); return iso(d); } // Monday
function weekKey(s) { // ISO week, e.g. 2026-W52
  const d = parse(s); d.setDate(d.getDate() + 3 - ((d.getDay() + 6) % 7));
  const y = d.getFullYear(); const jan4 = new Date(y, 0, 4);
  return `${y}-W${String(1 + Math.round(((d - jan4) / 864e5 - 3 + ((jan4.getDay() + 6) % 7)) / 7)).padStart(2, '0')}`;
}
const monthKey = (s) => s.slice(0, 7);
const yearKey = (s) => s.slice(0, 4);
const fmt = (s, o) => parse(s).toLocaleDateString(undefined, o);
const minutes = (t) => { const [a, b] = (t || '0:0').split(':').map(Number); return a * 60 + b; };
const hours = (b) => Math.max(0, minutes(b.end) - minutes(b.start)) / 60;
const hrs = (n) => (Math.round(n * 10) / 10).toLocaleString() + ' h';
const money = (n) => (S.data?.currency ? new Intl.NumberFormat(undefined, { style: 'currency', currency: S.data.currency }).format(n) : n.toFixed(2));
const uid = () => V.b64(V.random(9)).replace(/[+/=]/g, '');

// ---------- API ----------
async function api(path, body, method) {
  const r = await fetch('/api/app/' + path, {
    method: method || (body ? 'POST' : 'GET'), credentials: 'same-origin',
    headers: body ? { 'Content-Type': 'application/json' } : {}, body: body ? JSON.stringify(body) : undefined,
  });
  const out = await r.json().catch(() => ({}));
  if (!r.ok) { const e = new Error(out.error || `Request failed (${r.status})`); e.status = r.status; e.body = out; throw e; }
  return out;
}

// ---------- data ----------
function blank() { return { v: 1, blocks: [], goals: [], money: [], budgets: {}, targets: { ...DEFAULT_TARGETS }, reviews: {}, currency: '' }; }

async function loadVault() {
  const v = await api('vault');
  S.version = v.version || 0;
  S.data = v.version ? { ...blank(), ...(await V.decryptJSON(S.dataKey, v.iv, v.data, S.user)) } : blank();
}

// change applies a mutation now and queues it, so a save that meets a newer
// copy from another device can replay it on top of that copy.
function change(fn) { fn(S.data); S.pending.push(fn); render(); scheduleSave(); }
function scheduleSave() { clearTimeout(scheduleSave.t); S.saveState = 'Saving…'; paintSave(); scheduleSave.t = setTimeout(save, 600); }
async function save() {
  if (S.saving) { scheduleSave(); return; }
  S.saving = true;
  const sent = S.pending.length;
  try {
    const blob = await V.encryptJSON(S.dataKey, S.data, S.user);
    const r = await api('vault', { version: S.version, ...blob }, 'PUT');
    S.version = r.version; S.pending.splice(0, sent); S.saveState = 'Saved, encrypted';
  } catch (e) {
    if (e.status === 409 && e.body?.current) {
      const cur = e.body.current;
      S.version = cur.version;
      S.data = { ...blank(), ...(await V.decryptJSON(S.dataKey, cur.iv, cur.data, S.user)) };
      for (const fn of S.pending) fn(S.data);
      S.saving = false; toast('Merged changes from another device'); render(); return save();
    }
    if (e.status === 401) { S.saveState = 'Signed out: sign in again to save'; }
    else S.saveState = 'Not saved: ' + e.message;
  } finally { S.saving = false; paintSave(); }
}
function paintSave() { const el = document.getElementById('save-state'); if (el) { el.textContent = S.saveState; el.classList.toggle('bad', /^Not|^Signed/.test(S.saveState)); } }

// ---------- sign-in screens ----------
function authPage(title, lede, ...body) {
  app.replaceChildren(h('main', { class: 'auth' }, h('div', { class: 'panel' },
    h('h1', { text: title }), h('p', { class: 'lede', text: lede }), ...body)));
  app.querySelector('input')?.focus();
}
function errLine() { return h('p', { class: 'field err', role: 'alert' }); }

function signIn(msg) {
  const name = h('input', { autocomplete: 'username', autocapitalize: 'none', spellcheck: 'false', required: true });
  const pass = h('input', { type: 'password', autocomplete: 'current-password', required: true });
  const err = errLine(); if (msg) err.textContent = msg;
  const go = h('button', { class: 'btn primary', type: 'submit' }, 'Sign in');
  const form = h('form', { onsubmit: async (e) => {
    e.preventDefault(); err.textContent = ''; busy(go, true); go.textContent = 'Unlocking…';
    try {
      const username = name.value.trim().toLowerCase();
      const pre = await api('prelogin', { username });
      const { authKey, wrapKey } = await V.derive(pass.value, pre.kdf_salt, pre.kdf_iter);
      const r = await api('login', { username, auth_key: authKey });
      S.user = r.username; S.dataKey = await V.unwrapDataKey(wrapKey, r.wrapped_key, r.username);
      await loadVault(); route();
    } catch (x) { err.textContent = x.message; busy(go, false); go.textContent = 'Sign in'; }
  } }, field('Name', name), field('Passphrase', pass), err, h('div', { class: 'row' }, go));
  authPage('Sign in to your planner', 'Your plans are encrypted on this device before they are saved.', form,
    h('p', { class: 'alt' }, h('button', { class: 'linkish', type: 'button', onclick: recover }, 'Forgot your passphrase? Use your recovery code')),
    h('p', { class: 'alt meta small', text: 'No account? Accounts are by invite: ask the person who runs this site for a link.' }));
}

function unlock(me) {
  const pass = h('input', { type: 'password', autocomplete: 'current-password', required: true });
  const err = errLine();
  const go = h('button', { class: 'btn primary', type: 'submit' }, 'Unlock');
  authPage('Welcome back, ' + me.username, 'Enter your passphrase to decrypt your planner on this device.',
    h('form', { onsubmit: async (e) => {
      e.preventDefault(); err.textContent = ''; busy(go, true);
      try {
        const { wrapKey } = await V.derive(pass.value, me.kdf_salt, me.kdf_iter);
        S.user = me.username; S.dataKey = await V.unwrapDataKey(wrapKey, me.wrapped_key, me.username);
        await loadVault(); route();
      } catch { err.textContent = 'That passphrase does not unlock this planner.'; busy(go, false); }
    } }, field('Passphrase', pass), err, h('div', { class: 'row' }, go,
      h('button', { class: 'btn ghost', type: 'button', onclick: signOut }, 'Sign out'))));
}

function choosePassphrase(name, onDone, cta) {
  const pass = h('input', { type: 'password', autocomplete: 'new-password', required: true, 'aria-describedby': 'pp-hint' });
  const again = h('input', { type: 'password', autocomplete: 'new-password', required: true });
  const err = errLine();
  const go = h('button', { class: 'btn primary', type: 'submit' }, cta);
  const form = h('form', { onsubmit: async (e) => {
    e.preventDefault(); err.textContent = '';
    const problem = V.passphraseProblem(pass.value, name);
    if (problem) { err.textContent = problem; pass.focus(); return; }
    if (pass.value !== again.value) { err.textContent = 'The two passphrases differ.'; again.focus(); return; }
    busy(go, true); go.textContent = 'Encrypting…';
    try { await onDone(pass.value); } catch (x) { err.textContent = x.message; busy(go, false); go.textContent = cta; }
  } },
  h('div', { class: 'field' }, h('label', { for: 'pp' }, 'Passphrase'), Object.assign(pass, { id: 'pp' }),
    h('span', { class: 'hint', id: 'pp-hint', text: 'At least 12 characters. Nobody can reset it for you, not even the admin; your recovery code is the only way back.' })),
  field('Passphrase again', again), err, h('div', { class: 'row' }, go));
  return form;
}

async function invite(token) {
  let name;
  try { name = (await api('invite', { token })).username; } catch (x) { return signIn(x.message); }
  authPage('Set up your planner', `You were invited as “${name}”. Choose a passphrase: it encrypts your plans on this device.`,
    choosePassphrase(name, async (pass) => {
      const acct = await V.newAccount(pass, name);
      await api('register', { token, ...acct.body });
      S.user = name; S.dataKey = acct.dataKey; S.version = 0; S.data = blank();
      showCode(acct.code, 'Account created');
    }, 'Create account'));
}

function showCode(code, title) {
  const ok = h('input', { type: 'checkbox', id: 'kept' });
  const go = h('button', { class: 'btn primary', type: 'button', disabled: true, onclick: () => { location.hash = '#overview'; route(); } }, 'Open my planner');
  ok.addEventListener('change', () => go.toggleAttribute('disabled', !ok.checked));
  authPage(title, 'Save this recovery code somewhere safe, like a password manager. It is shown once. If you forget your passphrase it is the only way into your plans.',
    h('div', { class: 'code-box', text: code }),
    h('div', { class: 'row', style: null }, h('button', { class: 'btn small', type: 'button', onclick: async () => { await navigator.clipboard.writeText(code); toast('Copied'); } }, 'Copy code ⧉')),
    h('p'), h('label', { class: 'row', for: 'kept' }, ok, ' I saved my recovery code'), h('p'), go);
}

function recover() {
  const name = h('input', { autocomplete: 'username', autocapitalize: 'none', required: true });
  const code = h('input', { autocomplete: 'off', autocapitalize: 'characters', spellcheck: 'false', required: true, placeholder: 'XXXXX-XXXXX-…' });
  const err = errLine();
  const go = h('button', { class: 'btn primary', type: 'submit' }, 'Continue');
  authPage('Use your recovery code', 'Your recovery code unlocks your plans so you can set a new passphrase. Other devices will be signed out.',
    h('form', { onsubmit: async (e) => {
      e.preventDefault(); err.textContent = ''; busy(go, true);
      try {
        const username = name.value.trim().toLowerCase();
        const start = await api('recover/start', { username });
        const rec = await V.derive(V.cleanCode(code.value), start.rec_salt, start.kdf_iter);
        const r = await api('recover/key', { username, rec_auth_key: rec.authKey });
        const dataKey = await V.unwrapDataKey(rec.wrapKey, r.rec_wrapped_key, username);
        authPage('Choose a new passphrase', 'Your plans stay as they are. Your recovery code keeps working.',
          choosePassphrase(username, async (pass) => {
            await api('recover/finish', { username, rec_auth_key: rec.authKey, ...(await V.keyMaterial(pass, dataKey, username)) });
            S.user = username; S.dataKey = dataKey; await loadVault(); toast('Passphrase changed'); location.hash = '#overview'; route();
          }, 'Save passphrase'));
      } catch (x) { err.textContent = x.status === 401 ? 'That name and recovery code do not match.' : x.message; busy(go, false); }
    } }, field('Name', name), field('Recovery code', code), err, h('div', { class: 'row' }, go,
      h('button', { class: 'btn ghost', type: 'button', onclick: () => signIn() }, 'Back'))));
}

async function signOut() {
  await api('logout', {}).catch(() => {});
  S.user = ''; S.dataKey = null; S.data = null; S.pending = [];
  location.hash = ''; signIn();
}

// ---------- the planner ----------
function route() {
  const [view, arg] = location.hash.slice(1).split('/');
  S.view = ['overview', 'day', 'week', 'month', 'year', 'settings'].includes(view) ? view : 'overview';
  if (arg && /^\d{4}(-\d{2}(-\d{2})?)?$/.test(arg)) S.date = arg.length === 10 ? arg : arg.length === 7 ? arg + '-01' : arg + '-01-01';
  render();
}
function go(view, date) { location.hash = '#' + view + (date ? '/' + date : ''); }
window.addEventListener('hashchange', () => { if (S.dataKey) route(); });

function shell(content) {
  const tabs = [['overview', 'Overview'], ['day', 'Day'], ['week', 'Week'], ['month', 'Month'], ['year', 'Year']];
  const nav = h('nav', { class: 'nav', 'aria-label': 'Planner' },
    h('a', { class: 'brand', href: '#overview' }, svg('M3 5h18v16H3zM3 10h18M8 3v4M16 3v4'), h('span', { text: 'Planner' })),
    tabs.map(([id, label]) => h('a', { class: 'item', href: '#' + id, 'aria-current': S.view === id ? 'page' : null }, label)),
    h('a', { class: 'item', href: '#settings', 'aria-current': S.view === 'settings' ? 'page' : null }, 'Settings'),
    h('p', { class: 'foot' }, 'Signed in as ', h('strong', { text: S.user }), h('br'), h('button', { class: 'linkish', type: 'button', onclick: signOut }, 'Sign out')));
  app.replaceChildren(h('div', { class: 'shell' }, nav, h('main', { class: 'main', id: 'main' }, content)));
}

function header(title, sub, ...actions) {
  return h('div', { class: 'head' }, h('div', {}, h('h1', { text: title }), sub ? h('p', { class: 'meta', text: sub }) : null),
    h('div', { class: 'row' }, h('span', { class: 'save-state', id: 'save-state', role: 'status', text: S.saveState }), ...actions));
}
function stepper(view, prev, next, label) {
  return h('div', { class: 'row' },
    h('button', { class: 'btn small', type: 'button', 'aria-label': 'Previous ' + label, onclick: () => go(view, prev) }, svg(ICON.left)),
    h('button', { class: 'btn small', type: 'button', onclick: () => go(view, today()) }, 'Today'),
    h('button', { class: 'btn small', type: 'button', 'aria-label': 'Next ' + label, onclick: () => go(view, next) }, svg(ICON.right)));
}
const legend = () => h('div', { class: 'legend', 'aria-hidden': 'true' }, AREAS.map((a) => h('span', {}, areaDot(a.id), a.name)));

function render() {
  if (!S.data) return;
  const views = { overview, day: dayView, week: weekView, month: monthView, year: yearView, settings };
  shell(views[S.view]());
  paintSave();
}

const inRange = (b, from, to) => b.date >= from && b.date <= to;
function hoursBy(from, to) {
  const out = Object.fromEntries(AREAS.map((a) => [a.id, { planned: 0, done: 0 }]));
  for (const b of S.data.blocks) if (inRange(b, from, to) && out[b.area]) { out[b.area].planned += hours(b); if (b.done) out[b.area].done += hours(b); }
  return out;
}
function spent(month) {
  let out = 0, inc = 0; const cats = {};
  for (const m of S.data.money) if (monthKey(m.date) === month) { if (m.kind === 'income') inc += m.amount; else { out += m.amount; cats[m.category || 'Other'] = (cats[m.category || 'Other'] || 0) + m.amount; } }
  return { out, inc, cats };
}

function hbar(id, label, value, max, text) {
  const i = h('i'); i.style.width = Math.min(100, max ? (value / max) * 100 : 0) + '%'; // CSSOM, allowed by the page policy
  return h('div', { class: 'hbar a-' + id }, h('span', { class: 'row' }, areaDot(id), label), h('span', { class: 'track', role: 'img', 'aria-label': `${label}: ${text}` }, i), h('span', { class: 'val', text }));
}
function meter(frac) { const i = h('i'); i.style.width = Math.min(100, Math.max(0, frac * 100)) + '%'; return h('div', { class: 'meter', 'aria-hidden': 'true' }, i); }

function overview() {
  const ws = weekStart(today()), we = addDays(ws, 6);
  const by = hoursBy(ws, we);
  const t = S.data.targets;
  const planned = Object.values(by).reduce((s, x) => s + x.planned, 0);
  const done = Object.values(by).reduce((s, x) => s + x.done, 0);
  const wk = S.data.blocks.filter((b) => inRange(b, ws, we));
  const m = monthKey(today()); const sp = spent(m); const limit = Number(S.data.budgets[m] || 0);
  const goalsNow = S.data.goals.filter((g) => [weekKey(today()), m, yearKey(today())].includes(g.key));
  const todays = S.data.blocks.filter((b) => b.date === today()).sort((a, b) => a.start.localeCompare(b.start));
  const hour = new Date().getHours();
  const greet = hour < 12 ? 'Good morning' : hour < 18 ? 'Good afternoon' : 'Good evening';
  return h('div', {},
    header(`${greet}, ${S.user}`, fmt(today(), { weekday: 'long', month: 'long', day: 'numeric' }) + ' · this week at a glance',
      h('button', { class: 'btn primary', type: 'button', onclick: () => blockDialog({ date: today() }) }, 'Add block ', svg(ICON.plus))),
    h('div', { class: 'kpis' },
      h('div', { class: 'kpi lead' }, h('span', { class: 'k', text: 'Done this week' }), h('strong', { text: hrs(done) }), h('span', { class: 'meta', text: `of ${hrs(planned)} planned · ${wk.filter((b) => b.done).length}/${wk.length} blocks` }), meter(planned ? done / planned : 0)),
      h('div', { class: 'kpi' }, h('span', { class: 'k', text: 'Learning this week' }), h('strong', { text: hrs(by.learning.planned) }), h('span', { class: 'meta', text: `target ${hrs(t.learning)}` }), meter(t.learning ? by.learning.planned / t.learning : 0)),
      h('div', { class: 'kpi' }, h('span', { class: 'k', text: 'Fitness this week' }), h('strong', { text: hrs(by.fitness.planned) }), h('span', { class: 'meta', text: `target ${hrs(t.fitness)}` }), meter(t.fitness ? by.fitness.planned / t.fitness : 0)),
      h('div', { class: 'kpi' }, h('span', { class: 'k', text: `Spent in ${fmt(m + '-01', { month: 'long' })}` }), h('strong', { text: money(sp.out) }), h('span', { class: 'meta', text: limit ? `${money(Math.max(0, limit - sp.out))} left of ${money(limit)}` : 'no budget set' }), limit ? meter(sp.out / limit) : null)),
    h('div', { class: 'grid' },
      h('section', { class: 'panel span-8', 'aria-labelledby': 'today-h' }, h('header', {}, h('h2', { id: 'today-h', text: 'Today' }), h('a', { href: '#day/' + today(), class: 'small' }, 'Open day')),
        todays.length ? h('div', { class: 'blocks' }, todays.map(blockRow)) : h('p', { class: 'empty', text: 'Nothing planned today. Add a block to give the day a shape.' })),
      h('section', { class: 'panel span-4', 'aria-labelledby': 'mix-h' }, h('header', {}, h('h2', { id: 'mix-h', text: 'Hours vs target' }), h('span', { class: 'meta small', text: 'this week' })),
        h('div', { class: 'hbars' }, AREAS.map((a) => hbar(a.id, a.name, by[a.id].planned, Math.max(t[a.id] || 0, by[a.id].planned), `${hrs(by[a.id].planned)} / ${hrs(t[a.id] || 0)}`)))),
      h('section', { class: 'panel span-12', 'aria-labelledby': 'goals-h' }, h('header', {}, h('h2', { id: 'goals-h', text: 'Goals in play' }), h('span', { class: 'meta small', text: 'this week, month and year' })),
        goalsNow.length ? goalList(goalsNow) : h('p', { class: 'empty', text: 'No goals yet. Set them in the week, month or year views.' }))));
}

function blockRow(b) {
  return h('div', { class: 'block a-' + b.area + (b.done ? ' done' : '') },
    h('input', { type: 'checkbox', checked: b.done, 'aria-label': `Done: ${b.title}`, onchange: () => change((d) => { const x = d.blocks.find((y) => y.id === b.id); if (x) x.done = !x.done; }) }),
    h('div', {}, h('div', { class: 't', text: b.title }), h('div', { class: 'when' }, `${b.start}–${b.end} · ${AREA[b.area]?.name || b.area}`)),
    h('div', { class: 'acts' },
      h('button', { class: 'btn small ghost', type: 'button', 'aria-label': `Edit ${b.title}`, onclick: () => blockDialog(b) }, 'Edit'),
      h('button', { class: 'btn small ghost danger', type: 'button', 'aria-label': `Delete ${b.title}`, onclick: () => change((d) => { d.blocks = d.blocks.filter((y) => y.id !== b.id); }) }, svg(ICON.trash))));
}

function blockDialog(b) {
  const isNew = !b.id;
  const title = h('input', { required: true, maxlength: '120', value: b.title || '' });
  const area = h('select', {}, AREAS.map((a) => h('option', { value: a.id, selected: (b.area || 'work') === a.id }, a.name)));
  const date = h('input', { type: 'date', required: true, value: b.date || S.date });
  const start = h('input', { type: 'time', required: true, value: b.start || '09:00', step: '900' });
  const end = h('input', { type: 'time', required: true, value: b.end || '10:00', step: '900' });
  const err = errLine();
  const dlg = h('dialog', { 'aria-labelledby': 'dlg-h' });
  dlg.append(h('form', { method: 'dialog', onsubmit: (e) => {
    e.preventDefault();
    if (minutes(end.value) <= minutes(start.value)) { err.textContent = 'The block must end after it starts.'; end.focus(); return; }
    const v = { title: title.value.trim(), area: area.value, date: date.value, start: start.value, end: end.value };
    change((d) => { if (isNew) d.blocks.push({ id: uid(), done: false, ...v }); else Object.assign(d.blocks.find((y) => y.id === b.id) || {}, v); });
    dlg.close(); toast(isNew ? 'Block added' : 'Block saved');
  } }, h('h2', { id: 'dlg-h', text: isNew ? 'Add a block' : 'Edit block' }),
  field('What', title), field('Area', area), h('div', { class: 'form-grid' }, field('Day', date), field('Starts', start), field('Ends', end)), err,
  h('div', { class: 'actions' }, h('button', { class: 'btn', type: 'button', onclick: () => dlg.close() }, 'Cancel'), h('button', { class: 'btn primary', type: 'submit' }, isNew ? 'Add block' : 'Save'))));
  dlg.addEventListener('close', () => dlg.remove());
  document.body.append(dlg); dlg.showModal(); title.focus();
}

function dayView() {
  const d = S.date;
  const list = S.data.blocks.filter((b) => b.date === d).sort((a, b) => a.start.localeCompare(b.start));
  const parts = [['Morning', 0, 12 * 60], ['Afternoon', 12 * 60, 17 * 60], ['Evening', 17 * 60, 24 * 60]];
  const by = hoursBy(d, d);
  return h('div', {},
    header(fmt(d, { weekday: 'long', month: 'long', day: 'numeric' }), d === today() ? 'Today' : weekKey(d),
      stepper('day', addDays(d, -1), addDays(d, 1), 'day'), h('button', { class: 'btn primary', type: 'button', onclick: () => blockDialog({ date: d }) }, 'Add block ', svg(ICON.plus))),
    h('div', { class: 'grid' },
      h('section', { class: 'panel span-8', 'aria-label': 'Blocks' }, h('div', { class: 'dayparts' }, parts.map(([name, a, z]) => {
        const items = list.filter((b) => minutes(b.start) >= a && minutes(b.start) < z);
        return h('div', { class: 'daypart' }, h('h3', { text: name }), items.length ? h('div', { class: 'blocks' }, items.map(blockRow)) : h('p', { class: 'empty', text: 'Free' }));
      }))),
      h('section', { class: 'panel span-4', 'aria-labelledby': 'dmix' }, h('header', {}, h('h2', { id: 'dmix', text: 'Hours today' })),
        h('div', { class: 'hbars' }, AREAS.map((a) => hbar(a.id, a.name, by[a.id].planned, 8, hrs(by[a.id].planned)))))));
}

function goalList(goals) {
  return h('ul', { class: 'goals' }, goals.map((g) => h('li', { class: g.done ? 'done' : '' },
    h('input', { type: 'checkbox', checked: g.done, 'aria-label': `Done: ${g.title}`, onchange: () => change((d) => { const x = d.goals.find((y) => y.id === g.id); if (x) x.done = !x.done; }) }),
    h('span', { class: 'row' }, areaDot(g.area), h('span', { class: 't', text: g.title }), h('span', { class: 'chip', text: g.period })),
    h('button', { class: 'btn small ghost danger', type: 'button', 'aria-label': `Delete goal ${g.title}`, onclick: () => change((d) => { d.goals = d.goals.filter((y) => y.id !== g.id); }) }, svg(ICON.trash)))));
}
function goalForm(period, key) {
  const title = h('input', { required: true, maxlength: '140', placeholder: 'A goal for this ' + period });
  const area = h('select', { 'aria-label': 'Area' }, AREAS.map((a) => h('option', { value: a.id }, a.name)));
  return h('form', { class: 'row', onsubmit: (e) => { e.preventDefault(); const v = title.value.trim(); if (!v) return; change((d) => d.goals.push({ id: uid(), period, key, area: area.value, title: v, done: false })); title.value = ''; title.focus(); } },
    h('label', { class: 'sr-only', for: 'g-' + period }, 'New goal'), Object.assign(title, { id: 'g-' + period }), area, h('button', { class: 'btn', type: 'submit' }, 'Add goal ', svg(ICON.plus)));
}
function goalsPanel(period, key, label) {
  const gs = S.data.goals.filter((g) => g.period === period && g.key === key);
  const done = gs.filter((g) => g.done).length;
  return h('section', { class: 'panel', 'aria-labelledby': 'gp-' + period }, h('header', {}, h('h2', { id: 'gp-' + period, text: label }), h('span', { class: 'meta small', text: gs.length ? `${done}/${gs.length} done` : '' })),
    gs.length ? goalList(gs) : null, h('p'), goalForm(period, key));
}

function weekView() {
  const ws = weekStart(S.date), wk = weekKey(S.date);
  const days = [...Array(7)].map((_, i) => addDays(ws, i));
  const by = hoursBy(ws, addDays(ws, 6));
  const review = h('textarea', { rows: '4', id: 'review', placeholder: 'What worked, what slipped, what changes next week?' });
  review.value = S.data.reviews[wk] || '';
  review.addEventListener('change', () => change((d) => { d.reviews[wk] = review.value; }));
  return h('div', {},
    header(`Week of ${fmt(ws, { month: 'long', day: 'numeric' })}`, wk, stepper('week', addDays(ws, -7), addDays(ws, 7), 'week'),
      h('button', { class: 'btn primary', type: 'button', onclick: () => blockDialog({ date: S.date }) }, 'Add block ', svg(ICON.plus))),
    h('section', { class: 'panel', 'aria-label': 'Days' }, h('header', {}, legend()),
      h('div', { class: 'week' }, days.map((d) => {
        const items = S.data.blocks.filter((b) => b.date === d).sort((a, b) => a.start.localeCompare(b.start));
        return h('div', { class: 'day' + (d === today() ? ' today' : '') },
          h('h3', {}, h('a', { href: '#day/' + d }, fmt(d, { weekday: 'short', day: 'numeric' })), h('span', { text: items.length ? hrs(items.reduce((s, b) => s + hours(b), 0)) : '' })),
          items.map((b) => h('div', { class: 'mini a-' + b.area + (b.done ? ' done' : ''), title: `${b.start}–${b.end} ${AREA[b.area]?.name || ''}` }, `${b.start} ${b.title}`)));
      }))),
    h('div', { class: 'grid' },
      h('div', { class: 'span-6' }, goalsPanel('week', wk, 'Goals this week')),
      h('section', { class: 'panel span-6', 'aria-labelledby': 'wmix' }, h('header', {}, h('h2', { id: 'wmix', text: 'Hours vs target' })),
        h('div', { class: 'hbars' }, AREAS.map((a) => hbar(a.id, a.name, by[a.id].planned, Math.max(S.data.targets[a.id] || 0, by[a.id].planned), `${hrs(by[a.id].planned)} / ${hrs(S.data.targets[a.id] || 0)}`))),
        h('p'), field('Weekly review', review))));
}

function monthView() {
  const m = monthKey(S.date), first = m + '-01';
  const start = weekStart(first);
  const cells = [...Array(42)].map((_, i) => addDays(start, i));
  const sp = spent(m); const limit = Number(S.data.budgets[m] || 0);
  const prev = monthKey(addDays(first, -1)) + '-01', next = monthKey(addDays(first, 32)) + '-01';
  const items = S.data.money.filter((x) => monthKey(x.date) === m).sort((a, b) => b.date.localeCompare(a.date));
  const lim = h('input', { type: 'number', min: '0', step: '1', inputmode: 'decimal', value: limit || '', id: 'limit' });
  lim.addEventListener('change', () => change((d) => { d.budgets[m] = Number(lim.value) || 0; }));
  const amt = h('input', { type: 'number', min: '0', step: '0.01', inputmode: 'decimal', required: true, id: 'amt' });
  const cat = h('input', { maxlength: '40', placeholder: 'Food, rent, books…', id: 'cat', list: 'cats' });
  const kind = h('select', { id: 'kind' }, h('option', { value: 'expense' }, 'Spent'), h('option', { value: 'income' }, 'Earned'));
  const when = h('input', { type: 'date', value: m === monthKey(today()) ? today() : first, required: true, id: 'when' });
  const cats = h('datalist', { id: 'cats' }, [...new Set(S.data.money.map((x) => x.category).filter(Boolean))].map((c) => h('option', { value: c })));
  const catMax = Math.max(1, ...Object.values(sp.cats));
  return h('div', {},
    header(fmt(first, { month: 'long', year: 'numeric' }), '', stepper('month', prev, next, 'month')),
    h('section', { class: 'panel', 'aria-label': 'Calendar' }, h('header', {}, legend()),
      h('div', { class: 'month' }, ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'].map((d) => h('div', { class: 'dow', text: d })),
        cells.map((d) => {
          const bs = S.data.blocks.filter((b) => b.date === d);
          const label = `${fmt(d, { weekday: 'long', month: 'long', day: 'numeric' })}: ${bs.length} ${bs.length === 1 ? 'block' : 'blocks'}`;
          return h('button', { class: 'cell' + (monthKey(d) !== m ? ' out' : '') + (d === today() ? ' today' : ''), type: 'button', 'aria-label': label, onclick: () => go('day', d) },
            h('span', { class: 'n', text: String(parse(d).getDate()) }), h('span', { class: 'dots' }, bs.slice(0, 8).map((b) => h('i', { class: 'a-' + b.area }))));
        }))),
    h('div', { class: 'grid' },
      h('div', { class: 'span-6' }, goalsPanel('month', m, 'Goals this month')),
      h('section', { class: 'panel span-6', 'aria-labelledby': 'bud' }, h('header', {}, h('h2', { id: 'bud', text: 'Budget' }),
        h('span', { class: 'meta small', text: `${money(sp.out)} spent · ${money(sp.inc)} earned` })),
        limit ? h('div', {}, meter(sp.out / limit), h('p', { class: 'small ' + (sp.out > limit ? '' : 'meta'), text: sp.out > limit ? `Over budget by ${money(sp.out - limit)}` : `${money(limit - sp.out)} left of ${money(limit)}` })) : null,
        field('Spending limit for the month', lim),
        Object.keys(sp.cats).length ? h('div', { class: 'hbars' }, Object.entries(sp.cats).sort((a, b) => b[1] - a[1]).map(([c, v]) => hbar('budget', c, v, catMax, money(v)))) : null,
        h('h3', { style: null }, 'Add an entry'),
        h('form', { onsubmit: (e) => { e.preventDefault(); const a = Number(amt.value); if (!(a > 0)) return; change((d) => d.money.push({ id: uid(), date: when.value, kind: kind.value, category: cat.value.trim(), amount: a })); amt.value = ''; cat.value = ''; toast('Entry added'); } },
          h('div', { class: 'form-grid' }, field('Type', kind), field('Amount', amt), field('Category', cat), field('Day', when)), cats,
          h('button', { class: 'btn', type: 'submit' }, 'Add entry ', svg(ICON.plus))),
        items.length ? h('div', { class: 'scroll' }, h('table', {}, h('thead', {}, h('tr', {}, h('th', { text: 'Day' }), h('th', { text: 'Category' }), h('th', { class: 'num', text: 'Amount' }), h('th', {}, h('span', { class: 'sr-only', text: 'Actions' })))),
          h('tbody', {}, items.map((x) => h('tr', {}, h('td', { text: fmt(x.date, { month: 'short', day: 'numeric' }) }), h('td', { text: (x.kind === 'income' ? 'Earned · ' : '') + (x.category || 'Other') }),
            h('td', { class: 'num', text: (x.kind === 'income' ? '+' : '') + money(x.amount) }),
            h('td', {}, h('button', { class: 'btn small ghost danger', type: 'button', 'aria-label': 'Delete entry', onclick: () => change((d) => { d.money = d.money.filter((y) => y.id !== x.id); }) }, svg(ICON.trash)))))))) : null)));
}

function yearView() {
  const y = yearKey(S.date);
  const months = [...Array(12)].map((_, i) => `${y}-${String(i + 1).padStart(2, '0')}`);
  const yb = hoursBy(y + '-01-01', y + '-12-31');
  const ymax = Math.max(1, ...Object.values(yb).map((x) => x.planned));
  return h('div', {},
    header(y, 'The year in plans, hours and money', stepper('year', `${+y - 1}-01-01`, `${+y + 1}-01-01`, 'year')),
    h('div', { class: 'grid' },
      h('div', { class: 'span-6' }, goalsPanel('year', y, 'Goals this year')),
      h('section', { class: 'panel span-6', 'aria-labelledby': 'ymix' }, h('header', {}, h('h2', { id: 'ymix', text: 'Hours by area' })),
        h('div', { class: 'hbars' }, AREAS.map((a) => hbar(a.id, a.name, yb[a.id].planned, ymax, hrs(yb[a.id].planned)))))),
    h('section', { class: 'panel', 'aria-label': 'Months' }, h('div', { class: 'year' }, months.map((m) => {
      const last = addDays(monthKey(addDays(m + '-01', 32)) + '-01', -1);
      const by = hoursBy(m + '-01', last); const sp = spent(m);
      const total = Object.values(by).reduce((s, x) => s + x.planned, 0);
      return h('a', { class: 'm', href: '#month/' + m },
        h('h3', { text: fmt(m + '-01', { month: 'long' }) }),
        h('div', { class: 'small meta', text: total ? `${hrs(total)} planned` : 'No blocks' }),
        h('div', { class: 'small meta', text: sp.out ? `${money(sp.out)} spent` : '' }));
    }))));
}

function settings() {
  const t = S.data.targets;
  const inputs = AREAS.map((a) => { const i = h('input', { type: 'number', min: '0', max: '100', step: '0.5', value: t[a.id] ?? 0 }); i.addEventListener('change', () => change((d) => { d.targets[a.id] = Number(i.value) || 0; })); return field(a.name + ' hours a week', i); });
  const cur = h('input', { maxlength: '3', placeholder: 'USD', value: S.data.currency || '', autocapitalize: 'characters' });
  cur.addEventListener('change', () => { const c = cur.value.trim().toUpperCase(); try { if (c) new Intl.NumberFormat(undefined, { style: 'currency', currency: c }); change((d) => { d.currency = c; }); } catch { toast('Not a currency code'); } });
  const pass = h('input', { type: 'password', autocomplete: 'current-password' });
  const err = errLine();
  return h('div', {}, header('Settings', 'Targets, currency and your passphrase'),
    h('div', { class: 'grid' },
      h('section', { class: 'panel span-6', 'aria-labelledby': 'tg' }, h('header', {}, h('h2', { id: 'tg', text: 'Weekly targets' })), h('div', { class: 'form-grid' }, inputs), field('Currency code', cur, 'Three letters, like USD, EUR or KES')),
      h('section', { class: 'panel span-6', 'aria-labelledby': 'pp-h' }, h('header', {}, h('h2', { id: 'pp-h', text: 'Change passphrase' })),
        h('p', { class: 'meta small', text: 'Your plans stay encrypted with the same key; only the passphrase that unlocks it changes. Other devices are signed out.' }),
        field('Current passphrase', pass), err,
        h('button', { class: 'btn', type: 'button', onclick: async () => {
          err.textContent = '';
          try {
            const me = await api('me');
            const cur = await V.derive(pass.value, me.kdf_salt, me.kdf_iter);
            await V.unwrapDataKey(cur.wrapKey, me.wrapped_key, S.user);
            authPage('Choose a new passphrase', 'Your recovery code keeps working.', choosePassphrase(S.user, async (np) => {
              await api('passphrase', { current_auth_key: cur.authKey, ...(await V.keyMaterial(np, S.dataKey, S.user)) });
              toast('Passphrase changed'); go('overview'); route();
            }, 'Save passphrase'), h('p', { class: 'alt' }, h('button', { class: 'linkish', type: 'button', onclick: () => route() }, 'Cancel')));
          } catch { err.textContent = 'That is not your current passphrase.'; }
        } }, 'Continue')),
      h('section', { class: 'panel span-12', 'aria-labelledby': 'priv' }, h('header', {}, h('h2', { id: 'priv', text: 'Privacy' })),
        h('p', { class: 'small', text: 'Blocks, goals, money and reviews are encrypted in this browser with AES-256-GCM before they are sent. The server stores only ciphertext, your name, and when you signed in. The admin can create, disable and delete accounts but cannot read plans.' }))));
}

// ---------- start ----------
async function start() {
  const m = location.hash.match(/^#invite=([A-Za-z0-9_-]{20,})$/);
  if (m) { history.replaceState(null, '', location.pathname); return invite(m[1]); } // keep the token out of history
  try { unlock(await api('me')); } catch { signIn(); }
}
start();
