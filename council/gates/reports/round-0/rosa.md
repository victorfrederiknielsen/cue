Rosa, daemon maintainer: round 0

SCORES

1. Protocol first: 6. Cheapest Go change, but the shorthand is a second schema language, and generated types go stale.
2. TypeScript on Node 24: 8. The daemon sees only the wire protocol and the `--describe` schema. Node 24.11 is installed and strips types with no flag or warning (tested).
3. Go gate kit: 4. No new runtime, but cue must own a build cache, and user errors become compile errors inside a check.
4. Starlark: 3. A new dependency, and one policy-checked builtin per service (listen-gate needs Slack, gh, git).
5. Sources and CEL: 3. Needs cel-go and a source library, and listen-gate falls back to a command anyway.

CHOICE: idea 2 on idea 1's wire contract. The daemon knows only a command, a hook, JSON in and out, and a schema; TypeScript is the supported, not the only, way.

On failure: 1 and 2 show the stderr tail in `cue check` (as today); 3 shows a compile error; 4 and 5 show a daemon error the user cannot reproduce alone.

FINDINGS

1. high, core "hooks". `runCommand` in `internal/gate/gate.go` runs the gate with only `harness.CleanEnv`, not the sandbox, with the daemon's file rights and Full Disk Access. `docs/design.md` (Gate) wrongly says "and sandbox". `prepare` and `ended` must also run unsandboxed, because they write outside `policy.write`. Fix: the contract states that all three hooks run unsandboxed, with the clean environment and no secrets. `cue validate` shows this. Correct design.md.

2. high, core "ended". Items become terminal in `CommitGateQueue` (gone), `EndRunItems` (done, gone) and `DismissItem`. `PruneEnded` deletes the rows. A reopen reuses a terminal row, so a late `ended` hook can remove the reopened item's worktree. Fix: an outbox column that each of those transactions sets:
   `items.hook TEXT  -- '' | 'prepare' | 'ended'`
   A worker drains it. A reopen waits while `hook='ended'`. `PruneEnded` skips rows with a hook pending. After a crash the worker runs the hook again, so the contract requires idempotent hooks.

3. high, core "declared types". No JSON Schema validator is in `go.mod`. Fix: a closed subset in `internal/gate/schema.go` (about 250 lines): `type`, `properties`, `required`, `items`, `enum`, `additionalProperties:false`, `maxLength`. Refuse other keywords when the job loads. The idea 2 builder emits only that subset, and the TUI and `cue check` render it directly.

4. med, core "prepare". The draft does not say where it runs. Fix: run it in dispatch before `ClaimItems`, under the per-job check lock (`d.gating`), so a check and a hook never overlap on one job. Validate the returned fields, then merge them into `data` in one transaction. A failure goes through `setReadyOrStuck` as "prepare failed: <stderr tail>": an item error, not a failed check, so it does not count toward the failing hold. This replaces `prep_error`.

5. med, idea 2 runtime. `daemon install` copies the shell's `PATH` into the plist. Here node is under `~/.nvm/versions/node/v24.11.1`, so an nvm upgrade makes every check fail with "node: not found". Fix: `gate.runtime: node`, resolved to an absolute path at job load, version 22.18 or later, shown in `cue doctor` and `cue validate`. Run `--describe` once per job file hash and store it. Node only strips types: `enum` fails at run time and type errors pass. So `cue gate test` runs `tsc --noEmit` when `tsc` exists; the daemon never does.

6. low, item data. `open` now carries the data of every open item to every check, and the TUI shows typed fields. Fix: a size limit per item (for example 64 KiB) and on `open`, enforced in `Parse` and named in the contract; every string still goes through `store.Clean`.
