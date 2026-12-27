"use strict";
// Library: every document of every topic in one place, as a list with a
// reader and its provenance, or as a graph of domains, topics and documents.
// The rail badge counts what waits for your review. Everything from the
// server is shown as text; pages open in sandboxed frames.
(function () {
  const L = { data: null, view: localStorage.getItem("library-view") || "list", selected: localStorage.getItem("library-doc") || "", kind: "all" };
  const KINDS = ["plan", "notes", "sources", "explainer", "figure", "build", "reusable"];
  const GATE_STEP = { plan: 2, notes: 4 }; // Research steps; explainer and publish are on Learn
  const n = (tag, cls, text) => { const e = document.createElement(tag); if (cls) e.className = cls; if (text != null) e.textContent = text; return e; };
  const q = (d) => new URLSearchParams({ domain: d.domain, topic: d.topic, file: d.file });
  const ago = (iso) => {
    const s = (Date.now() - new Date(iso)) / 1000;
    if (!(s >= 0)) return "";
    if (s < 3600) return Math.max(1, Math.round(s / 60)) + " min ago";
    if (s < 86400) return Math.round(s / 3600) + " h ago";
    return new Date(iso).toLocaleDateString();
  };
  const kb = (b) => (b < 1024 ? b + " B" : Math.round(b / 1024) + " KB");

  async function refresh() {
    L.data = await H.fetchJSON("/api/craft/library");
    badge();
    // reusable figures: the harness's, then each domain's own
    const domains = [...new Set(L.data.docs.map((d) => d.domain))];
    const lists = await Promise.all(["", ...domains].map((dom) => H.fetchJSON("/api/craft/figures?" + new URLSearchParams({ domain: dom })).then((r) => r.figures.map((f) => ({ ...f, domain: dom }))).catch(() => [])));
    L.figs = lists.flat().filter((f) => (f.from === "harness") === (f.domain === "")).map((f) => ({ ...f, id: "fig:" + (f.domain || "harness") + ":" + f.name }));
    return L.data;
  }
  const figOf = (id) => (L.figs || []).find((f) => f.id === id);
  const previewURL = (f) => "/api/craft/figures/preview?" + new URLSearchParams({ domain: f.domain, name: f.name });

  // badge puts the number of open reviews on the rail's Library tab.
  function badge() {
    const tab = document.querySelector('.tab[data-tab="library"]');
    if (!tab || !L.data) return;
    let b = tab.querySelector(".rail-badge");
    const k = L.data.queue.length;
    if (!k) { b?.remove(); tab.removeAttribute("aria-description"); return; }
    if (!b) { b = n("span", "rail-badge"); tab.append(b); }
    b.textContent = String(k);
    tab.setAttribute("aria-description", k + (k === 1 ? " review waits" : " reviews wait"));
  }

  // openGate takes you to where a gate is decided.
  function openGate(g) {
    if (GATE_STEP[g.gate] !== undefined) window.Learn.openResearch(g.domain, g.topic, GATE_STEP[g.gate]);
    else window.Learn.openStage(g.domain, g.topic, g.gate === "publish" ? 3 : 1);
  }

  async function show(pane) {
    pane.replaceChildren(n("p", "hint", "Loading…"));
    try { await refresh(); } catch (e) { pane.replaceChildren(n("p", "hint", "Could not load the library: " + e.message)); return; }
    draw(pane);
  }

  function draw(pane) {
    const { docs, queue, root } = L.data;
    const head = n("div", "lib-head");
    const title = n("div", "");
    title.append(n("h2", "ov-title", "Library"), n("p", "hint", docs.length + " documents in " + root + ". Explorer still has the raw files."));
    const seg = n("div", "seg");
    seg.setAttribute("role", "radiogroup");
    seg.setAttribute("aria-label", "View");
    for (const [id, label] of [["list", "List"], ["graph", "Graph"]]) {
      const b = n("button", "seg-btn" + (L.view === id ? " on" : ""), label);
      b.type = "button";
      b.setAttribute("role", "radio");
      b.setAttribute("aria-checked", String(L.view === id));
      b.onclick = () => { L.view = id; localStorage.setItem("library-view", id); draw(pane); };
      seg.append(b);
    }
    const reload = Kit.button("refresh", "library", async () => { await refresh(); draw(pane); }, "Reload");
    const tools = n("div", "lib-tools");
    tools.append(seg, reload);
    head.append(title, tools);
    const parts = [head];
    if (queue.length) parts.push(queueBar(queue));
    if (!docs.length) {
      parts.push(Kit.ui.render("EmptyState", { title: "No documents yet", hint: "Plan and research a topic on the Research tab; its plan, notes, sources and explainers appear here.", action: "Open Research" },
        { act: () => document.querySelector('.tab[data-tab="research"]')?.click() }));
      pane.replaceChildren(...parts);
      return;
    }
    if (!docs.some((d) => d.id === L.selected) && !figOf(L.selected)) L.selected = (docs.find((d) => d.state === "review") || docs[0]).id;
    parts.push(L.view === "graph" ? graphView(pane) : listView(pane));
    pane.replaceChildren(...parts);
  }

  function queueBar(queue) {
    const bar = n("div", "lib-queue");
    bar.setAttribute("role", "region");
    bar.setAttribute("aria-label", "Waiting for your review");
    bar.append(n("strong", "", queue.length + (queue.length === 1 ? " review waits" : " reviews wait")));
    const list = n("div", "lib-queue-items");
    for (const g of queue.slice(0, 6)) {
      const b = n("button", "k-chip", g.gate + " · " + (g.topic_title || g.topic));
      b.type = "button";
      b.title = g.domain + " / " + g.topic + (g.at ? " · since " + new Date(g.at).toLocaleString() : "");
      b.onclick = () => openGate(g);
      list.append(b);
    }
    if (queue.length > 6) list.append(n("span", "hint", "+" + (queue.length - 6) + " more"));
    const oldest = Kit.button("open", "oldest review", () => openGate(queue[0]), "Review the oldest");
    bar.append(list, oldest);
    return bar;
  }

  function groups() {
    const by = new Map();
    for (const d of L.data.docs) {
      const k = d.domain + " / " + (d.topic_title || d.topic);
      if (!by.has(k)) by.set(k, []);
      by.get(k).push({ id: d.id, label: d.file, kind: d.kind, state: d.state === "draft" ? "draft" : d.state, meta: ago(d.updated) + " · " + kb(d.size) });
    }
    const out = [...by].map(([title, items]) => ({ title, items }));
    const figs = new Map();
    for (const f of L.figs || []) {
      const k = "Reusable figures · " + (f.domain || "harness");
      if (!figs.has(k)) figs.set(k, []);
      figs.get(k).push({ id: f.id, label: f.name, kind: "reusable", state: "none", meta: (f.kinds || []).join(", ") });
    }
    return out.concat([...figs].map(([title, items]) => ({ title, items })));
  }

  function listView(pane) {
    const grid = n("div", "k-split lib-split");
    const reader = n("div", "lib-reader");
    const aside = n("div", "lib-aside");
    const list = Kit.ui.render("DocList", { groups: groups(), filters: KINDS.filter((k) => L.data.docs.some((d) => d.kind === k)), selected: L.selected }, {
      open: (id) => { L.selected = id; localStorage.setItem("library-doc", id); draw(pane); },
    });
    grid.append(list, reader, aside);
    if (figOf(L.selected)) openFigure(figOf(L.selected), reader, aside);
    else open(L.data.docs.find((d) => d.id === L.selected), reader, aside);
    return grid;
  }

  async function open(d, reader, aside) {
    if (!d) return;
    reader.replaceChildren(n("p", "hint", "Loading " + d.file + "…"));
    let tab;
    try {
      if (d.kind === "explainer" || d.kind === "figure") {
        const r = await fetch("/api/craft/page?" + q(d));
        if (!r.ok) throw new Error(await r.text());
        tab = { label: d.kind === "figure" ? "Figure" : "Page", kind: "html", content: await r.text() };
      } else {
        const r = await H.fetchJSON("/api/craft/doc?" + q(d));
        tab = { label: d.kind === "sources" ? "Sources" : "Document", kind: d.file.endsWith(".json") ? "json" : "markdown", content: r.text || "" };
      }
    } catch (e) { reader.replaceChildren(n("p", "hint", "Could not open it: " + e.message)); return; }
    const path = L.data.root + "/" + d.domain + "/topics/" + d.topic + "/" + d.file;
    const r = Kit.ui.render("Reader", { title: d.file, crumb: d.domain + " / " + (d.topic_title || d.topic), path, tabs: [tab] });
    const acts = n("div", "step-nav lib-actions");
    const gate = { plan: "plan", notes: "notes", sources: "notes", explainer: "explainer" }[d.kind];
    if (gate) acts.append(Kit.button("edit", d.file, () => openGate({ domain: d.domain, topic: d.topic, gate }), d.state === "review" ? "Review it" : d.kind === "explainer" ? "Open in Learn" : "Open in Research"));
    if (d.kind === "explainer") acts.append(Kit.link("launch", "explainer", "/api/craft/page?" + q(d), "Open in a new tab"));
    if (d.published_url && /^https?:\/\//.test(d.published_url)) acts.append(Kit.link("launch", "published page", d.published_url, "Published page"));
    const make = n("div", "lib-make");
    if (d.kind === "explainer" || d.kind === "figure") acts.append(Kit.button("add", "reusable figure", () => makeFigure(d, make), "Make a reusable figure"));
    reader.replaceChildren(r, acts, make);
    aside.replaceChildren(await provenance(d));
  }

  // openFigure shows a reusable figure drawn from its example props.
  async function openFigure(f, reader, aside) {
    reader.replaceChildren(n("p", "hint", "Drawing " + f.name + "…"));
    let html;
    try {
      const r = await fetch(previewURL(f));
      if (!r.ok) throw new Error(await r.text());
      // the figure follows the hub's theme, as it follows the explainer's on a page
      const theme = document.documentElement.dataset.theme === "dark" ? "dark" : "light";
      html = (await r.text()).replace(/<html\b/i, '<html data-theme="' + theme + '"');
    } catch (e) { reader.replaceChildren(n("p", "hint", "Could not draw it: " + e.message)); return; }
    const where = f.domain ? L.data.root + "/" + f.domain + "/figures/" + f.name : "the harness (explainkit/figures/" + f.name + ")";
    const r = Kit.ui.render("Reader", { title: f.title || f.name, crumb: "Reusable figure · " + (f.domain || "harness"), path: where, tabs: [{ label: "Example", kind: "html", content: html }] });
    const acts = n("div", "step-nav lib-actions");
    acts.append(Kit.link("launch", f.name, previewURL(f), "Open in a new tab"));
    reader.replaceChildren(r, acts);
    const props = Object.keys(((f.props || {}).properties) || {});
    const facts = [{ label: "Name", value: f.name }, { label: "From", value: f.domain ? "the " + f.domain + " domain" : "the harness" },
      { label: "Fits", value: f.fits || "" }, { label: "Kinds", value: (f.kinds || []).join(", ") }, { label: "Props", value: props.join(", ") }, { label: "What it shows", value: f.description || "" }];
    aside.replaceChildren(Kit.ui.render("ProvenanceAside", { facts: facts.filter((x) => x.value) }));
  }

  // figurePrompt asks Claude Code to lift a page's main figure into a
  // reusable one: a tested model and a renderer any model can feed numbers.
  function figurePrompt(d, name) {
    return `Turn the main interactive figure of topics/${d.topic}/${d.file} into a reusable figure in figures/${name}/ of this domain, so any model can place it on a page with its own numbers.

The harness's figure kit is in figures/kit.mjs, figures/expr.mjs and figures/props.mjs, with its license in figures/LICENSE (copied by the harness; do not edit them). Look at how a figure is built in the harness: a pure model and a renderer.

1. figures/${name}/figure.mjs exports
   - model(props, kit): the numbers only (positions, values, steps), no DOM, no randomness;
   - render(props, kit): one complete offline HTML page from kit.page({ title, css, body, script }). kit has esc, num, page and parseExpr(text) → (x) => value.
   Use the CSS variables --bg --fg --muted --line --panel --accent --ok --warn --err --part --part2 --part3, so it follows light and dark. No network, no external files or fonts. Buttons and sliders at least 36 px high, labelled. It must fit 390 px wide.
2. figures/${name}/figure.json: {"name": "${name}", "title", "description" (what the reader sees and does), "kinds" (of: concept, machine, system, process, biology, flow), "fits" (which ideas it suits), "props" (a JSON Schema: type, properties with type, minimum, maximum, maxLength, enum, default and description; required), "example" (props for this topic's worked example)}.
   Expose as props every number and label that would change for another topic, so the figure is not about ${d.topic_title || d.topic} only.
3. figures/${name}/figure.test.mjs with node:test, importing ../kit.mjs and ../props.mjs: the model gives the worked example's numbers from topics/${d.topic}/notes.md (write them in the test), the example passes checkProps with no errors, and render gives a page that starts with <!DOCTYPE html> and loads nothing from the network. Run node --test figures/${name}/ until it passes.
4. Copy figures/LICENSE (the MIT License, copied by the harness) to figures/${name}/LICENSE.

Change nothing else in the domain. When it passes, say so: the figure then shows in the harness's Library under Reusable figures.`;
  }

  function makeFigure(d, box) {
    const base = (d.kind === "figure" ? d.file.replace(/^figures\//, "").replace(/\.html$/, "") : (d.topic + "-figure")).toLowerCase().replace(/[^a-z0-9-]+/g, "-").replace(/^-+|-+$/g, "").slice(0, 40) || "figure";
    const name = n("input", "hif-input");
    name.value = base;
    name.setAttribute("aria-label", "Name of the reusable figure");
    const status = n("p", "hint", "");
    status.setAttribute("aria-live", "polite");
    const editor = Kit.ui.render("PromptEditor", { text: figurePrompt(d, base), label: "The prompt for Claude Code", run: "Run with Claude Code" }, {
      run: async (text) => {
        const nm = name.value.trim();
        if (!/^[a-z0-9][a-z0-9-]{1,40}$/.test(nm)) { status.textContent = "Use a short name of lowercase letters, digits and dashes."; return; }
        try {
          const kit = await H.fetchJSON("/api/craft/figures/kit", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ domain: d.domain }) });
          const dir = kit.dir.replace(/[\\/]figures$/, "");
          const r = await H.fetchJSON("/api/sessions", { method: "POST", headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ action: "start", source: "claude", model: window.Learn.claudeChoice(), name: "figure " + nm, task: text, dir }) });
          await H.fetchJSON("/api/sessions", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ action: "open", id: r.id }) }).catch(() => {});
          status.textContent = "✓ Claude Code is making figures/" + nm + "/ in a Terminal. When its tests pass, press Reload: it appears under Reusable figures · " + d.domain + ".";
        } catch (e) { status.textContent = "✗ " + e.message; }
      },
    });
    name.oninput = () => { editor.querySelector("textarea").value = figurePrompt(d, name.value.trim() || base); };
    const row = n("div", "lib-make-row");
    row.append(n("label", "hint", "Name"), name, window.Learn.claudePicker());
    box.replaceChildren(n("h3", "ov-title", "Make a reusable figure"),
      n("p", "hint", "Claude Code lifts this page's main figure into figures/" + base + "/ of the " + d.domain + " domain: a tested model of the numbers and a renderer. Then any model can place it with Figure(name, caption, props), without drawing it."),
      row, editor, status);
    box.scrollIntoView({ block: "nearest", behavior: "smooth" });
  }

  async function provenance(d) {
    const topicDocs = L.data.docs.filter((x) => x.domain === d.domain && x.topic === d.topic);
    const has = (k, st) => topicDocs.some((x) => x.kind === k && (!st || st.includes(x.state)));
    const chain = [
      ["Planned", has("plan", ["approved"]), has("plan")],
      ["Researched", has("notes"), false],
      ["Notes approved", has("notes", ["approved"]), has("notes", ["review", "changes"])],
      ["Explained", has("explainer"), false],
      ["Approved", has("explainer", ["approved", "published"]), false],
      ["Published", has("explainer", ["published"]), false],
    ];
    let cur = false;
    const steps = chain.map(([label, done, now]) => {
      if (done) return { label, state: "done" };
      if (!cur) { cur = true; return { label, state: "current" }; }
      return { label, state: now ? "current" : "todo" };
    });
    let sources = [];
    if (has("sources")) {
      try {
        const r = await H.fetchJSON("/api/craft/doc?" + q({ ...d, file: "sources.json" }));
        const list = JSON.parse(r.text || "[]");
        if (Array.isArray(list)) sources = list.filter((s) => s && s.title).slice(0, 10).map((s) => ({ title: String(s.title), url: String(s.url || "") }));
      } catch (e) { /* no sources to show */ }
    }
    const facts = [{ label: "Domain", value: d.domain }, { label: "Topic", value: d.topic_title || d.topic }, { label: "Kind", value: d.kind },
      { label: "State", value: d.state }, { label: "Updated", value: new Date(d.updated).toLocaleString() }, { label: "Size", value: kb(d.size) }];
    if (d.published_url) facts.push({ label: "Live at", value: d.published_url });
    return Kit.ui.render("ProvenanceAside", { facts, chain: steps, sources });
  }

  function graphView(pane) {
    const nodes = [], edges = [], seen = new Set();
    // a topic shows its most pressing state: waiting for you, then sent back, then done
    const state = (docs) => ["review", "changes", "published", "approved"].find((s) => docs.some((x) => x.state === s)) || "draft";
    for (const d of L.data.docs) {
      const dom = "d:" + d.domain, top = "t:" + d.domain + "/" + d.topic;
      if (!seen.has(dom)) { seen.add(dom); nodes.push({ id: dom, label: d.domain, kind: "domain" }); }
      if (!seen.has(top)) {
        seen.add(top);
        nodes.push({ id: top, label: d.topic_title || d.topic, kind: "topic", state: state(L.data.docs.filter((x) => x.domain === d.domain && x.topic === d.topic)) });
        edges.push({ from: dom, to: top });
      }
      if (d.kind === "sources" || d.kind === "build") continue; // the graph shows what you read and review
      nodes.push({ id: d.id, label: d.file, kind: "doc", state: d.state });
      edges.push({ from: top, to: d.id });
    }
    const wrap = n("div", "lib-graph");
    wrap.append(Kit.ui.render("KnowledgeGraph", { nodes, edges, selected: L.selected }, {
      select: (id) => {
        if (!L.data.docs.some((d) => d.id === id)) return;
        L.selected = id;
        localStorage.setItem("library-doc", id);
      },
    }), n("p", "hint", "Pick a document, then List opens it with its reader and provenance."));
    const go = Kit.button("open", "selected document", () => { L.view = "list"; localStorage.setItem("library-view", "list"); draw(pane); }, "Open in the list");
    const row = n("div", "step-nav");
    row.append(go);
    wrap.append(row);
    return wrap;
  }

  // the badge stays current while you work elsewhere
  setInterval(() => { if (!document.hidden) refresh().catch(() => {}); }, 30000);
  document.addEventListener("DOMContentLoaded", () => setTimeout(() => refresh().catch(() => {}), 800));

  window.Library = { show, refresh };
})();
