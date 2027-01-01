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
})();
