# DevEx Learning Harness

The harness is a local web app that puts your coding agents, research notes, specs, tests and costs on one page. Use it to start a new project, or to learn an existing codebase at your own level. It runs on your computer and listens only there.

![The harness drawn as a bench: a round hub in the middle (the local server that harness up starts) wired to five stations: 1 Monitor, 2 Research and learning, 3 Build, 4 Assurance, 5 Settings](docs/img/harness-bench.png)

`harness up` starts one server on your computer. Every tab in the browser is a station on it.

## Install, run, update

You need Go 1.26 or newer. The binary goes into `$(go env GOPATH)/bin`, so put that folder on your PATH.

```sh
git clone https://github.com/mandelakibiriti/developerHarness.git && cd developerHarness
go install ./cmd/harness
echo 'export PATH="$(go env GOPATH)/bin:$PATH"' >> ~/.zshrc && source ~/.zshrc
```

**Run it in a project.** Run `init` once per project, then `up` whenever you work.

```sh
cd ~/code/my-project
harness init     # once: writes harness.json, rules/, standards/, tracks/, .claude/ skills and hooks
harness doctor   # optional: lists missing tools, with a fix for each
harness up       # prints the address, e.g. http://127.0.0.1:4400
```

Open the address and go to **Settings**. Paste a model API key (Claude, NVIDIA NIM, DeepSeek, Gemini or OpenCode), press **Test key**, then **Save & use**. Stop the harness with Ctrl+C or `harness down`.

**Update it.** Pull and reinstall in the harness folder, then restart each project.

```sh
cd developerHarness && git pull && go install ./cmd/harness
cd ~/code/my-project && harness down && harness up
```

Good to know:

- `init` never overwrites your files and git-ignores what it generates. If `.claude/settings.json` already exists, add the hooks yourself.
- To take an updated file from `init`, delete your copy and run `harness init` again.
- Each project gets its own port, keys, event log and evals. `harness projects` lists them.
- Optional tools: [Agent Trail](https://www.npmjs.com/package/@camtrik/agent-trail) (`npm i -g @camtrik/agent-trail`, Node 22+) for the Trail tab, `jq` for live activity, `tmux` for agent sessions, Plannotator for spec review.

## The tabs

The left rail has four groups and Settings. Set **Skill** in the top bar first: *beginner* (you write the code, with hints), *intermediate* (you review), *advanced* (the agent works behind gates).

<img src="docs/img/tab-map.png" width="520" alt="Map of the left rail: Monitor holds Overview, Telemetry and Trail; Research and learning holds Research, Learn and Library; Build holds Architect, Map, Explorer and Graph; Assurance holds Evals, Quality and Cybersecurity; Settings stands on its own">

| Group | Tab | What it does | Use it when |
|---|---|---|---|
| Monitor | **Overview** | Lists the agent tools on this computer and their state. Launch, stop, install or check them for updates. | You start the day, or want a new tool. |
| | **Telemetry** | Model calls, tokens, time, errors and cost, by feature and model. | You want to know what it cost. |
| | **Trail** | Replays agent sessions and logs each model request. | You want to see what an agent did. |
| Research & learning | **Research** | Turns a topic into notes with a source for every claim. | You are learning a new subject. |
| | **Learn** | Turns approved notes into an offline HTML explainer, then publishes it. | Your notes are approved. |
| | **Library** | Every document of every topic, as a list or a graph. | You want to find or review a document. |
| Build | **Architect** | Writes the architecture, requirements and API contract into `docs/`. | You are starting something new. |
| | **Map** | Turns the spec into components, tracks and a build order. | Your spec is ready. |
| | **Explorer** | Writes code test first from the spec, runs it (Go, Python, JavaScript) and answers *Will this work?* | You are writing code. |
| | **Graph** | Builds a graph of a folder's code so you can search it and ask about it. | You are learning a codebase. |
| Assurance | **Evals** | Eval runs, proposed improvements and signals from daily use. | You want to know if the harness is improving. |
| | **Quality** | Proposes tests from `docs/` before the code, then runs them as you build. | Before and during a build. |
| | **Cybersecurity** | The guard that checks every agent tool call, and ARTEX pentests of apps you own. | You want to limit or test what ships. |
| Settings | **Settings** | Model API keys, your secret, and the store and planner (Remotes). | First run, and to connect a store. |

Type `@` in the Architect, Map and Explorer boxes to attach a file or folder. Hidden files, `.env`, keys and `node_modules` are never read.

**New session** in the top bar starts a coding agent (Claude Code, OpenCode and others) on a task, in its own tmux session.

## Connect a store and planner (optional)

The harness works without either. A **store** keeps encrypted backups of your chats and logs, plus gates, verdicts and runs from all your projects. A **planner** ([portal_planner](https://github.com/mandelakibiriti/portal_planner)) shows your agent sessions next to your day.

One secret on your computer makes the values the store and planner need. The picture shows where each one goes.

![Token flow. On your computer, the secret (hs1_) makes the store token, the store hash and the sessions key. The store token signs in to the store. The store hash goes on the store server as an environment variable. The sessions key is pasted into the planner. The planner creates a sync token (hsu_), which goes into the harness Planner field. A Vercel bypass secret goes into the matching Bypass field. The sync token and bypass secret are saved in the local remotes file](docs/img/token-flow.png)

Follow these steps in order. You need a store already deployed; see [guides/advanced.md](guides/advanced.md#the-standards-store) to deploy one on Vercel.

1. **Secret** — Settings › Secret: make one (or import it from your other computer); keep a copy in a password manager. It never leaves the computer.
2. **Prepare the store** — on the store's Vercel project set `HARNESS_STORE_TOKEN_SHA256` to the value of Settings › Secret › Store hash (`harness secret show store-hash`), redeploy; if Deployment Protection is on, copy its bypass secret.
3. **Connect the store** — Settings › Remotes › Store: your store's address, a project name, leave the token blank (it is made from your secret), bypass if protected; Save, then Test.
4. **Connect the planner** (optional) — in the planner's Settings create a sync token (`hsu_…`); in the harness Planner: address, project, that sync token, bypass if protected; Save, then Test.
5. **Planner key** — Settings › Secret › Sessions key (`hsk1_…`, `harness secret show sessions-key`) goes into the planner's Settings › Harness sessions key, so it can open the sealed summaries.
6. **Sync** — choose how often, Send now, Read back to check.
7. **Review** — check what's set.

### Which value goes where

| Value | Looks like | Where it comes from | Where it goes |
|---|---|---|---|
| Secret | `hs1_` + 64 hex | Settings › Secret › Make a secret | Stays on this computer. Keep a copy in a password manager. |
| Store hash | 64 hex | Settings › Secret › Store hash | Only on the store server, as `HARNESS_STORE_TOKEN_SHA256`. |
| Store token | made for you | Made from the secret when the harness signs in | Nowhere. Leave the Store token field blank. |
| Sync token | `hsu_…` | The planner's Settings | Settings › Remotes › Planner › Sync token. |
| Sessions key | `hsk1_…` | Settings › Secret › Sessions key | The planner's Settings › Harness sessions key. |
| Bypass secret | Vercel string | Vercel › Deployment Protection › Protection Bypass for Automation | The matching Bypass field (Store or Planner). |

Nothing is prefilled or committed. Each person enters their own addresses and tokens, and they are saved only in a local remotes file, never in `harness.json`:

| System | Remotes file |
|---|---|
| macOS | `~/Library/Application Support/harness/remotes.json` |
| Linux | `~/.config/harness/remotes.json` |
| Windows | `%AppData%\harness\remotes.json` |

Only you can read the file, and it has one entry per project folder. `HARNESS_LOCAL_CONFIG` moves it. By default the secret is in the same folder, in a file called `secret`.

Exported variables override the file, which helps in CI and scripts: `HARNESS_STORE_URL`, `HARNESS_STORE_TOKEN`, `HARNESS_STORE_BYPASS`, `HARNESS_PLANNER_URL`, `HARNESS_PLANNER_TOKEN` and `HARNESS_PLANNER_BYPASS`. `HARNESS_SECRET_FILE` points at a different secret, for example one for a preview store.

Most steps also work from the terminal, in the project folder. `--token -` reads the token from stdin, so it stays out of your shell history. Restart the harness after `remote set`; Send now and Read back are only in Settings › Remotes.

```sh
harness secret new                                  # step 1 (or: pbpaste | harness secret import)
harness secret show store-hash                      # step 2
harness remote set store --url https://your-store.vercel.app --project my-laptop   # step 3
pbpaste | harness remote set planner --url https://your-planner.vercel.app --project my-laptop --token -   # step 4
harness secret show sessions-key                    # step 5
harness planner sync                                # step 6, planner only
harness remote list && harness secret status        # step 7, tokens hidden
```

Sessions go out as one sealed summary (totals, the last 30 days, the newest 200 sessions) that only your secret opens. Backups are encrypted on your computer first, and code, task text and conversations are never sent.

The wire format, for anyone writing their own store, is in [guides/remote-api.md](guides/remote-api.md).

## Command reference

Run commands from the project folder. `init` and `projects` work anywhere. `harness --help` prints the full usage.

| Command | What it does |
|---|---|
| `harness init [folder] [--port N]` | Set up a project. Run once per project. |
| `harness up [--profile core\|observe\|security] [--level L] [--goal "text"]` | Start the harness and print its address. |
| `harness down` / `status` | Stop it / show whether it is running. |
| `harness projects` | List set-up projects and which are running. |
| `harness doctor [--profile P]` | Check for missing tools, with a fix for each. |
| `harness level beginner\|intermediate\|advanced` | Change your level. Restart to apply. |
| `harness hub` / `hub scan` / `hub updates [--json]` | The page of this computer's tools / the same check in the terminal / pinned installs against upstream. |
| `harness setup [--scope --outcomes --gate id=cmd --store URL]` | Set scope, rules, gates and store for a project. |
| `harness gate run [--fresh] [id…]` / `list` / `propose` / `approve` | Run, list, propose or approve gates. Approving is for a person at a terminal. |
| `harness gate --name N --result pass\|fail\|unknown` | Record a decision with nothing to run. |
| `harness qe run` / `qe list` | Run the Go tests and record them for Quality / list proposed tests. |
| `harness secret new\|import\|show\|status` | Make, import, show or check your secret. `show` takes `secret`, `store-token`, `store-hash`, `backup-key` or `sessions-key`. |
| `harness remote list\|set\|remove\|import` | Manage where backups and sessions go. `import` moves an old `harness.json` block to the remotes file. |
| `harness store sync\|status\|pull --from P\|projects\|insights [--json]` | Work with the store. |
| `harness store delete\|allow --project NAME` | Delete a project from the store, or let it publish again. A person at a terminal. |
| `harness planner sync\|status` | Send agent sessions to the planner / show the last result. |
| `harness improve split\|check\|propose\|apply\|begin\|end\|judge\|report\|runs` | The eval loop. See [evals/README.md](evals/README.md). |
| `harness guard` / `guard eval [--cases file]` | The agent hook / score its rules. |
| `harness graph embed\|search\|recall` | Build and search the code graph. |
| `harness context compile [--mode --level --domain]` | Print the compiled agent context. |
| `harness mcp` | Run the stdio MCP server (search, describe, execute). |
| `harness scope [--confirm]` | Confirm the security scope. A person does this. |
| `harness cost --amount USD [--feature name]` | Record spend. |
| `harness practice <problem.json>` / `promote [--apply]` | Run a practice problem / promote your level. |

## If something goes wrong

| Problem | Fix |
|---|---|
| `command not found: harness` | Put `$(go env GOPATH)/bin` on your PATH. |
| `no harness.json here` | Run `harness init`, or `cd` to a project that has one. In a clone of this repo, `cp harness.example.json harness.json`. |
| `is another harness already running?` | Run `harness down` in that project, or change `listen` in `harness.json`. |
| Model menu says *No working key* | Settings: test the key again. |
| A web page change does not appear | Reinstall and restart. The page is built into the binary. |
| Store: `401` | The token is wrong. Check that the store's `HARNESS_STORE_TOKEN_SHA256` matches `harness secret show store-hash`, that you redeployed, and that the Store token field is blank. |
| Store: `failed_precondition … deleted` | `harness store allow --project NAME` |

The harness listens only on your computer. Explorer's **Run** executes code as you, with no sandbox. ARTEX only runs in the `security` profile after `harness scope --confirm`.

## Read more

- [guides/advanced.md](guides/advanced.md): the hub, agent sessions, gates, Quality, the guard, evals, hosting the store, and Windows.
- [guides/learning-workflow.md](guides/learning-workflow.md): the Research and Learn tabs, step by step.
- [guides/skills-review.md](guides/skills-review.md): the explainer skills and their pinned versions.
- [guides/remote-api.md](guides/remote-api.md): what a store or planner must answer.
- [evals/README.md](evals/README.md): how eval tasks are written and run.
- [ARCHITECTURE.md](ARCHITECTURE.md): architecture notes and the original plan.
- [DESIGN.md](DESIGN.md): the hub UI design system (colors, type, components, layout, copy rules).
