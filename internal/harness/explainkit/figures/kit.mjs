// kit.mjs: what every reusable figure gets from the harness, passed to its
// render(props, kit). A figure is a pure model (numbers in, numbers out) and a
// renderer that turns the model into one offline HTML page: no network, no
// files, theme from the explainer (it posts {harnessTheme}) or the system.
import { parseExpr } from "./expr.mjs";

export const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]);

// round to a few significant digits for labels and readouts
export const num = (v, d = 3) => (Number.isFinite(v) ? +(+v).toPrecision(d) : NaN);

const BASE = `:root{--bg:#fff;--fg:#1a1d21;--muted:#5f6670;--line:#dfe3e8;--panel:#f6f7f9;--accent:#0b63ce;--ok:#15803d;--warn:#b45309;--err:#b42318;--part:#e9edf2;--part2:#d3d9e1;--part3:#bcc4ce;color-scheme:light;font:15px/1.5 system-ui,-apple-system,"Segoe UI",sans-serif}
:root[data-theme="dark"]{--bg:#0f1115;--fg:#e6e9ee;--muted:#9aa3ad;--line:#2a2f37;--panel:#161a20;--accent:#5aa2ff;--ok:#6fd08c;--warn:#f0a35e;--err:#f97066;--part:#2a3039;--part2:#20252d;--part3:#181c22;color-scheme:dark}
*{box-sizing:border-box}html,body{margin:0;background:var(--bg);color:var(--fg)}
.fig{padding:14px 16px 16px;display:grid;gap:10px}.fig h3{margin:0;font-size:15px}.fig .hint{margin:0;color:var(--muted);font-size:13px}
svg{display:block;width:100%;height:auto}svg text{fill:var(--fg);font:12px system-ui,sans-serif}svg .muted{fill:var(--muted)}
.bar{display:flex;flex-wrap:wrap;gap:8px;align-items:center}
button{min-height:36px;padding:6px 14px;border:1px solid var(--line);border-radius:8px;background:var(--panel);color:var(--fg);font:inherit;font-size:14px;cursor:pointer}
button:hover{border-color:var(--accent)}button:focus-visible,input:focus-visible{outline:2px solid var(--accent);outline-offset:2px}
input[type=range]{flex:1;min-width:140px;accent-color:var(--accent)}
.readout{font:13px/1.5 ui-monospace,SFMono-Regular,Menlo,monospace;color:var(--muted);min-height:1.5em}.readout b{color:var(--fg);font-weight:600}
@media (prefers-reduced-motion:reduce){*{transition:none!important;animation:none!important}}`;

// page wraps a figure's body in a standalone, themed document. The theme is
// #theme=, else a data-theme the host put on <html>, else the system's.
export function page({ title, css = "", body, script = "" }) {
  return `<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>${esc(title)}</title>
<script>(function(){var t=(location.hash.match(/theme=(light|dark)/)||[])[1]||document.documentElement.dataset.theme;if(!t)t=matchMedia("(prefers-color-scheme: dark)").matches?"dark":"light";document.documentElement.dataset.theme=t;addEventListener("message",function(e){var m=e.data&&e.data.harnessTheme;if(m==="light"||m==="dark")document.documentElement.dataset.theme=m})})()</script>
<style>${BASE}${css}</style></head>
<body>${body}${script ? `<script>${script}</script>` : ""}</body></html>
`;
}

export const kit = { esc, num, page, parseExpr };
