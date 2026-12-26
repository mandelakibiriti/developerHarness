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

  function render(sessions, calls) {
    const perDay = {};
    const add = (t) => { const k = key(new Date(t)); perDay[k] = (perDay[k] || 0) + 1; };
    let tokens = 0;
    for (const s of sessions) {
      add(s.started);
      const t = s.tokens || {};
      if (t.reported) tokens += t.in + t.out + t.cache_read + t.cache_write;
    }
    for (const c of calls) { add(c.t); tokens += (c.prompt_tokens || 0) + (c.completion_tokens || 0); }
    // Columns are weeks starting Monday; the last column ends with today.
    const today = new Date(); today.setHours(12, 0, 0, 0);
    const start = new Date(today - ((today.getDay() + 6) % 7 + (WEEKS - 1) * 7) * DAY);
    const max = Math.max(1, ...Object.values(perDay));
    const cells = [];
    let total = 0, active = 0;
    for (let d = start; d <= today; d = new Date(+d + DAY)) {
      const n = perDay[key(d)] || 0;
      total += n; active += n > 0;
      const i = document.createElement("i");
      if (n) i.className = "l" + Math.ceil((n / max) * 4);
      i.title = d.toLocaleDateString(undefined, { weekday: "short", month: "short", day: "numeric" }) + ": " + n + (n === 1 ? " run" : " runs");
      cells.push(i);
    }
    $("heatmap").replaceChildren(...cells);
    $("heatmap").setAttribute("aria-label", total + " agent sessions and model calls on " + active + " days in the last " + WEEKS + " weeks");
    $("act-sum").textContent = total ? "sessions and model calls, last 12 months · hover a day" : "Nothing yet: start a session with New session or ask the model, and each day you do fills in here.";
    $("act-stats").replaceChildren(
      stat(sessions.filter((s) => s.state !== "ended").length, "running now"),
      stat(sessions.length, "agent sessions"),
      stat(calls.length, "model calls"),
      stat(active, "active days"),
      stat(short(tokens), "tokens"));
  }

  async function load() {
    try {
      const [s, c] = await Promise.all(["/api/sessions", "/api/llm/calls?limit=2000"].map((u) => fetch(u).then((r) => (r.ok ? r.json() : {}))));
      render(s.sessions || [], c.calls || []);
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
