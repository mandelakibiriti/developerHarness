#!/usr/bin/env bash
# Stopgap fixes for @camtrik/agent-trail <= 0.1.7 (latest on npm as of 2026-11-28).
# Idempotent: safe to re-run, and safe to re-apply after `npm i -g`.
#
# Patch 1 — parser: Claude Code writes diagnostic records (`api-request-blob`
# and friends) that replay the whole API request, including every earlier
# tool_use block. The parser treated them as assistant messages, so each tool
# call appeared twice. The full-parse path inserted tool calls with a plain
# INSERT, the duplicate ids violated
#   idx_tool_calls_session_tool_id_unique (session_id, tool_id)
# and the per-session transaction rolled back. Result: the session never
# reached ~/.agent-trail/ingest.db, so it was missing from the Trail UI while
# `sync_status` kept the UNIQUE error. Fix: skip the diagnostic record types.
#
# Patch 2 — writer: make the full-parse path match the incremental path, which
# already upserts tool calls and ignores duplicate result events. Any residual
# duplicate id (e.g. OpenCode legacy transcripts) then merges instead of
# aborting the session.
#
# Remove both once upstream ships a fix.
set -euo pipefail

PKG_ROOT="${AGENT_TRAIL_PKG_ROOT:-$(npm root -g)/@camtrik/agent-trail}"
ENTRY="$PKG_ROOT/ingest/dist/index.js"

if [ ! -f "$ENTRY" ]; then
  echo "agent-trail not found at $ENTRY" >&2
  exit 1
fi

node - "$ENTRY" <<'NODE'
const fs = require("fs");
const file = process.argv[2];
let src = fs.readFileSync(file, "utf8");
let changed = false;

function patch(name, marker, transform) {
  if (src.includes(marker)) {
    console.log(`skip ${name} (already applied)`);
    return;
  }
  const before = src;
  src = transform(src);
  if (src === before) throw new Error(`${name}: no change made`);
  changed = true;
  console.log(`applied ${name}`);
}

// --- Patch 1: skip Claude Code diagnostic record types ---------------------
patch(
  "parser",
  "CLAUDE_NON_CONVERSATION_TYPES",
  (s) => {
    const anchor = "async function parseClaudeSession(filePath, project) {";
    if (s.split(anchor).length !== 2) {
      throw new Error("parseClaudeSession anchor not found exactly once");
    }
    const def = `// Harness patch: Claude Code diagnostic records replay the full API request,
// including every earlier tool_use block. Parsing them as assistant messages
// duplicates tool calls, violates idx_tool_calls_session_tool_id_unique and
// rolls back the session transaction.
const CLAUDE_NON_CONVERSATION_TYPES = /* @__PURE__ */ new Set([
  "api-request-blob",
  "api-request",
  "api-request-shape",
  "data-flow-records"
]);
`;
    s = s.replace(anchor, def + anchor);

    const skip = (indent) => `${indent}if (CLAUDE_NON_CONVERSATION_TYPES.has(parsed.type)) continue;\n`;
    const loops = [
      {
        label: "full",
        indent: "        ",
        block: `        const parsed = JSON.parse(line);
        if (typeof parsed.cwd === "string" && parsed.cwd.trim()) {
          sessionCwd = parsed.cwd;
        }
`,
      },
      {
        label: "append",
        indent: "      ",
        block: `      const parsed = JSON.parse(line);
      if (typeof parsed.cwd === "string" && parsed.cwd.trim()) {
        sessionCwd = parsed.cwd;
        delta.sessionPatch.cwd = parsed.cwd;
`,
      },
    ];
    for (const { label, indent, block } of loops) {
      if (s.split(block).length !== 2) {
        throw new Error(`${label} parse loop not found exactly once`);
      }
      const head = `${indent}const parsed = JSON.parse(line);\n`;
      s = s.replace(block, block.replace(head, head + skip(indent)));
    }
    return s;
  },
);

// --- Patch 2: upsert tool calls + ignore duplicate result events -----------
// NOTE: anchors must match the bundled dist exactly (6-space indent for the
// `const`, 8-space for the SQL body) — the bundler nests these two levels
// shallower than the surrounding code.
patch(
  "writer",
  "-- harness: merge duplicate tool ids",
  (s) => {
    const oldBlock = `      const insertToolCall = database.prepare(\`
        INSERT INTO tool_calls (
          session_id, message_ordinal, tool_id, name, category,
          input_json, status, error, duration_ms
        ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
      \`);
      const insertResultEvent = database.prepare(\`
        INSERT INTO tool_result_events (tool_call_id, timestamp, content, is_partial)
        VALUES (?, ?, ?, ?)
      \`);
`;
    if (s.split(oldBlock).length !== 2) {
      throw new Error("full-parse insert block not found exactly once");
    }
    const newBlock = `      const insertToolCall = database.prepare(\`
        INSERT INTO tool_calls (
          session_id, message_ordinal, tool_id, name, category,
          input_json, status, error, duration_ms
        ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
        -- harness: merge duplicate tool ids instead of aborting the session
        ON CONFLICT(session_id, tool_id) DO UPDATE SET
          message_ordinal = excluded.message_ordinal,
          name = excluded.name,
          category = excluded.category,
          input_json = excluded.input_json,
          status = excluded.status,
          error = excluded.error,
          duration_ms = excluded.duration_ms
      \`);
      const insertResultEvent = database.prepare(\`
        INSERT OR IGNORE INTO tool_result_events (tool_call_id, timestamp, content, is_partial)
        VALUES (?, ?, ?, ?)
      \`);
      const selectToolCallId = database.prepare(
        "SELECT id FROM tool_calls WHERE session_id = ? AND tool_id = ?"
      );
`;
    s = s.replace(oldBlock, newBlock);

    const oldId = `        toolCallsInserted++;
        const toolCallDbId = insertResult.lastInsertRowid;
`;
    if (s.split(oldId).length !== 2) {
      throw new Error("toolCallDbId assignment not found exactly once");
    }
    s = s.replace(
      oldId,
      `        toolCallsInserted++;
        const toolCallRow = selectToolCallId.get(parseResult.session.id, tc.id);
        const toolCallDbId = toolCallRow ? toolCallRow.id : insertResult.lastInsertRowid;
`,
    );
    return s;
  },
);

if (changed) {
  const backup = `${file}.pre-harness-patch`;
  if (!fs.existsSync(backup)) fs.copyFileSync(file, backup);
  fs.writeFileSync(file, src);
  console.log("wrote:", file);
} else {
  console.log("nothing to do:", file);
}
NODE

node --check "$ENTRY"
echo "syntax ok"
