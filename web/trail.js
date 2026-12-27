// Trail: what every agent did, in two views.
//  - Sessions: a table of agent and harness sessions. Open one for its
//    timeline: each event with what was asked, which model, what came back,
//    tokens and time, and a run-through of how the request went.
//  - Activity log: one line per model request: what was asked, what was
//    expected back, and whether it worked.
(function () {
  const { el, fetchJSON } = window.H;

  // What each kind of request is meant to return.
  const EXPECTED = {
    chat: "a chat answer", explainer: "an HTML explainer page", "docs-generate": "a specification",
    "floorplan-generate": "a build map", "qe-propose": "proposed quality checks", review: "a review",
    "research": "research notes", "llm-test": "a test reply",
  };
  const expected = (p) => EXPECTED[p] || (p ? p.replace(/-/g, " ") + " output" : "a reply");

  const short = (n) => n >= 1e6 ? (n / 1e6).toFixed(1) + "M" : n >= 1e3 ? (n / 1e3).toFixed(1) + "k" : String(n || 0);
  const dur = (ms) => !ms ? "—" : ms < 1000 ? Math.round(ms) + "ms" : ms < 60e3 ? (ms / 1000).toFixed(1) + "s" :
    ms < 3600e3 ? Math.floor(ms / 60e3) + "m " + Math.round((ms % 60e3) / 1000) + "s" : Math.floor(ms / 3600e3) + "h " + Math.round((ms % 3600e3) / 60e3) + "m";
  const clock = (t) => new Date(t).toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit", second: "2-digit", hourCycle: "h23" });
  const when = (t) => {
    const d = new Date(t), today = new Date();
    const hm = d.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit", hourCycle: "h23" });
    return d.toDateString() === today.toDateString() ? hm : d.toLocaleDateString(undefined, { month: "short", day: "numeric" }) + " " + hm;
  };
  const span = (s) => (s.ended ? Date.parse(s.ended) : Date.now()) - Date.parse(s.started);
  const cost = (usd) => usd ? "$" + (usd < 0.01 ? usd.toFixed(4) : usd.toFixed(2)) : "—";
  const STATUS = { ok: "Succeeded", error: "Failed", cancelled: "Cancelled", running: "Running" };
  const pill = (status) => el("span", "tr-pill " + status, STATUS[status] || status);
  const plural = (n, w) => n + " " + w + (n === 1 ? "" : "s");

  let pane, data = [], view = "sessions", open = null, query = "", filter = "all";

  function render(p) {
    pane = p;
    if (!pane.dataset.rendered) {
      pane.dataset.rendered = "1";
      setInterval(() => { if (!document.hidden && pane.offsetParent && !pane.matches(":hover")) load(); }, 10000);
    }
    load();
  }

  async function load() {
    try {
      const [t, c] = await Promise.all([fetchJSON("/api/trail"), fetchJSON("/api/llm/calls?limit=300")]);
      data = (t && t.sessions) || [];
      calls = (c && c.calls) || [];
      draw();
    } catch (e) {
      pane.replaceChildren(el("p", "hint", "Could not load the trail: " + e.message));
    }
  }
  let calls = [];

  function draw() {
    const focus = document.activeElement && document.activeElement.id === "tr-search";
    const head = el("div", "tr-head");
    const tabs = el("div", "doc-tabs");
    for (const [id, label] of [["sessions", "Sessions"], ["log", "Activity log"]]) {
      const b = el("button", "doc-tab" + (view === id ? " active" : ""), label);
      b.setAttribute("aria-pressed", String(view === id));
      b.onclick = () => { view = id; open = null; draw(); };
      tabs.appendChild(b);
    }
    const search = el("input", "tr-search");
    search.id = "tr-search";
    search.type = "search";
    search.placeholder = view === "log" ? "Search requests…" : "Search sessions, models, tasks…";
    search.value = query;
    search.setAttribute("aria-label", "Search the trail");
    search.oninput = () => { query = search.value; drawBody(); };
    const filters = el("div", "tr-filters");
    if (view === "log" && filter === "running") filter = "all"; // a logged request has finished
    for (const [id, label] of view === "log" ? [["all", "All"], ["error", "Failed"]] : [["all", "All"], ["running", "Running"], ["error", "Failed"]]) {
      const b = el("button", "tr-chip" + (filter === id ? " on" : ""), label);
      b.setAttribute("aria-pressed", String(filter === id));
      b.onclick = () => { filter = id; draw(); };
      filters.appendChild(b);
    }
    const reload = Kit.decorate(el("button", "btn secondary"), "rescan", undefined, "Reload");
    reload.onclick = load;
    head.append(tabs, search, filters, reload);
    body = el("div", "tr-body");
    pane.replaceChildren(el("section", "ide-card tr-card", "")); // one card holds the view
    pane.firstChild.append(head, body);
    drawBody();
    if (focus) { search.focus(); search.setSelectionRange(query.length, query.length); }
  }
  let body;

  function drawBody() {
    if (view === "log") return body.replaceChildren(...activityLog());
    const s = open && data.find((x) => x.id === open);
    body.replaceChildren(...(s ? sessionDetail(s) : sessionsTable()));
  }

  const matches = (text) => !query || text.toLowerCase().includes(query.toLowerCase());

  // ---- Sessions table ----
  function sessionsTable() {
    const rows = data.filter((s) => (filter === "all" || s.status === filter) &&
      matches([s.name, s.agent, s.task, s.dir, ...(s.models || [])].join(" ")));
    const tot = data.reduce((a, s) => ({ calls: a.calls + s.requests, tok: a.tok + s.tokens_in + s.tokens_out, err: a.err + s.errors, usd: a.usd + s.cost_usd }), { calls: 0, tok: 0, err: 0, usd: 0 });
    const kpis = el("div", "tr-kpis");
    for (const [v, l] of [[data.length, "sessions"], [data.filter((s) => s.status === "running").length, "running"], [tot.calls, "model calls"], [short(tot.tok), "tokens"], [tot.err, "errors"], [cost(tot.usd), "cost"]]) {
      const k = el("div", "tr-kpi" + (l === "errors" && v ? " bad" : ""));
      k.append(el("b", "", String(v)), el("span", "", l));
      kpis.appendChild(k);
    }
    if (!rows.length) {
      return [kpis, el("p", "hint tr-empty", data.length ? "No session matches." :
        "No agent work yet. Chat with the model, run a Learn stage or start a session with New session, and it appears here.")];
    }
    const table = el("table", "tr-table");
    const thead = el("thead");
    const hr = el("tr");
    const priced = data.some((s) => s.cost_usd > 0); // no Cost column until something has a price
    for (const h of ["Status", "Session", "Agent · model", "Started", "Duration", "Steps", "Tokens in → out", "Errors", ...(priced ? ["Cost"] : [])]) hr.appendChild(el("th", "", h));
    thead.appendChild(hr);
    const tb = el("tbody");
    for (const s of rows) {
      const tr = el("tr", "tr-row");
      tr.tabIndex = 0;
      tr.setAttribute("role", "button");
      tr.setAttribute("aria-label", "Open " + title(s) + ", " + (STATUS[s.status] || s.status));
      const cells = [
        ["Status", sessionPill(s)],
        ["Session", nameCell(s)],
        ["Agent · model", el("span", "tr-models", [s.agent, ...(s.models || [])].filter(Boolean).join(" · ") || "—")],
        ["Started", when(s.started)],
        ["Duration", dur(span(s))],
        ["Steps", String(s.requests + s.tools)],
        ["Tokens in → out", short(s.tokens_in) + " → " + short(s.tokens_out)],
        ["Errors", s.errors ? el("span", "tr-bad", String(s.errors)) : "0"],
        ...(priced ? [["Cost", cost(s.cost_usd)]] : []),
      ];
      for (const [label, v] of cells) {
        const td = el("td", "", typeof v === "string" ? v : "");
        td.dataset.label = label;
        if (typeof v !== "string") td.appendChild(v);
        tr.appendChild(td);
      }
      tr.onclick = () => { open = s.id; drawBody(); body.scrollTop = 0; };
      tr.onkeydown = (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); tr.onclick(); } };
      tb.appendChild(tr);
    }
    table.append(thead, tb);
    const wrap = el("div", "tr-table-wrap");
    wrap.tabIndex = 0; // scrollable by keyboard
    wrap.setAttribute("aria-label", "Sessions");
    wrap.appendChild(table);
    return [kpis, wrap];
  }
  function nameCell(s) {
    const c = el("span", "tr-name");
    c.append(el("b", "", title(s)), el("small", "", s.kind === "agent" ? (s.task || s.dir || "agent session") : "harness · " + plural(s.requests, "model call")));
    return c;
  }
  // A harness session is named by what it asked for: "Explainer, chat".
  function title(s) {
    if (s.kind === "agent") return s.name || s.id;
    const seen = [...new Set((s.steps || []).map((st) => st.purpose).filter(Boolean))];
    const t = seen.map((p) => p.replace(/-/g, " ")).join(", ");
    return t ? t[0].toUpperCase() + t.slice(1) : "Harness session";
  }
  // Failed only when every step failed; otherwise say there were errors.
  function sessionPill(s) {
    if (s.status !== "error") return pill(s.status);
    const all = s.errors >= s.requests + s.tools;
    return el("span", "tr-pill error", all ? "Failed" : plural(s.errors, "error"));
  }

  // ---- One session: summary and timeline ----
  function sessionDetail(s) {
    const back = el("button", "btn secondary tr-back", "← All sessions");
    back.onclick = () => { open = null; drawBody(); };
    const head = el("div", "tr-detail-head");
    const h = el("h2", "", title(s));
    head.append(back, h, sessionPill(s));
    const meta = el("div", "tr-kpis");
    for (const [v, l] of [[dur(span(s)), "duration"], [s.requests, "model calls"], [s.tools, "tool steps"], [short(s.tokens_in) + " → " + short(s.tokens_out), "tokens in → out"], [s.errors, "errors"], [cost(s.cost_usd), "cost"]]) {
      const k = el("div", "tr-kpi" + (l === "errors" && v ? " bad" : ""));
      k.append(el("b", "", String(v)), el("span", "", l));
      meta.appendChild(k);
    }
    const facts = el("p", "hint tr-facts", [s.agent || "Harness", (s.models || []).join(", "), s.dir, "started " + when(s.started)].filter(Boolean).join(" · "));
    const steps = (s.steps || []).filter((st) => (filter === "all" || st.status === filter) && matches([st.title, st.model, st.asked, st.result, st.error].join(" ")));
    const tl = el("ol", "tr-timeline");
    tl.setAttribute("aria-label", "Timeline of " + s.name);
    steps.forEach((st, i) => tl.appendChild(stepCard(st, i)));
    const note = s.kind === "agent" && !(s.steps || []).some((st) => st.kind === "llm")
      ? el("p", "hint", "This agent reported no events. Claude Code sessions started from the harness report each model request and tool here; other agents report only their total.") : null;
    return [head, facts, meta, ...(note ? [note] : []), steps.length ? tl : el("p", "hint", "No event matches.")];
  }

  const KIND = { llm: "Model", tool: "Tool", prompt: "Prompt", error: "Error" };
  function stepCard(st, i) {
    const li = el("li", "tr-step " + st.status + " k-" + st.kind);
    li.style.setProperty("--i", Math.min(i, 12));
    const card = el("div", "tr-step-card");
    const top = el("div", "tr-step-top");
    top.append(el("span", "tr-kind", KIND[st.kind] || st.kind), el("b", "", st.title || st.kind));
    if (st.model) top.appendChild(el("span", "tr-model", st.model));
    top.appendChild(el("time", "tr-time", clock(st.t)));
    card.appendChild(top);
    if (st.asked) card.appendChild(line("Asked", st.asked));
    if (st.kind === "llm" && st.purpose) card.appendChild(line("Expected", expected(st.purpose)));
    if (st.result) card.appendChild(line("Returned", st.result));
    if (st.error) card.appendChild(el("div", "tr-error", st.error));
    const chips = el("div", "tr-chips");
    if (st.tokens_in || st.tokens_out) chips.appendChild(el("span", "tr-metric", short(st.tokens_in) + " in · " + short(st.tokens_out) + " out"));
    if (st.duration_ms) chips.appendChild(el("span", "tr-metric", dur(st.duration_ms)));
    if (st.cost_usd) chips.appendChild(el("span", "tr-metric", cost(st.cost_usd)));
    chips.appendChild(pill(st.status));
    card.appendChild(chips);
    if (st.trail && st.trail.length) card.appendChild(thoughts(st));
    li.append(el("span", "tr-dot"), card);
    return li;
  }
  function line(label, text) {
    const p = el("p", "tr-line");
    p.append(el("span", "", label), el("span", "", text));
    return p;
  }
  // How the request went, beat by beat.
  function thoughts(st) {
    const d = el("details", "tr-thoughts");
    d.open = st.status === "running" || st.status === "error";
    const done = st.trail.filter((n) => n.status === "ok").length;
    d.appendChild(el("summary", "", "How it went · " + done + "/" + st.trail.length + " steps"));
    const ol = el("ol", "");
    for (const n of st.trail) {
      const li = el("li", "tr-beat " + n.status);
      li.append(el("span", "tr-beat-mark"), el("span", "tr-beat-label", n.label),
        el("span", "tr-beat-state", { ok: "done", error: "failed", cancelled: "cancelled", running: "working" }[n.status] || ""),
        el("time", "tr-time", clock(n.t)));
      if (n.detail) li.appendChild(el("span", "tr-beat-detail", n.detail));
      ol.appendChild(li);
    }
    d.appendChild(ol);
    return d;
  }

  // ---- Activity log ----
  function activityLog() {
    const rows = calls.filter((c) => (filter === "all" || (filter === "error" ? c.status === "error" : c.status === filter)) &&
      matches([c.purpose, c.model, c.preview, c.error].join(" ")));
    if (!rows.length) return [el("p", "hint tr-empty", calls.length ? "No request matches." : "No requests yet. They appear here as you chat or generate.")];
    const ol = el("ol", "tr-log");
    ol.tabIndex = 0; // scrollable by keyboard
    ol.setAttribute("aria-label", "Activity log");
    rows.forEach((c, i) => {
      const li = el("li", "tr-log-row " + (c.status || "ok"));
      const mark = el("span", "tr-log-mark", c.status === "error" ? "✕" : c.status === "cancelled" ? "–" : "✓");
      mark.setAttribute("aria-label", STATUS[c.status || "ok"]);
      const main = el("div", "tr-log-main");
      const top = el("div", "tr-log-top");
      top.append(el("span", "tr-kind", c.purpose || "request"), el("span", "tr-log-ask", c.preview || "(no preview)"));
      const out = c.status === "error" ? "Failed: " + (c.error || "error") : c.status === "cancelled" ? "Cancelled" :
        "Succeeded in " + dur(c.duration_ms) + " · " + short((c.prompt_tokens || 0) + (c.completion_tokens || 0)) + " tokens";
      const sub = el("div", "tr-log-sub");
      sub.append(el("span", "", "Expected " + expected(c.purpose)), el("span", c.status === "error" ? "tr-bad" : "", out), el("span", "tr-model", c.model || c.provider || ""));
      main.append(top, sub);
      li.append(el("span", "tr-log-n", String(i + 1)), mark, main, el("time", "tr-time", when(c.t)));
      if (c.call && c.status === "ok") {
        li.classList.add("tr-clickable");
        li.tabIndex = 0;
        li.title = "Show the full request and reply";
        li.onclick = () => toggleConversation(c, main);
        li.onkeydown = (e) => { if (e.key === "Enter") li.onclick(); };
      }
      ol.appendChild(li);
    });
    return [ol];
  }
  async function toggleConversation(c, main) {
    const had = main.querySelector(".tr-convo");
    if (had) return had.remove();
    const box = el("div", "tr-convo", "Loading…");
    main.appendChild(box);
    try {
      const d = await fetchJSON("/api/llm/calls/" + encodeURIComponent(c.call));
      box.replaceChildren();
      for (const m of [...((d && d.messages) || []), ...(d && d.reply ? [{ role: "assistant", content: d.reply }] : [])]) {
        if (!m || !m.content) continue;
        const b = el("div", "tr-convo-msg " + m.role);
        b.append(el("b", "", m.role === "user" ? "Request" : "Reply"), el("pre", "", m.content.length > 4000 ? m.content.slice(0, 4000) + "\n… (" + short(m.content.length) + " characters)" : m.content));
        box.appendChild(b);
      }
    } catch (e) { box.textContent = "Could not load it: " + e.message; }
  }

  window.Trail = { render };
})();
