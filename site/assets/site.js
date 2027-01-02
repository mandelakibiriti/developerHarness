// Theme toggle and copy buttons. The page works without this file.
(function () {
  var root = document.documentElement;
  var btn = document.querySelector(".theme-btn");
  function label() {
    if (!btn) return;
    var dark = root.dataset.theme === "dark";
    btn.setAttribute("aria-label", dark ? "Switch to light theme" : "Switch to dark theme");
    document.querySelectorAll('meta[name="theme-color"]').forEach(function (m) { m.content = dark ? "#09090b" : "#ffffff"; });
  }
  if (btn) {
    btn.hidden = false;
    label();
    btn.addEventListener("click", function () {
      root.dataset.theme = root.dataset.theme === "dark" ? "light" : "dark";
      try { localStorage.setItem("theme", root.dataset.theme); } catch (e) {}
      label();
    });
  }
  var mq = matchMedia("(prefers-color-scheme: dark)");
  mq.addEventListener("change", function (e) {
    var saved = null;
    try { saved = localStorage.getItem("theme"); } catch (err) {}
    if (!saved) { root.dataset.theme = e.matches ? "dark" : "light"; label(); }
  });

  function textOf(pre) {
    var c = pre.cloneNode(true);
    c.querySelectorAll(".c, .p").forEach(function (n) { n.remove(); });
    return c.textContent.split("\n").map(function (l) { return l.replace(/\s+$/, ""); }).filter(Boolean).join("\n") + "\n";
  }
  function fallback(text) {
    var t = document.createElement("textarea");
    t.value = text; t.setAttribute("readonly", ""); t.className = "visually-hidden";
    document.body.appendChild(t); t.select();
    var ok = false;
    try { ok = document.execCommand("copy"); } catch (e) {}
    t.remove();
    return ok ? Promise.resolve() : Promise.reject();
  }
  document.querySelectorAll(".code").forEach(function (box) {
    var pre = box.querySelector("pre");
    var b = box.querySelector(".copy");
    if (!pre || !b) return;
    var text = b.querySelector(".copy-text");
    var live = box.querySelector(".copy-status");
    b.hidden = false;
    b.addEventListener("click", function () {
      var s = textOf(pre);
      var p = navigator.clipboard && window.isSecureContext ? navigator.clipboard.writeText(s) : fallback(s);
      p.catch(function () { return fallback(s); }).then(function () {
        b.dataset.state = "done"; text.textContent = "Copied";
        if (live) live.textContent = "Copied to the clipboard";
      }, function () {
        text.textContent = "Select and copy";
        if (live) live.textContent = "Could not copy. Select the text and copy it.";
      }).then(function () {
        clearTimeout(b._t);
        b._t = setTimeout(function () { b.dataset.state = ""; text.textContent = "Copy"; if (live) live.textContent = ""; }, 2000);
      });
    });
  });

  // Tab tour: steps through the tabs while in view; a hover, focus or tap shows that tab instead.
  var tour = document.querySelector("[data-tour]");
  if (tour) {
    var tabs = Array.prototype.slice.call(tour.querySelectorAll(".tour-tab"));
    var panel = tour.querySelector(".tour-panel");
    var play = tour.querySelector(".tour-play");
    var ms = 3500, at = -1, timer = null, inside = false, seen = false;
    var paused = matchMedia("(prefers-reduced-motion: reduce)").matches;
    function el(tag, cls, text) { var n = document.createElement(tag); if (cls) n.className = cls; n.textContent = text; return n; }
    function show(k) {
      at = k;
      tabs.forEach(function (t, n) { if (n === k) t.setAttribute("aria-current", "true"); else t.removeAttribute("aria-current"); });
      var t = tabs[k];
      panel.replaceChildren(
        el("p", "tour-kicker", t.closest(".tour-group").querySelector(".tour-group-name").textContent),
        el("h4", "", t.querySelector(".tour-name").textContent),
        el("p", "", t.querySelector(".tour-what").textContent),
        el("p", "tour-when", t.querySelector(".tour-when").textContent));
    }
    function hint() {
      at = -1;
      tabs.forEach(function (t) { t.removeAttribute("aria-current"); });
      panel.replaceChildren(el("p", "tour-hint", "Hover over or tap a tab to see what it does."));
    }
    function stop() { clearInterval(timer); timer = null; tour.classList.remove("is-running"); }
    function run() {
      stop();
      if (paused || inside || !seen) return;
      show(at < 0 ? 0 : at);
      tour.classList.add("is-running");
      timer = setInterval(function () { show((at + 1) % tabs.length); }, ms);
    }
    function label() { play.textContent = paused ? "Play tour" : "Pause tour"; }
    function enter(k) { inside = true; stop(); show(k); }
    function leave() { inside = false; if (paused) hint(); else run(); }
    tour.classList.add("is-live");
    tour.style.setProperty("--tour-ms", ms + "ms");
    play.hidden = false; label();
    tabs.forEach(function (t, n) {
      t.addEventListener("mouseenter", function () { enter(n); });
      t.addEventListener("focus", function () { enter(n); });
      t.addEventListener("click", function () { paused = true; label(); enter(n); });
    });
    tour.querySelector(".tour-rail").addEventListener("mouseleave", leave);
    tour.addEventListener("focusout", function (e) { if (!tour.contains(e.relatedTarget)) leave(); });
    play.addEventListener("click", function () { paused = !paused; label(); inside = false; if (paused) { stop(); hint(); } else run(); });
    if ("IntersectionObserver" in window) {
      new IntersectionObserver(function (es) { seen = es[0].isIntersecting; if (seen) run(); else stop(); }, { threshold: 0.4 }).observe(tour);
    } else { seen = true; run(); }
  }
})();
