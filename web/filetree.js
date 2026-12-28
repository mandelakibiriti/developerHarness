"use strict";

// Project file tree + file-content preview. Loaded after shell.js defines
// window.H = { el, fetchJSON, state, ... }. Exposes window.FileTree.init(el).
(function () {
  const H = window.H;

  // Top-level container, captured at init so the file preview can replace the
  // whole tree (not just a nested .tree-children div) and "back" re-renders
  // from the root.
  let rootEl = null;
  let onOpenCb = null;

  function joinPath(base, name) {
    return base ? base + "/" + name : name;
  }

  function errMsg(err) {
    return err && err.message ? err.message : String(err);
  }

  function renderHint(container, message) {
    container.innerHTML = "";
    container.appendChild(H.el("div", "hint", message));
  }

  // Icons: a folder (open or closed) and a file tinted by its kind.
  const ICONS = {
    folder: "M3 6.5A1.5 1.5 0 0 1 4.5 5h4l2 2h9A1.5 1.5 0 0 1 21 8.5v9a1.5 1.5 0 0 1-1.5 1.5h-15A1.5 1.5 0 0 1 3 17.5z",
    open: "M3 7.5A1.5 1.5 0 0 1 4.5 6h4l2 2h8A1.5 1.5 0 0 1 20 9.5V11H7.2a1.5 1.5 0 0 0-1.4 1L3.6 18H3zM5.6 12.5A1.5 1.5 0 0 1 7 11.5h14.2l-2.3 6.4a1.5 1.5 0 0 1-1.4 1H3.5z",
    file: "M7 3h7l5 5v11.5A1.5 1.5 0 0 1 17.5 21h-10A1.5 1.5 0 0 1 6 19.5v-15A1.5 1.5 0 0 1 7.5 3zM14 3v5h5",
  };
  const KIND = [[/\.(go|js|mjs|cjs|ts|tsx|jsx|py|rs|java|c|h|cpp|sh|rb|swift|kt)$/i, "code"], [/\.(md|txt|rst)$/i, "doc"],
    [/\.(json|ya?ml|toml|xml|lock|mod|sum)$/i, "data"], [/\.(html?|css|svg)$/i, "web"], [/\.(png|jpe?g|gif|webp|ico|pdf)$/i, "media"]];
  function icon(kind, open) {
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("viewBox", "0 0 24 24");
    svg.setAttribute("aria-hidden", "true");
    svg.setAttribute("class", "ti ti-" + kind);
    const path = document.createElementNS("http://www.w3.org/2000/svg", "path");
    path.setAttribute("d", kind === "dir" ? (open ? ICONS.open : ICONS.folder) : ICONS.file);
    svg.append(path);
    return svg;
  }
  const fileKind = (name) => (KIND.find(([re]) => re.test(name)) || [null, "file"])[1];

  function filesUrl(path, mode) {
    const qs = "path=" + encodeURIComponent(path);
    return "/api/files?" + qs + (mode ? "&mode=" + mode : "");
  }

  async function renderTree(container, path) {
    container.innerHTML = "";
    let data;
    try {
      data = await H.fetchJSON(filesUrl(path, ""));
    } catch (err) {
      renderHint(container, errMsg(err));
      return;
    }

    const entries = (data && data.entries) || [];
    if (!entries.length) {
      container.appendChild(H.el("div", "hint", "Empty directory"));
      return;
    }

    for (const entry of entries) {
      if (!entry) continue;
      const name = typeof entry.name === "string" ? entry.name : "";
      const isDir = entry.is_dir === true;
      const childPath = joinPath(path, name);

      const row = H.el("div", "tree-row");
      const tw = H.el("span", "tw", isDir ? "\u25B8" : ""); // ▸ for dirs
      let ic = icon(isDir ? "dir" : fileKind(name), false);
      const label = H.el("span", isDir ? "dir" : "file", name);
      row.append(tw, ic, label);
      row.title = childPath;
      container.appendChild(row);

      if (isDir) {
        const children = H.el("div", "tree-children");
        children.style.display = "none";
        container.appendChild(children);
        let loaded = false;

        row.addEventListener("click", async () => {
          const expanded = children.style.display !== "none";
          if (expanded) {
            children.style.display = "none";
            tw.textContent = "\u25B8";
            ic.replaceWith((ic = icon("dir", false)));
            return;
          }
          children.style.display = "";
          tw.textContent = "\u25BE"; // ▾
          ic.replaceWith((ic = icon("dir", true)));
          if (!loaded) {
            loaded = true;
            await renderTree(children, childPath);
          }
        });
      } else {
        row.addEventListener("click", async () => {
          if (onOpenCb) {
            let data;
            try { data = await H.fetchJSON(filesUrl(childPath, "read")); }
            catch (err) { renderHint(rootEl, errMsg(err)); return; }
            onOpenCb(childPath, data && data.content != null ? String(data.content) : "");
          } else {
            showPreview(childPath);
          }
        });
      }
    }
  }

  async function showPreview(path) {
    let data;
    try {
      data = await H.fetchJSON(filesUrl(path, "read"));
    } catch (err) {
      renderHint(rootEl, errMsg(err));
      return;
    }

    const content =
      data && data.content != null ? String(data.content) : "";
    rootEl.innerHTML = "";

    const back = Kit.decorate(H.el("a", "btn secondary", ""), "back");
    back.href = "#";
    back.addEventListener("click", (e) => {
      e.preventDefault();
      renderTree(rootEl, "");
    });

    const meta = H.el("div", "meta-row muted", path);
    const pre = H.el("pre", "out", content);

    rootEl.appendChild(back);
    rootEl.appendChild(meta);
    rootEl.appendChild(pre);
  }

  window.FileTree = {
    init(containerEl, onOpen) {
      rootEl = containerEl;
      onOpenCb = typeof onOpen === "function" ? onOpen : null;
      renderTree(rootEl, "");
    },
    // refresh redraws the tree from the top, after files were written
    refresh() {
      if (!rootEl) return;
      rootEl.replaceChildren();
      renderTree(rootEl, "");
    },
  };
})();
