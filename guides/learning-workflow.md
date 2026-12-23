# Research and learn: how to start a domain

A **domain** (also called a craft) is one subject you are learning, such as math, machine learning or medicine. Each domain is one folder, one private GitHub repository, and one public site at `<your domain>/<domain>/`.

## The loop

1. **Create the domain.** Research tab, "Create domain". This makes `~/knowledge/<domain>/` (set `HARNESS_KNOWLEDGE` to move it) with a curriculum, agent rules and a Vercel publish script.
2. **Add a topic.** Each topic is a folder for notes, sources and a build project.
3. **Research.** Pick where the model runs, launch a research tool, paste the brief. Save the result as `notes.md` and `sources.json`.
4. **Explain.** Learn tab. Pick the kind of topic, install the skill if asked, paste the prompt into your agent. The result is one HTML page, `explainer.html`.
5. **Build intuition.** Build a small program test first, so the idea has to work. Keep the raw test output.
6. **Publish.** Push to the private repo; Vercel redeploys the site.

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

The repository is private. Each domain has a `publish.sh` that copies only `index.html`, `curriculum.json` and each topic's finished `explainer.html` (with its `assets` folder) into `_site`, and its `vercel.json` tells Vercel to serve only `_site`. Notes, sources and build folders never reach the site. Run `sh publish.sh` in the folder to see exactly what will go public, and write nothing in an explainer that you would not put on the internet.

## Publishing under your own domain

Your main domain is served by the Vercel project built from `portfolio_web`, and `/math/` is a rewrite to a second Vercel project. Every domain works the same way:

1. Push the domain folder to a private GitHub repository (`gh repo create <domain> --private --source . --push`).
2. On vercel.com, Add New, Project, import that repository, Deploy. No settings to change: the domain's `vercel.json` has them. Note the production address, usually `<domain>.vercel.app` (Vercel adds a suffix if that name is taken).
3. Add three lines to `portfolio_web/vercel.json` and push it:

```json
"redirects": [{ "source": "/medicine", "destination": "/medicine/", "permanent": false }],
"rewrites": [
  { "source": "/medicine/", "destination": "https://medicine.vercel.app/" },
  { "source": "/medicine/:path*", "destination": "https://medicine.vercel.app/:path*" }
]
```

After that, every push to the domain's repository redeploys it.

Things to know:

- **No paid plan needed.** Vercel's free Hobby plan deploys private repositories. It allows 200 projects, so one per domain is fine. Hobby is for personal, non-commercial use; a paid domain would need Pro.
- **Keep the repository private.** It holds your notes and sources. GitHub Pages was the earlier plan, but on a free GitHub account it needs a public repository, which would publish those too.
- **Every link in a page is relative.** The page is served from `/medicine/`, so a link that starts with `/` would leave it. The starter follows this.
- **Do not add a custom domain to a domain project.** The main domain's rewrite is what puts it under the path.

## Extending /math

The `/math/` site is the Vercel project `ml-math-book`. Its source is not in any GitHub repository or folder on this Mac, so the first step is to find it: in Vercel, open the project and check Settings, Git. Then put the source in `~/knowledge/math`, add `curriculum.json`, `AGENTS.md`, `publish.sh` and `topics/` beside the existing pages (and add the existing pages to `publish.sh`), push to a private repository and connect it to the same project. The rewrite in `portfolio_web` stays as it is.

## Scaling

Adding a domain never touches another one: run Create domain, push the repo, import it on Vercel, add the three lines. The harness reads the folder, so the new domain shows up in both tabs straight away.
