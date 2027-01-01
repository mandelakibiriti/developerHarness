// Quality tab: tests proposed before the code, what each does, and how passes and
// coverage move as the build goes on, from /api/qe. Runs are `harness qe run`
// or the Run tests button. Uses globals: el, fetchJSON, say, state, currentModel, UI, Kit.
(function () {
  'use strict';

  const when = (t) => (t ? new Date(t).toLocaleString(undefined, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' }) : '–');
  const NS = 'http://www.w3.org/2000/svg';
  let timer = null;
  let wasRunning = false;

  // testState is what a test's status cell says. A proposal the last run did not
  // match stays "proposed": no Go test has its name yet, so it did not run.
  function testState(status, hasRun, running) {
    if (running) return { label: 'Running…', kind: 'busy' };
    if (status === 'pass') return { label: 'Passed', kind: 'ok' };
    if (status === 'fail') return { label: 'Failed', kind: 'err' };
    if (status === 'skip') return { label: 'Skipped', kind: 'warn' };
    return { label: hasRun ? 'Not run: no Go test has this name yet' : 'Not run yet', kind: 'info' };
  }

  // runFor is the go test invocation a test ran in, by its module folder.
  const runFor = (module, runs) => (runs || []).find((r) => r.dir === (module || '.')) || null;

  const secs = (s) => (s < 0.01 ? 'under 10 ms' : s < 1 ? Math.round(s * 1000) + ' ms' : s.toFixed(1) + ' s');

  // statusCell: the state as an icon and a word (say()), then, once the test has run, how it ran and its output.
  function statusCell(t, L, running) {
    const cell = el('div', 'qe-state-cell');
    const st = testState(t.status, !!L, running);
    const line = el('div', 'qe-state');
    say(line, st.label, st.kind);
    cell.appendChild(line);
    if (running || !L || !['pass', 'fail', 'skip'].includes(t.status)) return cell;
    const run = runFor(t.module, L.runs);
    const d = el('details', 'qe-run');
    d.appendChild(el('summary', '', 'Output'));
    const facts = el('dl', 'qe-facts');
    const fact = (k, v) => { facts.append(el('dt', '', k), v instanceof Node ? v : el('dd', '', v)); };
    if (run) {
      const dd = el('dd', '');
      dd.append(el('code', '', run.command), el('span', 'muted', run.dir === '.' ? ' in the project folder' : ' in ' + run.dir + '/'));
      fact('Command', dd);
    }
    fact('Ran', when(L.at));
    fact('Took', secs(t.secs || 0));
    if (run) fact('Exit code', run.exit + ' (go test for the whole module)');
    d.appendChild(facts);
    d.appendChild(t.output ? el('pre', 'qe-out', t.output.trimEnd()) : el('p', 'hint', 'It printed nothing.'));
    cell.appendChild(d);
    return cell;
  }

  // wide lets a table scroll sideways on a narrow screen instead of squeezing it.
  function wide(table, cls) {
    const w = el('div', 'qe-wide ' + cls);
    w.tabIndex = 0;
    w.appendChild(table);
    return w;
  }

  function svg(tag, attrs) {
    const n = document.createElementNS(NS, tag);
    for (const k in attrs) n.setAttribute(k, attrs[k]);
    return n;
  }

  // One column per run: passed (green) under failed (red), coverage as a line on 0 to 100%.
  function chart(series) {
    const W = 640, H = 150, pad = 8, base = H - 18;
    const s = svg('svg', { viewBox: '0 0 ' + W + ' ' + H, class: 'qe-chart', role: 'img',
      'aria-label': 'Passed and failed tests and coverage for each run' });
    const max = Math.max(1, ...series.map((p) => p.total));
    const step = (W - 2 * pad) / series.length;
    const bw = Math.min(28, step * 0.6);
    const pts = [];
    series.forEach((p, i) => {
      const x = pad + step * i + (step - bw) / 2;
      const ph = ((base - 4) * p.passed) / max, fh = ((base - 4) * p.failed) / max;
      const rp = svg('rect', { x, y: base - ph, width: bw, height: ph, class: 'qe-pass' });
      const rf = svg('rect', { x, y: base - ph - fh, width: bw, height: fh, class: 'qe-fail' });
      const tip = svg('title', {});
      tip.textContent = when(p.t) + ': ' + p.passed + ' passed, ' + p.failed + ' failed, ' + p.coverage.toFixed(1) + '% coverage';
      rp.appendChild(tip);
      s.appendChild(rp);
      s.appendChild(rf);
      pts.push((x + bw / 2) + ',' + (base - ((base - 4) * p.coverage) / 100));
    });
    s.appendChild(svg('line', { x1: pad, x2: W - pad, y1: base, y2: base, class: 'qe-axis' }));
    if (pts.length > 1) s.appendChild(svg('polyline', { points: pts.join(' '), class: 'qe-cov' }));
    pts.forEach((p) => { const [cx, cy] = p.split(','); s.appendChild(svg('circle', { cx, cy, r: 3, class: 'qe-covdot' })); });
    const t = svg('text', { x: pad, y: H - 4, class: 'qe-label' });
    t.textContent = 'each column is a run · bars: tests passed (green) and failed (red) · line: coverage';
    s.appendChild(t);
    return s;
  }

  const sub = (txt) => { const s = el('div', 'muted qe-sub', txt); return s; };

  function view(d) {
    const parts = [];
    const L = d.latest;
    const proposed = d.counts.proposed || 0;
    const cards = el('div', 'metric-cards');
    cards.appendChild(UI.statCard('Proposed, not built', String(proposed), d.proposals.length + ' tests proposed in all'));
    cards.appendChild(UI.statCard('Passed', L ? String(L.passed) : '–', L ? 'of ' + L.total + ' tests' : 'no run yet'));
    cards.appendChild(UI.statCard('Failed', L ? String(L.failed) : '–', L ? L.skipped + ' skipped' : 'no run yet'));
    cards.appendChild(UI.statCard('Coverage', L ? L.coverage.toFixed(1) + '%' : '–', L ? 'statements, ' + L.modules + ' Go module(s)' : 'no run yet'));
    parts.push(cards);
    d.problems.forEach((p) => parts.push(el('p', 'err-text', p)));
    if (d.run_error && !d.running) {
      const n = el('p', 'qe-runerr');
      say(n, '✗ The last test run did not finish (' + when(d.run_error.t) + '): ' + d.run_error.error);
      parts.push(n);
    }

    const prog = UI.card('Progress as the build goes on', d.series.length ? d.series.length + ' run(s), last ' + when(d.series[d.series.length - 1].t) : 'one column per test run');
    prog.appendChild(d.series.length ? chart(d.series) : el('p', 'hint', 'No run yet. Press Run tests, or run harness qe run after each build step.'));
    parts.push(prog);

    const props = UI.card('Proposed tests', 'A proposed test runs once a Go test with its name exists; Run tests runs every Go test.');
    props.appendChild(d.proposals.length ? wide(UI.table([
      { label: 'Test', get: (r) => el('code', 'eval-code', r.id) },
      { label: 'What it proves', get: (r) => r.what },
      { label: 'Covers', get: (r) => r.covers || '–' },
      { label: 'Kind', get: (r) => r.kind || '–' },
      { label: 'Status', get: (r) => statusCell(r, L, d.running) },
    ], d.proposals), 'qe-props') : el('p', 'hint', 'Nothing proposed yet. Write the spec in Architect, then press Propose tests: the model reads docs/ and proposes one test per outcome, including failure cases.'));
    parts.push(props);

    const top = (d.tests || []).filter((t) => !t.parent);
    const asked = new Set(d.proposals.map((p) => p.id));
    const all = UI.card('Every test in the last run', L ? when(L.at) + ' · what each one does' : 'appears after the first run');
    all.appendChild(top.length ? wide(UI.table([
      { label: 'Test', get: (t) => el('code', 'eval-code', t.name) },
      { label: 'What it does', get: (t) => t.what || '–' },
      { label: 'Planned', get: (t) => (asked.has(t.name) ? 'proposed' : 'not proposed') },
      { label: 'Result', get: (t) => statusCell(t, L, false) },
      { label: 'Seconds', num: true, get: (t) => t.secs.toFixed(2) },
    ], top), 'qe-all') : el('p', 'hint', 'No run yet.'));
    if (L && L.truncated) all.appendChild(el('p', 'hint', 'The list was cut at the first 2000 tests.'));
    parts.push(all);
    return parts;
  }

  async function render(pane) {
    const body = pane.querySelector('.tele-body');
    const msg = pane.querySelector('.qe-msg');
    let d;
    try { d = await fetchJSON('/api/qe'); }
    catch (e) { body.replaceChildren(el('p', 'muted', 'Quality view unavailable: ' + e.message)); return; }
    pane.querySelectorAll('button[data-qe]').forEach((b) => { b.disabled = d.running; });
    if (d.running) say(msg, 'Running the tests…');
    else if (wasRunning) {
      const L = d.latest;
      say(msg, d.run_error || !L ? '' : '✓ Ran ' + L.total + ' tests: ' + L.passed + ' passed, ' + L.failed + ' failed, ' + L.skipped + ' skipped');
    }
    wasRunning = d.running;
    body.replaceChildren(...view(d));
    clearTimeout(timer);
    if (d.running) timer = setTimeout(() => render(pane), 1500);
  }

  async function act(pane, url, doing, done) {
    const msg = pane.querySelector('.qe-msg');
    say(msg, doing);
    pane.querySelectorAll('button[data-qe]').forEach((b) => { b.disabled = true; });
    try {
      const m = currentModel();
      const r = await fetchJSON(url, { method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ level: state.level, provider: m.provider, model: m.model }) });
      say(msg, done(r));
    } catch (e) {
      say(msg, '✗ ' + e.message);
    }
    render(pane);
  }

  window.QE = {
    testState, runFor,
    show(pane) {
      if (!pane.firstChild) {
        const bar = el('div', 'tele-bar qe-bar');
        bar.appendChild(el('h2', 'tele-h', 'Quality: tests, coverage and results'));
        bar.appendChild(el('span', 'spacer'));
        const prop = Kit.button('suggest', 'tests', null, 'Propose tests');
        prop.dataset.qe = '1';
        prop.title = 'Ask the model for the tests docs/ calls for. Existing proposals are kept.';
        prop.onclick = () => act(pane, '/api/qe/propose', 'Reading docs/ and proposing tests…',
          (r) => '✓ ' + r.added + ' proposed' + (r.skipped.length ? ', ' + r.skipped.length + ' already there or invalid' : ''));
        const run = Kit.button('run', 'tests', null, 'Run tests');
        run.className = 'btn';
        run.dataset.qe = '1';
        run.title = 'Run every Go module’s tests with coverage (same as harness qe run)';
        run.onclick = () => { wasRunning = true; act(pane, '/api/qe/run', 'Starting…', () => 'Running the tests…'); };
        const refresh = Kit.button('refresh', 'quality view', () => render(pane));
        [prop, run, refresh].forEach((b) => bar.appendChild(b));
        pane.appendChild(bar);
        const msg = el('div', 'qe-msg');
        msg.setAttribute('aria-live', 'polite');
        pane.appendChild(msg);
        pane.appendChild(el('div', 'tele-body'));
      }
      render(pane);
    },
  };
})();
