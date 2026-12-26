package harness

// Starter files for a new knowledge domain. One domain is one private GitHub
// repository, deployed by its own Vercel project and served under the main
// domain by a rewrite, the way /math/ is.

const craftReadme = `# %s

A knowledge domain for the Knowledge Harness. This folder is meant to be one **private** GitHub repository. Only the finished explainers are published, as the site at /%s/.

## Layout

- curriculum.json lists the topics in learning order.
- topics/<topic>/notes.md and sources.json are the research (private, never published).
- topics/<topic>/explainer.html, explainer-2.html … are the pages you learn from (all published; the site links the newest).
- topics/<topic>/build/ holds the project you build to get intuition (private).
- index.html, kit/ and api/nvidia.js are the reader: contents on the left, the page in the middle, a tutor chat on the right. The harness writes them (Learn > Publish > Update the reader); don't edit them here.

## Publish, once

1. In this folder: git init -b main && git add -A && git commit -m "start"
2. gh repo create <name> --private --source . --push
3. On vercel.com: Add New, Project, import this repository and deploy. vercel.json here tells Vercel to run publish.sh and serve only _site. Note the production address it gives you (for example %s.vercel.app).
4. Add the redirect and the two rewrite lines for this domain to the vercel.json of the project that owns your main domain.

Every push to main redeploys. Run sh publish.sh locally to see exactly what will be public.

The Learn tab in the harness shows the exact lines.
`

const craftAgents = `# Working in the {{domain}} domain

Read this before you write anything here.

## Rules

1. **Sources.** Every factual claim in notes.md cites an entry in sources.json (title, url, publisher, date, why it matters). A claim you could not source is marked UNSOURCED. Quote no more than 15 words from any source.
2. **Explainers.** topics/<topic>/explainer.html is one self-contained page that works offline from a relative path. Its head has a meta tag naming the domain, topic, level, the skill and model that made it, and the date. It ends with five "check yourself" questions and a list of its sources. It makes no network requests when opened.
3. **Public and private.** Only the explainer pages (explainer.html, explainer-2.html … and an assets folder beside them) are published; the site links the newest. Notes, sources and the build folder are private, so nothing secret goes into an explainer.
4. **Build.** The project in build/ is written test first: a failing test is committed before the code that makes it pass. Keep the raw test output in build/evidence/.
5. **Health and medicine.** Any page on a health topic says it is for education and is not medical advice.
`

// craftPublish stages the public files into _site. Vercel runs it on every push
// and serves only _site, so notes, sources and build folders never reach the site.
const craftPublish = `#!/bin/sh
# Copies the reader (index.html and kit/), the curriculum and every explainer
# version into _site. published.json maps each topic to its pages, oldest
# first; the reader opens the newest. api/ stays at the repo root, where
# Vercel serves it as functions.
set -eu
rm -rf _site
mkdir -p _site/topics
cp index.html curriculum.json _site/
if [ -d kit ]; then cp -R kit _site/kit; fi # the reader: contents, page and tutor
json=""
for d in topics/*/; do
  [ -d "$d" ] || continue
  id=$(basename "$d")
  # explainer.html is version 1, explainer-N.html version N
  pages=$(cd "$d" && ls 2>/dev/null | grep -E '^explainer(-[0-9]+)?\.html$' | awk -F'[-.]' '{print ($2 == "html" ? 1 : $2) " " $0}' | sort -n | cut -d' ' -f2)
  [ -n "$pages" ] || continue
  mkdir -p "_site/topics/$id"
  list=""
  for f in $pages; do
    cp "$d$f" "_site/topics/$id/"
    list="$list\"$f\","
  done
  if [ -d "${d}assets" ]; then cp -R "${d}assets" "_site/topics/$id/assets"; fi
  json="$json\"$id\":[${list%,}],"
done
echo "{${json%,}}" > _site/published.json
`

const craftVercel = `{
  "$schema": "https://openapi.vercel.sh/vercel.json",
  "framework": null,
  "installCommand": "",
  "buildCommand": "sh publish.sh",
  "outputDirectory": "_site"
}
`
