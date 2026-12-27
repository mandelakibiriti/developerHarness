"use strict";
// Kit.ui: small, schema-first components for agent-harness pages.
//
// Every component is { name, description, props, actions, render }:
//   props    a JSON Schema for what it shows (the order of properties is the
//            order of arguments in OpenUI Lang),
//   actions  the names of what a person can do with it,
//   render(props, on) returns one DOM element; on[action](...) is called back.
// Kit.ui.render(name, props, on) checks props against the schema first and
// throws a list of problems, so a model's mistake fails loudly, not oddly.
// Kit.ui.openui() is the same library as an OpenUI Lang schema
// (https://www.openui.com/docs/openui-lang), so a model can write a page of
// these and Kit.ui.renderNode() draws what the parser returns.
//
// Plain DOM, no framework, no build step. Styles are in kit.css and use the
// page's own colour tokens (--fg, --bg, --border, --muted, --accent, --ok,
// --warn, --err, --panel, --secondary, --radius), with fallbacks.
(function () {
  const doc = () => globalThis.document;

  // h builds an element: h("div.k-card", {title: "x"}, child, "text", ...)
  function h(tag, attrs, ...kids) {
    const [name, ...cls] = tag.split(".");
    const node = doc().createElement(name);
    if (cls.length) node.className = cls.join(" ");
    for (const [k, v] of Object.entries(attrs || {})) {
      if (v === undefined || v === null || v === false) continue;
      if (k === "on") for (const [ev, fn] of Object.entries(v)) node.addEventListener(ev, fn);
      else if (k === "text") node.textContent = v;
      else if (k === "class") node.className = (node.className ? node.className + " " : "") + v;
      else node.setAttribute(k, v === true ? "" : String(v));
    }
    for (const kid of kids.flat(Infinity)) {
      if (kid === undefined || kid === null || kid === false) continue;
      node.append(typeof kid === "string" || typeof kid === "number" ? String(kid) : kid);
    }
    return node;
  }
  const svg = (tag, attrs) => {
    const node = doc().createElementNS("http://www.w3.org/2000/svg", tag);
    for (const [k, v] of Object.entries(attrs || {})) if (v !== undefined) node.setAttribute(k, String(v));
    return node;
  };
  const icon = (name) => (globalThis.Kit && Kit.icon ? Kit.icon(name) : null);
  // btn: the shared button vocabulary when icons.js is loaded, else plain text
  function btn(action, label, onclick, primary) {
    const b = h("button.k-btn" + (primary ? ".k-primary" : ""), { type: "button" });
    b.append(label);
    const i = icon(action);
    if (i) b.append(i);
    if (onclick) b.addEventListener("click", onclick);
    return b;
  }
  const call = (on, name, ...args) => on && typeof on[name] === "function" && on[name](...args);

  // ---- schema helpers ----
  const S = {
    str: (description, extra) => ({ type: "string", ...(description ? { description } : {}), ...extra }),
    num: (description) => ({ type: "number", ...(description ? { description } : {}) }),
    bool: (description) => ({ type: "boolean", ...(description ? { description } : {}) }),
    oneOf: (values, description) => ({ type: "string", enum: values, ...(description ? { description } : {}) }),
    list: (items, description) => ({ type: "array", items, ...(description ? { description } : {}) }),
    obj: (properties, required) => ({ type: "object", properties, required: required || Object.keys(properties), additionalProperties: false }),
  };
  const TONES = ["neutral", "ok", "warn", "err", "accent"];
  const STATES = ["draft", "review", "approved", "changes", "published", "none"];
  const stateTone = { draft: "neutral", review: "accent", approved: "ok", changes: "warn", published: "ok", none: "neutral" };

  // validate checks a value against the subset of JSON Schema used here.
  function validate(schema, value, at = "props") {
    const out = [];
    if (!schema || schema === true) return out;
    if (schema.anyOf) {
      if (!schema.anyOf.some((s) => validate(s, value, at).length === 0)) out.push(at + " does not match any allowed shape");
      return out;
    }
    if (schema.$ref) return out; // a nested component: checked when it renders
    const type = Array.isArray(value) ? "array" : value === null ? "null" : typeof value;
    if (schema.type && schema.type !== type && !(schema.type === "number" && type === "number")) {
      out.push(at + " should be " + schema.type + ", not " + type);
      return out;
    }
    if (schema.enum && !schema.enum.includes(value)) out.push(at + " should be one of " + schema.enum.join(", "));
    if (type === "string" && schema.maxLength && value.length > schema.maxLength) out.push(at + " is longer than " + schema.maxLength);
    if (type === "array" && schema.items) value.forEach((v, i) => out.push(...validate(schema.items, v, at + "[" + i + "]")));
    if (type === "object" && schema.properties) {
      for (const r of schema.required || []) if (value[r] === undefined) out.push(at + "." + r + " is required");
      for (const [k, v] of Object.entries(value)) {
        if (!schema.properties[k]) { if (schema.additionalProperties === false) out.push(at + "." + k + " is not a known property"); continue; }
        if (v !== undefined) out.push(...validate(schema.properties[k], v, at + "." + k));
      }
    }
    return out;
  }

  // ---- components ----
  const C = {};
  const def = (name, description, properties, required, render, actions = []) => {
    C[name] = { name, description, props: S.obj(properties, required), actions, render };
  };
  const NODE = { $ref: "#/$defs/Node" }; // any component, in OpenUI Lang composition

  def("Badge", "A short status word, coloured by tone.", {
    text: S.str("The word or two to show."),
    tone: S.oneOf(TONES, "neutral, ok, warn, err or accent."),
  }, ["text"], (p) => h("span.k-badge.k-" + (p.tone || "neutral"), { text: p.text }));

  def("Pipeline", "A row of numbered steps; done steps are ticked and the current one is outlined. Steps that are done or current can be picked.", {
    steps: S.list(S.obj({ label: S.str(), value: S.str("What was chosen or made at this step."), state: S.oneOf(["done", "current", "todo", "blocked"]) }, ["label", "state"])),
  }, ["steps"], (p, on) => h("ol.k-pipeline", { "aria-label": "Steps" }, p.steps.map((s, i) => {
    const open = s.state === "done" || s.state === "current";
    const b = h("button.k-step.k-" + s.state, { type: "button", disabled: !open, "aria-current": s.state === "current" ? "step" : undefined,
      on: { click: () => call(on, "pick", i) } },
    h("span.k-step-n", { "aria-hidden": "true", text: s.state === "done" ? "✓" : String(i + 1) }),
    h("span.k-step-text", {}, h("b", { text: s.label }), s.value ? h("small", { text: s.value }) : null));
    return h("li", {}, b);
  })), ["pick"]);

  def("Card", "A titled panel. body holds text and other components.", {
    title: S.str(),
    body: S.list({ anyOf: [S.str(), NODE] }, "Paragraphs and components, in order."),
    eyebrow: S.str("A small line above the title."),
    lede: S.str("One line under the title."),
  }, ["title"], (p, on) => h("section.k-card", {},
    p.eyebrow ? h("p.k-eyebrow", { text: p.eyebrow }) : null,
    h("h2.k-title", { text: p.title }),
    p.lede ? h("p.k-lede", { text: p.lede }) : null,
    (p.body || []).map((b) => (typeof b === "string" ? h("p.k-text", { text: b }) : renderAny(b, on)))));

  def("EmptyState", "What to show when a list has nothing yet, and the one thing to do about it.", {
    title: S.str(), hint: S.str(), action: S.str("The button's label, if there is something to do."),
  }, ["title"], (p, on) => h("div.k-empty", {}, h("b", { text: p.title }), p.hint ? h("p", { text: p.hint }) : null,
    p.action ? btn("start", p.action, () => call(on, "act"), true) : null), ["act"]);

  def("Loader", "A service on its way up: spinner, time taken and the usual time.", {
    name: S.str(), secs: S.num("Seconds it has taken so far."), usual: S.num("Seconds it usually takes."),
  }, ["name"], (p) => (globalThis.Kit && Kit.loader ? Kit.loader(p.name, p.secs || 0, p.usual)
    : h("span.k-loader", { role: "status", text: p.name + " is starting…" })));

  def("DocList", "Documents grouped under headings, with search and kind filters. Each item shows its review state.", {
    groups: S.list(S.obj({ title: S.str(), items: S.list(S.obj({
      id: S.str(), label: S.str(), kind: S.str("notes, sources, plan, explainer, build…"),
      state: S.oneOf(STATES), meta: S.str("A short line: a date, a size, a count."),
    }, ["id", "label", "kind"])) }, ["title", "items"])),
    filters: S.list(S.str(), "The kinds to offer as filters, in order."),
    selected: S.str("The id of the open item."),
  }, ["groups"], (p, on) => {
    let kind = "all", q = "";
    const list = h("div.k-doclist-groups");
    const draw = () => {
      list.replaceChildren();
      let shown = 0;
      for (const g of p.groups) {
        const items = g.items.filter((it) => (kind === "all" || it.kind === kind) && (!q || (it.label + " " + g.title).toLowerCase().includes(q)));
        if (!items.length) continue;
        shown += items.length;
        list.append(h("div.k-group", { role: "group", "aria-label": g.title }, h("p.k-group-title", { text: g.title }), items.map((it) =>
          h("button.k-item" + (it.id === p.selected ? ".k-active" : ""), { type: "button", "aria-current": it.id === p.selected ? "true" : undefined,
            on: { click: () => call(on, "open", it.id) } },
          h("span.k-dot.k-" + (stateTone[it.state || "none"] || "neutral"), { title: it.state || "", "aria-hidden": "true" }),
          h("span.k-item-main", {}, h("span.k-item-top", {}, h("span.k-item-label", { text: it.label }), h("span.k-kind", { text: it.kind })),
            it.meta || it.state ? h("small", { text: [it.state && it.state !== "none" ? it.state : "", it.meta || ""].filter(Boolean).join(" · ") }) : null)))));
      }
      if (!shown) list.append(h("p.k-muted", { role: "status", text: q || kind !== "all" ? "Nothing matches." : "No documents yet." }));
    };
    const search = h("input.k-input", { type: "search", placeholder: "Search", "aria-label": "Search documents",
      on: { input: (e) => { q = e.target.value.trim().toLowerCase(); draw(); } } });
    const chips = h("div.k-chips", { role: "group", "aria-label": "Filter by kind" });
    const chip = (k) => h("button.k-chip", { type: "button", "aria-pressed": String(k === kind), text: k === "all" ? "All" : k.charAt(0).toUpperCase() + k.slice(1),
      on: { click: () => { kind = k; for (const c of chips.children) c.setAttribute("aria-pressed", String(c.dataset.k === k)); draw(); call(on, "filter", k); } } });
    for (const k of ["all", ...(p.filters || [])]) { const c = chip(k); c.dataset.k = k; chips.append(c); }
    draw();
    return h("div.k-doclist", {}, search, chips, list);
  }, ["open", "filter"]);

  def("Reader", "One document with tabs: markdown, html (shown in a sandboxed frame), json or text.", {
    title: S.str(),
    tabs: S.list(S.obj({ label: S.str(), kind: S.oneOf(["markdown", "html", "json", "text"]), content: S.str() })),
    crumb: S.str("Where it lives, e.g. machine-learning / gradient-descent."),
    path: S.str("The file path, offered to copy."),
  }, ["title", "tabs"], (p, on) => {
    let cur = 0;
    const body = h("div.k-reader-body");
    const tabs = h("div.k-tabs", { role: "tablist" });
    const show = (i) => {
      cur = i;
      for (const [j, t] of [...tabs.children].entries()) { t.setAttribute("aria-selected", String(j === i)); t.tabIndex = j === i ? 0 : -1; }
      const t = p.tabs[i];
      body.replaceChildren(content(t, on));
    };
    p.tabs.forEach((t, i) => tabs.append(h("button.k-tab", { type: "button", role: "tab", text: t.label, on: {
      click: () => show(i),
      keydown: (e) => { if (e.key === "ArrowRight" || e.key === "ArrowLeft") { const n = (cur + (e.key === "ArrowRight" ? 1 : -1) + p.tabs.length) % p.tabs.length; show(n); tabs.children[n].focus(); } },
    } })));
    const head = h("div.k-reader-head", {}, h("div", {}, p.crumb ? h("p.k-eyebrow", { text: p.crumb }) : null, h("h2.k-title", { text: p.title })),
      p.path ? btn("copy", "Copy path", () => (globalThis.Kit && Kit.copy ? Kit.copy(p.path, "Path") : call(on, "copy", p.path))) : null);
    const node = h("article.k-reader", {}, head, p.tabs.length > 1 ? tabs : null, body);
    if (p.tabs.length) show(0);
    return node;
  }, ["copy"]);

  function content(t, on) {
    if (t.kind === "html") {
      // scripts run (explainers are interactive) but never with this page's origin
      return h("iframe.k-frame", { sandbox: "allow-scripts", srcdoc: t.content, title: t.label, loading: "lazy" });
    }
    if (t.kind === "markdown") {
      const md = (on && on.markdown) || (globalThis.Markdown && globalThis.Markdown.render);
      if (md) { const d = h("div.k-md"); d.innerHTML = md(t.content); return d; } // the renderer escapes its input
    }
    let text = t.content;
    if (t.kind === "json") { try { text = JSON.stringify(JSON.parse(t.content), null, 2); } catch (e) { /* show as is */ } }
    return h("pre.k-pre", { text });
  }

  def("ProvenanceAside", "Where a document came from: facts, the chain of steps it went through, and its sources.", {
    facts: S.list(S.obj({ label: S.str(), value: S.str() })),
    chain: S.list(S.obj({ label: S.str(), state: S.oneOf(["done", "current", "todo"]) })),
    sources: S.list(S.obj({ title: S.str(), url: S.str() }, ["title"])),
  }, ["facts"], (p) => h("aside.k-aside", { "aria-label": "Provenance" },
    h("p.k-group-title", { text: "Provenance" }),
    h("dl.k-facts", {}, p.facts.map((f) => [h("dt", { text: f.label }), h("dd", { text: f.value })])),
    p.chain && p.chain.length ? h("ol.k-chain", {}, p.chain.map((c) => h("li.k-" + c.state, { text: c.label }))) : null,
    p.sources && p.sources.length ? [h("p.k-group-title", { text: "Sources" }), h("ul.k-sources", {}, p.sources.map((s) =>
      h("li", {}, s.url && /^https?:\/\//.test(s.url) ? h("a", { href: s.url, target: "_blank", rel: "noopener noreferrer", text: s.title }) : s.title)))] : null));

  def("ReviewPanel", "A decision on one document: the automatic checks, a comment, and Approve, Request changes or Edit.", {
    title: S.str("What is being reviewed."),
    checks: S.list(S.obj({ label: S.str(), ok: S.bool(), detail: S.str() }, ["label", "ok"])),
    state: S.oneOf(STATES, "The current decision."),
    comment: S.str("A comment already written."),
  }, ["title", "checks"], (p, on) => {
    const failing = p.checks.filter((c) => !c.ok).length;
    const note = h("textarea.k-input.k-comment", { rows: 3, placeholder: "Comment (sent back with Request changes)", "aria-label": "Review comment" });
    note.value = p.comment || "";
    const status = h("p.k-muted", { role: "status" });
    const decide = (action, b) => {
      if (action === "changes" && !note.value.trim()) { status.textContent = "Say what to change, so the next run can do it."; note.focus(); return; }
      b.disabled = true;
      Promise.resolve(call(on, action, note.value.trim())).finally(() => { b.disabled = false; });
    };
    const approve = btn("check", failing ? "Approve anyway" : "Approve", (e) => decide("approve", e.currentTarget), true);
    const changes = btn("reset", "Request changes", (e) => decide("changes", e.currentTarget));
    const edit = btn("edit", "Edit", () => call(on, "edit"));
    return h("section.k-review", { "aria-label": "Review " + p.title },
      h("div.k-review-head", {}, h("h3.k-title", { text: p.title }), p.state ? h("span.k-badge.k-" + stateTone[p.state], { text: p.state }) : null),
      h("p.k-muted", { text: p.checks.length ? (failing ? failing + " of " + p.checks.length + " checks need a look" : "All " + p.checks.length + " checks pass") : "No automatic checks for this." }),
      h("ul.k-checks", {}, p.checks.map((c) => h("li.k-" + (c.ok ? "ok" : "warn"), {},
        h("span.k-mark", { "aria-hidden": "true", text: c.ok ? "✓" : "!" }),
        h("span", {}, h("span", { text: c.label }), c.detail ? h("small", { text: c.detail }) : null),
        h("span.k-sr", { text: c.ok ? " (passes)" : " (needs a look)" })))),
      note, h("div.k-actions", {}, approve, changes, edit), status);
  }, ["approve", "changes", "edit"]);

  def("KnowledgeGraph", "Domains, their topics and each topic's documents, laid out in columns; pick a node to see what it connects to.", {
    nodes: S.list(S.obj({ id: S.str(), label: S.str(), kind: S.oneOf(["domain", "topic", "doc"]), state: S.oneOf(STATES) }, ["id", "label", "kind"])),
    edges: S.list(S.obj({ from: S.str(), to: S.str() })),
    selected: S.str(),
  }, ["nodes", "edges"], (p, on) => graph(p, on), ["select"]);

  // graph: three columns (domain, topic, document), rows in the order given,
  // so the same data always draws the same picture.
  function graph(p, on) {
    const cols = { domain: 0, topic: 1, doc: 2 };
    const rows = [[], [], []];
    for (const n of p.nodes) rows[cols[n.kind]].push(n);
    const RH = 34, W = 720, colX = [24, 260, 500], NW = [200, 210, 196];
    const height = Math.max(1, ...rows.map((r) => r.length)) * RH + 16;
    const pos = new Map();
    rows.forEach((r, c) => {
      const off = (height - r.length * RH) / 2;
      r.forEach((n, i) => pos.set(n.id, { x: colX[c], y: Math.round(off + i * RH + 4), w: NW[c], n }));
    });
    let sel = p.selected && pos.has(p.selected) ? p.selected : "";
    const root = svg("svg", { viewBox: "0 0 " + W + " " + height, class: "k-graph-svg", role: "group", "aria-label": "Knowledge graph" });
    const inspector = h("div.k-inspector", { role: "status" });
    const near = (id) => new Set(p.edges.flatMap((e) => (e.from === id ? [e.to] : e.to === id ? [e.from] : [])));
    const draw = () => {
      root.replaceChildren();
      const lit = sel ? near(sel) : new Set();
      for (const e of p.edges) {
        const a = pos.get(e.from), b = pos.get(e.to);
        if (!a || !b) continue;
        const x1 = a.x + a.w, y1 = a.y + 13, x2 = b.x, y2 = b.y + 13, mx = (x1 + x2) / 2;
        root.append(svg("path", { d: `M${x1} ${y1}C${mx} ${y1} ${mx} ${y2} ${x2} ${y2}`,
          class: "k-edge" + (sel && (e.from === sel || e.to === sel) ? " k-lit" : "") }));
      }
      for (const { x, y, w, n } of pos.values()) {
        const g = svg("g", { class: "k-node k-" + n.kind + " k-" + (stateTone[n.state || "none"] || "neutral") + (n.id === sel ? " k-sel" : lit.has(n.id) ? " k-near" : ""),
          transform: `translate(${x} ${y})`, tabindex: "0", role: "button", "aria-pressed": String(n.id === sel), "aria-label": n.kind + " " + n.label + (n.state ? ", " + n.state : "") });
        g.append(svg("rect", { width: w, height: 26, rx: 6 }));
        g.append(svg("circle", { cx: 12, cy: 13, r: 4 }));
        const t = svg("text", { x: 24, y: 17 });
        t.textContent = n.label.length > 26 ? n.label.slice(0, 25) + "…" : n.label;
        g.append(t);
        const pick = () => { sel = n.id; draw(); call(on, "select", n.id); };
        g.addEventListener("click", pick);
        g.addEventListener("keydown", (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); pick(); } });
        root.append(g);
      }
      const s = sel && pos.get(sel);
      inspector.replaceChildren(...(s ? [h("p.k-eyebrow", { text: s.n.kind }), h("b", { text: s.n.label }), s.n.state ? h("span.k-badge.k-" + stateTone[s.n.state], { text: s.n.state }) : null,
        h("p.k-muted", { text: "Connected to " + near(sel).size }), h("div.k-chips", {}, [...near(sel)].map((id) => h("button.k-chip", { type: "button", text: pos.get(id) ? pos.get(id).n.label : id, on: { click: () => { sel = id; draw(); call(on, "select", id); } } })))]
        : [h("p.k-muted", { text: p.nodes.length ? "Pick a node to see what it connects to." : "Nothing in the knowledge folder yet." })]).filter(Boolean));
    };
    draw();
    const legend = h("div.k-legend", {}, [["domain", "Domain"], ["topic", "Topic"], ["doc", "Document"]].map(([k, l]) => h("span.k-legend-" + k, { text: l })));
    return h("div.k-graph", {}, h("div.k-graph-canvas", {}, root), h("div.k-graph-side", {}, legend, inspector));
  }

  def("PromptEditor", "An editable prompt with Copy and an optional Run.", {
    text: S.str(), label: S.str("What the prompt is for."), run: S.str("The Run button's label; leave out for copy only."),
  }, ["text"], (p, on) => {
    const ta = h("textarea.k-input.k-prompt", { rows: 10, spellcheck: "false", "aria-label": p.label || "Prompt" });
    ta.value = p.text;
    const copy = btn("copy", "Copy prompt", () => (globalThis.Kit && Kit.copy ? Kit.copy(ta.value, "Prompt") : call(on, "copy", ta.value)));
    const run = p.run ? btn("run", p.run, (e) => { const b = e.currentTarget; b.disabled = true; Promise.resolve(call(on, "run", ta.value)).finally(() => { b.disabled = false; }); }, true) : null;
    return h("div.k-prompt-box", {}, p.label ? h("p.k-group-title", { text: p.label }) : null, ta, h("div.k-actions", {}, copy, run));
  }, ["copy", "run"]);

  // ---- rendering ----
  function render(name, props, on) {
    const c = C[name];
    if (!c) throw new Error("no component " + name);
    const problems = validate(c.props, props || {}, name);
    if (problems.length) { const e = new Error(problems.join("; ")); e.problems = problems; throw e; }
    const node = c.render(props || {}, on || {});
    node.dataset.k = name;
    return node;
  }

  // renderNode draws a tree the OpenUI Lang parser returned:
  // { type: "element", typeName, props }.
  function renderNode(node, on) {
    if (!node || node.type !== "element") return null;
    return render(node.typeName, node.props, on);
  }
  function renderAny(v, on) { return v && v.type === "element" ? renderNode(v, on) : v && v.nodeType ? v : null; }

  // openui is the library as the OpenUI Lang parser wants it: one $def per
  // component, properties in argument order; Node is any component.
  function openui() {
    const names = Object.keys(C);
    const defs = { Node: { anyOf: names.map((n) => ({ $ref: "#/$defs/" + n })) } };
    for (const n of names) defs[n] = { ...C[n].props, description: C[n].description };
    return { $schema: "https://json-schema.org/draft/2020-12/schema", type: "object",
      properties: Object.fromEntries(names.map((n) => [n, { $ref: "#/$defs/" + n }])), required: names, additionalProperties: false, $defs: defs };
  }

  // prompt lists the library for a model: one line per component, its
  // arguments in order (? = optional) and what it is for.
  function prompt() {
    const arg = (k, sch, req) => k + (req ? "" : "?") + ": " + (sch.enum ? sch.enum.join("|") : sch.type === "array" ? "[…]" : sch.type || "component");
    return Object.values(C).map((c) => c.name + "(" + Object.entries(c.props.properties).map(([k, v]) => arg(k, v, c.props.required.includes(k))).join(", ") + ")  " + c.description).join("\n");
  }

  const api = { components: C, render, renderNode, validate, openui, prompt, h };
  const g = globalThis;
  g.Kit = g.Kit || {};
  g.Kit.ui = api;
  if (typeof module !== "undefined") module.exports = api;
})();
