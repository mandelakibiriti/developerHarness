// Run: node --test internal/uikit/  (plain Node, no dependencies)
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { createRequire } from "node:module";

// A small DOM: enough elements, attributes, text and events to render and
// click the components without a browser.
class El {
  constructor(tag) { this.tagName = tag.toUpperCase(); this.attrs = {}; this.kids = []; this.listeners = {}; this.dataset = {}; this.className = ""; this.value = ""; this.style = {}; }
  setAttribute(k, v) { this.attrs[k] = String(v); }
  getAttribute(k) { return k in this.attrs ? this.attrs[k] : null; }
  // like a browser, anything that is not a node becomes text ("null", "undefined")
  append(...xs) { for (const x of xs) { if (!(x instanceof El)) this.kids.push({ text: String(x) }); else { x.parent = this; this.kids.push(x); } } }
  replaceChildren(...xs) { this.kids = []; this.append(...xs); }
  get children() { return this.kids.filter((k) => k instanceof El); }
  set textContent(v) { this.kids = [{ text: String(v) }]; }
  get textContent() { return this.kids.map((k) => (k instanceof El ? k.textContent : k.text)).join(""); }
  set innerHTML(v) { this.html = v; }
  addEventListener(ev, fn) { (this.listeners[ev] ||= []).push(fn); }
  fire(ev, extra = {}) { for (const fn of this.listeners[ev] || []) fn({ currentTarget: this, target: this, preventDefault() {}, ...extra }); }
  click() { this.fire("click"); }
  focus() {}
  get isConnected() { return true; }
  all(pred, out = []) { for (const c of this.children) { if (pred(c)) out.push(c); c.all(pred, out); } return out; }
  find(cls) { return this.all((e) => e.className.split(" ").includes(cls)); }
  byText(text) { return this.all((e) => e.tagName === "BUTTON" && e.textContent.startsWith(text))[0]; }
  serialize() { return this.tagName + JSON.stringify(this.attrs) + this.className + "[" + this.kids.map((k) => (k instanceof El ? k.serialize() : k.text)).join("|") + "]"; }
}
globalThis.document = { createElement: (t) => new El(t), createElementNS: (_, t) => new El(t), head: new El("head") };
const ui = createRequire(import.meta.url)("./components.js");

test("props are checked against the schema before anything renders", () => {
  assert.throws(() => ui.render("Badge", {}), /Badge.text is required/);
  assert.throws(() => ui.render("Badge", { text: "x", tone: "pink" }), /tone should be one of/);
  assert.throws(() => ui.render("Badge", { text: "x", colour: "red" }), /colour is not a known property/);
  assert.throws(() => ui.render("Pipeline", { steps: [{ label: "a" }] }), /steps\[0\].state is required/);
  assert.throws(() => ui.render("Nope", {}), /no component Nope/);
  assert.equal(ui.render("Badge", { text: "approved", tone: "ok" }).className, "k-badge k-ok");
});

test("every component renders from its own example and says which it is", () => {
  const examples = {
    Badge: { text: "review", tone: "accent" },
    Pipeline: { steps: [{ label: "Scope", state: "done", value: "plan.md" }, { label: "Research", state: "current" }, { label: "Review", state: "todo" }] },
    Card: { title: "Gradient descent", body: ["One paragraph."], eyebrow: "machine-learning" },
    EmptyState: { title: "No topics yet", hint: "Add one to start.", action: "Add topic" },
    Loader: { name: "DeerFlow", secs: 12, usual: 180 },
    DocList: { groups: [{ title: "Gradient descent", items: [{ id: "n", label: "notes.md", kind: "notes", state: "review" }] }], filters: ["notes"] },
    Reader: { title: "notes.md", tabs: [{ label: "Document", kind: "text", content: "hi" }, { label: "Sources", kind: "json", content: "[1,2]" }], path: "~/k/notes.md" },
    ProvenanceAside: { facts: [{ label: "Model", value: "nemotron" }], chain: [{ label: "Drafted", state: "done" }], sources: [{ title: "Ruder 2016", url: "https://arxiv.org/abs/1609.04747" }] },
    ReviewPanel: { title: "notes.md", checks: [{ label: "Every claim cites a source", ok: true }], state: "review" },
    KnowledgeGraph: { nodes: [{ id: "ml", label: "ML", kind: "domain" }, { id: "gd", label: "Gradient descent", kind: "topic", state: "approved" }], edges: [{ from: "ml", to: "gd" }] },
    PromptEditor: { text: "Research it.", label: "Research prompt", run: "Start research" },
  };
  assert.deepEqual(Object.keys(examples).sort(), Object.keys(ui.components).sort(), "an example for every component");
  for (const [name, props] of Object.entries(examples)) {
    const node = ui.render(name, props);
    assert.equal(node.dataset.k, name);
    assert.doesNotMatch(node.textContent, /null|undefined|\[object/, name + " shows a stray value");
    for (const n of node.all((e) => e.tagName === "BUTTON")) assert.ok(n.textContent.trim() || n.getAttribute("aria-label"), name + " has a button with no name");
  }
});

test("the review panel asks what to change before sending changes back", async () => {
  const calls = [];
  const node = ui.render("ReviewPanel", { title: "notes.md", checks: [{ label: "Sources open", ok: false, detail: "2 of 9 did not answer" }] },
    { approve: (c) => calls.push(["approve", c]), changes: (c) => calls.push(["changes", c]) });
  assert.match(node.textContent, /1 of 1 checks need a look/);
  assert.ok(node.byText("Approve anyway"), "a failing check says Approve anyway");
  node.byText("Request changes").click();
  assert.deepEqual(calls, [], "no changes request without a comment");
  assert.match(node.textContent, /Say what to change/);
  node.find("k-comment")[0].value = "  cite the 2017 paper  ";
  node.byText("Request changes").click();
  node.byText("Approve anyway").click();
  assert.deepEqual(calls, [["changes", "cite the 2017 paper"], ["approve", "cite the 2017 paper"]]);
});

test("the doc list filters by kind and search, and opens items", () => {
  const opened = [];
  const node = ui.render("DocList", { groups: [
    { title: "Gradient descent", items: [{ id: "a", label: "notes.md", kind: "notes" }, { id: "b", label: "explainer.html", kind: "explainer", state: "approved" }] },
    { title: "Loss", items: [{ id: "c", label: "notes.md", kind: "notes" }] }], filters: ["notes", "explainer"] }, { open: (id) => opened.push(id) });
  const items = () => node.find("k-item").map((e) => e.find("k-item-label")[0].textContent);
  assert.equal(items().length, 3);
  node.find("k-chip").find((c) => c.dataset.k === "explainer").click();
  assert.deepEqual(items(), ["explainer.html"]);
  node.find("k-chip").find((c) => c.dataset.k === "all").click();
  const search = node.all((e) => e.tagName === "INPUT")[0];
  search.fire("input", { target: { value: "loss" } });
  assert.equal(items().length, 1);
  node.find("k-item")[0].click();
  assert.deepEqual(opened, ["c"]);
});

test("the graph draws the same picture from the same data", () => {
  const p = { nodes: [{ id: "ml", label: "ML", kind: "domain" }, { id: "gd", label: "Gradient descent", kind: "topic" }, { id: "gd/notes", label: "notes.md", kind: "doc", state: "review" }],
    edges: [{ from: "ml", to: "gd" }, { from: "gd", to: "gd/notes" }] };
  assert.equal(ui.render("KnowledgeGraph", p).serialize(), ui.render("KnowledgeGraph", p).serialize());
  const picked = [];
  const g = ui.render("KnowledgeGraph", p, { select: (id) => picked.push(id) });
  const topic = g.all((e) => e.getAttribute("aria-label") === "topic Gradient descent")[0];
  topic.click();
  assert.deepEqual(picked, ["gd"]);
  assert.match(g.find("k-inspector")[0].textContent, /Connected to 2/);
});

test("a model's OpenUI Lang page of these components parses and renders", async () => {
  const schema = JSON.parse(readFileSync(new URL("./openui.schema.json", import.meta.url), "utf8"));
  assert.deepEqual(schema, ui.openui(), "openui.schema.json is current: run node internal/uikit/build.mjs");
  delete globalThis.fetch; // the parser bundle carries opt-in telemetry
  const { createParser } = await import(new URL("../harness/explainkit/vendor/openui-parser.mjs", import.meta.url).href);
  const src = [
    'root = Card("Ready for review", [b1, r1], "machine-learning / gradient-descent")',
    'b1 = Badge("review", "accent")',
    'r1 = ReviewPanel("notes.md", [{"label": "Every claim cites a source", "ok": true}, {"label": "Sources open", "ok": false, "detail": "1 of 8 failed"}], "review")',
  ].join("\n");
  const result = createParser(schema, "Card").parse(src);
  assert.deepEqual(result.meta.errors.filter((e) => e.severity !== "warning"), []);
  const page = ui.renderNode(result.root);
  assert.equal(page.dataset.k, "Card");
  assert.deepEqual(page.all((e) => e.dataset.k).map((e) => e.dataset.k), ["Badge", "ReviewPanel"]);
  assert.match(page.textContent, /1 of 2 checks need a look/);
});

test("the prompt lists every component with its arguments in order", () => {
  const p = ui.prompt();
  for (const name of Object.keys(ui.components)) assert.match(p, new RegExp("^" + name + "\\(", "m"));
  assert.match(p, /^Badge\(text: string, tone\?: neutral\|ok\|warn\|err\|accent\)/m);
});
