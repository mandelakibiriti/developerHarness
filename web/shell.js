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

// A long model call goes on when the page reloads (GET /api/jobs keeps its
// reply). awaitJob shows one this page has not shown yet: running (onRunning,
// with its start time) and then finished (onDone, with {ok, data, error}).
const jobSeen = (kind) => localStorage.setItem("job-seen:" + kind, new Date().toISOString());
async function awaitJob(kind, onRunning, onDone) {
  const find = async () => { try { return (await fetchJSON("/api/jobs")).find((j) => j.kind === kind); } catch (e) { return null; } };
  let j = await find();
  if (!j) return;
  const seen = Date.parse(localStorage.getItem("job-seen:" + kind) || 0);
  if (!j.running && (Date.parse(j.ended) <= seen || Date.now() - Date.parse(j.ended) > 30 * 60e3)) return;
  if (j.running) {
    onRunning(Date.parse(j.started));
    while (j && j.running) { await new Promise((r) => setTimeout(r, 3000)); j = (await find()) || j; }
  }
  jobSeen(kind);
  onDone({ ok: j.status >= 200 && j.status < 300, data: j.body || null, error: j.error || (j.body && j.body.error) || "HTTP " + j.status });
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

// The left rail: four groups that fold, and Settings on its own. Monitor holds
// what watches the harness: the Overview, what it spends and what it did.
const TABS = [
  { group: "Monitor", tabs: [["overview", "Overview"], ["telemetry", "Telemetry"], ["trail", "Trail"]] },
  { group: "Research & learning", tabs: [["research", "Research"], ["learn", "Learn"], ["library", "Library"]] },
  { group: "Build", tabs: [["architect", "Architect"], ["map", "Map"], ["explorer", "Explorer"], ["graph", "Graph"]] },
  { group: "Assurance", tabs: [["evals", "Evals"], ["qe", "Quality"], ["security", "Cybersecurity"]] },
  { id: "settings", label: "Settings" },
];

function renderTabs() {
  const tab = (id, label) => {
    const b = el("button", "tab" + (id === "overview" ? " active" : ""));
    const ic = globalThis.Kit && Kit.icon ? Kit.icon("tab-" + id) : null;
    if (ic) { ic.setAttribute("width", "16"); ic.setAttribute("height", "16"); ic.classList.add("tab-ic"); b.append(ic); }
    b.append(el("span", "tab-label", label));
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

// ---- tab heroes: the Overview's opening card, on each working tab ----

// Each tab opens like the Overview: the blue kicker, a headline, one line on
// what it does, and its steps. The panes redraw themselves often, so a small
// observer keeps the hero as the first child whatever a tab puts in.
const HEROES = {
  research: { kicker: "Research · sourced notes", title: "Turn a subject into notes you can trust.",
    lead: "Pick a domain and a topic, approve a plan, and a research tool writes notes with a source for every claim. Nothing goes on to Learn until you approve them." },
  learn: { kicker: "Learn · explainers", title: "From approved notes to a page that teaches.",
    lead: "An explainer is written from the notes you approved, checked against them and against its own figures, then waits for your review before it is published." },
  architect: { kicker: "Architect · the specification", title: "Write down what you are building before anyone builds it.",
    lead: "Describe the idea and the model writes the architecture, requirements and API contract into docs/. Discuss them with the agent until they say what you mean.",
    steps: [["Describe", "the idea, in a line"], ["Generate", "three docs in docs/"], ["Discuss", "gaps, risks, trade-offs"], ["Review", "with Plannotator"], ["Hand on", "Map builds from it"]] },
  map: { kicker: "Map · the build order", title: "See how it fits together, then the order to build it.",
    lead: "The blueprint turns the spec into components and tracks; seecode draws the process flow and the sequence of a request, from any model.",
    steps: [["Blueprint", "components and tracks"], ["Process flow", "what talks to what"], ["Sequence", "one request, step by step"], ["Tracks", "agent sessions to run"], ["Build", "in Explorer or a session"]] },
  explorer: { kicker: "Explorer · the code", title: "Generate it, test it, open it where you work.",
    lead: "Code is written test first from the spec and the map, into one folder of the project. Run the tests here, send failures back, and open the project in your IDE.",
    steps: [["Generate", "tests, then code"], ["Run tests", "on this machine"], ["Fix", "failures go back"], ["Open", "in your IDE"], ["Ship", "what passes"]] },
  security: { kicker: "Cybersecurity · guard and pentest", title: "Know what the agent may touch, and test what you ship.",
    lead: "A guard checks every agent tool call on this machine; ARTEX runs penetration tests against apps you own, and each finding becomes a test.",
    steps: [["Guard", "rules on every tool call"], ["Score", "harness guard eval"], ["Scope", "hosts you own"], ["Scan", "with ARTEX"], ["Test", "each finding"]] },
};

function pageHero(id) {
  const h = HEROES[id];
  const box = el("section", "ov-hero page-hero");
  box.dataset.hero = id;
  const title = el("h2", "page-hero-title", h.title);
  title.id = "hero-" + id;
  box.setAttribute("aria-labelledby", title.id);
  box.append(el("p", "ov-kicker", h.kicker), title, el("p", "", h.lead));
  if (h.steps) {
    const ol = el("ol", "ov-flow");
    ol.append(...h.steps.map(([name, what]) => { const li = el("li", "", what); li.prepend(el("b", "", name)); return li; }));
    box.append(ol);
  }
  return box;
}

function keepHeroes() {
  for (const id of Object.keys(HEROES)) {
    const pane = document.getElementById("pane-" + id);
    if (!pane) continue;
    const hero = pageHero(id);
    const keep = () => { if (pane.firstElementChild !== hero) pane.prepend(hero); };
    keep();
    new MutationObserver(keep).observe(pane, { childList: true });
  }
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
  if (id === "library" && window.Library) window.Library.show(document.getElementById("pane-library"));
  if ((id === "research" || id === "learn") && window.Library) window.Library.refresh().catch(() => {}); // decisions change the badge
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

async function loadApps(quiet) {
  const box = document.getElementById("apps");
  const rec = document.getElementById("recommended");
  const refresh = document.getElementById("apps-refresh");
  refresh.disabled = true;
  if (quiet !== true) box.replaceChildren(el("p", "hint", "Looking for tools…"));
  try {
    const d = await fetchJSON("/hub/api/hub");
    hub.token = d.token || "";
    hub.check = d.update_check || {};
    updatesMessage(d.update_check);
    reminderBanner(d.tools || [], d.recommended || []);
    if (Object.values(hub.check.jobs || {}).some((j) => j.state === "running")) followUpdates(); // also after a reload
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
  document.getElementById("updates-msg").textContent = "Checking GitHub, npm, Homebrew and git checkouts…";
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

// updateBits shows a newer version: a tag, then the two choices, Update now
// (the hub runs it in the background, e.g. git pull in the checkout, with the
// output shown here) and Remind me later (asked again when the harness next
// starts), plus the command to copy and where to read the changes. Empty
// when the tool is current.
function updateBits(t) {
  const u = t.update;
  const check = hub.check || {};
  const job = (check.jobs || {})[t.id];
  if (!u) return job && job.output ? [updateLog(job)] : []; // updated: keep its output in view
  const reminded = (check.remind || {})[t.id] && !(check.reminders || []).includes(t.id);
  const label = "update available" + (u.latest ? ": " + u.pinned + " → " + u.latest : "") + (u.behind ? " (" + u.behind + (u.behind === 1 ? " commit)" : " commits)") : "") + (reminded ? " · reminder set for the next start" : "");
  const out = [el("span", "update-tag", label)];
  if (job && job.state === "running") {
    out.push(Kit.loader("Updating " + t.name, Math.round((Date.now() - new Date(job.started)) / 1000)));
  } else if (u.run && u.run.length) {
    out.push(Kit.button("updateNow", t.name, (ev) => updateNow(t, ev.currentTarget)));
    if (!reminded) out.push(Kit.button("later", t.name, (ev) => remindLater(t, ev.currentTarget, false)));
  }
  if (u.command) out.push(Kit.button("copy", t.name + " update command", () => Kit.copy(u.command, "Update command for " + t.name), "Copy update command"));
  if (u.review) out.push(Kit.link("open", t.name + " changes", u.review, "Review changes"));
  if (job && job.output) out.push(updateLog(job));
  return out;
}

function updateLog(job) {
  const log = el("details", "update-log");
  log.open = job.state !== "done";
  const last = job.output.trim().split("\n").pop();
  log.append(el("summary", "", job.state === "running" ? "Output" : job.state === "done" ? last : "Update failed · output"), el("pre", "", job.output));
  return log;
}

async function updateNow(t, btn) {
  btn.disabled = true;
  appsMessage("");
  try {
    hub.check = await hubPost("updates/apply", { id: t.id });
    Kit.toast("Updating " + t.name + " in the background");
  } catch (e) { appsMessage("Could not update " + t.name + ": " + e.message); }
  followUpdates();
}

// followUpdates re-reads the tools while an update runs, then once more.
function followUpdates() {
  clearTimeout(hub.follow);
  hub.follow = setTimeout(async () => {
    await loadApps(true);
    if (Object.values((hub.check || {}).jobs || {}).some((j) => j.state === "running")) followUpdates();
  }, 1500);
}

async function remindLater(t, btn, clear) {
  btn.disabled = true;
  try {
    hub.check = await hubPost("updates/remind", { id: t.id, clear });
    Kit.toast(clear ? "Reminder dismissed for " + t.name : "You'll be reminded about " + t.name + " when the harness next starts");
  } catch (e) { appsMessage("Could not set the reminder: " + e.message); }
  loadApps(true);
}

// reminderBanner: the updates you asked to be reminded of, once the harness
// has started again, with the same two choices and Dismiss.
function reminderBanner(tools, recommended) {
  let box = document.getElementById("update-reminders");
  const due = ((hub.check || {}).reminders || []);
  const byId = new Map([...tools, ...recommended].map((t) => [t.id, t]));
  const list = due.map((id) => byId.get(id)).filter((t) => t && t.update);
  if (!list.length) { if (box) box.remove(); return; }
  if (!box) {
    box = el("div", "update-reminders");
    box.id = "update-reminders";
    box.setAttribute("role", "status");
    document.getElementById("apps").before(box);
  }
  box.replaceChildren(el("p", "update-reminders-title", "You asked to be reminded: " + (list.length === 1 ? "an update is" : list.length + " updates are") + " waiting"));
  for (const t of list) {
    const line = el("div", "update-reminder");
    line.append(el("span", "tool-name", t.name));
    if (t.update.run && t.update.run.length) line.append(Kit.button("updateNow", t.name, (ev) => updateNow(t, ev.currentTarget)));
    if (t.update.command) line.append(Kit.button("copy", t.name + " update command", () => Kit.copy(t.update.command, "Update command for " + t.name), "Copy update command"));
    line.append(Kit.button("later", t.name, (ev) => remindLater(t, ev.currentTarget, false), "Remind me again"));
    line.append(Kit.button("clear", t.name, (ev) => remindLater(t, ev.currentTarget, true), "Dismiss"));
    box.append(line);
  }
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
  const dot = el("span", "status-dot " + (t.state === "unlaunchable" ? "" : t.state === "starting" ? "warn" : "ok"));
  dot.title = t.state === "unlaunchable" ? "found, but there is nothing to launch" : t.state;
  const mem = t.memory_mb ? " · " + (t.memory_mb >= 1024 ? (t.memory_mb / 1024).toFixed(1) + " GB" : t.memory_mb + " MB") : "";
  row.append(dot, rowText(t.name, t.role + (t.state === "running" ? " · running" + mem : "")));

  const actions = el("div", "app-actions");
  if (t.state === "running" && t.url) actions.append(Kit.link("launch", t.name, t.open || t.url)); // open it, also when the hub started it
  if (t.state === "starting") actions.append(Kit.loader(t.name, t.starting_for || 0, t.boot_secs));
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
  const source = { brew: "Homebrew", npm: "the npm registry", pipx: "PyPI", env: "GitHub (with the skills CLI)" }[manager] || manager;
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

// CTX_MARK sits between what was typed and the context the harness attaches,
// so an earlier chat shows the question alone with its context folded.
const CTX_MARK = "\n\n--- context attached by the harness ---\n";
const LEGACY_CTX = /\n\n(?=Specification document open in the editor:|Floorplan blueprint|Codebase knowledge graph:|Current editor \()/;
let chatSeq = 0;
function splitContext(content) {
  let k = content.indexOf(CTX_MARK), len = CTX_MARK.length;
  if (k < 0) { const m = LEGACY_CTX.exec(content); if (m) { k = m.index; len = 2; } }
  return k < 0 ? { question: content, context: "" } : { question: content.slice(0, k), context: content.slice(k + len) };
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
  // Earlier chats: every chat is kept (Settings › History), so one cut off
  // by a reload, or from another day, can be found and continued here. The
  // bar on top names them and starts a new chat; the list opens over the log.
  const bar = el("div", "chat-bar");
  const histBtn = Kit.decorate(el("button", "btn secondary chat-bar-btn", ""), "history");
  histBtn.type = "button";
  histBtn.setAttribute("aria-expanded", "false");
  const histCount = el("span", "chat-count", "");
  histCount.hidden = true;
  histBtn.insertBefore(histCount, histBtn.lastChild);
  const newBtn = Kit.decorate(el("button", "btn secondary chat-bar-btn", ""), "newChat");
  newBtn.type = "button";
  newBtn.hidden = true;
  bar.append(histBtn, newBtn);
  const earlier = el("div", "chat-earlier");
  earlier.hidden = true;
  earlier.setAttribute("role", "dialog");
  earlier.setAttribute("aria-label", "Earlier chats");
  histBtn.setAttribute("aria-controls", earlier.id = "chat-earlier-" + mode + "-" + (++chatSeq));
  const find = el("input", "hif-input");
  find.type = "search";
  find.placeholder = "Search earlier chats";
  find.setAttribute("aria-label", "Search earlier chats");
  const found = el("div", "chat-earlier-list");
  earlier.append(find, found);
  const day = (t) => {
    const d = new Date(t), now = new Date(), y = new Date(now - 864e5);
    if (d.toDateString() === now.toDateString()) return "Today";
    if (d.toDateString() === y.toDateString()) return "Yesterday";
    return d.toLocaleDateString(undefined, { weekday: "short", day: "numeric", month: "short", year: d.getFullYear() === now.getFullYear() ? undefined : "numeric" });
  };
  const clock = (t) => new Date(t).toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" });
  let finding = 0, current = "";
  async function listEarlier() {
    const n = ++finding;
    let d;
    try { d = await fetchJSON("/api/history/chats?q=" + encodeURIComponent(find.value.trim())); } catch (e) { found.replaceChildren(el("p", "hint chat-earlier-empty", "Could not read earlier chats: " + e.message)); return; }
    if (n !== finding) return;
    const chats = (d.chats || []).filter((c) => c.purpose === "chat" && c.mode === mode);
    if (!find.value.trim()) { histCount.textContent = chats.length; histCount.hidden = !chats.length; }
    if (!chats.length) {
      found.replaceChildren(el("p", "hint chat-earlier-empty", find.value ? "No earlier chat mentions that." : "Chats you have here are kept, and show up in this list."));
      return;
    }
    const out = [];
    let last = "";
    for (const c of chats.slice(0, 30)) {
      const g = day(c.at);
      if (g !== last) { out.push(el("p", "chat-earlier-day", g)); last = g; }
      const b = el("button", "chat-earlier-item" + (c.call === current ? " is-current" : ""));
      b.type = "button";
      const model = (c.model || "").split("/").pop();
      const turns = Math.ceil(c.turns / 2);
      const meta = el("span", "chat-earlier-meta");
      meta.append(el("span", "", clock(c.at)), el("span", "chat-earlier-model", model), el("span", "", turns + (turns === 1 ? " question" : " questions")));
      meta.lastChild.previousSibling.title = c.model || "";
      const go = Kit.decorate(el("span", "chat-earlier-go", ""), "continueChat");
      b.append(el("span", "chat-earlier-asked", splitContext((c.asked || "").trim()).question || "(no question)"), meta, go);
      if (c.call === current) b.setAttribute("aria-current", "true");
      b.onclick = () => resume(c.call);
      out.push(b);
    }
    found.replaceChildren(...out);
  }
  function openEarlier(open) {
    earlier.hidden = !open;
    histBtn.setAttribute("aria-expanded", String(open));
    histBtn.classList.toggle("is-open", open);
    if (open) { listEarlier(); find.focus(); }
  }
  histBtn.onclick = () => openEarlier(earlier.hidden);
  earlier.addEventListener("keydown", (e) => { if (e.key === "Escape") { openEarlier(false); histBtn.focus(); } });
  let findTimer;
  find.addEventListener("input", () => { clearTimeout(findTimer); findTimer = setTimeout(listEarlier, 250); });
  listEarlier(); // the count on the button
  let greeting = null; // the tab's opening line, put back by New chat
  function startOver() {
    history.length = 0;
    log.replaceChildren();
    lastCtx = "";
    current = "";
    if (greeting) append("assistant", greeting);
    newBtn.hidden = true;
  }
  newBtn.onclick = () => { if (!send.disabled) { startOver(); input.focus(); } };
  // resume puts an earlier conversation back: its turns, then its last reply.
  async function resume(call) {
    if (send.disabled) return;
    let d;
    try { d = await fetchJSON("/api/llm/calls/" + encodeURIComponent(call)); } catch (e) { Kit.toast("Could not open it: " + e.message); return; }
    startOver();
    log.replaceChildren(el("p", "chat-divider", "Continued from " + day(d.t || Date.now()) + ", " + clock(d.t || Date.now())));
    const reply = (text) => { const md = el("div", "reply-md"); md.innerHTML = window.Markdown ? window.Markdown.render(text) : ""; if (!window.Markdown) md.textContent = text; append("assistant", "").appendChild(md); };
    for (const m of d.messages || []) {
      if (m.role === "user") { history.push({ role: "user", content: m.content }); userMsg(m.content); }
      else if (m.role === "assistant") { history.push({ role: "assistant", content: m.content }); reply(m.content); }
    }
    if (d.reply) { history.push({ role: "assistant", content: d.reply }); reply(d.reply); }
    current = call;
    newBtn.hidden = false;
    openEarlier(false);
    log.scrollTop = log.scrollHeight;
    input.focus();
  }
  wrap.append(bar, earlier, log, inputWrap);

  function append(role, content) {
    if (role === "assistant" && greeting === null && !history.length && !log.children.length) greeting = content;
    const msg = el("div", "msg " + role);
    msg.appendChild(el("div", "role", role === "user" ? "You" : "Assistant"));
    const bubble = el("div", "bubble", content);
    msg.appendChild(bubble);
    log.appendChild(msg);
    log.scrollTop = log.scrollHeight;
    return bubble;
  }
  // userMsg shows what was typed, and folds what the harness attached to it.
  function userMsg(content) {
    const { question, context } = splitContext(content);
    const bubble = append("user", question);
    if (context) {
      const box = el("details", "msg-ctx");
      box.append(el("summary", "", "Context attached · " + (context.length > 1000 ? (context.length / 1000).toFixed(1) + "k" : context.length) + " characters"), el("pre", "", context.slice(0, 6000) + (context.length > 6000 ? "\n…" : "")));
      bubble.parentNode.appendChild(box);
    }
    return bubble;
  }

  let lastCtx = "";
  async function ask(text) {
    if (!text || send.disabled) return;
    const shown = userMsg(text);
    newBtn.hidden = false;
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
      const withCtx = ctx && ctx !== lastCtx ? text + CTX_MARK + ctx : text;
      if (withCtx !== text) { shown.parentNode.remove(); userMsg(withCtx); log.appendChild(bubble.parentNode); }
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
      jobSeen("docs-generate");
      setStatus("✓ Wrote " + d.files.join(", ") + " in " + Math.round((Date.now() - t0) / 1000) + "s", "ok");
      await loadDocs(d.files[0]);
    } catch (e) {
      if (e.name === "AbortError") setStatus("Stopped. Nothing was written.");
      else { jobSeen("docs-generate"); setStatus("✗ " + e.message, "err"); }
    } finally {
      clearInterval(timer);
      setGenerating(false);
      ctrl = null;
    }
  };
  // the model call itself runs on in the hub: Stop ends it there too
  stopBtn.onclick = () => { if (ctrl) ctrl.abort(); fetch("/api/jobs?kind=docs-generate", { method: "DELETE" }); };
  // A specification started before a reload: follow it, then show what it wrote.
  awaitJob("docs-generate", (t0) => {
    setGenerating(true);
    const tick = () => setStatus("Still writing the specification (started before the page reloaded)… " + Math.round((Date.now() - t0) / 1000) + "s");
    tick();
    const timer = setInterval(tick, 1000);
    stopBtn.addEventListener("click", () => clearInterval(timer), { once: true });
    genBtn.dataset.timer = timer;
  }, async (r) => {
    clearInterval(+genBtn.dataset.timer);
    setGenerating(false);
    if (r.ok && r.data && r.data.files) { setStatus("✓ Wrote " + r.data.files.join(", ") + " while the page was away", "ok"); await loadDocs(r.data.files[0]); }
    else setStatus("✗ " + r.error, "err");
  });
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

// mapDiagrams draws the process flow and/or a sequence diagram with the
// seecode skill, from the blueprint and docs/: any model writes the spec.
function mapDiagrams(goal) {
  const card = el("section", "gen-card");
  const head = el("div", "gen-head");
  head.append(el("span", "gen-title", "Diagrams with seecode"), el("span", "hint", "Any model writes a seecode spec from the blueprint and docs/; seecode draws it → floorplan/diagrams/"));
  card.appendChild(head);
  let which = localStorage.getItem("map-diagrams") || "flow";
  const seg = el("div", "seg");
  seg.setAttribute("role", "radiogroup");
  seg.setAttribute("aria-label", "What to draw");
  const choices = [["flow", "Process flow"], ["sequence", "Sequence diagram"], ["both", "Both"]];
  const paint = () => seg.querySelectorAll(".seg-btn").forEach((b) => { const on = b.dataset.id === which; b.classList.toggle("on", on); b.setAttribute("aria-checked", String(on)); });
  for (const [id, label] of choices) {
    const b = el("button", "seg-btn", label);
    b.type = "button";
    b.dataset.id = id;
    b.setAttribute("role", "radio");
    b.onclick = () => { which = id; localStorage.setItem("map-diagrams", id); paint(); };
    seg.appendChild(b);
  }
  paint();
  const draw = Kit.decorate(el("button", "btn", ""), "generate", undefined, "Draw");
  const row = el("div", "map-diag-row");
  row.append(seg, draw);
  const status = el("p", "test-out", "");
  status.setAttribute("role", "status");
  const tabs = el("div", "map-diag-tabs");
  tabs.setAttribute("role", "tablist");
  const frame = el("iframe", "map-diag-frame");
  frame.setAttribute("sandbox", "allow-scripts");
  frame.title = "Diagram";
  frame.hidden = true;
  card.append(row, status, tabs, frame);

  let shown = "";
  async function list(prefer) {
    let ds = [];
    try { ds = await fetchJSON("/api/map/diagrams"); } catch (e) { return; }
    tabs.replaceChildren();
    if (!ds.length) { frame.hidden = true; return; }
    shown = ds.some((d) => d.kind === prefer) ? prefer : ds.some((d) => d.kind === shown) ? shown : ds[0].kind;
    for (const d of ds) {
      const t = el("button", "seg-btn" + (d.kind === shown ? " on" : ""), (d.kind === "flow" ? "Process flow" : "Sequence") + (d.title ? " · " + d.title : ""));
      t.type = "button";
      t.setAttribute("role", "tab");
      t.setAttribute("aria-selected", String(d.kind === shown));
      t.onclick = () => { shown = d.kind; list(d.kind); };
      tabs.appendChild(t);
    }
    const cur = ds.find((d) => d.kind === shown);
    frame.hidden = false;
    frame.src = "/api/map/diagrams/" + shown + "?t=" + Date.parse(cur.at);
  }
  draw.onclick = async () => {
    draw.disabled = true;
    const kinds = which === "both" ? ["flow", "sequence"] : [which];
    const t0 = Date.now();
    const label = "Drawing " + (which === "both" ? "the process flow and a sequence diagram" : which === "flow" ? "the process flow" : "a sequence diagram") + "… ";
    status.className = "test-out";
    const timer = setInterval(() => (status.textContent = label + Math.round((Date.now() - t0) / 1000) + "s"), 1000);
    status.textContent = label + "0s";
    try {
      const m = currentModel();
      const d = await fetchJSON("/api/map/diagrams", { method: "POST", headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ goal: goal.value.trim(), kinds, level: state.level, provider: m.provider, model: m.model }) });
      jobSeen("map-diagrams");
      status.className = "test-out ok";
      status.textContent = "✓ Drew " + d.drawn.map((x) => (x.kind === "flow" ? "the process flow" : "the sequence diagram") + (x.rounds ? " (after a repair)" : "")).join(" and ") + " → " + d.drawn[0].file.replace(/[^/]+$/, "");
      await list(kinds[0]);
    } catch (e) {
      status.className = "test-out err";
      status.textContent = "✗ " + e.message;
    } finally {
      clearInterval(timer);
      draw.disabled = false;
    }
  };
  list("");
  // a drawing started before a reload: follow it, then show it
  awaitJob("map-diagrams", (t0) => {
    draw.disabled = true;
    status.className = "test-out";
    const tick = () => (status.textContent = "Still drawing (started before the page reloaded)… " + Math.round((Date.now() - t0) / 1000) + "s");
    tick();
    draw.dataset.timer = setInterval(tick, 1000);
  }, async (r) => {
    clearInterval(+draw.dataset.timer);
    draw.disabled = false;
    status.className = "test-out " + (r.ok ? "ok" : "err");
    status.textContent = r.ok ? "✓ Drew the diagrams while the page was away" : "✗ " + r.error;
    if (r.ok) await list(r.data && r.data.drawn && r.data.drawn[0] ? r.data.drawn[0].kind : "");
  });
  return card;
}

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
  pane.appendChild(mapDiagrams(goal));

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
      jobSeen("floorplan-generate");
      status.className = "test-out ok";
      if (target.value) { // show the sub-blueprint that was just made
        status.textContent = "✓ Sub-blueprint for " + target.value + " updated: new items were added, existing ones kept";
        path = [...path, target.value];
        selected = null;
      } else status.textContent = "✓ Blueprint updated: new items were added, existing ones kept";
      await load();
    } catch (e) {
      jobSeen("floorplan-generate");
      status.className = "test-out err";
      status.textContent = "✗ " + e.message;
    } finally {
      clearInterval(timer);
      genBtn.disabled = false;
    }
  };
  // A blueprint started before a reload: follow it, then show it.
  awaitJob("floorplan-generate", (t0) => {
    genBtn.disabled = true;
    status.className = "test-out";
    const tick = () => (status.textContent = "Still generating (started before the page reloaded)… " + Math.round((Date.now() - t0) / 1000) + "s");
    tick();
    genBtn.dataset.timer = setInterval(tick, 1000);
  }, async (r) => {
    clearInterval(+genBtn.dataset.timer);
    genBtn.disabled = false;
    status.className = "test-out " + (r.ok ? "ok" : "err");
    status.textContent = r.ok ? "✓ Blueprint updated while the page was away" : "✗ " + r.error;
    if (r.ok) await load();
  });

  load();
}

// ---- graph (visual + traverse + chat) ----

// folderPicker picks a folder of the project to graph: a button names the
// folder; it opens a list with Up a level, the subfolders (graphed ones
// marked) and a search box where @name finds a folder anywhere. It starts at
// the project root, the folder the Explorer shows, and never goes above it.
// With opts.go the picker navigates instead (the Explorer sidebar): it lists
// the working folder's subfolders, and a click on one, on ↑ Up or on a part
// of the path moves the working folder there at once; @ finds a folder
// below it. opts.go(path) gets a ~/ path and returns a promise.
function folderPicker(input, onPick, opts = {}) {
  const nav = typeof opts.go === "function";
  const wrap = el("div", "folder-picker");
  const btn = el("button", "btn secondary folder-picker-btn", "");
  btn.type = "button";
  btn.setAttribute("aria-haspopup", "listbox");
  btn.setAttribute("aria-expanded", "false");
  const pop = el("div", "folder-pop");
  pop.hidden = true;
  const search = el("input", "hif-input", "");
  search.placeholder = "@ find a folder by name";
  search.setAttribute("aria-label", "Find a folder");
  const list = el("ul", "folder-list");
  list.setAttribute("role", "listbox");
  list.setAttribute("aria-label", "Folders");
  const crumb = el("div", "folder-crumb");
  pop.append(crumb, search, list);
  wrap.append(btn, pop);
  let rootName = "project";
  const name = (p) => (p ? p + "/" : rootName + " (whole project)");
  let here = ""; // nav: the working folder, as ~/…
  const label = () => {
    if (nav) { btn.replaceChildren(el("span", "folder-picker-ic", "▤"), el("span", "folder-picker-caret", "▾")); btn.setAttribute("aria-label", "Browse folders, or type @ to find one"); btn.title = "Browse folders · @ to find one"; return; }
    btn.replaceChildren(el("span", "folder-picker-ic", "▤"), el("span", "folder-picker-path", name(input.value)), el("span", "folder-picker-caret", "▾")); btn.setAttribute("aria-label", "Folder to graph: " + name(input.value));
  };
  const go = async (to, close) => {
    list.replaceChildren(el("li", "hint", "Opening " + to.split("/").pop() + "…"));
    try { await opts.go(to); } catch (e) { list.replaceChildren(el("li", "hint", e.message)); return; }
    if (close) toggle(false); else { browse(""); search.focus(); }
  };
  const pick = (p, close) => {
    if (nav) return go(here + "/" + p, close);
    input.value = p; label(); onPick(p); if (close) toggle(false); else browse(p);
  };
  const option = (text, hint, onChoose, cls) => {
    const li = el("li", "folder-opt" + (cls ? " " + cls : ""));
    li.setAttribute("role", "option");
    li.tabIndex = -1;
    li.append(el("span", "folder-opt-name", text));
    if (hint) li.append(el("span", "hint", hint));
    li.onclick = onChoose;
    li.onkeydown = (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); onChoose(); } };
    return li;
  };
  async function browse(dir) {
    list.replaceChildren(el("li", "hint", "Loading…"));
    try {
      const d = await fetchJSON("/api/graph/folders?dir=" + encodeURIComponent(dir || ""));
      rootName = (d.root || "project").split("/").pop();
      crumb.replaceChildren();
      const parts = d.dir ? d.dir.split("/") : [];
      const seg = (text, p) => { const b = el("button", "folder-seg", text); b.type = "button"; b.onclick = () => pick(p); return b; };
      let rows;
      if (nav) {
        here = d.root;
        const up = here.split("/"); // ["~", "Documents", …]
        up.forEach((x, i) => {
          const b = el("button", "folder-seg", x);
          b.type = "button";
          b.disabled = i === up.length - 1;
          b.onclick = () => go(up.slice(0, i + 1).join("/"));
          crumb.append(...(i ? [el("span", "hint", "/"), b] : [b]));
        });
        rows = up.length > 1 ? [option("↑ Up to " + up[up.length - 2] + "/", "", () => go(up.slice(0, -1).join("/")))] : [];
      } else {
        crumb.append(seg(rootName, ""));
        parts.forEach((x, i) => crumb.append(el("span", "hint", "/"), seg(x, parts.slice(0, i + 1).join("/"))));
        rows = [option("Use " + name(d.dir), d.built ? "graphed" : "", () => pick(d.dir, true), "folder-use")];
        if (!d.at_root) rows.push(option("↑ Up to " + name(d.parent), "", () => pick(d.parent)));
      }
      for (const c of d.children) rows.push(option(c.name + "/", c.built ? "graphed" : "", () => pick(c.path, false)));
      if (!d.children.length) rows.push(el("li", "hint", "No subfolders."));
      list.replaceChildren(...rows);
    } catch (e) { list.replaceChildren(el("li", "hint", e.message)); }
  }
  let timer;
  search.oninput = () => {
    clearTimeout(timer);
    const q = search.value.replace(/^@/, "").trim();
    if (!q) { browse(nav ? "" : input.value); return; }
    timer = setTimeout(async () => {
      const d = await fetchJSON("/api/graph/folders?q=" + encodeURIComponent(q)).catch(() => ({ matches: [] }));
      const m = d.matches || [];
      list.replaceChildren(...(m.length ? m.map((f) => option(f.path + "/", f.built ? "graphed" : "", () => { search.value = ""; pick(f.path, true); })) : [el("li", "hint", "No folder matches " + q)]));
    }, 150);
  };
  function toggle(open) {
    pop.hidden = !open;
    btn.setAttribute("aria-expanded", String(open));
    if (open) { search.value = ""; browse(nav ? "" : input.value); search.focus(); }
  }
  wrap.open = (q) => { toggle(true); if (q) { search.value = q; search.oninput(); } };
  btn.onclick = () => toggle(pop.hidden);
  btn.onkeydown = (e) => { if (e.key === "@") { e.preventDefault(); toggle(true); search.value = "@"; } };
  wrap.addEventListener("keydown", (e) => {
    if (e.key === "Escape" && !pop.hidden) { toggle(false); btn.focus(); }
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      const opts = [...list.querySelectorAll(".folder-opt")];
      if (!opts.length) return;
      e.preventDefault();
      const at = opts.indexOf(document.activeElement);
      opts[Math.max(0, Math.min(opts.length - 1, at + (e.key === "ArrowDown" ? 1 : -1)))].focus();
    }
  });
  const outside = (e) => { if (!wrap.isConnected) document.removeEventListener("click", outside); else if (!e.composedPath().includes(wrap)) toggle(false); };
  document.addEventListener("click", outside);
  label();
  return wrap;
}

async function renderGraph() {
  const pane = document.getElementById("pane-graph");
  if (pane.dataset.rendered) return;
  pane.dataset.rendered = "1";
  pane.innerHTML = "";

  // ---- build: one folder's graph, named by a local or free model ----
  const build = el("section", "gen-card graph-build");
  const bhead = el("div", "gen-head");
  bhead.append(el("span", "gen-title", "Build a graph of one folder"), el("span", "hint", "Files, what each declares and what imports what are read on this machine; one call to a local or free model names the groups. Only names go to the model, never code."));
  const folder = el("input", "", ""); // holds the picked folder; the picker shows it
  folder.type = "hidden";
  // the folder is relative to the working folder, so it is kept per working folder
  const dirKey = "graph-dir:" + (state.workdir || "");
  folder.value = localStorage.getItem(dirKey) || "";
  const picker = folderPicker(folder, () => { localStorage.setItem(dirKey, folder.value); });
  const modelSel = el("select", "", "");
  modelSel.setAttribute("aria-label", "Model that names the groups");
  const buildBtn = Kit.decorate(el("button", "btn", ""), "generate", undefined, "Build graph");
  const brow = el("div", "code-gen-row graph-build-row");
  brow.append(picker, folder, modelSel, buildBtn);
  const bstatus = el("p", "test-out", "");
  bstatus.setAttribute("role", "status");
  build.append(bhead, brow, bstatus);
  pane.appendChild(build);

  // ---- the graphs built so far, and how they meet ----
  const gallery = el("details", "gen-card graph-gallery");
  gallery.open = localStorage.getItem("graph-gallery") !== "closed";
  gallery.ontoggle = () => localStorage.setItem("graph-gallery", gallery.open ? "open" : "closed");
  gallery.hidden = true;
  pane.appendChild(gallery);

  // ---- left: search + the graph (bubbles for a folder graph, else graphify's graph.html, sandboxed) ----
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

  const canvas = el("div", "graph-canvas");
  canvas.hidden = true;
  left.appendChild(canvas);
  const empty = el("p", "hint graph-empty", "");
  empty.hidden = true;
  left.appendChild(empty);

  async function load() {
    try {
      const d = await fetchJSON("/api/graph");
      links = new Map();
      if (!d.exists) {
        stats.textContent = "No graph yet";
        frame.hidden = true;
        canvas.hidden = true;
        empty.hidden = false;
        empty.textContent = "No graph yet. Build one of a folder above, with a local or free model, or run /graphify in Claude Code.";
        return;
      }
      empty.hidden = true;
      nodes = d.graph.nodes || [];
      byId = new Map(nodes.map((n) => [n.id, n]));
      const all = d.graph.links || d.graph.edges || [];
      for (const l of all) for (const id of new Set([l.source, l.target])) {
        if (!links.has(id)) links.set(id, []);
        links.get(id).push(l);
      }
      stats.textContent = nodes.length + " nodes · " + all.length + " links";
      const folderGraph = !!d.graph.communities && !!d.graph.scope;
      frame.hidden = folderGraph;
      canvas.hidden = !folderGraph;
      sideBtn.hidden = folderGraph;
      grid.classList.toggle("is-bubbles", folderGraph);
      if (folderGraph) {
        stats.textContent += " · " + (d.graph.model ? "named by " + d.graph.model : "folder names");
        window.GraphBubbles.render(canvas, d.graph, (id) => select(id));
      } else frame.src = "/graph/view";
    } catch (e) { stats.textContent = "Graph unavailable: " + e.message; }
  }

  // scopes draws the gallery: one card per graph, the one shown marked, with
  // chips for the graphs it holds, sits in, imports from and is imported by.
  async function scopes() {
    const d = await fetchJSON("/api/graph/scopes").catch(() => ({ scopes: [] }));
    const list = d.scopes || [];
    gallery.hidden = !list.length && !d.graphify;
    if (gallery.hidden) return;
    const bySlug = new Map(list.map((x) => [x.slug, x]));
    const label = (x) => (x.topic ? x.topic + (x.folder.endsWith("/build") ? " · build" : "") : x.scope === "." ? "Whole project" : x.scope + "/");
    const head = el("summary", "gen-head");
    head.append(el("span", "gen-title", "Graphs built so far (" + (list.length + (d.graphify ? 1 : 0)) + ")"), el("span", "hint", "Every graph is kept, one per folder, whatever the working folder was. Linked when one holds another's folder, their files import each other, or they are topics of one knowledge domain."));
    const cards = el("div", "graph-cards");
    const KIND = { contains: "holds", within: "inside", imports: "imports", "imported-by": "used by", related: "related" };
    for (const x of list) {
      const card = el("article", "graph-card" + (x.slug === d.selected ? " is-current" : ""));
      const open = el("button", "graph-card-open", "");
      open.type = "button";
      open.append(el("span", "graph-card-title", label(x)), el("span", "hint", x.files + " files · " + (x.model ? "named by " + x.model.split("/").pop() : "folder names") + (x.built_at ? " · " + new Date(x.built_at).toLocaleDateString() : "")),
        el("span", "graph-card-folder", x.folder || "folder unknown: build it again to link it"));
      open.title = x.folder || "";
      if (x.slug === d.selected) open.setAttribute("aria-current", "true");
      open.onclick = () => show(x.slug);
      card.append(open);
      if (x.groups.length) card.append(el("p", "graph-card-groups", x.groups.slice(0, 4).join(" · ")));
      if (x.links.length) {
        const chips = el("div", "graph-links");
        for (const l of x.links) {
          const other = bySlug.get(l.to);
          if (!other) continue;
          const c = el("button", "graph-link graph-link-" + l.kind, KIND[l.kind] + " " + label(other) + (l.imports ? " · " + l.imports : "") + (l.shared ? " · " + l.shared + " names" : ""));
          c.type = "button";
          c.title = l.kind === "imports" ? label(x) + " imports " + l.imports + " file(s) of " + label(other) : l.kind === "imported-by" ? label(other) + " imports " + l.imports + " file(s) of " + label(x)
            : l.kind === "related" ? "Both are " + l.why + (l.shared ? "; they declare " + l.shared + " of the same names" : "") : label(x) + (l.kind === "contains" ? " holds " : " is inside ") + label(other);
          c.onclick = () => show(l.to);
          chips.append(c);
        }
        card.append(chips);
      }
      cards.append(card);
    }
    if (d.graphify) {
      const card = el("article", "graph-card" + (!d.selected ? " is-current" : ""));
      const open = el("button", "graph-card-open", "");
      open.type = "button";
      open.append(el("span", "graph-card-title", "graphify's graph"), el("span", "hint", "graphify-out/graph.json"));
      open.onclick = () => show("");
      card.append(open);
      cards.append(card);
    }
    gallery.replaceChildren(head, cards);
  }
  async function show(slug) {
    await fetchJSON("/api/graph/scopes", { method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ slug }) });
    await scopes();
    await load();
    grid.scrollIntoView({ behavior: matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth", block: "start" });
  }

  (async () => {
    const d = await fetchJSON("/api/graph/models").catch(() => ({ models: [] }));
    const none = el("option", "", "No model: folder names only");
    none.value = "";
    const opts = (d.models || []).map((m) => { const o = el("option", "", m.Label); o.value = m.Provider + "|" + m.Model; return o; });
    modelSel.replaceChildren(...opts, none);
    const saved = localStorage.getItem("graph-model");
    if (saved !== null && [...modelSel.options].some((o) => o.value === saved)) modelSel.value = saved;
  })();

  buildBtn.onclick = async () => {
    const [provider, model] = (modelSel.value || "|").split("|");
    localStorage.setItem(dirKey, folder.value.trim());
    localStorage.setItem("graph-model", modelSel.value);
    buildBtn.disabled = true;
    bstatus.className = "test-out";
    const t0 = Date.now();
    const tick = () => (bstatus.textContent = "Reading " + (folder.value.trim() || "the project") + (model ? ", then " + model + " names the groups" : "") + "… " + Math.round((Date.now() - t0) / 1000) + "s");
    tick();
    const timer = setInterval(tick, 1000);
    try {
      const r = await fetchJSON("/api/graph/build", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ dir: folder.value.trim(), provider, model }) });
      bstatus.className = "test-out ok";
      bstatus.textContent = "✓ " + r.files + " files, " + r.links + " links in " + r.groups + " groups · " + r.naming;
      await scopes();
      await load();
    } catch (e) {
      bstatus.className = "test-out err";
      bstatus.textContent = "✗ " + e.message;
    }
    clearInterval(timer);
    buildBtn.disabled = false;
  };

  await scopes();
  await load();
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

// The Trail lives in trail.js.
function renderTrail() {
  if (window.Trail) window.Trail.render(document.getElementById("pane-trail"));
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

  pane.classList.add("settings");
  const cols = el("div", "settings-cols");
  pane.appendChild(cols);
  const form = el("div", "harness-input-form");
  cardHead(form, "Connect an LLM provider", "Keys stay on this computer, one per provider.",
    "Keys are stored in .harness/llm.json, one per provider. A custom connection is any OpenAI-compatible (…/chat/completions) or Anthropic-compatible (…/messages) endpoint.");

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
  // a custom connection: any OpenAI- or Anthropic-compatible endpoint
  const custom = el("div", "conn-fields");
  const cName = el("input", "hif-input");
  cName.placeholder = "e.g. My gateway";
  cName.maxLength = 60;
  const cBase = el("input", "hif-input");
  cBase.placeholder = "https://api.example.com/v1";
  cBase.inputMode = "url";
  cBase.spellcheck = false;
  const cProto = el("select", "hif-select");
  for (const [v, t] of [["openai", "OpenAI-compatible"], ["anthropic", "Anthropic-compatible"]]) {
    const o = el("option", "", t); o.value = v; cProto.appendChild(o);
  }
  const cModel = el("input", "hif-input");
  cModel.placeholder = "Only if it has no model list";
  cModel.spellcheck = false;
  custom.appendChild(field("Name", cName));
  custom.appendChild(field("Base URL", cBase));
  custom.appendChild(field("Protocol", cProto));
  custom.appendChild(field("Model (optional)", cModel));
  custom.appendChild(el("p", "hint", "Paste the base or a full endpoint URL. https only, except localhost."));
  const connActions = el("div", "row");
  const removeBtn = Kit.decorate(el("button", "btn secondary", ""), "remove", undefined, "Remove connection");
  connActions.appendChild(removeBtn);
  custom.appendChild(connActions);
  s1.appendChild(custom);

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

  cols.appendChild(form);

  // connected providers
  const conn = el("div", "harness-input-form");
  const connHead = el("div", "row");
  connHead.appendChild(el("div", "hif-form-title", "Connected providers"));
  const refreshBtn = Kit.decorate(el("button", "btn secondary", ""), "refresh", undefined, "Re-test all");
  connHead.appendChild(refreshBtn);
  conn.appendChild(connHead);
  const connList = el("div", "");
  conn.appendChild(connList);
  cols.appendChild(conn);


  function isSaved(id) { return (state.llm.configured || []).includes(id); }
  const NEW = "__new";
  const custConn = () => state.providers.find((p) => p.id === provider.value && p.custom);
  const isCustom = () => provider.value === NEW || !!custConn();

  function fillProviders() {
    const cur = provider.value || state.llm.provider;
    provider.innerHTML = "";
    for (const p of state.providers) {
      const o = el("option", "", (p.label || p.id) + (isSaved(p.id) ? "  · key saved" : ""));
      o.value = p.id;
      provider.appendChild(o);
    }
    const add = el("option", "", "＋ Add a connection (OpenAI- or Anthropic-compatible)…");
    add.value = NEW;
    provider.appendChild(add);
    if (cur && [...provider.options].some((o) => o.value === cur)) provider.value = cur;
  }

  function setStatus(text, cls) {
    // "✓ Key works, but…" with cls err is a warning: the key is fine, something else is missing
    say(testOut, text, cls === "err" ? (/^✓/.test(text) ? "warn" : "err") : cls === "ok" ? "ok" : undefined);
  }

  function resetSteps() {
    s3.hidden = true;
    key.value = "";
    setStatus("");
    const c = custConn();
    custom.hidden = !isCustom();
    removeBtn.hidden = !c;
    cName.value = c ? c.label : "";
    cBase.value = c ? c.base_url : "";
    cProto.value = (c && c.protocol) || "openai";
    cModel.value = "";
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
    if (isCustom() && (!cName.value.trim() || !cBase.value.trim())) { setStatus("Give the connection a name and a base URL.", "err"); (cName.value ? cBase : cName).focus(); return; }
    testBtn.disabled = true;
    s3.hidden = true;
    setStatus("Testing…");
    try {
      const body = { provider: provider.value === NEW ? "" : provider.value, api_key: key.value };
      if (isCustom()) Object.assign(body, { base_url: cBase.value.trim(), protocol: cProto.value, model: cModel.value.trim() });
      const d = await fetchJSON("/api/llm/test", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body),
      });
      if (!d.ok) { setStatus("✗ " + d.error, "err"); return; }
      const catalog = (state.providers.find((x) => x.id === provider.value) || {}).models || [];
      let list = d.models && d.models.length ? d.models : catalog;
      if (cModel.value.trim() && !list.includes(cModel.value.trim())) list = [cModel.value.trim(), ...list];
      if (!list.length) { setStatus("✓ Key works, but the endpoint lists no models: type a model id above and test again.", "err"); cModel.focus(); return; }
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
      let id = provider.value;
      if (isCustom()) {
        const c = await fetchJSON("/api/llm/connections", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ id: id === NEW ? "" : id, label: cName.value.trim(), base_url: cBase.value.trim(),
            protocol: cProto.value, api_key: key.value, models: [...model.options].map((o) => o.value) }),
        });
        id = c.connection.id;
      }
      const d = await fetchJSON("/api/llm", {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ provider: id, model: model.value, api_key: isCustom() ? "" : key.value }),
      });
      state.providers = d.providers || state.providers;
      provider.value = id;
      state.llm = d;
      fillProviders();
      resetSteps();
      const label = ((state.providers.find((x) => x.id === d.provider) || {}).label) || d.provider;
      setStatus("✓ Saved. " + label + " / " + d.model + " is now active.", "ok");
      await loadAvailable();
      renderConnected();
    } catch (e) {
      setStatus("✗ Save failed: " + e.message, "err");
    } finally {
      save.disabled = false;
    }
  };

  removeBtn.onclick = async () => {
    const c = custConn();
    if (!c) return;
    // ask in place: the first press names what goes, the second removes it
    if (!removeBtn.dataset.armed) {
      removeBtn.dataset.armed = "1";
      Kit.decorate(removeBtn, "remove", undefined, "Remove " + c.label + " and its key?");
      removeBtn.classList.add("danger");
      setTimeout(() => { delete removeBtn.dataset.armed; removeBtn.classList.remove("danger"); Kit.decorate(removeBtn, "remove", undefined, "Remove connection"); }, 4000);
      return;
    }
    delete removeBtn.dataset.armed;
    try {
      await fetchJSON("/api/llm/connections?id=" + encodeURIComponent(c.id), { method: "DELETE" });
      const d = await fetchJSON("/api/llm");
      state.providers = d.providers || [];
      state.llm = d;
      provider.value = "";
      fillProviders();
      resetSteps();
      Kit.toast("Removed " + c.label);
      await loadAvailable(true);
      renderConnected();
    } catch (e) {
      setStatus("✗ " + e.message, "err");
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
  cols.appendChild(await visionCard());
  cols.appendChild(await historyCard());
  cols.appendChild(await secretCard());
  const remotes = await remotesCard();
  remotes.classList.add("settings-wide");
  pane.appendChild(remotes);
}

// secretCard is Settings › Secret: one string, kept only on this computer, that signs this install
// in to the store and encrypts its backups. Values are fetched with POST, only when asked for.
async function secretCard() {
  const card = el("div", "harness-input-form");
  cardHead(card, "Secret", "Signs you in to the store and encrypts what you send. Keep a copy.",
    "One string that only you have. From it this computer makes the store's sign-in token and the key that encrypts your backups; the secret itself is never sent. Keep a copy in a password manager: on a new computer, import it to sign in and open your backups. Lose it and backups made with it cannot be read.");
  const status = el("p", "remote-status", "");
  status.setAttribute("aria-live", "polite");
  const reveal = el("div", "secret-reveal");
  const actions = el("div", "vision-row");
  const imp = el("div", "secret-import");
  card.append(status, reveal, actions, imp);
  let d = {};
  const post = (data) => fetchJSON("/api/secret", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(data) });
  const show = (label, value, note) => {
    reveal.replaceChildren();
    const i = el("input", "hif-input mono");
    i.readOnly = true;
    i.value = value;
    i.spellcheck = false;
    const copy = Kit.button("copy", label, async () => {
      try { await navigator.clipboard.writeText(value); Kit.toast("Copied " + label.toLowerCase()); } catch (e) { i.select(); }
    }, "Copy");
    const hide = Kit.button("stop", label, () => reveal.replaceChildren(), "Hide");
    const row = el("div", "vision-row");
    row.append(i, copy, hide);
    reveal.append(labelFor(label, i), row);
    if (note) reveal.appendChild(el("p", "hint", note));
  };
  const value = async (what, label, note) => {
    try { const r = await post({ action: "show", what }); show(label, r.value, note); } catch (e) { say(status, "✗ " + e.message.trim()); }
  };
  const render = () => {
    say(status, !d.has ? "No secret on this computer yet." + (d.oldKey ? " Backups are made with the older backup.key until you add one; those still open after." : "")
      : "Saved at " + d.file + (d.fileFromEnv ? " · chosen by HARNESS_SECRET_FILE, exported in the terminal that started the harness" : "") + (!d.store ? " · no store under Remotes yet" : d.storeFromSecret ? " · the store signs in with it" : " · the store uses a token saved under Remotes or exported; clear that to sign in with the secret") + (d.oldKey ? " · older backups still open with backup.key" : ""),
      !d.has || d.fileFromEnv || (d.store && !d.storeFromSecret) ? "warn" : "info");
    actions.replaceChildren();
    if (!d.has) {
      actions.appendChild(Kit.button("save", "secret", async () => {
        try {
          const r = await post({ action: "new" });
          d = r;
          render();
          document.dispatchEvent(new Event("secret-changed"));
          show("Secret", r.value, "Copy it to your password manager now. It is also kept in " + r.file + ".");
        } catch (e) { say(status, "✗ " + e.message.trim()); }
      }, "Make a secret"));
    } else {
      actions.append(
        Kit.button("history", "secret", () => value("secret", "Secret", "For your password manager, or to import on another computer."), "Show secret"),
        Kit.button("copy", "store hash", () => value("store-hash", "Store token hash", "On the store, set HARNESS_STORE_TOKEN_SHA256 to this. Then the store keeps no token it could sign in with."), "Store hash"),
        Kit.button("copy", "backup key", () => value("backup-key", "Backup key", "Paste this into the store's Backups page to open a backup in the browser. It decrypts there; the key never reaches the store."), "Backup key"),
        Kit.button("copy", "sessions key", () => value("sessions-key", "Sessions key", "Paste this into the planner under Settings › Harness sessions key. It opens the sealed session summaries there, in your browser, and nothing else."), "Sessions key"),
      );
    }
    imp.replaceChildren();
    const box = el("details", "secret-import-box");
    box.appendChild(el("summary", "", d.has ? "Use a different secret" : "Import a secret from another computer"));
    const i = el("input", "hif-input");
    i.type = "password";
    i.autocomplete = "off";
    i.placeholder = "hs1_…";
    const go = Kit.button("save", "secret", async () => {
      try {
        d = await post({ action: "import", secret: i.value.trim(), replace: d.has });
        i.value = "";
        Kit.toast("Secret saved");
        render();
        document.dispatchEvent(new Event("secret-changed"));
      } catch (e) { say(status, "✗ " + e.message.trim()); }
    }, "Import");
    const row = el("div", "vision-row");
    row.append(i, go);
    box.appendChild(labelFor("Secret", i));
    box.appendChild(row);
    if (d.has) box.appendChild(el("p", "hint warn", "Backups made with the current secret will not open after this, unless you import it back."));
    imp.appendChild(box);
  };
  const reload = async () => { try { d = await fetchJSON("/api/secret"); } catch (e) { say(status, "✗ " + e.message); } render(); };
  document.addEventListener("remotes-changed", () => card.isConnected && reload());
  await reload();
  return card;
}

// remotesCard is Settings › Remotes: where this install sends backups (the store) and agent sessions
// (a planner). Addresses and tokens are saved in a file in the user's config folder, never in
// harness.json or the repo, so only this person knows them. Tokens go in and never come back out.
async function remotesCard() {
  const card = el("div", "harness-input-form");
  cardHead(card, "Remotes", "Where backups and agent sessions go. Kept on this computer only.",
    "Where this install sends its encrypted backups and its agent sessions. Addresses and tokens are kept on this computer only, never in harness.json, so a public repo does not show them. Only agent sessions go to a planner: no code, task text or conversations.");
  // Set up remotes: the guided setup opens inline, in place of the forms, so the Secret card and
  // the rest of Settings stay in view and nothing is lost behind a dialog.
  const setup = el("div", "remote-setup");
  const setupHost = el("div", "remote-setup-host");
  const inRepo = el("div", "remote-warn");
  const body = el("div", "remotes");
  card.append(setup, setupHost, inRepo, body);
  let d = {};
  const load = async (opts, path) => {
    try { d = await fetchJSON(path || "/api/remotes", opts); } catch (e) { Kit.toast("✗ " + e.message, true); }
    render();
    if (opts) document.dispatchEvent(new Event("remotes-changed"));
  };
  let setupOpen = false, opener = null;
  const openSetup = async () => {
    setupOpen = true;
    render();
    await RemoteSetup.open(setupHost, () => { setupOpen = false; load().then(() => opener && opener.isConnected && opener.focus()); });
  };
  document.addEventListener("secret-changed", () => card.isConnected && load());
  document.addEventListener("remotes-changed", () => card.isConnected && setupOpen && load());
  const json = (method, data) => ({ method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(data) });
  const kinds = [
    { kind: "store", title: "Store", what: "Backups of chats and logs, encrypted here first, plus gates, verdicts and runs.", token: "Store token" },
    { kind: "planner", title: "Planner", what: "Agent session totals: tokens, cost and checks.", token: "Sync token (hsu_… from the planner's Settings)" },
  ];
  const render = () => {
    setup.replaceChildren();
    inRepo.hidden = body.hidden = setupOpen;
    if (!setupOpen) {
      const none = !d.store && !d.planner;
      const go = Kit.button("open", "", () => { opener = go; openSetup(); }, "Set up remotes");
      if (none) {
        go.classList.remove("secondary");
        const call = el("div", "remote-callout");
        const t = el("p", "");
        say(t, "Nothing is set up yet. The guided setup takes you from your secret to a first send to your store, and to a planner if you use one, checking each step as you go.", "info");
        call.append(t, go);
        setup.appendChild(call);
      } else setup.appendChild(go);
    }
    inRepo.replaceChildren();
    if (d.inRepo) {
      const w = el("p", "");
      say(w, "harness.json in this project has a store or planner address, which anyone who reads the repo sees. Move it here, then delete those blocks from harness.json.", "warn");
      inRepo.appendChild(w);
      inRepo.appendChild(Kit.button("save", "remotes", () => load({ method: "POST" }, "/api/remotes/import"), "Move to this computer"));
    }
    body.replaceChildren();
    for (const k of kinds) body.appendChild(remoteForm(k, d[k.kind]));
    if (d.file) body.appendChild(el("p", "hint remotes-file", "Kept in " + d.file + ". Exported HARNESS_* variables still win over it."));
  };
  const remoteForm = (k, r) => {
    const box = el("fieldset", "remote");
    box.appendChild(el("legend", "", k.title));
    box.appendChild(el("p", "hint", k.what));
    const status = el("p", "remote-status", "");
    status.setAttribute("aria-live", "polite");
    say(status, !r ? "Not set." : (r.source === "harness.json" ? "From harness.json (visible in the repo) · " : r.source === "exported" ? "Exported in this terminal (HARNESS_STORE_URL; Save would keep it) · " : "On this computer · ")
      + r.url + " as " + r.project + " · token " + (!r.token ? "missing" : r.tokenFrom === "secret" ? "from your secret" + (r.secretFile ? " (" + r.secretFile + ")" : "") : r.tokenFrom === "exported" ? "exported in the terminal" : "saved") + (r.bypass ? " · bypass saved" : ""),
      !r ? "" : r.source === "harness.json" || !r.token ? "warn" : "info");
    // fields start empty: what is saved shows in the status line above, and an empty field keeps it
    const input = (label, type, ph) => {
      const i = el("input", "hif-input");
      i.type = type;
      if (ph) i.placeholder = ph;
      i.autocomplete = type === "password" ? "new-password" : "off";
      i.spellcheck = false;
      return [i, field(label, i)];
    };
    const [url, fu] = input("Address", "url", r ? "leave empty to keep" : "https://…");
    const [proj, fp] = input("Project name there", "text", r ? "leave empty to keep" : "e.g. work-laptop");
    const [tok, ft] = input(k.token, "password", r && r.tokenFrom === "secret" ? "from your secret · leave blank" : r && r.token ? "saved · leave blank to keep" : k.kind === "store" ? "leave blank: made from your secret" : "hsu_…");
    const [byp, fb] = input("Vercel bypass secret (only if protected)", "password", r && r.bypass ? "saved · leave blank to keep" : "optional");
    const save = Kit.button("save", k.kind, async () => {
      const bad = RemoteSetup.checkAddress(url.value, r) || RemoteSetup.checkProject(proj.value, r) || RemoteSetup.checkToken(k.kind, tok.value, k.kind === "planner" && !(r && r.token));
      if (bad) { say(status, "✗ " + bad); return; }
      await load(json("PUT", { kind: k.kind, url: url.value.trim(), project: proj.value.trim(), token: tok.value.trim(), bypass: byp.value.trim() }));
      Kit.toast("Saved " + k.title.toLowerCase());
    }, "Save");
    const test = Kit.button("test", k.kind, async () => {
      test.disabled = true;
      say(status, "Testing…");
      try { await fetchJSON("/api/remotes/test?kind=" + k.kind, { method: "POST" }); say(status, "✓ " + k.title + " answered and took the token."); }
      catch (e) { say(status, "✗ " + e.message.trim()); }
      test.disabled = false;
    }, "Test");
    test.disabled = !r || !r.token;
    const row = el("div", "vision-row");
    row.append(test);
    if (r && r.source === "local") row.appendChild(Kit.button("remove", k.kind, () => load({ method: "DELETE" }, "/api/remotes?kind=" + k.kind), "Remove"));
    let sched = null;
    if (k.kind === "store" && r) {
      sched = el("div", "remote-sched");
      const sl = r.sealed || {};
      const when = (t) => t ? new Date(t).toLocaleString() : "never";
      const line = el("p", "hint", "");
      say(line, !sl.on ? "Sessions go to the store in the clear until you make a secret."
        : sl.error ? "Last send failed: " + sl.error
        : "Sealed: " + (sl.seq ? "sent " + when(sl.at) + " · " + sl.sessions + " session(s)" : "not sent yet") + " · backup " + when(sl.backupAt),
        !sl.on ? "warn" : sl.error ? "err" : "info");
      line.setAttribute("aria-live", "polite");
      const every = el("select", "hif-select");
      for (const [v, t] of [["off", "Only when asked"], ["15m", "Every 15 minutes"], ["", "Every hour"], ["6h", "Every 6 hours"], ["24h", "Every 24 hours"]]) {
        const o = el("option", "", t); o.value = v; every.appendChild(o);
      }
      every.value = ["off", "15m", "", "6h", "24h"].includes(r.every || "") ? (r.every || "") : "";
      every.disabled = !sl.on;
      every.onchange = async () => {
        await load(json("PUT", { kind: "store", every: every.value }));
        Kit.toast(every.value === "off" ? "Sends only when asked" : "Sends " + every.options[every.selectedIndex].text.toLowerCase());
      };
      const sendNow = Kit.button("send", "store", async () => {
        sendNow.disabled = true;
        say(line, "Sending…");
        try {
          const o = await fetchJSON("/api/remotes/send", { method: "POST" });
          const e = [...new Set([o.sessionsError, o.backupError, o.plannerError].filter(Boolean))]; // the same cause fails both
          say(line, e.length ? "✗ " + e.join(" · ") : "✓ Sent " + o.sessions + " session(s) sealed" + (o.backup && o.backup.skipped ? "; backup unchanged" : "; backed up") + (o.planner !== undefined ? "; planner too" : ""));
        } catch (e) { say(line, "✗ " + e.message.trim()); }
        sendNow.disabled = false;
      }, "Send now");
      const readBack = Kit.button("history", "store", async () => {
        say(line, "Reading…");
        try {
          const o = await fetchJSON("/api/remotes/sessions");
          const t = o.summary.totals;
          say(line, "✓ Opened here: " + t.sessions + " session(s), " + (t.tokensIn + t.tokensOut).toLocaleString() + " tokens, $" + t.costUsd.toFixed(2) + ", checks " + t.evalsPassed + "/" + t.evals + " · made " + when(o.summary.made));
        } catch (e) { say(line, "✗ " + e.message.trim()); }
      }, "Read back");
      sendNow.disabled = readBack.disabled = !sl.on || !r.token;
      const row = el("div", "vision-row");
      every.setAttribute("aria-label", "How often to send to the store");
      row.append(every, sendNow, readBack);
      sched.append(line, row);
    }
    if (k.kind === "planner") {
      const send = Kit.button("send", "planner", async () => {
        send.disabled = true;
        say(status, "Sending…");
        try {
          const st = await fetchJSON("/api/planner", { method: "POST" });
          say(status, st.error ? "✗ " + st.error : st.sent ? "✓ Sent " + st.sent + " session(s)" + (st.sealed ? " sealed: the sessions key in the planner opens them." : ".") : "No agent sessions to send yet.");
        } catch (e) { say(status, "✗ " + e.message); }
        send.disabled = false;
      }, "Send sessions now");
      send.disabled = !r || !r.token;
      row.appendChild(send);
    }
    // the fields behind a disclosure once something is saved: the status line and actions lead
    const fields = el("div", "remote-fields");
    fields.append(fu, fp, ft, fb);
    const edit = el("details", "remote-edit");
    edit.open = !r;
    edit.appendChild(el("summary", "", r ? "Change address or tokens" : "Add by hand"));
    edit.append(fields, save);
    box.append(status, row, edit);
    if (sched) box.appendChild(sched);
    return box;
  };
  await load();
  return card;
}

// historyCard turns on the searchable history (a private Postgres in
// .harness/pg) and backs chats and logs up, encrypted, to the store.
async function historyCard() {
  const card = el("div", "harness-input-form");
  cardHead(card, "History and backups", "Search earlier chats here; back them up, encrypted, to the store.",
    "Every chat and log is kept in .harness. Turn the database on to search them and continue earlier chats from any chat panel; it runs a private Postgres in .harness/pg that answers only on this machine. Backups are compressed and encrypted here before they go to the store, with a key made from your secret that never leaves this computer.");
  const status = el("p", "hint", "");
  status.setAttribute("aria-live", "polite");
  const toggle = el("button", "btn", "");
  toggle.type = "button";
  const backup = Kit.button("save", "backup", null, "Back up now");
  const restoreList = el("ul", "chat-earlier-list");
  let st = {};
  const show = () => {
    say(status, !st.postgres ? "No Postgres found: install it (brew install postgresql) to turn the database on. Search still works from the files."
      : st.running ? "On · " + st.chats + " chats, " + st.events + " events · " + st.dir
      : st.error ? "✗ " + st.error : "Off · uses " + st.postgres,
      !st.postgres ? "info" : st.running ? "ok" : st.error ? "err" : "");
    toggle.textContent = st.running ? "Turn off" : "Turn on";
    toggle.disabled = !st.postgres;
    backup.disabled = !st.store;
    backup.title = st.store ? "" : "Add a store with its token under Remotes below";
  };
  const load = async () => { try { st = await fetchJSON("/api/history"); } catch (e) { st = { error: e.message }; } show(); };
  toggle.onclick = async () => {
    toggle.disabled = true;
    say(status, st.running ? "Stopping…" : "Starting the database…");
    try { st = await fetchJSON("/api/history", { method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ enabled: !st.running }) }); } catch (e) { st.error = e.message; }
    show();
  };
  backup.onclick = async () => {
    backup.disabled = true;
    say(status, "Sealing and sending…");
    try {
      const d = await fetchJSON("/api/history/backup", { method: "POST" });
      Kit.toast("Backed up " + d.chats + " chats and " + d.events + " events (" + Math.ceil(d.bytes / 1024) + " KB, encrypted)");
      await load();
      say(status, status.textContent + " · key: " + st.key);
      await listBackups();
    } catch (e) { say(status, "✗ " + e.message); backup.disabled = false; }
  };
  async function listBackups() {
    if (!st.store) return;
    let list = [];
    try { list = await fetchJSON("/api/history/backups"); } catch (e) { const li = el("li", ""); say(li, "✗ " + e.message); restoreList.replaceChildren(li); return; }
    restoreList.replaceChildren(...(list.length ? list.slice(0, 8).map((b) => {
      const li = el("li", "vision-row");
      li.appendChild(el("span", "hint", new Date(b.at).toLocaleString() + " · " + Math.ceil(b.size / 1024) + " KB"));
      li.appendChild(Kit.button("reset", "this backup", async () => {
        try { const d = await fetchJSON("/api/history/restore", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ id: b.id }) }); Kit.toast("Restored: " + d.chats_added + " chats added, " + d.events + " events"); await load(); }
        catch (e) { say(status, "✗ " + e.message); }
      }, "Restore"));
      return li;
    }) : [el("li", "hint", "No backups in the store yet.")]));
  }
  const row = el("div", "vision-row");
  row.append(toggle, backup);
  card.append(row, status, restoreList);
  await load();
  await listBackups();
  return card;
}

// visionCard chooses the model that looks at each explainer figure (the
// image check). Off until a model is chosen; it uses that provider's key.
async function visionCard() {
  const card = el("div", "harness-input-form");
  cardHead(card, "Check figures with a model that can see", "A vision model looks at each explainer figure and flags what is wrong.",
    "After an explainer compiles, each figure is photographed in a headless browser and shown to this model with its caption: what is missing, hidden, cut off or wrong goes back to the writer for one repair round. It costs one call per figure (at most 4). Leave the model empty to turn it off.");
  let v = { provider: "", model: "", browser: "" };
  try { v = await fetchJSON("/api/llm/vision"); } catch (e) { /* shown as off */ }
  const ok = (state.available || []).filter((p) => p.ok);
  const prov = el("select", "hif-select");
  prov.setAttribute("aria-label", "Vision provider");
  for (const p of ok) { const o = el("option", "", p.label || p.provider); o.value = p.provider; prov.appendChild(o); }
  if (v.provider) prov.value = v.provider;
  const model = el("input", "hif-input");
  model.setAttribute("aria-label", "Vision model");
  model.placeholder = "e.g. a vision-language (VL) model";
  model.value = v.model || "";
  const list = el("datalist", "");
  list.id = "vision-models";
  model.setAttribute("list", list.id);
  const fill = () => {
    list.innerHTML = "";
    const p = ok.find((x) => x.provider === prov.value);
    // models whose names say they see come first
    const ms = ((p && p.models) || []).slice().sort((a, b) => (/vl|vision|vlm/i.test(b) ? 1 : 0) - (/vl|vision|vlm/i.test(a) ? 1 : 0));
    for (const m of ms.slice(0, 80)) { const o = el("option", ""); o.value = m; list.appendChild(o); }
  };
  prov.onchange = fill;
  fill();
  const status = el("p", "hint", "");
  status.setAttribute("aria-live", "polite");
  const show = (d) => {
    say(status, !d.model ? "Off." : "On: " + d.model + (d.browser ? " · pictures with " + d.browser : " · no Chrome, Edge or Chromium found, so figures are not checked"),
      !d.model ? "" : d.browser ? "ok" : "warn");
  };
  show(v);
  const save = Kit.button("save", "vision model", async () => {
    try {
      const d = await fetchJSON("/api/llm/vision", { method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ provider: prov.value, model: model.value.trim() }) });
      show(d);
      Kit.toast(d.model ? "Figures are checked by " + d.model : "Image check off");
    } catch (e) { say(status, "✗ " + e.message); }
  }, "Save");
  const row = el("div", "vision-row");
  if (ok.length) row.appendChild(prov);
  row.append(model, list, save);
  if (!ok.length && !v.model) { const n = el("p", "hint"); say(n, "Add a working provider key first, then choose the model here.", "info"); card.appendChild(n); return card; }
  card.append(row, status);
  return card;
}

// cardHead puts a settings card's title, a one-line summary and, behind an info button at the
// card's top-right edge, the longer explainer.
function cardHead(card, title, summary, detail) {
  const head = el("div", "card-head");
  head.appendChild(el("div", "hif-form-title", title));
  if (detail) head.appendChild(infoTip(title, detail));
  card.appendChild(head);
  if (summary) card.appendChild(el("p", "card-sum", summary));
}

let tipSeq = 0;
// infoTip is an info button whose tooltip shows on hover, on keyboard focus and, for touch, on tap.
function infoTip(subject, text) {
  const wrap = el("span", "info-tip");
  const b = el("button", "info-btn", "");
  b.type = "button";
  b.setAttribute("aria-label", "About " + subject);
  b.setAttribute("aria-expanded", "false");
  b.appendChild(Kit.icon("info"));
  const tip = el("span", "tip", text);
  tip.id = "tip-" + (++tipSeq);
  tip.setAttribute("role", "tooltip");
  b.setAttribute("aria-describedby", tip.id);
  const set = (open) => { wrap.classList.toggle("open", open); b.setAttribute("aria-expanded", String(open)); };
  b.onclick = () => set(!wrap.classList.contains("open"));
  b.addEventListener("keydown", (e) => { if (e.key === "Escape") set(false); });
  b.addEventListener("blur", () => set(false));
  wrap.append(b, tip);
  return wrap;
}

// say writes a status line. A leading ✓ or ✗, as the callers write them, becomes a coloured icon:
// success, error; a line ending in … is work in progress. kind may also be "warn" or "info".
function say(node, text, kind) {
  text = String(text == null ? "" : text);
  if (!kind) kind = /^✓/.test(text) ? "ok" : /^✗/.test(text) ? "err" : /…$/.test(text) ? "busy" : "";
  text = text.replace(/^[✓✗]\s*/, "");
  node.classList.add("status");
  for (const k of ["ok", "err", "warn", "info", "busy"]) node.classList.toggle("status-" + k, k === kind);
  node.replaceChildren();
  if (!text) return;
  if (kind && kind !== "busy") node.appendChild(Kit.icon(kind));
  node.appendChild(el("span", "", text));
}

let fieldSeq = 0;
// labelFor is a <label> for input, which stays where it is (field() moves it into its own box)
function labelFor(label, input) {
  if (!input.id) input.id = "fld-" + (++fieldSeq);
  const l = el("label", "", label);
  l.htmlFor = input.id;
  return l;
}
function field(label, input) {
  const f = el("div", "field");
  const l = el("label", "", label);
  if (!input.id) input.id = "fld-" + (++fieldSeq);
  l.htmlFor = input.id;
  f.appendChild(l);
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
  // On a narrow screen the right panel is a drawer: its button opens and closes it, as do Escape
  // and a click outside it. Nothing is remembered, so it starts closed.
  const narrow = matchMedia("(max-width: 768px)");
  const inspector = document.getElementById("inspector-toggle");
  const side = document.getElementById("sidebar");
  const drawer = (open) => { ws.classList.toggle("sidebar-open", open); inspector.setAttribute("aria-expanded", String(open)); };
  const wide = inspector.onclick;
  inspector.onclick = (e) => { if (narrow.matches) drawer(!ws.classList.contains("sidebar-open")); else wide(e); };
  narrow.addEventListener("change", () => { drawer(false); inspector.setAttribute("aria-expanded", String(!ws.classList.contains("sidebar-collapsed"))); });
  if (narrow.matches) drawer(false);
  document.addEventListener("keydown", (e) => { if (e.key === "Escape" && ws.classList.contains("sidebar-open")) { drawer(false); inspector.focus(); } });
  document.addEventListener("click", (e) => {
    if (ws.classList.contains("sidebar-open") && e.target.closest(".term-menu-item")) { setTimeout(() => drawer(false)); return; } // the terminal opens over the page
    if (ws.classList.contains("sidebar-open") && !side.contains(e.target) && !inspector.contains(e.target) && !e.target.closest(".term-menu, .term-dock, dialog")) drawer(false);
  });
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
    if (i === parts.length - 1) b.disabled = true; // the last one is where you are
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
  // the folders of the working folder, one click (or @name) away
  const picker = folderPicker(el("input"), () => {}, { go: (p) => setWorkdir(p) });
  const row = el("div", "workdir-row");
  input.replaceWith(row);
  row.append(input, picker);
  input.addEventListener("keydown", (e) => { if (e.key === "@" && !input.value) { e.preventDefault(); picker.open("@"); } });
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
  // the Terminal button is a menu: web/terminal.js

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
  keepHeroes();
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