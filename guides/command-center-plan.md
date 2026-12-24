# Command center: plan

Status: proposal, nothing here is built yet. It covers four requests:

1. Turn developer-harness.vercel.app into a command center for sessions, tokens and evals.
2. Add a personal planner for learning, work, fitness and budget, with accounts and an admin view.
3. Improve the UI and UX of the remote site and the local harness.
4. Let the local harness run several agent sessions, shown in the top bar, each reporting tokens.

The parts marked **Decision** need a person to choose before any code is written: accounts, encryption, schema changes and anything touching production.

## What exists today

- **Local harness** (`harness up`, :4400). It logs events to `.harness/events.jsonl`, records LLM calls made through the harness, and runs gates and evals.
- **Remote store** (developer-harness.vercel.app). A Go function on Vercel with Neon Postgres. It keeps gates, rule packs, gate verdicts and judged eval runs per project. There is one shared token (`HARNESS_STORE_TOKEN`), no user accounts and no sessions or token totals. Sync sends names, results and scores only, never source code or prompts.
- **Gaps:**
  - Claude Code's own token use isn't captured. The harness only sees calls it makes itself.
  - There is no notion of a "session" across agents.

## 1. Sessions, tokens and evals

**Capturing tokens per session, locally:**

- **Claude Code** can export OpenTelemetry metrics and events: token usage, cost and session id. When the harness starts a session, it sets `CLAUDE_CODE_ENABLE_TELEMETRY=1` and points the OTLP exporter at a small receiver inside the harness (127.0.0.1 only). Nothing goes to a third party.
- **Other agents** (OpenCode, Codex, Hermes): their calls go through the harness proxy where possible, which already counts tokens. Where they can't, a `SessionStart`/`Stop` hook records start and end, and token use is marked "not reported" rather than guessed.
- **Each session record:** id, agent, project, task label, start and end, tokens in and out, cost, and the gate and eval results recorded under it.

**Sending to the command center:** only aggregates per session, using the same rule as today (no prompts, code or paths). New store RPCs `RecordSessions` and `ListSessions` (a schema change).

**Command center views:**
- Today: sessions, tokens and cost by agent and by project.
- A 30-day trend.
- Each session's evals and gate verdicts.
- The pooled eval insights the store already computes.

## 2. Personal planner, accounts and admin

**The idea:** run yourself like a business.
- Goals per year, broken into month and week, with time blocks per day.
- Four areas: work, learning (fed by the Learn tab's curriculum progress), fitness, and budget.
- A weekly review compares plan against actual hours, spend and training, the way a business reviews targets.

**Views:**
- **Day:** time blocks and the top three tasks.
- **Week:** plan against actual.
- **Month:** goals and budget.
- **Year:** objectives and key results.

The reels you shared are good references for layout (a day planner with time blocks, a timeline and Gantt dashboard, animated data cards). They are paid templates, so the design will be our own.

**Accounts:**
- **Sign-in:** passkeys (WebAuthn) with printed recovery codes, and no passwords.
- **Creating accounts:** the admin creates a user by issuing a one-time invite link that expires in 24 hours. The user registers their own passkey from it.
- **Sessions:** cookies that are `HttpOnly`, `Secure` and `SameSite=Strict`. They expire after 12 hours idle, and sign-in is rate-limited.
- **Machine sync:** each device gets its own token, stored only as a hash and revocable from the admin view. These replace the single shared `HARNESS_STORE_TOKEN`.
- **What the admin can do:** create, disable and delete users, and revoke devices. The admin can never read another user's planner. Every admin action goes to an audit log.

**Encryption at rest (decided 2026-12-25: A, end-to-end):**

| | A. End-to-end (recommended for the planner) | B. Server-side envelope |
|---|---|---|
| How | The browser encrypts planner data with a key from the user's passkey (WebAuthn PRF extension) or a passphrase before upload. The server stores only ciphertext. | The server encrypts each user's data with a per-user key, which is itself encrypted with a master key held in Vercel's environment. |
| Protects against | A database leak, a compromised server, and the admin | A database leak |
| Cost | Lose the passkey or passphrase and the data is gone (recovery codes help). Search and charts run in the browser. | Anyone who controls the server can decrypt |

Neon already encrypts its disks, and that counts as neither. Session and token aggregates for the command center can stay server-readable per user, because they hold no personal content. Planner content uses A: the server stores only ciphertext, and losing both the passkey and the recovery codes loses the data.

**Isolation:** every row carries the user id, and every query filters on the signed-in user. A test tries to read another user's rows and must get nothing.

## 3. UI and UX

- **reverse-engineer-anything:** capture the current remote site and the local harness as evidence (screens, flows, network calls). That gives a before and after for each change and finds dead ends and inconsistent states.
- **ui-ux-pro-max and the design skills:** a shared design system for both the remote and local UI: tokens, spacing, type, one button vocabulary (already in `internal/uikit`), empty states, and the responsive breakpoints at 390, 768 and 1280 px.
- **"unslop":** no skill by that name is installed here. The humanizer skill covers the same job for page copy. Name the unslop source if you meant a specific one.
- **tinycharts:** its licence (PolyForm Noncommercial) allows a personal, non-commercial dashboard. Its README calls it a fan-made clone of another designer's work, though, so I'd still leave it out. SeeCode or plain SVG charts cover the same ground.
- **forma:** a GPL-3.0 Rust geometry program, not a web component. Not a fit.
- **The check before each merge:** WCAG 2.1 AA (the accessibility-review skill), keyboard-only use, and the three widths.

## 4. Several local sessions in the top bar

**Status: built (step 1).** `internal/harness/sessions.go` and `web/sessions.js`. What differs from the sketch below: a chip opens a details dialog (open in Terminal, copy the attach command, stop, remove); pause and send-message are not built yet; agents other than Claude Code show their state but no tokens. Verified with a real Claude Code run: tokens and cost arrived on the session.

- **Starting sessions:** the harness starts each session as its own process in a terminal multiplexer: tmux, which Agent Manager on this Mac already uses. Each process gets `HARNESS_SESSION=<id>` and the OpenTelemetry settings above, so its hooks, tokens and gate results carry the session id. This follows NOCA's split: the harness keeps only a registry of pointers, and each session keeps its own state.
- **The top bar:** one chip per session showing name, agent, a live or idle dot, and tokens so far. Clicking a chip opens that session's terminal and its timeline. A **New session** button asks for the task, the agent and the project.
- **Sharing tokens:** the harness aggregates per session and sends to the command center on the existing background sync, so the remote "today" view adds up every session from every project.
- **Guard rails borrowed from NOCA:**
  - one active task per session;
  - stop, pause and send-message controls;
  - an action is either "dispatched" or "outcome unknown", never assumed done.

## Ideas from SkillNet

- **A five-way skill review:** safety, completeness, executability, maintainability, cost awareness. It reads files and never runs them, which matches how the Learn tab's skills were reviewed. Showing it per skill in the Learn tab would be cheap.
- **Skill relationships** (what a skill takes in and puts out) to suggest the next skill. That's a later idea.
- **Its catalog of 500k+ skills:** each skill keeps its own licence, so anything taken from it gets the same review as the five installed skills.

## Security testing with ARTEX

ARTEX runs only in the harness's `security` profile, after `harness scope --confirm` with a written scope.
- **Target:** a Vercel preview deployment of the new auth, never production, and only after you confirm the scope.
- **What it covers:**
  - authentication (invite reuse, passkey replay, session fixation, cookie flags);
  - access control (reading another user's data by changing ids);
  - CSRF on every write;
  - rate limits;
  - security headers;
  - secrets in responses or logs;
  - that stored planner data is ciphertext.
- **Results:** findings become tests, so a fix stays fixed.

## Preview deployments share the production database

Checked 2026-12-25 in the Vercel project's environment variables: `POSTGRES_URL`, `DATABASE_URL` and the other Neon variables apply to **Production and Preview**, and `HARNESS_STORE_TOKEN` to Production only. So a preview deployment talks to the production database (the store creates any missing table on its first request), and it has no token, so it cannot start at all. Before any store change is tested on a preview:

1. In Neon, create a branch of the production database for previews (or turn on the Vercel integration's "create a branch for each preview deployment").
2. In Vercel, change the database variables to Production only, and add Preview-only `POSTGRES_URL` (and `DATABASE_URL`) pointing at the preview branch.
3. Add a Preview-only `HARNESS_STORE_TOKEN` with a different value from production's (`openssl rand -hex 24`).
4. Redeploy a preview and check `/healthz`.

Those are account and secret settings, so a person makes them.

## Order of work

1. **Sessions and tokens, locally (done):** the OpenTelemetry receiver, the session registry and top-bar chips. No remote change.
2. **Remote sessions and tokens (built, waiting on a preview database):** the `agent_sessions` table, `RecordSessions` and `ListSessions`, sending on `harness store sync`, and the command-center section on the store's pages. Tested on SQLite, on Postgres 19 locally, and end to end with a real Claude Code session synced to a local store. See "Preview deployments share the production database" below.
3. **Accounts:** passkeys, invites, admin, per-device tokens, audit log. Needs decisions on auth and secrets.
4. **Encrypted planner:** day, week, month and year views, encrypted end to end (decided).
5. **ARTEX on a preview deployment**, fixes, then production.
6. **UI and UX pass** on both sites, with before-and-after evidence.

Each step lands as its own pull request with tests. Steps 2 to 5 change the production database or authentication, so they wait for the decisions above.
