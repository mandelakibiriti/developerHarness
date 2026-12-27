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
    kind: "concept",
    make: localStorage.getItem("explain-make") || "components", // components | html
  };

  const ROUTES = {
    public: ["Public sources", "Free models (NVIDIA free endpoints, OpenCode free models) through OpenResearch or DeerFlow. Public material only: the free endpoints log what you send."],
    private: ["Private material", "A local model (Ollama or Magnitude) so nothing leaves this Mac. Slower, and weaker on long documents."],
    synth: ["Synthesis and planning", "Claude on the notes you already have. Use it to turn sources into a learning path, not to find the sources."],
  };
  // Each kind names the skill and the main figure the page is built around.
  // agent: the skill builds and checks its figure with its own tools (npm,
  // Chrome, many rounds), so only an agent like Claude Code can run it; a chat
  // model gets the same kind of figure through Components. parts: what
  // Components mode draws for the kind (the server holds the rules).
  const KINDS = [
    { id: "concept", label: "An idea or concept", skill: "anatomy", agent: true, parts: "the idea as a working object (isometric), plus a line of its values", visual: "an isometric SVG figure that shows the idea as a physical object with labelled parts; if the idea has a formula, also plot it and let a slider change its parameters" },
    { id: "system", label: "How parts fit together (architecture)", skill: "seecode", parts: "architecture or data-flow, plus a sequence of one request", visual: "an architecture diagram in SVG: a box per part, arrows for data flow, a dot animated along each arrow, and a click on a part that shows what it does" },
    { id: "process", label: "A process, algorithm or state machine", skill: "seecode", parts: "process, flowchart, loop, state or sequence, stepped one at a time", visual: "a flowchart or state machine in SVG with Step and Reset buttons that walk through it, highlighting the current step and the values it changes" },
    { id: "machine", label: "A physical machine or mechanism", skill: "teardown", agent: true, parts: "the assembled object (isometric), its exploded view, and how the parts pass energy along", visual: "a cutaway of the mechanism in SVG with a slider that moves the parts, plus a button for an exploded view with every part labelled" },
    { id: "biology", label: "Biology or medicine", skill: "anima", parts: "the mechanism step by step, and the structure as a tree or isometric", visual: "a labelled anatomical or cellular SVG diagram with the mechanism animated one step at a time" },
    { id: "flow", label: "Queues, throughput or a pipeline", skill: "factory", agent: true, parts: "the stations as a data-flow, queue lengths as bars, throughput as a line", visual: "a pipeline of stations in SVG with items moving through queues, and sliders for arrival and service rates that change the queue lengths live" },
  ];
  // The theme every explainer uses, given word for word: light by default,
  // dark from the system, a choice from the page, the URL or the harness.
  const THEME = [
    "Theme, exactly like this (light and dark values of your choice):",
    ":root{color-scheme:light;--bg:#fff;--fg:#1a1a1a;--muted:#5f6368;--line:#d0d7de;--accent:#0b63ce}",
    ":root[data-theme=dark]{color-scheme:dark;--bg:#0d1117;--fg:#e6edf3;--muted:#9aa4af;--line:#30363d;--accent:#58a6ff}",
    "@media (prefers-color-scheme:dark){:root:not([data-theme=light]){color-scheme:dark;--bg:#0d1117;--fg:#e6edf3;--muted:#9aa4af;--line:#30363d;--accent:#58a6ff}}",
    "<script>(function(){var h=document.documentElement,m=location.hash.match(/theme=(dark|light)/),s=null;try{s=localStorage.getItem('theme')}catch(e){}if(m||s)h.dataset.theme=m?m[1]:s;addEventListener('message',function(e){var t=e.data&&e.data.harnessTheme;if(t==='dark'||t==='light')h.dataset.theme=t});window.toggleTheme=function(){var d=h.dataset.theme?h.dataset.theme==='dark':matchMedia('(prefers-color-scheme: dark)').matches;h.dataset.theme=d?'light':'dark';try{localStorage.setItem('theme',h.dataset.theme)}catch(e){}}})()</script>",
    "and a button that calls toggleTheme(). Never put dark colours under a bare :root inside the media query: that forces dark even when the reader picked light. Figures use the same variables (fill/stroke var(--fg), var(--accent)) so they switch too.",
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
  // runBox: an editable prompt, the model it runs on, Copy and Run. run(text,
  // status) does the work and returns a line to show when it is done.
  function runBox(text, runLabel, run) {
    const box = n("div", "prompt-card");
    const ta = n("textarea", "prompt-ta");
    ta.value = text;
    ta.spellcheck = false;
    ta.setAttribute("aria-label", "Prompt");
    const m = H.currentModel();
    const foot = n("div", "pc-foot");
    const chip = n("span", "hint mono", "model: " + (m.model || "none chosen"));
    chip.title = "Change it in the top bar";
    const status = msg("");
    const go = Kit.decorate(n("button", "btn"), "generate", undefined, runLabel);
    go.type = "button";
    go.disabled = !m.model;
    if (!run) { // agent only: copy it, or start the agent
      chip.textContent = "for Claude Code";
      foot.append(chip, n("span", "spacer"), Kit.button("copy", "prompt", () => copy(ta.value, "Prompt"), "Copy prompt"));
      box.append(ta, foot);
      return [box, status];
    }
    if (!m.model) status.textContent = "Choose a model in the top bar (Settings adds a key) to run it here.";
    go.onclick = async () => {
      go.disabled = true;
      const t0 = Date.now(), label = "Running on " + m.model + "… ";
      const tick = setInterval(() => (status.textContent = label + Math.round((Date.now() - t0) / 1000) + "s"), 1000);
      status.textContent = label + "0s";
      try { status.textContent = await run(ta.value, status); }
      catch (e) { status.textContent = "✗ " + e.message; }
      finally { clearInterval(tick); go.disabled = false; }
    };
    foot.append(chip, n("span", "spacer"), Kit.button("copy", "prompt", () => copy(ta.value, "Prompt"), "Copy prompt"), go);
    box.append(ta, foot);
    return [box, status];
  }

  const plural = (k, w) => k + " " + w + (k === 1 ? "" : "s");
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
    const d = current();
    if (!d) return [bar, status];
    const tools = manage("domain", d.title || d.domain, "/api/craft", { domain: d.domain }, { domain: d.domain }, async (changed, gone) => {
      if (gone) { S.domain = ""; S.topic = ""; localStorage.removeItem("learn-domain"); }
      await redraw(changed);
    });
    return [bar, tools, status];
  }

  // manage lets you retitle or remove the chosen domain or topic. Names
  // (folders) stay as they are, so published addresses keep working; Remove
  // moves the folder to the Trash after a second press that says so.
  function manage(what, label, path, body, query, done) {
    const row = n("div", "learn-manage");
    const edit = Kit.button("edit", what, () => {
      const input = n("input", "hif-input");
      input.value = label;
      input.maxLength = 80;
      input.setAttribute("aria-label", "New title for the " + what);
      const save = Kit.button("save", what, async () => {
        save.disabled = true;
        try {
          await fetchJSON(path, { method: "PATCH", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ ...body, title: input.value }) });
          Kit.toast("Renamed to " + input.value.trim());
          await done(true);
        } catch (e) { note.textContent = "Could not rename it: " + e.message; save.disabled = false; }
      });
      const cancel = Kit.button("back", what, () => done(false), "Cancel");
      input.addEventListener("keydown", (e) => { if (e.key === "Enter") save.click(); if (e.key === "Escape") cancel.click(); });
      row.replaceChildren(input, save, cancel, note);
      input.focus();
      input.select();
    }, "Rename");
    const remove = Kit.button("remove", what, async () => {
      if (!remove.dataset.armed) {
        remove.dataset.armed = "1";
        remove.classList.add("danger");
        Kit.decorate(remove, "remove", what, "Move “" + label + "” to the Trash?");
        setTimeout(() => { delete remove.dataset.armed; remove.classList.remove("danger"); Kit.decorate(remove, "remove", what); }, 5000);
        return;
      }
      remove.disabled = true;
      try {
        const r = await fetchJSON(path + "?" + new URLSearchParams(query), { method: "DELETE" });
        Kit.toast("Moved to the Trash: " + (r.trash || label));
        await done(true, true);
      } catch (e) { note.textContent = "Could not remove it: " + e.message; remove.disabled = false; }
    });
    const note = msg("");
    row.append(edit, remove, note);
    return row;
  }

  function folderLine(cli = "claude") {
    const d = current();
    const where = d ? d.path : "~/knowledge/<domain>";
    const cmd = "cd " + where + " && " + cli;
    const box = n("div", "learn-prompt");
    box.append(n("code", "install-cmd", cmd), Kit.button("copy", "folder command", () => copy(cmd, "Command")));
    return box;
  }

  // A row of numbered steps; done(i) ticks one, open(i) lets you click it.
  function steps(names, cur, done, open, value, pick) {
    const ol = n("ol", "stepper");
    names.forEach((name, i) => {
      const b = n("button", "step" + (i === cur ? " current" : done(i) ? " done" : ""));
      b.type = "button";
      b.disabled = !open(i);
      if (i === cur) b.setAttribute("aria-current", "step");
      b.append(n("span", "step-n", done(i) ? "✓" : String(i + 1)), n("span", "step-name", name), n("span", "hint", value(i) || ""));
      b.onclick = () => pick(i);
      const li = n("li"); li.append(b); ol.append(li);
    });
    return ol;
  }

  function stepNav(cur, last, go) {
    const row = n("div", "step-nav");
    if (cur > 0) { const b = n("button", "btn secondary", "← Back"); b.type = "button"; b.onclick = () => go(cur - 1); row.append(b); }
    if (cur < last) { const b = n("button", "btn", "Next →"); b.type = "button"; b.onclick = () => go(cur + 1); row.append(b); }
    return row;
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
      ...useSkills("research"),
    ].join("\n");
  }

  function explainerPrompt(d, t, sk) {
    const k = KINDS.find((x) => x.skill === sk.id && x.id === S.kind) || KINDS.find((x) => x.skill === sk.id) || KINDS[0];
    const notes = "topics/" + t.id + "/notes.md", save = "Save it as topics/" + t.id + "/explainer.html or, if that exists, as the next free explainer-2.html, explainer-3.html ...: never overwrite a page.";
    const tail = [
      ...useSkills("writing").slice(1).map((x) => "- " + x),
      "- A meta tag in the head with domain, topic, level, the skill and model used, and today's date, and the same in a small footer.",
      ...THEME.map((x) => "- " + x),
      "- Ends with the five check-yourself questions and the list of sources from topics/" + t.id + "/sources.json, with links. Every number traceable to a source.",
    ];
    // The skills that build and check their own figure get the skill's own way of working.
    if (sk.id === "anatomy") return [
      "Use the anatomy skill at Figure size to explain \"" + t.title + "\" (domain: " + d.domain + ") as a real, working object, from " + notes + " only. " + save,
      "",
      "1. In one sentence, name the physical object whose mechanism maps one to one onto the idea, and what each of its motions means.",
      "2. Write the truth model first: a pure module that computes the idea, with the numbers from the notes. Nothing on the page may compute anything else.",
      "3. Write the part list (40 to 80 parts) before any geometry.",
      "4. Drive the readout and every motion from the model. Frame it as a \"Fig 1\" card with a title, a hint and a live readout; add the controls the idea needs (step, run, reset, a slider per parameter).",
      "5. Around the figure, short sections: what you see, the formula, a worked example table computed by the model.",
      "6. Check it at 4× zoom in both themes and run the skill's audit until it reports nothing.",
      "",
      "Page rules:", ...tail,
    ].join("\n");
    if (sk.id === "teardown") return [
      "Use the teardown skill to build a teardown simulator of \"" + t.title + "\" (domain: " + d.domain + ") from " + notes + " only, as one offline page. " + save,
      "",
      "1. Name the real object and its subsystems, and the one degree of freedom that drives them all (crank angle, stroke, rotation…).",
      "2. A pure model computes every part's position and every number from that one value.",
      "3. A button per subsystem that opens its cutaway, live panels that read their numbers from the same model, an exploded view, and an auto tour.",
      "4. Screenshot it at rest, exploded, and at 390 px wide, and fix any part that leaves the camera frame or overlaps a label.",
      "",
      "Page rules:", ...tail,
    ].join("\n");
    if (sk.id === "factory") return [
      "Use the factory skill to build a live factory of \"" + t.title + "\" (domain: " + d.domain + ") from " + notes + " only, as one offline page. " + save,
      "Drive the stations, queues and throughput from a real queue model with the rates in the notes, with sliders for arrival and service rates, and say on the page what each station stands for in the idea.",
      "",
      "Page rules:", ...tail,
    ].join("\n");
    return [
      "Use the " + sk.id + " skill to make a single-file, visual HTML explainer for \"" + t.title + "\" (domain: " + d.domain + ").",
      "Base it only on topics/" + t.id + "/notes.md and topics/" + t.id + "/sources.json. Save it as topics/" + t.id + "/explainer.html or, if that exists, as the next free explainer-2.html, explainer-3.html ...: never overwrite a page.",
      "",
      "Show, then tell. The page is built around figures; the text is short and explains what the reader sees:",
      "- The main figure: " + k.visual + ".",
      "- At least three inline SVG figures in all, each in a <figure> with a one-line <figcaption>, and at least one the reader can change (slider, buttons or click) with plain JavaScript redrawing it.",
      "- No libraries and no network: hand-written SVG and JavaScript only.",
      "",
      "Page rules:",
      "- Works offline, opened from a file or from /" + d.domain + "/topics/" + t.id + "/. Relative paths only.",
      "- A meta tag in the head with domain, topic, level, the skill and model used, and today's date, and the same in a small footer.",
      ...THEME.map((x) => "- " + x),
      "- Ends with the five check-yourself questions and the list of sources with links.",
      "- Keep every number on the page traceable to a source. Nothing from private notes that should not be public.",
      sk.id === "anima" ? "- This is a health topic: add a clear line that it is for education and is not medical advice." : "",
      ...useSkills("writing").slice(1).map((x) => "- " + x),
    ].filter((x) => x !== "").join("\n");
  }

  function buildGoal(d, t) {
    return "A tiny, test-first program that makes \"" + t.title + "\" (" + d.domain + ") obvious by making it run. " +
      "One core module with its failing tests written first, the least code that passes, a command that runs the tests, " +
      "and a README saying what it shows about the idea. Small enough to finish in an afternoon.";
  }

  function buildPrompt(d, t) {
    return [
      'Help me build intuition for "' + t.title + '" by building a small program in topics/' + t.id + "/build/, test first.",
      "",
      "1. Propose three tiny projects that would make the core idea obvious. Wait for me to choose one.",
      "2. Write the failing test first and show me it failing. Commit it before the code.",
      "3. Write the least code that passes. Then refactor.",
      "4. Save the raw, unfiltered test output in build/evidence/ and write build/README.md: what it does, how to run it, and what it taught me about the idea.",
      ...useSkills("coding"),
    ].join("\n");
  }

  // ---- Research tab: a stepper, Domain -> Topic -> Research -> Learn ----

  // Research tools, each with where its model runs and how to hand it the brief.
  const TOOLS = [
    { id: "openresearch", route: "public", how: "Open it, start a new research task and paste the brief." },
    { id: "deer-flow", route: "public", how: "Open it, choose deep research, and paste the brief as the question." },
    { id: "hermes", route: "public", cli: "hermes", how: "Run hermes in the domain folder (command below) and paste the brief; it can also run it on a schedule." },
    { id: "magnitude", route: "private", how: "Pick a local model, open a chat in the domain folder and paste the brief." },
    { id: "ollama", route: "private", cli: "ollama run <model>", how: "Pull a model once (ollama pull <model>), run it in the domain folder and paste the brief." },
    { id: "claude", route: "synth", cli: "claude", how: "Run Claude Code in the domain folder (command below) and paste the brief." },
    { id: "opencode", route: "synth", cli: "opencode", how: "Run OpenCode in the domain folder (command below) and paste the brief." },
  ];
  const STEPS = ["Domain", "Topic", "Research", "Learn"];

  function firstStep() {
    const d = current(), t = currentTopic();
    return !d ? 0 : !t ? 1 : !t.notes ? 2 : 3;
  }

  function toolRow(id) {
    const t = (S.hub.tools || []).find((x) => x.id === id);
    if (t) return appRow(t);
    const r = (S.hub.recommended || []).find((x) => x.id === id);
    return r ? recommendedRow(r, true) : msg("Not in the hub catalog on this machine.");
  }

  async function showResearch(pane) {
    pane.replaceChildren(msg("Loading…"));
    try { await load(); } catch (e) { pane.replaceChildren(msg("Could not load: " + e.message)); return; }
    if (S.step === undefined) S.step = firstStep();
    S.tool = S.tool || TOOLS[0].id;
    const redraw = async (reload) => { // a new domain or topic moves you on to the next step
      const before = firstStep();
      if (reload) await load();
      if (firstStep() > before && S.step === before) S.step = firstStep();
      draw();
    };

    function stepper() {
      const d = current(), t = currentTopic();
      const value = [d && d.domain, t && t.title, t && (t.notes ? "notes ready" : S.tool), t && t.explainer ? "explainer ready" : ""];
      return steps(STEPS, S.step, (i) => i < firstStep(), (i) => i <= firstStep() || i <= S.step, (i) => value[i], (i) => { S.step = i; draw(); });
    }

    function nav(canNext) {
      const row = n("div", "step-nav");
      if (S.step > 0) { const b = n("button", "btn secondary", "← Back"); b.type = "button"; b.onclick = () => { S.step--; draw(); }; row.append(b); }
      if (S.step < 3) { const b = n("button", "btn", "Next →"); b.type = "button"; b.disabled = !canNext; b.onclick = () => { S.step++; draw(); }; row.append(b); }
      return row;
    }

    function topicControls() {
      const d = current();
      const row = n("div", "learn-bar");
      const ts = n("select", "hif-select");
      ts.setAttribute("aria-label", "Topic");
      for (const t of d ? d.topics : []) { const o = n("option", "", t.title); o.value = t.id; ts.append(o); }
      if (!d || !d.topics.length) ts.append(n("option", "", "No topic yet"));
      ts.value = S.topic;
      ts.onchange = () => { S.topic = ts.value; draw(); };
      const input = n("input", "hif-input");
      input.placeholder = "new topic, e.g. gradient descent";
      input.setAttribute("aria-label", "New topic");
      const add = Kit.decorate(n("button", "btn secondary"), "generate", undefined, "Add topic");
      add.type = "button";
      const status = msg("");
      add.onclick = async () => {
        add.disabled = true;
        try {
          const r = await fetchJSON("/api/craft/topic", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ domain: S.domain, title: input.value }) });
          S.topic = r.id;
          await redraw(true);
        } catch (e) { status.textContent = "Could not add it: " + e.message; add.disabled = false; }
      };
      row.append(ts, input, add);
      const t = currentTopic();
      if (!t) return [row, status];
      const tools = manage("topic", t.title, "/api/craft/topic", { domain: S.domain, topic: t.id }, { domain: S.domain, topic: t.id }, async (changed, gone) => {
        if (gone) S.topic = "";
        await redraw(changed);
      });
      return [row, tools, status];
    }

    function researchStep(d, t) {
      const tool = TOOLS.find((x) => x.id === S.tool);
      const tabs = n("div", "tool-switch");
      tabs.setAttribute("role", "group");
      tabs.setAttribute("aria-label", "Research tool");
      for (const x of TOOLS) {
        const hubT = (S.hub.tools || []).find((h) => h.id === x.id);
        const b = n("button", "tool-pill", hubT ? hubT.name : x.id);
        b.type = "button";
        b.setAttribute("aria-pressed", String(x.id === S.tool));
        if (!hubT) b.append(n("small", "", " · not installed"));
        b.onclick = () => { S.tool = x.id; draw(); if (hubT && hubT.state === "starting") watching = setTimeout(watchHub, 3000); };
        tabs.append(b);
      }
      const [label, why] = ROUTES[tool.route];
      const steps = n("ol", "learn-steps");
      for (const line of [tool.how, "Save what it writes as notes.md and sources.json in the topic folder.", "Come back here: the step turns done when notes.md is there."]) steps.append(n("li", "", line));
      const row = toolRow(tool.id);
      // Launch from here: watch the hub until the tool answers, so the row
      // turns from the loader into Launch ↗ without a reload
      row.addEventListener("click", (e) => { if (e.target.closest("button")) setTimeout(watchHub, 1500); });
      return [tabs, row, n("p", "hint", label + ": " + why), steps, ...(tool.cli ? [folderLine(tool.cli)] : []), promptBox(researchPrompt(d, t, tool.route)), skillGuide("research", t.title)];
    }

    function learnStep(t) {
      const go = n("button", "btn", "Open the Learn tab →");
      go.type = "button";
      go.onclick = () => document.querySelector('.tab[data-tab="learn"]')?.click();
      return [n("p", "", t.notes ? "Research for “" + t.title + "” is in: " + t.sources + " sources and notes.md." : "No notes.md for “" + t.title + "” yet. You can still go on, but the explainer is built from the notes."),
        n("p", "hint", "On the Learn tab you pick the kind of topic, and it gives you the prompt for the skill that turns the notes into an offline explainer page, then a small test-first project and publishing."), go];
    }

    function draw() {
      const d = current(), t = currentTopic();
      const panel = n("section", "ov-card step-panel");
      panel.setAttribute("aria-live", "polite");
      const head = (title, lead) => [n("h2", "ov-title", (S.step + 1) + ". " + title), n("p", "hint", lead)];
      if (S.step === 0) {
        panel.append(...head("Create or choose a domain", "A domain is one subject you are learning. It is a folder, " + (S.craft.root || "~/knowledge") + "/<domain>, with a curriculum, agent rules and a publish script."), ...domainBar(redraw), nav(!!d));
      } else if (S.step === 1) {
        panel.append(...head("Add a topic", "A topic is one idea inside " + (d ? d.domain : "the domain") + ". It gets a folder for notes, sources, an explainer and a build project."), ...topicControls(), nav(!!t));
      } else if (S.step === 2) {
        panel.append(...head("Research it with a tool", "Pick the tool to use. The brief below is written for it: copy it into the tool and it writes notes.md and sources.json."), ...(t ? researchStep(d, t) : [msg("Add a topic first.")]), nav(true));
      } else {
        panel.append(...head("Turn it into learning", "Next comes the Learn tab."), ...(t ? learnStep(t) : [msg("Add a topic first.")]), nav(false));
      }
      const intro = n("p", "hint", "Four steps from a subject to sourced notes you can learn from. Your place is kept as you switch tools.");
      pane.replaceChildren(intro, stepper(), panel);
    }
    // watchHub refreshes the hub's view while the chosen tool is starting,
    // and stops when it answers or this page is left.
    let watching = 0;
    async function watchHub() {
      clearTimeout(watching);
      if (!pane.isConnected || pane.hidden || S.step !== 2) return;
      try { S.hub = await fetchJSON("/hub/api/hub"); hub.token = S.hub.token || hub.token; } catch (e) { return; }
      draw();
      const t = (S.hub.tools || []).find((x) => x.id === S.tool);
      if (t && t.state === "starting") watching = setTimeout(watchHub, 3000);
    }
    draw();
    const chosen = (S.hub.tools || []).find((x) => x.id === S.tool);
    if (S.step === 2 && chosen && chosen.state === "starting") watching = setTimeout(watchHub, 3000);
  }

  // ---- Learn tab ----

  // A topic moves Research -> Explain -> Build -> Publish; each stage is one panel.
  const STAGES = [["Research", "notes · sources"], ["Explain", "explainer.html"], ["Build", "test first"], ["Publish", "vercel"]];
  const stageDone = (t) => [!!t.notes, !!t.explainer, !!t.build, false];
  const nextStage = (t) => Math.max(0, stageDone(t).indexOf(false));

  async function showLearn(pane) {
    pane.replaceChildren(msg("Loading…"));
    try { await load(); } catch (e) { pane.replaceChildren(msg("Could not load: " + e.message)); return; }
    const redraw = async (reload) => { if (reload) await load(); S.stage = undefined; draw(); };

    function curriculum(d) {
      const bar = domainBar(redraw);
      if (!d) return card("Your curriculum", ...bar, msg("Create a domain first, here or on the Research tab."));
      if (!d.topics.length) return card("Your curriculum", ...bar, msg("No topics yet. Add one on the Research tab."));
      const table = n("table", "learn-table");
      const head = n("tr");
      for (const h of ["Topic", "Notes", "Sources", "Explainer", "Build", "Progress"]) head.append(n("th", "", h));
      table.append(head);
      const mark = (ok) => n("td", ok ? "ok" : "", ok ? "✓" : "–");
      for (const t of d.topics) {
        const tr = n("tr", t.id === S.topic ? "sel" : "");
        const c = n("td"), b = n("button", "graph-link", t.title);
        b.type = "button";
        b.onclick = () => { S.topic = t.id; S.stage = undefined; draw(); };
        if (t.id === S.topic) b.setAttribute("aria-current", "true");
        c.append(b);
        tr.append(c, mark(t.notes), n("td", "", String(t.sources)), mark(t.explainer), mark(t.build), n("td", "num", stageDone(t).filter(Boolean).length + " / 3"));
        table.append(tr);
      }
      return card("Your curriculum", ...bar, table);
    }

    function stage(d, t, i) {
      const lead = (text) => n("p", "hint", text);
      if (i === 0) {
        const go = n("button", "btn", "Open the Research tab →");
        go.type = "button";
        go.onclick = () => document.querySelector('.tab[data-tab="research"]')?.click();
        return t.notes ? [lead(t.sources + " sources and notes.md are in topics/" + t.id + "/. The explainer is built only from these.")]
          : [lead("No notes.md yet. Research the topic first: the Research tab gives you the brief for the tool you pick."), go];
      }
      if (i === 1) {
        const kindSel = n("select", "hif-select");
        kindSel.setAttribute("aria-label", "Kind of topic");
        for (const k of KINDS) { const o = n("option", "", k.label + (S.make === "components" ? "" : " → " + k.skill + (k.agent ? " (Claude Code)" : ""))); o.value = k.id; kindSel.append(o); }
        kindSel.value = S.kind;
        kindSel.onchange = () => { S.kind = kindSel.value; draw(); };
        const k = KINDS.find((x) => x.id === S.kind), sk = skill(k.skill) || { id: k.skill, name: k.skill, state: "missing" };
        const preview = n("div");
        const show = (file) => {
          const files = t.explainers || [];
          if (!files.length) return preview.replaceChildren();
          file = files.includes(file) ? file : files[files.length - 1];
          const url = "/api/craft/page?domain=" + encodeURIComponent(d.domain) + "&topic=" + encodeURIComponent(t.id) + "&file=" + encodeURIComponent(file);
          const pick = n("select", "hif-select");
          pick.setAttribute("aria-label", "Explainer version");
          files.forEach((f, i) => { const o = n("option", "", "Version " + (i + 1) + " · " + f + (i === files.length - 1 ? " · newest" : "")); o.value = f; pick.append(o); });
          pick.value = file;
          pick.onchange = () => show(pick.value);
          const frame = n("iframe", "explainer-frame");
          frame.title = "Explainer for " + t.title;
          frame.setAttribute("sandbox", "allow-scripts"); // its own scripts only, no access to the harness
          frame.src = url + "#theme=" + (document.documentElement.dataset.theme || "light");
          const foot = n("div", "pc-foot");
          foot.append(pick, n("span", "spacer"), Kit.link("launch", "explainer", url, "Open in a new tab"));
          preview.replaceChildren(foot, frame,
            n("p", "hint", "Each run adds a version and never replaces one. Publishing ships every version; the reader opens the newest and lists the others."));
        };
        const explain = async (body) => {
          const r = await fetchJSON("/api/craft/explain", { method: "POST", headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ domain: d.domain, topic: t.id, ...body, ...H.currentModel() }) });
          t.explainer = true;
          const v = (f) => +((f.match(/-(\d+)\./) || [0, 1])[1]);
          t.explainers = [...new Set([...(t.explainers || []), r.file])].sort((a, b) => v(a) - v(b));
          show(r.file);
          const how = r.mode === "components" ? " · " + r.rubric.sections + " sections, " + r.rubric.diagrams + " diagrams, " + plural(r.rounds, "repair round") : "";
          return "✓ Wrote " + r.file + " (" + Math.round(r.bytes / 1024) + " KB" + how + "). Earlier pages are untouched.";
        };
        // How the page is made: components work with any model; free HTML is for an agent that runs the skill.
        const make = n("div", "seg");
        make.setAttribute("role", "radiogroup");
        make.setAttribute("aria-label", "How the page is made");
        for (const [id, label] of [["components", "Components · any model"], ["html", "Free HTML · Claude Code"]]) {
          const b = n("button", "seg-btn" + (S.make === id ? " on" : ""), label);
          b.type = "button";
          b.setAttribute("role", "radio");
          b.setAttribute("aria-checked", String(S.make === id));
          b.onclick = () => { S.make = id; localStorage.setItem("explain-make", id); draw(); };
          make.append(b);
        }
        if (S.make === "components") {
          const sc = skill("seecode") || { id: "seecode", name: "seecode", state: "missing" };
          const card = n("div", "prompt-card make-card");
          const m = H.currentModel();
          const status = msg(m.model ? "" : "Choose a model in the top bar (Settings adds a key) to run it here.");
          const go = Kit.decorate(n("button", "btn"), "generate", undefined, t.explainer ? "Run a new version" : "Run");
          go.type = "button";
          go.disabled = !m.model || sc.state === "missing";
          go.onclick = async () => {
            go.disabled = true;
            const t0 = Date.now(), label = "Writing on " + m.model + ", then drawing and repairing… ";
            const tick = setInterval(() => (status.textContent = label + Math.round((Date.now() - t0) / 1000) + "s"), 1000);
            status.textContent = label + "0s";
            try { status.textContent = await explain({ mode: "components", kind: k.id, level: H.state.level }); }
            catch (e) { status.textContent = "✗ " + e.message; }
            finally { clearInterval(tick); go.disabled = false; }
          };
          const flow = n("ol", "make-flow");
          for (const [b, sub] of [["Write", "the model, in OpenUI Lang"], ["Draw", "seecode renders each diagram"], ["Repair", "problems go back, up to 3 rounds"], ["Check", "sections, figures, quiz, sources"]]) {
            const li = n("li");
            li.append(n("b", "", b), n("small", "", sub));
            flow.append(li);
          }
          const foot = n("div", "pc-foot");
          foot.append(n("span", "hint mono", "model: " + (m.model || "none chosen")), n("span", "spacer"), go);
          card.append(n("p", "hint", "The model never writes HTML or SVG. It fills a page from fixed parts (prose, formulas, tables, diagrams, a quiz and the topic's sources), and the harness draws every diagram with the installed seecode skill, so any model gets the skill's figures."),
            n("p", "hint", "For this kind it draws " + k.parts + "."), flow, foot);
          const note = sc.state === "missing" ? [msg("Components mode draws with the seecode skill, which is not installed:"), skillRow(sc)] : [];
          show();
          return [lead("Pick the kind of topic, then Run makes the next version of the page. It appears below."), make, kindSel, card, status, ...note, preview, skillGuide("writing", t.title, k.id)];
        }
        // anatomy, teardown and factory build and check their figure with their own
        // tools: a chat model would hand-draw it blind, so only an agent runs those.
        const [box, status] = runBox(explainerPrompt(d, t, sk), t.explainer ? "Run a new version" : "Run", k.agent ? null : (text) => explain({ prompt: text }));
        const agentOnly = k.agent ? [msg("The " + sk.name + " skill builds its figure with its own tools (npm, Chrome, several rounds of checks), so a chat model cannot run it. Run it with Claude Code, or switch to Components to have any model draw " + k.parts + ".")] : [];
        show();
        // Run with an agent in the domain folder, where the skill is installed.
        const agentRow = n("div", "learn-bar");
        const agentStatus = msg("");
        const viaAgent = Kit.decorate(n("button", "btn secondary"), "launch", undefined, "Run with Claude Code");
        viaAgent.type = "button";
        viaAgent.disabled = sk.state === "missing";
        viaAgent.title = sk.state === "missing" ? "Install the " + sk.name + " skill first" : "Starts Claude Code in " + d.path + " with this prompt, in a Terminal";
        viaAgent.onclick = async () => {
          viaAgent.disabled = true;
          try {
            const text = box.querySelector("textarea").value;
            const r = await fetchJSON("/api/sessions", { method: "POST", headers: { "Content-Type": "application/json" },
              body: JSON.stringify({ action: "start", source: "claude", name: "explain " + t.id, task: text, dir: d.path }) });
            await fetchJSON("/api/sessions", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ action: "open", id: r.id }) }).catch(() => {});
            agentStatus.textContent = "✓ Claude Code is running in " + d.path + " (a Terminal opened; confirm the folder if it asks). When it says the page is saved, press Check for new pages.";
          } catch (e) { agentStatus.textContent = "✗ " + e.message; }
          viaAgent.disabled = false;
        };
        const recheck = Kit.decorate(n("button", "btn secondary"), "rescan", undefined, "Check for new pages");
        recheck.type = "button";
        recheck.onclick = async () => { await load(); draw(); }; // stay on Explain
        agentRow.append(viaAgent, recheck);
        const skillNote = sk.state === "missing"
          ? [msg("The " + sk.name + " skill is not installed. " + (k.agent ? "Install it to run it with Claude Code:" : "Only Run (the model in the top bar, without the skill) is available. Install it for the skill's own figures:")), skillRow(sk)]
          : [msg("Run with Claude Code uses the " + sk.name + " skill itself and makes the richest figures." + (k.agent ? "" : " Run uses the model in the top bar, without the skill; a page with no figure is not saved.") + " Or paste the prompt into your agent yourself:"), folderLine()];
        return [lead("Pick the kind of topic, then run the prompt. The page appears below."), make, kindSel, box, status, ...agentOnly, agentRow, agentStatus, preview, ...skillNote, skillGuide("writing", t.title, k.id)];
      }
      if (i === 2) {
        const build = d.path + "/topics/" + t.id + "/build";
        const [box, status] = runBox(buildGoal(d, t), "Start in Build", async (text) => {
          await H.setWorkdir(build);
          H.startBuild(text);
          return "✓ Moved to Architect, working in " + build;
        });
        return [lead("Run switches the working folder to " + build + " and hands this goal to Architect, which writes the brief. Then Map lays out the components, Explorer shows the files and Graph the relationships."),
          box, status, n("p", "hint", "Or build it with your agent, test first:"), folderLine(), promptBox(buildPrompt(d, t)), skillGuide("coding", t.title)];
      }
      return [publishBody(d), skillGuide("publish", t.title)];
    }

    function draw() {
      const d = current(), t = currentTopic();
      const parts = [n("p", "hint", "Turn research into a page and real intuition: explain it, build it test first, then publish. Copy each prompt into your agent in the domain folder.")];
      if (d && t) {
        if (S.stage === undefined) S.stage = nextStage(t);
        const done = stageDone(t);
        const panel = n("section", "ov-card step-panel");
        panel.setAttribute("aria-live", "polite");
        panel.append(n("h2", "ov-title", (S.stage + 1) + ". " + STAGES[S.stage][0] + " · " + t.title), ...stage(d, t, S.stage),
          stepNav(S.stage, 3, (i) => { S.stage = i; draw(); }));
        parts.push(steps(STAGES.map((x) => x[0]), S.stage, (i) => done[i], () => true, (i) => STAGES[i][1], (i) => { S.stage = i; draw(); }), panel);
      }
      parts.push(curriculum(d));
      const more = n("details", "ov-card");
      more.append(n("summary", "ov-title", "Explainer skills"), skillsList());
      parts.push(more);
      pane.replaceChildren(...parts);
    }
    draw();
  }

  // Publish: four steps from the domain folder to /<domain>/ on your site,
  // drawn as one small flow, each step with its one command.
  function publishBody(d) {
    const dn = d ? d.domain : "<domain>";
    const key = "vercel-host:" + dn;
    const cd = "cd " + (d ? d.path : "~/knowledge/" + dn) + "\n";
    const topicId = currentTopic() ? currentTopic().id : dn;
    const hostIn = n("input", "hif-input");
    hostIn.placeholder = dn + ".vercel.app";
    hostIn.value = localStorage.getItem(key) || "";
    hostIn.setAttribute("aria-label", "Vercel address of the " + dn + " project");
    const host = () => (hostIn.value.trim() || hostIn.placeholder).replace(/^https?:\/\//, "").replace(/\/+$/, "");
    const hasHost = () => !!hostIn.value.trim();
    const mapping = () => [
      '{ "source": "/' + dn + '", "destination": "/' + dn + '/", "permanent": false }',
      '{ "source": "/' + dn + '/", "destination": "https://' + host() + '/" }',
      '{ "source": "/' + dn + '/:path*", "destination": "https://' + host() + '/:path*" }',
    ].join("\n");

    const steps = [
      { title: "Private repo", where: "GitHub", done: !!(d && d.remote),
        text: d && d.remote ? "The folder is a private repository: " + d.remote + "." : "Make the folder a private repository. It holds everything: notes, sources, explainers and builds.",
        cmd: d && d.git ? (d.remote ? "" : cd + "gh repo create " + dn + " --private --source . --push") : cd + "git init -b main && git add -A && git commit -m \"start\"\ngh repo create " + dn + " --private --source . --push" },
      { title: "Push", where: "git", done: false,
        text: "Commit the topic and push. Only the explainer pages and the reader are public; notes, sources and builds stay in the private repo.",
        cmd: cd + "git add -A && git commit -m \"" + topicId + ": explainer\" && git push" },
      { title: "Host", where: "Vercel", done: hasHost(),
        text: hasHost() ? "Vercel builds the repo on every push to main." : "On vercel.com: Add New, Project, import the " + dn + " repository, Deploy. Its vercel.json runs publish.sh. Paste the address it shows:",
        input: true },
      { title: "Your site", where: "/" + dn + "/", done: false,
        text: "In the vercel.json of your main site, add the first line to redirects and the other two to rewrites, then push it. Do this once per domain.",
        cmd: () => mapping() },
    ];
    const box = n("div", "pub");
    const flow = n("ol", "pub-flow");
    flow.setAttribute("aria-label", "Publishing steps");
    const detail = n("div", "pub-steps");
    // Built once; draw() only updates marks, texts and the mapping, so the
    // address box keeps its focus while you type.
    const parts = steps.map((x, i) => {
      const sec = n("section", "pub-step");
      const h = n("h4", "");
      const p = n("p", "hint", "");
      sec.append(h, p);
      if (x.input) sec.append(hostIn);
      let cmd = null;
      if (typeof x.cmd === "string" && x.cmd) sec.append(promptBox(x.cmd, true));
      if (typeof x.cmd === "function") { cmd = n("div"); sec.append(cmd); }
      detail.append(sec);
      return { sec, h, p, cmd };
    });
    const draw = () => {
      localStorage.setItem(key, hostIn.value);
      steps[2].done = hasHost();
      steps[2].text = hasHost() ? "Vercel builds the repo on every push to main, at " + host() + "." : "On vercel.com: Add New, Project, import the " + dn + " repository, Deploy. Its vercel.json runs publish.sh. Paste the address it shows:";
      const next = steps.findIndex((x) => !x.done);
      flow.replaceChildren(...steps.map((x, i) => {
        const li = n("li", "pub-node" + (x.done ? " done" : i === next ? " next" : ""));
        li.append(n("span", "pub-dot", x.done ? "✓" : String(i + 1)), n("b", "", x.title), n("small", "", x.where));
        return li;
      }));
      steps.forEach((x, i) => {
        const el = parts[i];
        el.sec.className = "pub-step" + (x.done ? " done" : "");
        el.h.textContent = (i + 1) + ". " + x.title + (x.done ? " ✓" : "");
        el.p.textContent = x.text;
        if (el.cmd) el.cmd.replaceChildren(promptBox(x.cmd(), true));
      });
    };
    hostIn.oninput = draw;
    draw();

    // The reader: the same layout in every domain.
    const kitMsg = msg("");
    const kitBtn = Kit.decorate(n("button", "btn secondary"), "rescan", undefined, d && d.reader ? "Update the reader" : "Install the reader");
    kitBtn.type = "button";
    kitBtn.disabled = !d;
    kitBtn.onclick = async () => {
      kitBtn.disabled = true;
      try {
        const r = await fetchJSON("/api/craft/kit", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ domain: dn }) });
        kitMsg.textContent = "✓ Wrote " + r.files.join(", ") + ". Commit and push to publish it.";
      } catch (e) { kitMsg.textContent = "✗ " + e.message; }
      kitBtn.disabled = false;
    };
    const kit = n("div", "pub-kit");
    kit.append(n("h4", "", "The reader"),
      n("p", "hint", "Every domain is read through the same page: its contents in a collapsible left sidebar, the explainer in the middle, and a tutor chat on the right that knows the page being read. The contents come from this domain; the chat code is the same everywhere and shares its settings with the other books on your site."),
      kitBtn, kitMsg);
    box.append(n("p", "hint", "Publishing puts the domain at /" + dn + "/ on your main site: a private repo on GitHub, pushed, hosted by Vercel, and mapped to a path on your site."), flow, detail, kit);
    return box;
  }

  function skillRow(s) {
    const row = n("div", "app-row");
    row.append(n("span", "status-dot " + (s.state === "missing" ? "idle" : "ok")));
    const text = n("div", "app-text");
    text.append(n("span", "tool-name", s.name), n("span", "hint", s.role), n("span", "hint", s.caveat || ""));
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
    return row;
  }

  function skillsList() {
    const names = { "claude-code": "Claude Code", codex: "Codex", opencode: "OpenCode", "gemini-cli": "Gemini CLI",
      goose: "Goose", cursor: "Cursor", "hermes-agent": "Hermes" };
    const agents = (S.hub.skill_agents || ["claude-code"]).map((a) => names[a] || a);
    const list = n("div", "apps");
    list.append(...(S.hub.skills || []).map(skillRow));
    if (!list.children.length) list.append(msg("No skills in the catalog."));
    const box = n("div");
    box.append(n("p", "hint", "Each makes a page you can open offline. The skills CLI (pinned to 1.12.2, telemetry off) installs a skill at the commit that was reviewed, for the coding agents on this machine: " + agents.join(", ") + ". Then reopen this tab."), list);
    return box;
  }

  // ---- skills for the step: a short reviewed list, and where to find more ----
  // From agenticskills.io detail pages (repo, licence, install read there) and
  // SkillNet's CLI. Install commands use the same pinned skills CLI as the hub,
  // without telemetry; none is pinned to a reviewed commit, so read SKILL.md first.
  const CURATED = {
    research: [
      { name: "Deep Research", repo: "sanjay3290/ai-skills", skill: "deep-research", why: "multi-step web research that returns a cited report", note: "Apache-2.0. Runs Gemini Deep Research: needs a paid GEMINI_API_KEY (about $2 to $5 a run). Public material only." },
      { name: "Last 30 Days", repo: "mvanhorn/last30days-skill", plugin: "/plugin marketplace add mvanhorn/last30days-skill\n/plugin install last30days@last30days-skill", why: "what changed lately on a topic, across Reddit, X, YouTube, HN and the web, with sources", note: "MIT. A Claude Code plugin: paste both lines into Claude Code." },
    ],
    writing: [
      { name: "Doc Co-Authoring", repo: "anthropics/skills", skill: "doc-coauthoring", why: "specs, design docs and RFCs: gather context, refine, then test it on a reader", note: "Apache-2.0, by Anthropic." },
      { name: "Answer Me with HTML", repo: "QingYunA/answer-me-with-html", skill: "answer-me-with-html", why: "a one-page HTML explainer with diagrams, from a short Markdown draft", note: "No licence shown. Needs Node 20+; its CLI checks GitHub for updates once a day." },
    ],
    coding: [
      { name: "Test-Driven Development", repo: "obra/superpowers", skill: "test-driven-development", why: "red, green, refactor, and the anti-patterns to avoid", note: "MIT. Already there if the Superpowers plugin is installed." },
      { name: "Agent Skills (Addy Osmani)", repo: "addyosmani/agent-skills", plugin: "/plugin marketplace add addyosmani/agent-skills\n/plugin install agent-skills@addy-agent-skills", why: "25 engineering skills: spec, TDD, code review, debugging, security, performance", note: "MIT. A Claude Code plugin: paste both lines into Claude Code." },
    ],
  };
  const PURPOSE = { research: "research", writing: "writing and explaining", coding: "coding and testing", publish: "publishing" };
  // What Propose searches SkillNet for at each step, before the topic.
  const SEARCH = { research: "research report", writing: "explainer diagrams", coding: "test driven development", publish: "static site deploy" };

  // The skills checked and installed for a step: the step's agent prompt names them.
  const stepSkills = (purpose) => (S.hub.skills || []).filter((s) => s.purpose === purpose && s.state !== "missing");
  const useSkills = (purpose) => {
    const list = stepSkills(purpose);
    return list.length ? ["", "Also use these installed skills where they help: " + list.map((s) => s.id + " (" + s.role + ")").join("; ") + "."] : [];
  };

  function skillGuide(purpose, query) {
    const box = n("details", "skill-guide");
    box.append(n("summary", "", "Skills for " + PURPOSE[purpose]));
    const mine = (S.hub.skills || []).filter((s) => s.purpose === purpose);
    if (mine.length) {
      box.append(n("p", "hint", "Checked and added for this step" + (stepSkills(purpose).length ? "; the installed ones are named in this step's agent prompt:" : ":")));
      for (const s of mine) {
        const row = skillRow(s);
        if (s.state === "missing" && s.install_cmd && !s.install_blocked) row.querySelector(".app-actions").append(installButton(s));
        box.append(row);
      }
    }
    box.append(proposer(purpose, query));
    if ((CURATED[purpose] || []).length) box.append(n("p", "hint", "Reviewed by hand:"));
    for (const s of CURATED[purpose] || []) {
      const row = n("div", "app-row");
      const text = n("div", "app-text");
      const a = n("a", "tool-name", s.name);
      a.href = "https://github.com/" + s.repo; a.target = "_blank"; a.rel = "noopener noreferrer";
      text.append(a, n("span", "hint", s.why), n("span", "hint", s.note));
      const cmd = s.plugin || "env DISABLE_TELEMETRY=1 npx -y skills@1.12.2 add " + s.repo + " --skill " + s.skill + " -g -a " + (S.hub.skill_agents || ["claude-code"]).join(" ");
      const act = n("div", "app-actions");
      act.append(Kit.button("copy", "command", () => copy(cmd, "Command")));
      row.append(n("span", "status-dot idle"), text, act);
      box.append(row);
    }
    const more = n("p", "hint");
    const link = (href, text) => { const x = n("a", "", text); x.href = href; x.target = "_blank"; x.rel = "noopener noreferrer"; return x; };
    more.append("Or browse ", link("https://agenticskills.io/skills", "AgenticSkills"), " yourself, or search ", link("https://skillnet.openkg.cn/", "SkillNet"), " (OpenKG) from a terminal:");
    box.append(more,
      promptBox("pip install skillnet-ai\nskillnet search \"" + query.replace(/"/g, "") + " " + PURPOSE[purpose] + "\"\nskillnet download <the GitHub folder URL it lists>\nskillnet evaluate <the downloaded folder>", true),
      n("p", "hint", "A skill is instructions your agent follows. Neither catalogue audits each skill line by line: read its SKILL.md and scripts before installing, and pick one made for this step."));
    return box;
  }

  // ---- propose, check, install: skills for a step from the two catalogues ----

  const installButton = (tool) => Kit.button("install", tool.name, () => askInstall(tool)); // the hub's approval dialog: the exact command, then it runs

  function proposer(purpose, query) {
    const wrap = n("div", "scout");
    const q = n("input", "hif-input");
    q.type = "search";
    q.value = (query ? query + " " : "") + SEARCH[purpose];
    q.setAttribute("aria-label", "Words to search SkillNet for");
    const go = Kit.decorate(n("button", "btn"), "suggest", undefined, "Propose skills");
    go.type = "button";
    const status = msg(""), list = n("div", "apps");
    const bar = n("div", "learn-bar");
    bar.append(q, go);
    wrap.append(n("p", "hint", "Propose lists AgenticSkills' editor-ranked picks for this step and SkillNet's search for these words. SkillNet answers on plain HTTP, so the words are visible on the way: leave out anything private. Check reads a skill's files on GitHub at one commit, without running them."), bar, status, list);
    go.onclick = async () => {
      go.disabled = true;
      status.textContent = "Asking AgenticSkills and SkillNet…";
      try {
        const r = await fetchJSON("/hub/api/skills/propose?purpose=" + encodeURIComponent(purpose) + "&q=" + encodeURIComponent(q.value.trim()));
        list.replaceChildren(...r.candidates.slice(0, 24).map((c) => candidateRow(c, purpose)));
        status.textContent = (r.candidates.length ? r.candidates.length + " found." : "Nothing found.") + ((r.problems || []).length ? " " + r.problems.join(" · ") : "");
      } catch (e) { status.textContent = "✗ " + e.message; }
      go.disabled = false;
    };
    return wrap;
  }

  function candidateRow(c, purpose) {
    const row = n("div", "app-row scout-row");
    const text = n("div", "app-text");
    const a = n("a", "tool-name", c.name);
    a.href = c.page; a.target = "_blank"; a.rel = "noopener noreferrer";
    const review = c.review ? Object.entries(c.review).filter(([, v]) => v && v.level).map(([k, v]) => k.replace("_", " ") + " " + v.level.toLowerCase()).join(", ") : "";
    const by = [c.from === "agenticskills" ? "AgenticSkills" + (c.rank ? " · " + c.rank + "-rank" : "") : "SkillNet",
      c.author && "by " + c.author, c.stars && "★ " + c.stars, review && "its review: " + review].filter(Boolean).join(" · ");
    text.append(a, n("span", "hint", by), n("span", "hint", c.description || ""));
    const act = n("div", "app-actions");
    const report = n("div", "scout-report");
    const check = Kit.button("check", c.name, async () => {
      check.disabled = true;
      report.replaceChildren(msg("Reading it on GitHub…"));
      try { report.replaceChildren(...checkReport(await hubPost("skills/check", c), purpose)); }
      catch (e) { report.replaceChildren(msg("✗ " + e.message)); }
      check.disabled = false;
    });
    act.append(check);
    row.append(n("span", "status-dot idle"), text, act, report);
    return row;
  }

  function checkReport(r, purpose) {
    const verdict = { ok: "✓ Nothing to flag. Still read SKILL.md: it is what your agent will follow.",
      review: "Read the points below before you install it.", blocked: "✗ Not installed from here: " + ((r.findings.find((f) => f.level === "block") || {}).what || "") + "." }[r.verdict];
    const kb = (b) => (b < 1024 ? b + " B" : Math.round(b / 1024) + " KB");
    const src = n("a", "mono", r.repo + " @ " + r.sha.slice(0, 12));
    src.href = r.source; src.target = "_blank"; src.rel = "noopener noreferrer";
    const meta = n("p", "hint");
    meta.append(src, " · " + r.license + " · " + r.files.length + " files, " + kb(r.bytes) + " · ★ " + r.stars + " · installs as " + r.skill);
    const out = [n("p", "scout-verdict " + r.verdict, verdict), meta];
    if (r.findings.length) {
      const ul = n("ul", "scout-findings");
      for (const f of r.findings) {
        const li = n("li", f.level);
        li.append(n("b", "", { block: "✗ ", warn: "! ", info: "i " }[f.level] + f.what), f.file ? n("span", "mono", " " + f.file + (f.line ? ":" + f.line : "")) : "");
        if (f.text) li.append(n("code", "", f.text));
        ul.append(li);
      }
      out.push(ul);
    }
    const md = n("details");
    md.append(n("summary", "", "SKILL.md"), n("pre", "scout-md", r.skill_md));
    const files = n("details");
    files.append(n("summary", "", "Files"), n("pre", "scout-md", r.files.map((f) => f.path + "  " + kb(f.size) + (f.exec ? "  (executable)" : "")).join("\n")));
    out.push(md, files);
    if (r.verdict !== "blocked") {
      const status = msg("");
      const add = Kit.button("install", r.skill, async () => {
        add.disabled = true;
        try {
          const tool = await hubPost("skills/add", { repo: r.repo, sha: r.sha, skill: r.skill, name: r.skill, purpose });
          if (tool.state !== "missing") status.textContent = "✓ Already installed. It is now named in this step's prompt.";
          else if (tool.install_blocked) status.textContent = "Added, but it cannot be installed here: " + tool.install_blocked;
          else { status.textContent = "Added at " + r.sha.slice(0, 12) + ". Approve the command to install it; then reopen this tab."; askInstall(tool); }
        } catch (e) { status.textContent = "✗ " + e.message; }
        add.disabled = false;
      });
      const bar = n("div", "learn-bar");
      bar.append(add, n("span", "hint", "Installs exactly this commit, with the pinned skills CLI, telemetry off."));
      out.push(bar, status);
    }
    return out;
  }

  // openStage opens the Learn tab on one topic's stage, e.g. Publish after a build.
  function openStage(domain, topic, stage) {
    S.domain = domain; S.topic = topic; S.stage = stage;
    localStorage.setItem("learn-domain", domain);
    document.querySelector('.tab[data-tab="learn"]')?.click();
  }

  // keep previews in step with the harness theme
  new MutationObserver(() => document.querySelectorAll(".explainer-frame").forEach((f) => f.contentWindow?.postMessage({ harnessTheme: document.documentElement.dataset.theme }, "*")))
    .observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme"] });

  window.Learn = { showResearch, showLearn, openStage, skillGuide };
})();
