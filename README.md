# DevEx Learning Harness

A local, single-web-view harness that brings six open-source tools together (learning, mapping, review, trail, spend, security). Use it to start a production project, or to understand an existing codebase, while learning best practices at your own level. Design notes and the original plan are in [DESIGN.md](DESIGN.md).

| Token Monitoring | Codebase Graph| Codebase schematic |
|:-------:|:-------:|:-------:|
| ![alt text](imgs/image%20(1).png) | ![alt text](imgs/image%20(2).png) | ![alt text](imgs/image%20(3).png) |

## Quick start

```sh
git clone https://github.com/mandelakibiriti/developerHarness.git && cd developerHarness
go install ./cmd/harness                       # Go 1.26+; binary lands in $(go env GOPATH)/bin
echo 'export PATH="$(go env GOPATH)/bin:$PATH"' >> ~/.zshrc && source ~/.zshrc

cd ~/code/my-project
harness init            # once per project: harness.json, rules/, tracks/, .claude/ skills and hooks
harness doctor          # optional: missing tools, with a fix for each
harness up              # prints the address, e.g. http://127.0.0.1:4400
```

Open the address, go to **Settings**, paste a model API key (Claude, NVIDIA NIM, DeepSeek, Gemini or OpenCode), press **Test key**, then **Save & use**. Stop with Ctrl+C or `harness down`.

- `init` never overwrites your files and git-ignores what it generated. If `.claude/settings.json` already exists, add the hooks yourself.
- Without installing: `go run ./path/to/developerHarness/cmd/harness …` (point at `cmd/harness`, not the repo root; a folder that contains the checkout needs `go work init && go work use developerHarness`).
- Several projects: run `harness init && harness up` in each; each gets its own port, keys, event log and evals. `harness projects` lists them.
- Update: `git pull && go install ./cmd/harness` in the harness folder, then `harness down && harness up` in each project. Files `init` already wrote are never overwritten; delete one and rerun `init` to take upstream changes.
- Optional tools: Agent Trail (`npm i -g @camtrik/agent-trail`, Node 22+) for Trail, `jq` for live activity, Plannotator and graphify for review and the Graph tab, Python/Node to run those languages in Explorer.

## The tabs

Set **Skill** in the top bar first: *beginner* (you write the code, with hints), *intermediate* (you review), *advanced* (the agent works behind gates).

| Tab | Do | Result |
|---|---|---|
| **Overview** | See the agent tools on this machine (**Launch ↗**, **Stop ■**, **Rescan ↻**, **Check for updates**, **Hub**) and the recommended ones (**Install ⤓** after you approve the exact command) | what is installed and running, and what has a newer version |
| **Research** | Create a knowledge domain and its topics, pick where the model runs, launch a research tool, **Copy prompt** for the research brief | `~/knowledge/<domain>/topics/<topic>/notes.md`, `sources.json` |
| **Learn** | Track each topic, copy the explainer prompt for the right skill, build a small project test first, copy the publish steps, **Copy command** to install an explainer skill | `explainer.html` per topic, a site at `/<domain>/` |
| **Architect** | Describe what you are building, **Generate spec**, edit, chat, **Review with Plannotator** | `docs/*.md` |
| **Map** | **Generate blueprint**; drag to pan, ⌘/Ctrl+scroll to zoom, click a card | `floorplan/plan.json` |
| **Explorer** | Edit a file, **▶ Run** (Go, Python, JavaScript), ask *Will this work?* | output and advice |
| **Graph** | Run `/graphify` in Claude Code first, then search and ask | answers about the code |
| **Trail** | Replay agent sessions; **Live activity** shows the harness timeline | what the agent did |
| **Telemetry** | Calls, tokens, time, errors and cost by feature and model | what it cost |
| **Evals** | Eval runs, proposed improvements, signals from daily use | whether the harness is improving |
| **Quality** | **Propose tests** from `docs/` before the code, **Run tests** as you build | proposed tests and what each proves; passed, failed and coverage per run |
| **Settings** | Paste a model API key, **Test key**, **Save & use**; **Re-test all** | keys in `.harness/llm.json` |

Every button names its action with an icon after the text. Every **Copy** button confirms with a small pill in the bottom corner.

Type `@` in the Architect, Map and Explorer boxes to attach a file or folder; the model then answers from those files. Hidden files, `.env`, keys and `node_modules` are never read. Cost: add `usd_per_mtok_in` and `usd_per_mtok_out` to `.harness/llm.json`; the budget is `budgets.per_feature_usd` in `harness.json`.

## Hub: every tool on this machine

The Overview tab and the **Hub** page (the Hub button, or `/hub/` on the harness address; `harness hub` serves it alone on :4390) show the same list: the agent tools on this machine (state, approximate memory, models, where prompts go), your harness projects, and recommended tools that are not installed yet.

The harness ships with a list of known agent tools ([catalog.json](internal/hub/catalog.json)) and checks for each one every time the page refreshes, so nothing needs configuring. Each tool shows one of:

- **running** (green): it answers on its address or has processes running.
- **ready** (green): installed and launchable, not running.
- **found, can't launch** (orange): it left files behind (for example `~/.gemini`) but there is no command to run.
- not installed: hidden with a count, or listed under **Recommended tools** if it helps the learning or software-factory workflows.

**Launch ↗** starts a tool's `start` command or opens its app (editors open on the project folder); **Stop ■** stops only what the hub started, and everything it started stops with the harness. **Install ⤓** shows the exact command first and runs only that command after you approve it (brew, or npm and pipx at a pinned version; macOS and Linux). Requests need the page's per-run token and the same origin.

`harness hub scan` prints the same check in the terminal, including the hidden tools.

To add a tool or change a built-in one, put an entry in `~/.config/harness/hub.json` (optional; see [hub.example.json](hub.example.json)). An entry with a known `id` changes only the fields it sets. A new tool needs an `id`, a `role` and a `detect` block (`bins` are command names, `paths` are fixed executables, `apps` are macOS app bundles, `dirs` are folders that must exist, `traces` are folders left behind); `health` (a local web address) or `process` (command-line fragments) says how to tell it is running.

### Keeping installs current

Installs never follow upstream on their own: each explainer skill is pinned to the commit that was reviewed, the skills CLI to one release (`skills@1.12.2`), and npm and pipx tools to one version. Homebrew tools are not pinned.

**Check for updates** (Overview, and the Updates table on the Hub page) asks GitHub and npm whether each pin has moved, and asks the local Homebrew which installed tools are outdated. The harness also checks on its own once a week while it runs; the last result is kept in `~/.config/harness/hub-logs/updates.json`, so a restart does not lose it. Only public repository and package names are sent.

Where something is newer, its row says **update available** (pinned → latest, and for a skill how many commits) with:

- **Copy update command**: for a skill, the same pinned install command at the newer commit; for npm, `npm install -g <package>@<latest>`; for Homebrew, `brew upgrade <formula>`. Run it in a terminal.
- **Review changes**: the GitHub compare page, the npm versions page or the formula page. Read it before you run the command.

A tool or skill that is not installed only shows the tag: Install and Copy command keep the reviewed pin. In the terminal, `harness hub updates [--json]` prints the same check.

To make a newer version the default, move the pin after reading the diff:

- for yourself, in `~/.config/harness/hub.json` (an entry for a built-in tool needs only its `id` and what it changes): `{"id": "anatomy", "install": {"manager": "skill", "package": "wheresryan22/anatomy", "version": "<new 40-character commit>"}}`
- for everyone, in `internal/hub/catalog.json`, in a pull request that says what the diff changed. Update `guides/skills-review.md` with it.

The skills CLI's own pin (`SkillsCLI` in `internal/hub/install.go`) moves with a harness update.

### Skills for every coding agent

A skill's command installs it for every coding agent the hub finds installed: `-a` lists them by the skills CLI's names (`claude-code`, `codex`, `opencode`, `gemini-cli`, `goose`, `cursor`, `hermes-agent`), and Claude Code when none is found. An agent that only left files behind does not count. The skills CLI puts each skill where that agent reads skills (`~/.claude/skills/` for Claude Code, `~/.agents/skills/` for Codex, OpenCode and others). The Learn tab treats a skill as installed if either folder has it. The Homebrew, npm and pipx commands are ordinary shell commands and work the same whichever agent or terminal runs them.

## Agent sessions in the top bar

**New session** in the top bar starts a coding agent on a task, in its own tmux session in the project folder. The dialog asks, in order:

1. **Run with:** Claude Code or OpenCode on their own sign-in (and Codex, Gemini CLI or Goose if installed), an API key saved in **Settings**, or a model server on this machine (Ollama, LM Studio or llama.cpp). An Anthropic key runs in Claude Code; any other key, and local models, run in OpenCode as an OpenAI-compatible provider.
2. **Model:** the models that choice offers: Claude Code's aliases, `opencode models`, the provider's own list for a key (the model picked in Settings first), or the local server's list.
3. **Task**, then 4. **Chip label** (optional).

tmux runs `harness session-exec <file>`, which reads a launch file only you can read, deletes it, and starts the agent: keys and the task never appear on a command line. A chosen OpenCode model runs in OpenCode's minimal screen (`opencode mini`), because its full screen starts on the model used last. Each session gets a chip: a green dot while it is working, amber when quiet, grey once it has ended, and its tokens so far. Click a chip to open the session in Terminal, copy its `tmux attach` command, stop it, or remove it once ended. tmux is required (`brew install tmux`).

Claude Code sessions report their tokens and cost to the harness over OpenTelemetry (`/otel/v1/metrics`); each session has its own key, and an export without it is refused. Other agents show their state only. The list is kept in `.harness/sessions.json` (readable by you only), and only pointers live there: each agent keeps its own conversation. An agent that asks something at start, such as Claude Code's folder trust question, waits until you open the session and answer.

## Research and Learn

The **Research** and **Learn** tabs run the learning workflow for one knowledge domain at a time: create a domain, add topics, research with the model route that fits, turn the notes into an offline HTML explainer with an agent skill, build a small project to get intuition, and publish the finished pages. Start with [guides/learning-workflow.md](guides/learning-workflow.md). Domains live in `~/knowledge/<domain>` (set `HARNESS_KNOWLEDGE` to move them). Paths are shown from your home folder, so prompts and commands read the same on any machine. Each domain is a private GitHub repository published by its own Vercel project. The explainer skills are reviewed in [guides/skills-review.md](guides/skills-review.md): copy a skill's one-line install command from the Learn tab and run it in a terminal.

## Project standards: scope, rules and gates

`harness init` (or `harness setup` in an existing project) asks what you are building, the key outcomes and which checks must pass. If `docs/` has markdown, that is the scope. Without a terminal use `--scope`, `--outcomes` and `--gate id=command`.

| File | What it is | Who changes it |
|---|---|---|
| `docs/project-brief.md` | scope and outcomes | you |
| `standards/rules.md` | project-specific rules for what a machine cannot decide | agents draft, you review |
| `standards/gates/<id>.md` | an approved gate: this is what runs | only you, via `harness gate approve` |
| `standards/gates/<id>.proposed.md` | a proposed gate; does not run | anyone |
| `standards/tests/<TestName>.md` | a test proposed before the code: what it proves, what it covers | the model proposes (Quality tab), you edit |

Commit `standards/`, then tell your agent to use the **project-standards** skill: it reads the brief and docs and proposes a gate or rule per outcome.

A gate is markdown. Only `command` is required; also `cwd`, `inputs`, `toolchain`, `timeout` (default `10m`) and `cache: false`.

```markdown
---
command: npm run e2e -- checkout
inputs: web/**, e2e/**, package-lock.json
toolchain: node --version
---
A customer can pay (docs/prd.md, Checkout).
```

```sh
harness gate run [--fresh] [id…]   # exit 0 pass, 1 fail, 3 unknown
harness gate approve [id…]         # a person, at a terminal
```

Verdicts are remembered in `.harness/events.jsonl` under a fingerprint of the `inputs` files, the gate definition and the `toolchain` output; change any and it reruns. `unknown` (not found, killed, timed out) is never green or remembered. Agents cannot run `gate approve` or weaken a gate.

## Quality: tests before and while you build

The **Quality** tab keeps the test plan honest. **Propose tests** has the model read `docs/` and write one `standards/tests/<TestName>.md` per outcome, failure cases included; existing proposals are never replaced. The file name is the Go test function it will become. As you build, **Run tests** (or `harness qe run` after each step) runs `go test` with coverage in every Go module, records the counts, and the tab shows: what each proposed test proves and whether it is still only proposed, passing or failing; every test in the last run with its doc comment (or its name in words); tests nobody proposed; and a chart of passed, failed and coverage for each run. Coverage is the mean of each module's statement coverage.

```sh
harness qe run     # run the tests, record the run; exit 1 if any fail
harness qe list    # proposed tests and where each stands
```

Go only so far: other stacks are not run. A test is matched to its proposal by name, so rename one and it shows as not proposed.

## The guard

`init` adds a `PreToolUse` hook (`harness guard`). Before the agent edits, writes, reads or runs anything, it checks `context/guardrails/guard.json` and refuses (exit 2) tampering with tests (skips, always-true assertions, `nolint`, `@ts-ignore`), edits to the guard or `harness.json`, secret reads (`.env`, keys, `~/.ssh`), and dangerous commands (force push, `reset --hard`, `--no-verify`, `sudo`, `curl | sh`, and the human approvals `scope --confirm`, `promote --apply`, `improve apply`, `gate approve`, `store delete|allow`). Refusals are logged as `guard-block` events. Score the rules with `harness guard eval`. It is regex matching: it raises the cost of cheating, not a proof.

| Agent | Wiring | Status |
|---|---|---|
| Claude Code | hook in `.claude/settings.json` | tested end to end |
| opencode | `.opencode/plugins/harness-guard.js` | tested against the real binary, not a live session |
| Codex CLI | a `PreToolUse` hook running `harness guard` | payload never run against Codex; check on your version |

## Improving the harness with evals

An eval task is `practice-problems/<id>/` (a test that fails before the work), `practice-problems/<id>.json` (`id, skill, goal, cwd, process`) and `evals/tasks/<id>.json` (`id, prompt, problem`). See [evals/README.md](evals/README.md).

```sh
harness improve split                              # once: fix the held-out tasks
RUN=$(harness improve begin --task <id>)
HARNESS_RUN=$RUN claude -p "<the task prompt>"
harness improve end --run $RUN                     # runs the test; editing the test cannot pass
harness improve propose                            # suggests edits to rules, tracks, context, skills
harness improve apply --base V --cand C            # on a branch, a person
harness improve report --base V --cand V --split test   # adopt only if it says proposable
```

Results appear in the **Evals** tab.

## The standards store (optional)

`harness-store` keeps standards, gate history and judged eval runs from all your projects: a protobuf API (gRPC, gRPC-Web or JSON, [proto/store/v1/store.proto](proto/store/v1/store.proto)) and an HTML view. Without a `store` in `harness.json`, nothing leaves your machine. Only approved gates, rule packs, verdict names/results/seconds, judged scores and agent session totals are sent; never source, output, paths or error text. Sync runs in the background and never delays a gate.

**Run it**
```sh
docker build -f Dockerfile.store -t harness-store .
docker run -d -p 127.0.0.1:8080:8080 -v harness-store:/data -e HARNESS_STORE_TOKEN="$(openssl rand -hex 24)" harness-store
# or: HARNESS_STORE_TOKEN=… go run ./cmd/harness-store      (127.0.0.1:4480, SQLite)
# or keep only a hash: HARNESS_STORE_TOKEN_SHA256="$(harness secret show store-hash)"
```
Set `HARNESS_STORE_DB` (or `POSTGRES_URL` / `DATABASE_URL`) to a `postgres://` URL to use Postgres. The browser login is any user name with the token as the password. One token, no roles. The client refuses plain `http://` except to localhost.

**Vercel** ([api/index.go](api/index.go), [vercel.json](vercel.json)): import the repo, set Deployment Protection to *Disabled* (the store has its own token), add a Neon Postgres from Storage (sets `POSTGRES_URL`), add `HARNESS_STORE_TOKEN` (24+ characters), deploy. To give previews their own database, connect a second Neon database to Preview only and the first to Production only, each with its own prefix (for example `PROD_HARNESS_` and `PREVIEW_HARNESS_`), and add a Preview-only `HARNESS_STORE_TOKEN`: the store uses the one `*_POSTGRES_URL` its environment sees, and refuses to guess if it sees more than one. Previews behind Vercel's Deployment Protection redirect to a login page; to sync to one, create a *Protection Bypass for Automation* secret in the project's Deployment Protection settings and set it as `HARNESS_STORE_BYPASS` next to `HARNESS_STORE_TOKEN`. The client sends it as `x-vercel-protection-bypass` and, as with the token, never follows a redirect. Check `https://<app>.vercel.app/healthz`. Verified end to end with two projects posting to a Vercel and Neon deployment.

**The planner moved out.** The personal planner (day, week, month and year; accounts, an encrypted vault, agent sessions per account) is its own project, `portal_planner`, with its own deployment and database. The store no longer serves `/planner`, `/admin` (People) or `/api/app/*`: the old planner addresses answer 404, and link to the new one when `HARNESS_PLANNER_URL` is set. The store keeps its token, standards, verdicts, runs, encrypted backups and the store token's own agent sessions. Planner account sync tokens (`hsu_…`) are not accepted here; linking a harness to the planner comes in a later change. The old `app_*` tables, and backups an account wrote, stay in the database untouched; nothing reads them, and they can be dropped once you have confirmed the planner has everything.

**Backups page and moving the store.** `/admin` lists each project's encrypted backups (sign in with any user name and your store token). To read one, paste its key (the contents of your `backup.key`) into the page: it decrypts in the browser with Web Crypto, searches chats and events there, and can download the plain JSON; the key and the plaintext never reach the server. To move the store to another database, run `harness-store migrate --from <db> --to <db>` (a Postgres URL or a SQLite file): it prints row counts and writes nothing until you add `--apply`, then copies into an empty target in one transaction and leaves the source untouched. Then point `HARNESS_STORE_DB` (or `POSTGRES_URL`) at the new database.

**One secret.** `harness secret new` (or Settings › Secret › Make a secret) makes one string, `hs1_…`, kept only on this computer (next to `backup.key`, readable only by you). From it the harness makes, with HKDF-SHA256, the store's sign-in token and the key that encrypts your backups; the secret itself is never sent, and neither value leads back to it or to the other. Put it in your password manager. On the store, set `HARNESS_STORE_TOKEN_SHA256` to `harness secret show store-hash` and remove `HARNESS_STORE_TOKEN`: the store then keeps only a hash, so neither its database nor its settings can sign in or read a backup (it accepts both while you switch). To try a preview deployment first, give it its own secret and point one terminal at it: `export HARNESS_SECRET_FILE=~/Library/Application\ Support/harness/secret-preview HARNESS_STORE_URL=https://<preview>.vercel.app HARNESS_STORE_BYPASS=…`, then `harness secret new` once and set the preview's `HARNESS_STORE_TOKEN_SHA256` to `harness secret show store-hash`; production's token and backups are never touched. On a new computer, `pbpaste | harness secret import` signs in and opens every backup made with it. With no token saved or exported, the store token comes from the secret. Backups made before the secret still open with `backup.key`; the store's Backups page opens new ones with `harness secret show backup-key`.

**Sealed sessions, on a schedule.** With a secret, agent sessions no longer go to the store in the clear: one summary (totals, the last 30 days, the newest 200 sessions; no code, tasks or conversations) is sealed with a key made from the secret and sent every hour, or as set in Settings › Remotes (15 minutes to 24 hours, or only when asked), with a backup when any chat or log changed. The store keeps the newest and cannot read it; *Read back* opens it here. The store's own Command center page therefore stops showing new sessions. A planner gets the same sealed summary (portal_planner opens it in its vault with `harness secret show sessions-key`). Any server can receive them: [guides/remote-api.md](guides/remote-api.md).

**Where backups and sessions go is yours alone.** The store's and planner's addresses, project names and tokens are kept in a file in your user config folder (`~/Library/Application Support/harness/remotes.json` on macOS, readable only by you), one entry per project folder, never in `harness.json` or the repo. Set them in Settings › Remotes (Save, Test, Remove) or with `harness remote set store|planner --url https://… --project NAME --token -` (the token is read from stdin, so it stays out of your shell history: `pbpaste | harness remote set store --token -`). `harness remote list` shows them without tokens. Exported `HARNESS_STORE_TOKEN`, `HARNESS_PLANNER_TOKEN`, `HARNESS_PLANNER_URL` and the `*_BYPASS` variables still win, for CI and scripts. An older `harness.json` with a `store` or `planner` block keeps working: Settings shows a warning and *Move to this computer* (or `harness remote import`) copies it over; then delete the blocks. `harness.json` itself is no longer tracked here: copy `harness.example.json`, or let `harness init` write one, which never includes a store or planner.

**Link a planner.** To send this machine's agent sessions to a [portal_planner](https://github.com/mandelakibiriti/portal_planner), make a sync token (`hsu_…`) in the planner's Settings and add the planner under Settings › Remotes with it. Only agent sessions are sent: never code, task text or conversations. They go in the background after each gate run, from Settings › Remotes (Send sessions now), or with `harness planner sync`; `harness planner status` shows the last result. The store still gets standards, verdicts, runs and the encrypted backups.

**Use it**
```sh
harness setup --store https://<app>.vercel.app --project shop     # in each project; saved to your local remotes file
pbpaste | harness remote set store --token -                       # the store token, from the clipboard
harness store status | sync | projects | insights [--json]
harness store pull --from other-project          # its gates arrive as proposals; nothing runs until you approve
harness improve report --pooled --base V --cand V  # judged across all projects
harness store delete --project NAME              # a person at a terminal; type the name to confirm
harness store allow  --project NAME              # let a deleted project publish again
```
**Agent sessions:** each sync also sends the top-bar sessions in `.harness/sessions.json`: agent, what it ran with, model, start and end, tokens (input, output, cache), cost, and the gate checks that ran in the project while it was open (evals, passed). The task, the chip label and the telemetry key stay on your machine. A session is sent again while it runs, and the store keeps the latest copy. The store's home page opens with the command center: sessions and tokens today, the last 30 days, a row per day and the newest sessions; each project page shows its own. `ListSessions` returns the same as JSON.

Pooled evidence needs a version in at least 5 runs in at least 2 projects; a candidate is proposable at mean score +1.0, pass rate not lower and no more than 10% slower. A version id hashes the whole compiled context, so only projects with identical context files compare. Delete removes a project's gates, rules, verdicts, runs and agent sessions and leaves a tombstone so a stale copy cannot repost; there is no delete button on the web view. Direct API: `POST /store.v1.StandardsService/{GetStandards,DeleteProject,…}` with `Authorization: Bearer $HARNESS_STORE_TOKEN`. Regenerate the API code with `go run github.com/bufbuild/buf/cmd/buf@v1.76.0 generate`.

## Command reference

Run from the project folder (`init` and `projects` work anywhere).

| Command | Does |
|---|---|
| `harness init [folder] [--port N]` | set up a project |
| `harness setup [--scope --outcomes --gate id=cmd --store URL --project NAME]` | scope, rules, gates, store |
| `harness up [--profile core\|observe\|security] [--level …] [--goal "…"]` | start it |
| `harness hub [--config path]` / `hub scan` / `hub updates [--json]` | this machine's tools and projects / the same check in the terminal / pinned installs vs upstream |
| `harness down` / `status` / `projects` / `doctor` | stop, state, list projects, check tools |
| `harness level <beginner\|intermediate\|advanced>` | change level (restart to apply) |
| `harness gate run [--fresh] [id…]` / `list` / `propose` / `approve` | the gates (see above) |
| `harness gate --name N --result pass\|fail\|unknown` | record a decision with nothing to execute |
| `harness store sync\|status\|pull\|projects\|insights\|delete\|allow` | the store |
| `harness improve split\|check\|propose\|apply\|begin\|end\|judge\|report\|runs` | the eval loop |
| `harness qe run` / `qe list` | run the Go tests and record them / list proposed tests |
| `harness guard` / `guard eval` | the hook / score its rules |
| `harness context compile [--mode --level --domain]` | print the compiled agent context |
| `harness graph embed\|search\|recall` | the code graph |
| `harness mcp` | stdio MCP server (Code Mode: search, describe, execute) |
| `harness scope [--confirm]` | confirm the security scope (a person) |
| `harness cost --amount USD [--feature name]` | record spend |
| `harness practice <problem.json>` / `promote [--apply]` | run a practice problem / promote the learner's level |

## Windows

The binaries build and the test suite runs in CI on Windows, but the full harness has not been used on a Windows machine. Differences: `down` force-kills the process tree (use Ctrl+C), the Claude Code hooks need Git Bash and `jq`, Explorer runs `python` not `python3`, TokenTelemetry's `./start.sh` cannot run, `llm.json` is not permission-protected, and the eval commands above need Git Bash.

## If something goes wrong

| Symptom | Fix |
|---|---|
| `command not found: harness` | put `$(go env GOPATH)/bin` on PATH, or use `go run ./…/cmd/harness` |
| `no harness.json here` | in a project: run `harness init`, or `cd` to one that has it. In a clone of this repo: `cp harness.example.json harness.json` (it is each install's own, so not in git) |
| `listen …: is another harness already running?` | `harness down` in that project, or change `listen` |
| Model menu says *No working key* | Settings → test the key again |
| Trail failed to start | read `.harness/logs/trail.log`; check `agent-trail` is on PATH |
| No live activity from Claude Code | install `jq`; check the hooks in `.claude/settings.json` |
| A web page change does not appear | rebuild and restart: the page is built into the binary |
| Store: `401` | the token is wrong; the password is the token, any user name |
| Store: `failed_precondition … deleted` | `harness store allow --project NAME` |

**Security.** The harness listens only on your machine. Explorer's **Run** executes code as you, with no sandbox. Agent Trail indexes the sessions of all your projects. ARTEX is an offensive tool: it runs only in the `security` profile after `harness scope --confirm`.
