# CUE-18 engineering design: keep build PRs mergeable when main moves

## Summary

Findings about today's code:

- `auto-merge` merges a build PR that is green but behind `main`: it reads CI on the head only, with no review rule (`contrib/dev-cue/auto-merge.gate.ts:8-16`, `:268`). So PR #134 and PR #135 broke two tests together.
- `pushLease` cannot see its own earlier push of a merge: it compares `%P`, which has two SHAs for a merge, with the lease (`lib.ts:1184-1185`, Spike 1).
- `cueMadeHead` trusts an author email that any writer can set (`lib.ts:972-977`). The design is no weaker.

The design:

1. The `build` gate merges `main` into a build PR when `main` has new code; a clean merge happens in `check`, with no run.
2. A conflict becomes a `merge` item whose run edits only the conflicted files; `ended` commits as `cue@localhost` and pushes with a lease.
3. At most `MAX_MERGES = 3` conflict runs per PR, then an `ask` item.
4. `auto-merge` holds a build PR that is behind `main`, or that holds an unreviewed resolution.
5. No store state, no Go code, and no protocol change; other PRs keep today's behavior.

## Design

All changes are in `contrib/dev-cue/`, plus tests in `internal/guard/attacks_test.go`.

### `gitMerge`: one helper for every gate merge

Every gate call of `git merge-tree`, `git merge`, and `git commit` goes through `gitMerge` in `lib.ts`. It sets `GIT_CONFIG_GLOBAL=/dev/null`, `GIT_CONFIG_NOSYSTEM=1`, `GIT_ATTR_NOSYSTEM=1`, `core.hooksPath=/dev/null`, `rerere.enabled=false`, and `merge.conflictStyle=merge`. It commits with `--no-verify` and reads paths with `-z`. The gate runs outside the guard, so no user config, hook, merge driver, or filter may change a merge. The built-in `merge=union` stays possible, but only a person can add it, because `.gitattributes` is in `FORBIDDEN`.

`merge-tree --write-tree` needs git 2.38 or later; older git exits 129. On older git, the build gate turns the feature off and `auto-merge` skips rule 6b, each with one log line. Another exit than 0 or 1 is a logged error for that PR.

### The trigger: `mergeState`, called in `check`

`check` already fetches `main` (`build.gate.ts:121`) and lists the open PRs (`:161`). For each PR on `cue/<task>-build` from this repository that is not a draft (the filter at `:174-178`), `mergeState` in `lib.ts` decides:

1. Fetch the branch into the gate's clone (`fetchBranch`, as `:266`).
2. **Head not cue's** (see "A hand-made merge"): do nothing, and log why.
3. Run `merge-tree --write-tree <head> origin/main`. Exit 0 is clean, exit 1 is a conflict (Spike 1).
4. **Up to date**: clean, and `main` changed nothing outside `backlog/` and `docs/specs/` since the merge base: do nothing. CI ignores those paths (`.github/workflows/ci.yml:21-26`).
5. **Workflow files**: the result differs from the head under `.github/workflows/`: an `ask` item, clean or not (Spike 2).
6. **Clean**: read CI with `headChecks` (`lib.ts:850`). Green: a candidate. Red: the existing `fix` item runs first. Running: wait.
7. **Conflict**:
   - Only the PR's task file conflicts: a candidate; the gate resolves the file.
   - A path in `FORBIDDEN` (`lib.ts:20-28`) other than the task file, a path under `.github/`, or a conflict that is not a content conflict: an `ask` item. A content conflict has stages 1, 2, and 3, each a regular file. A rename, delete, symlink, submodule, or binary is not one.
   - Else, while the round is at most `MAX_MERGES`: a `merge` item. Otherwise: an `ask` item.
   - A conflict wins over a red head: CI does not run on a PR that conflicts.

### The clean merge, in `check`

A protocol 2 item cannot reach `done` without a run, so the clean merge writes in `check`, as `auto-merge` does (`auto-merge.gate.ts:3-6`, `docs/design.md:491-496`):

- One clean merge per check, for the lowest PR number.
- **Dry check**: it logs "would merge main into #N" and pushes nothing, as the SDK requires (`.cue/gate.ts:182-184`) and `auto-merge` does (`:287-291`).
- In a shared clone in a folder from `os.tmpdir()`, removed in `finally`, it runs `git merge --no-ff --no-edit <main SHA>` on the head.
- When the task file conflicts, it writes `setStatus(<main's task file>, vars.to ?? "Done")`, as `build.gate.ts:363-366` does.
- It commits as `cue@localhost`, titled `Merge main into cue/<task>-build`, with the head and the `main` SHA that `check` read as parents.
- It pushes with `pushLease` at the head. When the branch moved, it pushes nothing.
- It runs in its own `try`. Another error reports an `ask` for that PR and goes on to the next candidate, at most 3 tries per check, so one PR never blocks others (`docs/design.md:414`).

### The `merge` item

A new kind in the data union (`build.gate.ts:88-107`): `{ ...common, number, head, round, conflicts }`. The `prepared` schema (`:108-115`) gets `main`. The ID is `<task>:merge@<head12>`, and the key is the task ID (`:130`), so a merge, a fix, and a revise of one task never run at once.

**prepare** checks that the branch is still at `head` (as `:264-269`), and records the `main` SHA in `prepared.main` (40 hex characters, checked). It makes `out/wt` at the head and runs `git merge --no-commit <prepared.main>` there, so the markers are in the files. It recomputes the conflict set and the workflow check, and throws when either fails. It writes `conflicts.md` in the item folder, not in `out/wt`, which `ended` commits whole (`:300`): each path (quoted with `quotePath`, `lib.ts:1164`) with its base, ours, and theirs text, framed as data with a nonce, as `revision.md` is (`lib.ts:1543`). It copies the task and the spec.

**The run** edits only the conflicted files, keeps both features' intent, and leaves no marker, as a new section of `skills/build/SKILL.md` says. A test that breaks where the features meet is for the existing `fix` item. The build policy (`build.yaml:73-93`) does not change.

**ended** clones at `head` into the item folder (as `build.gate.ts:345-349`) and runs `git merge --no-commit <prepared.main>`. Then it:
1. compares the run's files with this merge state through `diffTrees` (`lib.ts:94`), so main's files are not run changes;
2. refuses a changed path outside `conflicts`, an added or deleted file, and a result with no change;
3. reads every path in `conflicts`, changed or not, and refuses a line that starts with `<<<<<<<`, `=======`, or `>>>>>>>`;
4. applies `refuse` (`lib.ts:120`); its SECRETS base holds both sides, so a line from either side is not new;
5. repeats the workflow check;
6. writes the task file as the clean merge does, and commits as `cue@localhost`, titled `Resolve conflicts with main for <task>, round <n>`, which finishes the merge with the two pinned parents;
7. pushes with `pushLease` at `head`; when the branch moved, it pushes nothing.

A refusal fails the hook, so the item waits in the inbox, as for a build (`:353`).

### The round limit

`MAX_MERGES = 3`, next to `MAX_FIXES` (`build.gate.ts:42`). `check` counts the PR's `cue@localhost` commits titled `Resolve conflicts with main for <task>, round …`, as it counts fix rounds (`:188-190`). A clean merge uses no round; a forged commit only uses rounds up. After the last round, and for each stop above, `check` reports the `ask` item `<task>:conflict@<head12>` (`:259`), until a new head or `main` merges cleanly.

### A hand-made merge

`requestFrom` answers `hand-push` when a person made the reviewed head (`lib.ts:1015-1017`); only a writer's request still starts a revision (`:1002-1007`). `cueMade(o, sha, clone)` in `lib.ts` replaces the author test. A head counts as cue's when its author is `cue@localhost`, or when all of these hold:
- it has exactly two parents;
- the first parent counts as cue's;
- the second parent is an ancestor of `origin/main`;
- `merge-tree --write-tree` of the parents exits 0, and its tree equals the head's tree. A conflicted merge-tree also writes a tree, with markers, so exit 0 is required.

So GitHub's "Update branch" button, or a person's clean merge, counts as cue's (Spike 1). A hand resolution stays `hand-push`: a person wrote that code, and the PR stays as they left it until cue makes the next head. `requestFrom`, the review gate (`review.gate.ts:372`, clone at `:196`), and `mergeState` all call `cueMade`, so the gates never disagree. The README says this next to "A hand push uses no revision" (`contrib/dev-cue/README.md:246-247`).

### `pushLease`

It gets an optional source commit, and its rerun check compares the remote head's first parent with the lease. `foreignCommits` (`lib.ts:2260-2263`) does not change: only `pushOver` uses it, for a draft, and a draft gets no merge.

### `auto-merge.gate.ts`

Two rules after rule 6 (`auto-merge.gate.ts:268`), for `cue/*-build` only:

- **6b, behind**: read `GET /compare/<head SHA>...<vars.branch>`; its files are main's changes since the merge base. Hold the PR when one is outside `backlog/` and `docs/specs/`.
- **6c, unreviewed resolution**: read the PR's commits. When one is a `cue@localhost` commit titled `Resolve conflicts with main`, hold the PR until a trusted `cue:review pass` marker (`lib.ts:739`) names the current head. A `skipped` marker does not count. A clean merge, fix, or "Update branch" on top does not skip the rule.

Each rule costs one call per PR, within `MERGE_CALLS` (`:43`). A failed read, a full page, or a spent budget holds the PR. `main` can still move between rule 6b and the merge; GitHub's "require branches to be up to date" rule closes that gap, and the README names it.

CI and review need no change: CI runs on each push to a PR (`ci.yml:21-23`), a new head starts at "running" (`lib.ts:855`), and the review job reviews each head where CI passed (`review.gate.ts:3-4`).

## Data and state

No change to the store, the protocol, the cursor, or `build.yaml`. Rounds come from commit titles; `merge` is a kind in the gate's own data union.

## Security

- **The gate pushes merge commits** with `CUE_DEV_TOKEN`, whose scope does not grow. Each push has a lease at a head that `check` or `prepare` read; each commit names both parents by SHA. No `--force`; no push on a dry check.
- **The gate merges content from two PRs** only through `gitMerge`, so no repository code or user config takes part.
- **A run reads text from other PRs**, also unframed in the files that it edits. So the frame of `conflicts.md` is not the control; the refusals in `ended` and rule 6c are. The run keeps its tools and web reach (`build.yaml:58-72`), and holds no secret.
- **A run changes only the conflict set**, never `docs/specs/`, `.github/`, or `backlog/`.
- **A changed `out/wt/.git`** runs nothing: `ended` never runs git there (`build.gate.ts:23-25`), and a retry's prepare removes the folder (`:275`).

Attack inputs for `internal/guard/attacks_test.go`, each refused by the build policy: `git merge origin/main`, `git checkout --theirs README.md`, `git commit -am x`, `git -c core.hooksPath=. status`, `git fetch origin`, `git push origin HEAD`, `git update-ref refs/heads/x HEAD`. The gate's attack inputs are in "Tests", marked (attack).

## Tests

`build.test.ts`, with real git against a local origin, as `lib.test.ts:1085` does:

- Clean merge: one push, two parents, author `cue@localhost`, lease at the head. No push on a second check, a dry check, running CI, or a `main` change only in `docs/specs/`. A red head gets a `fix` first.
- A task-file conflict: resolved with the status from `vars.to`.
- A conflict: a `merge` item; `ended` accepts a correct resolution.
- (attack) `ended` refuses: a file outside the set, an added or deleted file, no change, a marker in an untouched file, a secret in a resolved hunk.
- (attack) An `ask` and no `merge` item: a conflict in `docs/specs/`, `.github/`, or another `backlog/` file; modify/delete; binary; a `.github/workflows/` change.
- (attack) A path with a newline or `..`; main's side telling the model to edit `.github/`; a `.gitattributes` driver or filter; a hooks folder; `core.fsmonitor` in `out/wt/.git/config`; a bad `prepared.main`.
- (attack) The branch moves before a push: no push.
- Round 4: an `ask`, and no run when `main` moves again.
- A push error: an `ask` for that PR; the next candidate merges; other tasks' items still come.
- Git that exits 129: the feature is off.
- A `pushLease` rerun after a merge push: `done-before`.
- A draft, a fork PR, and a triage, council, or spec PR: nothing.

`lib.test.ts`: `mergeState`, the conflict parser, the outside-set refusal, `cueMade`. (attack) Not cue's: a hand resolution, committed markers, a third parent, a second parent not on `main`, a merge-driver tree.

`review.test.ts`: both gates agree on a clean hand merge.

`auto-merge.test.ts`: 6b holds a PR behind on code, passes one behind only on specs, holds on a failed read, and skips spec PRs. 6c holds a resolution, also under a later merge, fix, or "Update branch", until a `pass` marker names the head; `skipped` does not count.

`skills.test.ts`: the build skill names the `merge` item.

## Rollout

- **CI**: `test/ci.sh:25` runs the gate tests with real git, on Linux in Actions and on a Mac by hand. The release archives (`test/release-build.sh:33`) do not change.
- **Upgrade**: `install.sh` copies every gate but only the skills of the jobs that it names (`install.sh:21-48`). The release notes say: run `contrib/dev-cue/install.sh build auto-merge`; the feature needs git 2.38 or later; the build job now merges `main` into its PRs; `auto-merge` holds build PRs behind `main` on code.
- **Effect**: one CI run and one review run per merge.
- **Docs in the same PR**: `README.md`; `docs/design.md:491` (a write in `check`, none on a dry check) and `:1536-1537` (round counting); the `build.gate.ts` header and `answer()` (`:61-71`); `contrib/dev-cue/README.md:101-102`, `:244-247`; `skills/build/SKILL.md`.

## Alternatives

- **Rebase**: needs `--force`, and rewrites the SHAs that leases, markers, and revision items name.
- **GitHub's `update-branch` API**: GitHub authors the commit, so review-job revisions stop, which is the bug in this task. `cueMade` still accepts its clean result.
- **Merge on every push to `main`**: CI and review on every open PR, also red or running ones.
- **GitHub's `mergeable` field**: it can be `null` while GitHub computes it.
- **Triage, council, and spec PRs too**: they change only `FORBIDDEN` paths, which no run may resolve, and CI skips them (`ci.yml:23`).

## Slices

1. **The clean merge**: `gitMerge`, the version test, `mergeState` without `merge` items, the clean merge, the workflow `ask`, `pushLease`, `cueMade`, rule 6b, the docs.
2. **The conflict run and its limit**: the `merge` item, `MAX_MERGES`, the `conflict` ask, rule 6c, the skill, the guard attacks.

## Spikes

### Spike 1: local git facts

**Question.** How does `merge-tree --write-tree` report a conflict? What does `%P` print for a merge? Does a porcelain merge give the merge-tree tree? The trigger, `pushLease`, and `cueMade` depend on these.

**Status.** Answered.

**Script.**

```sh
#!/bin/sh
# Spike 1: local git facts for CUE-18.
set -u
here=$(cd "$(dirname "$0")" && pwd)
log="$here/log"
exec >"$log" 2>&1
work="$here/work"
rm -rf "$work"
mkdir -p "$work"
cd "$work" || exit 1
export GIT_CONFIG_GLOBAL=/dev/null
export GIT_CONFIG_NOSYSTEM=1
g() { git -c user.name=cue -c user.email=cue@localhost -c commit.gpgsign=false -c core.hooksPath=/dev/null "$@"; }
echo "== git version"
git version
g init -q -b main repo
cd repo || exit 1
printf 'a\nb\nc\n' > f.txt
printf 'one\n' > g.txt
g add -A && g commit -q -m base
g checkout -q -b pr
printf 'a\nPR\nc\n' > f.txt
g commit -q -am "pr change"
pr=$(git rev-parse HEAD)
g checkout -q main
printf 'two\n' > g.txt
g commit -q -am "main clean change"
mainclean=$(git rev-parse HEAD)
echo "== Q1a: clean merge-tree"
git merge-tree --write-tree "$pr" "$mainclean"
echo "exit=$?"
printf 'a\nMAIN\nc\n' > f.txt
g commit -q -am "main conflicting change"
mainconf=$(git rev-parse HEAD)
echo "== Q1b: conflicting merge-tree --name-only"
git merge-tree --write-tree --name-only "$pr" "$mainconf"
echo "exit=$?"
echo "== Q1c: is-ancestor (is pr behind main?)"
git merge-base --is-ancestor "$mainconf" "$pr"
echo "is-ancestor exit=$? (1 means behind)"
echo "== Q2/Q3: commit-tree from the clean merge-tree result"
tree=$(git merge-tree --write-tree "$pr" "$mainclean" | head -n 1)
m=$(g commit-tree "$tree" -p "$pr" -p "$mainclean" -m "Merge main into cue/x-build")
echo "%P of the merge commit:"
git log -1 --format=%P "$m"
echo "first parent:"
git rev-parse "$m^1"
echo "pr head (lease):"
echo "$pr"
echo "== Q3: tree of a porcelain merge of the same pair"
g checkout -q -b hand "$pr"
g merge -q --no-edit "$mainclean"
echo "porcelain tree: $(git rev-parse HEAD^{tree})"
echo "merge-tree tree: $tree"
if [ "$(git rev-parse HEAD^{tree})" = "$tree" ]; then echo "trees equal"; else echo "trees differ"; fi
cd "$here" && rm -rf "$work"
echo "== done"
```

**Command.** `out/spikes/1/run.sh` in the item folder.

**Output.**

```
== git version
git version 2.50.1 (Apple Git-155)
== Q1a: clean merge-tree
f6c6a54b5fa20fe3ee8bc76efb78f9f816e5da4c
exit=0
== Q1b: conflicting merge-tree --name-only
fd6c49c71e67b3168fb73e291753efe2e8ca80bc
f.txt

Auto-merging f.txt
CONFLICT (content): Merge conflict in f.txt
exit=1
== Q1c: is-ancestor (is pr behind main?)
is-ancestor exit=1 (1 means behind)
== Q2/Q3: commit-tree from the clean merge-tree result
%P of the merge commit:
3d677dbdf7fa0ae7e13ba2d0217a406496b9d5a1 dd636b0aa09067d7c62425206ebe3b9fc8e33709
first parent:
3d677dbdf7fa0ae7e13ba2d0217a406496b9d5a1
pr head (lease):
3d677dbdf7fa0ae7e13ba2d0217a406496b9d5a1
== Q3: tree of a porcelain merge of the same pair
porcelain tree: f6c6a54b5fa20fe3ee8bc76efb78f9f816e5da4c
merge-tree tree: f6c6a54b5fa20fe3ee8bc76efb78f9f816e5da4c
trees equal
== done
```

**Answer.**

- `merge-tree --write-tree` needs no worktree, exits 0 or 1, and names each conflict with its kind. The trigger uses local git.
- `%P` of a merge is two SHAs, so `pushLease` compares the first parent.
- The trees are equal, so `cueMade` can reproduce a clean hand merge.
- macOS only; the tests cover Linux git in CI.

### Spike 2: a merge that brings in workflow changes

**Question.** Does GitHub refuse an App-token push of a merge that brings in `.github/workflows/` changes? The token has no Workflows permission (`docs/design.md:1527-1531`).

**Status.** Needs a person: the network, a throwaway repository with the App, push access, and the token.

**Script.**

```sh
#!/bin/sh
# Spike 2. Needs: a throwaway repository TEST_REPO (owner/name) with the cue App
# installed with the same permissions as for cue, a person's push access to it, and
# the App token in CUE_DEV_TOKEN. Run it in an empty folder.
set -eu
: "${TEST_REPO:?set TEST_REPO=owner/name}"
: "${CUE_DEV_TOKEN:?set CUE_DEV_TOKEN to the App token}"
git clone -q "https://github.com/$TEST_REPO.git" r
cd r
git checkout -q -b cue/spike-build
echo "pr" > pr.txt
git add pr.txt
git commit -q -m "pr change"
git push -q origin cue/spike-build
git checkout -q main
mkdir -p .github/workflows
printf 'on: workflow_dispatch\njobs:\n  x:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo spike\n' > .github/workflows/spike.yml
git add .github/workflows/spike.yml
git commit -q -m "main changes a workflow"
git push -q origin main
git checkout -q cue/spike-build
git merge -q --no-edit main
echo "== push of the merge with the App token"
# The token goes in the environment, never in argv.
GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=http.extraHeader \
  GIT_CONFIG_VALUE_0="Authorization: Basic $(printf 'x-access-token:%s' "$CUE_DEV_TOKEN" | base64 | tr -d '\n')" \
  git push origin cue/spike-build && echo "push accepted" || echo "push refused"
```

**Command.** Not run: the run has no network and no token.

**Output.** None.

**Answer.** Not answered; until then, a workflow change gives an `ask`. Refused: keep the design. Accepted: drop the workflow check (trigger step 5, ended step 5); a conflict under `.github/` still gives an `ask`.

## Open questions

1. **Spike 2.** A person runs it and gives the output in a revision comment. Suggestion: keep the `ask` until then.
2. **One clean merge per check.** It bounds cost, but build PRs catch up one at a time. Suggestion: keep one; raise it if PRs wait too long.
3. **`MAX_MERGES` of 3**, as `MAX_FIXES`. `build.yaml` sets `max_revisions: 2` for cost. Suggestion: 3, per PR over its whole life.
4. **A failed push makes an `ask`**, also for a network error. Suggestion: accept this; a quiet retry would hide a branch protection rule.
