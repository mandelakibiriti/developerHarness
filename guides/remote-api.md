# Remote API v1: where a harness sends what it keeps

Any server can receive a harness's backups and agent sessions by answering these routes. It never
needs to read them: everything is sealed on the harness's machine with keys made from the owner's
secret (`harness secret`), and only that secret opens it again.

## Sign-in

Every request carries `Authorization: Bearer <token>`. The token is made from the secret
(HKDF-SHA256, label `harness/store-auth/v1`), so keep only its SHA-256 (`harness secret show
store-hash`) and compare in constant time. Answer 401 to anything else. Never follow or issue a
redirect to another host: the harness refuses them so the token cannot leak.

## Routes

| Route | Body | Answer |
|---|---|---|
| `GET /v1/health` | | `200 {"v":1}`: the token works and the server speaks v1 |
| `PUT /v1/sealed/{project}/sessions` | a sealed summary, at most 1 MiB | `200 {"seq":N,"at":"…"}`; `409` when `seq` is not above the one kept; `400` when it is not a sealed summary |
| `GET /v1/sealed/{project}/sessions` | | the summary kept, or `404` |
| `PUT /api/backups/{project}` | a sealed backup, at most 4 MiB | `200 {"id":N,"at":"…","size":N}`; keep the newest 20 |
| `GET /api/backups/{project}` | | `[{"id","at","size"}]`, newest first |
| `GET /api/backups/{project}/{id}` | | the backup's bytes |

`project` is 1 to 64 of `A-Z a-z 0-9 . _ -`.

## A sealed summary

```
"HSS1" | seq: 8 bytes big-endian | nonce: 12 bytes | AES-256-GCM(gzip(JSON))
additional data: "HSS1" + project + seq (8 bytes big-endian)
key: HKDF-SHA256(secret, label "harness/sessions/v1")
```

`seq` is in the clear so a server can keep only the newest. It is the send time in milliseconds
since 1970, and always above the last one sent. Keep one summary per project and replace it. A
reader checks `seq` again after decrypting and refuses one older than it has already seen.

Decrypted, it is:

```json
{"project":"…","made":"RFC 3339",
 "totals":{"sessions":0,"tokensIn":0,"tokensOut":0,"costUsd":0,"evals":0,"evalsPassed":0},
 "days":[{"day":"2026-12-30","sessions":0,"tokens":0,"costUsd":0}],
 "sessions":[{"id":"…","agent":"…","via":"…","model":"…","started_at":"…","ended_at":"…",
              "tokens_in":0,"tokens_out":0,"cache_read":0,"cache_write":0,"cost_usd":0,
              "tokens_reported":true,"evals":0,"evals_passed":0}]}
```

Session fields are snake_case, and a field that is zero or empty is left out. There is no code,
task text, prompt or conversation in it. `days` covers the last 30 days and
`sessions` the newest 200.

## A sealed backup

`"HBK1" | nonce (12) | AES-256-GCM(gzip(JSON {made, project, chats, events}))`, with additional data
`"HBK1" + project` and the key from label `harness/backup/v1`. Backups made before the secret used
the 32-byte `backup.key` instead.

## Who opens it

The harness (Read back), or a browser that holds the sessions key: `harness secret show
sessions-key` prints `hsk1_` and the key in hex. It opens summaries and nothing else: not backups,
and it cannot sign in anywhere. portal_planner keeps it in its encrypted vault and receives these
same routes with an account's `hsu_` sync token.

## When the harness sends

Every hour by default (Settings › Remotes: 15 minutes to 24 hours, or only when asked), and on
*Send now*: to the store, the summary, then a backup if any chat or log changed since the last one;
to a planner, if one is set, the summary. Without a secret nothing is sent on a schedule.
