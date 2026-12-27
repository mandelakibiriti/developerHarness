// Writes openui.schema.json, the Kit.ui library as the OpenUI Lang parser
// reads it. Run after changing a component: node internal/uikit/build.mjs
import { writeFileSync } from "node:fs";
import { createRequire } from "node:module";
const ui = createRequire(import.meta.url)("./components.js");
writeFileSync(new URL("./openui.schema.json", import.meta.url), JSON.stringify(ui.openui(), null, 1) + "\n");
console.log(Object.keys(ui.components).length, "components");
