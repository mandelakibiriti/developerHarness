// Draws one seecode spec. Reads {seecode, spec} on stdin and prints
// {ok, html, problems}; problems with an E_ code stop the drawing.
import { pathToFileURL } from "node:url";
import { join } from "node:path";

let input = "";
for await (const c of process.stdin) input += c;
const { seecode, spec } = JSON.parse(input);
const out = { ok: false, html: "", problems: [] };
try {
  const { renderSpec } = await import(pathToFileURL(join(seecode, "scripts", "lib", "render.mjs")).href);
  const s = { ...spec, fonts: "system", watermark: false };
  delete s.skin; delete s.out; delete s.data; delete s.links; // no files, no fixed skin
  const r = renderSpec(s, {});
  out.problems = (r.problems || r.result?.problems || []).map((q) => ({ code: String(q.code || ""), msg: (q.at ? q.at + ": " : "") + q.msg, fix: q.fix || "" }));
  out.ok = !!(r.ok && r.html) && !out.problems.some((q) => q.code.startsWith("E_"));
  out.html = out.ok ? r.html : "";
} catch (e) {
  out.problems.push({ code: "E_RENDER", msg: e.message, fix: "simplify the spec" });
}
process.stdout.write(JSON.stringify(out));
