"use strict";
// Settings › Remotes › Set up remotes: a guided setup, one step at a time, from the secret to a first
// send that is read back. Every field starts empty; what is saved shows only in a status line, never
// in an input, and token values are never shown. What the person types is kept in memory (never in
// localStorage) so Back and Next lose nothing; it is gone on reload or Finish.
(function () {
  // ---- checks, the same words as the server's (storesync.CheckSavedToken, config.CheckURL) ----

  function checkAddress(v, saved) {
    v = (v || "").trim();
    if (!v) return saved ? "" : "Add the address, starting with https://.";
    let u;
    try { u = new URL(v); } catch (e) { return "That is not a full web address: paste it with https:// at the start."; }
    const h = u.hostname.replace(/^\[|\]$/g, "");
    const local = h === "localhost" || /^127\./.test(h) || h === "::1";
    if (u.protocol !== "https:" && !(u.protocol === "http:" && local)) return "Use https://. Plain http:// works only for this computer (localhost).";
    if (u.pathname.length > 1 && !/^\/planner\/?$/.test(u.pathname)) return "Paste only the address (the part up to the first /), not a page on it.";
    return "";
  }

  function checkProject(v, saved) {
    v = (v || "").trim();
    if (!v) return saved ? "" : "Add a project name: how this computer is called there, e.g. your laptop's name.";
    if (!/^[A-Za-z0-9._-]{1,64}$/.test(v)) return "Use 1 to 64 letters, digits, dots, dashes or underscores, no spaces.";
    return "";
  }

  // checkToken is for a token field: kind "store" or "planner". required: nothing saved yet.
  function checkToken(kind, v, required) {
    v = (v || "").trim();
    const name = kind === "store" ? "store token" : "planner sync token";
    if (!v) return kind === "planner" && required ? "Paste the sync token (hsu_…) from the planner's Settings." : "";
    if (/^hs1_/.test(v)) return "That is your secret itself, which never leaves this computer: leave the " + name + " blank" + (kind === "store" ? " and the store signs in with the secret." : " and paste the hsu_… token from the planner's Settings.");
    if (/^hsk1_/.test(v)) return "That is the sessions key: it goes in the planner's Settings › Harness sessions key, not here.";
    if (/^[0-9a-f]{64}$/i.test(v)) return "That is the store hash: it goes on the store's server as HARNESS_STORE_TOKEN_SHA256, never in the harness. " + (kind === "store" ? "Leave the store token blank and the store signs in with your secret." : "Paste the hsu_… token from the planner's Settings.");
    if (kind === "store" && /^hsu_/.test(v)) return "That is a planner sync token (hsu_…), which the store does not accept: leave the store token blank and the store signs in with your secret.";
    if (kind === "planner" && !/^hsu_/.test(v)) return "A planner sync token starts with hsu_. Make one in the planner's Settings and paste it here.";
    return "";
  }

  // plainError turns a Test or Send failure into what to do about it.
  function plainError(kind, msg) {
    msg = String(msg || "").trim();
    if (/answered 401|401 Unauthorized|unauthenticated/i.test(msg)) return kind === "store"
      ? "The store turned the sign-in away (401): its HARNESS_STORE_TOKEN_SHA256 is not your store hash, or the store was not redeployed after you set it. Go back to Prepare the store, copy the hash again, set it and redeploy."
      : "The planner turned the sync token away: make a new sync token in the planner's Settings and paste it.";
    if (/older|answered 404|no \/v1\/sealed/i.test(msg)) return "The " + kind + " answered, but it is an older version that cannot keep sealed sessions (404): redeploy it from master, then test again.";
    if (/connection refused|no such host|dial tcp|timeout|deadline/i.test(msg)) return "Could not reach the " + kind + ": check the address, and that it is deployed and running.";
    if (/bypass|protection|answered 403/i.test(msg)) return "Vercel Deployment Protection stopped the request: add the bypass secret from the project's Settings › Deployment Protection.";
    return msg;
  }

  const STEPS = [
    { id: "secret", label: "Secret" },
    { id: "prep", label: "Prepare the store" },
    { id: "store", label: "Connect the store" },
    { id: "planner", label: "Connect the planner" },
    { id: "key", label: "Planner key" },
    { id: "sync", label: "Sync" },
    { id: "review", label: "Review" },
  ];

  // the typed input and progress, kept for this page only
  let draft = null;
  const fresh = () => ({ at: 0, done: {}, keptCopy: false, prepDone: false, store: {}, planner: {}, plannerSkipped: false, keyDone: false, results: null, readBack: null });

  // open builds the setup into host. onClose runs when it closes, with true after Finish.
  async function open(host, onClose) {
    if (!draft) draft = fresh();
    const post = (url, data) => fetchJSON(url, { method: data === undefined ? "POST" : "PUT", headers: { "Content-Type": "application/json" }, body: data === undefined ? undefined : JSON.stringify(data) });
    const secretAPI = (data) => fetchJSON("/api/secret", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(data) });
    let sec = {}, rem = {};
    const refresh = async () => {
      try { sec = await fetchJSON("/api/secret"); } catch (e) { sec = { error: e.message }; }
      try { rem = await fetchJSON("/api/remotes"); } catch (e) { rem = { error: e.message }; }
    };
    const changed = () => document.dispatchEvent(new Event("remotes-changed"));

    host.replaceChildren();
    const root = el("section", "rs");
    root.setAttribute("aria-label", "Set up remotes");
    const top = el("div", "rs-top");
    const count = el("p", "rs-count");
    count.setAttribute("aria-live", "polite");
    const close = Kit.button("clear", "remotes setup", () => finish(false), "Close");
    top.append(count, close);
    const nav = el("ol", "rs-steps");
    const body = el("div", "rs-body");
    root.append(top, nav, body);
    host.appendChild(root);
    root.addEventListener("keydown", (e) => {
      if (e.key === "Escape" && !e.defaultPrevented && !e.target.closest(".info-tip.open")) { e.preventDefault(); finish(false); }
    });

    function finish(done) {
      if (done) draft = null;
      host.replaceChildren();
      onClose && onClose(done);
    }

    // which steps count as done, from what the server says plus this session's checks
    const isDone = (id) => ({
      secret: !!sec.has && draft.keptCopy,
      prep: draft.prepDone,
      store: !!draft.done.store,
      planner: !!draft.done.planner,
      key: draft.keyDone,
      sync: !!(draft.readBack && draft.readBack.ok),
      review: false,
    })[id];
    const skipped = (id) => (id === "planner" && draft.plannerSkipped) || (id === "key" && !draft.done.planner);
    const reachable = (i) => STEPS.slice(0, i).every((s) => isDone(s.id) || skipped(s.id));

    function go(i, focus = true) {
      draft.at = i;
      render(focus);
    }
    const next = () => { let i = draft.at + 1; while (i < STEPS.length - 1 && skipped(STEPS[i].id)) i++; go(i); };
    // Back lands on a skipped planner step, so it can be filled in after all; it passes over the key
    const back = () => { let i = draft.at - 1; while (i > 0 && STEPS[i].id === "key" && skipped("key")) i--; go(Math.max(0, i)); };

    function renderNav() {
      nav.replaceChildren();
      STEPS.forEach((s, i) => {
        const li = el("li", "rs-step");
        const state = i === draft.at ? "active" : isDone(s.id) ? "done" : skipped(s.id) && i < draft.at ? "skipped" : "upcoming";
        li.classList.add("is-" + state);
        const b = el("button", "rs-step-btn");
        b.type = "button";
        const mark = el("span", "rs-mark");
        if (state === "done") mark.appendChild(Kit.icon("check")); else mark.textContent = String(i + 1);
        const name = el("span", "rs-name", s.label);
        b.append(mark, name);
        b.appendChild(el("span", "sr-only", state === "done" ? " (done)" : state === "skipped" ? " (skipped)" : state === "upcoming" ? " (not yet)" : ""));
        if (i === draft.at) b.setAttribute("aria-current", "step");
        b.disabled = i !== draft.at && !reachable(i);
        b.onclick = () => go(i);
        li.appendChild(b);
        nav.appendChild(li);
      });
      count.textContent = "Step " + (draft.at + 1) + " of " + STEPS.length + ": " + STEPS[draft.at].label;
    }

    // ---- building blocks ----
    let heading;
    function frame(title, lead) {
      body.replaceChildren();
      const form = el("form", "rs-form");
      form.noValidate = true;
      heading = el("h3", "rs-title", title);
      heading.tabIndex = -1;
      form.appendChild(heading);
      if (lead) form.appendChild(el("p", "rs-lead", lead));
      body.appendChild(form);
      return form;
    }
    // input makes an empty field with its own message line under it; check runs on blur and change.
    function input(form, o) {
      const i = el("input", "hif-input");
      i.type = o.type || "text";
      i.autocomplete = o.type === "password" ? "new-password" : "off";
      i.spellcheck = false;
      i.autocapitalize = "off";
      if (o.placeholder) i.placeholder = o.placeholder;
      i.value = o.get() || "";
      const f = field(o.label, i);
      f.classList.add("rs-field");
      if (o.help) { const h = el("p", "rs-help", o.help); h.id = i.id + "-help"; f.appendChild(h); }
      const msg = el("p", "rs-msg");
      msg.id = i.id + "-msg";
      msg.setAttribute("aria-live", "polite");
      f.appendChild(msg);
      i.setAttribute("aria-describedby", (o.help ? i.id + "-help " : "") + msg.id);
      const validate = () => {
        const m = o.check ? o.check(i.value) : "";
        i.setAttribute("aria-invalid", m ? "true" : "false");
        say(msg, m, m ? "err" : "");
        return !m;
      };
      i.addEventListener("input", () => { o.set(i.value); if (i.getAttribute("aria-invalid") === "true") validate(); });
      i.addEventListener("blur", () => { if (i.value) validate(); });
      i.addEventListener("change", validate);
      form.appendChild(f);
      return { i, validate };
    }
    function status(form, text, kind) {
      const p = el("p", "rs-status");
      p.setAttribute("aria-live", "polite");
      say(p, text, kind);
      form.appendChild(p);
      return p;
    }
    function checkbox(form, label, get, set, onchange) {
      const wrap = el("label", "rs-check");
      const c = el("input");
      c.type = "checkbox";
      c.checked = get();
      c.onchange = () => { set(c.checked); onchange && onchange(); };
      wrap.append(c, el("span", "", label));
      form.appendChild(wrap);
      return c;
    }
    // reveal shows one derived value read-only, with Copy; fetched only when this step is shown.
    async function reveal(form, what, label) {
      const row = el("div", "rs-reveal");
      const i = el("input", "hif-input mono");
      i.readOnly = true;
      i.spellcheck = false;
      i.value = "…";
      const copy = Kit.button("copy", label, async () => {
        try { await navigator.clipboard.writeText(i.value); Kit.toast("Copied " + label.toLowerCase()); } catch (e) { i.select(); }
      }, "Copy");
      const r = el("div", "vision-row");
      r.append(i, copy);
      row.append(labelFor(label, i), r);
      form.appendChild(row);
      try { i.value = (await secretAPI({ action: "show", what })).value; } catch (e) { i.value = ""; say(status(form, ""), "✗ " + e.message.trim()); }
      return i;
    }
    // actions: Back on the left; the primary and Next on the right. Enter runs the form's submit.
    function actions(form, o) {
      const row = el("div", "rs-actions");
      const left = el("div", "rs-actions-left");
      if (draft.at > 0) left.appendChild(Kit.button("back", "", back, "Back"));
      if (o.skip) left.appendChild(Kit.button("open", "", o.skip, o.skipLabel || "Skip this step"));
      const right = el("div", "rs-actions-right");
      let primary = null;
      if (o.primary) {
        primary = Kit.button(o.primaryIcon || "save", "", null, o.primary);
        primary.type = "submit";
        right.appendChild(primary);
      }
      const nx = Kit.button(o.nextIcon || "open", "", null, o.nextLabel || "Next");
      nx.classList.remove("secondary");
      nx.type = o.primary ? "button" : "submit";
      const canNext = o.canNext || (() => true);
      const sync = () => { nx.disabled = !canNext(); if (primary) primary.classList.toggle("secondary", !nx.disabled); };
      // without a primary, Next is the form's submit button and onsubmit moves on (a click that
      // re-rendered first would submit a form no longer in the page)
      if (o.primary) nx.onclick = () => { if (canNext()) (o.next || next)(); };
      right.appendChild(nx);
      row.append(left, right);
      form.appendChild(row);
      form.onsubmit = async (e) => {
        e.preventDefault();
        if (o.primary && !canNext()) {
          primary.disabled = true;
          try { await o.run(); } finally { primary.disabled = false; sync(); }
        } else if (canNext()) (o.next || next)();
      };
      sync();
      return { sync, primary, next: nx };
    }

    // ---- the steps ----
    const steps = {
      secret(form) {
        const has = !!sec.has;
        const st = status(form, !has ? "No secret on this computer yet. Make one, or import the one you use on another computer."
          : "This computer has a secret" + (sec.file ? ", saved at " + sec.file : "") + ".", has ? "ok" : "info");
        if (sec.fileFromEnv) status(form, "The secret file is chosen by HARNESS_SECRET_FILE, exported in the terminal that started the harness. Unset it there if that is not the one you mean.", "warn");
        const shown = el("div", "rs-shown");
        form.appendChild(shown);
        const showSecret = async () => {
          shown.replaceChildren();
          await reveal(shown, "secret", "Secret");
          shown.appendChild(el("p", "rs-help", "Keep this in your password manager. On a new computer, import it here to sign in and open your backups. Lose it and backups made with it cannot be opened."));
        };
        let a;
        if (!has) {
          const make = Kit.button("save", "secret", async () => {
            make.disabled = true;
            try { await secretAPI({ action: "new" }); draft.justMade = true; await refresh(); changed(); document.dispatchEvent(new Event("secret-changed")); render(false); }
            catch (e) { say(st, "✗ " + e.message.trim()); make.disabled = false; }
          }, "Make a secret");
          make.classList.remove("secondary");
          const box = el("details", "rs-import");
          box.appendChild(el("summary", "", "Import a secret from another computer"));
          form.append(make, box);
          const imp = input(box, { label: "Secret from your password manager", type: "password", placeholder: "hs1_…", get: () => draft.importSecret, set: (v) => { draft.importSecret = v; },
            check: (v) => !v.trim() ? "Paste the secret, which starts with hs1_." : /^hs1_[0-9a-f]{64}$/.test(v.trim()) ? "" : "A secret starts with hs1_ and has 64 letters and digits after it." });
          const go = Kit.button("save", "secret", async () => {
            if (!imp.validate()) return imp.i.focus();
            try { await secretAPI({ action: "import", secret: imp.i.value.trim(), replace: false }); draft.importSecret = ""; draft.keptCopy = true; await refresh(); changed(); document.dispatchEvent(new Event("secret-changed")); render(false); }
            catch (e) { say(st, "✗ " + e.message.trim()); }
          }, "Import");
          box.appendChild(go);
        } else if (draft.justMade) {
          showSecret(); // shown once, right after it is made; after that only when asked
        } else {
          const sh = Kit.button("history", "secret", () => { sh.remove(); showSecret(); }, "Show secret to copy it");
          form.insertBefore(sh, shown);
        }
        if (has) checkbox(form, "I keep a copy of this secret in my password manager.", () => draft.keptCopy, (v) => { draft.keptCopy = v; }, () => { a.sync(); renderNav(); });
        a = actions(form, { canNext: () => !!sec.has && draft.keptCopy });
      },

      async prep(form) {
        const ol = el("ol", "rs-list");
        for (const t of [
          "Open the store's project on Vercel, then Settings › Environment Variables.",
          "Add HARNESS_STORE_TOKEN_SHA256 with the store hash below as its value. The store keeps only this hash, so it holds nothing it could sign in with.",
          "Redeploy the store, so it reads the new value.",
          "If the project has Deployment Protection on, copy its Protection Bypass for Automation secret: you paste it in the next step.",
        ]) ol.appendChild(el("li", "", t));
        form.appendChild(ol);
        if (!sec.has) { status(form, "Make or import a secret first: the store hash is made from it.", "warn"); actions(form, { canNext: () => false }); return; }
        await reveal(form, "store-hash", "Store hash");
        let a;
        checkbox(form, "I set it and redeployed.", () => draft.prepDone, (v) => { draft.prepDone = v; }, () => { a.sync(); renderNav(); });
        a = actions(form, { canNext: () => draft.prepDone });
      },

      store(form) { remote(form, "store"); },
      planner(form) { remote(form, "planner"); },

      async key(form) {
        await reveal(form, "sessions-key", "Sessions key");
        const ol = el("ol", "rs-list");
        for (const t of ["Open the planner, then Settings › Harness sessions key.", "Paste the sessions key and save. It opens your sealed session summaries there, in your browser, and nothing else."]) ol.appendChild(el("li", "", t));
        form.appendChild(ol);
        let a;
        checkbox(form, "I pasted it in the planner.", () => draft.keyDone, (v) => { draft.keyDone = v; }, () => { a.sync(); renderNav(); });
        a = actions(form, { canNext: () => draft.keyDone });
      },

      sync(form) {
        const s = rem.store;
        const sl = (s && s.sealed) || {};
        const every = el("select", "hif-select");
        for (const [v, t] of [["off", "Only when I send"], ["15m", "Every 15 minutes"], ["", "Every hour"], ["6h", "Every 6 hours"], ["24h", "Every 24 hours"]]) {
          const o = el("option", "", t); o.value = v; every.appendChild(o);
        }
        every.value = s && ["off", "15m", "", "6h", "24h"].includes(s.every || "") ? (s.every || "") : "";
        const ef = field("Send to the store", every);
        ef.classList.add("rs-field");
        form.appendChild(ef);
        const est = el("p", "rs-msg");
        est.setAttribute("aria-live", "polite");
        ef.appendChild(est);
        every.onchange = async () => {
          try { rem = await post("/api/remotes", { kind: "store", every: every.value }); changed(); say(est, "✓ Saved: " + every.options[every.selectedIndex].text.toLowerCase() + "."); }
          catch (e) { say(est, "✗ " + e.message.trim()); }
        };
        if (!sl.on) status(form, "Sessions are sealed only with a secret: go back to step 1.", "warn");
        const res = el("ul", "rs-results");
        res.setAttribute("aria-live", "polite");
        const item = (ok, text) => { const li = el("li", ""); say(li, (ok ? "✓ " : "✗ ") + text); return li; };
        const show = () => {
          res.replaceChildren();
          const r = draft.results;
          if (r) {
            if (r.busy) { const li = el("li"); say(li, r.busy); res.appendChild(li); }
            if (r.sessions !== undefined || r.sessionsError) res.appendChild(item(!r.sessionsError, r.sessionsError ? "Sessions: " + plainError("store", r.sessionsError) : "Sessions: " + r.sessions + " sealed and sent to the store."));
            if (r.backup || r.backupError) res.appendChild(item(!r.backupError, r.backupError ? "Backup: " + plainError("store", r.backupError) : r.backup.skipped ? "Backup: nothing changed since the last one." : "Backup: encrypted and sent."));
            if (r.planner !== undefined || r.plannerError) res.appendChild(item(!r.plannerError, r.plannerError ? "Planner: " + plainError("planner", r.plannerError) : "Planner: " + r.planner + " session(s) sent."));
          }
          const b = draft.readBack;
          if (b) res.appendChild(b.busy ? (() => { const li = el("li"); say(li, b.busy); return li; })() : item(b.ok, b.text));
          if (!res.children.length) { const li = el("li", "rs-empty", "Nothing sent yet. Send now, then read it back to check the store returns it."); res.appendChild(li); }
        };
        form.appendChild(res);
        show();
        const btns = el("div", "vision-row rs-sync-btns");
        const sendNow = Kit.button("send", "to the store", async () => {
          sendNow.disabled = readBack.disabled = true;
          draft.results = { busy: "Sending backups and sessions…" }; draft.readBack = null; show();
          try { draft.results = await fetchJSON("/api/remotes/send", { method: "POST" }); } catch (e) { draft.results = { sessionsError: e.message }; }
          await refresh(); changed(); show(); renderNav(); a.sync();
          sendNow.disabled = readBack.disabled = !sl.on;
        }, "Send now");
        const readBack = Kit.button("history", "from the store", async () => {
          readBack.disabled = true;
          draft.readBack = { busy: "Reading back from the store…" }; show();
          try {
            const o = await fetchJSON("/api/remotes/sessions");
            const t = o.summary.totals;
            draft.readBack = { ok: true, text: "Read back: the store returned " + t.sessions + " session(s), opened here with your secret, made " + new Date(o.summary.made).toLocaleString() + "." };
          } catch (e) { draft.readBack = { ok: false, text: "Read back: " + plainError("store", e.message) }; }
          show(); renderNav(); a.sync();
          readBack.disabled = false;
        }, "Read back");
        sendNow.disabled = readBack.disabled = !sl.on || !s;
        btns.append(sendNow, readBack);
        if (rem.planner) {
          const ps = Kit.button("send", "to the planner", async () => {
            ps.disabled = true;
            draft.results = Object.assign({}, draft.results, { busy: "Sending sessions to the planner…", planner: undefined, plannerError: undefined }); show();
            try { const st = await fetchJSON("/api/planner", { method: "POST" }); draft.results.planner = st.sent; } catch (e) { draft.results.plannerError = e.message; }
            delete draft.results.busy; show(); ps.disabled = false;
          }, "Send sessions now");
          btns.appendChild(ps);
        }
        form.appendChild(btns);
        const a = actions(form, { canNext: () => !!(draft.readBack && draft.readBack.ok) });
        if (draft.results && draft.results.busy) draft.results = null;
      },

      review(form) {
        const dl = el("dl", "rs-review");
        const when = (t) => t ? new Date(t).toLocaleString() : "never";
        const row = (term, value, step) => {
          const dt = el("dt", "", term);
          const dd = el("dd", "");
          dd.appendChild(el("span", "", value));
          if (step !== undefined) {
            const e = el("button", "rs-edit", "Edit");
            e.type = "button";
            e.setAttribute("aria-label", "Edit " + term.toLowerCase());
            e.onclick = () => go(step);
            dd.appendChild(e);
          }
          dl.append(dt, dd);
        };
        row("Secret", sec.has ? "On this computer" + (sec.file ? " (" + sec.file + ")" : "") : "Not set", 0);
        const s = rem.store;
        row("Store", s ? s.url + " as " + s.project : "Not set", 2);
        if (s) {
          row("Store sign-in", (s.tokenFrom === "secret" ? "Made from your secret" : s.tokenFrom === "exported" ? "Exported in the terminal" : s.tokenFrom === "saved" ? "A saved token" : "Missing") + (s.bypass ? ", with a Vercel bypass" : ""));
          const sched = { off: "Only when you send", "15m": "Every 15 minutes", "": "Every hour", "6h": "Every 6 hours", "24h": "Every 24 hours" }[s.every || ""] || s.every;
          row("Schedule", sched, 5);
          const sl = s.sealed || {};
          row("Last send", "Sessions " + when(sl.at) + ", backup " + when(sl.backupAt));
        }
        const p = rem.planner;
        row("Planner", p ? p.url + " as " + p.project + (p.token ? ", sync token saved" : ", no sync token") : "Skipped", 3);
        form.appendChild(dl);
        status(form, "Tokens are kept on this computer only and are never shown here. Change anything later in the Remotes card, or run this setup again.", "info");
        actions(form, { nextLabel: "Finish", nextIcon: "check", next: () => { Kit.toast("Remotes set up"); finish(true); } });
      },
    };

    // remote is the store and planner steps: empty fields, the saved state in a line above them,
    // then one action that saves and tests. Next only after a passing test.
    function remote(form, kind) {
      const saved = rem[kind];
      const d = draft[kind];
      const name = kind === "store" ? "store" : "planner";
      const line = !saved ? "Nothing saved yet." : "Saved: " + saved.url + " as " + saved.project
        + (kind === "store" ? " · signs in " + (saved.tokenFrom === "secret" ? "with your secret" : saved.tokenFrom === "exported" ? "with an exported token" : saved.token ? "with a saved token" : "with nothing yet") : " · sync token " + (saved.token ? "saved" : "missing"))
        + (saved.bypass ? " · bypass saved" : "") + ". Leave a field empty to keep it.";
      status(form, line, saved ? "info" : "");
      const fields = el("div", "rs-fields");
      form.appendChild(fields);
      const url = input(fields, { label: kind === "store" ? "Store address" : "Planner address", type: "url", placeholder: "https://…", get: () => d.url, set: (v) => { d.url = v; draft.done[kind] = false; a.sync(); renderNav(); }, check: (v) => checkAddress(v, saved) });
      const proj = input(fields, { label: "Project name there", placeholder: saved ? "leave empty to keep" : "e.g. work-laptop", help: "How this computer is named on the " + name + ".", get: () => d.project, set: (v) => { d.project = v; draft.done[kind] = false; a.sync(); renderNav(); }, check: (v) => checkProject(v, saved) });
      const tok = input(fields, kind === "store"
        ? { label: "Store token (leave empty)", type: "password", placeholder: "made from your secret", help: "Leave this empty: the sign-in token is made from your secret, and matches the hash you set on the store. Only fill it to use a token of your own.", get: () => d.token, set: (v) => { d.token = v; draft.done[kind] = false; a.sync(); }, check: (v) => checkToken("store", v, false) }
        : { label: "Sync token", type: "password", placeholder: saved && saved.token ? "saved · leave empty to keep" : "hsu_…", help: "Make it in the planner's Settings. It starts with hsu_.", get: () => d.token, set: (v) => { d.token = v; draft.done[kind] = false; a.sync(); }, check: (v) => checkToken("planner", v, !(saved && saved.token)) });
      const byp = input(fields, { label: "Vercel bypass secret (optional)", type: "password", placeholder: saved && saved.bypass ? "saved · leave empty to keep" : "only if Deployment Protection is on", get: () => d.bypass, set: (v) => { d.bypass = v; draft.done[kind] = false; a.sync(); } });
      const st = status(form, draft.done[kind] ? "✓ Saved and tested: the " + name + " answered and took the token." : "", "");
      const a = actions(form, {
        primary: "Save and test", primaryIcon: "test",
        skip: kind === "planner" ? () => { draft.plannerSkipped = true; draft.done.planner = false; go(STEPS.findIndex((s) => s.id === "sync")); } : null,
        skipLabel: "Skip: no planner",
        canNext: () => !!draft.done[kind],
        run: async () => {
          const bad = [url, proj, tok].filter((f) => !f.validate());
          if (bad.length) { bad[0].i.focus(); return; }
          say(st, "Saving and testing…");
          try {
            rem = await post("/api/remotes", { kind, url: url.i.value.trim(), project: proj.i.value.trim(), token: tok.i.value.trim(), bypass: byp.i.value.trim() });
          } catch (e) { say(st, "✗ Not saved: " + e.message.trim()); return; }
          d.token = d.bypass = ""; tok.i.value = byp.i.value = ""; // saved now: nothing secret stays in memory
          changed();
          try {
            await fetchJSON("/api/remotes/test?kind=" + kind, { method: "POST" });
            draft.done[kind] = true;
            if (kind === "planner") draft.plannerSkipped = false;
            await render(false);
            body.querySelector(".rs-actions-right .btn:not(.secondary)")?.focus();
          } catch (e) {
            draft.done[kind] = false;
            say(st, "✗ Saved, but the test failed. " + plainError(kind, e.message));
            renderNav();
          }
        },
      });
    }

    async function render(focus) {
      renderNav();
      const s = STEPS[draft.at];
      const form = frame(s.label, {
        secret: "One secret signs this computer in to the store and encrypts what it sends. It never leaves this computer.",
        prep: "Tell the store which sign-in to accept. You do this once, on the store's server.",
        store: "Where encrypted backups and sealed sessions go.",
        planner: "Optional: where agent session totals go (tokens, cost and checks; no code or conversations).",
        key: "The planner opens your sealed sessions with this key, in your browser.",
        sync: "Send once now and read it back, so you know the round trip works.",
        review: "What is set up. Edit any part, or finish.",
      }[s.id]);
      await steps[s.id](form);
      if (focus) heading.focus();
    }

    await refresh();
    // start at the first step that is not done
    if (!draft.at) { let i = 0; while (i < STEPS.length - 1 && (isDone(STEPS[i].id) || skipped(STEPS[i].id))) i++; draft.at = i; }
    await render(true);
  }

  const api = { open, checkAddress, checkProject, checkToken, plainError, STEPS };
  if (typeof window !== "undefined") window.RemoteSetup = api;
  if (typeof module !== "undefined") module.exports = api;
})();
