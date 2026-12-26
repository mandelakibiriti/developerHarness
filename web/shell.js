"use strict";

// Shared contract for the shell and the swarm modules (filetree.js, telemetry.js).
const state = {
  tools: [], profile: "", level: "beginner", gates: [], budget: null, scope: "",
  providers: [], llm: null, available: [],
};

// Harness UI component state
const harness = {
  agentStatus: "idle",
  budgetSent: 0,
};

// Helper function
function el(tag, cls, text) {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text !== undefined) e.textContent = text;
  return e;
}

async function fetchJSON(url, opts) {
  const r = await fetch(url, opts);
  const text = await r.text();
  let data = null;
  try { data = text ? JSON.parse(text) : null; } catch (e) { data = { error: text }; }
  if (!r.ok) throw new Error(data && data.error ? data.error : ("HTTP " + r.status));
  return data;
}

async function setLevel(level) {
  const d = await fetchJSON("/api/level", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ level }),
  });
  state.level = d.level;
  document.getElementById("level-select").value = d.level;
  return d;
}

// The top-bar model selector is the single source of truth: every tab's chat
// and generation reads state.llm.provider/model, so selections stay consistent.
async function sendChat(messages, mode, opts) {
  opts = opts || {};
  const prov = opts.provider !== undefined ? opts.provider : (state.llm && state.llm.provider);
  const model = opts.model !== undefined ? opts.model : (state.llm && state.llm.model);
  return fetchJSON("/api/chat", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ messages, mode, level: state.level, provider: prov, model }),
  });
}

function currentModel() {
  return { provider: state.llm && state.llm.provider, model: state.llm && state.llm.model };
}

window.H = { el, fetchJSON, state, setLevel, sendChat, currentModel, setWorkdir: (p) => setWorkdir(p), startBuild: (g) => startBuild(g) };

function renderScopeMetric(container) {
  if (!state.scope) return;

  const card = el('harness-metric-card', '', '');
  card.className = 'harness-metric-card status-info';
  card.setAttribute('title', 'Scope');

  const title = el('div', 'mc-title', 'Scope');
  card.appendChild(title);

  const value = el('div', 'mc-value', state.scope);
  card.appendChild(value);

  const status = el('div', 'mc-status', 'configured');
  status.classList.add('status-info');
  card.appendChild(status);

  container.appendChild(card);
}

// ---- Cybersecurity: the guard that watches the agent, and ARTEX for your own apps ----

async function renderSecurity() {
  const pane = document.getElementById("pane-security");
  const card = (title, ...kids) => { const c = el("section", "ov-card"); c.append(el("h2", "ov-title", title), ...kids); return c; };
  const cmd = (text) => { const b = el("div", "learn-prompt"); b.append(el("code", "install-cmd", text), Kit.button("copy", "command", () => Kit.copy(text, "Command"))); return b; };
  const steps = (...xs) => { const ol = el("ol", "learn-steps"); ol.append(...xs.map((x) => el("li", "", x))); return ol; };
  let artex = el("p", "hint", "Looking for ARTEX…");
  pane.replaceChildren(
    el("p", "hint", "Two kinds of protection: a guard on what the agent may do on this machine, and penetration tests you run against your own apps."),
    card("Agent guard",
      el("p", "hint", "harness guard runs before every agent tool call. It refuses edits to gates and evals, reading secrets, and dangerous commands. Score its rules on the test cases:"),
      cmd("harness guard eval")),
    card("Penetration testing with ARTEX", artex,
      steps("Point ARTEX only at apps you own, like a Vercel preview of your project. Never production, never someone else's site.",
        "Set the allowed hosts and ports in harness.json (the scoped tool), then review and confirm them:",
        "Start the security profile, open ARTEX and run the scan. Fix what it finds and add each finding as a test."),
      cmd("harness scope"), cmd("harness scope --confirm"), cmd("harness down && harness up --profile security")));
  try {
    const d = await fetchJSON("/hub/api/hub");
    const have = (d.tools || []).find((x) => x.id === "artex"), rec = (d.recommended || []).find((x) => x.id === "artex");
    artex.replaceWith(have ? appRow(have) : rec ? recommendedRow(rec, true) : el("p", "hint", "ARTEX is not on this machine."));
  } catch (e) { artex.textContent = "Could not read the hub: " + e.message; }
}

// ---- tabs ----

// The left rail: Overview, three groups that fold, and Settings on its own.
const TABS = [
  { id: "overview", label: "Overview" },
  { group: "Research & learning", tabs: [["research", "Research"], ["learn", "Learn"], ["telemetry", "Telemetry"], ["trail", "Trail"]] },
  { group: "Build", tabs: [["architect", "Architect"], ["map", "Map"], ["explorer", "Explorer"], ["graph", "Graph"]] },
  { group: "Assurance", tabs: [["evals", "Evals"], ["qe", "Quality"], ["security", "Cybersecurity"]] },
  { id: "settings", label: "Settings" },
];

function renderTabs() {
  const tab = (id, label) => {
    const b = el("button", "tab" + (id === "overview" ? " active" : ""), label);
    b.type = "button";
    b.dataset.tab = id;
    b.onclick = () => showPane(id, b);
    return b;
  };
  document.getElementById("tabs").replaceChildren(...TABS.map((t) => {
    if (!t.group) return tab(t.id, t.label);
    const d = el("details", "rail-group");
    const key = "rail-" + t.group;
    d.open = localStorage.getItem(key) !== "closed";
    d.ontoggle = () => localStorage.setItem(key, d.open ? "open" : "closed");
    d.append(el("summary", "", t.group), ...t.tabs.map(([id, label]) => tab(id, label)));
    return d;
  }));
}

function showPane(id, btn) {
  btn = btn || document.querySelector('.tab[data-tab="' + id + '"]');
  document.querySelectorAll(".pane").forEach((p) => (p.hidden = true));
  document.getElementById("pane-" + id).hidden = false;
  document.querySelectorAll(".tab").forEach((b) => { b.classList.remove("active"); b.removeAttribute("aria-current"); });
  if (btn) {
    btn.classList.add("active");
    btn.setAttribute("aria-current", "page");
    const g = btn.closest("details");
    if (g) g.open = true; // a link into a folded group opens it
  }
  if (id === "research" && window.Learn) window.Learn.showResearch(document.getElementById("pane-research"));
  if (id === "learn" && window.Learn) window.Learn.showLearn(document.getElementById("pane-learn"));
  if (id === "telemetry" && window.Telemetry) window.Telemetry.show(document.getElementById("pane-telemetry"));
  if (id === "architect") renderArchitect();
  if (id === "map") renderMap();
  if (id === "graph") renderGraph();
  if (id === "trail") renderTrail();
  if (id === "explorer") renderExplorer();
  if (id === "settings") renderSettings();
  if (id === "evals" && window.Evals) window.Evals.show(document.getElementById("pane-evals"));
  if (id === "qe" && window.QE) window.QE.show(document.getElementById("pane-qe"));
  if (id === "security") renderSecurity();
}

// ---- status ----

async function loadStatus() {
  try {
    const s = await fetchJSON("/api/status");
    state.profile = s.profile;
    state.level = s.level;
    state.tools = s.tools || [];
    state.scope = s.scope || "";
    document.getElementById("profile").textContent = s.profile || "";
    if (s.project) { // several instances can be open at once: say which folder this one tracks
      const name = s.project.split(/[\\/]/).filter(Boolean).pop();
      const badge = document.getElementById("project");
      badge.textContent = name;
      badge.title = s.project;
      badge.hidden = false;
      document.title = name + " · DevEx Harness";
    }
    document.getElementById("level-select").value = s.level || "beginner";
    renderOverview();
  } catch (e) { /* not ready */ }
}

// ---- global model selector (top bar) ----

// ---- top-bar model picker: every model whose provider key works, grouped by provider ----

async function loadAvailable(refresh) {
  try {
    const d = await fetchJSON("/api/llm/available" + (refresh ? "?refresh=1" : ""));
    state.available = d.providers || [];
  } catch (e) { state.available = []; }
  renderModelSelector();
  return state.available;
}

function renderModelSelector() {
  const sel = document.getElementById("model-select");
  if (!sel) return;
  sel.innerHTML = "";
  const working = state.available.filter((p) => p.ok && p.models.length);
  sel.disabled = !working.length;
  if (!working.length) {
    sel.appendChild(el("option", "", "No working key. Add one in Settings"));
    return;
  }
  for (const p of working) {
    const group = el("optgroup", "");
    group.label = p.label || p.provider;
    for (const m of p.models) {
      const o = el("option", "", m);
      o.value = JSON.stringify([p.provider, m]);
      group.appendChild(o);
    }
    sel.appendChild(group);
  }
  const cur = state.llm && JSON.stringify([state.llm.provider, state.llm.model]);
  if (cur && [...sel.options].some((o) => o.value === cur)) sel.value = cur;
  else sel.dispatchEvent(new Event("change")); // saved model no longer works: use the first that does
}

async function ensureProviders() {
  if (state.providers.length) return;
  try {
    const d = await fetchJSON("/api/llm");
    state.providers = d.providers || [];
    state.llm = d;
  } catch (e) { /* no llm */ }
}

// ---- overview ----

function renderOverview() {
  const ov = document.getElementById("overview");
  ov.innerHTML = "";

  // Harness UI: Metric Cards container
  const metricContainer = el("div", "metric-cards");
  ov.appendChild(metricContainer);
  renderScopeMetric(metricContainer);

  // healthy tools are already listed under "Tools on your machine"; only surface failures here
  for (const t of state.tools.filter((x) => x.status === "error")) {
    const row = el("div", "tool-row");
    row.appendChild(el("span", "status-dot " + (t.healthy ? "ok" : t.status === "error" ? "err" : "warn")));
    row.appendChild(el("span", "tool-name", t.tab + " (" + t.id + ")"));
    row.appendChild(el("span", "tool-status", t.status + (t.error ? ": " + t.error : "")));
    if (t.upstream) {
      const a = el("a", "open", "open ↗");
      a.href = t.upstream; a.target = "_blank"; a.rel = "noopener";
      row.appendChild(a);
    }
    ov.appendChild(row);
  }
}

// ---- overview: tools on this machine and recommended ones ----
// Both lists come from the hub catalog (/hub), the same one the Hub page shows.

const hub = { token: "" };
const PROFILE_LABEL = { learn: "learning", factory: "software factory" };

function hubPost(kind, body) {
  return fetchJSON("/hub/api/" + kind, {
    method: "POST",
    headers: { "Content-Type": "application/json", "X-Hub-Token": hub.token },
    body: JSON.stringify(body),
  });
}

function appsMessage(text) { document.getElementById("apps-msg").textContent = text || ""; }

async function loadApps() {
  const box = document.getElementById("apps");
  const rec = document.getElementById("recommended");
  const refresh = document.getElementById("apps-refresh");
  refresh.disabled = true;
  box.replaceChildren(el("p", "hint", "Looking for tools…"));
  try {
    const d = await fetchJSON("/hub/api/hub");
    hub.token = d.token || "";
    updatesMessage(d.update_check);
    const tools = d.tools || [];
    box.replaceChildren(...tools.map(appRow));
    if (tools.some((t) => t.state === "starting")) setTimeout(loadApps, 3000); // until it answers
    if (!tools.length) box.replaceChildren(el("p", "hint", "No supported tools found on this machine."));
    const recs = d.recommended || [];
    rec.replaceChildren(...recs.map((t) => recommendedRow(t)));
    if (!recs.length) rec.replaceChildren(el("p", "hint", "Everything recommended for your workflows is installed."));
  } catch (e) {
    box.replaceChildren(el("p", "hint", "Could not scan for tools: " + e.message));
  } finally {
    refresh.disabled = false;
  }
}

function rowText(name, about) {
  const text = el("div", "app-text");
  text.appendChild(el("span", "tool-name", name));
  text.appendChild(el("span", "hint", about));
  return text;
}

// When the hub last checked for updates and what it found. The hub checks
// weekly on its own; Check for updates asks now.
function updatesMessage(c) {
  const m = document.getElementById("updates-msg");
  if (!m || !c) return;
  const at = c.checked_at && new Date(c.checked_at).getFullYear() > 2000 ? new Date(c.checked_at).toLocaleString() : "";
  m.textContent = c.running ? "Checking for updates…" : !at ? "Updates not checked yet." :
    "Updates checked " + at + ": " + (c.available ? c.available + " with a newer version, marked below and in the Learn tab." : "everything is current.");
}

async function checkUpdates(button) {
  button.disabled = true;
  document.getElementById("updates-msg").textContent = "Checking GitHub, npm and Homebrew…";
  try {
    const r = await fetch("/hub/api/updates", { method: "POST", headers: { "Content-Type": "application/json", "X-Hub-Token": hub.token }, body: "{}" });
    if (!r.ok && r.status !== 409) throw new Error((await r.text()).trim() || "HTTP " + r.status);
    await loadApps();
  } catch (e) {
    document.getElementById("updates-msg").textContent = "Could not check for updates: " + e.message;
  } finally {
    button.disabled = false;
  }
}

// updateBits shows a newer version: a tag, the update command to copy, and
// where to read the changes. Empty when the tool is current.
function updateBits(t) {
  const u = t.update;
  if (!u) return [];
  const label = "update available" + (u.latest ? ": " + u.pinned + " → " + u.latest : "") + (u.behind ? " (" + u.behind + (u.behind === 1 ? " commit)" : " commits)") : "");
  const out = [el("span", "update-tag", label)];
  if (u.command) out.push(Kit.button("copy", t.name + " update command", () => Kit.copy(u.command, "Update command for " + t.name), "Copy update command"));
  if (u.review) out.push(Kit.link("open", t.name + " changes", u.review, "Review changes"));
  return out;
}

// updateLine puts the update on its own full-width line under a row, so the
// row's own text and buttons keep their room. tagOnly: just say it moved.
function updateLine(t, tagOnly) {
  const bits = updateBits(t);
  if (!bits.length) return null;
  const line = el("div", "app-update");
  line.append(...(tagOnly ? bits.slice(0, 1) : bits));
  return line;
}

function appRow(t) {
  const row = el("div", "app-row");
  const dot = el("span", "status-dot " + (t.state === "unlaunchable" ? "" : "ok"));
  dot.title = t.state === "unlaunchable" ? "found, but there is nothing to launch" : t.state;
  const mem = t.memory_mb ? " · " + (t.memory_mb >= 1024 ? (t.memory_mb / 1024).toFixed(1) + " GB" : t.memory_mb + " MB") : "";
  row.append(dot, rowText(t.name, t.role + (t.state === "running" ? " · running" + mem : "")));

  const actions = el("div", "app-actions");
  if (t.state === "running" && t.url) actions.append(Kit.link("launch", t.name, t.url)); // open it, also when the hub started it
  if (t.state === "starting") actions.append(el("span", "hint", "starting…"));
  if (t.can_stop) {
    actions.append(Kit.button("stop", t.name, async (ev) => {
      ev.currentTarget.disabled = true;
      appsMessage("");
      try { await hubPost("stop", { id: t.id }); } catch (e) { appsMessage("Could not stop " + t.name + ": " + e.message); }
      setTimeout(loadApps, 1500);
    }));
  } else if (t.can_start) {
    actions.append(Kit.button("launch", t.name, async (ev) => {
      ev.currentTarget.disabled = true;
      appsMessage("");
      try { await hubPost("start", { id: t.id }); } catch (e) { appsMessage("Could not launch " + t.name + ": " + e.message); }
      setTimeout(loadApps, 1500);
    }));
  } else if (t.hint && t.state === "ready") {
    actions.append(el("code", "app-hint", t.hint));
    actions.append(Kit.button("copy", t.name, () => Kit.copy(t.hint, "Command")));
  }
  row.append(actions);
  const upd = updateLine(t);
  if (upd) row.append(upd);
  return row;
}

// copyOnly rows (Research and Learn) offer the install command to copy and
// run yourself instead of the approve-and-run dialog.
function recommendedRow(t, copyOnly) {
  const row = el("div", "app-row");
  row.append(el("span", "status-dot idle"));
  const why = (t.profiles || []).map((p) => PROFILE_LABEL[p] || p).join(" and ");
  row.append(rowText(t.name, t.role + (why ? " · for " + why : "")));
  const actions = el("div", "app-actions");
  if (copyOnly && t.install_cmd) actions.append(copyCommand(t));
  else if (t.install_blocked) actions.append(el("span", "hint", t.install_blocked));
  else actions.append(Kit.button("install", t.name, () => askInstall(t)));
  row.append(actions);
  const upd = updateLine(t, true); // not installed: Install keeps the reviewed pin
  if (upd) row.append(upd);
  return row;
}

function copyCommand(t) {
  return Kit.button("copy", t.name + " install command", // one line, so a failed step stops the rest when pasted into a terminal
    () => Kit.copy(t.install_cmd.split("\n").join(" && "), "Install command for " + t.name));
}

// The command the user approves is the command the server runs: the server
// refuses the request if its own copy differs.
function askInstall(t) {
  const dlg = document.getElementById("install-dialog");
  const manager = t.install_cmd.split(" ")[0];
  const source = { brew: "Homebrew", npm: "the npm registry", pipx: "PyPI" }[manager] || manager;
  document.getElementById("install-title").textContent = "Install " + t.name + "?";
  document.getElementById("install-cmd").textContent = t.install_cmd;
  document.getElementById("install-note").textContent =
    "This downloads software from " + source + " and runs it on your Mac with your permissions. " + (t.note || "");
  const log = document.getElementById("install-log");
  log.hidden = true;
  log.textContent = "";
  const go = document.getElementById("install-go");
  const close = document.getElementById("install-close");
  Kit.decorate(go, "install");
  go.hidden = false;
  go.disabled = false;
  close.textContent = "Cancel";
  go.onclick = async () => {
    go.disabled = true;
    log.hidden = false;
    log.textContent = "Starting…";
    try {
      await hubPost("install", { id: t.id, command: t.install_cmd });
      await followInstall(t, log, close);
    } catch (e) {
      log.textContent = "Could not install: " + e.message;
      close.textContent = "Close";
    }
  };
  dlg.showModal();
}

async function followInstall(t, log, close) {
  for (;;) {
    await new Promise((r) => setTimeout(r, 1000));
    const j = await fetchJSON("/hub/api/install?id=" + encodeURIComponent(t.id));
    log.textContent = (j.tail || []).join("\n") || "Working…";
    if (j.state === "running") continue;
    log.textContent += "\n\n" + (j.state === "done" ? t.name + " is installed." : "Failed: " + j.error);
    document.getElementById("install-go").hidden = true;
    close.textContent = "Close";
    loadApps();
    return;
  }
}

function initOverview() {
  const refresh = document.getElementById("apps-refresh");
  Kit.decorate(refresh, "rescan");
  refresh.onclick = loadApps;
  const upd = document.getElementById("apps-updates");
  Kit.decorate(upd, "updates");
  upd.onclick = () => checkUpdates(upd);
  Kit.decorate(document.getElementById("hub-link"), "hub");
  Kit.decorate(document.getElementById("terminal-btn"), "terminal");
  document.getElementById("install-close").onclick = () => document.getElementById("install-dialog").close();
  loadApps();
}

// ---- chat component ----

// openInExplorer opens a project file in the Explorer tab (switching to it and
// scrolling to an optional 1-based line). Used by chat "Files:" links.
async function openInExplorer(path, line) {
  showPane("explorer");
  await renderExplorer();
  try {
    const d = await fetchJSON("/api/files?path=" + encodeURIComponent(path) + "&mode=read");
    if (window.Explorer && window.Explorer.open) window.Explorer.open(path, d.content, line || 0);
  } catch (e) {
    alert("Could not open " + path + ": " + e.message);
  }
}

// contextFn (optional) returns text the agent should see with the next turn, e.g.
// the editor buffer; it is sent only when it changed, to keep history small.
function buildChat(mode, contextFn) {
  const wrap = el("div", "chat");
  const log = el("div", "chat-log");
  const inputWrap = el("div", "chat-input");
  const input = el("textarea", "", "");
  input.placeholder = "Ask about the architecture, requirements, or next step… (@ to attach files)";
  if (window.Mentions) window.Mentions.attach(input);
  const send = Kit.decorate(el("button", "btn", ""), "send");
  const history = [];
  inputWrap.appendChild(input);
  inputWrap.appendChild(send);
  wrap.appendChild(log);
  wrap.appendChild(inputWrap);

  function append(role, content) {
    const msg = el("div", "msg " + role);
    msg.appendChild(el("div", "role", role === "user" ? "You" : "Assistant"));
    const bubble = el("div", "bubble", content);
    msg.appendChild(bubble);
    log.appendChild(msg);
    log.scrollTop = log.scrollHeight;
    return bubble;
  }

  let lastCtx = "";
  async function ask(text) {
    if (!text || send.disabled) return;
    append("user", text);
    send.disabled = true; // before awaiting context, so a second Enter can't double-send
    Kit.decorate(send, "send", undefined, "Sending");
    wrap.classList.add("busy");
    // Show a "Thinking…" indicator immediately, before the (possibly slow)
    // context fetch and model call, so the user waits instead of re-asking.
    const bubble = append("assistant", "");
    // The steps the agent takes, live, then folded above the answer.
    const proc = agentSteps();
    bubble.appendChild(proc.box);
    try {
      // contextFn may return a plain string, or { text, sources } where
      // sources are file references to render as clickable "Files:" links.
      const readStep = proc.step("Reading the project context");
      const ctxResult = contextFn ? await contextFn(text) : "";
      const ctx = typeof ctxResult === "string" ? ctxResult : (ctxResult && ctxResult.text) || "";
      const sources = (ctxResult && ctxResult.sources) || [];
      const withCtx = ctx && ctx !== lastCtx ? text + "\n\n" + ctx : text;
      lastCtx = ctx || lastCtx;
      readStep.done(sources.length ? sources.length + " file" + (sources.length === 1 ? "" : "s") + " attached" : ctx ? "context attached" : "no extra context");
      history.push({ role: "user", content: withCtx });
      const m = currentModel();
      const askStep = proc.step("Asking " + (m.model || "the model"));
      const d = await sendChat(history, mode, {});
      askStep.done();
      proc.finish();
      bubble.replaceChildren(proc.box);
      const body = el("div", "reply-md");
      body.innerHTML = window.Markdown ? window.Markdown.render(d.reply) : "";
      if (!window.Markdown) body.textContent = d.reply;
      bubble.appendChild(body);
      proc.usage(); // tokens from the call just logged
      if (sources.length) {
        const box = el("div", "chat-sources", "");
        box.appendChild(el("span", "chat-sources-label", "Files:"));
        for (const s of sources.slice(0, 20)) {
          if (!s || !s.file) continue;
          const a = el("a", "chat-source-link", (s.line ? s.file + ":" + s.line : s.file));
          a.href = "#";
          if (s.label) a.title = s.label;
          a.addEventListener("click", (ev) => { ev.preventDefault(); openInExplorer(s.file, s.line || 0); });
          box.appendChild(a);
        }
        bubble.appendChild(box);
      }
      history.push({ role: "assistant", content: d.reply });
    } catch (e) {
      proc.fail(e.message);
      bubble.replaceChildren(proc.box);
      const err = el("div", "reply-err", "Error: " + e.message);
      bubble.appendChild(err);
    } finally {
      wrap.classList.remove("busy");
      send.disabled = false;
      Kit.decorate(send, "send");
    }
  }

  function sendTurn() {
    if (send.disabled) return; // keep the draft while a reply is pending
    const text = input.value.trim();
    input.value = "";
    ask(text);
  }

  send.onclick = sendTurn;
  input.addEventListener("keydown", (e) => {
    if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); sendTurn(); }
  });

  return { wrap, append, history, input, ask };
}

// agentSteps is the live process view of one chat turn: each step with a
// status mark and its time, then folded to "Worked for 12.4s · 2 steps".
function agentSteps() {
  const box = el("details", "agent-steps");
  box.open = true;
  const sum = el("summary", "as-sum");
  const label = el("span", "as-label", "Working");
  const clock = el("span", "as-clock", "0.0s");
  sum.append(el("span", "as-spin"), label, clock);
  const list = el("ol", "as-list");
  box.append(sum, list);
  const t0 = performance.now();
  const secs = (a, b) => ((b - a) / 1000).toFixed(1) + "s";
  const tick = setInterval(() => { clock.textContent = secs(t0, performance.now()); }, 100);
  const steps = [];
  function step(text) {
    const li = el("li", "as-step running");
    const time = el("span", "as-time", "");
    const note = el("span", "as-note", "");
    li.append(el("span", "as-mark"), el("span", "as-text", text), note, time);
    list.appendChild(li);
    const s0 = performance.now();
    const t = setInterval(() => { time.textContent = secs(s0, performance.now()); }, 100);
    const s = { li, note, done(n) { clearInterval(t); time.textContent = secs(s0, performance.now()); li.className = "as-step ok"; if (n) note.textContent = n; },
      fail(n) { clearInterval(t); li.className = "as-step err"; if (n) note.textContent = n; } };
    steps.push(s);
    return s;
  }
  function stop(text, cls) {
    clearInterval(tick);
    box.classList.add(cls);
    label.textContent = text + " " + secs(t0, performance.now());
    clock.textContent = steps.length + " step" + (steps.length === 1 ? "" : "s");
  }
  return {
    box, step,
    finish() { stop("Worked for", "done"); box.open = false; },
    fail(msg) { const open = steps.find((s) => s.li.classList.contains("running")); if (open) open.fail(msg); stop("Stopped after", "failed"); },
    async usage() {
      try {
        const c = ((await fetchJSON("/api/llm/calls?limit=1")).calls || [])[0];
        if (c && c.status === "ok" && steps.length) steps[steps.length - 1].note.textContent = (c.prompt_tokens || 0) + " → " + (c.completion_tokens || 0) + " tokens";
      } catch (e) { /* the steps stand without tokens */ }
    },
  };
}

// ---- architect ----

async function renderArchitect() {
  const pane = document.getElementById("pane-architect");
  if (pane.dataset.rendered) return;
  pane.dataset.rendered = "1";
  pane.innerHTML = "";

  // ---- 1. generate bar ----
  const gen = el("section", "gen-card");
  const genHead = el("div", "gen-head");
  genHead.appendChild(el("span", "gen-title", "Generate architecture spec"));
  genHead.appendChild(el("span", "hint", "Writes architecture.md, functional-requirements.md and api-contract.md to docs/ in " + (state.workdir || "the project")));
  gen.appendChild(genHead);
  const genRow = el("div", "row");
  const goal = el("input", "", "");
  goal.placeholder = "What are you building? e.g. 'A todo app: web UI + REST API + Postgres' (@ to attach docs)";
  if (window.Mentions) window.Mentions.attach(goal);
  goal.setAttribute("aria-label", "Project goal");
  const genBtn = el("button", "btn", "Generate spec");
  const stopBtn = el("button", "btn destructive", "■ Stop");
  stopBtn.hidden = true;
  genRow.appendChild(goal);
  genRow.appendChild(genBtn);
  genRow.appendChild(stopBtn);
  gen.appendChild(genRow);
  const genStatus = el("p", "test-out", "");
  genStatus.setAttribute("role", "status");
  gen.appendChild(genStatus);
  pane.appendChild(gen);

  // ---- 2. spec editor (left) | agent chat (right) ----
  const grid = el("div", "ide ide-docs");
  const docCard = el("section", "ide-card");
  const docHead = el("div", "ide-head");
  docHead.appendChild(el("span", "", "Specification"));
  const docPick = el("select", "doc-pick");
  docPick.setAttribute("aria-label", "Open a document from docs/");
  docHead.appendChild(docPick);
  docHead.appendChild(el("span", "spacer"));
  const modeBtn = el("button", "btn secondary", "Edit");
  modeBtn.title = "Switch between the rendered preview and the markdown source";
  docHead.appendChild(modeBtn);
  const dirtyLabel = el("span", "sub", "");
  const saveBtn = el("button", "btn", "Save");
  saveBtn.title = "Save (⌘/Ctrl + S)";
  docHead.appendChild(dirtyLabel);
  docHead.appendChild(saveBtn);
  docCard.appendChild(docHead);
  const docWrap = el("div", "editor mono");
  const docTa = el("textarea", "", "");
  docTa.spellcheck = true;
  docTa.setAttribute("aria-label", "Specification markdown");
  const docView = el("div", "md-preview");
  docView.setAttribute("aria-label", "Specification preview");
  docWrap.appendChild(docView);
  docWrap.appendChild(docTa);
  docCard.appendChild(docWrap);

  const chatCard = el("section", "ide-card");
  const chatHead = el("div", "ide-head");
  chatHead.appendChild(el("span", "", "Discuss with the agent"));
  const chatSub = el("span", "sub", "");
  chatHead.appendChild(chatSub);
  chatCard.appendChild(chatHead);

  let docs = [];      // file names in /docs
  let current = null; // open file name
  let savedText = ""; // last saved content, for the unsaved-changes guard

  const chat = buildChat("architect", () => {
    if (!current) return "";
    return "Specification document open in the editor: docs/" + current +
      " (other docs: " + (docs.filter((d) => d !== current).join(", ") || "none") + ")\n\n" +
      docTa.value.slice(0, 16000);
  });
  chat.input.placeholder = "Discuss the spec: gaps, risks, trade-offs… (Enter to send, @ to attach files)";
  chatCard.appendChild(chat.wrap);
  chat.append("assistant", "Generate a spec above or open one on the left. I can see the document you have open, so ask me to review it, find gaps, or weigh trade-offs.");

  grid.appendChild(docCard);
  grid.appendChild(chatCard);
  pane.appendChild(grid);
  if (window.Learn) pane.appendChild(window.Learn.skillGuide("coding", "software architecture"));

  // ---- footer ----
  const reviewBtn = el("button", "btn secondary", "Review with Plannotator");
  const scaleLink = el("a", "hint", "Architecture principles → designed-to-scale.vercel.app");
  scaleLink.href = "https://designed-to-scale.vercel.app/";
  scaleLink.target = "_blank";
  scaleLink.rel = "noopener";
  const bottom = el("div", "chat-actions");
  bottom.appendChild(reviewBtn);
  bottom.appendChild(scaleLink);
  pane.appendChild(bottom);

  // ---- behaviour ----
  const isDirty = () => current !== null && docTa.value !== savedText;
  const confirmDiscard = () => !isDirty() || confirm("Discard unsaved changes to " + current + "?");
  function setStatus(text, cls) { genStatus.textContent = text; genStatus.className = "test-out " + (cls || ""); }
  function updateDirty() { dirtyLabel.textContent = isDirty() ? "Unsaved changes" : ""; saveBtn.disabled = !isDirty(); }

  // folders become groups in the dropdown, so long lists stay navigable
  function renderDocTabs() {
    docPick.replaceChildren();
    const groups = new Map();
    for (const name of docs) {
      const i = name.lastIndexOf("/");
      const dir = i < 0 ? "" : name.slice(0, i);
      if (!groups.has(dir)) groups.set(dir, dir ? Object.assign(document.createElement("optgroup"), { label: "docs/" + dir }) : docPick);
      const o = el("option", "", name.slice(i + 1).replace(/\.md$/, ""));
      o.value = name;
      o.title = "docs/" + name;
      groups.get(dir).appendChild(o);
    }
    for (const g of groups.values()) if (g !== docPick) docPick.appendChild(g);
    docPick.disabled = !docs.length;
    docPick.value = current || "";
  }
  docPick.onchange = () => {
    if (docPick.value !== current && confirmDiscard()) openDoc(docPick.value);
    else docPick.value = current || "";
  };

  // the spec reads as rendered markdown; Edit switches to the source
  let editing = false;
  function setEditing(on) {
    editing = on || !current;
    docView.innerHTML = window.Markdown ? window.Markdown.render(docTa.value) : "";
    docView.hidden = editing;
    docTa.hidden = !editing;
    modeBtn.textContent = editing ? "Preview" : "Edit";
    modeBtn.disabled = !current;
  }
  modeBtn.onclick = () => setEditing(!editing);

  function showEmpty() {
    current = null;
    savedText = "";
    docTa.value = "";
    docTa.disabled = true;
    docTa.placeholder = "No specification yet. Describe what you are building above and click Generate spec.";
    chatSub.textContent = "";
    renderDocTabs();
    setEditing(true);
    updateDirty();
  }

  async function openDoc(name) {
    try {
      const d = await fetchJSON("/api/docs?name=" + encodeURIComponent(name));
      current = name;
      savedText = d.content;
      docTa.disabled = false;
      docTa.value = d.content;
      docTa.scrollTop = 0;
      chatSub.textContent = "· sees docs/" + name;
      renderDocTabs();
      setEditing(false);
      updateDirty();
    } catch (e) { setStatus("✗ Could not open " + name + ": " + e.message, "err"); }
  }

  async function loadDocs(openName) {
    try {
      const d = await fetchJSON("/api/docs");
      docs = (d.files || []).map((f) => f.name);
    } catch (e) { docs = []; }
    const target = openName && docs.includes(openName) ? openName : (docs.includes(current) ? current : docs[0]);
    if (target) await openDoc(target); else showEmpty();
  }

  async function save() {
    if (!isDirty()) return;
    saveBtn.disabled = true;
    try {
      await fetchJSON("/api/docs?name=" + encodeURIComponent(current), {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ content: docTa.value }),
      });
      savedText = docTa.value;
      dirtyLabel.textContent = "Saved ✓";
      setTimeout(updateDirty, 1200);
    } catch (e) {
      dirtyLabel.textContent = "Save failed: " + e.message;
      saveBtn.disabled = false;
    }
  }

  docTa.addEventListener("input", updateDirty);
  docTa.addEventListener("keydown", (e) => {
    if (e.key === "s" && (e.metaKey || e.ctrlKey)) { e.preventDefault(); save(); }
  });
  saveBtn.onclick = save;
  goal.addEventListener("keydown", (e) => { if (e.key === "Enter" && !genBtn.hidden) genBtn.click(); });
  window.addEventListener("beforeunload", (e) => { if (isDirty()) e.preventDefault(); });

  let ctrl = null;
  function setGenerating(on) {
    genBtn.hidden = on;
    stopBtn.hidden = !on;
    goal.disabled = on;
  }

  genBtn.onclick = async () => {
    const g = goal.value.trim();
    if (!g) { setStatus("Describe what you are building first.", "err"); goal.focus(); return; }
    if (!confirmDiscard()) return;
    const m = currentModel();
    ctrl = new AbortController();
    setGenerating(true);
    const t0 = Date.now();
    const label = "Generating with " + (m.model || "the default model") + "… ";
    setStatus(label + "0s");
    const timer = setInterval(() => setStatus(label + Math.round((Date.now() - t0) / 1000) + "s"), 1000);
    try {
      const d = await fetchJSON("/api/docs/generate", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ goal: g, level: state.level, provider: m.provider, model: m.model }),
        signal: ctrl.signal,
      });
      setStatus("✓ Wrote " + d.files.join(", ") + " in " + Math.round((Date.now() - t0) / 1000) + "s", "ok");
      await loadDocs(d.files[0]);
    } catch (e) {
      if (e.name === "AbortError") setStatus("Stopped. Nothing was written.");
      else setStatus("✗ " + e.message, "err");
    } finally {
      clearInterval(timer);
      setGenerating(false);
      ctrl = null;
    }
  };
  stopBtn.onclick = () => { if (ctrl) ctrl.abort(); };
  if (state.pendingGoal) { goal.value = state.pendingGoal; delete state.pendingGoal; genBtn.click(); } // handed over from Learn

  // Plannotator opens in the browser; poll until the reviewer approves or sends feedback.
  async function waitForReview() {
    reviewBtn.disabled = true;
    reviewBtn.textContent = "Reviewing in Plannotator…";
    let st;
    try {
      do {
        await new Promise((r) => setTimeout(r, 3000));
        st = await fetchJSON("/api/review");
      } while (st.status === "running");
      if (st.status === "done") {
        const res = st.result || {};
        const notes = Array.isArray(res.annotations) ? res.annotations.length + " annotation(s). " : "";
        const feedback = typeof res.feedback === "string" ? res.feedback : "";
        chat.append("assistant", "Plannotator review: " + st.decision + ". " + notes + feedback);
      } else {
        chat.append("assistant", "Plannotator review failed: " + (st.error || st.status));
      }
    } catch (e) {
      chat.append("assistant", "Lost track of the review: " + e.message);
    } finally {
      reviewBtn.disabled = false;
      reviewBtn.textContent = "Review with Plannotator";
    }
  }

  reviewBtn.onclick = async () => {
    try {
      await fetchJSON("/api/review", { method: "POST" });
      chat.append("assistant", "Opened the spec in Plannotator. Approve it or send feedback there and I'll show the result here.");
      waitForReview();
    } catch (e) { chat.append("assistant", "Error: " + e.message); }
  };

  loadDocs();
}

// ---- map (floorplan visual + chat) ----

async function renderMap() {
  const pane = document.getElementById("pane-map");
  if (pane.dataset.rendered) return;
  pane.dataset.rendered = "1";
  pane.innerHTML = "";

  const gen = el("section", "gen-card");
  const genHead = el("div", "gen-head");
  genHead.appendChild(el("span", "gen-title", "Generate blueprint"));
  genHead.appendChild(el("span", "hint", "Derived from the /docs spec. Each run adds to the blueprint; open a module to grow its own sub-blueprint → floorplan/"));
  gen.appendChild(genHead);
  const row = el("div", "row");
  const goal = el("input", "", "");
  goal.placeholder = "Goal for the blueprint, e.g. 'Map @docs into a modular monolith' (@ to attach files)";
  if (window.Mentions) window.Mentions.attach(goal);
  goal.setAttribute("aria-label", "Blueprint goal");
  const genBtn = Kit.decorate(el("button", "btn", ""), "generate", undefined, "Generate blueprint");
  // which blueprint the goal grows: this level as a whole, or a module's own sub-blueprint
  const target = el("select", "fp-target");
  target.setAttribute("aria-label", "Blueprint to grow");
  const hint = el("p", "fp-hint", "");
  hint.setAttribute("role", "status");
  row.appendChild(goal);
  row.appendChild(target);
  row.appendChild(genBtn);
  gen.appendChild(row);
  gen.appendChild(hint);
  const status = el("p", "test-out", "");
  status.setAttribute("role", "status");
  gen.appendChild(status);
  pane.appendChild(gen);

  // path = component ids from the top blueprint down to the one on screen
  let path = [];
  const crumbs = el("nav", "fp-crumbs");
  crumbs.setAttribute("aria-label", "Blueprint levels");
  pane.appendChild(crumbs);
  const viz = el("div", "fp");
  pane.appendChild(viz);

  function renderCrumbs() {
    crumbs.replaceChildren();
    crumbs.hidden = !path.length;
    const go = (n) => { path = path.slice(0, n); selected = null; load(); };
    const root = el("button", "fp-crumb", "Blueprint");
    root.onclick = () => go(0);
    crumbs.appendChild(root);
    path.forEach((id, i) => {
      crumbs.appendChild(el("span", "fp-crumb-sep", "›"));
      const b = el("button", "fp-crumb" + (i === path.length - 1 ? " current" : ""), id);
      b.onclick = () => go(i + 1);
      crumbs.appendChild(b);
    });
    syncTarget();
  }

  // the modules of the blueprint on screen, for the "grow" menu
  function fillTargets() {
    const keep = target.value;
    const here = path.length ? "this sub-blueprint (" + path[path.length - 1] + ")" : "the whole blueprint";
    target.replaceChildren(new Option("Add to " + here, ""));
    for (const c of (plan && plan.components) || []) target.appendChild(new Option("Break down: " + (c.name || c.id), c.id));
    target.value = [...target.options].some((o) => o.value === keep) ? keep : "";
    syncTarget();
  }

  function syncTarget() {
    const t = target.value;
    genHead.firstChild.textContent = t ? "Generate sub-blueprint for " + t : path.length ? "Generate sub-blueprint for " + path[path.length - 1] : "Generate blueprint";
    Kit.decorate(genBtn, "generate", undefined, t || path.length ? "Generate sub-blueprint" : "Generate blueprint");
    nameHint();
  }

  // a goal that names a module but grows the whole blueprint is the usual surprise
  function nameHint() {
    const g = goal.value.toLowerCase();
    const hit = target.value ? null : ((plan && plan.components) || []).find((c) =>
      [c.id, c.name].some((n) => n && n.length > 3 && g.includes(String(n).toLowerCase())));
    hint.textContent = hit ? "This names " + (hit.name || hit.id) + ", but it will add modules to the blueprint as a whole. To give it its own sub-blueprint, pick it in the menu." : "";
  }
  target.onchange = syncTarget;
  goal.addEventListener("input", nameHint);

  // the chat sees the blueprint and whichever module is selected on the map
  let plan = null, selected = null;
  const chat = buildChat("architect", () => plan
    ? "Floorplan blueprint" + (path.length ? " for component " + path.join(" › ") : "") + " (floorplan/plan.json):\n```json\n" + JSON.stringify(plan) + "\n```" +
      (selected ? "\nSelected on the map: " + selected.name + " (" + selected.id + ")" : "")
    : "");
  chat.input.placeholder = "Discuss the blueprint: boundaries, build order, risks… (Enter to send, @ to attach files)";
  pane.appendChild(el("p", "pane-title", "Discuss the blueprint"));
  pane.appendChild(chat.wrap);

  async function load() {
    try {
      renderCrumbs();
      const d = await fetchJSON("/api/floorplan" + (path.length ? "?parent=" + encodeURIComponent(path.join("/")) : ""));
      if (!d.exists) { plan = null; fillTargets(); viz.replaceChildren(el("p", "hint", d.hint || "No blueprint yet. Generate one above.")); return; }
      plan = d.plan;
      fillTargets();
      window.Floorplan.render(viz, plan, {
        subs: d.subs,
        onSelect: (n) => { selected = n; },
        onOpen: (n) => { path = [...path, n.id]; selected = null; load(); },
      });
    } catch (e) { viz.replaceChildren(el("p", "hint", "Could not load the blueprint: " + e.message)); }
  }

  genBtn.onclick = async () => {
    genBtn.disabled = true;
    const t0 = Date.now();
    const timer = setInterval(() => (status.textContent = "Generating… " + Math.round((Date.now() - t0) / 1000) + "s"), 1000);
    status.className = "test-out";
    status.textContent = "Generating…";
    try {
      const m = currentModel();
      await fetchJSON("/api/floorplan/generate", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ goal: goal.value.trim() || "the project", parent: [...path, ...(target.value ? [target.value] : [])].join("/"), level: state.level, provider: m.provider, model: m.model }),
      });
      status.className = "test-out ok";
      if (target.value) { // show the sub-blueprint that was just made
        status.textContent = "✓ Sub-blueprint for " + target.value + " updated: new items were added, existing ones kept";
        path = [...path, target.value];
        selected = null;
      } else status.textContent = "✓ Blueprint updated: new items were added, existing ones kept";
      await load();
    } catch (e) {
      status.className = "test-out err";
      status.textContent = "✗ " + e.message;
    } finally {
      clearInterval(timer);
      genBtn.disabled = false;
    }
  };

  load();
}

// ---- graph (visual + traverse + chat) ----

async function renderGraph() {
  const pane = document.getElementById("pane-graph");
  if (pane.dataset.rendered) return;
  pane.dataset.rendered = "1";
  pane.innerHTML = "";

  // ---- left: search + graphify's graph.html (sandboxed) ----
  const grid = el("div", "ide ide-graph");
  const left = el("section", "ide-card");
  const head = el("div", "ide-head graph-head");
  const search = el("input", "", "");
  search.type = "search";
  search.placeholder = "Search nodes by name or file…";
  search.setAttribute("aria-label", "Search graph nodes");
  const stats = el("span", "sub", "Loading…");
  const sideBtn = el("button", "btn secondary", "Communities");
  sideBtn.setAttribute("aria-pressed", "false");
  head.appendChild(search);
  head.appendChild(stats);
  head.appendChild(sideBtn);
  left.appendChild(head);
  const results = el("div", "graph-results");
  results.hidden = true;
  left.appendChild(results);
  const frame = el("iframe", "graph-frame");
  frame.title = "Codebase knowledge graph";
  frame.setAttribute("sandbox", "allow-scripts"); // never allow-same-origin: see graphview.go
  left.appendChild(frame);

  // ---- right: selected node + chat ----
  const right = el("section", "ide-card");
  const rhead = el("div", "ide-head");
  rhead.appendChild(el("span", "", "Discuss the graph"));
  const sub = el("span", "sub", "");
  rhead.appendChild(sub);
  right.appendChild(rhead);
  const node = el("div", "graph-node");
  node.hidden = true;
  right.appendChild(node);

  let byId = new Map(), links = new Map(), nodes = [], selected = null;
  const linksOf = (id) => links.get(id) || [];
  const name = (id) => (byId.get(id) || {}).label || id;
  const describe = (l, id) => (l.source === id ? "→ " + l.relation + " " + name(l.target) : "← " + name(l.source) + " " + l.relation + " this");

  // each question is grounded with the selected node's edges and a code-graph
  // search (the same file:line index the coding agents use).
  const chat = buildChat("graph", async (question) => {
    let ctx = "Codebase knowledge graph: " + nodes.length + " nodes.";
    const n = selected && byId.get(selected);
    if (n) {
      ctx += "\nSelected node: " + n.label + " (" + (n.source_file || "no file") + ")\nConnections:\n" +
        linksOf(n.id).slice(0, 60).map((l) => describe(l, n.id)).join("\n");
    }
    const q = n ? question + " " + n.label : question;
    try {
      const d = await fetchJSON("/api/graph/search", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ q, k: 12 }) });
      const hits = (d.hits || []).filter((h) => h.file);
      ctx += "\nCode-graph matches for this question (" + (d.mode || "lexical") + "):\n" +
        hits.map((h) => (h.file || "") + (h.line ? ":" + h.line : "") + " — " + (h.label || "")).join("\n");
      return { text: ctx, sources: hits.map((h) => ({ file: h.file, line: h.line || 0, label: h.label || "" })) };
    } catch (e) {
      return { text: ctx, sources: [] }; // no graph built yet: the node context still applies
    }
  });
  chat.input.placeholder = "Ask about the codebase and its connections… (Enter to send)";
  chat.append("assistant", "Search or click a node, then ask how it connects to the rest of the codebase.");
  right.appendChild(chat.wrap);
  grid.appendChild(left);
  grid.appendChild(right);
  pane.appendChild(grid);

  const send = (msg) => frame.contentWindow && frame.contentWindow.postMessage(msg, "*"); // opaque origin
  const sendTheme = () => send({ type: "theme", theme: document.documentElement.dataset.theme });
  new MutationObserver(sendTheme).observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme"] });

  function select(id) {
    const n = byId.get(id);
    if (!n) return;
    selected = id;
    sub.textContent = "· about " + n.label;
    node.hidden = false;
    node.replaceChildren(el("strong", "", n.label), el("div", "hint", n.source_file || "no source file"));
    const ls = linksOf(id);
    node.appendChild(el("div", "hint", ls.length + " connections"));
    for (const l of ls) {
      const other = l.source === id ? l.target : l.source;
      const b = el("button", "graph-link", describe(l, id));
      b.onclick = () => { select(other); send({ type: "focus", id: other }); };
      node.appendChild(b);
    }
    node.scrollTop = 0;
  }

  window.addEventListener("message", (e) => {
    if (e.source !== frame.contentWindow || !e.data || e.data.graph !== 1) return;
    if (e.data.type === "ready") sendTheme();
    if (e.data.type === "select") select(e.data.id);
    if (e.data.type === "missing") stats.textContent = "That node isn't drawn in this view";
  });

  const matches = () => {
    const q = search.value.trim().toLowerCase();
    if (!q) return [];
    return nodes.filter((n) => (n.label + " " + (n.source_file || "")).toLowerCase().includes(q))
      .sort((a, b) => b.label.toLowerCase().startsWith(q) - a.label.toLowerCase().startsWith(q)).slice(0, 30);
  };
  function pick(id) {
    results.hidden = true;
    select(id);
    send({ type: "focus", id });
  }
  search.addEventListener("input", () => {
    const found = matches();
    results.hidden = !search.value.trim();
    results.replaceChildren(...found.map((n) => {
      const b = el("button", "graph-link", n.label);
      b.appendChild(el("span", "hint", " " + (n.source_file || "")));
      b.onclick = () => pick(n.id);
      return b;
    }));
    if (!found.length) results.replaceChildren(el("p", "hint", "No matching nodes."));
  });
  search.addEventListener("keydown", (e) => {
    if (e.key === "Enter") { const first = matches()[0]; if (first) pick(first.id); }
    if (e.key === "Escape") results.hidden = true;
  });
  sideBtn.onclick = () => {
    const open = sideBtn.getAttribute("aria-pressed") !== "true";
    sideBtn.setAttribute("aria-pressed", String(open));
    send({ type: "sidebar", open });
  };

  try {
    const d = await fetchJSON("/api/graph");
    if (!d.exists) {
      stats.textContent = "No graph yet";
      frame.replaceWith(el("p", "hint graph-empty", d.hint));
      return;
    }
    nodes = d.graph.nodes || [];
    byId = new Map(nodes.map((n) => [n.id, n]));
    const all = d.graph.links || d.graph.edges || [];
    for (const l of all) for (const id of new Set([l.source, l.target])) {
      if (!links.has(id)) links.set(id, []);
      links.get(id).push(l);
    }
    stats.textContent = nodes.length + " nodes · " + all.length + " links";
    frame.src = "/graph/view";
  } catch (e) { stats.textContent = "Graph unavailable: " + e.message; }
}

// ---- build ----

// ---- activity: the project timeline, shown in Trail > Live activity ----

const STALE_MS = 15 * 60 * 1000; // longest a model call can last (llm client timeout)
const activity = { events: [], running: new Map(), render: null };

function trackActivity(ev) {
  const d = ev.data || {};
  const key = d.purpose + "|" + d.provider + "|" + d.model;
  if (ev.ev === "harness-start") activity.running.clear(); // calls from a previous process are gone
  if (ev.ev === "llm-request") activity.running.set(key, ev);
  if (ev.ev === "llm-usage" || ev.ev === "llm-error") activity.running.delete(key);
  activity.events.unshift(ev);
  if (activity.events.length > 200) activity.events.pop();
  updateActivity();
}

function runningCalls() {
  return [...activity.running.values()].filter((ev) => Date.now() - new Date(ev.t) < STALE_MS);
}

function updateActivity() {
  const tab = document.querySelector('.tab[data-tab="trail"]');
  const busy = runningCalls().length > 0;
  if (tab) { tab.classList.toggle("busy", busy); tab.title = busy ? "The agent is working" : ""; }
  if (activity.render) activity.render();
}

function activityLine(ev) {
  if (ev.ev === "PostToolUse") return "Coding agent used " + ev.tool;
  if (ev.ev === "stop") return "Coding agent finished its turn";
  const d = ev.data || {};
  if (ev.ev === "run") return "Ran " + d.lang + " code · exit " + d.exit;
  return eventSummary(ev) || (Object.keys(d).length ? JSON.stringify(d) : ev.ev);
}

function activityItem(ev, running) {
  const alert = ["llm-error", "tool-error", "budget-alert"].includes(ev.ev);
  const li = el("li", "event" + (alert ? " alert" : "") + (running ? " running" : ""));
  li.appendChild(el("span", "ev-time", new Date(ev.t).toLocaleTimeString()));
  li.appendChild(el("span", "ev-name", running ? "Working: " + ev.data.purpose : ev.ev));
  li.appendChild(el("span", "ev-data", running ? ev.data.model + " · " + Math.round((Date.now() - new Date(ev.t)) / 1000) + "s · " + (ev.data.preview || "") : activityLine(ev)));
  return li;
}

// ---- trail: Agent Trail full width, or the live activity timeline ----

// The restyled copy is served at <tool>.localhost. Not every browser resolves
// that name, so fall back to the tool's own address if it can't be reached.
async function themedURL(tool) {
  if (!tool.embed) return tool.upstream;
  try { await fetch(tool.embed, { mode: "no-cors" }); return tool.embed; }
  catch (e) { return tool.upstream; }
}

function sendTrailTheme(frame) {
  if (frame && frame.contentWindow) frame.contentWindow.postMessage({ harnessTheme: document.documentElement.dataset.theme }, "*");
}

async function renderTrail() {
  const pane = document.getElementById("pane-trail");
  if (pane.dataset.rendered) return;
  pane.dataset.rendered = "1";
  pane.innerHTML = "";

  const card = el("section", "ide-card trail-card");
  const head = el("div", "ide-head");
  const views = el("div", "doc-tabs");
  const traceBtn = el("button", "doc-tab", "Traces");
  const callsBtn = el("button", "doc-tab", "Recent LLM calls");
  const liveBtn = el("button", "doc-tab", "Live activity");
  views.appendChild(traceBtn);
  views.appendChild(callsBtn);
  views.appendChild(liveBtn);
  head.appendChild(views);
  const sub = el("span", "sub", "");
  head.appendChild(sub);
  head.appendChild(el("span", "spacer"));
  const reload = el("button", "btn secondary", "Reload");
  head.appendChild(reload);
  card.appendChild(head);

  // The harness's own model calls (chat + generation), newest first — the same
  // calls that stream into the Overview timeline, persisted and readable here.
  const calls = el("div", "llm-calls");
  card.appendChild(calls);
  const traces = el("div", "traces");
  card.appendChild(traces);

  const list = el("ul", "events activity-list");
  list.setAttribute("aria-label", "Activity timeline");
  card.appendChild(list);
  pane.appendChild(card);

  activity.render = () => {
    const running = runningCalls();
    list.replaceChildren(
      ...running.map((ev) => activityItem(ev, true)),
      ...activity.events.filter((ev) => !running.includes(ev)).map((ev) => activityItem(ev, false)));
  };
  activity.render();
  setInterval(() => { if (runningCalls().length) updateActivity(); }, 1000); // elapsed time

  function fmtTokens(n) {
    if (n == null) return "0";
    if (n >= 1e6) return (n / 1e6).toFixed(1) + "M";
    if (n >= 1e3) return (n / 1e3).toFixed(1) + "k";
    return String(n);
  }
  function when(iso) { return iso ? iso.replace("T", " ").replace(/\.\d+Z$/, "") : ""; }

  async function loadCalls() {
    calls.replaceChildren(el("p", "hint", "Loading calls…"));
    try {
      const d = await fetchJSON("/api/llm/calls?limit=200");
      const cs = (d && d.calls) || [];
      sub.textContent = "· " + cs.length + " LLM call" + (cs.length === 1 ? "" : "s") + " · newest first";
      calls.replaceChildren();
      if (!cs.length) {
        calls.appendChild(el("p", "hint", "No LLM calls recorded yet. They appear here as you chat or generate in this harness."));
        return;
      }
      for (const c of cs) calls.appendChild(callCard(c));
    } catch (e) {
      sub.textContent = "";
      calls.replaceChildren(el("p", "hint", "Could not load calls: " + e.message));
    }
  }

  function callCard(c) {
    const cls = "llm-call" + (c.status === "error" ? " llm-call-error" : c.status === "cancelled" ? " llm-call-cancelled" : "");
    const row = el("div", cls);
    const clickable = c.call && c.status === "ok";
    if (clickable) row.classList.add("llm-call-clickable");
    if (c.call) row.dataset.call = c.call;
    const h = el("div", "llm-call-head", "");
    if (c.t) h.appendChild(el("span", "llm-call-time", when(c.t)));
    if (c.purpose) h.appendChild(el("span", "llm-call-purpose", c.purpose));
    if (c.status && c.status !== "ok") h.appendChild(el("span", "llm-call-status", c.status));
    if (clickable) h.appendChild(el("span", "llm-call-expand", "▸"));
    row.appendChild(h);
    const meta = el("div", "llm-call-meta", "");
    meta.appendChild(el("span", "llm-call-model", c.model || c.provider));
    meta.appendChild(el("span", "", fmtTokens(c.prompt_tokens) + " → " + fmtTokens(c.completion_tokens) + " tok"));
    if (c.duration_ms) meta.appendChild(el("span", "", "· " + (c.duration_ms / 1000).toFixed(1) + "s"));
    row.appendChild(meta);
    if (c.preview) row.appendChild(el("div", "llm-call-preview", c.preview));
    if (c.error) row.appendChild(el("div", "llm-call-preview llm-call-error-text", c.error));
    if (clickable) row.onclick = () => toggleTranscript(c, row);
    return row;
  }

  function toggleTranscript(c, row) {
    const arrow = row.querySelector(".llm-call-expand");
    const existing = row.querySelector(".llm-call-transcript");
    if (existing) { existing.remove(); if (arrow) arrow.textContent = "▸"; return; }
    const box = el("div", "llm-call-transcript");
    box.appendChild(el("p", "hint", "Loading conversation…"));
    row.appendChild(box);
    if (arrow) arrow.textContent = "▾";
    fetchJSON("/api/llm/calls/" + encodeURIComponent(c.call)).then((d) => {
      box.replaceChildren();
      renderTranscript(box, d);
    }).catch((e) => {
      box.replaceChildren(el("p", "hint", "Could not load conversation: " + e.message));
      if (arrow) arrow.textContent = "▸";
    });
  }

  function renderTranscript(box, d) {
    const msgs = (d && d.messages) || [];
    for (const m of msgs) {
      if (!m || !m.content) continue;
      box.appendChild(transcriptMsg(m.role, m.content));
    }
    if (d && d.reply) box.appendChild(transcriptMsg("assistant", d.reply));
  }

  function transcriptMsg(role, content) {
    const isUser = role === "user";
    const wrap = el("div", "transcript-msg transcript-" + (isUser ? "user" : "assistant"));
    wrap.appendChild(el("div", "transcript-role", isUser ? "You" : "Assistant"));
    wrap.appendChild(el("div", "transcript-content", content));
    return wrap;
  }

  // Traces: the session's agent work as runs. Calls less than 15 minutes
  // apart form one run; each run is a waterfall of its steps (model calls
  // and agent sessions), with status, model, tokens and time.
  async function loadTraces() {
    traces.replaceChildren(el("p", "hint", "Loading traces…"));
    try {
      const [c, ss] = await Promise.all([fetchJSON("/api/llm/calls?limit=500"), fetchJSON("/api/sessions").catch(() => ({}))]);
      const spans = ((c && c.calls) || []).map((x) => {
        const end = Date.parse(x.t), dur = x.duration_ms || 0;
        return { kind: "llm", start: end - dur, end, name: x.purpose || "call", who: x.model || x.provider, status: x.status || "ok",
          tokens: (x.prompt_tokens || 0) + (x.completion_tokens || 0), detail: x.error || x.preview || "", call: x };
      });
      for (const x of (ss && ss.sessions) || []) {
        const start = Date.parse(x.started), end = x.ended ? Date.parse(x.ended) : Date.now();
        const t = x.tokens || {};
        spans.push({ kind: "agent", start, end, name: "session · " + (x.name || x.id), who: x.agent_name || x.agent, status: x.state === "ended" ? "ok" : "running",
          tokens: t.reported ? t.in + t.out : 0, detail: x.task || "" });
      }
      spans.sort((a, b) => a.start - b.start);
      const runs = [];
      for (const sp of spans) {
        const r = runs[runs.length - 1];
        if (r && sp.start - r.end < 15 * 60e3) { r.spans.push(sp); r.end = Math.max(r.end, sp.end); } else runs.push({ start: sp.start, end: sp.end, spans: [sp] });
      }
      sub.textContent = "· " + runs.length + " run" + (runs.length === 1 ? "" : "s") + " · " + spans.length + " steps · newest first";
      traces.replaceChildren(...(runs.length ? runs.reverse().map((r, i) => traceRun(r, i === 0)) : [el("p", "hint", "No agent work yet. Chat with the model, run a Learn stage or start a session, and each run appears here as a trace.")]),
        otlpNote());
    } catch (e) {
      traces.replaceChildren(el("p", "hint", "Could not load traces: " + e.message));
    }
  }
  const dur = (ms) => ms < 1000 ? Math.round(ms) + "ms" : ms < 60e3 ? (ms / 1000).toFixed(1) + "s" : Math.floor(ms / 60e3) + "m " + Math.round((ms % 60e3) / 1000) + "s";
  function traceRun(r, open) {
    const box = el("details", "trace-run");
    box.open = open;
    const errs = r.spans.filter((s) => s.status === "error").length, running = r.spans.some((s) => s.status === "running");
    const tok = r.spans.reduce((n, s) => n + s.tokens, 0);
    const sum = el("summary", "trace-sum");
    sum.append(el("span", "trace-dot " + (errs ? "err" : running ? "running" : "ok")),
      el("b", "", new Date(r.start).toLocaleString(undefined, { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" })),
      el("span", "hint", r.spans.length + " step" + (r.spans.length === 1 ? "" : "s") + " · " + dur(r.end - r.start) + " · " + fmtTokens(tok) + " tokens" + (errs ? " · " + errs + " failed" : "")));
    box.appendChild(sum);
    const span = Math.max(1, r.end - r.start);
    const ol = el("ol", "trace-steps");
    for (const s of r.spans) {
      const li = el("li", "trace-step " + s.status);
      const bar = el("span", "trace-bar " + s.kind);
      bar.style.left = ((s.start - r.start) / span) * 100 + "%";
      bar.style.width = Math.max(0.8, ((s.end - s.start) / span) * 100) + "%";
      const track = el("span", "trace-track");
      track.appendChild(bar);
      const label = el("span", "trace-name");
      label.append(el("span", "as-mark"), el("span", "", s.name), el("span", "trace-who", s.who || ""));
      li.append(label, track, el("span", "trace-num", (s.tokens ? fmtTokens(s.tokens) + " tok · " : "") + dur(s.end - s.start)));
      if (s.detail) li.title = s.detail;
      if (s.kind === "llm" && s.call.call && s.status === "ok") {
        li.classList.add("trace-clickable");
        li.tabIndex = 0;
        li.onclick = () => { // open the call's whole conversation
          show("calls");
          const row = calls.querySelector('[data-call="' + CSS.escape(s.call.call) + '"]');
          if (row) { if (!row.querySelector(".llm-call-transcript")) row.click(); row.scrollIntoView({ block: "start", behavior: "smooth" }); }
        };
        li.onkeydown = (e) => { if (e.key === "Enter") li.onclick(); };
      }
      ol.appendChild(li);
    }
    box.appendChild(ol);
    return box;
  }
  function otlpNote() {
    const p = el("p", "hint trace-otlp");
    p.append("Send these traces to an OpenTelemetry collector, such as a self-hosted Future AGI, by starting the harness with ",
      el("code", "", "OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318"),
      ". Each model call becomes a GenAI span (model, tokens, timing, status), never the prompt or reply.");
    return p;
  }

  function show(view) {
    const btns = { trace: traceBtn, calls: callsBtn, live: liveBtn };
    for (const k in btns) { btns[k].classList.toggle("active", k === view); btns[k].setAttribute("aria-pressed", String(k === view)); }
    traces.hidden = view !== "trace";
    calls.hidden = view !== "calls";
    list.hidden = view !== "live";
    reload.hidden = view === "live";
  }

  traceBtn.onclick = () => { show("trace"); loadTraces(); };
  callsBtn.onclick = () => show("calls");
  liveBtn.onclick = () => show("live");
  reload.onclick = () => (traces.hidden ? loadCalls() : loadTraces());
  show("trace");
  loadTraces();
  loadCalls();
}

// ---- explorer (agent chat | editor; run console below) ----

async function renderExplorer() {
  const pane = document.getElementById("pane-explorer");
  if (pane.dataset.rendered) return;
  pane.dataset.rendered = "1";
  pane.innerHTML = "";
  if (window.Explorer && window.Explorer.init) window.Explorer.init(pane);
  else pane.appendChild(el("p", "hint", "Explorer module unavailable"));
}

// ---- settings (provider, key, test, model list) ----

// ---- settings: provider -> API key -> test -> model, plus connected providers ----

async function renderSettings() {
  const pane = document.getElementById("pane-settings");
  if (pane.dataset.rendered) return;
  pane.dataset.rendered = "1";
  pane.innerHTML = "";

  try {
    const d = await fetchJSON("/api/llm");
    state.providers = d.providers || [];
    state.llm = d;
  } catch (e) {
    pane.appendChild(el("p", "muted", "LLM API unavailable: " + e.message));
    return;
  }

  const form = el("div", "harness-input-form");
  form.appendChild(el("div", "hif-form-title", "Connect an LLM provider"));
  form.appendChild(el("p", "hint", "Keys are stored locally in .harness/llm.json, one per provider."));

  function step(n, label) {
    const wrap = el("div", "step");
    const head = el("div", "step-head");
    head.appendChild(el("span", "step-num", String(n)));
    head.appendChild(el("span", "hif-label", label));
    wrap.appendChild(head);
    form.appendChild(wrap);
    return wrap;
  }

  // 1. provider
  const s1 = step(1, "Provider");
  const provider = el("select", "hif-select");
  provider.setAttribute("aria-label", "Provider");
  s1.appendChild(provider);

  // 2. API key + test
  const s2 = step(2, "API key");
  const keyRow = el("div", "row");
  const key = el("input", "hif-input");
  key.type = "password";
  key.autocomplete = "off";
  key.setAttribute("aria-label", "API key");
  const testBtn = Kit.decorate(el("button", "btn secondary", ""), "test", undefined, "Test key");
  keyRow.appendChild(key);
  keyRow.appendChild(testBtn);
  s2.appendChild(keyRow);
  const testOut = el("p", "test-out", "");
  testOut.setAttribute("role", "status");
  s2.appendChild(testOut);

  // 3. model (shown once the key works)
  const s3 = step(3, "Model");
  const modelRow = el("div", "row");
  const model = el("select", "hif-select");
  model.setAttribute("aria-label", "Model");
  const save = Kit.decorate(el("button", "btn", ""), "save", undefined, "Save & use");
  modelRow.appendChild(model);
  modelRow.appendChild(save);
  s3.appendChild(modelRow);
  s3.hidden = true;

  pane.appendChild(form);

  // connected providers
  const conn = el("div", "harness-input-form");
  const connHead = el("div", "row");
  connHead.appendChild(el("div", "hif-form-title", "Connected providers"));
  const refreshBtn = Kit.decorate(el("button", "btn secondary", ""), "refresh", undefined, "Re-test all");
  connHead.appendChild(refreshBtn);
  conn.appendChild(connHead);
  const connList = el("div", "");
  conn.appendChild(connList);
  pane.appendChild(conn);

  pane.appendChild(el("p", "pane-title", "Skill level"));
  pane.appendChild(el("p", "hint", "Use the Skill selector in the top bar to change level at any time."));

  function isSaved(id) { return (state.llm.configured || []).includes(id); }

  function fillProviders() {
    const cur = provider.value || state.llm.provider;
    provider.innerHTML = "";
    for (const p of state.providers) {
      const o = el("option", "", (p.label || p.id) + (isSaved(p.id) ? "  · key saved" : ""));
      o.value = p.id;
      provider.appendChild(o);
    }
    if (cur) provider.value = cur;
  }

  function setStatus(text, cls) {
    testOut.textContent = text;
    testOut.className = "test-out " + (cls || "");
  }

  function resetSteps() {
    s3.hidden = true;
    key.value = "";
    setStatus("");
    key.placeholder = isSaved(provider.value) ? "Key saved. Leave blank to test it, or paste a new one" : "Paste your API key";
  }

  function showModels(list) {
    model.innerHTML = "";
    for (const m of list) { const o = el("option", "", m); o.value = m; model.appendChild(o); }
    if (state.llm.provider === provider.value && list.includes(state.llm.model)) model.value = state.llm.model;
    s3.hidden = false;
  }

  function renderConnected() {
    connList.innerHTML = "";
    if (!state.available.length) {
      connList.appendChild(el("p", "hint", "No providers connected yet."));
      return;
    }
    for (const p of state.available) {
      const row = el("div", "tool-row");
      row.appendChild(el("span", "status-dot " + (p.ok ? "ok" : "err")));
      row.appendChild(el("span", "tool-name", p.label || p.provider));
      if (state.llm.provider === p.provider) row.appendChild(el("span", "badge", "active"));
      row.appendChild(el("span", "tool-status", p.ok ? p.models.length + " models" : p.error));
      connList.appendChild(row);
    }
  }

  provider.onchange = resetSteps;
  key.addEventListener("keydown", (e) => { if (e.key === "Enter") testBtn.click(); });

  testBtn.onclick = async () => {
    if (!key.value && !isSaved(provider.value)) { setStatus("Enter an API key first.", "err"); key.focus(); return; }
    testBtn.disabled = true;
    s3.hidden = true;
    setStatus("Testing…");
    try {
      const d = await fetchJSON("/api/llm/test", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ provider: provider.value, api_key: key.value }),
      });
      if (!d.ok) { setStatus("✗ " + d.error, "err"); return; }
      const catalog = (state.providers.find((x) => x.id === provider.value) || {}).models || [];
      const list = d.models && d.models.length ? d.models : catalog;
      setStatus("✓ Key works · " + list.length + " models available", "ok");
      showModels(list);
      model.focus();
    } catch (e) {
      setStatus("✗ " + e.message, "err");
    } finally {
      testBtn.disabled = false;
    }
  };

  save.onclick = async () => {
    save.disabled = true;
    try {
      const d = await fetchJSON("/api/llm", {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ provider: provider.value, model: model.value, api_key: key.value }),
      });
      state.llm = d;
      fillProviders();
      resetSteps();
      setStatus("✓ Saved. " + d.provider + " / " + d.model + " is now active.", "ok");
      await loadAvailable();
      renderConnected();
    } catch (e) {
      setStatus("✗ Save failed: " + e.message, "err");
    } finally {
      save.disabled = false;
    }
  };

  refreshBtn.onclick = async () => {
    refreshBtn.disabled = true;
    connList.innerHTML = "";
    connList.appendChild(el("p", "hint", "Testing saved keys…"));
    await loadAvailable(true);
    renderConnected();
    refreshBtn.disabled = false;
  };

  fillProviders();
  resetSteps();
  await loadAvailable();
  renderConnected();
}

function field(label, input) {
  const f = el("div", "field");
  f.appendChild(el("label", "", label));
  f.appendChild(input);
  return f;
}

// ---- sidebar: file tree + tokens + terminal ----

// Sidebar: whole panel collapses from the top bar; each section is a <details>. Both remembered.
function initSidebarCollapse() {
  const ws = document.querySelector(".workspace");
  // the left rail and the right sidebar each fold from their top-bar button
  for (const [btn, cls] of [["sidebar-toggle", "rail-collapsed"], ["inspector-toggle", "sidebar-collapsed"]]) {
    const toggle = document.getElementById(btn);
    const set = (c) => {
      ws.classList.toggle(cls, c);
      toggle.setAttribute("aria-expanded", String(!c));
      localStorage.setItem(cls, c ? "1" : "");
    };
    set(localStorage.getItem(cls) === "1");
    toggle.onclick = () => set(!ws.classList.contains(cls));
  }
  document.querySelectorAll(".side-section").forEach((d) => {
    const key = "sidebar-" + d.dataset.key;
    if (localStorage.getItem(key) === "closed") d.open = false;
    d.addEventListener("toggle", () => localStorage.setItem(key, d.open ? "open" : "closed"));
  });
}

// ---- working folder: the Build tabs (Architect, Map, Explorer, Graph) and the
// file tree follow it; type "cd <path>" or pick a recent folder ----

const BUILD_PANES = ["architect", "map", "explorer", "graph"];

function showWorkdir(d) {
  state.workdir = d.dir;
  const input = document.getElementById("workdir-input");
  input.value = "";
  input.placeholder = d.dir;
  input.title = "Working folder: " + d.dir;
  // the path as buttons, so any parent folder is one click away
  const crumbs = document.getElementById("workdir-path");
  const parts = d.dir.split("/");
  crumbs.replaceChildren(...parts.flatMap((name, i) => {
    const b = el("button", "crumb", name);
    b.type = "button";
    if (i === 0 || i === parts.length - 1) b.disabled = true; // ~ itself is not allowed; the last one is where you are
    b.onclick = () => setWorkdir(parts.slice(0, i + 1).join("/")).catch((e) => (msg.textContent = e.message));
    return i ? [el("span", "crumb-sep", "/"), b] : [b];
  }));
  const msg = document.getElementById("workdir-msg");
  msg.textContent = d.is_project ? "" : "Build tabs work here. Project: " + d.project;
  if (d.learn && window.Learn) { // a topic's build: lead back to Learn to publish it
    const back = el("button", "btn secondary", "Publish in Learn →");
    back.type = "button";
    back.onclick = () => window.Learn.openStage(d.learn.domain, d.learn.topic, 3);
    msg.append(el("br"), back);
  }
  const recent = [d.dir, d.project, ...JSON.parse(localStorage.getItem("workdirs") || "[]")].filter((x, i, a) => a.indexOf(x) === i).slice(0, 8);
  localStorage.setItem("workdirs", JSON.stringify(recent));
  document.getElementById("workdir-list").replaceChildren(...recent.map((x) => Object.assign(document.createElement("option"), { value: x })));
}

async function setWorkdir(path) {
  const d = await fetchJSON("/api/workdir", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ path }) });
  showWorkdir(d);
  initFileTree();
  const open = document.querySelector(".pane:not([hidden])");
  for (const id of BUILD_PANES) {
    const pane = document.getElementById("pane-" + id);
    pane.dataset.rendered = "";
    if (pane === open) { pane.replaceChildren(); showPane(id); }
  }
  return d;
}

// startBuild moves into the Build tabs with a goal for Architect to spec.
function startBuild(goal) {
  state.pendingGoal = goal;
  const pane = document.getElementById("pane-architect");
  pane.dataset.rendered = "";
  pane.replaceChildren();
  showPane("architect");
}

function initWorkdir() {
  const form = document.getElementById("workdir"), input = document.getElementById("workdir-input"), msg = document.getElementById("workdir-msg");
  const go = async () => {
    if (!input.value.trim()) return;
    try { await setWorkdir(input.value); input.blur(); } catch (e) { msg.textContent = e.message; }
  };
  form.onsubmit = (e) => { e.preventDefault(); go(); };
  input.addEventListener("input", (e) => { if (e.inputType === "insertReplacementText" || e.inputType === undefined) go(); }); // picked from the list
  fetchJSON("/api/workdir").then(showWorkdir).catch(() => {});
}

function initFileTree() {
  const treeEl = document.getElementById("filetree");
  if (window.FileTree && window.FileTree.init) window.FileTree.init(treeEl, (path, content) => {
    showPane("explorer");
    if (window.Explorer && window.Explorer.open) window.Explorer.open(path, content);
  });
  else treeEl.appendChild(el("p", "hint", "file tree unavailable"));
}

function initSidebar() {
  initSidebarCollapse();
  initWorkdir();
  initFileTree();
  document.getElementById("terminal-btn").onclick = async () => {
    const btn = document.getElementById("terminal-btn");
    btn.disabled = true;
    try { await fetchJSON("/api/terminal", { method: "POST" }); Kit.decorate(btn, "terminal", undefined, "Opened"); }
    catch (e) { alert("Terminal failed: " + e.message); }
    finally { btn.disabled = false; }
  };

  loadTokens();
}

async function loadTokens() {
  const panel = document.getElementById("tokens-panel");
  const row = (label, value, cls) => {
    const r = el("div", "tok-row");
    r.appendChild(el("span", "", label));
    r.appendChild(el("span", cls || "", value));
    return r;
  };
  try {
    const d = await fetchJSON("/api/telemetry?days=1");
    const k = (n) => (n >= 1000 ? (n / 1000).toFixed(1) + "k" : String(n));
    const rows = [
      row("LLM calls today", String(d.today.calls)),
      row("Tokens today", k(d.today.prompt_tokens + d.today.completion_tokens)),
      row("Errors today", String(d.today.errors), d.today.errors ? "err-text" : "down"),
      row("All-time tokens", k(d.totals.prompt_tokens + d.totals.completion_tokens)),
    ];
    if (d.budget) rows.push(row("Budget spent", "$" + d.budget.spent.toFixed(2) + (d.budget.over ? " ⚠" : "")));
    const more = el("a", "tok-more", "Open Telemetry →");
    more.href = "#";
    more.onclick = (e) => { e.preventDefault(); showPane("telemetry"); };
    panel.replaceChildren(...rows, more);
  } catch (e) {
    panel.replaceChildren(el("p", "hint", "telemetry unavailable"));
  }
}

// ---- events ----

// eventSummary turns LLM events into one readable line; others fall back to raw JSON.
function eventSummary(ev) {
  const d = ev.data || {};
  const who = d.purpose + " · " + d.provider + "/" + d.model;
  const s = (ms) => (ms / 1000).toFixed(1) + "s";
  switch (ev.ev) {
    case "llm-request": return who + " · " + d.prompt_chars + " chars in" + (d.preview ? " · “" + d.preview + "”" : "");
    case "llm-usage": return who + " · " + d.prompt_tokens + " → " + d.completion_tokens + " tokens" + (d.duration_ms ? " · " + s(d.duration_ms) : "");
    case "llm-error": return who + " · " + (d.cancelled ? "stopped by user" : d.error) + " · " + s(d.duration_ms || 0);
    case "llm-key-check": return d.provider + " key " + (d.ok ? "works · " + d.models + " models" : "failed · " + d.error);
    case "review-finished": return d.status + (d.decision ? " · " + d.decision : "") + (d.error ? " · " + d.error : "");
    default: return "";
  }
}

function connectEvents() {
  const es = new EventSource("/events");
  const dot = document.getElementById("conn");
  es.onopen = () => dot.classList.add("ok");
  es.onerror = () => dot.classList.remove("ok");
  es.onmessage = (m) => {
    try {
      const ev = JSON.parse(m.data);
      trackActivity(ev);
      if (ev.ev === "budget-alert" || ev.ev === "cost" || ev.ev === "level") { loadStatus(); loadTokens(); }
    } catch (e) { /* ignore */ }
  };
}

// ---- init ----

function initThemeToggle() {
  document.getElementById("theme-toggle").onclick = () => {
    const next = document.documentElement.dataset.theme === "light" ? "dark" : "light";
    document.documentElement.dataset.theme = next;
    localStorage.setItem("theme", next);
  };
}

async function init() {
  initThemeToggle();
  initOverview();
  document.getElementById("level-select").onchange = async (e) => {
    try { await setLevel(e.target.value); } catch (err) { alert("level change failed: " + err.message); }
  };
  renderTabs();
  await ensureProviders();
  document.getElementById("model-select").onchange = (e) => {
    if (!state.llm || !e.target.value) return;
    [state.llm.provider, state.llm.model] = JSON.parse(e.target.value);
  };
  loadAvailable();
  initSidebar();
  await loadStatus();
  connectEvents();
  setInterval(loadStatus, 3000);
  setInterval(loadTokens, 10000);
  }

document.addEventListener("DOMContentLoaded", init); // after filetree.js and the other scripts below this one