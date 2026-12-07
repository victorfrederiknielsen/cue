Rosa, daemon maintainer: round 1

SCORE: 7. The life cycle and types are buildable; kit delivery, runtime resolution, and the run's access to the item folder are not specified.

ROUND 0 FINDINGS
1. Hooks unsandboxed: fixed.
2. Outbox for `ended`: fixed; a deleted job is still open (finding 4).
3. Closed schema subset: fixed (`maxLength` dropped; fine).
4. Where `prepare` runs: mostly fixed. Not said: does `attempts` reset after `prepare` succeeds, and do `preparing` items count toward `max_queue`?
5. Absolute runtime: half fixed (finding 2).
6. Size limits: fixed.

BUILD (Go lines, without tests)
- internal/job, ~200: `gate.file`, `gate.runtime`. `Vars` goes from `map[string]string` to `map[string]any`, which breaks `Render`; the draft does not say how a list renders in a prompt or argument. Update `schema/job.v1.json`.
- internal/gate, ~700: v2 messages, one runner per hook, `--describe`, `schema.go`, limits.
- internal/store, ~350: through `addColumns`, `items.gen`, `prepared`, `hook`, `hook_attempts`, `hook_next_at`, `types_hash`, and `cursors.types_hash`; a `gate_types(job, hash, types)` table; `preparing` in the transitions; `PruneEnded` skips pending hooks. The `uid` is the existing `items.id`; say so.
- internal/daemon, ~400: hook worker under `d.gating`, dispatch skips `preparing`, reopen waits, folders, the describe cache.
- internal/cli, ~300: `gate init`, `gate typecheck`; changes to `validate`, `check`, `doctor`.
- internal/tui, ~200: typed fields in the item detail; a glyph and colour for `preparing`.
- internal/harness and internal/guard, ~100.
Total: about 2,300 lines, plus tests.

FINDINGS

1. high, sections 2 and 7, item folder. `<CUE_HOME>/items/...` is under `~/.local/state/cue/**`, an `AlwaysDeniedPaths` entry, so the guard refuses the run's read of `prepared.log` and the example cannot work. Fix: add `ItemDirs` to `guard.Context` next to `RunDir`, and allow reads only in this run's item folders. Writes stay refused unless the policy allows them. Add attack tests for a sibling item's folder and `..` escapes.

2. high, section 1, runtime. "Resolved when the job loads" names no PATH. The daemon loads jobs with the plist PATH and `cue validate` with the shell's, so they can pick different nodes; here nvm has 22.16, which needs a flag to strip types. Fix: resolve with `config.path`, else the plist PATH; run `node --version`, require 22.18, cache by (path, mtime). Missing or old node fails the job load: "node 22.16 at <path>; need 22.18". Pass `--disable-warning=ExperimentalWarning` so 22.x warnings stay out of the stderr tail.

3. high, section 1, kit delivery. No kit version, no upgrade path. Fix: `//go:embed` the kit from `internal/gate/kit/` (embed cannot reach `council/`). Only the CLI runs `cue gate init`; the daemon never writes into a user's cwd. `init` refuses to overwrite a `.cue/` file whose hash shows a user edit. `--describe` reports `"kit": 1`; a kit older than the daemon's minimum fails `validate`, `doctor`, and the job load with "run cue gate init".

4. med, section 4, describe cache. Hashing the gate and job files misses imported helpers and `.cue/gate.ts`. Fix: hash every `.ts` file in the gate directory plus the node path and version. Run `--describe` off the loader goroutine with a 10 s timeout; a failure fails the job load. An `ended` hook for a deleted job or gate file gives up after `max_attempts`, removes the folder, and lets the row be pruned.

5. med, section 7, system prompt. `SystemPrompt(runID, jobName, inputFile)` cannot see the types, and Go maps lose the order of `properties`. Fix: put the types in `harness.Request`; decode `properties` in order so the prompt, TUI, and `cue check` show the declared order; `store.Clean` each `.doc()` text; cap the table at 4 KiB. Extend `claude_test.go`; run `test/claude-e2e.sh`.

6. low, section 3. v1 drops `trigger.events`, which webhook jobs need. Keep it in v2.
