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
| **Architect** | Describe what you are building, **Generate spec**, edit, chat, **Review with Plannotator** | `docs/*.md` |
| **Map** | **Generate blueprint**; drag to pan, ⌘/Ctrl+scroll to zoom, click a card | `floorplan/plan.json` |
| **Explorer** | Edit a file, **▶ Run** (Go, Python, JavaScript), ask *Will this work?* | output and advice |
| **Graph** | Run `/graphify` in Claude Code first, then search and ask | answers about the code |
| **Trail** | Replay agent sessions; **Live activity** shows the harness timeline | what the agent did |
| **Telemetry** | Calls, tokens, time, errors and cost by feature and model | what it cost |
| **Evals** | Eval runs, proposed improvements, signals from daily use | whether the harness is improving |
| **Quality** | **Propose tests** from `docs/` before the code, **Run tests** as you build | proposed tests and what each proves; passed, failed and coverage per run |

Type `@` in the Architect, Map and Explorer boxes to attach a file or folder; the model then answers from those files. Hidden files, `.env`, keys and `node_modules` are never read. Cost: add `usd_per_mtok_in` and `usd_per_mtok_out` to `.harness/llm.json`; the budget is `budgets.per_feature_usd` in `harness.json`.

## Hub: every tool on this machine

`harness hub` serves one read-only page at http://127.0.0.1:4390 showing the agent tools installed on this machine (state, approximate memory, models, where prompts go) and your harness projects. It starts and stops nothing.

The harness ships with a list of known agent tools ([catalog.json](internal/hub/catalog.json)) and checks for each one every time the page refreshes, so nothing needs configuring. Each tool shows one of:

- **running** (green): it answers on its address or has processes running.
- **ready** (green): installed and launchable, not running.
- **found, can't launch** (orange): it left files behind (for example `~/.gemini`) but there is no command to run.
- not installed: hidden, with a count in the summary.

`harness hub scan` prints the same check in the terminal, including the hidden tools.

To add a tool or change a built-in one, put an entry in `~/.config/harness/hub.json` (optional; see [hub.example.json](hub.example.json)). An entry with a known `id` changes only the fields it sets. A new tool needs an `id`, a `role` and a `detect` block (`bins` are command names, `paths` are fixed executables, `traces` are folders left behind); `health` (a local web address) or `process` (command-line fragments) says how to tell it is running.

## Research and Learn

The **Research** and **Learn** tabs run the learning workflow for one knowledge domain at a time: create a domain, add topics, research with the model route that fits, turn the notes into an offline HTML explainer with an agent skill, build a small project to get intuition, and publish the finished pages. Start with [guides/learning-workflow.md](guides/learning-workflow.md). The explainer skills are reviewed in [guides/skills-review.md](guides/skills-review.md) and installed from the Learn tab, each at a fixed commit and only after you approve the commands.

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

`harness-store` keeps standards, gate history and judged eval runs from all your projects: a protobuf API (gRPC, gRPC-Web or JSON, [proto/store/v1/store.proto](proto/store/v1/store.proto)) and an HTML view. Without a `store` in `harness.json`, nothing leaves your machine. Only approved gates, rule packs, verdict names/results/seconds and judged scores are sent; never source, output, paths or error text. Sync runs in the background and never delays a gate.

**Run it**
```sh
docker build -f Dockerfile.store -t harness-store .
docker run -d -p 127.0.0.1:8080:8080 -v harness-store:/data -e HARNESS_STORE_TOKEN="$(openssl rand -hex 24)" harness-store
# or: HARNESS_STORE_TOKEN=… go run ./cmd/harness-store      (127.0.0.1:4480, SQLite)
```
Set `HARNESS_STORE_DB` (or `POSTGRES_URL` / `DATABASE_URL`) to a `postgres://` URL to use Postgres. The browser login is any user name with the token as the password. One token, no roles. The client refuses plain `http://` except to localhost.

**Vercel** ([api/index.go](api/index.go), [vercel.json](vercel.json)): import the repo, set Deployment Protection to *Disabled* (the store has its own token), add a Neon Postgres from Storage (sets `POSTGRES_URL`), add `HARNESS_STORE_TOKEN` (24+ characters), deploy. Check `https://<app>.vercel.app/healthz`. Verified end to end with two projects posting to a Vercel and Neon deployment.

**Use it**
```sh
export HARNESS_STORE_TOKEN=…
harness setup --store https://<app>.vercel.app --project shop     # in each project
harness store status | sync | projects | insights [--json]
harness store pull --from other-project          # its gates arrive as proposals; nothing runs until you approve
harness improve report --pooled --base V --cand V  # judged across all projects
harness store delete --project NAME              # a person at a terminal; type the name to confirm
harness store allow  --project NAME              # let a deleted project publish again
```
Pooled evidence needs a version in at least 5 runs in at least 2 projects; a candidate is proposable at mean score +1.0, pass rate not lower and no more than 10% slower. A version id hashes the whole compiled context, so only projects with identical context files compare. Delete removes a project's gates, rules, verdicts and runs and leaves a tombstone so a stale copy cannot repost; there is no delete button on the web view. Direct API: `POST /store.v1.StandardsService/{GetStandards,DeleteProject,…}` with `Authorization: Bearer $HARNESS_STORE_TOKEN`. Regenerate the API code with `buf generate`.

## Command reference

Run from the project folder (`init` and `projects` work anywhere).

| Command | Does |
|---|---|
| `harness init [folder] [--port N]` | set up a project |
| `harness setup [--scope --outcomes --gate id=cmd --store URL --project NAME]` | scope, rules, gates, store |
| `harness up [--profile core\|observe\|security] [--level …] [--goal "…"]` | start it |
| `harness hub [--config path]` | read-only page of this machine's tools and projects |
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
| `read harness.json: no such file` | run `harness init` here, or `cd` to a project that has one |
| `listen …: is another harness already running?` | `harness down` in that project, or change `listen` |
| Model menu says *No working key* | Settings → test the key again |
| Trail failed to start | read `.harness/logs/trail.log`; check `agent-trail` is on PATH |
| No live activity from Claude Code | install `jq`; check the hooks in `.claude/settings.json` |
| A web page change does not appear | rebuild and restart: the page is built into the binary |
| Store: `401` | the token is wrong; the password is the token, any user name |
| Store: `failed_precondition … deleted` | `harness store allow --project NAME` |

**Security.** The harness listens only on your machine. Explorer's **Run** executes code as you, with no sandbox. Agent Trail indexes the sessions of all your projects. ARTEX is an offensive tool: it runs only in the `security` profile after `harness scope --confirm`.
