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
