// "@" picker for prompt boxes: type @ to list project files and folders, pick one,
// and the prompt carries "@path" so the harness reads that content for the model.
(function () {
  // The "@query" being typed at the caret, or null. "@" must start the text or
  // follow whitespace, so emails and pkg@1.2 never open the menu.
  function activeToken(value, caret) {
    const before = value.slice(0, caret);
    const m = /(?:^|\s)@([^\s@]*)$/.exec(before);
    if (!m) return null;
    return { start: caret - m[1].length - 1, query: m[1] };
  }

  // Text with the "@query" at token.start..caret replaced by "@path ".
  function insertMention(value, token, caret, path) {
    return { value: value.slice(0, token.start) + "@" + path + " " + value.slice(caret),
             caret: token.start + path.length + 2 };
  }

  function attach(input) {
    const menu = document.createElement("div");
    menu.className = "mention-menu";
    menu.setAttribute("role", "listbox");
    menu.hidden = true;
    document.body.appendChild(menu);
    input.setAttribute("aria-autocomplete", "list");
    input.title = "Type @ to attach a file or folder";

    let hits = [], sel = 0, token = null, timer = 0, seq = 0;

    function close() { menu.hidden = true; token = null; hits = []; input.removeAttribute("aria-activedescendant"); }

    function place() {
      const r = input.getBoundingClientRect();
      menu.style.left = r.left + "px";
      menu.style.width = Math.min(Math.max(r.width, 280), 520) + "px";
      const below = window.innerHeight - r.bottom > 220;
      menu.style.top = below ? r.bottom + 4 + "px" : "";
      menu.style.bottom = below ? "" : window.innerHeight - r.top + 4 + "px";
    }

    function render() {
      menu.replaceChildren();
      if (!hits.length) {
        const none = document.createElement("div");
        none.className = "mention-empty";
        none.textContent = "No matching files";
        menu.appendChild(none);
      }
      hits.forEach((h, i) => {
        const row = document.createElement("div");
        row.className = "mention-item" + (i === sel ? " active" : "");
        row.id = "mention-opt-" + i;
        row.setAttribute("role", "option");
        row.setAttribute("aria-selected", i === sel ? "true" : "false");
        const kind = document.createElement("span");
        kind.className = "mention-kind";
        kind.textContent = h.is_dir ? "folder" : "file";
        const name = document.createElement("span");
        name.textContent = h.path + (h.is_dir ? "/" : "");
        row.append(name, kind);
        row.addEventListener("mousedown", (e) => { e.preventDefault(); pick(i); });
        menu.appendChild(row);
      });
      if (hits.length) input.setAttribute("aria-activedescendant", "mention-opt-" + sel);
      place();
      menu.hidden = false;
    }

    function pick(i) {
      const h = hits[i];
      if (!h || !token) return close();
      const caret = input.selectionStart;
      const out = insertMention(input.value, token, caret, h.path + (h.is_dir ? "/" : ""));
      input.value = out.value;
      input.setSelectionRange(out.caret, out.caret);
      input.dispatchEvent(new Event("input", { bubbles: true }));
      close();
    }

    async function refresh() {
      token = activeToken(input.value, input.selectionStart);
      if (!token) return close();
      const mine = ++seq;
      clearTimeout(timer);
      timer = setTimeout(async () => {
        try {
          const r = await fetch("/api/mentions?q=" + encodeURIComponent(token ? token.query : ""));
          const d = await r.json();
          if (mine !== seq || !token) return; // a newer keystroke superseded this
          hits = d.hits || [];
          sel = 0;
          render();
        } catch (e) { close(); }
      }, 120);
    }

    input.addEventListener("input", refresh);
    input.addEventListener("click", refresh);
    input.addEventListener("blur", () => setTimeout(close, 120));
    // Capture phase on the target: runs before the box's own Enter-to-send handler.
    input.addEventListener("keydown", (e) => {
      if (menu.hidden) return;
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault();
        if (hits.length) { sel = (sel + (e.key === "ArrowDown" ? 1 : hits.length - 1)) % hits.length; render(); }
      } else if (e.key === "Enter" || e.key === "Tab") {
        if (!hits.length) return close();
        e.preventDefault(); e.stopImmediatePropagation(); pick(sel);
      } else if (e.key === "Escape") {
        e.preventDefault(); close();
      }
    }, true);
    window.addEventListener("resize", () => { if (!menu.hidden) place(); });
  }

  const api = { attach, activeToken, insertMention };
  if (typeof window !== "undefined") window.Mentions = api;
  if (typeof module !== "undefined") module.exports = api;
})();
