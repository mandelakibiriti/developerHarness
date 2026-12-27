// The explainer component library: what a model may put on a page. The model
// writes OpenUI Lang (https://www.openui.com/docs/openui-lang) using these
// components; compile.mjs turns the result into an offline page, rendering
// every Diagram with the installed seecode skill. Run build.mjs after a change.
import { z } from "zod/v4";
import { defineComponent, createLibrary } from "@openuidev/lang-core";

const C = (name, description, props) => defineComponent({ name, description, props: z.object(props), component: null });

export const Prose = C("Prose", "One or two short paragraphs in markdown (**bold**, *italic*, `code`, lists). Plain words a beginner follows; no LaTeX.", {
  md: z.string(),
});
export const Callout = C("Callout", "A boxed aside: a tip, a warning about a common mistake, or a note.", {
  kind: z.enum(["tip", "warning", "note"]),
  md: z.string(),
});
export const Formula = C("Formula", "One formula on its own line, in plain text or Unicode (θ ← θ − α·∇J(θ)), with what each symbol means.", {
  text: z.string(),
  caption: z.string().optional(),
});
export const Steps = C("Steps", "A numbered procedure or worked example, one step per item, with real numbers.", {
  items: z.array(z.string()),
});
export const Table = C("Table", "A small table of real values, for example the first iterations of a worked example.", {
  columns: z.array(z.string()),
  rows: z.array(z.array(z.union([z.string(), z.number()]))),
  caption: z.string().optional(),
});
export const Diagram = C("Diagram", "A figure drawn by the seecode renderer from a JSON spec object (see the seecode types below). The renderer does layout, styling and motion; you only describe what to show.", {
  spec: z.record(z.string(), z.any()),
  caption: z.string(),
});
export const Figure = C("Figure", "A finished figure: a file Claude Code drew for this topic (listed under FIGURES; leave out props), or a reusable figure by name (listed under REUSABLE FIGURES) drawn from props, an object of the values its schema lists. Use each at most once; the harness draws and embeds it. Write the Prose around it: what each part stands for and what to do with it.", {
  file: z.string(),
  caption: z.string(),
  props: z.record(z.string(), z.any()).optional(),
});
export const Section = C("Section", "One part of the page with an h2 title. Start each section with Prose; use a Diagram wherever a picture explains better than words.", {
  title: z.string(),
  blocks: z.array(z.union([Prose.ref, Callout.ref, Formula.ref, Steps.ref, Table.ref, Diagram.ref, Figure.ref])),
});
export const QA = C("QA", "A check-yourself question and its short answer.", {
  question: z.string(),
  answer: z.string(),
});
export const Page = C("Page", "The whole explainer.", {
  title: z.string(),
  lede: z.string(),
  sections: z.array(Section.ref),
  quiz: z.array(QA.ref),
  sources: z.array(z.string()),
});

export const library = createLibrary({
  root: "Page",
  components: [Page, Section, Prose, Callout, Formula, Steps, Table, Diagram, Figure, QA],
});
