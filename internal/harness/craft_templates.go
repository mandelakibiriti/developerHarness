package harness

// Starter files for a new knowledge domain. One domain is one private GitHub
// repository whose explainers are published with GitHub Pages.

const craftReadme = `# %s

A knowledge domain for the Knowledge Harness. This folder is meant to be one **private** GitHub repository. Only the finished explainers are published, as the site at /%s/.

## Layout

- curriculum.json lists the topics in learning order.
- topics/<topic>/notes.md and sources.json are the research (private, never published).
- topics/<topic>/explainer.html is the page you learn from (published).
- topics/<topic>/build/ holds the project you build to get intuition (private).

## Publish, once

1. In this folder: git init -b main && git add -A && git commit -m "start"
2. gh repo create <name> --private --source . --push
3. On GitHub: Settings, Pages, Source: GitHub Actions. (Private repositories need a paid plan to publish Pages.)
4. Add the two rewrite lines for this domain to the vercel.json of the project that owns your main domain.

The Learn tab in the harness shows the exact lines.
`

const craftAgents = `# Working in the {{domain}} domain

Read this before you write anything here.

## Rules

1. **Sources.** Every factual claim in notes.md cites an entry in sources.json (title, url, publisher, date, why it matters). A claim you could not source is marked UNSOURCED. Quote no more than 15 words from any source.
2. **Explainers.** topics/<topic>/explainer.html is one self-contained page that works offline from a relative path. Its head has a meta tag naming the domain, topic, level, the skill and model that made it, and the date. It ends with five "check yourself" questions and a list of its sources. It makes no network requests when opened.
3. **Public and private.** Only explainer.html (and an assets folder beside it) is published. Notes, sources and the build folder are private, so nothing secret goes into an explainer.
4. **Build.** The project in build/ is written test first: a failing test is committed before the code that makes it pass. Keep the raw test output in build/evidence/.
5. **Health and medicine.** Any page on a health topic says it is for education and is not medical advice.
`

const craftIndex = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{title}}</title>
<style>
  :root { color-scheme: light dark; font: 16px/1.5 system-ui, sans-serif; }
  body { max-width: 44rem; margin: 2rem auto; padding: 0 1rem; }
  li { margin: .35rem 0; }
  .soon { opacity: .6; }
</style>
</head>
<body>
<h1>{{title}}</h1>
<p id="status">Loading…</p>
<ol id="topics"></ol>
<script>
// Relative paths only, so the page works under any folder (for example /math/).
Promise.all([fetch("curriculum.json").then((r) => r.json()), fetch("published.json").then((r) => r.json())])
  .then(([cur, published]) => {
    const list = document.getElementById("topics");
    for (const t of cur.topics) {
      const li = document.createElement("li");
      if (published.includes(t.id)) {
        const a = document.createElement("a");
        a.href = "topics/" + encodeURIComponent(t.id) + "/explainer.html";
        a.textContent = t.title;
        li.append(a);
      } else {
        li.className = "soon";
        li.textContent = t.title + " (in progress)";
      }
      list.append(li);
    }
    document.getElementById("status").textContent = published.length + " of " + cur.topics.length + " topics published";
  })
  .catch(() => { document.getElementById("status").textContent = "Could not load the topic list."; });
</script>
</body>
</html>
`

const craftWorkflow = `name: Publish explainers
# Publishes the landing page and each topic's explainer.html. Notes, sources and
# build folders stay private.
on:
  push:
    branches: [main]
  workflow_dispatch:

permissions:
  contents: read
  pages: write
  id-token: write

concurrency:
  group: pages
  cancel-in-progress: true

jobs:
  deploy:
    runs-on: ubuntu-latest
    environment:
      name: github-pages
      url: ${{ steps.deployment.outputs.page_url }}
    steps:
      - uses: actions/checkout@v4
      - name: Stage the public files
        run: |
          mkdir -p _site/topics
          cp index.html curriculum.json _site/
          touch _site/.nojekyll
          ids=""
          for d in topics/*/; do
            [ -d "$d" ] || continue
            id=$(basename "$d")
            if [ -f "$d/explainer.html" ]; then
              mkdir -p "_site/topics/$id"
              cp "$d/explainer.html" "_site/topics/$id/"
              if [ -d "$d/assets" ]; then cp -r "$d/assets" "_site/topics/$id/assets"; fi
              ids="$ids\"$id\","
            fi
          done
          echo "[${ids%,}]" > _site/published.json
      - uses: actions/configure-pages@v5
      - uses: actions/upload-pages-artifact@v3
        with:
          path: _site
      - id: deployment
        uses: actions/deploy-pages@v4
`
