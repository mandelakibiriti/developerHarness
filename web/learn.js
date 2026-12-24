"use strict";
// Research and Learn tabs: the learning workflow for one knowledge domain.
// Everything from the server is inserted as text. Starter prompts are text the
// user copies into the agent of their choice; nothing here runs an agent.
(function () {
  const S = {
    craft: { root: "", domains: [] },
    hub: { tools: [], skills: [] },
    domain: localStorage.getItem("learn-domain") || "",
    topic: "",
    route: "public",
    kind: "concept",
  };

  const ROUTES = {
    public: ["Public sources", "Free models (NVIDIA free endpoints, OpenCode free models) through OpenResearch or DeerFlow. Public material only: the free endpoints log what you send."],
    private: ["Private material", "A local model (Ollama or Magnitude) so nothing leaves this Mac. Slower, and weaker on long documents."],
    synth: ["Synthesis and planning", "Claude on the notes you already have. Use it to turn sources into a learning path, not to find the sources."],
  };
  const KINDS = [
    { id: "concept", label: "An idea or concept", skill: "anatomy" },
    { id: "system", label: "How parts fit together (architecture)", skill: "seecode" },
    { id: "process", label: "A process, algorithm or state machine", skill: "seecode" },
    { id: "machine", label: "A physical machine or mechanism", skill: "teardown" },
    { id: "biology", label: "Biology or medicine", skill: "anima" },
    { id: "flow", label: "Queues, throughput or a pipeline", skill: "factory" },
  ];

  function n(tag, cls, text) {
    const x = document.createElement(tag);
    if (cls) x.className = cls;
    if (text !== undefined) x.textContent = text;
    return x;
  }
  function card(title, ...kids) {
    const c = n("section", "ov-card");
    const head = n("div", "ov-head");
    head.append(n("h2", "ov-title", title));
    c.append(head, ...kids);
    return c;
  }
  function copy(text, what) {
    return Kit.copy(text, what);
  }
  function promptBox(text, isCommand) {
    const box = n("div", "learn-prompt");
    const pre = n("pre", "install-log", text);
    pre.tabIndex = 0;
    const b = isCommand
      ? Kit.button("copy", "command", () => copy(text, "Command"))
      : Kit.button("copy", "prompt", () => copy(text, "Prompt"), "Copy prompt");
    box.append(pre, b);
    return box;
  }
  function msg(text) { const m = n("p", "hint", text); m.setAttribute("role", "status"); return m; }

  async function load() {
    const [craft, hubData] = await Promise.all([fetchJSON("/api/craft"), fetchJSON("/hub/api/hub").catch(() => null)]);
    S.craft = craft;
    if (hubData) { S.hub = hubData; hub.token = hubData.token || ""; }
    const names = S.craft.domains.map((d) => d.domain);
    if (!names.includes(S.domain)) S.domain = names[0] || "";
    const d = current();
    if (!d || !d.topics.some((t) => t.id === S.topic)) S.topic = d && d.topics[0] ? d.topics[0].id : "";
  }
  const current = () => S.craft.domains.find((d) => d.domain === S.domain);
  const currentTopic = () => (current() || { topics: [] }).topics.find((t) => t.id === S.topic);
  const skill = (id) => (S.hub.skills || []).find((s) => s.id === id);

  // ---- shared pieces ----

  function domainBar(redraw) {
    const bar = n("div", "learn-bar");
    const label = n("label", "level-label", "Domain ");
    const sel = n("select", "hif-select");
    sel.setAttribute("aria-label", "Domain");
    for (const d of S.craft.domains) {
      const o = n("option", "", d.title && d.title !== d.domain ? d.title + " (" + d.domain + ")" : d.domain);
      o.value = d.domain;
      sel.append(o);
    }
    if (!S.craft.domains.length) sel.append(n("option", "", "No domain yet"));
    sel.value = S.domain;
    sel.onchange = () => { S.domain = sel.value; localStorage.setItem("learn-domain", S.domain); S.topic = ""; redraw(true); };
    label.append(sel);

    const name = n("input", "hif-input");
    name.placeholder = "new domain, e.g. math";
    name.setAttribute("aria-label", "New domain name");
    const create = Kit.decorate(n("button", "btn secondary"), "generate", undefined, "Create domain");
    create.type = "button";
    const status = msg("");
    create.onclick = async () => {
      create.disabled = true;
      try {
        const r = await fetchJSON("/api/craft", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ domain: name.value, title: name.value }) });
        S.domain = r.id;
        localStorage.setItem("learn-domain", S.domain);
        await redraw(true);
      } catch (e) { status.textContent = "Could not create it: " + e.message; create.disabled = false; }
    };
    bar.append(label, name, create);
    return [bar, status];
  }

  function folderLine() {
    const d = current();
    const where = d ? d.path : "~/knowledge/<domain>";
    const cmd = "cd " + where + " && claude";
    const box = n("div", "learn-prompt");
    box.append(n("code", "install-cmd", cmd), Kit.button("copy", "folder command", () => copy(cmd, "Command")));
    return box;
  }

  function startSteps() {
    const dn = S.domain || "<domain>";
    const li = (t) => n("li", "", t);
    const ol = n("ol", "learn-steps");
    ol.append(
      li("Create the domain below. It makes " + (S.craft.root || "~/knowledge") + "/" + dn + " with a curriculum, agent rules and a publish script for Vercel."),
      li("Add a topic. Each topic is a folder for notes, sources and a build project."),
      li("Research (Research tab): pick a route, launch the tool, paste the brief. Save the result as notes.md and sources.json."),
      li("Explain (Learn tab): pick the kind of topic, install the skill if asked, paste the prompt. The result is one HTML page, explainer.html."),
      li("Build intuition: write a small program test first, so the idea has to work. Keep the raw test output."),
      li("Publish: make a private repo, import it as a Vercel project, add three lines to your main site. It goes live at /" + dn + "/."));
    return ol;
  }

  // ---- prompts ----

  function researchPrompt(d, t, route) {
    return [
      'Research "' + t.title + '" for the "' + d.domain + '" domain. I am learning it, so the aim is a clear path from beginner to confident.',
      "",
      "Route: " + ROUTES[route][1],
      "",
      "Work in " + d.path + "/topics/" + t.id + "/ and write two files:",
      "1. sources.json: a list of {title, url, publisher, date, kind, why_it_matters}. Only sources you actually opened. Prefer primary sources, textbooks and official documentation. Quote at most 15 words from any one.",
      "2. notes.md with these sections: What it is; Why it matters; Prerequisites; Core ideas (3 to 7); Common mistakes; One worked example; Check yourself (5 questions with answers); Further reading.",
      "",
      "Every factual claim cites a source from sources.json by title. Mark anything you could not source as UNSOURCED. Do not invent references.",
    ].join("\n");
  }

  function explainerPrompt(d, t, sk) {
    return [
      "Use the " + sk.id + " skill to make a single-file HTML explainer for \"" + t.title + "\" (domain: " + d.domain + ").",
      "Base it only on topics/" + t.id + "/notes.md and topics/" + t.id + "/sources.json. Save it as topics/" + t.id + "/explainer.html.",
      "",
      "Page rules:",
      "- Works offline, opened from a file or from /" + d.domain + "/topics/" + t.id + "/. Relative paths only, no network requests at runtime.",
      "- A meta tag in the head with domain, topic, level, the skill and model used, and today's date, and the same in a small footer.",
      "- Ends with the five check-yourself questions and the list of sources with links.",
      "- Keep every number on the page traceable to a source. Nothing from private notes that should not be public.",
      sk.id === "anima" ? "- This is a health topic: add a clear line that it is for education and is not medical advice." : "",
    ].filter((x) => x !== "").join("\n");
  }

  function buildPrompt(d, t) {
    return [
      'Help me build intuition for "' + t.title + '" by building a small program in topics/' + t.id + "/build/, test first.",
      "",
      "1. Propose three tiny projects that would make the core idea obvious. Wait for me to choose one.",
      "2. Write the failing test first and show me it failing. Commit it before the code.",
      "3. Write the least code that passes. Then refactor.",
      "4. Save the raw, unfiltered test output in build/evidence/ and write build/README.md: what it does, how to run it, and what it taught me about the idea.",
    ].join("\n");
  }

  // ---- Research tab ----

  async function showResearch(pane) {
    pane.replaceChildren(msg("Loading…"));
    try { await load(); } catch (e) { pane.replaceChildren(msg("Could not load: " + e.message)); return; }
    const redraw = async (reload) => { if (reload) await load(); draw(); };
    function draw() {
      const d = current();
      const parts = [];
      parts.push(card("How to start researching a domain", startSteps(), folderLine()));

      const [bar, barMsg] = domainBar(redraw);
      const topicIn = n("input", "hif-input");
      topicIn.placeholder = "topic, e.g. gradient descent";
      topicIn.setAttribute("aria-label", "New topic");
      const add = Kit.decorate(n("button", "btn secondary"), "generate", undefined, "Add topic");
      add.type = "button";
      add.disabled = !d;
      const topicMsg = msg("");
      add.onclick = async () => {
        add.disabled = true;
        try {
          const r = await fetchJSON("/api/craft/topic", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ domain: S.domain, title: topicIn.value }) });
          S.topic = r.id;
          await redraw(true);
        } catch (e) { topicMsg.textContent = "Could not add it: " + e.message; add.disabled = false; }
      };
      const row = n("div", "learn-bar");
      const ts = n("select", "hif-select");
      ts.setAttribute("aria-label", "Topic");
      for (const t of d ? d.topics : []) { const o = n("option", "", t.title); o.value = t.id; ts.append(o); }
      if (!d || !d.topics.length) ts.append(n("option", "", "No topic yet"));
      ts.value = S.topic;
      ts.onchange = () => { S.topic = ts.value; draw(); };
      row.append(ts, topicIn, add);
      parts.push(card("1. Domain and topic", bar, barMsg, row, topicMsg));

      const routes = n("div", "learn-routes");
      for (const [id, [label, why]] of Object.entries(ROUTES)) {
        const l = n("label", "learn-route");
        const r = n("input"); r.type = "radio"; r.name = "route"; r.value = id; r.checked = S.route === id;
        r.onchange = () => { S.route = id; draw(); };
        const t = n("span", "");
        t.append(n("strong", "", label), n("small", "hint", why));
        l.append(r, t);
        routes.append(l);
      }
      parts.push(card("2. Choose where the model runs", routes));

      const want = ["openresearch", "deer-flow", "hermes", "magnitude", "ollama"];
      const tools = n("div", "apps");
      const found = (S.hub.tools || []).filter((t) => want.includes(t.id));
      tools.append(...found.map(appRow));
      const have = new Set(found.map((t) => t.id));
      for (const t of (S.hub.recommended || []).filter((t) => want.includes(t.id) && !have.has(t.id))) tools.append(recommendedRow(t, true));
      if (!tools.children.length) tools.append(msg("No research tools found on this machine."));
      parts.push(card("3. Launch a research tool", tools));

      const t = currentTopic();
      parts.push(card("4. Paste the research brief", t ? promptBox(researchPrompt(d, t, S.route)) : msg("Add a topic first.")));
      pane.replaceChildren(...parts);
    }
    draw();
  }

  // ---- Learn tab ----

  async function showLearn(pane) {
    pane.replaceChildren(msg("Loading…"));
    try { await load(); } catch (e) { pane.replaceChildren(msg("Could not load: " + e.message)); return; }
    const redraw = async (reload) => { if (reload) await load(); draw(); };
    function draw() {
      const d = current();
      const parts = [];
      parts.push(card("How to turn research into learning", startSteps(), folderLine()));
      const [bar, barMsg] = domainBar(redraw);

      const table = n("table", "learn-table");
      const head = n("tr");
      for (const h of ["Topic", "Notes", "Sources", "Explainer", "Build"]) head.append(n("th", "", h));
      table.append(head);
      const mark = (ok) => n("td", ok ? "ok" : "", ok ? "yes" : "–");
      for (const t of d ? d.topics : []) {
        const tr = n("tr", t.id === S.topic ? "sel" : "");
        const c = n("td");
        const b = n("button", "graph-link", t.title);
        b.type = "button";
        b.onclick = () => { S.topic = t.id; draw(); };
        c.append(b);
        tr.append(c, mark(t.notes), n("td", "", String(t.sources)), mark(t.explainer), mark(t.build));
        table.append(tr);
      }
      const empty = !d ? msg("Create a domain first.") : !d.topics.length ? msg("No topics yet. Add one on the Research tab.") : table;
      parts.push(card("Your curriculum", bar, barMsg, empty));

      const t = currentTopic();
      if (d && t) {
        const kindSel = n("select", "hif-select");
        kindSel.setAttribute("aria-label", "Kind of topic");
        for (const k of KINDS) { const o = n("option", "", k.label + " → " + k.skill); o.value = k.id; kindSel.append(o); }
        kindSel.value = S.kind;
        kindSel.onchange = () => { S.kind = kindSel.value; draw(); };
        const sk = skill(KINDS.find((k) => k.id === S.kind).skill);
        const body = [n("p", "hint", "Topic: " + t.title), kindSel];
        if (!sk) body.push(msg("This skill is not in the catalog."));
        else if (sk.state === "missing") body.push(msg(sk.name + " is not installed yet. Copy its install command below, run it in a terminal, then reopen this tab."));
        else body.push(promptBox(explainerPrompt(d, t, sk)));
        parts.push(card("Explain it: make the HTML page", ...body));
        parts.push(card("Build intuition: a small project, test first", promptBox(buildPrompt(d, t))));
      }

      parts.push(publishCard(d));
      parts.push(skillsCard());
      pane.replaceChildren(...parts);
    }
    draw();
  }

  function publishCard(d) {
    const dn = d ? d.domain : "<domain>";
    const key = "vercel-host:" + dn;
    const host = n("input", "hif-input");
    host.placeholder = dn + ".vercel.app";
    host.value = localStorage.getItem(key) || "";
    host.setAttribute("aria-label", "Vercel production address for this domain");
    const out = n("div");
    const render = () => {
      localStorage.setItem(key, host.value);
      const h = (host.value.trim() || host.placeholder).replace(/^https?:\/\//, "").replace(/\/+$/, "");
      const redirect = '{ "source": "/' + dn + '", "destination": "/' + dn + '/", "permanent": false }';
      const rewrites = [
        '{ "source": "/' + dn + '/", "destination": "https://' + h + '/" }',
        '{ "source": "/' + dn + '/:path*", "destination": "https://' + h + '/:path*" }',
      ].join(",\n");
      out.replaceChildren(
        n("p", "hint", "1. In the domain folder, make the private repository:"),
        promptBox("git init -b main && git add -A && git commit -m \"start\"\ngh repo create " + dn + " --private --source . --push", true),
        n("p", "hint", "2. On vercel.com: Add New, Project, import the " + dn + " repository, Deploy. Its vercel.json runs publish.sh and serves only the landing page and finished explainers. Paste the production address Vercel shows into the box above."),
        n("p", "hint", "3. In the vercel.json of the project that serves your main domain, add the first line to redirects and the other two to rewrites, then push it:"),
        promptBox(redirect + "\n" + rewrites, true),
        n("p", "hint", "Every push to the " + dn + " repository redeploys it. Run sh publish.sh in the folder to see exactly what will be public."));
    };
    host.oninput = render;
    render();
    return card("Publish at /" + dn + "/", host, out);
  }

  function skillsCard() {
    const list = n("div", "apps");
    for (const s of S.hub.skills || []) {
      const row = n("div", "app-row");
      row.append(n("span", "status-dot " + (s.state === "missing" ? "idle" : "ok")));
      const text = n("div", "app-text");
      const name = n("span", "tool-name", s.name);
      text.append(name, n("span", "hint", s.role), n("span", "hint", s.caveat || ""));
      row.append(text);
      const act = n("div", "app-actions");
      if (s.source) {
        const a = n("a", "hint", "source");
        a.href = s.source; a.target = "_blank"; a.rel = "noopener noreferrer";
        act.append(a);
      }
      if (s.state === "missing" && s.install_cmd) act.append(copyCommand(s));
      else if (s.state === "missing") act.append(n("span", "hint", s.install_blocked || "not installable here"));
      else act.append(n("span", "hint", "installed"));
      row.append(act);
      const upd = updateLine(s, s.state === "missing"); // installed: the update command; not yet: just the tag
      if (upd) row.append(upd);
      list.append(row);
    }
    if (!list.children.length) list.append(msg("No skills in the catalog."));
    const names = { "claude-code": "Claude Code", codex: "Codex", opencode: "OpenCode", "gemini-cli": "Gemini CLI",
      goose: "Goose", cursor: "Cursor", "hermes-agent": "Hermes" };
    const agents = (S.hub.skill_agents || ["claude-code"]).map((a) => names[a] || a);
    return card("Explainer skills",
      n("p", "hint", "Each makes a page you can open offline. Copy a skill's install command and run it in a terminal: the skills CLI (pinned to 1.12.2, telemetry off) installs the skill at the exact commit that was reviewed. Then reopen this tab."),
      n("p", "hint", "The commands install for the coding agents on this machine: " + agents.join(", ") + ". Install another agent and reopen this tab, and the commands include it."),
      list);
  }

  window.Learn = { showResearch, showLearn };
})();
