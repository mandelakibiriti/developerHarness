"use strict";
// Terminals. The Explorer's Terminal button opens a menu: a plain terminal
// in the working folder, or an agent session (the form picks the agent and
// model); each opens where you chose, in the browser (a panel at the bottom
// of the window, drawn by xterm.js) or in the Terminal app. Shells and agent
// sessions run on this machine; the panel only shows them.
(function () {
  const WHERE = "terminal-where";
  const where = () => localStorage.getItem(WHERE) || "browser";
  const n = (tag, cls, text) => { const e = document.createElement(tag); if (cls) e.className = cls; if (text !== undefined) e.textContent = text; return e; };
  const post = async (url, body) => {
    const r = await fetch(url, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body || {}) });
    if (!r.ok) throw new Error((await r.text()).trim() || "HTTP " + r.status);
    return r.status === 204 ? {} : r.json();
  };

  // ---- the panel at the bottom ----
  const dock = n("section", "term-dock");
  dock.hidden = true;
  dock.setAttribute("aria-label", "Terminals");
  const grip = n("div", "term-grip");
  grip.setAttribute("role", "separator");
  grip.setAttribute("aria-orientation", "horizontal");
  grip.setAttribute("aria-label", "Resize the terminal panel");
  grip.tabIndex = 0;
  const bar = n("div", "term-bar");
  const tabs = n("div", "term-tabs");
  tabs.setAttribute("role", "tablist");
  const tools = n("div", "term-tools");
  const body = n("div", "term-body");
  bar.append(tabs, tools);
  dock.append(grip, bar, body);
  document.body.append(dock);
  const list = []; // {id, kind, session, title, xterm, fit, box, tab, es}
  let current = null;
  let height = Number(localStorage.getItem("term-height")) || 300;
  const setHeight = (h) => {
    height = Math.max(140, Math.min(window.innerHeight - 120, h));
    dock.style.height = height + "px";
    document.documentElement.style.setProperty("--term-dock", dock.hidden || dock.classList.contains("min") ? "0px" : height + "px");
    localStorage.setItem("term-height", String(height));
    if (current) current.fit.fit();
  };
  grip.onpointerdown = (e) => {
    grip.setPointerCapture(e.pointerId);
    const y0 = e.clientY, h0 = height;
    grip.onpointermove = (m) => setHeight(h0 + y0 - m.clientY);
    grip.onpointerup = () => { grip.onpointermove = null; };
  };
  grip.onkeydown = (e) => { if (e.key === "ArrowUp") setHeight(height + 24); if (e.key === "ArrowDown") setHeight(height - 24); };
  window.addEventListener("resize", () => current && current.fit.fit());

  const minBtn = Kit.button("collapse", "terminal panel", () => {
    dock.classList.toggle("min");
    minBtn.setAttribute("aria-expanded", String(!dock.classList.contains("min")));
    setHeight(height);
  }, "Hide");
  minBtn.classList.add("term-min");
  const appBtn = Kit.button("launch", "this terminal in the Terminal app", async () => {
    if (!current) return;
    try {
      if (current.kind === "session") await post("/api/sessions", { action: "open", id: current.session });
      else await post("/api/terminal");
      Kit.toast("Opened in the Terminal app");
    } catch (e) { Kit.toast("Could not open the Terminal app: " + e.message, true); }
  }, "Terminal app");
  tools.append(appBtn, minBtn);

  function show(t) {
    current = t;
    for (const x of list) {
      x.box.hidden = x !== t;
      x.tab.setAttribute("aria-selected", String(x === t));
      x.tab.classList.toggle("active", x === t);
    }
    dock.hidden = false;
    dock.classList.remove("min");
    setHeight(height);
    requestAnimationFrame(() => { t.fit.fit(); t.xterm.focus(); });
  }

  function close(t) {
    t.es && t.es.close();
    post("/api/term/close", { id: t.id }).catch(() => {});
    t.xterm.dispose();
    t.box.remove();
    t.tab.remove();
    list.splice(list.indexOf(t), 1);
    if (list.length) show(list[list.length - 1]);
    else { current = null; dock.hidden = true; setHeight(height); }
  }

  async function open(opts) {
    if (!window.Terminal || !window.FitAddon) throw new Error("the terminal library did not load");
    const css = getComputedStyle(document.documentElement);
    const xterm = new window.Terminal({
      cursorBlink: true, fontSize: 12.5, scrollback: 5000,
      // System mono, not the UI's Atkinson Hyperlegible Mono: TUIs draw with box and
      // block glyphs (U+2500-259F) that Atkinson lacks, and mixed widths break the grid.
      fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace',
      theme: { background: css.getPropertyValue("--bg").trim() || "#0b0b0c", foreground: css.getPropertyValue("--fg").trim() || "#e6e6e6",
        cursor: css.getPropertyValue("--accent").trim() || "#4c8dff", selectionBackground: "rgba(76,141,255,.3)" },
    });
    const fit = new window.FitAddon.FitAddon();
    xterm.loadAddon(fit);
    const box = n("div", "term-pane");
    body.append(box);
    dock.hidden = false;
    setHeight(height);
    xterm.open(box);
    fit.fit();
    let r;
    try { r = await post("/api/term", { kind: opts.kind, session: opts.session || "", cols: xterm.cols, rows: xterm.rows }); }
    catch (e) { xterm.dispose(); box.remove(); if (!list.length) { dock.hidden = true; setHeight(height); } throw e; }
    const t = { id: r.id, kind: opts.kind, session: opts.session, title: r.title, xterm, fit, box };
    const tab = n("div", "term-tab");
    tab.setAttribute("role", "tab");
    const label = n("button", "term-tab-label", r.title);
    label.type = "button";
    label.onclick = () => show(t);
    const x = n("button", "term-tab-x", "✕");
    x.type = "button";
    x.setAttribute("aria-label", "Close " + r.title);
    x.onclick = () => close(t);
    tab.append(label, x);
    tabs.append(tab);
    t.tab = tab;
    list.push(t);
    // keys go to the shell in order; small batches keep typing quick
    let queue = "", sending = false;
    const flush = async () => {
      if (sending || !queue) return;
      sending = true;
      const data = queue; queue = "";
      try { await post("/api/term/input", { id: t.id, data }); } catch (e) { xterm.write("\r\n[" + e.message + "]\r\n"); }
      sending = false;
      flush();
    };
    xterm.onData((d) => { queue += d; flush(); });
    xterm.onResize(({ cols, rows }) => post("/api/term/resize", { id: t.id, cols, rows }).catch(() => {}));
    const es = new EventSource("/api/term?id=" + encodeURIComponent(t.id));
    es.onmessage = (e) => {
      const bin = atob(e.data);
      const bytes = new Uint8Array(bin.length);
      for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
      xterm.write(bytes);
    };
    es.addEventListener("exit", () => { es.close(); xterm.write("\r\n\x1b[2m[ended: close the tab]\x1b[0m\r\n"); tab.classList.add("ended"); });
    t.es = es;
    show(t);
    return t;
  }

  // in the Terminal app, or in the browser; an agent session asks the form first
  async function openWhere(kind, session) {
    if (where() === "app") {
      if (kind === "session") await post("/api/sessions", { action: "open", id: session });
      else await post("/api/terminal");
      Kit.toast("Opened in the Terminal app");
      return;
    }
    await open({ kind, session });
  }

  // ---- the Explorer's Terminal button: a menu ----
  function menu() {
    const btn = document.getElementById("terminal-btn");
    if (!btn) return;
    const wrap = n("div", "term-menu-wrap");
    btn.replaceWith(wrap);
    btn.setAttribute("aria-haspopup", "menu");
    btn.setAttribute("aria-expanded", "false");
    btn.title = "A terminal or an agent session in the working folder";
    const pop = n("div", "term-menu");
    pop.hidden = true;
    pop.setAttribute("role", "menu");
    const item = (title, hint, run) => {
      const b = n("button", "term-menu-item");
      b.type = "button";
      b.setAttribute("role", "menuitem");
      b.append(n("span", "term-menu-title", title), n("span", "hint", hint));
      b.onclick = async () => { toggle(false); try { await run(); } catch (e) { Kit.toast("Could not open it: " + e.message, true); } };
      return b;
    };
    const seg = n("div", "seg term-where");
    seg.setAttribute("role", "radiogroup");
    seg.setAttribute("aria-label", "Open in");
    const opt = (v, text) => {
      const b = n("button", "seg-btn", text);
      b.type = "button";
      b.setAttribute("role", "radio");
      const mark = () => { for (const x of seg.children) { x.setAttribute("aria-checked", String(x.dataset.v === where())); x.classList.toggle("on", x.dataset.v === where()); } };
      b.dataset.v = v;
      b.onclick = () => { localStorage.setItem(WHERE, v); mark(); };
      queueMicrotask(mark);
      return b;
    };
    seg.append(opt("browser", "This window"), opt("app", "Terminal app"));
    const whereRow = n("div", "term-where-row");
    whereRow.append(n("span", "hint", "Open in"), seg);
    pop.append(
      item("New terminal", "a shell in the working folder, no agent", () => openWhere("shell")),
      item("Agent session…", "pick the agent and model, give it a task", () => window.AgentSessions.showNew()),
      whereRow,
    );
    wrap.append(btn, pop);
    const toggle = (on) => { pop.hidden = !on; btn.setAttribute("aria-expanded", String(on)); if (on) pop.querySelector("button").focus(); };
    btn.onclick = (e) => { e.preventDefault(); e.stopPropagation(); toggle(pop.hidden); };
    pop.onkeydown = (e) => {
      if (e.key === "Escape") { toggle(false); btn.focus(); }
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        const items = [...pop.querySelectorAll("button")];
        e.preventDefault();
        items[(items.indexOf(document.activeElement) + (e.key === "ArrowDown" ? 1 : items.length - 1)) % items.length].focus();
      }
    };
    document.addEventListener("click", (e) => { if (!e.composedPath().includes(wrap)) toggle(false); });
    // a <summary> toggles its <details> on any click inside: keep the menu's clicks to the menu
    wrap.addEventListener("click", (e) => e.preventDefault());
  }

  window.HarnessTerm = { open, openWhere, where };
  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", menu); else menu();
})();
