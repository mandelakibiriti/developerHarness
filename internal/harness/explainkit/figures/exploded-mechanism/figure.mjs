// exploded-mechanism: labelled parts stacked bottom-up in isometric view.
// In isometric view a lift in z is a straight move up the screen, so the
// model draws the parts assembled and says how far each one rises when apart;
// the slider only moves them.

const C = Math.cos(Math.PI / 6), S = 0.5;
const iso = (x, y, z) => [(x - y) * C, (x + y) * S - z];

export function model({ parts, gap = 34 }) {
  let z = 0;
  return parts.map((p, i) => {
    const hw = p.w / 2, hd = p.d / 2, z0 = z, z1 = z + p.h;
    z = z1;
    const P = (x, y, zz) => iso(x, y, zz);
    return {
      label: p.label, sub: p.sub || "", tone: p.tone || "light", z0, z1, lift: i * gap,
      top: [P(-hw, -hd, z1), P(hw, -hd, z1), P(hw, hd, z1), P(-hw, hd, z1)],
      left: [P(-hw, hd, z0), P(hw, hd, z0), P(hw, hd, z1), P(-hw, hd, z1)],   // the face toward the viewer on the left (y = +d/2)
      right: [P(hw, -hd, z0), P(hw, hd, z0), P(hw, hd, z1), P(hw, -hd, z1)], // the face toward the viewer on the right (x = +w/2)
      anchor: P(hw, 0, (z0 + z1) / 2),
    };
  });
}

export function render(props, kit) {
  const { esc, num, page } = kit;
  const parts = model(props);
  const t0 = props.explode ?? 0.6;
  const all = parts.flatMap((p) => [...p.top, ...p.left, ...p.right].flatMap(([x, y]) => [[x, y], [x, y - p.lift]]));
  const xs = all.map((q) => q[0]), ys = all.map((q) => q[1]);
  const pad = 14, ROW = 44;
  let minY = Math.min(...ys) - pad, maxY = Math.max(...ys) + pad;
  if (maxY - minY < parts.length * ROW) { const grow = parts.length * ROW - (maxY - minY); minY -= grow / 2; maxY += grow / 2; }
  const labelX = Math.max(...xs) + 36, minX = Math.min(...xs) - pad;
  const W = labelX + 190 - minX, H = maxY - minY;
  // labels in a fixed column, top part first, so they never collide; the leader lines follow the parts
  const rowY = (i) => minY + ROW * (parts.length - 1 - i) + (H - ROW * parts.length) / 2 + ROW / 2;
  const poly = (pts) => pts.map(([x, y]) => x.toFixed(1) + "," + y.toFixed(1)).join(" ");
  const fill = { light: ["var(--part)", "var(--part2)", "var(--part3)"], dark: ["var(--part2)", "var(--part3)", "var(--panel)"], accent: ["color-mix(in srgb,var(--accent) 55%,var(--part))", "color-mix(in srgb,var(--accent) 40%,var(--part2))", "color-mix(in srgb,var(--accent) 30%,var(--part3))"] };
  const solids = parts.map((p) => {
    const [tf, lf, rf] = fill[p.tone] || fill.light;
    return `<g class="part" data-lift="${p.lift}"><polygon points="${poly(p.left)}" fill="${lf}" stroke="var(--line)"/><polygon points="${poly(p.right)}" fill="${rf}" stroke="var(--line)"/><polygon points="${poly(p.top)}" fill="${tf}" stroke="var(--line)"/></g>`;
  });
  const labels = parts.map((p, i) => {
    const y = rowY(i);
    return `<polyline class="lead" data-i="${i}" fill="none" stroke="var(--muted)" stroke-dasharray="3 3"/><circle class="dot" data-i="${i}" r="3" fill="var(--fg)"/>
<text x="${labelX}" y="${y.toFixed(1)}"><tspan x="${labelX}" dy="-0.2em" style="font-weight:600">${i + 1}. ${esc(p.label)}</tspan>${p.sub ? `<tspan x="${labelX}" dy="1.3em" class="muted">${esc(p.sub)}</tspan>` : ""}</text>`;
  });
  const data = { lx: labelX - 6, a: parts.map((p, i) => [p.anchor[0], p.anchor[1], p.lift, rowY(i)]) };
  const body = `<div class="fig" role="group" aria-label="${esc(props.label || "Exploded view")}">
${props.label ? `<h3>${esc(props.label)}</h3>` : ""}
<svg viewBox="${minX.toFixed(1)} ${minY.toFixed(1)} ${W.toFixed(1)} ${H.toFixed(1)}" style="max-width:600px;margin:0 auto" role="img" aria-label="${esc(parts.length + " parts, bottom to top: " + parts.map((p) => p.label).join(", "))}">
${solids.join("\n")}
${labels.join("\n")}
</svg>
<div class="bar"><label for="t" class="hint">Assembled</label><input id="t" type="range" min="0" max="1" step="0.01" value="${num(t0)}" aria-label="How far apart"><span class="hint">Apart</span></div>
<p class="hint">Bottom to top: ${parts.map((p, i) => `${i + 1}. ${esc(p.label)}`).join(" · ")}</p>
</div>`;
  const script = `(function(){var D=${JSON.stringify(data)};var s=document.getElementById("t"),g=document.querySelectorAll(".part"),l=document.querySelectorAll(".lead"),d=document.querySelectorAll(".dot");
function draw(){var t=+s.value;g.forEach(function(e,i){e.setAttribute("transform","translate(0 "+(-D.a[i][2]*t)+")")});
D.a.forEach(function(a,i){var y=a[1]-a[2]*t,mx=(a[0]+D.lx)/2;l[i].setAttribute("points",a[0]+","+y+" "+mx+","+y+" "+(D.lx-8)+","+a[3]+" "+D.lx+","+a[3]);d[i].setAttribute("cx",a[0]);d[i].setAttribute("cy",y)})}
s.oninput=draw;draw()})()`;
  const css = "@media (max-width:560px){svg text{font-size:17px}}";
  return page({ title: props.label || "Exploded view", css, body, script });
}
