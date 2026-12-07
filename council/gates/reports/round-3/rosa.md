Rosa, daemon maintainer: round 3

SCORE: 8. The round 2 findings are fixed, and the guard rule is buildable. Gaps remain around `<dir>/out` and the clone, and three commits break main.

ROUND 2
1. Run access: fixed; `GIT_OPTIONAL_LOCKS=0` was dropped (low). 2. Migration: fixed. 3. `ItemDirs`, `allowWrite`: fixed, but rules are missing (F4). 4-6, kit in `doctor`: fixed.

FINDINGS

1. high, §2. A hook cannot trust `<dir>/out`. The sandbox lets the run delete `out` and put a symlink there. The run can also put a symlink or a hard link to `~/.ssh/id_ed25519` in `out`. `canon` does not see a hard link, so the guard allows it. If `ended` posts `out/review.md`, the key goes to GitHub. Fix:
   - Before each hook, cue runs `Lstat` on `out` and refuses the hook if `out` is not a real folder.
   - The kit reads out files only with `readOut(name)`: `O_NOFOLLOW`, a regular file, `Nlink == 1`, at most 1 MiB.
   - The guard refuses a read under an item dir when `Nlink > 1`.
   - The allow rule compares with `canon(d)+"/out"`, not `canon(d+"/out")`, which follows the symlink.
   - Test each case.

2. high, §2. Worktree metadata. If `prepare` runs `git worktree add A/wt` from a clone in `cwd`, `A/wt/.git` points into `<cwd>/.git`. The sandbox lets the run write in `cwd`. The guard checks Bash arguments only as reads, so it allows `git -C A/wt config core.fsmonitor …`. The next hook runs that code. Fix:
   - The kit tells `prepare` to use `git clone --reference` into `dir`, not `worktree add`.
   - At the `prepare` commit, cue refuses a `.git` file under `dir` that points outside `dir`.
   - In hooks, `sh` runs git with `-c core.fsmonitor= -c core.hooksPath=/dev/null`.
   - §2 states that the sandbox, not the guard, stops Bash writes. `claude-e2e.sh` tests it.

3. med, §1 and §4. `gate.env` values leak. `curl -v` writes the token to stderr, and the tail goes to the store and the Gate log. A value in `data` or `prepared` reaches `$CUE_INPUT`, and the run can send it off the machine. Fix: remove the values from stderr tails and errors, and refuse a reply that holds one. Reuse `guard.secretIn`.

4. med, §2, harness. Runs use `dontAsk`, so `allowWrite` alone does not allow the call. Add `Read(//<dir>/**)` and `Edit(//<dir>/out/**)` to `permissions.allow`. Glob: refuse a pattern that is absolute or has a `..` segment. In `decidePath`, check `CueHome` before the temp folder allow.

5. med, §10. Three commits break main:
   - Commit 3 accepts `protocol: 2`, but nothing runs it until commit 5. Refuse it at load until then.
   - Commit 5 has no hook worker, so items stay `preparing` forever. Refuse a gate with hooks until commit 6.
   - Commit 6 adds "ended failed", but `item clean` comes in commit 9. Move it to commit 6.
   Put the F3 redaction in commit 5, because `check` also gets `gate.env`.

6. low, §5. Check `t.file()` paths with `Lstat` on each part, and refuse hard links.

TESTS PER COMMIT
1. `items_test.go`: old database migration, `PruneEnded` with a hook. 2. `schema_test.go`. 3. job tests, `job.v1.json`. 4. `attacks_test.go` (§2 plus F1, F2, F4), `claude_test.go`. 5. gate tests, node e2e, redaction. 6. outbox crash tests, compare-and-swap races, `QUICK=1 test/e2e.sh`. 7. `claude-e2e.sh`. 8. `view_test.go`, captures. 9. CLI tests. 10. the ported listen tests.

SIZE
About 3,800 lines of Go, 3,000 of tests, 300 of TypeScript. Commit 6 is about 1,500.

VERDICT
v3 is ready to build after two edits, both made before commit 1:
1. Fix §10 as F5 says.
2. Add F1, F2, and F4 to the §2 rules and attack list.
Neither changes the store schema.
