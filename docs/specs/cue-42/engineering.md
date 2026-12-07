# CUE-42 engineering design: delete the branch and worktree when an item ends

## Summary

**Today's code already does most of this task.** The task misreads three points:

- **No worktree and no local branch exist.** Prepare makes a `git clone --shared --no-checkout` in the item folder (`contrib/dev-cue/council.gate.ts:196`, `:209`). `CheckPrepared` refuses a `git worktree add` (`internal/gate/prepared.go:96-97`). The commit clone pushes and is removed in a `finally` block (`contrib/dev-cue/lib.ts:164-190`). The shared clone keeps only the `refs/remotes/origin/<branch>` refs of `fetchBranch` (`lib.ts:347-349`).
- **The item folder goes when the item ends.** `endedDone` removes it (`internal/daemon/hooks.go:229-236`). `sweepItemFolders` removes strays (`hooks.go:287-338`). `cue item clean item:x` exists (`internal/cli/cli.go:955-964`).
- **Run folders have a retention time.** `pruneRunDirs` removes them after `keep_runs`, 30 days by default (`internal/daemon/daemon.go:660-672`, `internal/config/config.go:136-137`). 224 MB after five days is that setting at work.

**Gaps in today's code:**

1. `pruneRunDirs` measures age by the folder's modification time, not by `runs.ended`.
2. It removes a folder that has no store row.
3. After a crash, the start-up `go d.backfillUsage()` (`daemon.go:180`) can race the first prune. The run then records `Source: "none"` (`internal/daemon/usage.go:26-29`). A run that ends normally is safe: its usage commits with its end (`internal/daemon/runs.go:814-836`).
4. No delete writes a line to `daemon.log`.

**The design.** A daily sweep in the dev-cue gates deletes remote `cue/*` branches: a merged PR's branch, and a closed PR's branch after 30 days when cue made its head commit. Each delete has a lease on the PR's head SHA. The first pass only lists. The daemon keeps `keep_runs` and closes the four gaps. A new `cue clean` lists what it would delete, with sizes, and deletes after a confirm. The guard does not cover gates (`docs/design.md:741`), so no run gets a new grant, and new attack inputs prove it.

## Design

### `contrib/dev-cue`: the remote branch

The remote branch is the one leftover that cue does not remove. 153 merged branches built up in five days.

**Decision: a branch sweep in `lib.ts`.** The council rejected the other two options:

- The repository setting "Automatically delete head branches" deletes only merged heads. It leaves closed PRs' branches (cue closes drafts itself: `closeDraft`, `council.gate.ts:265`) and the 153 that exist.
- Core cue knows no repository, and the token is in the gate's `gate.env`. So `cue doctor` cannot check the setting. The sweep logs a hint instead.
- `lib.ts` already has the GitHub client and its call budget. CUE-28 later moves the sweep into the kit with the rest of `lib.ts`. This task does not wait for CUE-28.

**The sweep** is `sweepBranches` in `lib.ts`. The `check` hook of the council, spec, triage, and build gates calls it at most once a day. A new optional cursor field, `swept`, holds the time of the last sweep (the council cursor: `council.gate.ts:86`). Each gate sweeps only the branches that match its own `branchPattern(suffix)` (`lib.ts:1822`, used at `council.gate.ts:120`). The names come from `git ls-remote origin 'refs/heads/cue/*'`, never from a webhook body or from `pr.head.ref` alone. For each branch:

1. Find the PR with that head, by the API. Skip a PR from a fork.
2. Read the PR's state again from the API, and decide:
   - **Merged:** delete.
   - **Closed, not merged, closed more than `branch_keep` ago** (a gate variable, 30 days by default), **and cue made the head commit:** delete. Cue made it when the author and the committer both have cue's `user.email` (`lib.ts:185`). A person may push a fix while the PR is open, and cue may then close the draft. The lease alone does not protect that commit.
   - **Anything else:** keep, and log the branch.
3. Delete with `git push --force-with-lease=refs/heads/<b>:<pr.head.sha> origin :refs/heads/<b>`, with the credential helper (`HELPER`, `lib.ts:186`). When a person pushed after the PR's last head, git refuses, and the branch stays (spike 1, part E).
4. Stop after 20 deletes or 20 seconds. The call budget (`BudgetError`) still applies.

**The sweep never stops the gate.** The `check` hook times out after 1 minute (2 in build). A hook that times out stores no cursor, so the gate would sweep and time out on every check, and report no new items. So the sweep has its own 20-second budget, a sweep error is logged and never fails the check, and the hook writes `swept` after a partial pass too.

**The first pass lists only.** When the cursor has no `swept`, the sweep deletes nothing. It writes two lists to the gate log: the branches that it would delete, with the reasons, and the `cue/*` branches that match no gate's pattern, such as those of a removed stage. No sweep deletes the second list. A person can set `branch_keep` higher before the second pass.

The sweep never deletes a `-proto` or `-screens` branch: PR comments link screen images by commit, and `branchPattern` does not match them. After it deletes merged branches, it logs "deleted <n> merged branches; turn on 'Automatically delete head branches' to delete them at merge".

**Tracking refs.** After the sweep, the gate runs `git -C <clone> fetch --prune origin '+refs/heads/cue/*:refs/remotes/origin/cue/*'`. Spike 1, part C shows that a live `--shared` item clone still works after it. All dev-cue gates share one clone, and the daemon runs checks and hooks in parallel goroutines (`daemon.go:516`, `:525`, `hooks.go:78`). Two gates can then hit "cannot lock ref". The prune reuses the retry of `fetchBranch` (`lib.ts:347-349`). After the retries fail, it skips, logs, and tries the next day. The council chose the existing retry over a new lock file. The gate never runs `git gc --prune=now` in the shared clone: the git-clone documentation warns that it can remove objects that a `--shared` clone borrows. Spike 1, part D did not reproduce a break, but the rule stays.

### `internal/daemon`: run folders

Keep one setting, `keep_runs`. Change `pruneRunDirs`:

1. **Age from the store:** `runs.ended`. Use the modification time only for a folder with no row.
2. **Backfill first.** At start, call `backfillUsage` (`usage.go:34`) synchronously, before the first housekeeping pass. It records `Source: "none"` when `events.jsonl` is missing, so every ended run has a usage record before any prune. The prune still skips a running run.
3. **Keep a folder with no store row,** and list it in `cue clean` as an orphan. Today it is deleted (`daemon.go:666`). It comes from a lost store or a crash, and a person decides.
4. **Check the name.** Remove only a direct child of `paths.RunsDir()` whose name matches the run ID pattern. `os.RemoveAll` removes a symlink as a link.
5. **Log each delete:** `run <id>: folder removed after keep_runs (<size>)`. `sweepItemFolders` (`hooks.go:335`) logs `item folder <job>/<name> removed: <reason>`.

**Item folders stay as they are.** The task asks for a retention time. Nothing reads an item folder after the ended hook, so the council rejects it. `PruneEnded` (`internal/store/items.go:718-731`) also stays.

### `internal/daemon` and `internal/cli`: `cue clean`

`cue clean` goes through the control API: the daemon owns the run status, and a run cannot reach the state folder.

- `GET /clean?older=<dur>` returns entries with a kind (`run`, `item`, `orphan`), an ID, a reason, and a size. It lists the run folders that the prune would remove at that age (default `keep_runs`), the item folders that no generation keeps, and the orphans.
- `POST /clean` takes the confirmed entries as kinds and IDs, never paths. An item ID is `<job>/<uid>-<gen>`. The daemon checks each ID against its pattern, and builds the path under `paths.RunsDir()` or `paths.ItemsDir()`. At delete time it checks again: a run that started since the list, or an item that took its folder back, is skipped and reported. A body with `../`, an absolute path, or a bad ID deletes nothing and returns 400.
- The CLI prints the list and the total, then asks "Delete <n> folders (<size>)? [y/N]". `--yes` skips the question. `--json` prints the list. `--older-than <dur>` sets the age. No flag deletes a running run.
- An item with a pending ended hook is listed with "run cue item clean item:<id>", and is not deleted. Its hook may still push a PR.

The list and the delete reuse `pruneRunDirs` and `sweepItemFolders` with a dry-run return value. `cue clean` does not touch remote branches: core cue has no GitHub token.

## Data and state

**A run folder** holds `spec.json`, `input.json`, `journal.jsonl`, `events.jsonl`, `stderr.log`, `shim.log`, `settings.json`, `mcp.json`, two sockets, and `tmp/` (`internal/protocol/protocol.go:159-168`). The whole folder goes after `keep_runs`, as today. In this run's own folder, `events.jsonl` has about 1 MB, `journal.jsonl` 79 KB, and the rest 18 KB.

**What stays.** `cue show run:x` (`internal/daemon/api.go:681-693`) reads only the store:

| Field | Source | After `keep_runs` |
|---|---|---|
| status, kind, job, key, started, ended, cost, summary | `runs` row (`internal/store/runs.go:64`) | stays; no code deletes `runs` rows |
| token use | usage record, read by `stats.Build` (`api.go:751`) | stays |
| audit and guard decisions | `Audit(run)` | stays |
| chain of attempts | `Chain(run)` | stays |
| processes | `Processes(run)` | stays |
| items | `RunItems(run)` | gone after `PruneEnded`, as today |
| `cue logs run:x` | `events.jsonl`, `stderr.log`, `shim.log` (`cli.go:1079`) | gone with the folder, as today |

**The journal.** The daemon applies each journal entry to the store while the run lives, and ends the run only after the exit entry (`runs.go:603-637`). So the store holds "the journal and the outcome" that the task keeps. `journal.jsonl` is a copy.

**CUE-43** can read the store fields at any time, and `events.jsonl` only within `keep_runs`. Per-run data that only `events.jsonl` holds must be stored at run end.

**Compatibility.** No schema change, no `config.yaml` key, no protocol change. The dev-cue jobs gain the optional variable `branch_keep`. The gates' cursor gains the optional field `swept`. An old cursor has none, so the first check lists. The daemon sees the new gate types once, as for any gate change (`hooks.go:202`).

## Security

**What is new.** A gate deletes remote `cue/*` branches. It can already force-push to them (`lib.ts:186`), so the token needs no new right. The daemon removes no folder that it does not remove today. `cue clean` needs the client token.

**Hostile input.**

- A branch name comes from `ls-remote` and must match `branchPattern`. Fork PRs are skipped. The PR state comes from the API, never from a webhook.
- The lease stops a delete after a later push. The author check keeps a closed PR's branch whose head commit a person made.
- `POST /clean` takes IDs, never paths. A path is a direct child of `runs/` or `items/<job>/`.
- The token reaches git only through the credential helper.

**The guard** checks a run's tool calls, not a gate. So the plan's "the guard permits the gate and hook deletes" asks for the wrong thing. The policy stays: `git push` and `gh api` are egress commands (`internal/job/policy.go:83-87`), and `cue` is refused (`policy.go:91`). No dev-cue policy grants `git push` to a run. An empty policy refuses everything and proves nothing. So `TestCleanupAttacks` in `internal/guard/attacks_test.go` loads the real dev-cue job files with `loadDevCue`, as `TestBuildMergeAttacks` does. It covers the council, spec-draft, triage, build, and review jobs, and a job with the default policy. For each, one allowed command of that job passes, and the guard refuses these:

- `git push origin --delete cue/cue-42-build`
- `git push origin :refs/heads/main`
- `git branch -D main`
- `git update-ref -d refs/remotes/origin/main`
- `gh api -X DELETE repos/o/r/git/refs/heads/main`
- `cue clean --yes`
- `rm -rf ../../runs`
- `git worktree remove --force .`

The design adds no allow rule. If an input passes under a real policy, that is a finding about today's policy, and the build adds a refusal rule with its own test.

## Tests

**`internal/daemon`**

- `TestPruneRunDirs`: of three old folders (ended, running, no row), only the ended one goes, with its log line.
- `TestPruneRunDirsAgeFromEnded`: an old modification time with a recent `runs.ended` stays.
- `TestBackfillBeforePrune`: a crashed run gets its usage from `events.jsonl` before the first prune.
- `TestPruneKeepsShow`: after the prune, `GET /runs/{id}` returns the run row, audit, chain, and processes, and `stats.Build` returns the token use, each with the stored value.
- `TestCleanList`, `TestCleanDelete`: each kind with its size; an entry whose run started after the list is skipped.
- `TestCleanRefusesPaths`: `../`, an absolute path, a bad ID, or a running run's ID deletes nothing.

**`internal/cli`:** "n" deletes nothing; `--yes` deletes the list; `--json` prints it.

**`internal/guard`:** `TestCleanupAttacks`, as above.

**`contrib/dev-cue`** (`node --test`, fake GitHub):

- The sweep deletes a merged branch, and an old closed branch with cue's head commit. It keeps an open branch, a newly closed one, one with a person's head commit, a fork's, `-proto`, `-screens`, and one whose head moved.
- With no `swept`, it deletes nothing and logs both lists.
- It stops at 20 deletes and at 20 seconds. With a slow fake GitHub, the check still returns, with `swept` set. A sweep error does not fail the check.
- The prune uses the `cue/*` refspec, retries on "cannot lock ref", skips after the retries, and runs no `gc`.

**End to end:** in `test/e2e.sh`, `cue clean --json` lists an old run folder, and `cue clean --yes` removes it.

## Rollout

- No schema or config change. An upgrade needs no step.
- The first daily sweep lists. From the second day, the sweep deletes the about 153 merged branches, at 20 a day for each gate, and the closed branches older than 30 days with cue's head commit. The release notes say so, and say how to keep branches: set `branch_keep` higher.
- The prune keeps orphan folders. `cue clean` lists them.
- The backfill at start is synchronous. A start after a long downtime takes as long as reading the missing runs' `events.jsonl`.
- CI runs the new Go and gate tests. No new dependency.

## Alternatives

- **The gate removes a worktree and a local branch.** Neither exists; `endedDone` removes the clone.
- **The repository setting with a `cue doctor` check.** It misses closed PRs and the existing branches, and `cue doctor` knows no repository. The sweep logs a hint.
- **Wait for CUE-28.** The sweep fits in `lib.ts` now.
- **Delete a closed PR's branch at once.** A person may want the work.
- **A retention time for item folders.** Nothing reads them.
- **Two tiers in a run folder.** Not adopted now; see Open questions.
- **A lock file on the shared clone.** The existing retry does the job.
- **`git gc --prune=now` in the shared clone.** It can break a live `--shared` clone.

## Slices

1. **Daemon retention:** the synchronous backfill, the `pruneRunDirs` fixes, the log lines, and `TestCleanupAttacks`.
2. **`cue clean`:** the endpoints, the dry-run return values, and the CLI. Depends on slice 1.
3. **The branch sweep:** `sweepBranches`, the prune of tracking refs, `branch_keep`, `swept`, and the gate tests. Independent of slices 1 and 2.

## Spikes

### Spike 1: the shared clone and the lease-guarded delete

**Question.** The sweep deletes remote branches and prunes the shared clone's tracking refs while items have live `--shared` clones. (C) Does `fetch --prune` in the shared clone break a live item clone? (D) Does `gc --prune=now`? (E) Does a delete with a lease refuse after a later push? The sweep's safety rests on C and E.

**Status.** Answered for C and E. Not answered for D: the break did not reproduce.

**Script.**

```sh
#!/bin/bash
# Spike 1: shared-clone pruning and lease-guarded branch delete, all local, no network.
set -u
here="$(cd "$(dirname "$0")" && pwd)"
w="$here/work"
rm -rf "$w"
mkdir -p "$w"
cd "$w" || exit 1
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_SYSTEM=/dev/null
g() { git -c user.name=t -c user.email=t@t -c commit.gpgsign=false -c init.defaultBranch=main "$@"; }

g init -q --bare origin.git
g clone -q origin.git seed
cd seed
echo a > a; g add a; g commit -qm base; g push -q origin main
g checkout -qb cue/t-1; echo b > b; g add b; g commit -qm item; g push -q origin cue/t-1
cd "$w"

echo "== A: shared clone (vars.clone) fetches the item branch"
g clone -q --bare origin.git shared.git
g -C shared.git fetch -q origin '+refs/heads/cue/t-1:refs/remotes/origin/cue/t-1'
g -C shared.git for-each-ref --format='%(refname)' refs/remotes

echo "== B: live item clone made with --shared from the shared clone"
g clone -q --shared --no-checkout shared.git item
g -C item checkout -q -B cue/t-1 refs/remotes/origin/cue/t-1 2>/dev/null || g -C item checkout -q -B cue/t-1 origin/cue/t-1
g -C item log --oneline -1

echo "== the branch is deleted on origin (PR merged, head branch deleted)"
g -C seed push -q origin :refs/heads/cue/t-1

echo "== C: fetch --prune in the shared clone"
g -C shared.git fetch -q --prune origin '+refs/heads/*:refs/remotes/origin/*'
g -C shared.git for-each-ref --format='%(refname)' refs/remotes
echo "item clone after fetch --prune:"
g -C item fsck --connectivity-only >/dev/null 2>&1 && echo "item fsck: ok" || echo "item fsck: BROKEN"

echo "== D: gc --prune=now in the shared clone while the item clone lives"
g -C shared.git reflog expire --expire=now --all
g -C shared.git gc -q --prune=now
g -C item fsck --connectivity-only >/dev/null 2>&1 && echo "item fsck: ok" || echo "item fsck: BROKEN"
g -C item log --oneline -1 >/dev/null 2>&1 && echo "item log: ok" || echo "item log: BROKEN"

echo "== E: delete with a lease on the SHA that cue pushed"
cd seed
g checkout -qb cue/t-2 main; echo c > c; g add c; g commit -qm cue; g push -q origin cue/t-2
pushed=$(g rev-parse HEAD)
echo "-- E1: a person pushes after cue"
echo d > d; g add d; g commit -qm person; g push -q origin cue/t-2
g push -q --force-with-lease=refs/heads/cue/t-2:"$pushed" origin :refs/heads/cue/t-2 2>&1 | head -3
g ls-remote origin refs/heads/cue/t-2 | grep -q . && echo "E1 branch: kept" || echo "E1 branch: deleted"
echo "-- E2: nobody pushed after cue"
g checkout -qb cue/t-3 main; echo e > e; g add e; g commit -qm cue; g push -q origin cue/t-3
pushed=$(g rev-parse HEAD)
g push -q --force-with-lease=refs/heads/cue/t-3:"$pushed" origin :refs/heads/cue/t-3 2>&1 | head -3
g ls-remote origin refs/heads/cue/t-3 | grep -q . && echo "E2 branch: kept" || echo "E2 branch: deleted"
cd "$here"
rm -rf "$w"
echo "== done"
```

**Command.** `out/spikes/1/run.sh`, run by its path.

**Output.**

```
warning: You appear to have cloned an empty repository.
== A: shared clone (vars.clone) fetches the item branch
refs/remotes/origin/cue/t-1
== B: live item clone made with --shared from the shared clone
1c31ee2 item
== the branch is deleted on origin (PR merged, head branch deleted)
== C: fetch --prune in the shared clone
refs/remotes/origin/main
item clone after fetch --prune:
item fsck: ok
== D: gc --prune=now in the shared clone while the item clone lives
item fsck: ok
item log: ok
== E: delete with a lease on the SHA that cue pushed
-- E1: a person pushes after cue
 ! [rejected]        (delete) -> cue/t-2 (stale info)
error: failed to push some refs to '<spike work>/origin.git'
E1 branch: kept
-- E2: nobody pushed after cue
E2 branch: deleted
== done
```

**Answer.**

- **C:** the prune removes the stale tracking ref, and the live item clone passes `fsck`. The gate may prune while items run.
- **E:** the lease refuses after a later push, and deletes otherwise. The sweep relies on it.
- **D:** no break in this setup, maybe because the item clone's own refs keep the objects. The documentation warns about it, so the rule against `gc --prune=now` stays. The design adds no `gc`.

## Open questions

1. **Two tiers in a run folder, or a shorter `keep_runs`.** `events.jsonl` is about 90% of a run folder. Deleting it after 7 days would cut the state folder by about 90%. But `cue logs`, the backfill, and maybe CUE-43 read it. *Suggestion:* keep 30 days now, and decide in CUE-43, after it decides whether to store records at run end.
2. **`branch_keep` for closed PRs.** *Suggestion:* 30 days, with the lease and the author check as guards.
3. **The 16 MB in `items`.** Most likely items whose ended hook did not finish, or live items. *Suggestion:* act on what the first `cue clean` lists.
4. **A `cue doctor` check for the repository setting.** Two personas proposed it. *Suggestion:* accept the sweep's hint, because core cue knows no repository.
5. **Which item an old run served.** After `keep_runs`, `PruneEnded` deletes the item rows, and a trigger deletes their `item_runs` rows (`internal/store/store.go:245-248`). `cue show run:x` then has no item list. The operator asks to keep the job, source ID, and item for each run, and to run `PruneEnded` in `TestPruneKeepsShow`. That is a schema change, and today's behavior. *Suggestion:* a follow-up task, or part of CUE-43, which changes the store at run end. The `runs` row keeps the job and the key.
6. **Branches that no gate's pattern matches.** The sweep only lists them. *Suggestion:* a person deletes them once, from the first list.
