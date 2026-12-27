# Kit.ui

Small components for agent-harness pages: the steps of a run, a library of
documents, a reader, provenance, a review decision, a knowledge graph and an
editable prompt. Plain DOM and CSS, no framework, no build step.

Each component is a **JSON Schema for its props** plus a render function, the
same idea as harness-ui's prop schemas, without React. A component checks its
props before it draws, so a model's mistake fails with a list of problems
rather than a broken page. The same schemas are an **OpenUI Lang** library
(`openui.schema.json`), so a model can write a page of these components and
`Kit.ui.renderNode()` draws what the OpenUI parser returns.

## Use it in another project

Copy this folder, then:

```html
<link rel="stylesheet" href="uikit/kit.css">
<script src="uikit/icons.js"></script>      <!-- buttons, toast, loader -->
<script src="uikit/components.js"></script> <!-- Kit.ui -->
<script>
  document.body.append(Kit.ui.render("ReviewPanel", {
    title: "notes.md",
    checks: [{ label: "Every claim cites a source", ok: true }],
  }, {
    approve: (comment) => save("approved", comment),
    changes: (comment) => save("changes", comment),
  }));
</script>
```

Colours come from your page's CSS variables: `--fg --bg --card --border
--input --secondary --muted --accent --ok --warn --err --primary
--primary-fg --radius`. Without them the kit uses the harness's dark theme.
Switch themes by changing those variables (for example on
`<html data-theme="light">`), and the components follow.

`gallery.html` shows every component; open it from this folder through any
static server.

## Components

| Name | Props, in order | Actions |
|---|---|---|
| Badge | text, tone? | |
| Pipeline | steps[{label, value?, state}] | pick(index) |
| Card | title, body?[text or component], eyebrow?, lede? | |
| EmptyState | title, hint?, action? | act() |
| Loader | name, secs?, usual? | |
| DocList | groups[{title, items[{id, label, kind, state?, meta?}]}], filters?, selected? | open(id), filter(kind) |
| Reader | title, tabs[{label, kind: markdown, html, json or text, content}], crumb?, path? | copy(path) |
| ProvenanceAside | facts[{label, value}], chain?[{label, state}], sources?[{title, url?}] | |
| ReviewPanel | title, checks[{label, ok, detail?}], state?, comment? | approve(comment), changes(comment), edit() |
| KnowledgeGraph | nodes[{id, label, kind: domain, topic or doc, state?}], edges[{from, to}], selected? | select(id) |
| PromptEditor | text, label?, run? | copy(text), run(text) |

`Kit.ui.prompt()` lists the same table for a model's system prompt.

## Rules the components keep

- HTML documents open in a sandboxed frame (`allow-scripts`, never the page's
  origin). Markdown goes through the page's `Markdown.render` (it escapes its
  input) or shows as plain text. Text props are always set as text.
- Links open only for `http(s)` addresses.
- Controls are at least 32px, 44px on touch screens. Focus rings stay. Steps,
  tabs and graph nodes work from the keyboard, and states never rely on colour
  alone.
- The graph is laid out in fixed columns (domain, topic, document), so the
  same data always draws the same picture.

## Change a component

Edit `components.js`, run `node internal/uikit/build.mjs` to regenerate
`openui.schema.json`, and `node --test internal/uikit/`.
