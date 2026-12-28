// Graph › bubbles: a folder's knowledge graph as glowing bubbles in an orbit.
// The groups first (size by files); press one to see its files (size by what
// they declare) and the imports between them; press a file to inspect it.
// Plain JS and SVG. pack() is pure, so node --test checks the layout.
(function () {
  const SVG = "http://www.w3.org/2000/svg";

  // pack places circles of the given radii around (cx, cy) without overlap:
  // the biggest in the middle, the rest pulled in and pushed apart until
  // they settle. Deterministic, so a graph always looks the same.
  function pack(radii, cx, cy, bound) {
    const order = radii.map((r, i) => i).sort((a, b) => radii[b] - radii[a] || a - b);
    const pos = new Array(radii.length);
    order.forEach((i, k) => {
      if (k === 0) { pos[i] = { x: cx, y: cy, r: radii[i] }; return; }
      const a = k * 2.399963; // the golden angle spreads them evenly
      const d = radii[order[0]] + radii[i] + 8 + Math.sqrt(k) * 18;
      pos[i] = { x: cx + Math.cos(a) * d, y: cy + Math.sin(a) * d, r: radii[i] };
    });
    for (let it = 0; it < 400; it++) {
      const pull = 0.02 * (1 - it / 400);
      for (const p of pos) { p.x += (cx - p.x) * pull; p.y += (cy - p.y) * pull; }
      for (let i = 0; i < pos.length; i++) {
        for (let j = i + 1; j < pos.length; j++) {
          const a = pos[i], b = pos[j];
          let dx = b.x - a.x, dy = b.y - a.y;
          let dist = Math.hypot(dx, dy);
          const min = a.r + b.r + 6;
          if (dist >= min) continue;
          if (dist < 0.01) { dx = 1; dy = 0; dist = 1; }
          const push = (min - dist) / 2;
          const ux = dx / dist, uy = dy / dist;
          a.x -= ux * push; a.y -= uy * push;
          b.x += ux * push; b.y += uy * push;
        }
      }
      if (bound) {
        for (const p of pos) {
          const dx = p.x - cx, dy = p.y - cy, d = Math.hypot(dx, dy), max = bound - p.r;
          if (d > max && d > 0) { p.x = cx + dx / d * max; p.y = cy + dy / d * max; }
        }
      }
    }
    return pos;
  }

  // radii scales sizes to radii between lo and hi by area.
  function radii(sizes, lo, hi) {
    const max = Math.max(1, ...sizes);
    return sizes.map((s) => lo + (hi - lo) * Math.sqrt(Math.max(0, s) / max));
  }

  // model reads a graph.json (as /api/graph/build writes it) into groups and
  // files with their counts and import links.
  function model(g) {
    const nodes = g.nodes || [];
    const links = g.links || [];
    const files = new Map();
    for (const n of nodes) if (n.kind === "file") files.set(n.id, { id: n.id, label: n.label, file: n.source_file, group: n.community, symbols: 0, out: [], in: [] });
    for (const l of links) {
      if (l.relation === "declares" && files.has(l.source)) files.get(l.source).symbols++;
      if (l.relation === "imports" && files.has(l.source) && files.has(l.target)) {
        files.get(l.source).out.push(l.target);
        files.get(l.target).in.push(l.source);
      }
    }
    const groups = (g.communities || []).map((c) => ({ id: c.id, name: c.name, summary: c.summary || "", folder: c.folder, files: [], symbols: 0, links: 0 }));
    const byGroup = new Map(groups.map((x) => [x.id, x]));
    for (const f of files.values()) {
      const gr = byGroup.get(f.group);
      if (!gr) continue;
      gr.files.push(f);
      gr.symbols += f.symbols;
      gr.links += f.out.filter((t) => files.get(t).group !== f.group).length;
    }
    let imports = 0;
    for (const f of files.values()) imports += f.out.length;
    return { groups: groups.filter((x) => x.files.length), files, imports, symbols: [...files.values()].reduce((n, f) => n + f.symbols, 0) };
  }

  function svgEl(tag, attrs, text) {
    const e = document.createElementNS(SVG, tag);
    for (const k in attrs) e.setAttribute(k, attrs[k]);
    if (text !== undefined) e.textContent = text;
    return e;
  }
  function h(tag, cls, text) {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text !== undefined) e.textContent = text;
    return e;
  }
  const fmt = (n) => n.toLocaleString();

  // render draws into box and calls onSelect(fileId) when a file is pressed.
  function render(box, graph, onSelect) {
    const m = model(graph);
    const W = 1000, H = 640, cx = W / 2, cy = H / 2 + 6, ring = 296;
    const wrap = h("div", "gb");
    const top = h("div", "gb-top");
    const crumb = h("div", "gb-crumb");
    const kicker = h("span", "gb-kicker", "Scope · " + (graph.scope || "."));
    top.append(kicker, crumb);
    const svg = svgEl("svg", { viewBox: "0 0 " + W + " " + H, role: "img", "aria-label": "Knowledge graph of " + (graph.scope || "the project") });
    const defs = svgEl("defs", {});
    defs.innerHTML =
      '<radialGradient id="gb-fill" cx="38%" cy="32%" r="75%"><stop offset="0" stop-color="var(--gb-hi)"/><stop offset=".55" stop-color="var(--gb-mid)"/><stop offset="1" stop-color="var(--gb-lo)"/></radialGradient>' +
      '<radialGradient id="gb-fill2" cx="38%" cy="32%" r="75%"><stop offset="0" stop-color="var(--gb-hi2)"/><stop offset=".6" stop-color="var(--gb-mid2)"/><stop offset="1" stop-color="var(--gb-lo)"/></radialGradient>' +
      '<filter id="gb-glow" x="-50%" y="-50%" width="200%" height="200%"><feGaussianBlur stdDeviation="10" result="b"/><feMerge><feMergeNode in="b"/><feMergeNode in="SourceGraphic"/></feMerge></filter>';
    svg.append(defs);
    const stage = svgEl("g", {});
    svg.append(svgEl("circle", { cx, cy, r: ring, class: "gb-orbit" }), svgEl("circle", { cx, cy, r: ring - 42, class: "gb-orbit faint" }), stage);
    const side = h("aside", "gb-side");
    const stats = h("div", "gb-stats");
    const stat = (label, n) => { const d = h("div", "gb-stat"); d.append(h("span", "", label), h("b", "", fmt(n))); return d; };
    stats.append(stat("Files", m.files.size), stat("Declarations", m.symbols), stat("Imports", m.imports));
    const legend = h("table", "gb-legend");
    wrap.append(top, svg, h("div", "gb-foot"));
    wrap.lastChild.append(side, stats);
    side.append(legend);
    box.replaceChildren(wrap);

    const bubble = (x, y, r, fill, label, sub, onPress, name) => {
      const g = svgEl("g", { class: "gb-bubble", tabindex: "0", role: "button", "aria-label": name });
      g.append(svgEl("circle", { cx: x, cy: y, r, fill: "url(#" + fill + ")", filter: "url(#gb-glow)" }));
      if (r >= 30) {
        g.append(svgEl("text", { x, y: y - (sub ? 4 : -4), class: "gb-label" }, label.length > r / 4.2 ? label.slice(0, Math.max(4, Math.floor(r / 4.2))) + "…" : label));
        if (sub) g.append(svgEl("text", { x, y: y + 14, class: "gb-sub" }, sub));
      }
      g.append(svgEl("title", {}, name));
      g.addEventListener("click", onPress);
      g.addEventListener("keydown", (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); onPress(); } });
      return g;
    };

    function legendRows(rows) {
      legend.replaceChildren(...rows.map(([name, a, b, press]) => {
        const tr = h("tr");
        const btn = h("button", "gb-row", name);
        btn.type = "button";
        btn.onclick = press;
        const td = h("td");
        td.append(btn);
        tr.append(td, h("td", "num", fmt(a)), h("td", "num", fmt(b)));
        return tr;
      }));
      const head = h("tr");
      head.append(h("th", "", "Group"), h("th", "num", "Files"), h("th", "num", "Links"));
      legend.prepend(head);
    }

    function showGroups() {
      crumb.replaceChildren(h("span", "", m.groups.length + " groups · press one to open it"));
      const rs = radii(m.groups.map((x) => x.files.length), 26, 118);
      const pos = pack(rs, cx, cy, ring - 10);
      stage.replaceChildren(...m.groups.map((gr, i) => bubble(pos[i].x, pos[i].y, pos[i].r, i % 3 === 2 ? "gb-fill2" : "gb-fill",
        gr.name, gr.files.length + (gr.files.length === 1 ? " file" : " files"), () => showGroup(gr),
        gr.name + ": " + gr.files.length + " files in " + gr.folder + (gr.summary ? ". " + gr.summary : ""))));
      // a few satellites on the orbit: the most connected files, one press away
      const hubs = [...m.files.values()].sort((a, b) => b.in.length - a.in.length).filter((f) => f.in.length).slice(0, 8);
      hubs.forEach((f, k) => {
        const a = -Math.PI / 2 + (k + 0.5) * (2 * Math.PI / Math.max(hubs.length, 1));
        stage.append(bubble(cx + Math.cos(a) * ring, cy + Math.sin(a) * ring, 9 + Math.min(9, f.in.length), "gb-fill2", f.label, "", () => onSelect(f.id), f.file + ": imported by " + f.in.length));
      });
      legendRows(m.groups.map((gr) => [gr.name, gr.files.length, gr.links, () => showGroup(gr)]));
    }

    function showGroup(gr) {
      const back = h("button", "btn secondary gb-back", "All groups");
      back.type = "button";
      back.onclick = showGroups;
      crumb.replaceChildren(back, h("span", "", gr.name + (gr.summary ? " · " + gr.summary : "")));
      const fs = gr.files;
      const rs = radii(fs.map((f) => f.symbols + 1), 14, fs.length > 30 ? 46 : 70);
      const pos = pack(rs, cx, cy, ring - 10);
      const at = new Map(fs.map((f, i) => [f.id, pos[i]]));
      const lines = svgEl("g", { class: "gb-links" });
      for (const f of fs) for (const t of f.out) {
        const a = at.get(f.id), b = at.get(t);
        if (a && b) lines.append(svgEl("line", { x1: a.x, y1: a.y, x2: b.x, y2: b.y }));
      }
      stage.replaceChildren(lines, ...fs.map((f, i) => bubble(pos[i].x, pos[i].y, pos[i].r, f.out.length || f.in.length ? "gb-fill" : "gb-fill2",
        f.label, f.symbols ? f.symbols + " decl" : "", () => onSelect(f.id),
        f.file + ": " + f.symbols + " declarations, imports " + f.out.length + ", imported by " + f.in.length)));
      legendRows(fs.slice().sort((a, b) => b.symbols - a.symbols).slice(0, 12).map((f) => [f.label, f.symbols, f.in.length + f.out.length, () => onSelect(f.id)]));
      legend.querySelector("th").textContent = "File";
      legend.querySelectorAll("th")[1].textContent = "Decl";
    }

    showGroups();
    return { model: m, showGroups };
  }

  window.GraphBubbles = { render, pack, radii, model };
})();
