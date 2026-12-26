# Planner

The personal planner served by the store at `/planner/`: day, week, month and
year for work, learning, fitness and budget, your money, your own agent
sessions, and settings. Plans are end-to-end encrypted in the browser
(`lib/vault.ts`); the server stores ciphertext only.

It is a Next.js static export. The Go store embeds the built files, so there
is one deploy and no Node server.

```sh
cd planner
npm ci
npm run build      # next build, then copies out/ to ../store/planner/
npm test           # vault and quick-add tests (node --test)
npm run typecheck
```

Commit `store/planner/` after a build: the store's Go build (Vercel included)
embeds it as it is.

To work on the UI, run a local store and the dev server:

```sh
HARNESS_STORE_TOKEN=$(openssl rand -hex 24) HARNESS_STORE_ADDR=127.0.0.1:4480 go run ./cmd/harness-store
cd planner && npm run dev   # proxy /api to the store, or build and use the store directly
```

## Make it your own

Everything that names a person or a site is configuration:

1. **Hosting.** Deploy the store anywhere it runs: Vercel (this repo's
   `vercel.json` and a Neon database), Docker, or a VM with
   `harness-store` and SQLite. Set `HARNESS_STORE_TOKEN`; whoever holds it is
   the admin of that command center.
2. **Your domain.** Point your domain at that deployment. The planner uses
   relative addresses only, so it works on any host.
3. **People.** As admin, open `/admin` and invite people (yourself first).
   Each account gets its own encrypted planner, its own sync tokens and its own
   Agents page.
4. **Knowledge base.** Each person sets their knowledge site and topics in
   Settings → Knowledge base; topics open at `<site>/<topic>`. To give a
   deployment a default, build with `NEXT_PUBLIC_KNOWLEDGE_BASE=https://your.site npm run build`.
5. **Local sessions.** On each machine, make a sync token in Settings and put
   `export HARNESS_STORE_TOKEN=hsu_…` in that machine's shell profile, then run
   `harness store sync` (or let the hub do it). With a sync token, sync sends
   agent sessions only.
