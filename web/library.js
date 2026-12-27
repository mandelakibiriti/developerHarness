"use strict";
// Library: every document of every topic in one place, as a list with a
// reader and its provenance, or as a graph of domains, topics and documents.
// The rail badge counts what waits for your review. Everything from the
// server is shown as text; pages open in sandboxed frames.
(function () {
  const L = { data: null, view: localStorage.getItem("library-view") || "list", selected: localStorage.getItem("library-doc") || "", kind: "all" };
  const KINDS = ["plan", "notes", "sources", "explainer", "figure", "build"];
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
    return L.data;
  }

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
    if (!docs.some((d) => d.id === L.selected)) L.selected = (docs.find((d) => d.state === "review") || docs[0]).id;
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
    return [...by].map(([title, items]) => ({ title, items }));
  }

  function listView(pane) {
    const grid = n("div", "k-split lib-split");
    const reader = n("div", "lib-reader");
    const aside = n("div", "lib-aside");
    const list = Kit.ui.render("DocList", { groups: groups(), filters: KINDS.filter((k) => L.data.docs.some((d) => d.kind === k)), selected: L.selected }, {
      open: (id) => { L.selected = id; localStorage.setItem("library-doc", id); draw(pane); },
    });
    grid.append(list, reader, aside);
    open(L.data.docs.find((d) => d.id === L.selected), reader, aside);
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
    reader.replaceChildren(r, acts);
    aside.replaceChildren(await provenance(d));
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
