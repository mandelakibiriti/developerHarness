// Explorer: agent chat (left) | code editor (right), run console across the bottom.
// The chat sees the editor buffer with each turn (only when it changed), so the
// agent can guide, confirm the code will work, or suggest a better approach.
// The editor is CodeMirror 5 (vendored in web/vendor/codemirror): syntax
// highlighting, line numbers, active-line highlight, bracket matching, and a
// light/dark theme toggle. Uses globals from shell.js: el, fetchJSON, buildChat, state.
(function () {
  'use strict';

  const LANGS = {
    go: { label: 'Go', starter: 'package main\n\nimport "fmt"\n\nfunc main() {\n\tname := "harness"\n\tfmt.Println("hello,", name)\n}\n' },
    python: { label: 'Python', starter: 'name = "harness"\nprint(f"hello, {name}")\n' },
    javascript: { label: 'JavaScript', starter: 'const name = "harness";\nconsole.log(`hello, ${name}`);\n' },
  };
  const EXT_LANG = { go: 'go', py: 'python', js: 'javascript', mjs: 'javascript', cjs: 'javascript' };
  const MAX_CTX_CHARS = 12000; // keep chat context bounded for large files

  // CodeMirror themes: "default" ships in the core css; "dracula" is vendored.
  const DARK_THEME = 'dracula';
  const LIGHT_THEME = 'default';

  let api = null; // set by init; window.Explorer.open forwards to it

  function langFor(path) {
    const ext = (path.split('.').pop() || '').toLowerCase();
    return EXT_LANG[ext] || null;
  }

  function card(cls, title) {
    const c = el('section', 'ide-card ' + cls);
    const head = el('div', 'ide-head');
    head.appendChild(el('span', '', title));
    c.appendChild(head);
    return { card: c, head };
  }

  // buildEditor creates the CodeMirror instance with a plain value getter/setter
  // and a scrollToLine helper, so the rest of the module is editor-agnostic.
  function buildEditor() {
    const wrap = el('div', 'editor mono');
    const ta = el('textarea', '', '');
    ta.setAttribute('aria-label', 'Code editor');
    wrap.appendChild(ta);
    const cm = CodeMirror.fromTextArea(ta, {
      lineNumbers: true,
      styleActiveLine: true,
      matchBrackets: true,
      autoCloseBrackets: true,
      indentUnit: 4,
      tabSize: 4,
      lineWrapping: false,
      theme: LIGHT_THEME,
    });
    return {
      wrap, cm,
      get value() { return cm.getValue(); },
      set value(v) { cm.setValue(v); cm.clearHistory(); cm.scrollTo(0, 0); },
      scrollToLine(line) {
        cm.setCursor({ line: line - 1, ch: 0 });
        cm.scrollIntoView({ line: line - 1, ch: 0 }, 80);
        cm.focus();
      },
    };
  }

  // generateCard writes code from Architect's docs/, Map's blueprint and
  // diagrams and the proposed tests, test first: any model returns the
  // files and the hub writes them into one folder, or Claude Code does it.
  function generateCard(print) {
    const card = el('section', 'gen-card');
    const head = el('div', 'gen-head');
    head.append(el('span', 'gen-title', 'Generate code'), el('span', 'hint', 'From the Architect spec (docs/), the Map blueprint and diagrams, and the proposed tests. Tests first.'));
    const uses = el('p', 'hint', 'Reading what there is to build from…');
    const dir = el('input', 'hif-input', '');
    dir.value = localStorage.getItem('code-dir') || 'src';
    dir.setAttribute('aria-label', 'Folder to write the code in');
    dir.placeholder = 'Folder, e.g. src';
    const lang = el('select', '', '');
    lang.setAttribute('aria-label', 'Language');
    for (const l of ['', 'Go', 'Python', 'JavaScript', 'TypeScript']) { const o = el('option', '', l || 'Language from the spec'); o.value = l; lang.appendChild(o); }
    lang.value = localStorage.getItem('code-lang') || '';
    const over = el('label', 'hint code-over', '');
    const overBox = el('input', '', '');
    overBox.type = 'checkbox';
    over.append(overBox, document.createTextNode(' Replace files that exist'));
    let how = localStorage.getItem('code-how') || 'model';
    const seg = el('div', 'seg');
    seg.setAttribute('role', 'radiogroup');
    seg.setAttribute('aria-label', 'Who writes the code');
    for (const [id, label] of [['model', 'Any model'], ['claude', 'Claude Code']]) {
      const b = el('button', 'seg-btn', label);
      b.type = 'button';
      b.dataset.id = id;
      b.setAttribute('role', 'radio');
      b.onclick = () => { how = id; localStorage.setItem('code-how', id); paint(); };
      seg.appendChild(b);
    }
    const go = Kit.decorate(el('button', 'btn', ''), 'generate', undefined, 'Generate code');
    function paint() {
      seg.querySelectorAll('.seg-btn').forEach((b) => { const on = b.dataset.id === how; b.classList.toggle('on', on); b.setAttribute('aria-checked', String(on)); });
      over.hidden = how === 'claude';
      go.title = how === 'claude' ? 'Starts Claude Code in the project with this prompt, in a Terminal: it writes the files, runs the tests and fixes the code' : 'The model in the top bar writes the files; the hub writes them into the folder';
    }
    paint();
    const row = el('div', 'code-gen-row');
    row.append(dir, lang, over, seg, go);
    const status = el('p', 'test-out', '');
    status.setAttribute('role', 'status');
    const files = el('ul', 'code-gen-files');
    // the loop, a click each: run the folder's tests, send a failure back
    const testBtn = Kit.decorate(el('button', 'btn secondary', ''), 'test', undefined, 'Run tests');
    testBtn.title = 'Runs go test, npm test or pytest in the folder, on this machine, and shows the output below';
    const fixBtn = Kit.decorate(el('button', 'btn secondary', ''), 'reset', undefined, 'Fix the failures');
    fixBtn.title = 'Sends the failing output and the files back to the model, which changes what it must';
    fixBtn.hidden = true;
    const loop = el('div', 'code-gen-row');
    loop.append(testBtn, fixBtn);
    // open the folder the code went into in an IDE on this machine
    (async () => {
      let list = [];
      try { list = (await fetchJSON('/api/ide')).ides || []; } catch (e) { return; }
      if (!list.length) return;
      let pick = list.find((a) => a.id === localStorage.getItem('code-ide')) || list[0];
      const open = Kit.decorate(el('button', 'btn secondary', ''), 'launch', undefined, 'Open in ' + pick.name);
      open.title = 'Opens the folder above in ' + pick.name + ' (the project, if the folder does not exist yet)';
      if (list.length > 1) {
        const sel = el('select', '', '');
        sel.setAttribute('aria-label', 'IDE');
        for (const a of list) { const o = el('option', '', a.name); o.value = a.id; sel.appendChild(o); }
        sel.value = pick.id;
        sel.onchange = () => {
          pick = list.find((a) => a.id === sel.value);
          localStorage.setItem('code-ide', pick.id);
          Kit.decorate(open, 'launch', undefined, 'Open in ' + pick.name);
        };
        loop.append(sel);
      }
      open.onclick = async () => {
        open.disabled = true;
        try {
          const d = await fetchJSON('/api/ide', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ id: pick.id, dir: dir.value.trim() }) });
          Kit.toast('Opened ' + d.dir + ' in ' + d.opened);
        } catch (e) {
          Kit.toast('Could not open ' + pick.name + ': ' + e.message, true);
        }
        open.disabled = false;
      };
      loop.append(open);
    })();
    let failed = '';
    testBtn.onclick = async () => {
      testBtn.disabled = true;
      fixBtn.hidden = true;
      status.className = 'test-out';
      status.textContent = 'Running the tests…';
      try {
        const d = await fetchJSON('/api/code/test', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ dir: dir.value.trim() }) });
        print('$ ' + d.command + '\n' + d.output + (d.timed_out ? '\n(timed out after 2 minutes)' : ''));
        const ok = d.exit_code === 0 && !d.timed_out;
        status.className = 'test-out ' + (ok ? 'ok' : 'err');
        status.textContent = ok ? '✓ The tests pass (' + d.command + ')' : '✗ The tests fail (exit ' + d.exit_code + '): the output is below';
        failed = ok ? '' : d.output;
        fixBtn.hidden = ok || how === 'claude';
      } catch (e) { status.className = 'test-out err'; status.textContent = '✗ ' + e.message; }
      testBtn.disabled = false;
    };
    fixBtn.onclick = () => write({ fix: failed });
    card.append(head, uses, row, status, files, loop);

    const q = () => '?dir=' + encodeURIComponent(dir.value.trim()) + '&language=' + encodeURIComponent(lang.value);
    (async () => {
      try {
        const d = await fetchJSON('/api/code/sources' + q());
        const s = d.sources, parts = [];
        if ((s.docs || []).length) parts.push((s.docs.length === 1 ? '1 doc' : s.docs.length + ' docs') + ' (' + s.docs.slice(0, 3).join(', ') + (s.docs.length > 3 ? '…' : '') + ')');
        if (s.plan) parts.push('the blueprint');
        if ((s.diagrams || []).length) parts.push(s.diagrams.map((k) => (k === 'flow' ? 'process flow' : 'sequence diagram')).join(' and '));
        if (s.tests) parts.push(s.tests + ' proposed tests');
        uses.textContent = parts.length ? 'Builds from ' + parts.join(' · ') + '.' : 'Nothing to build from yet: write the spec in Architect, or a blueprint in Map, first.';
        go.disabled = !parts.length;
      } catch (e) { uses.textContent = '✗ ' + e.message; }
    })();

    function openable(path) {
      const li = el('li', '');
      const b = el('button', 'fp-crumb', path);
      b.type = 'button';
      b.onclick = async () => {
        try { const d = await fetchJSON('/api/files?path=' + encodeURIComponent(path) + '&mode=read'); if (api) api.open(path, d.content); }
        catch (e) { Kit.toast('Could not open ' + path + ': ' + e.message); }
      };
      li.appendChild(b);
      return li;
    }

    go.onclick = async () => {
      const folder = dir.value.trim();
      localStorage.setItem('code-dir', folder);
      localStorage.setItem('code-lang', lang.value);
      go.disabled = true;
      files.replaceChildren();
      status.className = 'test-out';
      try {
        if (how === 'claude') {
          const d = await fetchJSON('/api/code/sources' + q());
          const model = window.Learn && window.Learn.claudeChoice ? window.Learn.claudeChoice() : 'sonnet';
          const r = await fetchJSON('/api/sessions', { method: 'POST', headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ action: 'start', source: 'claude', model, name: 'generate code', task: d.prompt }) });
          await fetchJSON('/api/sessions', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ action: 'open', id: r.id }) }).catch(() => {});
          status.className = 'test-out ok';
          status.textContent = '✓ Claude Code is writing the code in ' + d.root + '/' + folder + ' (a Terminal opened). It runs the tests itself; the files show in the tree as they land.';
          return;
        }
        await write({});
      } catch (e) {
        status.className = 'test-out err';
        status.textContent = '✗ ' + e.message;
      } finally {
        go.disabled = false;
      }
    };

    // write asks the model for the files ({fix} sends a failure back) and writes them
    async function write(extra) {
      const folder = dir.value.trim();
      go.disabled = fixBtn.disabled = true;
      try {
        const t0 = Date.now();
        const tick = () => (status.textContent = (extra.fix ? 'Fixing the failures… ' : 'Writing the tests and the code… ') + Math.round((Date.now() - t0) / 1000) + 's');
        tick();
        const timer = setInterval(tick, 1000);
        let d;
        try {
          const m = currentModel();
          d = await fetchJSON('/api/code/generate', { method: 'POST', headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ dir: folder, language: lang.value, overwrite: overBox.checked, level: state.level, provider: m.provider, model: m.model, ...extra }) });
        } finally { clearInterval(timer); }
        const kept = d.skipped.length ? ' · kept ' + d.skipped.length + ' that exist' + (d.skipped.length === 1 ? 's' : '') : '';
        const no = d.refused.length ? ' · refused ' + d.refused.length + ' outside ' + folder + '/: ' + d.refused.slice(0, 3).join(', ') : '';
        status.className = 'test-out ' + (d.written.length ? 'ok' : 'err');
        status.textContent = (d.written.length ? '✓ Wrote ' + d.written.length + ' file' + (d.written.length === 1 ? '' : 's') : '✗ Wrote nothing') + kept + no;
        jobSeen('code-generate');
        files.replaceChildren(...d.written.map(openable));
        if (window.FileTree && window.FileTree.refresh) window.FileTree.refresh();
        if (d.written.length) files.firstChild.querySelector('button').click();
        fixBtn.hidden = true;
        if (d.written.length) status.textContent += ' · now Run tests';
      } catch (e) {
        status.className = 'test-out err';
        status.textContent = '✗ ' + e.message;
      } finally {
        go.disabled = fixBtn.disabled = false;
      }
    }
    // code started before a reload: follow it, then show what it wrote
    awaitJob('code-generate', (t0) => {
      go.disabled = true;
      status.className = 'test-out';
      const tick = () => (status.textContent = 'Still writing the code (started before the page reloaded)… ' + Math.round((Date.now() - t0) / 1000) + 's');
      tick();
      go.dataset.timer = setInterval(tick, 1000);
    }, (r) => {
      clearInterval(+go.dataset.timer);
      go.disabled = false;
      const d = r.data || {};
      status.className = 'test-out ' + (r.ok ? 'ok' : 'err');
      status.textContent = r.ok ? '✓ Wrote ' + (d.written || []).length + ' files while the page was away · now Run tests' : '✗ ' + r.error;
      files.replaceChildren(...(d.written || []).map(openable));
      if (window.FileTree && window.FileTree.refresh) window.FileTree.refresh();
    });
    return card;
  }

  function init(pane) {
    pane.innerHTML = '';
    const grid = el('div', 'ide');
    let fileName = 'scratch';
    let lastRun = null; // { lang, output, exit_code, timed_out }

    // ---- editor (right) ----
    const ed = card('ide-editor', 'Editor');
    const fileLabel = el('span', 'sub mono', fileName);
    const langSel = el('select', '', '');
    langSel.setAttribute('aria-label', 'Language');
    for (const [id, l] of Object.entries(LANGS)) {
      const o = el('option', '', l.label);
      o.value = id;
      langSel.appendChild(o);
    }
    const resetBtn = Kit.decorate(el('button', 'btn secondary', ''), 'reset');
    resetBtn.title = 'Replace the buffer with the starter for this language';
    const themeBtn = Kit.decorate(el('button', 'btn secondary', ''), 'theme', undefined, 'Theme: Light');
    themeBtn.title = 'Toggle the code editor light/dark theme';
    const runBtn = Kit.decorate(el('button', 'btn', ''), 'run');
    runBtn.title = 'Run (⌘/Ctrl + Enter)';
    ed.head.appendChild(fileLabel);
    ed.head.appendChild(el('span', 'spacer'));
    ed.head.appendChild(langSel);
    ed.head.appendChild(resetBtn);
    ed.head.appendChild(themeBtn);
    ed.head.appendChild(runBtn);
    const editor = buildEditor();
    ed.card.appendChild(editor.wrap);

    // ---- chat (left) ----
    const ch = card('ide-chat', 'Agent');
    ch.head.appendChild(el('span', 'sub', '· guidance adapts to your skill level'));
    const chat = buildChat('build', () => {
      const code = editor.value.slice(0, MAX_CTX_CHARS);
      let ctx = 'Current editor (' + fileName + ', ' + langSel.value + '):\n```' + langSel.value + '\n' + code + '\n```';
      if (lastRun) ctx += '\nLast run (exit ' + lastRun.exit_code + (lastRun.timed_out ? ', timed out' : '') + '):\n```\n' + lastRun.output.slice(0, 4000) + '\n```';
      return ctx;
    });
    chat.input.placeholder = 'Ask the agent about your code… (Enter to send, @ to attach files)';
    ch.card.appendChild(chat.wrap);
    chat.append('assistant', 'Write or open code on the right (click a file in the sidebar), run it below, and ask me anything. I can see the editor and the last run output.');

    // ---- console (bottom) ----
    const co = card('ide-console', 'Output');
    const status = el('span', 'run-status', '');
    const checkBtn = Kit.decorate(el('button', 'btn secondary', ''), 'check', undefined, 'Will this work?');
    const bestBtn = Kit.decorate(el('button', 'btn secondary', ''), 'suggest', undefined, 'Suggest a better approach');
    const clearBtn = Kit.decorate(el('button', 'btn secondary', ''), 'clear');
    co.head.appendChild(status);
    co.head.appendChild(el('span', 'spacer'));
    co.head.appendChild(checkBtn);
    co.head.appendChild(bestBtn);
    co.head.appendChild(clearBtn);
    const out = el('pre', 'console-out mono', '');
    out.setAttribute('role', 'log');
    out.setAttribute('aria-live', 'polite');
    co.card.appendChild(out);

    grid.appendChild(ch.card);
    grid.appendChild(ed.card);
    grid.appendChild(co.card);
    pane.appendChild(generateCard((text) => { out.textContent = text; out.scrollTop = out.scrollHeight; }));
    pane.appendChild(grid);

    // ---- editor theme (light/dark) ----
    // The editor follows the app theme by default; the header toggle overrides
    // it (persisted in localStorage) so the editor can be light while the shell
    // is dark, or vice versa.
    function effectiveTheme() {
      const o = localStorage.getItem('editor-theme');
      if (o === 'light' || o === 'dark') return o;
      return document.documentElement.dataset.theme === 'light' ? 'light' : 'dark';
    }
    function applyEditorTheme() {
      const t = effectiveTheme();
      editor.cm.setOption('theme', t === 'light' ? LIGHT_THEME : DARK_THEME);
      Kit.decorate(themeBtn, 'theme', undefined, t === 'light' ? 'Theme: Light' : 'Theme: Dark');
    }
    themeBtn.onclick = () => {
      localStorage.setItem('editor-theme', effectiveTheme() === 'light' ? 'dark' : 'light');
      applyEditorTheme();
    };
    applyEditorTheme();
    new MutationObserver(() => { if (!localStorage.getItem('editor-theme')) applyEditorTheme(); })
      .observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] });

    // ---- behaviour ----
    async function run() {
      if (runBtn.disabled) return;
      runBtn.disabled = true;
      status.className = 'run-status';
      status.textContent = 'Running…';
      out.textContent = '';
      try {
        const d = await fetchJSON('/api/run', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ lang: langSel.value, code: editor.value }),
        });
        lastRun = { lang: langSel.value, output: d.output || '', exit_code: d.exit_code, timed_out: d.timed_out };
        out.textContent = (d.output || '(no output)') + (d.truncated ? '\n… output truncated' : '');
        const ok = d.exit_code === 0 && !d.timed_out;
        status.className = 'run-status ' + (ok ? 'ok' : 'err');
        status.textContent = (d.timed_out ? 'Timed out' : 'Exit ' + d.exit_code) + ' · ' + d.duration_ms + ' ms';
      } catch (e) {
        lastRun = null;
        status.className = 'run-status err';
        status.textContent = 'Could not run';
        out.textContent = e.message;
      } finally {
        runBtn.disabled = false;
      }
    }

    function setLang(lang, withStarter) {
      langSel.value = lang;
      editor.cm.setOption('mode', lang || null);
      if (withStarter) editor.value = LANGS[lang].starter;
    }

    runBtn.onclick = run;
    resetBtn.onclick = () => {
      if (editor.value.trim() && !confirm('Replace the editor contents with the starter code?')) return;
      fileName = 'scratch';
      fileLabel.textContent = fileName;
      setLang(langSel.value, true);
    };
    langSel.onchange = () => {
      // swap in the starter only when the buffer is still an untouched starter
      const untouched = Object.values(LANGS).some((l) => l.starter === editor.value) || !editor.value.trim();
      if (untouched) setLang(langSel.value, true);
      else editor.cm.setOption('mode', langSel.value || null);
    };
    editor.cm.setOption('extraKeys', { 'Cmd-Enter': run, 'Ctrl-Enter': run });
    checkBtn.onclick = () => chat.ask(lastRun
      ? 'I ran this code. Does it do what it should, and will it hold up? Point out bugs or edge cases.'
      : 'Will this code work as written? Walk through it and point out any bugs or edge cases before I run it.');
    bestBtn.onclick = () => chat.ask('Is there a better or more idiomatic way to write this? Recommend the best approach and explain the trade-offs.');
    clearBtn.onclick = () => { out.textContent = ''; status.textContent = ''; lastRun = null; };

    setLang('go', true);

    api = {
      open(path, content, line) {
        fileName = path;
        fileLabel.textContent = path;
        fileLabel.title = path;
        const lang = langFor(path);
        if (lang) langSel.value = lang;
        editor.cm.setOption('mode', lang || null);
        editor.value = content;
        if (line > 0) editor.scrollToLine(line);
        lastRun = null;
        status.textContent = lang ? '' : 'Run supports Go, Python and JavaScript';
        status.className = 'run-status';
      },
    };
  }

  window.Explorer = {
    init,
    open(path, content, line) { if (api) api.open(path, content, line); },
  };
})();
