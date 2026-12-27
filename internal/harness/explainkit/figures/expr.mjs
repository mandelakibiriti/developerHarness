// expr.mjs: a small, safe expression: x, numbers, + - * / ^, ( ), and a few functions
// Shared by the isometric part placer (figure.mjs) and reusable figures (kit.mjs).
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
