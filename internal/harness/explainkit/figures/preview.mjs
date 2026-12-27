// preview.mjs: draws one reusable figure from its example props (or the props
// given) for the Library. Reads {dir, props?} on stdin, prints the page.
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
import { checkProps } from "./props.mjs";
import { kit } from "./kit.mjs";

delete globalThis.fetch;
const { dir, props } = JSON.parse(readFileSync(0, "utf8"));
const f = JSON.parse(readFileSync(join(dir, "figure.json"), "utf8"));
const { props: p, errors } = checkProps(f.props, props ?? f.example);
if (errors.length) { process.stderr.write(errors.join("; ")); process.exit(2); }
const { render } = await import(pathToFileURL(join(dir, "figure.mjs")).href);
process.stdout.write(String(render(p, kit)));
