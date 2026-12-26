"use strict";
// Overview: agent activity per day over a year. It counts both agent sessions
// (the session registry) and the harness's own model calls (chat, Architect,
// Quality and the rest, from the Trail's call log). Text only, no innerHTML.
(function () {
  const WEEKS = 52, DAY = 864e5;
  const $ = (id) => document.getElementById(id);
  const short = (v) => v >= 1e6 ? (v / 1e6).toFixed(1) + "M" : v >= 1e3 ? (v / 1e3).toFixed(1) + "k" : String(v);
  const key = (d) => d.toLocaleDateString("en-CA"); // local YYYY-MM-DD

  function stat(value, label) {
    const d = document.createElement("div");
    d.append(Object.assign(document.createElement("b"), { textContent: value }), Object.assign(document.createElement("span"), { textContent: label }));
    return d;
  }

  const days = {}; // YYYY-MM-DD -> { s: sessions, c: model calls, t: tokens }
  function render(sessions, calls, history) {
    for (const k in days) delete days[k];
    const day = (t) => (days[key(new Date(t))] ||= { s: 0, c: 0, t: 0 });
    let tokens = 0;
    const seen = new Set();
    for (const s of sessions) {
      seen.add(s.id);
      const t = s.tokens || {}, n = t.reported ? t.in + t.out + t.cache_read + t.cache_write : 0;
      const d = day(s.started); d.s++; d.t += n; tokens += n;
    }
    for (const h of history) { // sessions since forgotten from the list
      if (seen.has(h.id)) continue;
      const d = day(h.started); d.s++; d.t += h.tokens; tokens += h.tokens;
    }
    for (const c of calls) { const n = (c.prompt_tokens || 0) + (c.completion_tokens || 0); const d = day(c.t); d.c++; d.t += n; tokens += n; }
    // Columns are weeks starting Monday; the last column ends with today.
    const today = new Date(); today.setHours(12, 0, 0, 0);
    const start = new Date(today - ((today.getDay() + 6) % 7 + (WEEKS - 1) * 7) * DAY);
    const max = Math.max(1, ...Object.values(days).map((d) => d.s + d.c));
    const cells = [];
    let total = 0, active = 0;
    for (let d = start; d <= today; d = new Date(+d + DAY)) {
      const v = days[key(d)], n = v ? v.s + v.c : 0;
      total += n; active += n > 0;
      const i = document.createElement("i");
      if (n) i.className = "l" + Math.ceil((n / max) * 4);
      i.dataset.k = key(d);
      cells.push(i);
    }
    $("heatmap").replaceChildren(...cells, tip);
    $("heatmap").setAttribute("aria-label", total + " agent sessions and model calls on " + active + " days in the last " + WEEKS + " weeks");
    $("act-sum").textContent = total ? "sessions and model calls, last 12 months · hover a day" : "Nothing yet: start a session with New session or ask the model, and each day you do fills in here.";
    $("act-stats").replaceChildren(
      stat(sessions.filter((s) => s.state !== "ended").length, "running now"),
      stat(seen.size + history.filter((h) => !seen.has(h.id)).length, "agent sessions"),
      stat(calls.length, "model calls"),
      stat(active, "active days"),
      stat(short(tokens), "tokens"));
  }

  // One tooltip for every cell: the day, what ran and the tokens.
  const tip = Object.assign(document.createElement("div"), { className: "heat-tip", hidden: true });
  $("heatmap").addEventListener("mouseover", (e) => {
    const c = e.target.closest("i[data-k]");
    if (!c) return;
    const v = days[c.dataset.k] || { s: 0, c: 0, t: 0 };
    const date = new Date(c.dataset.k + "T12:00").toLocaleDateString(undefined, { weekday: "short", month: "short", day: "numeric", year: "numeric" });
    const plural = (n, w) => n + " " + w + (n === 1 ? "" : "s");
    tip.replaceChildren(Object.assign(document.createElement("b"), { textContent: date }),
      document.createTextNode(v.s + v.c ? plural(v.s, "agent session") + " · " + plural(v.c, "model call") + " · " + short(v.t) + " tokens" : "nothing ran"));
    const box = $("heatmap").getBoundingClientRect(), r = c.getBoundingClientRect();
    tip.hidden = false;
    tip.style.left = Math.min(r.left - box.left, box.width - tip.offsetWidth) + "px";
    tip.style.top = r.top - box.top - tip.offsetHeight - 6 + "px";
  });
  $("heatmap").addEventListener("mouseleave", () => (tip.hidden = true));

  async function load() {
    try {
      const [s, c] = await Promise.all(["/api/sessions", "/api/llm/calls?limit=2000"].map((u) => fetch(u).then((r) => (r.ok ? r.json() : {}))));
      if (!$("heatmap").matches(":hover")) render(s.sessions || [], c.calls || [], s.history || []); // not under the pointer
    } catch (e) { /* keep the last view */ }
  }

  // Buttons that stand in for another control, e.g. the hero's New session.
  document.addEventListener("click", (e) => {
    const b = e.target.closest("[data-click]");
    if (b) document.querySelector(b.dataset.click)?.click();
  });
  load();
  setInterval(() => { if (!document.hidden) load(); }, 15000);
})();
