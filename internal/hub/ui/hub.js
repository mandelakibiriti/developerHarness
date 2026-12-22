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
  for (const [kind, label, ok] of [["start", "Start", t.can_start], ["stop", "Stop", t.can_stop]]) {
    if (!ok) continue;
    const b = el("button", label, "btn");
    b.type = "button";
    b.setAttribute("aria-label", label + " " + t.name);
    b.onclick = () => act(kind, t, b);
    box.append(b);
  }
  return box;
}

function toolRow(t) {
  const name = el("div");
  name.append(t.url && t.state === "running" ? link(t.url, t.name) : el("span", t.name));
  if (t.note) name.append(el("small", t.note));
  const status = el("span", undefined, "state " + t.state);
  status.append(el("span", undefined, "dot"), t.state === "unlaunchable" ? "found, can't launch" : t.state);
  const tr = row([name, t.role, status, memory(t.memory_mb),
    (t.models || []).join(", ") || "–", t.data || "–", actions(t)]);
  tr.children[3].className = "num";
  return tr;
}

function projectRow(p) {
  const url = "http://127.0.0.1:" + p.port;
  const state = p.running ? "running" : "stopped";
  return row([p.path, el("span", state, "state " + state), p.running ? link(url, url) : url]);
}

function render(d) {
  const tools = d.tools || [];
  const projects = d.projects || [];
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
