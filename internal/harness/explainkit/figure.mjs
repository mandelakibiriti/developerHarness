// figure.mjs: parts of an isometric Diagram placed by the numbers, not by eye.
//
// A model cannot see what it draws, so it should not do the geometry. It names
// a function and the values to show; the harness computes where things go:
//   {"curve": "(x-2)^2", "from": -0.25, "to": 4.25}      the function, as a chain of beams
//   {"label": "Ball", "on": 0, ...a solid}                a solid resting on the curve at x = 0
//   {"label": "Tangent", "tangent": 0, "len": 1.5}         a beam along the slope at x = 0
//   {"label": "Pin", "drop": 0.4}                          a post from the floor up to the curve at x = 0.4
// The curve spans world x −100…100 and z 20…160 at y = 0 (its own "y" moves it),
// so the base, rails and rulers are placed in those units. expand() returns the
// plain seecode spec, the problems, and every placed part with its value, so
// the page can be checked against its own numbers.

// ---- a small, safe expression: x, numbers, + - * / ^, ( ), and a few functions ----
const FN = { sqrt: Math.sqrt, exp: Math.exp, log: Math.log, ln: Math.log, abs: Math.abs, sin: Math.sin, cos: Math.cos, tan: Math.tan, tanh: Math.tanh };
const CONST = { pi: Math.PI, e: Math.E };

export function parseExpr(src) {
  const s = String(src).replace(/\s+/g, "").replace(/\*\*/g, "^").replace(/[−–]/g, "-").replace(/[·×]/g, "*").replace(/²/g, "^2").replace(/³/g, "^3");
  let i = 0;
  const fail = (m) => { throw new Error(m + " at “" + s.slice(i, i + 8) + "”"); };
  const num = () => { const m = /^(\d+\.?\d*|\.\d+)(e[+-]?\d+)?/i.exec(s.slice(i)); if (!m) fail("expected a number"); i += m[0].length; const v = +m[0]; return () => v; };
  const atom = () => {
    if (s[i] === "(") { i++; const e = sum(); if (s[i] !== ")") fail("missing )"); i++; return e; }
    if (/[\d.]/.test(s[i] || "")) return num();
    const m = /^[a-z]+/i.exec(s.slice(i));
    if (!m) fail("unexpected");
    const w = m[0].toLowerCase(); i += m[0].length;
    if (w === "x") return (x) => x;
    if (w in CONST) { const v = CONST[w]; return () => v; }
    if (w in FN) { if (s[i] !== "(") fail(w + " needs ( )"); const a = atom(), f = FN[w]; return (x) => f(a(x)); }
    fail("unknown name " + w);
  };
  const unary = () => { if (s[i] === "-") { i++; const a = unary(); return (x) => -a(x); } if (s[i] === "+") { i++; return unary(); } return pow(); };
  const pow = () => { const a = atom(); if (s[i] === "^") { i++; const b = unary(); return (x) => Math.pow(a(x), b(x)); } return implicit(a); };
  const implicit = (a) => (s[i] === "(" || /[a-z]/i.test(s[i] || "")) ? ((b) => (x) => a(x) * b(x))(pow()) : a; // 2x, 2(x-1)
  const prod = () => { let a = unary(); while (s[i] === "*" || s[i] === "/") { const op = s[i++], l = a, r = unary(); a = op === "*" ? (x) => l(x) * r(x) : (x) => l(x) / r(x); } return a; };
  const sum = () => { let a = prod(); while (s[i] === "+" || s[i] === "-") { const op = s[i++], l = a, r = prod(); a = op === "+" ? (x) => l(x) + r(x) : (x) => l(x) - r(x); } return a; };
  if (!s) fail("empty");
  const f = sum();
  if (i < s.length) fail("unexpected");
  return f;
}

const isNum = (v) => typeof v === "number" && Number.isFinite(v);

export function expand(spec) {
  const problems = [], placed = [];
  if (!spec || !Array.isArray(spec.parts)) return { spec, problems, placed };
  const curveAt = spec.parts.findIndex((p) => p && p.curve !== undefined);
  const uses = spec.parts.some((p) => p && (p.on !== undefined || p.tangent !== undefined || p.drop !== undefined));
  if (curveAt < 0) {
    if (uses) problems.push({ code: "E_CURVE", at: "parts", msg: "a part uses on, tangent or drop but there is no curve part", fix: 'add {"curve": "<f(x)>", "from": a, "to": b}' });
    return { spec, problems, placed };
  }
  const c = spec.parts[curveAt];
  let f;
  try { f = parseExpr(c.curve); } catch (e) {
    problems.push({ code: "E_CURVE", at: `parts[${curveAt}].curve`, msg: e.message, fix: "write f(x) with x, numbers, + - * / ^, ( ) and sqrt, exp, log, abs, sin, cos" });
    return { spec, problems, placed };
  }
  const a = +c.from, b = +c.to;
  if (!isNum(a) || !isNum(b) || !(b > a)) {
    problems.push({ code: "E_CURVE", at: `parts[${curveAt}]`, msg: "the curve needs from < to", fix: 'give "from" and "to" as numbers, the x range to draw' });
    return { spec, problems, placed };
  }
  const n = Math.max(6, Math.min(24, Math.round(+c.n || 14)));
  const xs = Array.from({ length: n + 1 }, (_, k) => a + ((b - a) * k) / n);
  const ys = xs.map(f);
  if (ys.some((v) => !isNum(v))) {
    problems.push({ code: "E_CURVE", at: `parts[${curveAt}].curve`, msg: "f(x) is not a number somewhere between from and to", fix: "narrow the range or fix the formula" });
    return { spec, problems, placed };
  }
  const lo = Math.min(...ys), hi = Math.max(...ys), span = hi - lo || 1;
  const cy = isNum(c.y) ? c.y : 0;
  const X = (x) => ((x - a) / (b - a)) * 200 - 100;
  const Z = (x) => 20 + ((f(x) - lo) / span) * 140;
  const slope = (x) => { const h = (b - a) * 1e-4; return (f(x + h) - f(x - h)) / (2 * h); }; // in f units per x
  const inRange = (x, at, what) => {
    if (!isNum(x) || x < a || x > b) { problems.push({ code: "E_CURVE", at, msg: `${what} = ${x} is outside the curve's range ${a}…${b}`, fix: "use a value inside the range, or widen from/to" }); return false; }
    return true;
  };
  const thick = isNum(c.thick) ? c.thick : 5;
  const parts = [];
  spec.parts.forEach((p, k) => {
    const at = `parts[${k}]`;
    if (k === curveAt) {
      for (let j = 0; j < n; j++) {
        const seg = { from: [X(xs[j]), cy, Z(xs[j])], to: [X(xs[j + 1]), cy, Z(xs[j + 1])], thick };
        if (c.tone) seg.tone = c.tone;
        if (j === Math.floor(n / 2) && c.label) {
          seg.label = c.label;
          if (c.sub) seg.sub = c.sub;
          if (c.focal) seg.focal = true;
        }
        parts.push(seg);
      }
      placed.push({ label: c.label || "", kind: "curve", values: [a, b] });
      return;
    }
    if (!p || (p.on === undefined && p.tangent === undefined && p.drop === undefined)) return parts.push(p);
    const q = { ...p };
    if (p.on !== undefined) {
      delete q.on;
      if (!inRange(p.on, at + ".on", "on")) return;
      Object.assign(q, { x: X(p.on), y: isNum(p.y) ? p.y : cy, z: Z(p.on) + (isNum(p.lift) ? p.lift : 0) });
      if (!isNum(q.w)) q.w = 12; if (!isNum(q.d)) q.d = 12; if (!isNum(q.h)) q.h = 8;
      delete q.lift;
      placed.push({ label: p.label || "", kind: "on", values: [p.on] });
    } else if (p.tangent !== undefined) {
      delete q.tangent; delete q.len;
      if (!inRange(p.tangent, at + ".tangent", "tangent")) return;
      const x = p.tangent, half = (isNum(p.len) ? p.len : (b - a) / 4) / 2;
      const dz = (slope(x) / span) * 140, dx = 200 / (b - a); // world change per x unit
      const ty = isNum(p.y) ? p.y : cy + 9; // just in front of the rail, so the rail does not hide it
      delete q.y;
      Object.assign(q, { from: [X(x) - half * dx, ty, Z(x) - half * dz], to: [X(x) + half * dx, ty, Z(x) + half * dz] });
      if (!isNum(q.thick)) q.thick = 3;
      placed.push({ label: p.label || "", kind: "tangent", values: [x, +slope(x).toFixed(4)] });
    } else {
      delete q.drop;
      if (!inRange(p.drop, at + ".drop", "drop")) return;
      Object.assign(q, { from: [X(p.drop), isNum(p.y) ? p.y : cy, isNum(p.z) ? p.z : 0], to: [X(p.drop), isNum(p.y) ? p.y : cy, Z(p.drop)] });
      delete q.y; delete q.z;
      if (!isNum(q.thick)) q.thick = 2;
      placed.push({ label: p.label || "", kind: "drop", values: [p.drop] });
    }
    parts.push(q);
  });
  return { spec: { ...spec, parts }, problems, placed };
}

// mapping checks that every labelled part of an object figure has a row in a
// Table saying what it stands for, and that a part placed at a value shows that
// value in its row. tables: [[cell, ...], ...] rows of every Table on the page.
export function mapping(figures, rows) {
  const problems = [];
  const norm = (t) => String(t).toLowerCase().replace(/[*_`]/g, "").trim();
  const numbersIn = (r) => r.flatMap((cell) => (String(cell).replace(/[−–]/g, "-").match(/-?\d+(\.\d+)?/g) || []).map(Number));
  for (const { statement, labels, placed } of figures) {
    for (const label of labels) {
      const row = rows.find((r) => r.length && norm(r[0]) === norm(label));
      if (!row) {
        problems.push({ statement, code: "unmapped-part", msg: `the part "${label}" is labelled in the figure but no Table row says what it stands for`, fix: `add a row ["${label}", "<what it stands for>", "<the value it shows>"] to the parts Table (first column: the part's exact label)` });
        continue;
      }
      for (const pl of placed.filter((x) => x.label && norm(x.label) === norm(label) && x.kind !== "curve")) {
        const nums = numbersIn(row.slice(1));
        if (!nums.some((v) => Math.abs(v - pl.values[0]) < 1e-6 * Math.max(1, Math.abs(v)) + 0.0051)) {
          problems.push({ statement, code: "wrong-value", msg: `"${label}" sits at x = ${pl.values[0]} in the figure, but its Table row does not show ${pl.values[0]}`, fix: `make the row and the figure agree: write ${pl.values[0]} in its row, or move the part` });
        }
      }
    }
  }
  return problems;
}
