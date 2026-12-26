# UI and UX plan: planner, command center and local harness

Written 2026-12-26 on `feat/command-center-ui` (PR #27). This plan covers two products:

- **developer-harness.vercel.app**: a personal productivity dashboard, one per user, that the admin creates. It covers time blocks for the day, week, month and year across work, learning, fitness and budget. Data is stored remotely and encrypted end to end, it has an agent command center, and ARTEX tests its security.
- **The local harness**: a software factory on your own machine for researching and developing solutions with agents.

It comes in three parts: the audit, the target design, and the work in pull-request-sized steps. Each step ends in a check that can be run.

---

## 1. Inputs reviewed

### Reference UIs (layout ideas only: no code, art or branding is copied)

| Reference | What it shows | What we take |
|---|---|---|
| Loadstar (renderloop.ui, post DhLxnX5TZ9j) | Project dashboard: sidebar, greeting, 3 KPI cards with one accent card, a Gantt timeline grouped by project, "due this week" and "load by person" cards | Projects timeline with grouped bars and a today line; one accent KPI; two cards below the fold |
| Evenload (renderloop.ui, reel DhTUUfavHN_) | Team workload grid: rows are people, columns are days, cells hold hours booked, red when over capacity. A person drawer below it, and a settings page with accent swatches, light/dark, "hours in a full day" and "week starts on" | **The workload grid with you as the team.** Rows are the four areas, columns are days, cells hold hours, and a cell flags when the day is over your capacity. Settings for capacity, week start and accent colour |
| Fernly (code_and_chill, DeZWrkYoqOi) | Light project dashboard: KPI row, rounded bar chart, a donut "project progress", a time tracker card (01:24:08 with a stop button), and a member card that opens a side drawer | A running **focus timer** for the current block, a progress donut for goals, and a **side drawer** for details instead of a full page |
| FlowAI (tanjimislam27, DdRM7uVtNd8) | Dense SaaS with a quiet palette: grouped sidebar, KPI strip, a large white work area | Restraint: one neutral surface, grouped nav, density without clutter |
| Agent Activity (ui.iliasmiah000, DfbFh5tBBjN) | Grouped sidebar: Command Center, then AI Operations (Agent Center, Approval Center with a count badge, Agent Activity), then domain sections. An activity log of what each agent did, what changed, the outcome and who approved it, plus a heatmap of when agents run against when people decide, and a 7/30-day switch | **The agent command center inside the planner**: an activity log, an approvals queue with a badge, an hour × weekday heatmap, and a 7/30/90-day switch that every number follows |
| Design Skills (thebotfather.ai, Dg7KiugHEb2) | Advice: pair three kits, one for charts, one for product blocks, one for motion, and write those picks into the agent's rules file | We pick one of each (below) and record the picks in `CLAUDE.md`/rules, so every screen agents build matches |

### Tools

| Tool | What it is | Licence | Fit |
|---|---|---|---|
| Kibo UI | shadcn/ui registry: Gantt, Kanban, Calendar, list, drag and drop, tables, AI chat parts | MIT (shadcnblocks/kibo) | **Product blocks.** It has the planner's hard parts: Gantt, calendar and drag-to-reschedule |
| EvilCharts | Chart components on Recharts or ECharts, with shadcn theming and per-chart CSS variables for light and dark | MIT (legions-developer/evilcharts) | **Chart layer** for the React planner. Its look (gradients, reveal motion) is a reference for the server-rendered charts |
| BoardUI | React design system for dashboards: 105 components, 19 charts, React Aria, TanStack Table | MIT core, paid Pro | Reference for health-tracker cards (steps, sleep, active days). Fitness widgets later |
| shadcnuidashboard.com | Paid admin template (Next.js) | Commercial | Pattern reference only: page layouts, auth flows, command menu. Not used |

### Evidence about our own code

- REA `analyze_javascript_application` on `web/` (Evidence `ev_8fa7b1e4…0d05`, structure-only): 21 JavaScript files and 384 KB of text parsed with no failures. `index.html` has one inline script (line 10) that REA did not analyze. That script also blocks a strict content security policy for the hub.
- Source counts: `shell.js` 1,651 lines; `shell.css` 1,176 lines with 11 media queries; 58 rules set text at 10 to 12 px; 14 top-level tabs.
- Screenshots at 500, 768 and 1280 px of the hub, and of the store's command center, planner and People pages (the local test store and the PR #27 preview).

### Planner preview check (2026-12-26)

The preview's `/planner` loads, and so do the sign-in, the CSP and the HSTS header. Sign-in returns the expected 401 for an unknown name, and a `text/plain` write is refused with 403. This Chrome profile has no planner session, and the planner opens only with your passphrase. So I could not see inside your account, and that is by design. Send a screenshot or notes from your session, or anything that felt wrong, and they go into step R1.

---

## 2. Audit

The severity scale is: **P1** blocks or confuses a core task; **P2** adds friction; **P3** is polish.

### Remote planner and command center (PR #27)

| # | Finding | Severity | Fix in |
|---|---|---|---|
| A1 | Delete happens at once, with no undo. One misclick loses a block, goal or money entry | P1 | R1 |
| A2 | A reload asks for the passphrase every time, because the key is kept only in memory | P2 | R1 (decision D2) |
| A3 | You cannot drag to reschedule or resize. Every change goes through the dialog | P2 | R3 |
| A4 | Adding something takes a dialog with five fields. There's no quick add ("Run 7:00–7:45 fitness") | P2 | R1 |
| A5 | No first-run setup: targets, capacity, week start and currency are hidden in Settings, so new users see zeros everywhere | P2 | R1 |
| A6 | No projects. Work is only blocks; there's no project with a timeline, milestones or progress | P2 | R3 |
| A7 | Budget is a single list. There's no recurring entry, no category budget, no income vs spending trend over time | P2 | R4 |
| A8 | Nothing shows load: you cannot see an overbooked day until you open it | P2 | R2 (workload grid) |
| A9 | The command center has no time-range switch, filters or sorting, and it isn't in the planner | P2 | R5 |
| A10 | Week columns are narrow at 1280 px, so titles wrap after a few words | P3 | R2 |
| A11 | Motion: no transitions between views, no animated numbers. Restraint is right, but a 150 ms fade helps | P3 | R2 |
| A12 | The sign-in screens are plain. A small product mark and one line on privacy would build trust | P3 | R1 |

### Local harness hub

| # | Finding | Severity | Fix in |
|---|---|---|---|
| L1 | 14 tabs in a row of equals (Overview, Research, Learn, Telemetry, Trail, Architect, Map, Graph, Explorer, Settings, Evals, Quality and more). At 768 px or narrower they wrap to two rows, and the factory's flow (research, then design, build, verify) is invisible | P1 | H1 |
| L2 | The top bar crams in skill, model, project, status, theme and session chips. At 500 px it wraps to three rows | P1 | H1 |
| L3 | 58 rules use 10 to 12 px text. Body text should be 14 px, with 12 px only for meta | P2 | H2 |
| L4 | Session chips cut the label short when the agent name is shown (seen at 768 px) | P2 | H1 |
| L5 | No command palette. Moving between 14 tabs and common actions is mouse-only | P2 | H3 |
| L6 | Loading says "Looking for tools…" with no skeleton, so the layout jumps when results arrive | P3 | H2 |
| L7 | The inline script in `index.html` prevents a strict CSP, and `shell.js` at 1,651 lines is hard to change safely | P3 | H4 |
| L8 | The local hub and the remote site look like two products: different nav, type and cards | P2 | H2 (shared tokens) |

Already good, and kept: the shadcn-style colour variables (`--background`, `--fg`, `--muted`) in `shell.css`; the button vocabulary (Launch ↗, Stop ■, Rescan ↻, Hub, Install ⤓, Copy command ⧉) with each icon after its text; the toast for copies; home-relative paths; and the agent session chips with their token counts.

---

## 3. Target design

### 3.1 One design system, two surfaces

- **Tokens.** Both sites use the same names: `--background`, `--card`, `--foreground`, `--muted`, `--muted-foreground`, `--border`, `--primary`, `--primary-foreground`, `--ring`, plus `--area-work|learning|fitness|budget` and `--status-pass|fail|unknown`. The store's `view.css` already holds the values. They move to one `tokens.css`, which both binaries embed. The shadcn names mean Kibo and EvilCharts components theme themselves with no mapping.
- **Type.** System sans; text sizes 12 / 14 / 16 / 20 / 24 / 30 px; body 14 px for dense app views and 16 px for forms and sign-in; nothing below 12 px; tabular numbers for every figure.
- **Space.** A 4 px base and a 4, 8, 12, 16, 24, 32, 48 scale. Cards have 10 px radius and 16 to 24 px padding.
- **Colour.** Neutral surfaces with one accent, teal by default, which the user can change in Settings (the Evenload pattern: Teal, Sky, Mint, Lilac). The area colours are the four validated categorical slots and always appear with their label.
- **Motion.** 150 ms fades between views; 200 ms for drawers and dialogs, which close faster than they open; numbers count up only on first load; nothing moves under `prefers-reduced-motion`.
- **Kits** (recorded in `CLAUDE.md` so agents use the same ones):
  - charts: EvilCharts in the React planner, and the existing HTML/SVG charts elsewhere;
  - product blocks: Kibo UI;
  - motion: CSS only (no library).

### 3.2 Remote information architecture

```
Sidebar (collapses to a top bar under 860 px, bottom tabs under 560 px)
  Today            greeting, focus timer, today's blocks, quick add
  Plan
    Week           workload grid (areas × days) + week board
    Month          calendar with area dots, month goals
    Year           12 months, year goals, hours by area
    Projects       Gantt timeline (Kibo), milestones, progress donut
  Money            budget vs spending, categories, recurring, trend
  Agents           command center: activity, approvals, heatmap, sessions   ← new
  Settings         capacity, week start, accent, currency, passphrase, devices
  People           admin only: invites, accounts, audit, security report
```

- **Today** follows the Fernly and Day Planner pattern: the current block shows a running timer with Stop ■, the next blocks come after it, and quick add parses "7:00-7:45 run #fitness". KPIs: hours done vs planned, focus streak, money left this month, goals due.
- **Week**:
  - The Evenload workload grid, adapted with you as the team. Rows are the areas, columns are Mon to Sun, each cell holds the hours booked, and the day total turns red past your daily capacity.
  - Below it is a week board. Dragging a block to another day moves it; dragging its edge resizes it (Kibo drag and drop).
- **Projects** follows the Loadstar and Evenload pattern: a Gantt bar per project with phase bars, a today line, a progress percentage, and the next milestone. Opening a project shows a side drawer (Fernly) with tasks, linked blocks and linked agent sessions.
- **Money**:
  - KPIs for spent, earned and left; a donut of spending by category (EvilCharts, at most 5 slices plus "Other");
  - a 12-month income vs spending bar chart: two series, one axis, a legend and direct labels;
  - budgets per category; recurring entries.
- **Agents** follows the Agent Activity reference, inside the planner:
  - An activity log: when, agent, project, what it did, outcome (pass, fail or blocked by a gate), tokens and cost. Filter chips for agent, project and outcome sit in one row above it.
  - An approval center: gate approvals and plan reviews waiting on you, with a count badge in the sidebar. Approving still happens in the local harness; the planner shows the queue and links to it.
  - A heatmap with hour of day as rows and weekday as columns, showing agent tokens per cell. Next to it, your own focus blocks on the same grid, so you can see agents running while you plan.
  - A 7/30/90-day switch that every number on the page follows.
- **People** (admin): the current page, plus a "Security" tab with the latest ARTEX report (section 5).

### 3.3 Local harness information architecture

```
Top bar (one row at every width ≥ 390 px)
  [☰] Harness · project ▾      ⌘K search            ● status   sessions ▾   New session +
Left rail (folds from ☰; each group folds too, remembered)
  Overview
  Research & learning   Research · Learn · Telemetry · Trail
  Build                 Architect · Map · Explorer · Graph
  Assurance             Evals · Quality · Cybersecurity
  Settings              (pinned at the bottom)
Right sidebar (folds from its own top-bar button)
  Explorer file tree · Cost & Tokens
```

Built in this grouping (the user's choice, not the earlier proposal above it). Cybersecurity is new: the agent guard and ARTEX against your own apps after `harness scope --confirm`.

- **Skill and model** leave the top bar and move into the New session dialog (where they're chosen anyway) and Settings. The top bar keeps project, search, status and sessions.
- **Session chips** move into a "sessions" popover once there are more than two. The popover shows label, agent, live state and tokens on one line each, with Open ↗ and Stop ■.
- **Command palette** (⌘K):
  - jump to any view;
  - run Rescan ↻, Check for updates, or a new session;
  - copy a command ⧉;
  - search files in the Explorer.
- **The Overview** becomes the factory's dashboard:
  - the 4 steps as a progress strip (connect a model, design, trail, check), each marked done or not;
  - recent sessions with tokens;
  - gate health;
  - "continue where you left off".
- Mobile (390 px): the sidebar becomes a drawer behind ☰; tables scroll horizontally; the palette opens full screen.

---

## 4. Architecture and data schema

### 4.1 Components

```
Browser (planner)                         Vercel function (Go)                 Neon Postgres
  vault.js  ── PBKDF2 600k → HKDF ──┐       store.New
  auth key ─────────────────────────┼──▶   /api/app/*  (cookie session)  ──▶  app_users, app_sessions,
  data key (AES-256-GCM, in memory) │       /api/admin/* (store token)          app_invites, app_vaults,
  vault JSON ── encrypt ────────────┘       StandardsService (bearer)           app_audit, agent_sessions…
Local harness ── harness store sync (token) ─────────▲
ARTEX (preview only, after `harness scope --confirm`) ──▶ preview URL ──▶ report → app_security_reports
```

### 4.2 Schema (built in PR #27, plus the proposed additions)

```sql
-- built (PR #27)
CREATE TABLE app_users (
  id TEXT PRIMARY KEY, username TEXT NOT NULL UNIQUE, created_at TEXT NOT NULL,
  kdf_salt TEXT NOT NULL, kdf_iter INTEGER NOT NULL,          -- for the browser's PBKDF2
  auth_salt TEXT NOT NULL, auth_hash TEXT NOT NULL,           -- server PBKDF2 of the browser's auth key
  wrapped_key TEXT NOT NULL,                                  -- data key wrapped by the passphrase
  rec_salt TEXT NOT NULL, rec_auth_salt TEXT NOT NULL, rec_auth_hash TEXT NOT NULL,
  rec_wrapped_key TEXT NOT NULL,                              -- data key wrapped by the recovery code
  disabled BOOLEAN NOT NULL, failed INTEGER NOT NULL, locked_until TEXT NOT NULL, last_login TEXT NOT NULL);
CREATE TABLE app_invites  (token_hash TEXT PRIMARY KEY, username TEXT NOT NULL, created_at TEXT NOT NULL,
  expires_at TEXT NOT NULL, used_at TEXT NOT NULL);
CREATE TABLE app_sessions (token_hash TEXT PRIMARY KEY, user_id TEXT NOT NULL, created_at TEXT NOT NULL,
  seen_at TEXT NOT NULL, expires_at TEXT NOT NULL);
CREATE TABLE app_vaults   (user_id TEXT PRIMARY KEY, version INTEGER NOT NULL, iv TEXT NOT NULL,
  data TEXT NOT NULL, updated_at TEXT NOT NULL);              -- ciphertext only
CREATE TABLE app_audit    (seq BIGSERIAL PRIMARY KEY, at TEXT NOT NULL, actor TEXT NOT NULL,
  action TEXT NOT NULL, target TEXT NOT NULL);

-- proposed: link agent sessions to a planner user (decision D1)
CREATE TABLE app_sync_tokens (token_hash TEXT PRIMARY KEY, user_id TEXT NOT NULL, label TEXT NOT NULL,
  created_at TEXT NOT NULL, last_used TEXT NOT NULL);         -- one per machine, revocable in Settings
ALTER TABLE agent_sessions ADD COLUMN user_id TEXT NOT NULL DEFAULT '';

-- proposed: ARTEX reports (section 5)
CREATE TABLE app_security_reports (seq BIGSERIAL PRIMARY KEY, at TEXT NOT NULL, target TEXT NOT NULL,
  tool_version TEXT NOT NULL, summary TEXT NOT NULL, findings JSONB NOT NULL);
```

The planner's data model lives **inside** the encrypted vault, so a new field needs no migration. It moves to `v: 2` with projects and recurring money:

```ts
type Vault = {
  v: 2;
  settings: { capacity: number /* hours a day */; weekStart: 1 | 0; accent: string; currency: string;
              targets: Record<Area, number> /* hours a week */ };
  blocks:   { id; date; start; end; area: Area; title; done; projectId?; timer?: { startedAt } }[];
  projects: { id; name; area: Area; start; end; phases: { id; name; start; end; done }[]; archived? }[];
  goals:    { id; period: 'week'|'month'|'year'; key; area; title; done; projectId? }[];
  money:    { id; date; kind: 'expense'|'income'; category; amount; note?; recurring?: 'monthly'|'weekly' }[];
  budgets:  Record<'YYYY-MM', { total: number; byCategory?: Record<string, number> }>;
  reviews:  Record<'YYYY-Www', string>;
};
type Area = 'work' | 'learning' | 'fitness' | 'budget';
```

### 4.3 Security implementation (built), and what's next

```js
// vault.js (built): the passphrase never leaves the browser
const root = PBKDF2(SHA-256, passphrase.normalize('NFKC'), salt16, 600_000) // 256 bits
const authKey = HKDF(root, 'harness auth v1')   // sent; server stores PBKDF2(authKey, serverSalt, 100k)
const wrapKey = HKDF(root, 'harness wrap v1')   // never sent
const vault   = AES-GCM(dataKey, json, iv12, aad = 'harness-planner-v1:' + username)
```

```go
// app.go (built): every write is same-origin JSON; sessions are hashed at rest
http.SetCookie(w, &http.Cookie{Name: "hs_session", HttpOnly: true, Secure: secure(r),
    SameSite: http.SameSiteStrictMode, MaxAge: 7 * 24 * 3600})        // + 12 h idle expiry
if !sameOrigin(r) { writeJSON(w, 403, ...) }                         // JSON content type + Origin
// 5 failures → 15 min lock; unknown names get stable fake salts (no enumeration)
```

Next, in order:

1. Add a per-address sign-in limit next to the per-account lockout, so knowing a name isn't enough to lock it.
2. Add an optional "remember this device for 30 days" setting (decision D2). It would store a **non-extractable** data-key handle in IndexedDB, so it can't be exported, and it would be wiped by sign out and by "sign out everywhere".
3. Move to schema v2 with a vault size check. Keep a snapshot of the previous version for one-step restore.
4. Rotate the data key whenever a passphrase changes after a suspected compromise: re-encrypt the vault, then re-wrap with the passphrase and recovery code.

---

## 5. ARTEX framework

ARTEX is not installed on this machine. This is how it fits once it is.

1. **Scope.**
   - A person runs `harness scope --confirm` against the **preview URL** only.
   - The scope file lists allowed origins, rate limits and the test accounts. The accounts are invited by the admin and named `artex-a` and `artex-b`.
   - Production is never in scope.
2. **Test catalogue**, mapped to OWASP ASVS 5 levels 1 and 2:

   | Area | Checks |
   |---|---|
   | Authentication | Invite reuse and expiry; brute force and lockout; enumeration through timing and responses; recovery abuse |
   | Sessions | Cookie flags; fixation; idle and absolute expiry; revocation on disable and on passphrase change |
   | Access control | `artex-a` reads or writes `artex-b`'s vault; admin routes with a planner cookie; ID tampering |
   | CSRF and CORS | Cross-origin form and fetch writes; missing or spoofed `Origin`; preflight |
   | Input | Oversized vault; malformed base64; injection into audit fields; stored XSS through planner text (rendered only as `textContent`) |
   | Transport and headers | HSTS, CSP, frame-ancestors, referrer policy, no-store |
   | Data at rest | `app_vaults.data` is ciphertext: a canary string the test types in must not appear in a database dump of the preview branch |
   | Secrets | Responses and logs never contain tokens, hashes or wrapped keys outside their own endpoints |

3. **Reporting.**
   - ARTEX writes JSON findings: id, severity, evidence, ASVS reference.
   - `harness security import` posts them to `app_security_reports` with the store token. People → Security shows the latest run, any regressions, and the ASVS pass rate.
4. **Compliance loop.**
   - Every finding becomes a Go test in `store/app_test.go` before it's fixed, so a fix stays fixed.
   - A release goes to production only after a clean run on its preview. That gate is recorded in the PR.

---

## 6. Work plan

Each step is one PR against master: built on a branch, checked on its Vercel preview, and merged by you. Schema and auth steps (★) wait for your approval.

### Remote

| Step | Scope | Check |
|---|---|---|
| **R1** | Undo toast for every delete (5 s); quick add with a parser plus tests; first-run setup (capacity, targets, week start, currency); a nicer sign-in; the notes from your preview check | Node tests for the parser; Go tests unchanged; a 390/768/1280 screenshot set |
| **R2** | Shared `tokens.css`; accent picker; workload grid on Week; wider week board; 150 ms view fades | Contrast check of every token pair in both modes; reduced-motion check |
| **R3** ★ | React island for `/planner`: Vite + shadcn + Kibo (Gantt, Calendar, drag and drop) + EvilCharts, built to static files that Go embeds; same origin; CSP stays `'self'`. `vault.js` moves over unchanged. Projects view and drag-to-reschedule. Vault v2 migration in the browser | Migration test v1→v2; the existing vault tests; Playwright run on the preview: sign up, add, drag, reload |
| **R4** | Money: category budgets, recurring entries, 12-month trend, donut | Chart checks (one axis, legend plus direct labels, table view) |
| **R5** ★ | Agents page: per-user sync tokens (D1), activity log, approvals queue (read-only), heatmap, 7/30/90 switch | Isolation test: user A never sees user B's sessions; the admin view still totals everything |
| **R6** ★ | Per-address limit; remember-device (D2); security reports table and People → Security | ARTEX run on the preview, findings as tests |

### Local harness

| Step | Scope | Check |
|---|---|---|
| **H1** | Grouped sidebar (Research, Design, Build, Verify); one-row top bar; skill and model move into New session and Settings; sessions popover | Screenshots at 390/768/1280 with no wrapping; keyboard tab order; hub tests |
| **H2** | Shared tokens and type scale (12 px floor, 14 px body); skeleton loaders; Overview as the factory dashboard | Count of rules under 12 px goes from 58 to 0; no layout jump on load |
| **H3** | ⌘K command palette (views, actions, copy commands, file search) | Keyboard-only walkthrough; screen reader announces results |
| **H4** | Move the inline script out of `index.html`; split `shell.js` by view; strict CSP on the hub | REA re-run shows no inline script; hub tests |

The recommended order is R1, H1, R2 and H2 (quick, visible, no schema change), then R3 (the big one), then R4, R5, H3, R6 and H4.

---

## 7. Decisions (made 2026-12-26, built on `feat/account-sessions-2fa`)

- **D1. Each owner sees only their own sessions.** Built.
  - A planner account makes sync tokens in Settings (`hsu_…`, stored only as a SHA-256 hash, shown once, revocable, at most 20). `harness store sync` with one sends that machine's agent sessions and nothing else: standards, verdicts and runs stay with the store token.
  - A sync token can call `RecordSessions` and `ListSessions` only, and both are scoped to its account. Account sessions live in their own table `app_agent_sessions` with `UNIQUE(user_id, project, id)`, so two people's session ids never collide and the admin's table needs no migration.
  - The command center (store token) shows the admin's own sessions only. The planner's Agents page shows the signed-in account's only. People shows how many sync tokens an account has, never its sessions.
  - Replicable: anyone who deploys the store gets the same split. The deployer is the admin of their command center, and each invitee has their own.
- **D2. Authenticator app (TOTP, RFC 6238) with a QR code.** Built, with one limit stated plainly.
  - Set up in Settings: the server makes a 20-byte secret and the page draws the `otpauth://` QR in the browser (the `qrcode` package, no outside service). A code from the app turns it on.
  - Signing in: after the right passphrase the server returns a 5-minute, one-use challenge instead of the key. The key comes back only with a valid code. Each code works once (the last used step is stored). Wrong codes count toward the lockout.
  - Forgotten passphrase: the recovery code **and** a current authenticator code reset it, and the plans are kept.
  - The limit: the plans are end-to-end encrypted, and the server knows the authenticator secret, so the authenticator cannot open the plans by itself. If it could, the server could too. With both the passphrase and the recovery code lost, the plans cannot be recovered by anyone. (An "authenticator only, start an empty planner" reset is possible; it is not built, because it deletes data.)
  - Lost phone: the admin can press Reset 2FA on People. The passphrase is still needed.
  - The secret is stored encrypted (AES-GCM, key derived from the store token), so a database copy alone does not hold it.
- **D3. The planner is rebuilt in Next.js (React).** Built, in `planner/`.
  - Next 16 with `output: 'export'`: static files that `npm run build` copies into `store/planner/`, which the Go binary embeds and serves at `/planner/`. One origin, one deploy; no Node at run time.
  - The page policy stays strict: it allows the export's few inline scripts by their SHA-256 hashes, computed when the server starts, and nothing else inline.
  - Tailwind 4 with the shadcn/ui token names, so Kibo UI and EvilCharts components fit when added.
  - Views: Overview, Day, Week, Month, Year, Money, Agents, Settings. Also quick add (`9-11 Deep work #work`, `tomorrow …`) and undo on remove.

## 8. Research and design skills, and the knowledge base

- Installed locally in `~/.claude/skills/`: **seecode** (45 diagram types), **anatomy**, **anima**, **factory** and **teardown**, plus reverse-engineer-anything. TinyCharts was removed earlier (its licence is noncommercial). The bonus Machine skill is not installed.
- Use them in the research and design phases to make the visual explainers that go into the knowledge site, one book per domain at `<site>/<domain>`, like the `/math` book.
- Nothing hardcodes a site. Each planner user sets their own in Settings → Knowledge base (site and topics), and a deployer can set a default at build time with `NEXT_PUBLIC_KNOWLEDGE_BASE`. See `planner/README.md` for how another person runs the whole thing on their own domain and hosting.
