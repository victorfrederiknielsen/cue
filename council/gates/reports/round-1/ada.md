Ada, protocol designer. Round 1.

SCORE: 6. The outbox, uid/gen, and `preparing` are right, but three paths into `ready` skip them, and cue chooses the protocol version too late.

ROUND 0:
1. `preparing`: fixed, except retry (F1).
2. uid/gen/dir, separate `prepared`: fixed.
3. `ended`: fixed for terminal items; gaps in F2 and F6.
4. Versioning: fixed, except stale open items (F4). Cursor `null`: `CommitGateQueue` (items.go:211-218) still writes `{}`; keep the stored cursor, or null.
5. Schema subset: fixed.
6. Limits: fixed. Add a request limit: 500 open items x 32 KiB is 16 MiB.

TABLE WALK: run and waiting rows hold. A `done` report on a live run sets `hook=ended`, so the worker tests the run of `run_id`. Add a `preparing` column: gone gives `gone`, dismiss gives `dismissed` (hook becomes `ended`). `CommitGateQueue` must count `preparing` against `maxQueue`.

FINDINGS:

1. High. Section 2, retry. `RetryItem` sets `stuck` to `ready`, so a "prepare failed" item runs with no `prepared`. `retry --force` on a terminal item skips the pending `ended` and keeps its gen. Fix: retry of an item with no `prepared` goes to `preparing`, same gen. A forced retry follows the reopen rule, gen + 1.

2. High. Section 2, reopen. Reopen from `unsure` or `stuck` makes gen + 1, but the old generation never gets `ended`. "Reopen waits" inside `CommitGate` either loses the reopen or defers the whole cursor. Fix: `ended` belongs to a generation, with `"status": "reopened"` for a replaced one. Store the reopen on the row (`pending_title`, `pending_data`). When `ended` succeeds, the same transaction moves the row to `preparing`, gen + 1.

3. High. Section 2, races. Dismiss, retry, and reply do not take the check lock, so a prepare that finishes after a dismiss writes `ready` over `dismissed`. Fix: each hook result commits with a compare-and-swap on `(uid, gen, hook, status)`. A lost swap drops the result, and `ended` then runs. `ended` accepts `prepared: null` and a missing `dir`. Dismiss, not cancel, stops a prepare.

4. High. Sections 4 and 6, stale open items. cue sends open items as stored, but the kit validates `open[i].data` against the current types (gate.ts:181). One old-shaped item fails every check. Fix: send the types hash on each open item and the cursor. The kit validates only items with the current hash, and gives the others as `stale: true, data: unknown`. `cue validate` lists open items that fail new types. The field table uses the item's own hash.

5. Med. Section 1, v1 and v2 side by side. cue reads the version from the reply, but it must choose the request shape (`open` as strings or objects) first. Fix: `gate.protocol: 2` (or `--describe`) sets it at job load; another version in a reply is a failed check. On v1 to v2, open items get gen 1 and `ready` items move to `preparing`. On v2 to v1, cue removes the folders and drops pending hooks.

6. Med. Sections 2 and 4, bookkeeping. The entry-file hash misses imports: each reply carries `"types": "<hash>"`, and on a mismatch cue runs `--describe` before it commits. `ended` gets its own attempts, backoff, error, and a limit that shows in the TUI. `PruneEnded` adds `AND hook=''`. cue removes the folder before it clears the hook.

SECTION 8:
1. Once per generation. A retry keeps gen and `prepared`, except as in F1.
2. The skill's. The gate never sees the answer, so it stays a string.
3. The gate's `if (cursor === null)`. The kit types it `C | null`; the store keeps null until the first commit, also when it defers.
