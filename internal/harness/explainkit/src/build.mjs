// Regenerates the files the harness embeds: library.schema.json, prompt.txt
// and vendor/openui-parser.mjs. Run from a folder where @openuidev/lang-core,
// zod and esbuild are installed with --ignore-scripts (no install telemetry):
//   OPENUI_TELEMETRY_DISABLED=1 node build.mjs <path to explainkit>
import { writeFileSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { generateSystemPrompt } from "@openuidev/lang-core";
import { build } from "esbuild";
import { library } from "./library.mjs";

const out = process.argv[2];
if (!out) throw new Error("usage: node build.mjs <explainkit folder>");
const schema = library.toJSONSchema();
writeFileSync(join(out, "library.schema.json"), JSON.stringify(schema, null, 1) + "\n");
const example = readFileSync(join(out, "example.oui"), "utf8").trim();
const prompt = generateSystemPrompt({
  library: { ...library.toSpec(), schema },
  promptOptions: {
    examples: [example],
    additionalRules: readFileSync(join(out, "rules.md"), "utf8").split("\n").filter((l) => l.startsWith("- ")).map((l) => l.slice(2)),
  },
});
writeFileSync(join(out, "prompt.txt"), prompt + "\n");
await build({
  stdin: { contents: 'export { createParser } from "@openuidev/lang-core";', resolveDir: process.cwd(), loader: "js" },
  bundle: true, format: "esm", platform: "node", minify: true, legalComments: "inline",
  outfile: join(out, "vendor", "openui-parser.mjs"),
  banner: { js: "// @openuidev/lang-core 1.4.2 (MIT) createParser, bundled with zod 4 (MIT). See vendor/LICENSES.md." },
});
console.log("prompt", prompt.length, "chars");
