# Command center build: state

Branch `feat/command-center-ui`. Plan: [command-center-plan.md](command-center-plan.md). This file is the loop's state: what is done, what is next, and anything blocked.

## Baseline (2026-12-25)

What the references show, as layout ideas only (nothing copied):

| Source | Pattern worth using |
|---|---|
| Loadstar reel (project dashboard) | Left sidebar for sections; greeting header; three KPI cards with one accent card; a timeline; two cards along the bottom (due this week, load by person) |
| Day Planner Pro reel | The day split into Morning, Afternoon and Evening rows of colour-coded blocks; a "Today's list" and a breakdown card; sign-in, register, forgot and reset pages |
| Data components reel | Board columns, a leaderboard with bars, animated counters, a donut chart. Motion only where it explains a change, and never under `prefers-reduced-motion` |
| SkillNet workbench | Three panes: searchable list, a central graph or list, and a details panel (capability, when to use, inputs, outputs, constraints) |

Before: the remote store is one long page (sessions, projects, gate tables) behind the browser's password prompt; no navigation, no accounts.

## Items

| # | Item | State |
|---|---|---|
| 1 | Remote: app shell, design tokens, command center page (KPIs, tokens-by-day chart, sessions), projects | done locally |
| 2 | Remote: accounts (admin invites, passphrase sign-in, recovery code), per-user sessions, audit log | done locally; tests on SQLite and Postgres |
| 3 | Remote: personal planner (day, week, month, year; work, learning, fitness, budget), encrypted in the browser | done locally; walked through sign-up, add block, week and month views; stored vault checked to be ciphertext |
| 4 | Local harness: responsive top bar and session chips at 390, 768 and 1280 px | partial: Overview steps grid fixed (4, 2 or 1 columns); top bar wraps acceptably |
| 5 | Security: review, isolation tests, ARTEX on the preview (needs `harness scope --confirm` and ARTEX installed) | isolation, CSRF, lockout and enumeration tests written; ARTEX blocked |
| 6 | Preview deployment checked | todo |

## Blockers

- ARTEX is not installed here, and a scan needs `harness scope --confirm` from a person against the preview URL.
- Creating an account on the preview needs an invite from `/admin`, which needs the preview's store token: only the owner has it.
- Merging adds tables and a sign-in system to production: needs approval (schema and auth).

## Known limits

- Lockout is per account, with no per-address limit, so anyone who knows a name can lock it for 15 minutes.
- The data key lives in memory only: reloading the page asks for the passphrase again.
- Headless Chrome renders at least 500 px wide; the 390 px check relies on the fluid CSS (single-column KPI cards below about 420 px).

## Branch feat/account-sessions-2fa (stacked on #27)

| Item | State |
|---|---|
| D1 per-account sync tokens, isolated sessions, Agents page | built, tested (SQLite and Postgres) |
| D2 TOTP with QR: sign-in step, recovery needs code, admin reset | built, tested (RFC 6238 vectors, replay refused) |
| D3 planner in Next.js, embedded static export, hashed inline scripts in CSP | built, walked through locally in Chrome |
| Configurable knowledge base (Settings, `NEXT_PUBLIC_KNOWLEDGE_BASE`) | built |

Needs your review before merge: new tables (`app_sync_tokens`, `app_totp`, `app_challenges`, `app_agent_sessions`; additive, created on start), auth changes (second factor, sync-token auth path). Kibo UI Gantt and drag and drop, and EvilCharts, are not added yet: the views use the same tokens so they can drop in.
