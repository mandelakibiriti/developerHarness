# Research and learn: how to start a domain

A **domain** (also called a craft) is one subject you are learning, such as math, machine learning or medicine. Each domain is one folder, one private GitHub repository, and one public site at `<your domain>/<domain>/`.

## The loop

1. **Create the domain.** Research tab, "Create domain". This makes `~/knowledge/<domain>/` (set `HARNESS_KNOWLEDGE` to move it) with a curriculum, agent rules and a publishing workflow.
2. **Add a topic.** Each topic is a folder for notes, sources and a build project.
3. **Research.** Pick where the model runs, launch a research tool, paste the brief. Save the result as `notes.md` and `sources.json`.
4. **Explain.** Learn tab. Pick the kind of topic, install the skill if asked, paste the prompt into your agent. The result is one HTML page, `explainer.html`.
5. **Build intuition.** Build a small program test first, so the idea has to work. Keep the raw test output.
6. **Publish.** Push to a private repo; the site updates.

Open the domain folder in your agent with `cd ~/knowledge/<domain> && claude`. The folder's `AGENTS.md` holds the rules every agent must follow there.

## Where the model runs

| Route | Use it for | Why |
|---|---|---|
| Public sources | finding and reading public material | free models are fine, but the free endpoints log what you send |
| Private material | your own notes, anything confidential | a local model (Ollama or Magnitude) keeps it on this Mac |
| Synthesis and planning | turning sources into a learning path | Claude is better at long reasoning, so spend tokens there, not on searching |

RTK (a Recommended tool) trims command output before the model reads it, which cuts tokens on the tool-heavy steps. Installing it changes no agent; hooking it in is a separate `rtk init`.

## Choosing the explainer skill

| The topic is | Skill |
|---|---|
| an idea or concept | anatomy |
| how parts fit together, or a process or state machine | SeeCode |
| a physical machine | teardown |
| biology or medicine | anima |
| queues, throughput or a pipeline | factory |

See [skills-review.md](skills-review.md) for what each does and what to watch for.

## What is public and what is not

The repository is private, but a GitHub Pages site is public. The workflow in each domain publishes only `index.html`, `curriculum.json` and each topic's `explainer.html`. Notes, sources and the build folder are never copied into the site, so write nothing in an explainer that you would not put on the internet.

## Publishing under your own domain

Your main domain is served by Vercel, and `/math/` today is a Vercel rewrite to a separate Vercel project. Pages fit the same pattern, and each new domain is three lines in the main project's `vercel.json`:

```json
"redirects": [{ "source": "/medicine", "destination": "/medicine/", "permanent": false }],
"rewrites": [
  { "source": "/medicine/", "destination": "https://<github-user>.github.io/medicine/" },
  { "source": "/medicine/:path*", "destination": "https://<github-user>.github.io/medicine/:path*" }
]
```

Things that make or break it:

- **A private repository needs GitHub Pro or Team to publish Pages.** The published site is public either way.
- **Do not add a CNAME file or a custom domain to a domain repo.** That would override the path. The starter has none.
- **Every link in a page is relative.** The page is served from `/medicine/`, so a link that starts with `/` would leave it. The starter and its landing page follow this.
- **Make the repo private before the first publish.** Making a repo private later unpublishes its site.
- **Not tested yet:** the rewrite to a real Pages site. Try it on the first domain and check a deep link and a hard refresh.

## Scaling

Adding a domain never touches another one: run Create domain, push the repo, add the three lines. The harness reads the folder, so the new domain shows up in both tabs straight away.
