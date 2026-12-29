"use strict";
// Research and Learn tabs: the learning workflow for one knowledge domain.
// Everything from the server is inserted as text. Research runs Claude Code or
// DeerFlow only when you press Start research; other tools get a prompt to copy.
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
    web: ["Web research by Claude", "Claude Code searches and reads the web itself. The prompt and the pages it reads go to Anthropic, so keep private material out."],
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

  // claudePicker chooses the model Claude Code runs on, for Research and
  // Learn alike. Sonnet is the default: it costs a fraction of Opus.
  const CLAUDE_MODELS = [["sonnet", "Sonnet · default, lower cost"], ["haiku", "Haiku · cheapest, simple pages"], ["opus", "Opus · most capable, most expensive"]];
  const claudeChoice = () => { const m = localStorage.getItem("claude-model"); return CLAUDE_MODELS.some((x) => x[0] === m) ? m : "sonnet"; };
  function claudePicker() {
    const label = n("label", "level-label", "Claude model ");
    const sel = n("select", "hif-select");
    sel.setAttribute("aria-label", "Claude Code model");
    for (const [id, text] of CLAUDE_MODELS) { const o = n("option", "", text); o.value = id; sel.append(o); }
    sel.value = claudeChoice();
    sel.onchange = () => localStorage.setItem("claude-model", sel.value);
    label.append(sel);
    return label;
  }

  // Autopilot: with it on, approving a gate runs the next step by itself on
  // the model in the top bar (notes -> explainer, explainer -> publish gate,
  // publish -> push). It is sent with each decision; off sends nothing.
  const autopilotOn = () => localStorage.getItem("autopilot") !== "off";
  function autoChoice(domain) {
    if (!autopilotOn()) return undefined;
    const m = H.currentModel();
    if (!m.model) return undefined;
    return { provider: m.provider || "", model: m.model, level: (H.state && H.state.level) || "", host: localStorage.getItem("vercel-host:" + domain) || "" };
  }
  function autopilotToggle(what) {
    const label = n("label", "auto-toggle");
    const box = n("input");
    box.type = "checkbox";
    box.checked = autopilotOn();
    box.onchange = () => { localStorage.setItem("autopilot", box.checked ? "on" : "off"); hint.textContent = text(); };
    const m = H.currentModel();
    const text = () => box.checked ? (m.model ? "Autopilot: then " + what + " on " + m.model + " by itself" : "Autopilot is on, but no model is chosen in the top bar") : "Autopilot off: you start the next step yourself";
    const hint = n("span", "", text());
    label.append(box, hint);
    return label;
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

  // researchPrompt follows the approved plan. writes: the tool saves files in
  // the topic folder (Claude Code); otherwise it replies with one report the
  // harness splits into notes.md and sources.json.
  function researchPrompt(d, t, route, plan, comment, writes) {
    const out = writes ? [
      "You are working in the topic folder " + d.path + "/topics/" + t.id + "/. Write two files there and nothing else:",
      "1. sources.json: a JSON list of {id, title, url, publisher, date, kind, why_it_matters}, ids s1, s2, ... Only sources you actually opened.",
      "2. notes.md with these sections: What it is; Why it matters; Prerequisites; Core ideas (3 to 7); Common mistakes; One worked example; Check yourself (5 questions with answers); Further reading.",
    ] : [
      "Reply with one markdown report and nothing before it:",
      "- The notes, with these sections as ## headings: What it is; Why it matters; Prerequisites; Core ideas (3 to 7); Common mistakes; One worked example; Check yourself (5 questions with answers); Further reading.",
      "- At the very end, one ```json block: the list of sources, each {id, title, url, publisher, date, kind, why_it_matters}, ids s1, s2, ... Only sources you actually opened.",
    ];
    return [
      'Research "' + t.title + '" for the "' + d.domain + '" domain. I am learning it, so the aim is a clear path from beginner to confident.',
      "",
      "Route: " + ROUTES[route][1],
      ...(plan ? ["", "Follow this approved plan (plan.md):", "", plan.trim()] : []),
      ...(comment ? ["", "The reviewer asked for these changes to the last notes; keep what they did not ask to change: " + comment] : []),
      "",
      ...out,
      "",
      "Prefer primary sources, textbooks and official documentation. Quote at most 15 words from any one. Every factual claim cites a source as [s1], [s2]. Mark anything you could not source as UNSOURCED. Do not invent references.",
      ...useSkills("research"),
    ].join("\n");
  }

  // figurePrompt: Claude Code draws only the main figure with the skill; the
  // model in the top bar then writes the page around it (Components), so the
  // costly model spends its tokens on the drawing alone.
  function figurePrompt(d, t, sk, k) {
    return [
      "Use the " + sk.id + " skill to draw only the main figure for \"" + t.title + "\" (domain: " + d.domain + "), from topics/" + t.id + "/notes.md and nothing else: " + k.visual + ".",
      "Save it as topics/" + t.id + "/figures/" + k.id + ".html: one standalone, offline HTML file (inline CSS and JS, no network), under 400 KB, with a <title> that names what it shows.",
      "Only the figure: its title, labels, a one-line hint and a live readout. No sections, prose, quiz or sources: another model writes the page around it and embeds this file.",
      "Every number shown comes from the notes' worked example. Run the skill's own checks once and fix what they find, then stop. Do not write explainer.html or change any other file.",
      "It is shown in a sandboxed frame inside a page with its own theme: follow the theme below so it matches in light and dark.",
      ...THEME.slice(1).map((x) => "- " + x),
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
  // Claude Code and DeerFlow run from here; the rest get the prompt to copy
  // and hand their report back through Import.
  const RUNS = { claude: "Claude Code runs headless in the topic folder: it may read and write files there and search and read the web, nothing else.", "deer-flow": "DeerFlow runs the research in a new thread through its API; its report becomes notes.md and sources.json." };
  const STEPS = ["Domain", "Topic", "Plan", "Research", "Review"];
  const gateOf = (t, g) => ((t && t.gates) || {})[g] || {};

  function firstStep() {
    const d = current(), t = currentTopic();
    if (!d) return 0;
    if (!t) return 1;
    if (gateOf(t, "plan").state !== "approved") return 2;
    if (!t.notes) return 3;
    return 4;
  }

  function toolRow(id) {
    const t = (S.hub.tools || []).find((x) => x.id === id);
    if (t) return appRow(t);
    const r = (S.hub.recommended || []).find((x) => x.id === id);
    return r ? recommendedRow(r, true) : msg("Not in the hub catalog on this machine.");
  }

  const q = (extra) => "?" + new URLSearchParams({ domain: S.domain, topic: S.topic, ...extra });
  const post = (url, body, method = "POST") => fetchJSON(url, { method, headers: { "Content-Type": "application/json" }, body: JSON.stringify({ domain: S.domain, topic: S.topic, ...body }) });
  const readDoc = (file) => fetchJSON("/api/craft/doc" + q({ file }));
  const saveDoc = (file, text) => post("/api/craft/doc", { file, text }, "PUT");
  const decide = (gate, state, comment) => post("/api/craft/gate", { gate, state, comment: comment || "" });
  const PLAN_PARTS = ["Goal", "Audience", "Questions to answer", "Sources wanted", "Out of scope", "Explainer"];

  // editor swaps a document for a textarea with Save and Cancel.
  function editor(file, text, done) {
    const ta = n("textarea", "hif-input learn-editor");
    ta.value = text;
    ta.rows = 18;
    ta.spellcheck = true;
    ta.setAttribute("aria-label", "Edit " + file);
    const status = msg("");
    const save = Kit.button("save", file, async () => {
      save.disabled = true;
      try { await saveDoc(file, ta.value); Kit.toast("Saved " + file); await done(true); }
      catch (e) { status.textContent = "Could not save it: " + e.message; save.disabled = false; }
    });
    const row = n("div", "step-nav");
    row.append(save, Kit.button("back", file, () => done(false), "Cancel"));
    setTimeout(() => ta.focus(), 0);
    return [ta, row, status];
  }

  async function showResearch(pane) {
    pane.replaceChildren(msg("Loading…"));
    try { await load(); } catch (e) { pane.replaceChildren(msg("Could not load: " + e.message)); return; }
    if (S.step === undefined || S.step > 4) S.step = firstStep();
    S.tool = S.tool || "claude";
    let watching = 0, ticking = 0;
    const redraw = async (reload) => { // a new domain or topic moves you on to the next step
      const before = firstStep();
      if (reload) await load();
      if (firstStep() > before && S.step === before) S.step = firstStep();
      draw();
    };

    function stepper() {
      const d = current(), t = currentTopic();
      const plan = gateOf(t, "plan").state, notes = gateOf(t, "notes").state;
      const value = [d && d.domain, t && t.title, t && (plan || (t.plan ? "draft" : "")), t && (t.notes ? t.sources + " sources" : ""), t && (notes || "")];
      const done = (i) => i < firstStep() || (i === 4 && notes === "approved");
      return Kit.ui.render("Pipeline", { steps: STEPS.map((label, i) => ({ label, value: value[i] || "", state: i === S.step ? "current" : done(i) ? "done" : i <= firstStep() ? "todo" : "blocked" })) },
        { pick: (i) => { if (i <= Math.max(firstStep(), S.step)) { S.step = i; draw(); } } });
    }

    function nav(canNext) {
      const row = n("div", "step-nav");
      if (S.step > 0) { const b = n("button", "btn secondary", "← Back"); b.type = "button"; b.onclick = () => { S.step--; draw(); }; row.append(b); }
      if (S.step < 4) { const b = n("button", "btn", "Next →"); b.type = "button"; b.disabled = !canNext; b.onclick = () => { S.step++; draw(); }; row.append(b); }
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

    // codeGraphRow links the topic to a graph built in the Graph tab: its
    // groups and the files most relevant to the topic then go into the
    // plan, the research and the explainer prompts.
    async function codeGraphRow() {
      const [ctx, sc] = await Promise.all([fetchJSON("/api/craft/context" + q()).catch(() => ({})), fetchJSON("/api/graph/scopes").catch(() => ({ scopes: [] }))]);
      const row = n("div", "code-graph-row");
      const sel = n("select");
      sel.setAttribute("aria-label", "Code graph this topic is grounded in");
      const none = n("option", "", "No code graph");
      none.value = "";
      sel.append(none, ...(sc.scopes || []).map((x) => { const o = n("option", "", (x.scope === "." ? "Whole project" : x.scope + "/") + " · " + x.files + " files"); o.value = x.slug; return o; }));
      if (ctx.linked && ![...sel.options].some((o) => o.value === ctx.slug)) {
        const o = n("option", "", ctx.scope + "/ in " + ctx.project + (ctx.exists ? "" : " (missing)"));
        o.value = ctx.slug;
        sel.append(o);
      }
      sel.value = ctx.linked ? ctx.slug : "";
      const hint = n("span", "hint", (sc.scopes || []).length ? "Grounds the plan, the research and the explainer in this code: they get its groups and the files most relevant to the topic, with file:line." : "Build a graph of a folder in the Graph tab to ground this topic in code.");
      sel.disabled = !(sc.scopes || []).length && !ctx.linked;
      sel.onchange = async () => {
        try { await post("/api/craft/context", { graph: sel.value }, "PUT"); Kit.toast(sel.value ? "Topic grounded in " + sel.options[sel.selectedIndex].text.split(" · ")[0] : "Code graph removed from the topic"); }
        catch (e) { Kit.toast("Could not link the graph: " + e.message, true); }
      };
      const lab = n("label", "code-graph-label", "Code graph");
      row.append(lab, sel, hint);
      return row;
    }

    // ---- 3. Plan: the model drafts plan.md, you edit or approve it ----
    async function planStep(d, t, box) {
      const graphRow = await codeGraphRow();
      const doc = await readDoc("plan.md");
      const g = gateOf(t, "plan");
      const status = msg("");
      const draft = async (comment, b) => {
        if (b) b.disabled = true;
        const m = H.currentModel(); // the model in the top bar, as Learn uses
        if (!m.model) { status.textContent = "Choose a model in the top bar first (Settings adds a key)."; if (b) b.disabled = false; return; }
        status.textContent = (comment ? "Redrafting the plan with your comment on " : "Drafting the plan on ") + m.model + "…";
        try { await post("/api/craft/plan", { comment: comment || "", provider: m.provider || "", model: m.model }); Kit.toast("Plan drafted"); await redraw(true); }
        catch (e) { status.textContent = "Could not draft it: " + e.message; if (b) b.disabled = false; }
      };
      if (!doc.exists || !doc.text.trim()) {
        const go = Kit.button("generate", "plan", (e) => draft("", e.currentTarget), "Draft the plan");
        go.classList.remove("secondary");
        box.replaceChildren(graphRow, Kit.ui.render("EmptyState", { title: "No plan yet", hint: "The model in the top bar drafts plan.md from the topic and your level: the questions to answer, the sources wanted and the kind of explainer. You then edit or approve it." }),
          n("div", "step-nav"), status);
        box.children[2].append(go);
        return;
      }
      const reader = Kit.ui.render("Reader", { title: "plan.md", crumb: d.domain + " / " + t.id, path: doc.path, tabs: [{ label: "Plan", kind: "markdown", content: doc.text }] });
      const checks = PLAN_PARTS.map((p) => ({ label: "A “" + p + "” section", ok: new RegExp("^#{1,3}\\s+" + p, "mi").test(doc.text) }));
      const review = Kit.ui.render("ReviewPanel", { title: "plan.md", state: g.state || "review", comment: g.state === "changes" ? g.comment || "" : "", checks }, {
        approve: async () => { try { await decide("plan", "approved"); Kit.toast("Plan approved"); S.step = 3; await redraw(true); } catch (e) { status.textContent = "Could not approve it: " + e.message; } },
        changes: (c) => draft(c),
        edit: () => box.replaceChildren(...editor("plan.md", doc.text, async (saved) => { if (saved) await decide("plan", "review", "edited by hand"); await redraw(saved); })),
      });
      const wrap = n("div", "learn-review");
      const side = n("div", "learn-review-side");
      side.append(review);
      wrap.append(reader, side);
      box.replaceChildren(graphRow, wrap, n("p", "hint", "Request changes redrafts the plan with your comment. Research starts once the plan is approved."), status);
    }

    // ---- 4. Research: pick the tool, edit the prompt, run it or import ----
    async function researchStep(d, t, box) {
      const [plan, job] = await Promise.all([readDoc("plan.md"), fetchJSON("/api/craft/research" + q()).catch(() => ({ state: "none" }))]);
      const notes = gateOf(t, "notes");
      const comment = notes.state === "changes" ? notes.comment : "";
      const tabs = n("div", "tool-switch");
      tabs.setAttribute("role", "group");
      tabs.setAttribute("aria-label", "Research tool");
      for (const x of [{ id: "claude" }, { id: "deer-flow" }, ...TOOLS.filter((x) => x.id !== "claude" && x.id !== "deer-flow")]) {
        const hubT = (S.hub.tools || []).find((h) => h.id === x.id);
        const b = n("button", "tool-pill", x.id === "claude" ? "Claude Code" : hubT ? hubT.name : x.id);
        b.type = "button";
        b.setAttribute("aria-pressed", String(x.id === S.tool));
        if (RUNS[x.id]) b.append(n("small", "", " · runs here"));
        b.onclick = () => { S.tool = x.id; draw(); };
        tabs.append(b);
      }
      const runsHere = !!RUNS[S.tool];
      const tool = S.tool === "claude" ? { route: "web", how: "" } : TOOLS.find((x) => x.id === S.tool) || { route: "synth", how: "" };
      const parts = [tabs];
      if (job.state === "running") {
        const secs = Math.round((Date.now() - new Date(job.started)) / 1000);
        const stop = Kit.button("stop", "research", async () => { await fetchJSON("/api/craft/research" + q(), { method: "DELETE" }); await redraw(true); });
        const log = n("pre", "install-log", job.log || "Waiting for the first output…");
        log.tabIndex = 0;
        parts.push(Kit.ui.render("Loader", { name: toolName(job.tool) + " is researching “" + t.title + "”", secs, usual: job.tool === "deer-flow" ? 600 : 420 }), n("div", "step-nav"), log);
        parts[parts.length - 2].append(stop);
        box.replaceChildren(...parts);
        clearTimeout(watching);
        watching = setTimeout(() => { if (pane.isConnected && !pane.hidden && S.step === 3) redraw(true); }, 3000);
        return;
      }
      if (job.state === "failed" || job.state === "stopped") parts.push(Kit.ui.render("Card", { eyebrow: "Last run · " + toolName(job.tool), title: job.state === "failed" ? "It did not finish" : "Stopped", lede: job.error || "Nothing was kept." }));
      if (job.state === "done") parts.push(msg("The last run finished: the notes are waiting for review."));
      const [label, why] = ROUTES[tool.route];
      parts.push(n("p", "hint", runsHere ? RUNS[S.tool] + " " + label + ": " + why : label + ": " + why + " " + tool.how + " Then paste its report under Import."));
      if (S.tool === "claude") { const row = n("div", "learn-bar"); row.append(claudePicker()); parts.push(row); }
      if (S.tool === "deer-flow") parts.push(await deerFlowAccess());
      else if (!runsHere) parts.push(toolRow(S.tool));
      if (comment) parts.push(n("p", "hint", "Your review comment is added to the prompt: " + comment));
      const status = msg("");
      const prompt = Kit.ui.render("PromptEditor", { label: "Research prompt", text: researchPrompt(d, t, tool.route, plan.text, comment, S.tool === "claude"), run: runsHere ? "Start research" : undefined }, {
        run: async (text) => {
          status.textContent = "";
          try { await post("/api/craft/research", { tool: S.tool, prompt: text, model: S.tool === "claude" ? claudeChoice() : "" }); Kit.toast("Research started"); await redraw(true); }
          catch (e) { status.textContent = "Could not start it: " + e.message; }
        },
      });
      parts.push(prompt, status, importBox(), skillGuide("research", t.title));
      box.replaceChildren(...parts);
      // a tool the hub is starting: refresh until it answers, so its row turns into Launch ↗
      const hubT = (S.hub.tools || []).find((x) => x.id === S.tool);
      const watch = () => {
        clearTimeout(watching);
        watching = setTimeout(async () => {
          if (!pane.isConnected || pane.hidden || S.step !== 3) return;
          try { S.hub = await fetchJSON("/hub/api/hub"); hub.token = S.hub.token || hub.token; } catch (e) { return; }
          draw();
        }, 3000);
      };
      if (hubT && hubT.state === "starting") watch();
      box.addEventListener("click", (e) => { if (e.target.closest(".app-row button, [data-launch]")) watch(); });
    }

    async function deerFlowAccess() {
      const c = await fetchJSON("/api/craft/deerflow").catch(() => ({ has_token: false }));
      const box = n("details", "learn-manage-box");
      box.open = !c.has_token;
      box.append(n("summary", "", c.has_token ? "DeerFlow is connected · " + c.base_url : "Connect DeerFlow first"));
      box.append(toolRow("deer-flow"));
      // Connect: sign in once; the harness makes a token with only the scopes research needs
      box.append(n("p", "hint", "Sign in with your DeerFlow account. The harness makes an access token that can only start and read research threads, then signs out. It keeps the token in this project's .harness folder, readable only by you; your password goes to DeerFlow and is not kept."));
      const email = n("input", "hif-input");
      email.type = "email";
      email.autocomplete = "username";
      email.placeholder = "DeerFlow email";
      email.setAttribute("aria-label", "DeerFlow email");
      const pass = n("input", "hif-input");
      pass.type = "password";
      pass.autocomplete = "current-password";
      pass.placeholder = "DeerFlow password";
      pass.setAttribute("aria-label", "DeerFlow password");
      const status = msg("");
      const connect = Kit.button("add", "DeerFlow", async () => {
        connect.disabled = true;
        status.textContent = "Signing in to DeerFlow…";
        try {
          const r = await fetchJSON("/api/craft/deerflow/connect", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ email: email.value, password: pass.value }) });
          pass.value = "";
          Kit.toast("DeerFlow connected" + (r.expires_at ? " · token valid until " + new Date(r.expires_at).toLocaleDateString() : ""));
          draw();
        } catch (e) { pass.value = ""; status.textContent = "Could not connect: " + e.message; connect.disabled = false; }
      }, c.has_token ? "Reconnect DeerFlow" : "Connect DeerFlow");
      pass.addEventListener("keydown", (e) => { if (e.key === "Enter") connect.click(); });
      const row = n("div", "learn-bar");
      row.append(email, pass, connect);
      // Or paste a token made by hand
      const more = n("details", "learn-sub");
      more.append(n("summary", "", "Or paste a token you made yourself"));
      const tok = n("input", "hif-input");
      tok.type = "password";
      tok.autocomplete = "off";
      tok.placeholder = "dfp_…";
      tok.setAttribute("aria-label", "DeerFlow access token");
      const save = Kit.button("save", "DeerFlow token", async () => {
        save.disabled = true;
        try { await fetchJSON("/api/craft/deerflow", { method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ token: tok.value }) }); tok.value = ""; Kit.toast("DeerFlow token saved"); draw(); }
        catch (e) { status.textContent = e.message; save.disabled = false; }
      });
      const trow = n("div", "learn-bar");
      trow.append(tok, save);
      more.append(n("p", "hint", "It needs the scopes threads:read, threads:write, runs:create and runs:read."), trow);
      box.append(row, status, more);
      return box;
    }

    function importBox() {
      const box = n("details", "learn-manage-box");
      box.append(n("summary", "", "Import a report from another tool"));
      const ta = n("textarea", "hif-input learn-editor");
      ta.rows = 8;
      ta.placeholder = "Paste the whole report. Its last ```json block becomes sources.json; without one, its links do.";
      ta.setAttribute("aria-label", "Report to import");
      const status = msg("");
      const go = Kit.button("save", "report", async () => {
        go.disabled = true;
        try { await post("/api/craft/research/import", { text: ta.value }); Kit.toast("Imported into notes.md and sources.json"); S.step = 4; await redraw(true); }
        catch (e) { status.textContent = "Could not import it: " + e.message; go.disabled = false; }
      }, "Import");
      const row = n("div", "step-nav");
      row.append(go);
      box.append(ta, row, status);
      return box;
    }

    // ---- 5. Review: checks, the notes and sources, a decision ----
    async function reviewStep(d, t, box) {
      if (!t.notes) { box.replaceChildren(Kit.ui.render("EmptyState", { title: "No notes to review yet", hint: "Run the research, or import a report, first." })); return; }
      const [notes, sources, checked] = await Promise.all([readDoc("notes.md"), readDoc("sources.json"), fetchJSON("/api/craft/check" + q()).catch((e) => ({ checks: [{ label: "Checks could not run", ok: false, detail: e.message }] }))]);
      const g = gateOf(t, "notes");
      const status = msg("");
      let list = [];
      try { list = JSON.parse(sources.text || "[]"); } catch (e) { /* the checks say so */ }
      const reader = Kit.ui.render("Reader", { title: "notes.md", crumb: d.domain + " / " + t.id, path: notes.path, tabs: [
        { label: "Notes", kind: "markdown", content: notes.text }, { label: "Sources (" + (Array.isArray(list) ? list.length : 0) + ")", kind: "json", content: sources.text || "[]" }] });
      const review = Kit.ui.render("ReviewPanel", { title: "notes.md", checks: checked.checks, state: g.state || "review", comment: g.state === "changes" ? g.comment || "" : "" }, {
        approve: async () => {
          try {
            const ap = autoChoice(S.domain);
            await post("/api/craft/gate", { gate: "notes", state: "approved", comment: "", autopilot: ap });
            Kit.toast(ap ? "Notes approved · autopilot is writing the explainer on " + ap.model : "Notes approved");
            await redraw(true);
          } catch (e) { status.textContent = "Could not approve them: " + e.message; }
        },
        changes: async (c) => { try { await decide("notes", "changes", c); S.step = 3; Kit.toast("Changes requested: the prompt now carries your comment"); await redraw(true); } catch (e) { status.textContent = e.message; } },
        edit: () => box.replaceChildren(...editor("notes.md", notes.text, async (saved) => { if (saved) await decide("notes", "review", "edited by hand"); await redraw(saved); })),
      });
      const aside = Kit.ui.render("ProvenanceAside", { facts: [{ label: "Topic", value: t.title }, { label: "State", value: g.state || "review" }, ...(g.at ? [{ label: "Since", value: new Date(g.at).toLocaleString() }] : []), ...(g.comment ? [{ label: "Note", value: g.comment }] : [])],
        chain: [{ label: "Planned", state: "done" }, { label: "Researched", state: "done" }, { label: "Approved", state: g.state === "approved" ? "done" : "current" }],
        sources: (Array.isArray(list) ? list : []).filter((s) => s && s.title).slice(0, 12).map((s) => ({ title: String(s.title), url: String(s.url || "") })) });
      const side = n("div", "learn-review-side");
      side.append(review, aside);
      if (g.state !== "approved") review.append(autopilotToggle("write the explainer"));
      const grid = n("div", "learn-review");
      grid.append(reader, side);
      const parts = [grid, status];
      if (g.state === "approved") {
        const go = n("button", "btn", "Open the Learn tab →");
        parts.push(n("p", "hint", "The notes are approved. If autopilot was on, the explainer is being written: Learn › Explain shows its progress, and the Library badge counts it once it waits for you."));
        go.type = "button";
        go.onclick = () => document.querySelector('.tab[data-tab="learn"]')?.click();
        parts.push(n("div", "step-nav"));
        parts[parts.length - 1].append(go);
      }
      box.replaceChildren(...parts);
    }

    function draw() {
      clearTimeout(watching);
      clearInterval(ticking);
      const d = current(), t = currentTopic();
      const panel = n("section", "ov-card step-panel");
      panel.setAttribute("aria-live", "polite");
      const head = (title, lead) => [n("h2", "ov-title", (S.step + 1) + ". " + title), n("p", "hint", lead)];
      const body = n("div", "step-body");
      const later = (fn) => { body.append(msg("Loading…")); fn(d, t, body).catch((e) => body.replaceChildren(msg("Could not load: " + e.message))); };
      if (S.step === 0) {
        panel.append(...head("Create or choose a domain", "A domain is one subject you are learning. It is a folder, " + (S.craft.root || "~/knowledge") + "/<domain>, with a curriculum, agent rules and a publish script."), ...domainBar(redraw), nav(!!d));
      } else if (S.step === 1) {
        panel.append(...head("Add a topic", "A topic is one idea inside " + (d ? d.domain : "the domain") + ". It gets a folder for its plan, notes, sources, explainer and build project."), ...topicControls(), nav(!!t));
      } else if (!t) {
        panel.append(msg("Add a topic first."), nav(false));
      } else if (S.step === 2) {
        panel.append(...head("Plan the research", "What the notes must answer and which sources to look for. Research follows the plan you approve."), body, nav(gateOf(t, "plan").state === "approved"));
        later(planStep);
      } else if (S.step === 3) {
        panel.append(...head("Research it", "Claude Code and DeerFlow run from here; other tools get the prompt to copy, and you import what they write. Edit the prompt as you like."), body, nav(t.notes));
        later(researchStep);
      } else {
        panel.append(...head("Review the notes", "Nothing goes on to Learn until you approve. Request changes sends your comment into the next research run."), body, nav(false));
        later(reviewStep);
      }
      pane.replaceChildren(stepper(), panel);
    }
    draw();
  }
  const toolName = (id) => ({ claude: "Claude Code", "deer-flow": "DeerFlow" })[id] || id;

  // ---- Learn tab ----

  // A topic moves Research -> Explain -> Build -> Publish; each stage is one panel.
  const STAGES = [["Research", "notes · sources"], ["Explain", "explainer.html"], ["Build", "test first"], ["Publish", "vercel"]];
  const stageDone = (t) => [!!t.notes, !!t.explainer, !!t.build, false];
  // the stage whose gate waits for you comes first, then the first not done
  const nextStage = (t) => gateOf(t, "publish").state === "review" ? 3 : gateOf(t, "explainer").state === "review" ? 1 : Math.max(0, stageDone(t).indexOf(false));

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

    // autoStatus shows the topic's last automatic step and the gate waiting
    // for you at this stage; it fills in after the stage draws.
    function autoStatus(d, t, i) {
      const box = n("div", "auto-status");
      (async () => {
        const j = await fetchJSON("/api/craft/autopilot?" + new URLSearchParams({ domain: d.domain, topic: t.id })).catch(() => ({ state: "none" }));
        const parts = [];
        const mine = j.step === (i === 1 ? "explainer" : "publish"); // only this stage's step
        if (!mine) j.state = "none";
        if (j.state === "running") {
          parts.push(Kit.ui.render("Loader", { name: "Autopilot is " + (j.detail || (j.step === "publish" ? "publishing" : "writing the explainer")), secs: Math.round((Date.now() - new Date(j.started)) / 1000), usual: j.step === "publish" ? 20 : 240 }));
          setTimeout(() => { if (pane.isConnected && !pane.hidden && S.topic === t.id) redraw(true); }, 4000);
        } else if (j.state === "failed") {
          parts.push(Kit.ui.render("Card", { eyebrow: "Autopilot · " + j.step, title: "It stopped", lede: j.error || "" }));
        } else if (j.state === "done" && j.step === "publish" && t.published_url) {
          parts.push(msg("✓ Pushed. Vercel deploys it in a minute or two."));
        }
        const g = (t.gates || {})[i === 1 ? "explainer" : "publish"] || {};
        const newest = (t.explainers || [])[(t.explainers || []).length - 1];
        if (i === 1 && g.state === "review" && ((g.files || [])[0] || newest)) {
          const file = (g.files || [])[0] || newest;
          const auto = /^written on autopilot by /.test(g.comment || "");
          const checks = auto ? [
            { label: "Sections, figures, quiz and sources", ok: true, detail: "the page compiler's checks passed before it was saved" },
            { label: "Written on autopilot", ok: true, detail: "by " + g.comment.replace(/^written on autopilot by /, "") }]
            : [{ label: "Read it below before you approve", ok: true, detail: "this version was not checked by the page compiler" }];
          const panel = Kit.ui.render("ReviewPanel", { title: file, state: "review", checks }, {
            approve: async () => {
              const ap = autoChoice(d.domain);
              await fetchJSON("/api/craft/gate", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ domain: d.domain, topic: t.id, gate: "explainer", state: "approved", version: file, autopilot: ap }) });
              Kit.toast("Approved " + file + (ap ? " · publishing waits for you" : ""));
              S.stage = 3;
              await load(); draw();
            },
            changes: async (c) => {
              const ap = autoChoice(d.domain);
              await fetchJSON("/api/craft/gate", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ domain: d.domain, topic: t.id, gate: "explainer", state: "changes", comment: c, autopilot: ap }) });
              Kit.toast(ap ? "Autopilot is writing a new version with your comment" : "Changes noted: run a new version below");
              await redraw(true);
            },
            edit: () => box.parentElement?.querySelector("select")?.focus(),
          });
          panel.append(autopilotToggle("open the publish step"));
          parts.push(n("p", "hint", "This version waits for you. It is shown below; approve it, or ask for changes and a new version is written."), panel);
        }
        if (i === 3 && g.state === "review") {
          const host = localStorage.getItem("vercel-host:" + d.domain) || "";
          const approved = (((t.gates || {}).explainer || {}).files || [])[0] || "";
          const panel = Kit.ui.render("ReviewPanel", { title: "Publish " + (approved || "the explainer"), state: "review", checks: [
            { label: "The domain is a GitHub repository", ok: !!d.remote, detail: d.remote || "see step 1 below" },
            { label: "Vercel address known", ok: !!host, detail: host || "paste it in step 3 below" },
            { label: "Only explainer pages are public", ok: true, detail: "publish.sh copies the pages and the reader; notes, sources and builds stay private" }] }, {
            approve: async () => {
              const ap = autoChoice(d.domain) || (host ? { host } : undefined);
              const r = await fetchJSON("/api/craft/gate", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ domain: d.domain, topic: t.id, gate: "publish", state: "approved", autopilot: ap }) });
              Kit.toast(ap && ap.model ? "Publishing: pushing to GitHub" : "Publish approved · push it with step 2 below");
              t.published_url = r.published_url;
              await redraw(true);
            },
            changes: async (c) => {
              await fetchJSON("/api/craft/gate", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ domain: d.domain, topic: t.id, gate: "publish", state: "changes", comment: c }) });
              await redraw(true);
            },
            edit: () => { S.stage = 1; draw(); },
          });
          panel.append(autopilotToggle("push it to GitHub"));
          parts.push(panel);
        }
        if (i === 3 && t.published_url && /^https:\/\//.test(t.published_url)) {
          const live = n("div", "step-nav lib-actions");
          live.append(n("span", "hint", "Live at " + t.published_url), Kit.link("launch", "published page", t.published_url, "Open the published page"));
          parts.push(live);
        }
        box.replaceChildren(...parts);
      })();
      return box;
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
          const ic = r.image_check;
          const seen = !ic ? "" : ic.skipped ? " Figures not checked: " + ic.skipped + "." : ic.error ? " The figure check stopped: " + ic.error + "." :
            " " + ic.model + " looked at " + plural(ic.figures, "figure") + (ic.problems ? ": " + plural(ic.problems, "problem") + (ic.repaired ? ", repaired." : ", not repaired, so the page is as compiled.") : " and found nothing wrong.");
          return "✓ Wrote " + r.file + " (" + Math.round(r.bytes / 1024) + " KB" + how + "). Earlier pages are untouched." + seen;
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
          // Split: Claude Code draws the figure with the skill; this model writes the rest
          const figs = t.figures || [];
          const ks = skill(k.skill) || { id: k.skill, name: k.skill, state: "missing" };
          const split = n("details", "learn-manage-box");
          split.open = !!k.agent && !figs.length;
          split.append(n("summary", "", figs.length ? "Claude's figure is ready: " + figs.join(", ") + " · Run places it" : "Optional: Claude Code draws the figure, this model writes the page"));
          const draw1 = Kit.decorate(n("button", "btn secondary"), "launch", undefined, figs.length ? "Redraw the figure with Claude Code" : "Draw the figure with Claude Code");
          draw1.type = "button";
          draw1.disabled = ks.state === "missing";
          const figStatus = msg(ks.state === "missing" ? "Install the " + ks.name + " skill to draw it." : "");
          draw1.onclick = async () => {
            draw1.disabled = true;
            try {
              const r = await fetchJSON("/api/sessions", { method: "POST", headers: { "Content-Type": "application/json" },
                body: JSON.stringify({ action: "start", source: "claude", model: claudeChoice(), name: "figure " + t.id, task: figurePrompt(d, t, ks, k), dir: d.path }) });
              await fetchJSON("/api/sessions", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ action: "open", id: r.id }) }).catch(() => {});
              figStatus.textContent = "✓ Claude Code is drawing topics/" + t.id + "/figures/" + k.id + ".html in a Terminal. When it is saved, press Check for figures, then Run.";
            } catch (e) { figStatus.textContent = "✗ " + e.message; }
            draw1.disabled = false;
          };
          const recheckFig = Kit.decorate(n("button", "btn secondary"), "rescan", undefined, "Check for figures");
          recheckFig.type = "button";
          recheckFig.onclick = async () => { await load(); draw(); };
          const srow = n("div", "learn-bar");
          srow.append(claudePicker(), draw1, recheckFig);
          split.append(n("p", "hint", "Claude Code spends its tokens on the drawing only, with the " + ks.name + " skill; " + (m.model || "the model in the top bar") + " writes the sections, worked example, quiz and sources around it and places the figure. Much cheaper than Claude writing the whole page."), srow, figStatus);
          card.append(n("p", "hint", "The model never writes HTML or SVG. It fills a page from fixed parts (prose, formulas, tables, diagrams, a quiz and the topic's sources), and the harness draws every diagram with the installed seecode skill, so any model gets the skill's figures."),
            n("p", "hint", "For this kind it draws " + k.parts + "."), flow, foot);
          const note = sc.state === "missing" ? [msg("Components mode draws with the seecode skill, which is not installed:"), skillRow(sc)] : [];
          show();
          return [lead("Pick the kind of topic, then Run makes the next version of the page. It appears below."), make, kindSel, card, status, split, ...note, preview, skillGuide("writing", t.title, k.id)];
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
              body: JSON.stringify({ action: "start", source: "claude", model: claudeChoice(), name: "explain " + t.id, task: text, dir: d.path }) });
            await fetchJSON("/api/sessions", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ action: "open", id: r.id }) }).catch(() => {});
            agentStatus.textContent = "✓ Claude Code is running in " + d.path + " (a Terminal opened; confirm the folder if it asks). When it says the page is saved, press Check for new pages.";
          } catch (e) { agentStatus.textContent = "✗ " + e.message; }
          viaAgent.disabled = false;
        };
        const recheck = Kit.decorate(n("button", "btn secondary"), "rescan", undefined, "Check for new pages");
        recheck.type = "button";
        recheck.onclick = async () => { await load(); draw(); }; // stay on Explain
        agentRow.append(claudePicker(), viaAgent, recheck);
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
        panel.append(n("h2", "ov-title", (S.stage + 1) + ". " + STAGES[S.stage][0] + " · " + t.title), ...(S.stage === 1 || S.stage === 3 ? [autoStatus(d, t, S.stage)] : []), ...stage(d, t, S.stage),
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

  // Publish: three steps put a domain at /<domain>/ on your main site.
  // 1. the main site's repo, checked with this machine's git credentials;
  // 2. where the domain's own pages are served (its Vercel address);
  // 3. the site's vercel.json gets the domain's redirect and two rewrites,
  //    committed and pushed, once per domain. Below, every domain's status:
  //    mapped, pushed, and the reader current, each with its one action.
  function publishBody(d) {
    const dn = d ? d.domain : "<domain>";
    const hostKey = (x) => "vercel-host:" + x; // autopilot reads the same key
    const cleanHost = (v) => v.trim().replace(/^https?:\/\//, "").replace(/\/+$/, "");
    const api = (path, body) => fetchJSON(path, body ? { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) } : undefined);
    const box = n("div", "pub");
    const step = (num, title, hint) => {
      const sec = n("section", "pub-step");
      const head = n("div", "pub-step-head");
      const dot = n("span", "pub-dot", String(num));
      head.append(dot, n("h4", "", title));
      sec.append(head, n("p", "hint", hint));
      sec.mark = (done) => { sec.classList.toggle("done", !!done); dot.textContent = done ? "✓" : String(num); };
      return sec;
    };
    const line = (cls) => { const p = n("p", "pub-msg " + (cls || "")); p.setAttribute("role", "status"); return p; };

    // ---- 1. the main site's repository ----
    const s1 = step(1, "Your main site's repository", "Paste its address. Test connection checks that the git login or SSH key on this machine can read it; nothing is asked for or stored but the address.");
    const repoIn = n("input", "hif-input");
    repoIn.placeholder = "git@github.com:you/your-site.git or https://github.com/you/your-site";
    repoIn.setAttribute("aria-label", "Main site repository address");
    repoIn.autocomplete = "off";
    repoIn.spellcheck = false;
    const testBtn = Kit.button("check", "main site repository", () => test(), "Test connection");
    const r1 = n("div", "pub-row");
    r1.append(repoIn, testBtn);
    const m1 = line();
    s1.append(r1, m1);
    let site = {};
    async function test() {
      testBtn.disabled = true;
      m1.className = "pub-msg";
      m1.textContent = "Connecting…";
      try {
        const r = await api("/api/craft/site", { repo: repoIn.value.trim() });
        if (!r.ok) throw new Error(r.error);
        site = { repo: repoIn.value.trim(), branch: r.branch };
        m1.className = "pub-msg ok";
        m1.textContent = "✓ Connected over " + r.via + " · branch " + r.branch;
        s1.mark(true);
        refresh();
      } catch (e) { m1.className = "pub-msg err"; m1.textContent = "✗ " + e.message; s1.mark(false); }
      testBtn.disabled = false;
    }

    // ---- 2. where this domain is served ----
    const s2 = step(2, "Where /" + dn + "/ is served from", "The address of the domain's own Vercel project (on vercel.com: Add New, Project, import the " + dn + " repository, Deploy). Your site sends /" + dn + "/ there.");
    const hostIn = n("input", "hif-input");
    hostIn.placeholder = dn + "-notes.vercel.app";
    hostIn.value = d ? localStorage.getItem(hostKey(dn)) || "" : "";
    hostIn.setAttribute("aria-label", "Address the " + dn + " pages are served from");
    hostIn.disabled = !d;
    hostIn.spellcheck = false;
    s2.append(hostIn);
    const okHost = () => /^[a-z0-9-]+(\.[a-z0-9-]+)+$/i.test(cleanHost(hostIn.value));
    hostIn.oninput = () => { if (d) localStorage.setItem(hostKey(dn), cleanHost(hostIn.value)); s2.mark(okHost()); preview.hidden = true; };

    // ---- 3. map the domain on the site ----
    const s3 = step(3, "Map /" + dn + "/ on your site", "Pulls your site, adds the first line to redirects and the other two to rewrites in its vercel.json (first, so a catch-all cannot hide them), then commits and pushes. Once per domain.");
    const showBtn = Kit.button("check", "the change", () => map(false), "Preview the change");
    const r3 = n("div", "pub-row");
    r3.append(showBtn);
    const preview = n("div", "pub-preview");
    preview.hidden = true;
    const m3 = line();
    s3.append(r3, preview, m3);
    async function map(apply, btn) {
      const b = btn || showBtn;
      b.disabled = true;
      m3.className = "pub-msg";
      m3.textContent = apply ? "Pulling, editing vercel.json and pushing…" : "Pulling your site…";
      try {
        const r = await api("/api/craft/site/map", { domain: dn, host: cleanHost(hostIn.value), apply });
        if (!r.changed) {
          preview.hidden = true;
          m3.className = "pub-msg ok";
          m3.textContent = "✓ /" + dn + "/ is mapped to " + cleanHost(hostIn.value) + " on " + r.branch + ". Nothing to push.";
          s3.mark(true);
        } else if (!apply) {
          const fmt = (x) => JSON.stringify(x).replace(/,"/g, ', "').replace(/":/g, '": ');
          const diff = n("pre", "pub-diff");
          diff.textContent = (r.mapped_to ? "// replaces the entries that point at " + r.mapped_to + "\n" : "") + "redirects (first):\n+ " + fmt(r.redirect) + "\nrewrites (first):\n+ " + r.rewrites.map(fmt).join("\n+ ");
          const push = Kit.button("launch", "vercel.json", (e) => map(true, e.currentTarget), "Commit and push to " + r.branch);
          push.classList.remove("secondary");
          preview.replaceChildren(n("p", "hint", (r.exists ? "vercel.json" : "A new vercel.json") + " in your site gets:"), diff, push);
          preview.hidden = false;
          m3.textContent = "";
        } else {
          preview.hidden = true;
          m3.className = "pub-msg ok";
          m3.textContent = "✓ Pushed " + r.commit + " to " + r.branch + ": Vercel redeploys your site, then /" + dn + "/ opens the domain.";
          s3.mark(true);
          refresh();
        }
      } catch (e) { m3.className = "pub-msg err"; m3.textContent = "✗ " + e.message; }
      b.disabled = false;
    }
    const can3 = () => { showBtn.disabled = !(d && site.repo && okHost()); };
    hostIn.addEventListener("input", can3);

    // ---- status: every domain, mapped, pushed, reader current ----
    const st = n("section", "pub-status");
    const stHead = n("div", "pub-step-head");
    stHead.append(n("h4", "", "Status by domain"), Kit.button("rescan", "status", () => refresh(), "Check again"));
    const table = n("table", "pub-table");
    st.append(stHead, n("p", "hint", "A domain is live when it is mapped on your site, nothing is left to push in its own repo, and it has the current reader."), table);
    const cell = (ok, text, action) => {
      const td = n("td", "");
      const tag = n("span", "pub-tag " + (ok === true ? "ok" : ok === false ? "todo" : "na"), text);
      td.append(tag);
      if (action) td.append(action);
      return td;
    };
    async function refresh() {
      can3();
      const domains = (S.craft && S.craft.domains) || [];
      const head = n("tr");
      ["Domain", "On your site", "Domain repo", "Reader"].forEach((h) => head.append(n("th", "", h)));
      table.replaceChildren(head);
      for (const x of domains) {
        const tr = n("tr");
        tr.append(n("td", "pub-dom", x.domain), n("td", "hint", "Checking…"));
        table.append(tr);
        const host = localStorage.getItem(hostKey(x.domain)) || "";
        fetchJSON("/api/craft/site/status?" + new URLSearchParams({ domain: x.domain, host })).then((r) => {
          const sitec = !r.site.configured ? cell(null, "connect step 1") : !host ? cell(null, "no address yet") : r.site.error ? cell(false, "can't read the site") :
            r.site.mapped ? cell(true, "mapped") : cell(false, r.site.mapped_to ? "points at " + r.site.mapped_to : "not mapped");
          const g = r.domain;
          const pushBtn = Kit.button("launch", x.domain + " repository", async (e) => {
            e.currentTarget.disabled = true;
            try { await api("/api/craft/site/push", { domain: x.domain }); Kit.toast("Pushed " + x.domain); } catch (err) { Kit.toast("Could not push " + x.domain + ": " + err.message, true); }
            refresh();
          }, "Push");
          const repoc = !g.repo || !g.remote ? cell(null, "not on GitHub yet") :
            g.changes === 0 && g.ahead === 0 ? cell(true, "pushed") :
            cell(false, g.ahead < 0 ? "never pushed" : [g.changes ? g.changes + " changed" : "", g.ahead ? g.ahead + " to push" : ""].filter(Boolean).join(", "), pushBtn);
          const kitBtn = Kit.button("rescan", x.domain + " reader", async (e) => {
            e.currentTarget.disabled = true;
            try { await api("/api/craft/kit", { domain: x.domain }); Kit.toast("Reader updated in " + x.domain + ": push it to publish"); } catch (err) { Kit.toast(err.message, true); }
            refresh();
          }, r.reader.installed ? "Update" : "Install");
          const readc = r.reader.current ? cell(true, "current") : cell(false, r.reader.installed ? "older" : "missing", kitBtn);
          tr.replaceChildren(n("td", "pub-dom", x.domain), sitec, repoc, readc);
          if (x.domain === dn) {
            s3.mark(r.site.mapped);
            if (!g.remote) s3.querySelector(".hint").textContent = "The domain folder is not on GitHub yet. In a terminal: cd " + (d ? d.path : "") + " && gh repo create " + dn + " --private --source . --push. Then map it here.";
          }
        }).catch((e) => tr.replaceChildren(n("td", "pub-dom", x.domain), n("td", "hint", e.message)));
      }
      if (!domains.length) table.append(n("tr", "", "")), table.lastChild.append(n("td", "hint", "No domain yet."));
    }

    box.append(s1, s2, s3, st);
    api("/api/craft/site").then((c) => {
      if (c.repo) {
        repoIn.value = c.repo;
        site = c;
        s1.mark(true);
        m1.textContent = "Saved: branch " + c.branch + ". Test connection again any time.";
      }
      s2.mark(okHost());
      refresh();
    }).catch(() => refresh());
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

  // openResearch opens a topic's Research step, e.g. the plan or notes review.
  function openResearch(domain, topic, step) {
    S.domain = domain; S.topic = topic; S.step = step;
    localStorage.setItem("learn-domain", domain);
    document.querySelector('.tab[data-tab="research"]')?.click();
  }

  // keep previews in step with the harness theme
  new MutationObserver(() => document.querySelectorAll(".explainer-frame").forEach((f) => f.contentWindow?.postMessage({ harnessTheme: document.documentElement.dataset.theme }, "*")))
    .observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme"] });

  window.Learn = { showResearch, showLearn, openStage, openResearch, skillGuide, claudePicker, claudeChoice };
})();
