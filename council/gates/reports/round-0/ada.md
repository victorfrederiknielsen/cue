Ada, protocol designer. Round 0.

SCORE:
- Idea 1 (JSON Schema in the job file): 7. It is the wire contract every idea needs, but a YAML type shorthand is a second schema language.
- Idea 2 (TypeScript, inferring schema builder): 7. The best author kit, if `--describe` output becomes a pinned file; the daemon must not run gate code to learn types.
- Idea 3 (Go gate kit): 5. Sound types, but a build step and a `go` toolchain for a 20-line gate.
- Idea 4 (Starlark in the daemon): 4. A new dependency, dynamic types, and a daemon builtin for every service.
- Idea 5 (sources and CEL): 3. `listen-gate` does not fit, so the command gate stays the real protocol.

CHOICE: idea 1 is the normative contract; idea 2 is the first kit that writes it. `node gate.ts --describe > gate.schema.json` writes the schema; the job names that file, and cue stores its hash with each item.

FINDINGS:

1. High. Hooks, crash between `check` and `prepare`. Today `prepare` runs inside `check`, before the commit, so a failed compare-and-swap or a deferred item leaves an orphan worktree; that is why `clean` guesses with a 24h age. As a separate hook, a crash after the commit leaves a `ready` item that was never prepared. Fix: a non-terminal status `preparing` that dispatch skips. Recovery runs `prepare` again for each `preparing` item. A prepare failure counts as an attempt with backoff and ends in `stuck`. This replaces `prep_error`.

2. High. `prepare` idempotency. Retries and reopens call `prepare` again for the same source ID, and `CommitGate` reuses the row on reopen, so a directory named after the source ID collides. Fix: send `{"item": {"uid": "i_…", "gen": 2, "source_id": …}, "dir": …}`. `gen` goes up on each reopen; the daemon creates `dir` per (uid, gen). `prepare` must return the same result when it runs twice. Store its result in a separate `prep` object, because a reopen replaces `data`.

3. High. What `ended` means. A skill can report `done` while its run is alive; `gone` on an `in_flight` item only sets a flag; `unsure` and `stuck` can hold a worktree forever. Fix: `ended` fires when the status is terminal and no live run holds the item. It is at-least-once, retried on failure, and finished before `PruneEnded` deletes the row. Send `{"hook":"ended","status":"done|gone|dismissed","gen":…}`. After a successful `ended`, the daemon removes `dir` itself.

4. Med. Versioning and evolution. After a schema change, open items and the stored cursor no longer validate. Fix: `"version": 2` and `"hook"` on every input. Store a `schema_hash` with each item and the cursor; validate new output against the current schema only. Send the cursor as `null` before the first commit, never `{}`, so `seed` is explicit; the deferred path must keep it null. A stored cursor that fails validation fails the check; nothing resets it in silence.

5. Med. Validation without a new dependency. Full JSON Schema needs a Go library. Fix: a closed subset: object (`required`, `additionalProperties: false`), string, integer, number, boolean, enum, array, nullable; no `$ref`, no `pattern`. The validator is about 200 lines, and the TUI can show its fields. A schema outside the subset fails at job load.

6. Med. Size limits. Gate stdout goes into an unbounded `bytes.Buffer`, and `open` with data grows with each open item. Fix: 16 KiB per item for `data` and `prep`, 64 KiB cursor, 4 MiB output, 500 items per check. A breach is a failed check that commits nothing, like the webhook listener's 1 MiB limit.
