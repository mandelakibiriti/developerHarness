"use strict";
// Shared button vocabulary: one name and one icon per action, icon after the
// text. Everything is built with DOM calls, never HTML strings.
(function () {
  const NS = "http://www.w3.org/2000/svg";
  // 24x24 line icons, drawn with currentColor
  const PATHS = {
    launch: ["M7 17 17 7", "M8 7h9v9"],
    stop: ["M7 7h10v10H7z"],
    rescan: ["M20 11a8 8 0 0 0-14.9-3", "M4 4v4h4", "M4 13a8 8 0 0 0 14.9 3", "M20 20v-4h-4"],
    hub: ["M4 5h6v6H4z", "M14 5h6v6h-6z", "M4 15h6v4H4z", "M14 15h6v4h-6z"],
    install: ["M12 4v11", "M7 11l5 5 5-5", "M5 20h14"],
    copy: ["M9 9h10v10H9z", "M5 15V5h10"],
    updates: ["M12 3v12", "M7 10l5 5 5-5", "M20 21H4"],
    updateNow: ["M12 3v12", "M7 10l5 5 5-5", "M20 21H4"],
    later: ["M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18z", "M12 7v5l3 2"],
    newSession: ["M12 5v14", "M5 12h14"],
    start: ["M7 4l12 8-12 8z"],
    refresh: ["M20 11a8 8 0 0 0-14.9-3", "M4 4v4h4", "M4 13a8 8 0 0 0 14.9 3", "M20 20v-4h-4"],
    reset: ["M3 12a9 9 0 1 0 3-6.7", "M3 4v5h5"],
    run: ["M7 5v14l12-7z"],
    check: ["M20 6 9 17l-5-5"],
    suggest: ["M12 3l1.8 5.2L19 10l-5.2 1.8L12 17l-1.8-5.2L5 10l5.2-1.8z"],
    generate: ["M12 3l1.8 5.2L19 10l-5.2 1.8L12 17l-1.8-5.2L5 10l5.2-1.8z", "M19 17v4", "M17 19h4"],
    clear: ["M18 6 6 18", "M6 6l12 12"],
    back: ["M19 12H5", "M11 6l-6 6 6 6"],
    open: ["M9 6l6 6-6 6"],
    save: ["M5 4h11l3 3v13H5z", "M8 4v5h8", "M8 20v-6h8v6"],
    terminal: ["M4 6h16v12H4z", "M8 10l3 2-3 2", "M13 14h3"],
    theme: ["M12 8a4 4 0 1 0 0 8 4 4 0 0 0 0-8z", "M12 2v2", "M12 20v2", "M4.9 4.9l1.4 1.4", "M17.7 17.7l1.4 1.4", "M2 12h2", "M20 12h2", "M4.9 19.1l1.4-1.4", "M17.7 6.3l1.4-1.4"],
    test: ["M12 3l8 3v6c0 5-3.5 8-8 9-4.5-1-8-4-8-9V6z", "M9 12l2 2 4-4"],
    send: ["M22 2 11 13", "M22 2l-7 20-4-9-9-4z"],
    add: ["M12 5v14", "M5 12h14"],
    edit: ["M4 20h4L19 9l-4-4L4 16z", "M13 7l4 4"],
    remove: ["M4 7h16", "M10 11v6", "M14 11v6", "M6 7l1 13h10l1-13", "M9 7V4h6v3"],
    zoomIn: ["M12 5v14", "M5 12h14"],
    zoomOut: ["M5 12h14"],
    fit: ["M4 9V4h5", "M20 9V4h-5", "M4 15v5h5", "M20 15v5h-5"],
  };
  // The only labels buttons may have. "Launch" starts a tool if it is not
  // running and opens it if it has a page.
  const ACTIONS = {
    launch: "Launch",
    stop: "Stop",
    rescan: "Rescan",
    hub: "Hub",
    install: "Install",
    copy: "Copy command",
    refresh: "Refresh",
    reset: "Reset",
    run: "Run",
    check: "Check",
    suggest: "Suggest",
    generate: "Generate",
    clear: "Clear",
    back: "Back",
    open: "Open",
    save: "Save",
    terminal: "Terminal",
    theme: "Theme",
    test: "Test",
    send: "Send",
    updates: "Check for updates",
    updateNow: "Update now",
    later: "Remind me later",
    newSession: "New session",
    start: "Start",
    add: "Add",
    edit: "Edit",
    remove: "Remove",
  };

  function icon(name) {
    const svg = document.createElementNS(NS, "svg");
    svg.setAttribute("viewBox", "0 0 24 24");
    svg.setAttribute("width", "14");
    svg.setAttribute("height", "14");
    svg.setAttribute("fill", "none");
    svg.setAttribute("stroke", "currentColor");
    svg.setAttribute("stroke-width", "2");
    svg.setAttribute("stroke-linecap", "round");
    svg.setAttribute("stroke-linejoin", "round");
    svg.setAttribute("aria-hidden", "true");
    svg.setAttribute("focusable", "false");
    svg.classList.add("kit-icon");
    for (const d of PATHS[name] || []) {
      const p = document.createElementNS(NS, "path");
      p.setAttribute("d", d);
      svg.append(p);
    }
    return svg;
  }

  // decorate sets the text of an existing button or link to the action's
  // label with its icon after it. aria-label names the tool where there are
  // several buttons with the same text.
  // label overrides the default text where the button says something more
  // specific ("Save & use", "Theme: Dark"); the icon still comes after it.
  function decorate(node, action, subject, label) {
    const text = label || ACTIONS[action];
    node.replaceChildren(text, icon(action));
    if (subject) node.setAttribute("aria-label", text + " " + subject);
    return node;
  }

  // iconOnly is for small controls (zoom): the icon alone, named by aria-label.
  function iconOnly(node, action, name) {
    node.replaceChildren(icon(action));
    node.setAttribute("aria-label", name);
    node.title = name;
    return node;
  }

  function button(action, subject, onclick, label) {
    const b = document.createElement("button");
    b.type = "button";
    b.className = "btn secondary";
    decorate(b, action, subject, label);
    if (onclick) b.onclick = onclick;
    return b;
  }

  function link(action, subject, href, label) {
    const a = document.createElement("a");
    a.className = "btn secondary";
    a.href = href;
    a.target = "_blank";
    a.rel = "noopener noreferrer";
    return decorate(a, action, subject, label);
  }

  // toast shows a short message as a pill in the bottom corner. One at a time;
  // screen readers hear it through the live region.
  let toastEl, toastTimer;
  function toast(text, isError) {
    if (!toastEl) {
      const style = document.createElement("style");
      style.textContent =
        ".kit-toast{position:fixed;right:20px;bottom:20px;z-index:1000;display:inline-flex;align-items:center;gap:8px;" +
        "max-width:min(420px,calc(100vw - 40px));padding:8px 14px;border-radius:999px;font:13px/1.4 system-ui,sans-serif;" +
        "background:var(--fg,#f2f2f2);color:var(--bg,#111);box-shadow:0 4px 16px rgba(0,0,0,.3);" +
        "opacity:0;transform:translateY(8px);transition:opacity .15s,transform .15s;pointer-events:none}" +
        ".kit-toast.show{opacity:1;transform:none}.kit-toast.error{background:#b3261e;color:#fff}" +
        ".kit-toast span{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}" +
        "@media (prefers-reduced-motion:reduce){.kit-toast{transition:none}}";
      document.head.append(style);
      toastEl = document.createElement("div");
      toastEl.className = "kit-toast";
      toastEl.setAttribute("role", "status");
      toastEl.setAttribute("aria-live", "polite");
      document.body.append(toastEl);
    }
    const msg = document.createElement("span");
    msg.textContent = text;
    toastEl.replaceChildren(icon(isError ? "stop" : "check"), msg);
    toastEl.classList.toggle("error", !!isError);
    toastEl.classList.add("show");
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => toastEl.classList.remove("show"), isError ? 4000 : 2000);
  }

  // copy puts text on the clipboard and says so in the toast. what names it,
  // for example "Command" or "Prompt".
  // It copies within the click first (a hidden field and execCommand), which
  // answers at once; the async clipboard API is the fallback, with a time
  // limit, because in some browsers it never settles and the chip never came.
  function copyNow(text) {
    const ta = document.createElement("textarea");
    ta.value = text;
    ta.setAttribute("readonly", "");
    ta.style.cssText = "position:fixed;top:0;left:0;width:1px;height:1px;opacity:0;pointer-events:none";
    const had = document.activeElement;
    document.body.append(ta);
    ta.select();
    let ok = false;
    try { ok = document.execCommand("copy"); } catch (e) { ok = false; }
    ta.remove();
    if (had && had.focus) had.focus({ preventScroll: true });
    return ok;
  }
  async function copy(text, what) {
    const done = () => { toast((what || "Text") + " copied"); return true; };
    if (copyNow(text)) return done();
    try {
      await Promise.race([navigator.clipboard.writeText(text),
        new Promise((_, no) => setTimeout(() => no(new Error("the browser did not answer")), 2000))]);
      return done();
    } catch (e) {
      toast("Could not copy: " + e.message, true);
      return false;
    }
  }

  // loader says a service is on its way up: a spinner, how long it has
  // taken (secs since it started, counted on from here), and how long it
  // usually takes. Ticks every second until it leaves the page.
  let loaderStyled = false;
  function loader(name, secs, usual) {
    if (!loaderStyled) {
      loaderStyled = true;
      const style = document.createElement("style");
      style.textContent =
        ".kit-loader{display:inline-flex;align-items:center;gap:8px;min-height:28px;font-size:12px;color:var(--muted,#888);font-variant-numeric:tabular-nums}" +
        ".kit-loader i{flex:none;width:14px;height:14px;border-radius:50%;border:2px solid var(--border,#444);border-top-color:var(--fg,#eee);animation:kit-spin .9s linear infinite}" +
        "@keyframes kit-spin{to{transform:rotate(360deg)}}" +
        "@media (prefers-reduced-motion:reduce){.kit-loader i{animation-duration:3s}}";
      document.head.append(style);
    }
    const box = document.createElement("span");
    box.className = "kit-loader";
    box.setAttribute("role", "status");
    const spin = document.createElement("i");
    spin.setAttribute("aria-hidden", "true");
    const text = document.createElement("span");
    box.append(spin, text);
    const t0 = Date.now() - (secs || 0) * 1000;
    const mmss = (n) => Math.floor(n / 60) + ":" + String(n % 60).padStart(2, "0");
    const about = usual ? (usual >= 90 ? "usually about " + Math.round(usual / 60) + " min" : "usually about " + usual + " s") : "";
    function tick() {
      const n = Math.round((Date.now() - t0) / 1000);
      const parts = [name + " is starting…"];
      if (secs !== undefined && secs !== null && (secs > 0 || n > 0)) parts.push(mmss(n));
      if (about) parts.push(n > usual * 1.5 ? "taking longer than usual (" + about.replace("usually ", "") + ")" : about);
      text.textContent = parts.join(" · ");
    }
    tick();
    let gone = 0; // stop once it has been off the page for a few seconds
    const timer = setInterval(() => {
      if (!box.isConnected) { if (++gone > 3) clearInterval(timer); return; }
      gone = 0;
      tick();
    }, 1000);
    return box;
  }

  window.Kit = { icon, decorate, iconOnly, button, link, toast, copy, loader, ACTIONS };
})();
