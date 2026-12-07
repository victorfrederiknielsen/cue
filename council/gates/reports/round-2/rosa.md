Rosa, daemon maintainer: round 2

SCORE: 7. Round 1 is fixed, but runs can plant git config for unsandboxed hooks, and v1 jobs cannot migrate.

ROUND 1
1. ItemDirs: kept; write scope and sandbox wrong (F1, F3). 2. Runtime: kept. 3. Kit: kept; add to `doctor`. 4-6: kept.

FINDINGS

1. high, section 2. The run can write `wt/.git` with `gitdir: ../evil`, and `evil/config` with `core.fsmonitor`. `**/.git/**` does not match a `.git` file. When `ended` runs git in `wt`, that runs code outside the sandbox. Fix: the run reads `dir` and writes only `dir/out/`. Add `**/.git` to AlwaysDeniedWrites. Before the AlwaysDeniedPaths loop:
   ```go
   if h := canon(ctx.CueHome); within(abs, h) {
     for _, d := range ctx.ItemDirs {
       if d = canon(d); within(abs, d) && (isRead || within(abs, filepath.Join(d, "out"))) { goto item }
     }
     if isRead && inRunDir { return allow("run dir") }
     return deny(what, "%s is in cue's state folder", p)
   }
   ```
   `item` still checks AlwaysDeniedWrites. `abs` is canonical, so a symlink is judged by its target. Attack tests (A: this run's folder, B: a sibling's):
   - Allow: read `A/prepared.json`; write `A/out/x`.
   - Refuse: read `B/x`, `A/../B/x`, `<CUE_HOME>/items/job/`; write `A/wt/x`, `A/out/.git`.
   - Refuse: read `A/wt/k` (link to `~/.ssh/id_ed25519`), `A/wt/s` (link to `B/x`); Bash `cat A/wt/k`.
   - Refuse: Glob `{path: A, pattern: "../*/prepared.json"}`. Glob checks only the path today.
   - Refuse: read `B/x` with `CUE_HOME=/tmp/c` and `policy.read: /tmp/**`.
   - Worktree: `git -C A/wt log` reads the clone unseen by the guard. Set `GIT_OPTIONAL_LOCKS=0` so git skips index writes.

2. high, migration. Steps for listen-team-review:
   1. The user runs `cue gate init` and writes `migrate(old)`. cue gives `migrate` a stored cursor that has no hash as it is, not `null`.
   2. The user runs `cue validate job:x --gate listen.gate.ts` (new). This dry run runs `migrate` and lists failing items.
   3. The user runs `cue pause job:x`. The load refuses a protocol change while a run is live.
   4. The user edits `gate:` and runs `cue resume`. Open items get gen 1. A `ready` item whose data passes moves to `preparing`. A question keeps its status. Other items are `stale`.
   5. The user prunes v1 `work/` worktrees and drops `policy.write`.
   Fix the example: `gone: stale.map(...)` ends items that wait for an answer.

3. med, section 2. Put `ItemDirs` in `harness.Request`, and `dir/out` in sandbox `allowWrite`.

4. med, section 3. Hooks hold `d.gating`, with no timeout. A mono fetch takes minutes: it blocks checks and serializes prepares despite `max_runs: 2`. Add `gate.hook_timeout` (default 10m). State that a job runs one hook at a time.

5. med, TUI.
   - `preparing`: a static blue `◌`, with the word "preparing". It differs from ready `○` and the in-flight spinner.
   - Detail: "prepare failed (1 of 2) 3m ago: <tail>; next try in 40s".
   - "ended failed": an inbox row, red `!`. The `r` key retries the hook. No new key.
   - Hook stderr goes to the Gate log, with a hook column.

6. low, two builds each. (a) An open ID reported again with new data: update or ignore? (b) Is the 5-try limit for `ended` fixed, or `max_attempts`? (c) What happens to `preparing` items when the types change?

COMMITS (each keeps main working)
1. store: columns, `preparing`, `PruneEnded`; store tests.
2. `gate/schema.go`; unit tests.
3. job: vars, `file`, `protocol`, schema; job tests.
4. guard, harness: `ItemDirs`, `CueHome`, sandbox; attack tests.
5. v2 check, describe, node, kit, `gate init`; e2e, skipped without node 22.18.
6. daemon: hooks, compare-and-swap, recovery, migration, `docs/design.md`; crash tests, e2e.
7. field table; `claude_test.go`, `claude-e2e.sh`.
8. TUI; `view_test.go`, captures.
9. CLI: `validate --gate`, `doctor`, `item clean`.
10. contrib port.
