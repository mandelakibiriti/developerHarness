---
name: project-standards
description: "Turn a project's scope and docs into its own rules and gates. Use after `harness init` or `harness setup`, when the specification changes, or when asked to define project gates, evals or rules."
---

# project-standards

A **gate** is a command whose exit code proves an outcome. A **rule** is a sentence a
reviewer can check. Put a standard in a gate whenever a machine can decide it.

## Steps
1. Read `docs/project-brief.md` and every document it lists. If there is no brief, ask
   the user for the scope and the key outcomes; do not invent them.
2. Run `harness gate list` and read `standards/rules.md` and the packs named in
   `harness.json`, so you only add what is missing.
3. For each key outcome, ask: which command fails when this outcome breaks? Prefer a
   test or tool the project already has. Run the command once to see that it works.
4. Propose each one:
   `harness gate propose --id checkout-e2e --command "npm run e2e -- checkout" --why "A customer can pay (docs/prd.md, Checkout)"`
   - `--why` names the outcome and the document it comes from.
   - Leave `--inputs` out unless you are sure: a glob that is too narrow serves a stale
     pass. Include fixtures, config and lockfiles.
   - `--toolchain "node --version"` when a tool upgrade could change the answer.
   - `--no-cache` for checks that use the network, the clock or a live service.
5. Write what a machine cannot decide into `standards/rules.md`, as `PRJ-n` rules in the
   shape shown there.
6. If an outcome has no check yet, say so and propose the test to write. Never propose a
   gate that cannot fail.
7. Report a table: outcome, gate or rule, source document, and what is still uncovered.
   Then ask the user to review with `harness gate approve`.

## Limits
Proposals do not run. Only a person approves them, at a terminal; do not edit, rename or
approve files in `standards/gates/` yourself. To change an approved gate, propose it again
under the same id: the person sees the old and the new side by side.
