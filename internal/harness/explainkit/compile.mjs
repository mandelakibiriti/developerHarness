// Compiles an explainer written in OpenUI Lang into one self-contained page.
// Reads JSON on stdin: { source, seecode, meta: {domain, topic, level, date},
// sources: [{id, title, url, publisher, date}] } and prints one JSON line:
// { page, problems: [{statement, code, msg, fix}], rubric, stats }.
// Diagrams are drawn by the installed seecode skill (its own renderSpec), so
// the figures are the skill's, not the model's. Nothing here uses the network.
delete globalThis.fetch; // the parser bundle carries opt-in telemetry: make it impossible
process.env.OPENUI_TELEMETRY_DISABLED = "1";
process.env.DO_NOT_TRACK = "1";

import { readFileSync } from "node:fs";
import { join, dirname } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const { createParser } = await import(pathToFileURL(join(here, "vendor", "openui-parser.mjs")).href);
const { expand, mapping: checkMapping } = await import(pathToFileURL(join(here, "figure.mjs")).href);
const schema = JSON.parse(readFileSync(join(here, "library.schema.json"), "utf8"));
const { checkProps } = await import(pathToFileURL(join(here, "figures", "props.mjs")).href);
const { kit: figureKit } = await import(pathToFileURL(join(here, "figures", "kit.mjs")).href);

// Reusable figures: { name: {dir, props: schema} }, each dir holding a
// figure.mjs whose render(props, kit) returns one offline page.
async function loadReusable(reusable) {
  const out = new Map();
  for (const [name, f] of Object.entries(reusable || {})) {
    try { out.set(name, { ...f, render: (await import(pathToFileURL(join(f.dir, "figure.mjs")).href)).render }); }
    catch (e) { out.set(name, { ...f, error: e.message }); }
  }
  return out;
}

const esc = (s) => String(s ?? "").replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
function inline(s) {
  return s.replace(/`([^`]+)`/g, "<code>$1</code>").replace(/\*\*([^*]+)\*\*/g, "<strong>$1</strong>")
    .replace(/(^|[^*])\*([^*\n]+)\*/g, "$1<em>$2</em>")
    .replace(/\[([^\]]+)\]\((https:\/\/[^\s)"]+)\)/g, '<a href="$2">$1</a>');
}
// A small markdown: paragraphs, lists, bold, italics, code, https links. Text is escaped first.
export function md(src) {
  return esc(src).split(/\n{2,}/).map((para) => {
    const lines = para.trim().split("\n");
    if (lines.every((l) => /^\s*([-*]|\d+\.)\s+/.test(l))) {
      const tag = /^\s*\d+\./.test(lines[0]) ? "ol" : "ul";
      return `<${tag}>` + lines.map((l) => "<li>" + inline(l.replace(/^\s*([-*]|\d+\.)\s+/, "")) + "</li>").join("") + `</${tag}>`;
    }
    return "<p>" + inline(para.trim()).replace(/\n/g, "<br>") + "</p>";
  }).filter((p) => p !== "<p></p>").join("\n");
}

async function seecodeRenderer(dir) {
  if (!dir) return null;
  try { return (await import(pathToFileURL(join(dir, "scripts", "lib", "render.mjs")).href)).renderSpec; } catch { return null; }
}

// Each figure is a seecode page in an iframe. This script, added to it, tells
// the explainer its height and takes the explainer's theme.
const FIG_BRIDGE = `<style>.sc-eyebrow,.sc-search,.sc-theme,.sc-export{display:none!important}html,body{overflow:hidden}</style><script>(function(){var id=document.currentScript.dataset.fig,d=document.documentElement;
document.querySelectorAll(".sc-bar .sc-btn").forEach(function(b){var t=b.textContent.trim();if(t==="Map"||t==="Full screen")b.style.display="none"});
function h(){parent.postMessage({harnessFig:id,h:Math.ceil(Math.max(d.scrollHeight,document.body.scrollHeight))},"*")}
addEventListener("message",function(e){var t=e.data&&e.data.harnessTheme;if(t==="light"||t==="dark"){d.setAttribute("data-theme",t);h()}});
addEventListener("load",function(){h();setTimeout(h,300);setTimeout(h,1200);parent.postMessage({harnessFigReady:id},"*")});
if(window.ResizeObserver)new ResizeObserver(h).observe(document.body)})()</script>`;

export async function compile({ source, seecode, meta = {}, sources = [], require = [], mapping = false, figures: skillFigures = {}, reusable = {} }) {
  const reuse = await loadReusable(reusable);
  const problems = [];
  const stats = { diagrams: 0, diagramsFailed: 0, warnings: 0, interactive: 0, types: [] };
  const result = createParser(schema, "Page").parse(String(source || "").replace(/^```[\w-]*\n|```\s*$/gm, ""));
  for (const e of result.meta.errors) {
    if (e.severity === "warning") continue;
    problems.push({ statement: e.statementId || "", code: e.code, msg: e.message, fix: e.code === "missing-required" ? "give every required argument, in order" : "" });
  }
  for (const u of result.meta.unresolved) problems.push({ statement: u, code: "unresolved", msg: `"${u}" is used but never defined`, fix: `define ${u} = ...` });
  const root = result.root;
  if (!root || root.typeName !== "Page") {
    problems.push({ statement: "root", code: "no-root", msg: "there is no root = Page(...)", fix: "start with root = Page(title, lede, [sections], [quiz], [source ids])" });
    return { page: "", problems, rubric: { ok: false, missing: ["a root Page"] }, stats };
  }
  const render = await seecodeRenderer(seecode);
  if (!render) problems.push({ statement: "", code: "no-seecode", msg: "the seecode skill is not installed, so diagrams cannot be drawn", fix: "", fatal: true });

  const byId = new Map(sources.map((s) => [s.id, s]));
  let figN = 0;
  const figures = [], rows = []; // object figures and every Table row, to check one against the other
  const shots = []; // each figure's own page, for the image check
  const block = (b) => {
    if (!b || b.type !== "element") return "";
    const p = b.props;
    switch (b.typeName) {
      case "Prose": return md(p.md);
      case "Callout": return `<aside class="callout ${esc(p.kind)}"><b>${{ tip: "Tip", warning: "Watch out", note: "Note" }[p.kind] || "Note"}</b>${md(p.md)}</aside>`;
      case "Formula": return `<figure class="formula"><div class="eq">${esc(p.text)}</div>${p.caption ? `<figcaption>${md(p.caption)}</figcaption>` : ""}</figure>`;
      case "Steps": return `<ol class="steps">${(p.items || []).map((i) => `<li>${inline(esc(i))}</li>`).join("")}</ol>`;
      case "Table": for (const r of p.rows || []) if (Array.isArray(r)) rows.push(r);
        return `<figure class="table"><table><thead><tr>${(p.columns || []).map((c) => `<th>${esc(c)}</th>`).join("")}</tr></thead><tbody>${(p.rows || []).map((r) => `<tr>${(Array.isArray(r) ? r : []).map((c) => `<td${typeof c === "number" ? ' class="num"' : ""}>${esc(c)}</td>`).join("")}</tr>`).join("")}</tbody></table>${p.caption ? `<figcaption>${md(p.caption)}</figcaption>` : ""}</figure>`;
      case "Diagram": {
        stats.diagrams++;
        if (!render) { stats.diagramsFailed++; return ""; }
        const x = expand({ ...(p.spec || {}), fonts: "system", watermark: false }); // curve, on, tangent, drop: placed by the numbers
        for (const q of x.problems) problems.push({ statement: b.statementId || "", code: q.code, msg: `${q.at}: ${q.msg}`, fix: q.fix });
        const spec = x.spec;
        if (["isometric", "exploded"].includes(spec.type)) {
          figures.push({ statement: b.statementId || "", placed: x.placed,
            labels: [...new Set((spec.parts || []).map((q) => q && q.label).filter(Boolean))] });
        }
        delete spec.skin; delete spec.out; delete spec.data; delete spec.links; // no files, no fixed skin
        let r;
        try { r = render(spec, {}); } catch (e) { r = { ok: false, problems: [{ code: "E_RENDER", at: "(root)", msg: e.message, fix: "simplify the spec" }] }; }
        for (const q of r.problems || r.result?.problems || []) {
          if (String(q.code).startsWith("E_") || !r.ok) problems.push({ statement: b.statementId || "", code: q.code, msg: `${q.at ? q.at + ": " : ""}${q.msg}`, fix: q.fix || "" });
          else stats.warnings++;
        }
        if (!r.ok || !r.html) { stats.diagramsFailed++; return ""; }
        if ((spec.motion || "auto") !== "none") stats.interactive++;
        stats.types.push(String(spec.type));
        const id = "fig-" + ++figN;
        const doc = r.html.replace(/<\/body>/i, FIG_BRIDGE.replace("<script>", `<script data-fig="${id}">`) + "</body>");
        shots.push({ statement: b.statementId || "", n: figN, caption: p.caption || "", kind: String(spec.type), labels: [...new Set((spec.parts || []).map((q) => q && q.label).filter(Boolean))], html: doc });
        return `<figure class="diagram"><iframe id="${id}" title="${esc(spec.title || p.caption || "Figure")}" srcdoc="${esc(doc)}" loading="lazy"></iframe><figcaption><span class="fign">Fig ${figN}</span> ${md(p.caption || "")}</figcaption></figure>`;
      }
      case "Figure": {
        // a skill-drawn page from figures/, embedded as it is; it runs its own
        // scripts in a sandbox, never with the explainer's origin
        let html = skillFigures[p.file];
        const rf = reuse.get(p.file);
        if (typeof html !== "string" && rf) { // a reusable figure, drawn from its props
          const st = b.statementId || "";
          if (rf.error) { problems.push({ statement: st, code: "figure-broken", msg: `the figure "${p.file}" could not be loaded: ${rf.error}`, fix: "use another figure or a Diagram" }); return ""; }
          const { props, errors } = checkProps(rf.props, p.props);
          if (errors.length) { problems.push({ statement: st, code: "figure-props", msg: errors.join("; "), fix: `give ${p.file} the props its schema lists, with the worked example's numbers` }); return ""; }
          try { html = String(rf.render(props, figureKit)); }
          catch (e) { problems.push({ statement: st, code: "figure-render", msg: `${p.file}: ${e.message}`, fix: "check the props: the figure could not be drawn from them" }); return ""; }
          stats.reused = (stats.reused || []).concat(p.file);
        }
        if (typeof html !== "string") {
          const names = [...Object.keys(skillFigures), ...reuse.keys()];
          problems.push({ statement: b.statementId || "", code: "unknown-figure", msg: `there is no figure "${p.file}"`, fix: `use only these: ${names.join(", ") || "(none: use a Diagram)"}` });
          return "";
        }
        const key = p.file + (rf ? JSON.stringify(p.props || {}) : "");
        if (usedFigures.has(key)) return "";
        usedFigures.add(key);
        stats.diagrams++;
        if (/<script|<canvas|<svg/i.test(html)) stats.interactive++;
        stats.types.push("figure");
        const id = "fig-" + ++figN;
        // a figure page sizes itself by its body: the root is never shorter than the frame, so it could only grow
        const bridge = FIG_BRIDGE.replace(/<style>[^<]*<\/style>/, "").replace("<script>", `<script data-fig="${id}">`)
          .replace("Math.ceil(Math.max(d.scrollHeight,document.body.scrollHeight))", "Math.ceil(document.body.getBoundingClientRect().height+(parseFloat(getComputedStyle(document.body).marginTop)||0)+(parseFloat(getComputedStyle(document.body).marginBottom)||0))");
        const doc = /<\/body>/i.test(html) ? html.replace(/<\/body>(?![\s\S]*<\/body>)/i, bridge + "</body>") : html + bridge;
        shots.push({ statement: b.statementId || "", n: figN, caption: p.caption || "", kind: rf ? p.file : "figure", labels: [], html: doc });
        return `<figure class="diagram skill"><iframe id="${id}" sandbox="allow-scripts" title="${esc(p.caption || "Figure")}" srcdoc="${esc(doc)}" loading="lazy"></iframe><figcaption><span class="fign">Fig ${figN}</span> ${md(p.caption || "")}</figcaption></figure>`;
      }
      default: return "";
    }
  };
  const usedFigures = new Set();
  const sections = (root.props.sections || []).filter((s) => s && s.typeName === "Section");
  const body = sections.map((s) => `<section><h2>${esc(s.props.title)}</h2>\n${(s.props.blocks || []).map(block).filter(Boolean).join("\n")}</section>`).join("\n");
  const quiz = (root.props.quiz || []).filter((q) => q && q.typeName === "QA");
  const used = [];
  for (const sid of root.props.sources || []) {
    if (byId.has(sid)) { if (!used.includes(sid)) used.push(sid); }
    else problems.push({ statement: "root", code: "unknown-source", msg: `source "${sid}" is not in the SOURCES list`, fix: `use only these ids: ${[...byId.keys()].join(", ")}` });
  }
  const unmapped = mapping ? checkMapping(figures, rows) : [];
  problems.push(...unmapped);
  const rubric = {
    sections: sections.length, diagrams: figN, interactive: stats.interactive, quiz: quiz.length, sources: used.length,
  };
  rubric.missing = [
    rubric.sections < 3 && "at least 3 sections",
    rubric.diagrams < 2 && "at least 2 diagrams that render",
    rubric.interactive < 1 && "at least 1 diagram with motion",
    rubric.quiz !== 5 && "exactly 5 quiz questions",
    rubric.sources < 1 && "at least 1 source from the list",
    unmapped.length > 0 && "a parts Table whose rows match the figure's labels and values",
    // a reusable figure is the page's main object, as the required Diagram would be
    ...(stats.reused ? [] : (require || []).filter((any) => !any.some((t) => stats.types.includes(t))).map((any) => "a Diagram of type " + any.join(" or "))),
  ].filter(Boolean);
  rubric.types = stats.types;
  rubric.ok = rubric.missing.length === 0;

  const title = root.props.title || meta.topic || "Explainer";
  const explainerMeta = `domain: ${meta.domain}; topic: ${meta.topic}; level: ${meta.level || "beginner"}; skill: seecode via OpenUI Lang${meta.kind ? " (" + meta.kind + ")" : ""}; date: ${meta.date || ""}`;
  const page = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="explainer" content="${esc(explainerMeta)}">
<title>${esc(title)}</title>
<script>(function(){var t=(location.hash.match(/theme=(light|dark)/)||[])[1];try{t=t||localStorage.getItem("theme")}catch(e){}if(!t)t=matchMedia("(prefers-color-scheme: dark)").matches?"dark":"light";document.documentElement.dataset.theme=t})()</script>
<style>${CSS}</style>
</head>
<body>
<header class="top"><div><p class="eyebrow">${esc(meta.domain || "")} · ${esc(meta.level || "beginner")}</p><h1>${esc(title)}</h1><p class="lede">${inline(esc(root.props.lede || ""))}</p></div><button id="theme" type="button" aria-label="Switch light and dark">Light / dark</button></header>
<main>
${body}
${quiz.length ? `<section><h2>Check yourself</h2><ol class="quiz">${quiz.map((q) => `<li><details><summary>${inline(esc(q.props.question))}</summary>${md(q.props.answer)}</details></li>`).join("")}</ol></section>` : ""}
${used.length ? `<section><h2>Sources</h2><ol class="sources">${used.map((id) => { const s = byId.get(id); return `<li><a href="${esc(/^https:\/\//.test(s.url) ? s.url : "#")}">${esc(s.title)}</a><span>${esc([s.publisher, s.date].filter(Boolean).join(", "))}</span></li>`; }).join("")}</ol></section>` : ""}
</main>
<footer>${esc(explainerMeta)}</footer>
<script>${PAGE_JS}</script>
</body>
</html>
`;
  return { page, problems, rubric, stats, shots, rows: rows.slice(0, 40) };
}

const CSS = `:root{--bg:#fff;--fg:#1a1d21;--muted:#5f6670;--line:#dfe3e8;--panel:#f6f7f9;--accent:#0b63ce;--warn:#b45309;--tip:#15803d;color-scheme:light;font:16px/1.6 system-ui,-apple-system,"Segoe UI",sans-serif}
:root[data-theme="dark"]{--bg:#0f1115;--fg:#e6e9ee;--muted:#9aa3ad;--line:#2a2f37;--panel:#161a20;--accent:#5aa2ff;--warn:#f0a35e;--tip:#6fd08c;color-scheme:dark}
*{box-sizing:border-box}html,body{margin:0;background:var(--bg);color:var(--fg)}
.top{display:flex;gap:16px;align-items:flex-start;justify-content:space-between;max-width:46rem;margin:0 auto;padding:28px 20px 8px}
.eyebrow{margin:0;color:var(--muted);font-size:13px;letter-spacing:.02em}h1{margin:2px 0 6px;font-size:30px;line-height:1.2}.lede{margin:0;color:var(--muted);font-size:17px}
#theme{flex:none;padding:6px 12px;border:1px solid var(--line);border-radius:999px;background:var(--panel);color:var(--fg);font:inherit;font-size:13px;cursor:pointer}
main{max-width:46rem;margin:0 auto;padding:0 20px 40px}section{margin-top:34px}h2{font-size:21px;margin:0 0 10px;padding-top:6px;border-top:1px solid var(--line)}
p,li{max-width:42rem}code{font:13.5px ui-monospace,SFMono-Regular,Menlo,monospace;background:var(--panel);padding:1px 5px;border-radius:5px}a{color:var(--accent)}
figure{margin:18px 0}figcaption{color:var(--muted);font-size:14px;margin-top:6px}figcaption p{margin:0}.fign{font-weight:600;color:var(--fg);margin-right:4px}
.diagram.skill iframe{height:560px}.diagram iframe{display:block;width:100%;height:420px;border:1px solid var(--line);border-radius:12px;background:var(--panel)}
.formula .eq{font:18px ui-monospace,SFMono-Regular,Menlo,monospace;padding:12px 16px;background:var(--panel);border:1px solid var(--line);border-radius:10px;overflow-x:auto}
.callout{margin:16px 0;padding:10px 14px;border-left:3px solid var(--accent);background:var(--panel);border-radius:0 10px 10px 0}.callout b{display:block;font-size:13px;margin-bottom:2px}.callout p{margin:4px 0}
.callout.warning{border-left-color:var(--warn)}.callout.warning b{color:var(--warn)}.callout.tip{border-left-color:var(--tip)}.callout.tip b{color:var(--tip)}
.table{overflow-x:auto}table{border-collapse:collapse;width:100%;font-size:14.5px}th,td{text-align:left;padding:7px 10px;border-bottom:1px solid var(--line)}th{color:var(--muted);font-weight:600;font-size:13px}td.num{font-variant-numeric:tabular-nums;text-align:right}
.steps li{margin:4px 0}.quiz{padding-left:22px}.quiz li{margin:8px 0}summary{cursor:pointer;font-weight:550}details p{margin:6px 0 0;color:var(--muted)}
.sources li{margin:6px 0}.sources span{display:block;color:var(--muted);font-size:13.5px}
footer{max-width:46rem;margin:0 auto;padding:16px 20px 32px;color:var(--muted);font-size:12px;border-top:1px solid var(--line)}
@media (max-width:600px){.top{flex-direction:column}h1{font-size:25px}}`;

// Theme: the reader passes #theme= and posts {harnessTheme}; the button switches it.
// Figures report their height and get the theme by message, so this works in
// the sandboxed hub preview and on the published site alike.
const PAGE_JS = `(function(){var root=document.documentElement;function figs(){return document.querySelectorAll(".diagram iframe")}
function tell(f){try{f.contentWindow.postMessage({harnessTheme:root.dataset.theme},"*")}catch(e){}}
function set(t){root.dataset.theme=t;try{localStorage.setItem("theme",t)}catch(e){}figs().forEach(tell)}
document.getElementById("theme").onclick=function(){set(root.dataset.theme==="dark"?"light":"dark")};
addEventListener("message",function(e){var d=e.data||{};if(d.harnessTheme==="light"||d.harnessTheme==="dark")set(d.harnessTheme);
if(d.harnessFigReady){var f=document.getElementById(d.harnessFigReady);if(f)tell(f)}
if(d.harnessFig&&d.h>80){var g=document.getElementById(d.harnessFig);if(g&&e.source===g.contentWindow)g.style.height=Math.min(d.h+2,1600)+"px"}})})()`;

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const input = JSON.parse(readFileSync(0, "utf8"));
  process.stdout.write(JSON.stringify(await compile(input)) + "\n");
}
