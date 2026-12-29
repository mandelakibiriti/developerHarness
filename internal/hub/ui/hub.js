"use strict";
// Everything from the server is inserted as text, never as HTML.
function el(tag, text, cls) {
  const n = document.createElement(tag);
  if (text !== undefined) n.textContent = text;
  if (cls) n.className = cls;
  return n;
}

function link(href, text) {
  const a = el("a", text);
  a.href = href;
  a.target = "_blank";
  a.rel = "noopener noreferrer";
  return a;
}

function row(cells) {
  const tr = el("tr");
  for (const c of cells) {
    const td = el("td");
    td.append(c);
    tr.append(td);
  }
  return tr;
}

function empty(text, span) {
  const tr = el("tr");
  const td = el("td", text);
  td.colSpan = span;
  tr.append(td);
  return tr;
}

function memory(mb) {
  if (!mb) return "–";
  return mb >= 1024 ? (mb / 1024).toFixed(1) + " GB" : mb + " MB";
}

let token = "";

async function act(kind, t, button) {
  button.disabled = true;
  showError("");
  try {
    const res = await fetch("api/" + kind, {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-Hub-Token": token },
      body: JSON.stringify({ id: t.id }),
    });
    if (!res.ok) throw new Error((await res.text()).trim() || "HTTP " + res.status);
  } catch (err) {
    showError((kind === "start" ? "Could not start " : "Could not stop ") + t.name + ": " + err.message);
  }
  button.disabled = false;
  document.activeElement.blur(); // a focused button would pause the refresh
  setTimeout(refresh, 1500); // the tool needs a moment to come up or go down
}

function actions(t) {
  const box = el("div", undefined, "actions");
  if (t.state === "running" && t.url) box.append(Kit.link("launch", t.name, t.open || t.url)); // open it, also when the hub started it
  if (t.state === "starting") box.append(Kit.loader(t.name, t.starting_for || 0, t.boot_secs));
  if (t.can_stop) box.append(Kit.button("stop", t.name, (ev) => act("stop", t, ev.currentTarget)));
  else if (t.can_start) box.append(Kit.button("launch", t.name, (ev) => act("start", t, ev.currentTarget)));
  return box;
}

function toolRow(t) {
  const name = el("div");
  name.append(t.url && t.state === "running" ? link(t.url, t.name) : el("span", t.name));
  if (t.note) name.append(el("small", t.note));
  const status = el("span", undefined, "state " + t.state);
  status.append(el("span", undefined, "dot"), t.state === "unlaunchable" ? "found, can't launch" : t.state);
  if (t.update) status.append(el("span", "update available", "tag"));
  const tr = row([name, t.role, status, memory(t.memory_mb),
    (t.models || []).join(", ") || "–", t.data || "–", actions(t)]);
  tr.children[3].className = "num";
  return tr;
}

// names maps an id to the tool's name, from the last /api/hub answer.
let names = {};

function when(iso) {
  const d = new Date(iso);
  return isNaN(d) || d.getFullYear() < 2000 ? "" : d.toLocaleString();
}

// lastCheck is the last update report: its jobs and reminders.
let lastCheck = {};

async function updateAction(kind, u, clear) {
  showError("");
  try {
    const res = await fetch("api/updates/" + kind, { method: "POST", headers: { "Content-Type": "application/json", "X-Hub-Token": token }, body: JSON.stringify({ id: u.id, clear: !!clear }) });
    if (!res.ok) throw new Error((await res.text()).trim() || "HTTP " + res.status);
    renderUpdates(await res.json());
    Kit.toast(kind === "apply" ? "Updating " + (names[u.id] || u.id) + " in the background" : "You'll be reminded when the harness next starts");
  } catch (err) { showError("Could not " + (kind === "apply" ? "update" : "set the reminder") + ": " + err.message); }
}

function updateRow(u) {
  const newer = !u.current && !u.info && u.latest && u.latest !== u.pinned;
  const job = (lastCheck.jobs || {})[u.id];
  const reminded = (lastCheck.remind || {})[u.id];
  const state = newer ? "update" : u.current ? "current" : u.info ? "pinned" : "unknown";
  const status = el("span", u.info ? "newer out, pinned in the harness" : newer ? "update available" + (u.behind ? " (" + u.behind + (u.behind === 1 ? " commit)" : " commits)") : "") : state, "state " + state);
  const cell = el("div");
  if (u.command) {
    cell.append(el("code", u.command, "cmd"));
    const box = el("div", undefined, "actions");
    if (job && job.state === "running") box.append(Kit.loader("Updating " + (names[u.id] || u.id), Math.round((Date.now() - new Date(job.started)) / 1000)));
    else if (newer && u.run && u.run.length) {
      box.append(Kit.button("updateNow", names[u.id] || u.id, () => updateAction("apply", u)));
      box.append(Kit.button("later", names[u.id] || u.id, () => updateAction("remind", u, false), reminded ? "Reminder set" : undefined));
    }
    box.append(Kit.button("copy", (names[u.id] || u.id) + " update command",
      () => Kit.copy(u.command, "Update command for " + (names[u.id] || u.id)), "Copy update command"));
    if (u.review) box.append(Kit.link("open", "changes", u.review, "Review changes"));
    cell.append(box);
  } else if (u.review && newer) {
    cell.append(Kit.link("open", "changes", u.review, "Review changes"));
  }
  if (u.note) cell.append(el("small", u.note));
  if (job && job.output) cell.append(el("pre", job.output, "update-out"));
  const name = u.id === "skills-cli" ? "skills CLI" : names[u.id] || u.id;
  return row([name, u.what, u.pinned || "–", u.latest || "–", status, cell]);
}

function renderUpdates(rep) {
  lastCheck = rep || {};
  clearTimeout(renderUpdates.t);
  if (Object.values(lastCheck.jobs || {}).some((j) => j.state === "running")) renderUpdates.t = setTimeout(loadUpdates, 1500);
  const list = (rep.updates || []).slice().sort((a, b) =>
    Number(!a.current && !a.info && !!a.latest && a.latest !== a.pinned) < Number(!b.current && !b.info && !!b.latest && b.latest !== b.pinned) ? 1 : -1);
  const checked = when(rep.checked_at);
  document.getElementById("updates-status").textContent = rep.running ? "Checking…" :
    checked ? "Last checked " + checked + ": " + (rep.available ? rep.available + " with a newer version." : "everything is current.") :
    "Not checked yet.";
  document.getElementById("updates").replaceChildren(
    ...(list.length ? list.map(updateRow) : [empty("Press Check for updates.", 6)]));
}

async function loadUpdates() {
  try {
    const res = await fetch("api/updates");
    if (res.ok) renderUpdates(await res.json());
  } catch (err) { /* the table keeps its last answer */ }
}

async function checkUpdates(button) {
  button.disabled = true;
  document.getElementById("updates-status").textContent = "Checking GitHub, npm, Homebrew and git checkouts…";
  showError("");
  try {
    const res = await fetch("api/updates", { method: "POST", headers: { "Content-Type": "application/json", "X-Hub-Token": token }, body: "{}" });
    if (!res.ok && res.status !== 409) throw new Error((await res.text()).trim() || "HTTP " + res.status);
    renderUpdates(await res.json());
  } catch (err) {
    showError("Could not check for updates: " + err.message);
  }
  button.disabled = false;
  refresh();
}

function projectRow(p) {
  const url = "http://127.0.0.1:" + p.port;
  const state = p.running ? "running" : "stopped";
  return row([p.path, el("span", state, "state " + state), p.running ? link(url, url) : url]);
}

function render(d) {
  const tools = d.tools || [];
  const projects = d.projects || [];
  names = {};
  for (const t of [...tools, ...(d.recommended || []), ...(d.skills || [])]) names[t.id] = t.name;
  const running = tools.filter(t => t.state === "running");
  const total = running.reduce((n, t) => n + (t.memory_mb || 0), 0);
  document.getElementById("summary").textContent =
    running.length + " of " + tools.length + " installed tools running, using about " + memory(total) +
    (d.hidden ? ". " + d.hidden + " known tools are not installed and are hidden." : "");
  document.getElementById("tools").replaceChildren(
    ...(tools.length ? tools.map(toolRow) : [empty("No agent tools found on this machine.", 7)]));
  document.getElementById("projects").replaceChildren(
    ...(projects.length ? projects.map(projectRow) : [empty("No projects yet. Run harness init in one.", 3)]));
}

function showError(msg) {
  const e = document.getElementById("error");
  e.textContent = msg || "";
  e.hidden = !msg;
}

let timer = 0;

async function refresh() {
  clearTimeout(timer);
  // don't rebuild a table out from under someone using a link in it
  if (!document.hidden && !document.activeElement.closest("table")) {
    try {
      const res = await fetch("api/hub");
      if (!res.ok) throw new Error("HTTP " + res.status);
      const d = await res.json();
      token = d.token || "";
      render(d);
      showError(d.error);
    } catch (err) {
      showError("The hub is not answering: " + err.message);
    }
  }
  timer = setTimeout(refresh, 5000);
}
refresh();
Kit.decorate(document.getElementById("check-updates"), "updates");
document.getElementById("check-updates").onclick = (ev) => checkUpdates(ev.currentTarget);
loadUpdates();
