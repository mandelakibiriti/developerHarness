"use strict";
// Agent sessions in the top bar: one chip per session (state, name, agent,
// tokens), New session to start one, and a details dialog to open, stop or
// remove it. Everything from the server is inserted as text.
(function () {
  const chips = document.getElementById("session-chips");
  const newBtn = document.getElementById("session-new");
  const dlg = document.getElementById("session-dialog");
  const detail = document.getElementById("session-detail");
  let agents = [];
  let list = [];
  let openID = "";

  function n(tag, cls, text) {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text !== undefined) e.textContent = text;
    return e;
  }

  function short(v) {
    if (v >= 1e6) return (v / 1e6).toFixed(1) + "M";
    if (v >= 1e3) return (v / 1e3).toFixed(1) + "k";
    return String(v);
  }

  function tokensLabel(s) {
    if (!s.tokens.reported) return "";
    const t = s.tokens; // cache reads and writes are most of a session's tokens
    return short(t.in + t.out + t.cache_read + t.cache_write) + " tok";
  }

  async function post(body) {
    const r = await fetch("/api/sessions", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
    if (!r.ok) throw new Error((await r.text()).trim() || "HTTP " + r.status);
    return r.json();
  }

  function chip(s) {
    const b = n("button", "session-chip " + s.state);
    b.type = "button";
    b.setAttribute("role", "listitem");
    b.title = s.agent_name + " · " + s.state + (s.task ? " · " + s.task : "");
    b.setAttribute("aria-label", s.name + ", " + s.agent_name + ", " + s.state + (tokensLabel(s) ? ", " + tokensLabel(s) : ""));
    b.append(n("span", "session-dot"), n("span", "session-name", s.name), n("span", "session-agent", s.agent_name));
    if (tokensLabel(s)) b.append(n("span", "session-tokens", tokensLabel(s)));
    b.onclick = () => showDetail(s.id);
    return b;
  }

  function render() {
    // ended sessions stay until removed, after the running ones
    const ordered = list.filter((s) => s.state !== "ended").concat(list.filter((s) => s.state === "ended"));
    chips.replaceChildren(...ordered.map(chip));
    chips.hidden = !ordered.length;
    if (detail.open) fillDetail();
  }

  async function load() {
    try {
      const r = await fetch("/api/sessions");
      if (!r.ok) return;
      const d = await r.json();
      agents = d.agents || [];
      list = d.sessions || [];
      render();
    } catch (e) { /* keep the last chips */ }
  }

  function row(label, value) {
    const r = n("div", "session-row");
    r.append(n("span", "hint", label), n("span", "", value));
    return r;
  }

  function fillDetail() {
    const s = list.find((x) => x.id === openID);
    if (!s) { detail.close(); return; }
    document.getElementById("session-detail-title").textContent = s.name;
    const body = document.getElementById("session-detail-body");
    const t = s.tokens;
    const parts = [
      row("Agent", s.agent_name),
      row("State", s.state + (s.ended ? " · ended " + new Date(s.ended).toLocaleTimeString() : "")),
      row("Started", new Date(s.started).toLocaleString()),
    ];
    if (s.task) parts.push(row("Task", s.task));
    parts.push(t.reported
      ? row("Tokens", short(t.in) + " in · " + short(t.out) + " out · " + short(t.cache_read) + " cache read · " + short(t.cache_write) + " cache write" +
          (t.cost_usd ? " · $" + t.cost_usd.toFixed(2) : ""))
      : row("Tokens", s.agent_name + " does not report tokens to the harness"));
    if (s.state !== "ended") {
      const box = n("div", "learn-prompt");
      box.append(n("code", "install-cmd", s.attach),
        Kit.button("copy", s.name + " attach command", () => Kit.copy(s.attach, "Attach command")));
      parts.push(n("p", "hint", "Open it in Terminal, or paste this into any terminal:"), box);
    }
    body.replaceChildren(...parts);

    const msg = document.getElementById("session-detail-msg");
    const act = async (fn, okText) => {
      msg.textContent = "";
      try { await fn(); if (okText) Kit.toast(okText); await load(); } catch (e) { msg.textContent = e.message; }
    };
    const actions = [];
    if (s.state !== "ended") {
      actions.push(Kit.button("terminal", s.name, () => act(() => post({ action: "open", id: s.id }), "Opened in Terminal"), "Open in Terminal"));
      actions.push(Kit.button("stop", s.name, () => act(() => post({ action: "stop", id: s.id }), s.name + " stopped")));
    } else {
      actions.push(Kit.button("clear", s.name, () => act(async () => { await post({ action: "forget", id: s.id }); detail.close(); }, s.name + " removed"), "Remove"));
    }
    const close = n("button", "btn secondary", "Close");
    close.type = "button";
    close.onclick = () => detail.close();
    actions.push(close);
    document.getElementById("session-detail-actions").replaceChildren(...actions);
  }

  function showDetail(id) {
    openID = id;
    document.getElementById("session-detail-msg").textContent = "";
    fillDetail();
    if (!detail.open) detail.showModal();
  }

  function showNew() {
    const sel = document.getElementById("session-agent");
    sel.replaceChildren(...agents.map((a) => { const o = n("option", "", a.name); o.value = a.id; return o; }));
    const msg = document.getElementById("session-msg");
    msg.textContent = agents.length ? "" : "No supported coding agent is installed (Claude Code, Codex, OpenCode, Gemini CLI or Goose).";
    document.getElementById("session-start").disabled = !agents.length;
    dlg.showModal();
    document.getElementById("session-task").focus();
  }

  document.getElementById("session-form").addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const start = document.getElementById("session-start");
    const msg = document.getElementById("session-msg");
    start.disabled = true;
    msg.textContent = "Starting…";
    try {
      await post({ action: "start", agent: document.getElementById("session-agent").value,
        task: document.getElementById("session-task").value, name: document.getElementById("session-name").value });
      dlg.close();
      document.getElementById("session-task").value = "";
      document.getElementById("session-name").value = "";
      Kit.toast("Session started");
      await load();
    } catch (e) {
      msg.textContent = "Could not start: " + e.message;
    } finally {
      start.disabled = false;
    }
  });
  document.getElementById("session-cancel").onclick = () => dlg.close();
  Kit.decorate(newBtn, "newSession");
  Kit.decorate(document.getElementById("session-start"), "start");
  newBtn.onclick = showNew;

  load();
  setInterval(() => { if (!document.hidden) load(); }, 5000);
})();
