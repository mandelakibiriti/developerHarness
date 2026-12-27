// descent-bench: gradient descent on any f(x), step by step.
// model() does all the numbers (tested); render() only draws and replays them.

export function model({ f, from, to, x0, rate, steps = 12 }, { parseExpr }) {
  const fn = parseExpr(f);
  if (!(to > from)) throw new Error("to must be greater than from");
  const slope = (x) => { const h = 1e-5 * Math.max(1, Math.abs(x)); return (fn(x + h) - fn(x - h)) / (2 * h); };
  const samples = [];
  for (let i = 0; i <= 160; i++) {
    const x = from + ((to - from) * i) / 160, y = fn(x);
    if (Number.isFinite(y)) samples.push([x, y]);
  }
  if (samples.length < 2) throw new Error("f(x) is not finite on the range");
  const iterates = [];
  let x = x0, diverged = false;
  for (let i = 0; i <= steps; i++) {
    const y = fn(x), g = slope(x);
    if (!Number.isFinite(y) || !Number.isFinite(g) || Math.abs(x - (from + to) / 2) > 50 * (to - from)) { diverged = true; break; }
    iterates.push({ i, x, y, slope: g });
    x = x - rate * g;
  }
  const ys = samples.map((s) => s[1]);
  return { samples, iterates, diverged, yMin: Math.min(...ys), yMax: Math.max(...ys) };
}

export function render(props, kit) {
  const { esc, num, page } = kit;
  const m = model(props, kit);
  const W = 640, H = 340, L = 46, R = 16, T = 18, B = 34;
  const sx = (x) => L + ((x - props.from) / (props.to - props.from)) * (W - L - R);
  const pad = (m.yMax - m.yMin) * 0.08 || 1;
  const y0 = m.yMin - pad, y1 = m.yMax + pad;
  const sy = (y) => T + (1 - (y - y0) / (y1 - y0)) * (H - T - B);
  const path = m.samples.map(([x, y], i) => (i ? "L" : "M") + sx(x).toFixed(1) + " " + sy(y).toFixed(1)).join("");
  const ticks = [0, 0.25, 0.5, 0.75, 1].map((t) => props.from + t * (props.to - props.from));
  const data = { it: m.iterates.map((p) => [p.x, p.y, p.slope]), from: props.from, to: props.to, y0, y1, W, H, L, R, T, B, rate: props.rate, diverged: m.diverged };
  const body = `<div class="fig" role="group" aria-label="${esc(props.label || "Gradient descent")}">
${props.label ? `<h3>${esc(props.label)}</h3>` : ""}
<svg viewBox="0 0 ${W} ${H}" style="max-width:760px" role="img" aria-label="The curve f(x) = ${esc(props.f)} with the ball at the current step">
<line x1="${L}" y1="${H - B}" x2="${W - R}" y2="${H - B}" stroke="var(--line)"/>
${ticks.map((x) => `<line x1="${sx(x)}" y1="${H - B}" x2="${sx(x)}" y2="${H - B + 4}" stroke="var(--line)"/><text x="${sx(x)}" y="${H - B + 17}" text-anchor="middle" class="muted">${num(x)}</text>`).join("")}
<text x="${W - R}" y="${H - 4}" text-anchor="end" class="muted">x</text>
<text x="${L - 8}" y="${T + 4}" text-anchor="end" class="muted">f(x)</text>
<path d="${path}" fill="none" stroke="var(--accent)" stroke-width="2.5"/>
<g id="trail"></g>
<line id="tan" stroke="var(--warn)" stroke-width="2" stroke-linecap="round"/>
<circle id="ball" r="8" fill="var(--fg)" stroke="var(--bg)" stroke-width="2"/>
</svg>
<div class="bar"><button type="button" id="step">Step ▸</button><button type="button" id="run">Run ▶</button><button type="button" id="reset">Reset ↺</button></div>
<p class="readout" id="out" aria-live="polite"></p>
<p class="hint">f(x) = ${esc(props.f)} · start x = ${num(props.x0)} · learning rate α = ${num(props.rate)} · each step: x ← x − α·f′(x)</p>
</div>`;
  const script = `(function(){var D=${JSON.stringify(data)};var k=0,timer=null,ns="http://www.w3.org/2000/svg";
function sx(x){return D.L+(x-D.from)/(D.to-D.from)*(D.W-D.L-D.R)}function sy(y){return D.T+(1-(y-D.y0)/(D.y1-D.y0))*(D.H-D.T-D.B)}
function cl(v,a,b){return Math.max(a,Math.min(b,v))}function n(v){return +(+v).toPrecision(4)}
var ball=document.getElementById("ball"),tan=document.getElementById("tan"),trail=document.getElementById("trail"),out=document.getElementById("out");
function draw(){var p=D.it[k],x=p[0],y=p[1],g=p[2];ball.setAttribute("cx",cl(sx(x),D.L,D.W-D.R));ball.setAttribute("cy",cl(sy(y),D.T,D.H-D.B));
var dx=(D.to-D.from)*0.09;tan.setAttribute("x1",sx(x-dx));tan.setAttribute("y1",sy(y-g*dx));tan.setAttribute("x2",sx(x+dx));tan.setAttribute("y2",sy(y+g*dx));
trail.innerHTML="";for(var i=0;i<k;i++){var c=document.createElementNS(ns,"circle");c.setAttribute("cx",cl(sx(D.it[i][0]),D.L,D.W-D.R));c.setAttribute("cy",cl(sy(D.it[i][1]),D.T,D.H-D.B));c.setAttribute("r",3.5);c.setAttribute("fill","var(--muted)");trail.appendChild(c)}
var last=k===D.it.length-1;out.innerHTML="step <b>"+k+"</b> · x = <b>"+n(x)+"</b> · f(x) = <b>"+n(y)+"</b> · slope f′(x) = <b>"+n(g)+"</b>"+(last?(D.diverged?" · the steps grew until x left the range: the rate is too large":" · done"):" · next x = "+n(x-D.rate*g))}
function step(){if(k<D.it.length-1){k++;draw()}else stop()}function stop(){clearInterval(timer);timer=null;document.getElementById("run").textContent="Run ▶"}
document.getElementById("step").onclick=function(){stop();step()};
document.getElementById("run").onclick=function(){if(timer){stop();return}if(k>=D.it.length-1)k=0;this.textContent="Pause ■";timer=setInterval(step,matchMedia("(prefers-reduced-motion: reduce)").matches?900:450)};
document.getElementById("reset").onclick=function(){stop();k=0;draw()};draw()})()`;
  const css = "@media (max-width:560px){svg text{font-size:22px}}"; // the drawing scales down; keep its labels readable
  return page({ title: props.label || "Descent bench", css, body, script });
}
