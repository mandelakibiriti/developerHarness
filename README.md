# DevEx Learning Harness: design, plan and execute

A local, single-web-view harness that brings six open-source tools together. You use it to start a new production project, or to understand an existing codebase, while learning full-stack best practices at your own level.
| Token Monitoring | Codebase Graph| Codebase schematic |
|:-------:|:-------:|:-------:|
| ![alt text](imgs/image%20(1).png) | ![alt text](imgs/image%20(2).png) | ![alt text](imgs/image%20(3).png) |

**Start with the [step-by-step guide](#getting-started).** Sections 1 onwards are the design and plan; where they differ from the guide, the guide describes what is built.

---

## Getting started

The harness is a single program. You build it once, then initialise it in each project you want it to track.

### Install with an AI agent

Paste this into Claude Code (or another coding agent) from the project you want to track:

````text
Install the DevEx harness from https://github.com/mandelakibiriti/developerHarness for this project.

1. Check `go version` is 1.26 or newer. If not, stop and tell me.
2. Clone the repo into a folder next to this project (not inside it) and run
   `go install ./cmd/harness` there.
3. If `harness` is not found, add `$(go env GOPATH)/bin` to PATH in my shell profile, then
   verify `harness` prints its usage.
4. In THIS project's root run `harness init`, then `harness doctor`. Report any failed check
   and its fix. Do not install optional tools without asking.
5. Run `harness up` in the background and tell me the address it prints.
6. Do not enter API keys. Tell me to add one in Settings.
Do not overwrite existing files, and do not edit .claude/settings.json: if it already exists,
tell me which hooks to add.
````

### Step 1. Check what you need

| Need | For | Required? |
|---|---|---|
| Go 1.26+ | building the harness | to build only |
| An API key (Claude, NVIDIA NIM, DeepSeek, Gemini or OpenCode) | chat, specs, blueprints | for AI features |
| [Agent Trail](https://github.com/camtrik/agent-trail) (`npm install -g @camtrik/agent-trail`, Node 22+) | the Trail tab | optional |
| `jq` | live activity from Claude Code hooks | optional |
| Python, Node | running that language in Explorer | optional |
| [Plannotator](https://github.com/backnotprop/plannotator), graphify | spec review, the Graph tab | optional |

### Step 2. Build and install

```sh
git clone https://github.com/mandelakibiriti/developerHarness.git && cd developerHarness
go install ./cmd/harness          # writes the binary to $(go env GOPATH)/bin, usually ~/go/bin
```

That folder is often not on your PATH, and then `harness` gives `command not found`. Add it once
(zsh shown; use `~/.bashrc` for bash), then check:

```sh
echo 'export PATH="$(go env GOPATH)/bin:$PATH"' >> ~/.zshrc && source ~/.zshrc
harness                           # prints the usage; "command not found" means PATH is still wrong
```

**Without installing.** Run it with `go run`, pointing at `cmd/harness` (not the repository root).
For example, with the harness cloned inside your project:

```sh
cd ~/code/my-project              # contains developerHarness/
go work init                      # once; skip if the folder already has a go.work
go work use developerHarness      # once; without these Go says "go.mod file not found"
go run ./developerHarness/cmd/harness init
go run ./developerHarness/cmd/harness up
```

To hand binaries to others instead, run `bash scripts/package.sh`. It writes macOS, Linux and
Windows builds plus `SHA256SUMS` to `dist/`. Copy the one for your platform onto your PATH:

```sh
cp dist/harness-darwin-arm64 /usr/local/bin/harness     # Apple Silicon; darwin-amd64 for Intel
```

### Step 3. Initialise a project

```sh
cd ~/code/my-project
harness init                      # always first: `up` needs the harness.json this writes
harness doctor                    # optional: reports missing tools, with a fix for each
```

You can also run `harness init path/to/project --port 4500` from anywhere. `init` writes `harness.json`, `rules/` (chosen from your project's languages), `tracks/`,
`.claude/` skills and hooks, and `.mcp.json`. It never overwrites a file you already have, and
adds what it generated to `.gitignore` (`.harness/`, `harness.json`, `.mcp.json`, `rules/`, `tracks/`, `floorplan/`, `graphify-out/`, a harness checkout inside the project, and only the `.claude/` files it wrote). Your own `docs/` and existing files stay tracked. If you already have `.claude/settings.json`, add the harness
hooks (§6) yourself.

### Step 4. Start it

```sh
harness up                        # prints the address, e.g. http://127.0.0.1:4400
```

Open the address in your browser. The top bar shows which project this instance tracks. Leave the
terminal open; stop with **Ctrl+C**, or run `harness down` from the project folder.

### Step 5. Connect a model

1. Open **Settings**.
2. Choose a provider, paste its API key, press **Test key**.
3. Pick a model, press **Save & use**.

Repeat for other providers. The **Model** menu in the top bar lists every model whose key works.
Keys are stored as plain text in `.harness/llm.json`, one set per project.

### Step 6. Work through the tabs

Set **Skill** in the top bar first: *beginner* means you write the code with hints,
*intermediate* means you review, *advanced* lets the agent do more behind gates.

| Order | Tab | What to do | Result |
|---|---|---|---|
| 1 | **Architect** | Describe what you are building, press **Generate spec** (**Stop** cancels). Edit the documents, discuss them in the chat beside them, then **Review with Plannotator** | `docs/*.md` |
| 2 | **Map** | Press **Generate blueprint**. Drag to pan, ⌘/Ctrl+scroll to zoom, click a card for its dependencies and endpoints | `floorplan/plan.json` |
| 3 | **Explorer** | Click a file in the sidebar, edit, press **▶ Run** (Go, Python, JavaScript). Ask the agent *Will this work?* | Output and advice |
| 4 | **Graph** | Run `/graphify` in Claude Code first, then search a node and ask about its connections | answers about the codebase |
| 5 | **Trail** | Replay your coding agents' sessions; **Live activity** shows the harness timeline | what the agent did |
| 6 | **Telemetry** | Calls, tokens, time, errors and cost by feature and model | what it cost |
| 7 | **Evals** | Eval runs and their outcomes, proposed improvements, signals from daily use | whether the harness is improving |

**Attach files with `@`.** In the Architect, Map and Explorer text boxes, type `@` to pick a file or
folder from the project (arrows and Enter, or click). The harness then reads those files and the
model answers from them alone, e.g. `Map @docs/spec into a modular monolith`. Without an `@`,
Architect and Map still read everything under `docs/`, including subfolders. Hidden files, `.env`,
keys and `node_modules` are never offered or read, and large folders are cut to a size limit.

**Agent Trail's look.** With `"theme": "shadcn"` on the `trail` tool in `harness.json` (new
projects have it), the Trail tab shows Agent Trail at `http://trail.localhost:<port>/`, where the
harness adds its own colours and follows your light/dark choice. Agent Trail itself is not
modified. Remove the line for its original look; a browser that cannot resolve `*.localhost`
gets the original automatically. The stylesheet targets Agent Trail 0.1.7.

**Overview** explains the flow and launches the tools found on your machine. Editor contents in
Explorer are not saved to disk.

**Cost tracking.** To see cost, add `"usd_per_mtok_in"` and `"usd_per_mtok_out"` (USD per million
tokens) to `.harness/llm.json`, then restart. Saving in Settings removes them, so add them last.
The budget limit is `budgets.per_feature_usd` in `harness.json`.

### Step 7. Run several projects

```sh
cd ~/code/project-a && harness init && harness up     # http://127.0.0.1:4400
cd ~/code/project-b && harness init && harness up     # next free port, 4410
harness projects                                      # every project and whether it runs
```

Each has its own port, keys, event log, docs and evals. One Agent Trail serves them all: the
instance that started it stops it when that instance stops.

### Step 8. Improve the harness with evals

An eval task needs three things (see [evals/README.md](evals/README.md)):

- `practice-problems/<id>/`: a small folder with a test that **fails before** the work is done
- `practice-problems/<id>.json`: `{"id", "skill", "goal", "cwd", "process"}`, where `process` runs that test
- `evals/tasks/<id>.json`: `{"id", "prompt", "problem"}`

```sh
harness improve split                      # once: fixes which tasks are held out
RUN=$(harness improve begin --task <id>)
HARNESS_RUN=$RUN claude -p "<the task prompt>"
harness improve end --run $RUN             # runs the test; a run that edited the test cannot pass
harness improve propose                    # suggests edits to rules, tracks, context, skills
harness improve apply --base <version> --cand <candidate>     # on a branch
harness improve report --base <old> --cand <new> --split test # adopt only if this says proposable
```

Results appear in the **Evals** tab.

### Step 9. Update a running project

Each project runs the binary you installed, with the web page built into it, so updating means
rebuilding that binary and restarting. Your `harness.json`, keys, docs and event log are untouched.

```sh
cd path/to/developerHarness && git pull && go install ./cmd/harness     # new binary
cd ~/code/my-project && harness down && harness up                      # restart; refresh the browser tab
```

Using `go run` instead? Just `git pull` and restart. Rules, tracks and skills that `init` already
wrote are never overwritten, so you keep your edits but also miss upstream changes to them: to take
one, delete that file from your project and run `harness init` again. `harness setup` adds skills the
project does not have yet, offers the guard hook, and proposes gates. Compiled context (`context/`)
falls back to the built-in defaults, so you get those changes without doing anything.

### The guard: what the agent is guarded from doing

`harness init` adds a `PreToolUse` hook (`harness guard`) to `.claude/settings.json`. Before the agent
edits, writes, reads or runs anything, the guard checks against `context/guardrails/guard.json` and
refuses with exit 2. It stops:

- **tampering**: skipping or isolating tests, always-true assertions, removing assertions from a test,
  `nolint`/`@ts-ignore`/`eslint-disable`/`NOSONAR`, and CI or script edits that stop a check failing the build
- **editing the guard itself**: `context/guardrails/`, `.claude/settings.json` and `harness.json` are human-only
- **secrets**: reading or writing `.env`, keys, `llm.json`, `~/.ssh`, and printing the environment
- **dangerous commands**: force push, `git reset --hard`, `git clean -f`, `--no-verify`, `rm -rf` of a root, `sudo`,
  `curl | sh`, deleting a test, and the human approvals `harness scope --confirm`, `promote --apply`, `improve apply`

Each refusal is logged as a `guard-block` event. The rules are plain regexes in that JSON file; edit them
by hand. A broken file falls back to the built-in rules, never to none. Check your rules against the labelled
corpus (`evals/guard-cases.json`) with `harness guard eval`: it prints cheats caught and false blocks.

A project made before this change has no hook: add the `PreToolUse` block from
[internal/scaffold/scaffold.go](internal/scaffold/scaffold.go) (`claudeSettings`) to its `.claude/settings.json`.
The guard is regex matching, so it raises the cost of cheating rather than proving it impossible.

**Other agents.** The rules and `harness guard eval` are agent-neutral; only the hook wiring differs.

| Agent | Wiring | Status |
|---|---|---|
| Claude Code | `PreToolUse` hook in `.claude/settings.json` (written by `init`) | tested end to end |
| opencode | `.opencode/plugins/harness-guard.js` (written by `init`) pipes each call to `harness guard` | plugin tested against the real binary; not run inside a live opencode session |
| Codex CLI | a `PreToolUse` hook running `harness guard`; `apply_patch` is parsed per file | payload shape taken from third-party docs, never run against Codex: check it on your version |

### Project standards: scope, rules and gates

`harness init` sets these up with you (run `harness setup` in a project that already has a harness). It asks what you are building, the key outcomes and which checks must pass. If `docs/` already holds markdown, that is the scope and the first two questions are skipped. Without a terminal, use `--scope`, `--outcomes` and `--gate id=command`.

| File | What it is | Who changes it |
|---|---|---|
| `docs/project-brief.md` | scope and outcomes, or links to your documents; the Architect and the blueprint read it | you |
| `standards/rules.md` | rules only this project has, for what a machine cannot decide | agents draft, you review |
| `standards/gates/<id>.md` | an approved gate: this is what runs | only you, with `harness gate approve` |
| `standards/gates/<id>.proposed.md` | a proposed gate: does not run | anyone |

Commit `standards/`. Then tell your agent to use the **project-standards** skill: it reads the brief and the documents, and proposes a gate or a rule for each outcome.

A gate is a markdown file:

```markdown
---
command: npm run e2e -- checkout
inputs: web/**, e2e/**, package-lock.json
toolchain: node --version
---

A customer can pay (docs/prd.md, Checkout).
```

Only `command` is required. Also available: `cwd`, `timeout` (default `10m`) and `cache: false` for checks that use the network or are flaky.

```bash
harness gate run            # every approved gate: exit 0 pass, 1 fail, 3 unknown
harness gate run checkout   # one of them
harness gate approve        # review proposals; a changed gate shows old and new
```

**When a gate runs again.** The verdict is remembered in `.harness/events.jsonl` under a fingerprint of the files in `inputs` (default: every file, untracked ones included), the gate's definition and the `toolchain` output. Change any of them and it runs; otherwise the log answers. `--fresh` forces a run. If `inputs` is too narrow you will be served a stale pass, so leave it out unless you are sure.

**Verdicts.** `unknown` means the check could not say: command not found, killed, timed out. It is never green, never remembered and never counts toward promotion. Outside a git repository nothing is remembered. `harness gate --name X --result …` still records a decision that has nothing to execute, such as `plan-approval`, but it is refused for a gate the harness runs.

### The standards store (optional)

`harness-store` keeps the standards and gate history of all your projects in one place: a protobuf API and an HTML view on one port, over one SQLite file. Without a `store` in `harness.json`, nothing leaves your machine.

```bash
docker build -f Dockerfile.store -t harness-store .
docker run -d -p 127.0.0.1:8080:8080 -v harness-store:/data -e HARNESS_STORE_TOKEN="$(openssl rand -hex 24)" harness-store
# or locally: HARNESS_STORE_TOKEN=… go run ./cmd/harness-store    (127.0.0.1:4480)
```

Put it behind HTTPS (your platform's proxy) before using it from another machine: the client refuses plain `http://` except to localhost. In each project, export the same `HARNESS_STORE_TOKEN` and run `harness setup --store https://store.example.com`.

- **What is sent:** approved gates, the rule packs in `harness.json`, and per gate run its name, verdict, fingerprint, seconds and time. Never source code, command output, file paths or error text.
- **When:** in the background after setup, an approval or a gate run. It never delays or fails a gate. `harness doctor` and `harness store status` show the last result; a failed sync is retried by the next one.
- **Sharing:** `harness store pull --from other-project` brings its gates here as proposals. A gate is a shell command, so nothing from the store runs until you approve it.
- **API:** [proto/store/v1/store.proto](proto/store/v1/store.proto), over gRPC, gRPC-Web or plain JSON. Regenerate with `buf generate`.

```bash
curl -H "Authorization: Bearer $HARNESS_STORE_TOKEN" -H 'Content-Type: application/json' \
  -d '{"project":"shop"}' https://store.example.com/store.v1.StandardsService/GetStandards
```

The browser asks for a password: use the token, with any user name. One token gives full access; there are no separate users or roles.

**Postgres and Vercel.** Set `HARNESS_STORE_DB` (or `POSTGRES_URL` / `DATABASE_URL`) to a `postgres://` URL and the store uses Postgres instead of the SQLite file. [api/index.go](api/index.go) and [vercel.json](vercel.json) run the same store as a Vercel function; a function's disk does not persist, so it needs Postgres (for example Neon from the Vercel Marketplace). Not yet deployed or tested on Vercel itself, only locally against Postgres.

```bash
npm i -g vercel && vercel login && vercel link
# add a Postgres integration (sets POSTGRES_URL), then:
vercel env add HARNESS_STORE_TOKEN production
vercel deploy --prod
harness setup --store https://<deployment>.vercel.app --project shop   # in each project
```

**Pooled evidence.** Judged eval runs (scores, seconds, gate ids and harness version ids, nothing else) are sent too. `harness store insights` shows them across projects. `harness improve propose` gives the proposer this pooled evidence, and `harness improve report --pooled --base V --cand V` calls a candidate proposable when its mean score is at least 1.0 higher, its pass rate is not lower and it is no more than 10% slower. A version needs at least 5 runs in at least 2 projects to count. Limit: a version id hashes the whole compiled context, so only projects with identical context files can be compared.

**Removing a project.** `harness store projects` lists them. `harness store delete --project NAME` (terminal only; you type the name to confirm) removes its gates, rule packs, verdicts and runs, so stale or corrupt data cannot reach pooled evidence. The name is then refused with `failed_precondition` until `harness store allow --project NAME`. The guard blocks agents from running either command.

### Command reference

Run these from the project folder (`init` and `projects` work anywhere).

| Command | Does |
|---|---|
| `harness init [folder] [--port N]` | Set up a project |
| `harness up [--profile core\|observe\|security] [--level …]` | Start it |
| `harness down` / `harness status` | Stop it / show its state |
| `harness projects` | List projects |
| `harness doctor` | Check required tools |
| `harness level <beginner\|intermediate\|advanced>` | Change level (restart to apply) |

### Windows

`dist/harness-windows-amd64.exe` (and `arm64`) build and pass `go vet`, but **have not been run on
a Windows machine**. Treat them as untested. In PowerShell:

```powershell
Copy-Item dist\harness-windows-amd64.exe "$env:USERPROFILE\bin\harness.exe"   # a folder on your PATH
cd C:\code\my-project; harness init; harness up
```

Known differences:

- `harness down`, and stopping a tool, force-kill the process tree. Use Ctrl+C for a clean shutdown.
- The Claude Code hooks use `jq` and shell syntax, so they need Git Bash and `jq`.
- **Tools on your machine** lists command-line and web tools, not desktop apps.
- Explorer runs Python as `python`, not `python3`.
- The `observe` profile's TokenTelemetry starts with `./start.sh`, which Windows cannot run.
- File permissions do not protect `.harness/llm.json` as they do on macOS and Linux.
- Evaluation commands above use bash syntax; run them in Git Bash.

### If something goes wrong

| Symptom | Fix |
|---|---|
| `zsh: command not found: harness` | Put `$(go env GOPATH)/bin` on your PATH (Step 2), or use `go run ./path/to/developerHarness/cmd/harness` |
| `read harness.json: open harness.json: no such file or directory` | Run `harness init` in this folder first, or `cd` to a project that has one |
| `stat …/developerHarness/harness: directory not found` | The command is in `cmd/harness`: `go run ./developerHarness/cmd/harness …` |
| `listen …: is another harness already running?` | `harness down` in that project, or change `listen` in `harness.json` |
| Model menu says *No working key* | Settings → test the key again |
| Trail says it failed to start | Read `.harness/logs/trail.log`; check `agent-trail` is on your PATH |
| Live activity shows no Claude Code actions | Install `jq`; check the hooks in `.claude/settings.json` |
| A change to the harness's web page does not appear | Rebuild and restart: the page is built into the binary |

**Security.** The harness listens only on your machine. Explorer's **Run** executes code as you,
with no sandbox. Agent Trail indexes the sessions of all your projects. ARTEX is an offensive
tool: it runs only in the `security` profile after `harness scope --confirm`.

## 1. Principles

1. **Orchestrate, don't absorb.** Each tool keeps its own UI, data and upgrade path. The harness owns exactly three things:
   - starting and stopping the tools
   - one web shell
   - one shared event log
2. **Install upstream, pinned. Never fork.** Tools are installed from their releases at pinned versions and run unmodified. This keeps upgrades cheap, and it keeps AGPL obligations (LearnHarness, ARTEX) from attaching to this repo.
3. **Integrate only through public surfaces:** CLIs, files the tools document, and HTTP APIs. Never through internals.
4. **Loopback only.** Every tool binds to `127.0.0.1`. Nothing is exposed to the network.
5. **One agent, many observers.** Claude Code (in the IDE or terminal) is the agent that does the work. The other tools teach it, review it, map it, watch it, price it, or attack what it built.
6. **Ponytail by default.** The least code that works cleanly, everywhere: in the harness itself, and in what it teaches ([principles.md](.claude/skills/go-tutor/principles.md)).

## 2. The six tools (checked 2026-11-24)

| Tab | Tool | Stack · license | How it runs | Address | Role in the harness |
|---|---|---|---|---|---|
| Learn | [LearnHarness](https://github.com/amosblomqvist/learnharness) | TS/Next.js + Electron · AGPL-3.0 | Desktop app. The source server runs with `npm run dev` | `:3000` (dev) | The teacher. It probes what you know, plans the minimal dependency tree, teaches one step at a time and checks each step, sets practice problems, and keeps a knowledge graph of propositions |
| Map | [Floorplan](https://github.com/haydenschmitty/floorplan) | Node 18+, zero dependencies · MIT | An agent skill writes `floorplan/`, and `serve.mjs` serves it | Random. Read from `floorplan/.cache/server.log` | The compass: a plain-English map. A blueprint (`plan.json`) for new projects, a from-code map for existing ones |
| Review | [Plannotator](https://github.com/backnotprop/plannotator) | TS binary · Apache-2.0 | One blocking session per review, plus one persistent Inbox | Random per session. Read from `plannotator sessions --json` | The gate. You annotate and approve plans, specs, diagrams and diffs. The Inbox holds decisions you answer later |
| Trail | [Agent Trail](https://github.com/camtrik/agent-trail) | TS/Next.js, Node 22+ · MIT | `npm i -g @camtrik/agent-trail` | `:3030` | **Debugging:** session replay, tool-call input and output, subagent trees, injected context. Session search API |
| Spend | [TokenTelemetry](https://github.com/VasiHemanth/tokentelemetry) | Python · MIT | `./start.sh` | `:13000` | **Spend:** per-project budgets and alerts, plan limits, per-model cost. The single source of truth for cost |
| Secure | [ARTEX](https://github.com/BaaRai/ARTEX) | Go + embedded Next.js + PostgreSQL · AGPL-3.0 | `docker compose up -d` | `:8787` | The auditor. It breaks a goal into intents, workers run real tools, and findings carry the captured HTTP evidence that proves them. It has scope rules, approval gates and budgets |

**Agent Trail and TokenTelemetry overlap.** Both index `~/.claude/projects` and both show tokens, cost and traces. The roles are split on purpose:
- Agent Trail answers *"what did the agent do, and why?"*
- TokenTelemetry answers *"what did it cost, and is it within budget?"*

The shell links each tab to its tool's distinctive views. Where the two disagree, TokenTelemetry is the cost of record.

## 3. Component diagram
![alt text](imgs/image.png)
```
                      Browser: http://harness.localhost:4400
 ┌────────────────────────────────────────────────────────────────────────────────┐
 │ Shell (web/): [Learn] [Map] [Review] [Trail] [Spend] [Secure]   status · level  │
 │   each tab = <iframe src="http://<tab>.localhost:4400">  + "open in window"     │
 │   timeline panel ← SSE /events                                                  │
 └──────────────┬─────────────────────────────────────────────────────────────────┘
                │ one port, routed by subdomain (Host header)
 ┌──────────────▼─────────────────── cmd/harness (Go, stdlib) ────────────────────┐
 │ supervisor   start/stop/health/restart per harness.json, reverse dependency stop│
 │ proxy        httputil.ReverseProxy per subdomain, loopback-only header policy   │
 │ discovery    random ports: floorplan/.cache/server.log, plannotator sessions    │
 │ events       tail .harness/events.jsonl → SSE; append from hooks and gates      │
 │ doctor       runtimes, PATH, versions, ports free                               │
 └──┬────────┬──────────┬──────────────┬─────────────┬──────────────┬─────────────┘
    │        │          │              │             │              │
 LearnHarness Floorplan  Plannotator    Agent Trail   TokenTelemetry ARTEX (Docker)
  :3000      serve.mjs   Inbox+sessions :3030         :13000         :8787 + Postgres
    │        │  ▲         │  ▲            ▲             ▲              │ scope = loopback
    │        │  │writes   │  │gate JSON   │reads        │reads         │ attacks
    ▼        ▼  │         ▼  │            │             │              ▼
 ┌────────────────────────────────────────────────────────────────────────────────┐
 │ Local codebase (this repo)   floorplan/*.json  rules/*.md                       │
 │ Claude Code (IDE / terminal) ── hooks ──► .harness/events.jsonl                 │
 │ ~/.claude/projects/**/*.jsonl  (session logs, read-only to Trail and Spend)     │
 │ Todo/app under test on :8080  ◄──────────────────────────────── ARTEX           │
 └────────────────────────────────────────────────────────────────────────────────┘
```

**There are three integration paths, and nothing else:**

| Path | Example |
|---|---|
| Files the tools document | `floorplan/plan.json`, `recent-work.json`, annotations; Plannotator `--result-file` |
| The tools' own HTTP APIs and CLIs | Agent Trail `GET /api/v1/sessions/search`; `plannotator sessions --json`; ARTEX `/api/tasks` |
| The harness event log | `.harness/events.jsonl`, one JSON line per event, keyed by `session_id` + `git_sha` + `step` |

## 4. Repository layout

```
harness.json                  # tools, pinned versions, ports, profiles, level, budgets
cmd/harness/main.go           # `harness up|down|status|doctor|level`
internal/
  supervisor/                 # exec.CommandContext, health checks with backoff, dependency order
  proxy/                      # subdomain → upstream, header policy, websocket passthrough
  discovery/                  # read random ports from each tool's own state
  events/                     # append-only JSONL + SSE fan-out
  doctor/                     # preflight checks
web/                          # static shell: index.html, shell.js, shell.css (no framework)
rules/                        # ponytail-based rule packs (see §8)
  go.md typescript.md python.md rust.md web.md native.md api-design.md architecture.md
tracks/
  beginner.json intermediate.json advanced.json   # tabs shown, agent mode, gates required
.claude/skills/
  go-tutor/                   # exists: six-stage tutor loop and principles.md
  harness-cycle/              # the end-to-end cycle in §6, language-generic
  rule-gate/                  # annotate a plan or diff against rules/*.md with rule ids
floorplan/  docs/             # exist
.harness/                     # runtime, git-ignored: pids, logs/, events.jsonl, ports.json
```

**What makes it iterable:**
- New tools are a `harness.json` entry, not code.
- New languages and frameworks are a rule pack, not code.
- New levels are a `tracks/*.json` file.

The Go code changes only when a new *kind* of integration is needed.

## 5. Orchestration across runtimes (Node, Python, Go, Docker)

The launcher is about 400–600 lines of stdlib Go.

- **Start.**
  - Read `harness.json`, filter tools by the selected profile, then sort them by `depends_on`. A cycle is an error.
  - For each tool, run `exec.CommandContext(ctx, cmd...)` with its `cwd` and `env`. stdout and stderr go to `.harness/logs/<id>.log`.
  - Each tool runs in its own process group, so a stop signal reaches its children (`npm` → `next`).
- **Health.**
  - Poll the tool's `health` URL with exponential backoff up to `timeout`. A tool that isn't ready marks the tab red; the other tools carry on.
- **Session-shaped tools** (Floorplan, Plannotator).
  - The harness does **not** own their lifetime. They're started by the agent when it needs them (a map update, a review).
  - `discovery` re-reads their addresses (`floorplan/.cache/server.log` holds `Floorplan: http://127.0.0.1:<port>`, and `plannotator sessions --json` gives a `url` per session) and re-points the proxy route.
  - The Review tab shows the Inbox, plus a list of live review sessions.
- **Stop.** On SIGINT/SIGTERM:
  - cancel the root context
  - send SIGTERM to each process group in reverse start order
  - wait up to a grace period, then SIGKILL
  - run `docker compose stop` for ARTEX
- **Doctor.**
  - Checks: Node ≥ 22, Python ≥ 3.10, Docker running (`security` profile only), `claude` and `plannotator` on PATH, pinned versions installed, ports free.
  - Each failure gets a one-line fix.
- **Profiles** keep the footprint matched to the level:

  | Profile | Tools | Runtimes needed |
  |---|---|---|
  | `core` | Floorplan, Plannotator, LearnHarness | Node, plannotator binary |
  | `observe` | core + Agent Trail + TokenTelemetry | + Node 22, Python |
  | `security` | observe + ARTEX | + Docker |

## 6. Configuration snippets

### `harness.json`

```json
{
  "$schema": "harness@1",
  "level": "beginner",
  "profile": "core",
  "listen": "127.0.0.1:4400",
  "project": { "root": ".", "app_ports": [8080] },
  "tools": [
    {
      "id": "learn", "tab": "Learn", "profile": "core",
      "version": "0.7.0",
      "command": ["open", "-a", "LearnHarness"],
      "health": "http://127.0.0.1:3000/",
      "note": "desktop app; web mode via its source server is NEEDS VERIFICATION"
    },
    {
      "id": "map", "tab": "Map", "profile": "core",
      "managed": false,
      "port_from": { "file": "floorplan/.cache/server.log", "regex": "Floorplan: (http://\\S+)" }
    },
    {
      "id": "review", "tab": "Review", "profile": "core",
      "command": ["plannotator", "inbox", "--background"],
      "port_from": { "command": ["plannotator", "inbox", "status", "--json"], "json_path": "url" },
      "sessions_from": ["plannotator", "sessions", "--json"]
    },
    {
      "id": "trail", "tab": "Trail", "profile": "observe",
      "version": "@camtrik/agent-trail@<pin>",
      "command": ["agent-trail"],
      "env": { "CLAUDE_PROJECTS_DIR": "${HOME}/.claude/projects" },
      "health": "http://127.0.0.1:3030/"
    },
    {
      "id": "spend", "tab": "Spend", "profile": "observe",
      "cwd": "${HARNESS_TOOLS}/tokentelemetry",
      "command": ["./start.sh"],
      "env": { "TT_ANONYMOUS_STATS": "0" },
      "health": "http://127.0.0.1:13000/",
      "note": "the telemetry-off key name is NEEDS VERIFICATION; it is on by default upstream"
    },
    {
      "id": "secure", "tab": "Secure", "profile": "security",
      "cwd": "${HARNESS_TOOLS}/ARTEX",
      "command": ["docker", "compose", "up"],
      "stop": ["docker", "compose", "stop"],
      "health": "http://127.0.0.1:8787/",
      "depends_on": ["docker"],
      "scope": { "allow": ["127.0.0.1", "localhost"], "ports": "${project.app_ports}", "deny": ["*"] }
    }
  ],
  "budgets": { "per_feature_usd": 2.0, "alert_at": [0.8, 1.0] },
  "rules": ["rules/go.md", "rules/web.md", "rules/api-design.md", "rules/architecture.md"]
}
```

`port_from` for the Inbox: whether `plannotator inbox status --json` prints the URL is **NEEDS VERIFICATION**. If it doesn't, the fallback is to parse the address that `plannotator inbox --open` prints. ARTEX `scope` is the harness's *intent*. How it maps onto ARTEX's own scope and deny rules (set in its UI or through `/api/tasks`) is **NEEDS VERIFICATION**, and the harness refuses to start an ARTEX task until the mapping is confirmed.

### Claude Code hooks → event log (`.claude/settings.json`)

```json
{
  "hooks": {
    "PostToolUse": [
      { "matcher": "Edit|Write|Bash",
        "hooks": [{ "type": "command",
          "command": "jq -c --arg sha \"$(git rev-parse --short HEAD 2>/dev/null)\" '{t:(now|todate), ev:.hook_event_name, session:.session_id, tool:.tool_name, sha:$sha}' >> .harness/events.jsonl" }] }
    ],
    "Stop": [
      { "hooks": [{ "type": "command",
          "command": "jq -c '{t:(now|todate), ev:\"stop\", session:.session_id}' >> .harness/events.jsonl" }] }
    ]
  }
}
```

Plan review needs no extra hook: Plannotator's own ExitPlanMode hook (installed with Plannotator) opens every agent plan for review.


The `harness-cycle` skill drives this, and each step appends an event. The shell's timeline shows them in order.

| # | Tab | You do | The agent does | Artifact / event |
|---|---|---|---|---|
| 0 | Shell | `harness up`, then type the goal "Build a Todo app (web + API)" | — | `goal` event |
| 1 | **Learn** | Answer the probe questions and think out loud | LearnHarness brackets what you know and plans the minimal path (Mermaid DAG) | Lesson plan; knowledge graph updated |
| 2 | **Map** | Read the map and ask questions on it | Writes a PRD, then a Floorplan **blueprint** (`plan.json`): files, endpoints, which screen calls what, who may use each endpoint. For an existing repo, a from-code map comes first | `floorplan/plan.json`; design review lists open questions |
| 3 | **Review** | Annotate and approve | Plan mode, then Plannotator opens the plan; `rule-gate` pre-annotates violations with rule ids (`API-3: unversioned public route`) | `decision: approved / annotated` (`--result-file`) |
| 4 | **Trail** | Watch the agent live and replay anything surprising | Builds one card at a time. Beginners use the go-tutor loop (you write the code); intermediate and above, the agent writes and you review | Tool calls and subagent tree; Floorplan Recent work turns cards green |
| 5 | **Review** | Review the diff | `plannotator review --gate` plus the language gate (`go vet && go test -race`, `tsc --noEmit && vitest`, …) | `gate` event (PASS/FAIL + output path) |
| 6 | **Spend** | Check the cost per feature against budget | — | Budget alert at 80% / 100%; `cost` event |
| 7 | **Secure** | Approve each intrusive step | An ARTEX task, "audit the Todo API on :8080", scoped to loopback, with approval gates on. Findings carry the request and response | Findings become Plannotator Inbox items, then fix tasks |
| 8 | **Learn** | Practice session | LearnHarness poses varied problems from what was taught, plus each rule you broke in steps 3–7 | Practice outcome |

The loop repeats per feature. A feature counts as done when its card is built on the map, its last `gate` event is PASS, it's within budget, and it has no open High findings.

## 7. Teaching and enforcing best practices

### Rule packs (`rules/*.md`)

Every rule pack extends [principles.md](.claude/skills/go-tutor/principles.md) and uses the same shape:

```
### API-3  Public routes are versioned
Rule:     /v1/... for every route a client outside this repo calls.
Prevents: breaking mobile clients you can't force-update.
Detect:   Floorplan endpoint list; rule-gate on plans; route lint in CI.
Teach:    LearnHarness goal "why native clients pin API versions".
```

| Pack | Covers (examples) |
|---|---|
| `go.md` | ctx first, `%w` wrapping, consumer-side interfaces, goroutine ownership, `-race` |
| `typescript.md` | `strict`, no `any` at boundaries, schema validation (zod or similar) at I/O edges |
| `python.md` | type hints + mypy at boundaries, no mutable defaults, `ruff` |
| `rust.md` | `Result` over panics, ownership at API edges, `clippy -D warnings` |
| `web.md` | Server state vs client state (no server data copied into a client store), URL as state, accessibility, CWV budgets |
| `native.md` | Offline-first data, versioned APIs, platform idioms (SwiftUI, Compose, Flutter, React Native), secure storage for tokens |
| `api-design.md` | REST resources and status codes, or GraphQL schema-first; pagination; idempotency keys on writes; error envelope |
| `architecture.md` | **Modular monolith first.** Split into a service only at a proven seam (independent scaling, team or deploy cadence). Dependencies point inward. Contracts are versioned |

### Where each rule is enforced

| Point | Tool | Mechanism | Strength |
|---|---|---|---|
| Plan | Plannotator + `rule-gate` | The agent's plan opens in Plannotator with rule-id annotations. You approve, or annotate to send it back | **Advisory.** No tool "rejects" a plan by itself; you decide, with machine pre-annotation |
| Structure | Floorplan | Blueprint design review (open endpoints, unconnected pieces, undecided auth) and Health check on code | Advisory, visible on the map |
| Diff | Plannotator review + language gate | `--gate --json --require-approval` gives an exit code; lint and tests must pass | **Blocking** for the cycle: no green card without PASS |
| Idiom | LearnHarness | Every rule broken in a cycle becomes a session goal or practice problem | Teaching |
| Security | ARTEX | Findings with evidence; High findings block "done" | Blocking for "done" |
| Cost | TokenTelemetry | Budgets are observational upstream; the harness turns a 100% alert into a cycle warning | Advisory |

## 8. Adapting to skill level

The level lives in `harness.json`. It's **promoted on evidence, not time:** a run of PASS `gate` events with no hint-ladder rung above 2 (beginner → intermediate), and no High ARTEX findings across two features (intermediate → advanced).

| | Beginner | Intermediate | Advanced |
|---|---|---|---|
| Profile | `core` | `observe` | `security` |
| Primary tabs | **Map** (plain-English audience), **Learn** step-by-step | **Review** (AI architecture), **Spend** | **Trail** (subagent debugging), **Secure** |
| Hidden tabs | Trail, Spend, Secure | Secure | none |
| Who writes code | **You.** Tutor mode with the full hint ladder | The agent writes; you review every plan and diff | The agent, autonomously, with gates |
| Ruleset | Ponytail first: the least code that works; one concept per step; explains *why* for every rule | Full rule packs; focus on boundaries and architecture | Full packs plus security and performance; you write new rules |
| Gates required | Language gate + map update | + plan approval + budget per feature | + ARTEX audit + replay review of any failed delegation |
| Floorplan audience | `everyone` | `developers` | `developers` |
| Typical exercise | Build one card: model → repository → controller → handler | Reject an over-engineered AI plan; cut a feature's token cost by 30% using Spend and Trail | Debug a subagent that lost context (Trail injected-context view); pentest your own API |


1. **One web view across six origins.**
   - Tools can send `X-Frame-Options` or a CSP `frame-ancestors` that blocks iframes. Next.js apps use absolute `/_next/` paths that break under path-prefix proxying. Cookies are origin-scoped.
   - **Approach:** proxy by subdomain (`trail.localhost:4400`), so each app keeps its root path. Strip frame-blocking headers **only** for loopback upstreams. Keep an "open in window" fallback on every tab.
   - **NEEDS VERIFICATION:** each tool's actual headers; Safari's `*.localhost` resolution (Chrome and Firefox resolve it to loopback); websocket and SSE passthrough for live views.
2. **Some tools are sessions, not servers.**
   - Plannotator reviews block until a decision, on random ports. Floorplan is redrawn by an agent skill. The harness has to *discover* them, not own them.
   - Racing a tool's own lifecycle (killing a review mid-decision) loses the decision. So the harness never stops what it didn't start.
3. **LearnHarness is a desktop app.**
   - Its web server path exists for development, but whether it's supported is **NEEDS VERIFICATION**.
   - Its Claude Code provider runs in an empty temporary directory with Claude Code's own tools turned off. So it can't read your repo through Claude Code, only through its own read-only file tools, under its file-access policy (**NEEDS VERIFICATION** that those can reach this repo).
   - Plan B: keep it as a separate window that the Learn tab launches, and connect it later with a LearnHarness plugin (§11, P4).
4. **Four runtimes plus Docker.** Node 18/22, Python, Go and Docker raise the cost of entry and drift over time. Profiles, pinned versions and `doctor` reduce this; nothing removes it. A beginner needs only `core`.
5. **Duplicate indexing.** Agent Trail and TokenTelemetry both parse the same `~/.claude/projects` logs. That costs twice the CPU and disk, and their cost estimates can disagree. Their roles are split and TokenTelemetry is the cost of record. Revisit if one adds the other's features.
6. **No shared identity.** Each tool has its own IDs. Correlation runs through `.harness/events.jsonl`, keyed by Claude Code `session_id` + `git_sha` + harness `step`. Joining *into* a tool's UI (deep-linking the Trail session for a `gate` event) depends on each tool's URL scheme (**NEEDS VERIFICATION** for Agent Trail and TokenTelemetry).
7. **Running an offensive tool locally.**
   - ARTEX runs real attack tools. Scope must be locked to loopback and the app's own ports, approval gates stay on, and it's never pointed at a third party. The `security` profile is opt-in and prints the scope before every task.
   - AGPL: run ARTEX unmodified and don't vendor it.
   - Its `mcphttp/` folder suggests an MCP endpoint that could let the agent request audits (**NEEDS VERIFICATION**). Even if it exists, don't let the coding agent start attacks without your approval.
8. **Privacy.**
   - TokenTelemetry's anonymous usage stats are **on by default** upstream, and the harness must turn them off.
   - LearnHarness and ARTEX send context to the model providers you configure.
   - "Local" means local storage, not offline processing. Say so in the shell.
9. **Upstream churn.** Six fast-moving repos (several had commits this week). Integrate through documented CLIs, files and APIs only. Pin versions. Run `doctor` against the pins. Keep a contract test per integration (e.g. "`plannotator sessions --json` returns objects with `url`").
10. **Cognitive load.** Six tabs is a cockpit, and a beginner needs a single window. Hide tabs per level, and make the timeline the default view ("what just happened"), not the tabs.
11. **Enforcement is soft.** Most gates are human-approved annotations, not hard checks. That's deliberate (judgment stays with you), but you can rubber-stamp. Mitigation: blocking gates only where a machine can decide (tests, lint, ARTEX High findings), and `gate` events that record who approved what.