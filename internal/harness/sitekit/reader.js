// The domain reader. The contents come from this domain (curriculum.json,
// published.json and the headings of the page being read); the tutor chat is
// the same in every domain and shares its settings with the other books on
// this site (localStorage "chatCfg", like /math). Written by the harness.
(function () {
  const $ = (s) => document.querySelector(s);
  const make = (tag, cls, text) => { const e = document.createElement(tag); if (cls) e.className = cls; if (text != null) e.textContent = text; return e; };
  const shell = $("#shell"), frame = $("#frame"), toc = $("#toc");
  let cur = { topics: [] }, published = {}, reading = null; // reading: { topic, file }

  // ---- panels and theme ----
  const narrow = matchMedia("(max-width: 900px)");
  function panel(cls, btn, key, on) {
    shell.classList.toggle(cls, !on);
    btn.setAttribute("aria-expanded", String(on));
    if (!narrow.matches) localStorage.setItem(key, on ? "1" : "0");
  }
  const navOn = () => !shell.classList.contains("nav-off"), chatOn = () => !shell.classList.contains("chat-off");
  panel("nav-off", $("#navToggle"), "readerNav", narrow.matches ? false : localStorage.getItem("readerNav") !== "0");
  panel("chat-off", $("#chatToggle"), "readerChat", narrow.matches ? false : localStorage.getItem("readerChat") !== "0");
  $("#navToggle").onclick = () => { panel("nav-off", $("#navToggle"), "readerNav", !navOn()); if (narrow.matches && navOn()) panel("chat-off", $("#chatToggle"), "readerChat", false); };
  $("#chatToggle").onclick = () => { panel("chat-off", $("#chatToggle"), "readerChat", !chatOn()); if (narrow.matches && chatOn()) panel("nav-off", $("#navToggle"), "readerNav", false); };
  const theme = () => document.documentElement.dataset.theme;
  function tellPage() { try { frame.contentWindow.postMessage({ harnessTheme: theme() }, "*"); } catch (e) { /* not loaded */ } }
  $("#themeToggle").onclick = () => {
    document.documentElement.dataset.theme = theme() === "dark" ? "light" : "dark";
    localStorage.setItem("theme", theme());
    tellPage();
  };

  // ---- contents ----
  const pagesOf = (id) => Array.isArray(published) ? (published.includes(id) ? ["explainer.html"] : []) : published[id] || [];
  const href = (topic, file) => "#/" + encodeURIComponent(topic) + (file ? "/" + encodeURIComponent(file) : "");
  const openGroups = new Set(JSON.parse(localStorage.getItem("readerOpen") || "[]"));

  function drawToc() {
    toc.replaceChildren();
    for (const t of cur.topics) {
      const pages = pagesOf(t.id);
      const g = make("div", "grp" + (openGroups.has(t.id) || (reading && reading.topic === t.id) ? " open" : ""));
      g.dataset.topic = t.id;
      const b = make("button", "", t.title);
      b.type = "button";
      b.setAttribute("aria-expanded", String(g.classList.contains("open")));
      b.onclick = () => {
        g.classList.toggle("open");
        b.setAttribute("aria-expanded", String(g.classList.contains("open")));
        g.classList.contains("open") ? openGroups.add(t.id) : openGroups.delete(t.id);
        localStorage.setItem("readerOpen", JSON.stringify([...openGroups]));
      };
      const items = make("div", "items");
      if (!pages.length) items.append(make("div", "soon", "In progress"));
      else {
        const file = reading && reading.topic === t.id ? reading.file : pages[pages.length - 1];
        const a = make("a", "toc-link" + (reading && reading.topic === t.id ? " active" : ""), "Read");
        a.href = href(t.id, file);
        items.append(a);
        if (pages.length > 1) {
          const v = make("div", "versions", "Versions");
          pages.forEach((f, i) => { const x = make("a", f === file ? "on" : "", String(i + 1)); x.href = href(t.id, f); x.title = f; v.append(x); });
          items.append(v);
        }
        const sec = make("div", "sections");
        sec.id = "sec-" + t.id;
        items.append(sec);
      }
      g.append(b, items);
      toc.append(g);
    }
    filter();
  }

  // Sections are the page's own h2 and h3 headings.
  function drawSections() {
    if (!reading) return;
    const box = document.getElementById("sec-" + reading.topic);
    let doc;
    try { doc = frame.contentDocument; } catch (e) { return; }
    if (!box || !doc) return;
    box.replaceChildren();
    doc.querySelectorAll("h2, h3").forEach((h, i) => {
      if (!h.textContent.trim()) return;
      if (!h.id) h.id = "s-" + i;
      const a = make("a", "toc-link" + (h.tagName === "H3" ? " sub" : ""), h.textContent.trim());
      a.href = "#";
      a.dataset.target = h.id;
      a.onclick = (e) => { e.preventDefault(); h.scrollIntoView({ behavior: "smooth", block: "start" }); if (narrow.matches) panel("nav-off", $("#navToggle"), "readerNav", false); };
      box.append(a);
    });
    const spy = () => {
      let on = null;
      for (const a of box.querySelectorAll("a[data-target]")) {
        const h = doc.getElementById(a.dataset.target);
        if (h && h.getBoundingClientRect().top < 120) on = a;
      }
      box.querySelectorAll("a").forEach((a) => a.classList.toggle("active", a === on));
    };
    frame.contentWindow.addEventListener("scroll", spy, { passive: true });
    spy();
  }

  function filter() {
    const q = $("#navFilter").value.trim().toLowerCase();
    for (const g of toc.querySelectorAll(".grp")) {
      const own = g.querySelector("button").textContent.toLowerCase().includes(q);
      let any = false;
      g.querySelectorAll(".sections a").forEach((a) => { const m = !q || own || a.textContent.toLowerCase().includes(q); a.hidden = !m; any = any || m; });
      g.hidden = !!q && !own && !any;
      if (q && any) g.classList.add("open");
    }
  }
  $("#navFilter").oninput = filter;

  // ---- routing: #/topic/file ----
  function route() {
    const [, topic, file] = location.hash.split("/").map(decodeURIComponent);
    const t = topic && cur.topics.find((x) => x.id === topic);
    const pages = t ? pagesOf(t.id) : [];
    if (!t || !pages.length) {
      reading = null;
      frame.hidden = true;
      $("#home").hidden = false;
      $("#where").textContent = "";
      $("#chatCtx").textContent = "";
      drawToc();
      return;
    }
    reading = { topic: t.id, file: pages.includes(file) ? file : pages[pages.length - 1] };
    $("#home").hidden = true;
    frame.hidden = false;
    const src = "topics/" + encodeURIComponent(t.id) + "/" + encodeURIComponent(reading.file);
    if (frame.dataset.src !== src) { frame.dataset.src = src; frame.src = src + "#theme=" + theme(); }
    frame.title = t.title;
    $("#where").textContent = "· " + t.title + (pages.length > 1 ? " · version " + (pages.indexOf(reading.file) + 1) : "");
    $("#chatCtx").textContent = "on " + t.title;
    drawToc();
    if (narrow.matches) panel("nav-off", $("#navToggle"), "readerNav", false);
  }
  frame.addEventListener("load", () => { tellPage(); drawSections(); });
  addEventListener("hashchange", route);

  function drawHome() {
    const n = cur.topics.filter((t) => pagesOf(t.id).length).length;
    $("#status").textContent = n + " of " + cur.topics.length + " topics published";
    $("#cards").replaceChildren(...cur.topics.map((t) => {
      const pages = pagesOf(t.id);
      const c = make(pages.length ? "a" : "div", "card");
      if (pages.length) c.href = href(t.id);
      c.append(make("b", "", t.title), make("small", "", pages.length ? (pages.length > 1 ? pages.length + " versions" : "Ready to read") : "In progress"));
      return c;
    }));
  }

  Promise.all([fetch("curriculum.json").then((r) => r.json()), fetch("published.json").then((r) => r.json()).catch(() => ({}))])
    .then(([c, p]) => { cur = c; published = p; if (c.title) document.title = c.title; drawHome(); route(); })
    .catch(() => { $("#status").textContent = "Could not load the topic list."; toc.replaceChildren(make("p", "muted", "Could not load the contents.")); });

  // ---- tutor chat ----
  const DEFAULTS = {
    openai: { base: "https://api.openai.com/v1", model: "gpt-4o-mini" },
    nvidia: { base: "https://integrate.api.nvidia.com/v1", model: "meta/llama-3.1-70b-instruct" },
    anthropic: { base: "https://api.anthropic.com", model: "claude-sonnet-5-5" },
  };
  const cfg = () => { try { return JSON.parse(localStorage.getItem("chatCfg") || "{}"); } catch (e) { return {}; } };
  const local = ["localhost", "127.0.0.1", ""].includes(location.hostname);
  // NVIDIA sends no CORS headers, so the deployed site goes through its own relay, api/nvidia.
  const url = (p, base, path) => p === "nvidia" && base === DEFAULTS.nvidia.base && !local
    ? new URL("api/nvidia", document.baseURI).pathname + "?path=" + encodeURIComponent(path) : base + "/" + path;
  let history = [], busy = false, abort = null;

  const esc = (s) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
  // A small markdown: code blocks, headings, lists, bold, italics, inline code, links. Text is escaped first.
  function md(src) {
    const blocks = [];
    let s = esc(src).replace(/```[\w-]*\n([\s\S]*?)```/g, (_, c) => "\u0000" + (blocks.push("<pre><code>" + c + "</code></pre>") - 1) + "\u0000");
    s = s.split(/\n{2,}/).map((para) => {
      if (/^\u0000\d+\u0000$/.test(para.trim())) return para.trim();
      const lines = para.split("\n");
      if (lines.every((l) => /^\s*([-*]|\d+\.)\s+/.test(l))) {
        const tag = /^\s*\d+\./.test(lines[0]) ? "ol" : "ul";
        return "<" + tag + ">" + lines.map((l) => "<li>" + inline(l.replace(/^\s*([-*]|\d+\.)\s+/, "")) + "</li>").join("") + "</" + tag + ">";
      }
      const h = para.match(/^(#{1,4})\s+(.*)$/);
      if (h && lines.length === 1) return "<h" + (h[1].length + 2) + ">" + inline(h[2]) + "</h" + (h[1].length + 2) + ">";
      return "<p>" + inline(para).replace(/\n/g, "<br>") + "</p>";
    }).join("");
    return s.replace(/\u0000(\d+)\u0000/g, (_, i) => blocks[+i]);
  }
  function inline(s) {
    return s.replace(/`([^`]+)`/g, "<code>$1</code>").replace(/\*\*([^*]+)\*\*/g, "<strong>$1</strong>")
      .replace(/(^|[^*])\*([^*\n]+)\*/g, "$1<em>$2</em>")
      .replace(/\[([^\]]+)\]\((https?:\/\/[^\s)]+)\)/g, '<a href="$2" target="_blank" rel="noopener">$1</a>');
  }
  function add(role, text) {
    const d = make("div", "msg " + role);
    if (role === "assistant") d.innerHTML = md(text); else d.textContent = text;
    $("#messages").append(d);
    d.scrollIntoView({ block: "end" });
    return d;
  }
  function pageText() {
    try { return (frame.hidden ? "" : frame.contentDocument.body.innerText || "").slice(0, 30000); } catch (e) { return ""; }
  }
  function system() {
    const t = reading && cur.topics.find((x) => x.id === reading.topic);
    const page = pageText();
    return "You are a patient tutor for \"" + (cur.title || document.title) + "\". Explain with intuition and a small worked example first, then the formula. " +
      "Write formulas in plain text or Unicode (for example θ ← θ − η∇J(θ)), not LaTeX. Be concise and check your arithmetic. " +
      "The topics are: " + cur.topics.map((x) => x.title).join(", ") + "." +
      (page ? "\n\nThe reader is on \"" + t.title + "\". Its text:\n---\n" + page + "\n---" : "\n\nThe reader is on the contents page.");
  }

  async function send(text) {
    if (busy || !text.trim()) return;
    const c = cfg(), p = c.provider || "openai", d = DEFAULTS[p] || DEFAULTS.openai;
    if (!c.key) { add("error", "Add your API key in Settings first."); openSettings(); return; }
    const hello = $("#messages .hello");
    if (hello) hello.remove();
    add("user", text);
    history.push({ role: "user", content: text });
    const out = add("assistant", "…");
    let acc = "";
    busy = true; $("#sendBtn").textContent = "Stop"; abort = new AbortController();
    const base = (c.base || d.base).replace(/\/+$/, ""), model = c.model || d.model, msgs = history.slice(-20);
    try {
      const req = p === "anthropic"
        ? { u: base + "/v1/messages", h: { "content-type": "application/json", "x-api-key": c.key, "anthropic-version": "2023-06-01", "anthropic-dangerous-direct-browser-access": "true" },
            b: { model, max_tokens: 2048, stream: true, system: system(), messages: msgs } }
        : { u: url(p, base, "chat/completions"), h: { "content-type": "application/json", authorization: "Bearer " + c.key },
            b: { model, stream: true, messages: [{ role: "system", content: system() }, ...msgs] } };
      const r = await fetch(req.u, { method: "POST", headers: req.h, body: JSON.stringify(req.b), signal: abort.signal });
      if (!r.ok) throw new Error(r.status + " " + (await r.text()).slice(0, 300));
      const reader = r.body.getReader(), dec = new TextDecoder();
      let buf = "", painted = 0;
      for (;;) {
        const { value, done } = await reader.read();
        if (done) break;
        buf += dec.decode(value, { stream: true });
        let i;
        while ((i = buf.indexOf("\n")) >= 0) {
          const line = buf.slice(0, i).trim(); buf = buf.slice(i + 1);
          if (!line.startsWith("data:")) continue;
          const data = line.slice(5).trim();
          if (data === "[DONE]") continue;
          try {
            const j = JSON.parse(data);
            acc += p === "anthropic" ? (j.type === "content_block_delta" ? j.delta.text || "" : "") : (j.choices && j.choices[0] && j.choices[0].delta && j.choices[0].delta.content) || "";
          } catch (e) { /* a partial line */ }
        }
        if (Date.now() - painted > 80) { out.innerHTML = md(acc || "…"); out.scrollIntoView({ block: "end" }); painted = Date.now(); }
      }
      out.innerHTML = md(acc || "(no answer)");
      history.push({ role: "assistant", content: acc });
    } catch (e) {
      if (e.name === "AbortError") { if (acc) history.push({ role: "assistant", content: acc }); else history.pop(); }
      else { out.remove(); add("error", e instanceof TypeError ? "Could not reach the model (network or CORS). Check the base URL in Settings." : String(e.message || e)); history.pop(); }
    } finally { busy = false; abort = null; $("#sendBtn").textContent = "Send"; }
  }
  $("#chatForm").onsubmit = (e) => { e.preventDefault(); if (busy) { abort && abort.abort(); return; } const t = $("#chatInput").value; $("#chatInput").value = ""; send(t); };
  $("#chatInput").onkeydown = (e) => { if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); $("#chatForm").requestSubmit(); } };
  $("#clearChat").onclick = () => { history = []; $("#messages").replaceChildren(); };

  // ---- settings ----
  const dlg = $("#settings");
  const status = (m, cls) => { $("#testStatus").textContent = m; $("#testStatus").className = "small " + (cls || "muted"); };
  function placeholders() { const d = DEFAULTS[$("#provider").value]; $("#baseUrl").placeholder = d.base; $("#model").placeholder = d.model; }
  function openSettings() {
    const c = cfg();
    $("#provider").value = DEFAULTS[c.provider] ? c.provider : "openai";
    $("#baseUrl").value = c.base || ""; $("#apiKey").value = c.key || ""; $("#model").value = c.model || "";
    placeholders(); status("Saved only in this browser.");
    dlg.showModal();
  }
  $("#settingsBtn").onclick = openSettings;
  $("#provider").onchange = () => {
    const b = $("#baseUrl").value.trim().replace(/\/+$/, "");
    if (!b || Object.values(DEFAULTS).some((d) => d.base === b)) $("#baseUrl").value = DEFAULTS[$("#provider").value].base;
    $("#model").value = ""; placeholders(); status("");
  };
  $("#testKey").onclick = async () => {
    const p = $("#provider").value, d = DEFAULTS[p], key = $("#apiKey").value.trim();
    const base = ($("#baseUrl").value.trim() || d.base).replace(/\/+$/, "");
    if (!key) return status("Enter an API key first.", "err");
    status("Testing…");
    try {
      const r = p === "anthropic"
        ? await fetch(base + "/v1/models?limit=100", { headers: { "x-api-key": key, "anthropic-version": "2023-06-01", "anthropic-dangerous-direct-browser-access": "true" } })
        : await fetch(url(p, base, "models"), { headers: { authorization: "Bearer " + key } });
      if (!r.ok) throw new Error(r.status === 401 || r.status === 403 ? "The key was refused (" + r.status + ")." : "HTTP " + r.status);
      const j = await r.json();
      const ids = (j.data || j.models || []).map((m) => (typeof m === "string" ? m : m.id || m.name)).filter(Boolean).sort();
      $("#modelList").replaceChildren(...ids.map((id) => { const o = document.createElement("option"); o.value = id; return o; }));
      if (!$("#model").value && ids.length) $("#model").value = ids.includes(d.model) ? d.model : ids[0];
      status("The key works. " + ids.length + " models to pick from in Model.", "ok");
    } catch (e) {
      status(e instanceof TypeError ? (p === "nvidia" && local ? "NVIDIA blocks calls from a browser on this machine; it works on the deployed site." : "Could not reach the endpoint (network or CORS).") : e.message, "err");
    }
  };
  dlg.addEventListener("close", () => {
    if (dlg.returnValue !== "save") return;
    localStorage.setItem("chatCfg", JSON.stringify({ provider: $("#provider").value, base: $("#baseUrl").value.trim(), key: $("#apiKey").value.trim(), model: $("#model").value.trim() }));
  });
})();
