// profile-gauge: one value read against labelled zones on a 240° dial.

const SWEEP = 240, START = -210; // degrees, from the left low end clockwise to the right high end

export function model({ min, max, value, zones }) {
  if (!(max > min)) throw new Error("max must be greater than min");
  const clamp = (v) => Math.min(max, Math.max(min, v));
  const angle = (v) => START + ((clamp(v) - min) / (max - min)) * SWEEP;
  let lo = min;
  const bands = zones.map((z) => { const b = { from: lo, to: clamp(z.to), label: z.label, tone: z.tone || "muted" }; lo = b.to; return b; }).filter((b) => b.to > b.from);
  if (lo < max) bands.push({ from: lo, to: max, label: "", tone: "muted" });
  const zoneOf = (v) => bands.find((b) => clamp(v) <= b.to) || bands[bands.length - 1];
  return { bands: bands.map((b) => ({ ...b, a0: angle(b.from), a1: angle(b.to) })), needle: angle(value), zone: zoneOf(value).label, angle, zoneOf };
}

export function render(props, kit) {
  const { esc, num, page } = kit;
  const m = model(props);
  const cx = 160, cy = 150, r = 112;
  const pt = (a, rr) => [cx + rr * Math.cos((a * Math.PI) / 180), cy + rr * Math.sin((a * Math.PI) / 180)];
  const arc = (a0, a1, rr) => { const [x0, y0] = pt(a0, rr), [x1, y1] = pt(a1, rr); return `M${x0.toFixed(1)} ${y0.toFixed(1)}A${rr} ${rr} 0 ${a1 - a0 > 180 ? 1 : 0} 1 ${x1.toFixed(1)} ${y1.toFixed(1)}`; };
  const tone = (t) => `var(--${["ok", "warn", "err", "accent"].includes(t) ? t : "muted"})`;
  const ticks = [0, 0.25, 0.5, 0.75, 1].map((t) => props.min + t * (props.max - props.min));
  const step = (props.max - props.min) / 200;
  const data = { min: props.min, max: props.max, bands: m.bands.map((b) => [b.to, b.label]), unit: props.unit || "", cx, cy, r, START, SWEEP };
  const body = `<div class="fig" role="group" aria-label="${esc(props.label || "Gauge")}">
${props.label ? `<h3>${esc(props.label)}</h3>` : ""}
<svg viewBox="-40 0 400 236" style="max-width:440px;margin:0 auto" role="img" aria-label="A dial gauge from ${num(props.min)} to ${num(props.max)}">
<path d="${arc(START, START + SWEEP, r)}" fill="none" stroke="var(--line)" stroke-width="22"/>
${m.bands.map((b) => `<path d="${arc(b.a0 + 0.6, b.a1 - 0.6, r)}" fill="none" stroke="${tone(b.tone)}" stroke-width="18" opacity=".85"/>`).join("")}
${m.bands.filter((b) => b.label).map((b) => { const [x, y] = pt((b.a0 + b.a1) / 2, r + 18); const side = x < cx - 20 ? "end" : x > cx + 20 ? "start" : "middle"; return `<text x="${x.toFixed(1)}" y="${(y + 4).toFixed(1)}" text-anchor="${side}">${esc(b.label)}</text>`; }).join("")}
${ticks.map((v) => { const a = m.angle(v), [x0, y0] = pt(a, r - 16), [x1, y1] = pt(a, r - 26), [tx, ty] = pt(a, r - 40); return `<line x1="${x0.toFixed(1)}" y1="${y0.toFixed(1)}" x2="${x1.toFixed(1)}" y2="${y1.toFixed(1)}" stroke="var(--muted)" stroke-width="2"/><text x="${tx.toFixed(1)}" y="${(ty + 4).toFixed(1)}" text-anchor="middle" class="muted">${num(v)}</text>`; }).join("")}
<g id="needle" style="transition:transform .25s ease"><line x1="${cx}" y1="${cy}" x2="${cx + r - 30}" y2="${cy}" stroke="var(--fg)" stroke-width="4" stroke-linecap="round"/></g>
<circle cx="${cx}" cy="${cy}" r="9" fill="var(--fg)"/>
<text id="val" x="${cx}" y="${cy + 46}" text-anchor="middle" style="font-size:22px;font-weight:600"></text>
<text id="zone" x="${cx}" y="${cy + 68}" text-anchor="middle" class="muted"></text>
</svg>
<div class="bar"><label for="v" class="hint">Try a value</label><input id="v" type="range" min="${props.min}" max="${props.max}" step="${step}" value="${props.value}"></div>
</div>`;
  const script = `(function(){var D=${JSON.stringify(data)};var s=document.getElementById("v"),nd=document.getElementById("needle");
function ang(v){v=Math.min(D.max,Math.max(D.min,v));return D.START+(v-D.min)/(D.max-D.min)*D.SWEEP}
function zone(v){for(var i=0;i<D.bands.length;i++)if(v<=D.bands[i][0])return D.bands[i][1];return D.bands[D.bands.length-1][1]}
function draw(){var v=+s.value;nd.style.transformOrigin=D.cx+"px "+D.cy+"px";nd.style.transform="rotate("+ang(v)+"deg)";
document.getElementById("val").textContent=(+v.toPrecision(3))+(D.unit?" "+D.unit:"");document.getElementById("zone").textContent=zone(v);s.setAttribute("aria-valuetext",(+v.toPrecision(3))+" "+D.unit+" "+zone(v))}
s.oninput=draw;draw()})()`;
  return page({ title: props.label || "Gauge", body, script });
}
