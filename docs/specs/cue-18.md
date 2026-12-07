# CUE-18: Keep build PRs mergeable when main moves

This spec is slice 1 of 2. It covers the clean merge: the `build` gate merges `main` into a
build PR with no run, and `auto-merge` holds a PR that is behind `main`. Slice 2 adds the run
that resolves conflicts. The design is in `docs/specs/cue-18/engineering.md`; this spec
follows it.

## Problem

A build PR falls behind `main` when another PR merges first. Nothing in cue brings `main`
into the branch:

- The `build` gate reacts to failed CI and to review requests only (`contrib/dev-cue/build.gate.ts:117`).
- A revision cannot do it. A run has no network and no git write, and `ended` commits the
  run's files on the old head (`build.gate.ts:323`).
- `auto-merge` merges a PR that is green on its own head and never looks at `main`
  (`contrib/dev-cue/auto-merge.gate.ts:370-377`).

On 2026-11-08, PR #134 (CUE-16) and PR #135 (CUE-15) were each green. After #135 merged, a
person merged `main` into #134 by hand. That commit was not cue's, so the review job stopped
starting revisions on #134 (`requestFrom` answers `hand-push`, `lib.ts:1045-1047`). Two tests
also broke where the two features met.

## Goal

When this slice is done:

1. An open build PR that is behind `main` on code gets a merge commit from the `build` gate,
   with no run. The commit is by `cue@localhost` and has two parents: the old head and the
   `main` commit that `check` read.
2. CI runs on the new head, and the review job reviews it, with no change to either job.
3. `auto-merge` holds a build PR that is behind `main` on code, until the gate has merged `main`.
4. A merge that a person makes, or GitHub's "Update branch" button, counts as cue's when it
   is a clean merge of `main`. Revisions keep working on that PR.
5. A merge that cannot be clean, or that brings in `.github/workflows/` changes, gives an
   `ask` item in the inbox. Nothing is pushed.

## Not in scope

- The conflict run, `MAX_MERGES`, the `merge` item kind, and `auto-merge` rule 6c. Slice 2
  has them. In this slice a conflict gives the `ask` item and nothing else.
- Triage, council, and spec PRs. They change only `backlog/` and `docs/specs/`, which no run
  may resolve, and CI skips them (`.github/workflows/ci.yml:23`).
- Draft PRs and PRs from a fork.
- Go code, the store, the protocol, the cursor, and `build.yaml`.
- A rebase. It needs `--force` and rewrites the SHAs that leases, markers, and items name.

## Design

All changes are in `contrib/dev-cue/`. Tests are in the same folder.

### `gitMerge` in `lib.ts`

One helper runs every merge command of the gate: `git merge-tree`, `git merge`, and
`git commit`. It sets these, because a gate runs outside the guard:

- environment: `GIT_CONFIG_GLOBAL=/dev/null`, `GIT_CONFIG_NOSYSTEM=1`, `GIT_ATTR_NOSYSTEM=1`;
- options: `-c core.hooksPath=/dev/null`, `-c rerere.enabled=false`, `-c merge.conflictStyle=merge`;
- `--no-verify` on a commit, and `-z` when it reads paths.

No user config, hook, merge driver, or filter takes part in a merge. `.gitattributes` is in
`FORBIDDEN` (`lib.ts:25`), so a run cannot add a driver.

`git merge-tree --write-tree` needs git 2.38 or later; an older git exits 129 (Spike 1 ran
on 2.50.1). The helper `mergeSupported(sh)` reads `git version`. When git is older, the
`build` gate turns the feature off and `auto-merge` skips rule 6b, each with one log line.
Any exit code other than 0 or 1 from `merge-tree` is a logged error for that PR, and the
check goes on to the next PR.

### `mergeState` in `lib.ts`, called from `check`

`check` already fetches `main` (`build.gate.ts:121`) and lists the open PRs (`:161`). In the
loop over PRs on `cue/<task>-build` from this repository that are not drafts
(`:174-178`), `mergeState` decides what to do:

1. Fetch the branch into the gate's clone with `fetchBranch` (`lib.ts:343`).
2. **Head not cue's**: when `cueMade` (below) answers no, do nothing and log why.
3. Run `merge-tree --write-tree <head> origin/main`. Exit 0 is clean. Exit 1 is a conflict.
4. **Up to date**: clean, and `main` changed nothing outside `backlog/` and `docs/specs/`
   since the merge base. Do nothing. CI ignores those paths, so a merge would only add noise.
5. **Workflow files**: the merge result differs from the head under `.github/workflows/`.
   Report an `ask` item, whether the merge is clean or not (Spike 2 is open).
6. **Clean**: read CI with `headChecks` (`lib.ts:880`). Green makes the PR a candidate. Red
   leaves the existing `fix` item to run first. Running waits.
7. **Conflict**: when only the PR's task file conflicts, the PR is a candidate, and the gate
   resolves the file as in "The clean merge". Any other conflict gives an `ask` item.
   A conflict wins over a red head, because CI does not run on a PR that conflicts.

### The clean merge, in `check`

A protocol 2 item cannot reach `done` without a run, so the merge happens in `check`, as
`auto-merge` does (`auto-merge.gate.ts:3-6`, `docs/design.md:445-446`):

- One clean merge per check, for the PR with the lowest number.
- **Dry check** (`cue check`): log "would merge main into #N" and push nothing, as
  `auto-merge` does (`auto-merge.gate.ts:399`).
- Make a shared clone in a folder under `os.tmpdir()`. Remove it in `finally`. Run
  `git merge --no-ff --no-edit <main SHA>` on the head.
- When the task file conflicts, write `setStatus(<main's task file>, vars.to ?? "Done")`
  (`lib.ts:248`), as `build.gate.ts:363-366` does for a build.
- Commit as `cue@localhost`, titled `Merge main into cue/<task>-build`. The parents are the
  head and the `main` SHA that `check` read.
- Push with `pushLease` at the head. When the branch moved, push nothing.
- The merge runs in its own `try`. Another error reports an `ask` for that PR and goes on to
  the next candidate, at most 3 tries per check. One PR never blocks the others
  (`docs/design.md:414`).

### The `ask` item for a merge

The `ask` data (`build.gate.ts:97-101`) gets an optional `cause`: `"ci"` (the default, as
today) or `"merge"`. A merge ask has the ID `<task>:conflict@<head12>`. It stays until the
head changes or a clean merge happens. `skills/build/SKILL.md:64-66` gets a second question
for `cause: "merge"`: `Main cannot be merged into <data.url> by cue: <why>. Merge it by hand or close the PR, then answer done.` The reason is one of "a conflict", "a change under .github/workflows/", or "the merge failed".

### `cueMade` in `lib.ts`

`cueMade(o, sha, clone)` replaces the author test of `cueMadeHead` (`lib.ts:1002-1007`).
`cueMadeHead` trusts an author email that any writer can set, and the new rule is no weaker.
A head counts as cue's when its author is `cue@localhost`, or when all of these hold:

- it has exactly two parents;
- the first parent counts as cue's, checked the same way;
- the second parent is an ancestor of `origin/main`;
- `merge-tree --write-tree` of the two parents exits 0, and its tree equals the head's tree.
  A conflicted `merge-tree` also writes a tree, with markers, so exit 0 is required.

So GitHub's "Update branch" button and a person's clean merge count as cue's (Spike 1: the
trees are equal). A hand resolution stays `hand-push`: a person wrote that code, and the PR
stays as they left it until cue makes the next head.

Callers: `requestFrom` (`lib.ts:1045`), the review gate (`review.gate.ts:358`, clone from
`vars.clone` at `:196`), and `mergeState`. They all call `cueMade`, so the gates never
disagree. A failed read stays "error".

### `pushLease`

`pushLease` (`lib.ts:1203`) compares the lease with `%P` of the remote head (`:1215`). A merge
has two parents, so a rerun after a merge push would answer `moved`. It gets an optional
`merge: true`. With it, the rerun check compares the first parent only. `foreignCommits`
(`lib.ts:2260`) does not change: only `pushOver` uses it, for a draft, and a draft gets no merge.

### `auto-merge.gate.ts`

Rule 6b, after rule 6 (`:370-374`), for `cue/*-build` branches only:

- **6b, behind**: read `GET /compare/<head SHA>...<vars.branch>`. Its files are the changes of
  `main` since the merge base. Hold the PR when any file is outside `backlog/` and `docs/specs/`.
- A failed read, a full page, or a spent call budget (`MERGE_CALLS`, `:47`) holds the PR.
- It costs one call per PR.

`main` can still move between rule 6b and the merge. GitHub's "require branches to be up to
date" setting closes that gap, and the README names it.

CI and review need no change. CI runs on each push to a PR (`ci.yml:21-23`). A new head starts
at "running" (`headChecks`). The review job reviews each head where CI passed (`review.gate.ts:3-4`).

### Docs

- `README.md`: one paragraph on the build job keeping its PRs current, and the git 2.38 need.
- `docs/design.md`: at `:445-446`, the `build` gate writes in `check`, and not on a dry check;
  at `:1612-1613`, a clean merge uses no fix round and no revision.
- `contrib/dev-cue/README.md`: the item table at `:102-103` gets the `conflict` ask; `:245-248`
  says that a clean hand merge counts as cue's; the auto-merge rules get 6b.
- The header of `build.gate.ts` and `answer()` (`:61-71`) say that the job merges `main`.
- Release note text: run `contrib/dev-cue/install.sh build auto-merge`.

## Security

- The gate pushes merge commits with `CUE_DEV_TOKEN`. The token scope does not grow. Each push
  has a lease at a head that `check` read, and each commit names both parents by SHA. No
  `--force`. No push on a dry check.
- The gate merges content only through `gitMerge`, so no repository code or user config takes part.
- A run changes no file in this slice. The guard, the policy, and `build.yaml` do not change, so
  `internal/guard/attacks_test.go` gets no new input in this slice. Slice 2 adds them.
- `cueMade` widens what counts as cue's head, but only to a clean merge of `main` that is
  byte-equal to what the gate would make. A person with write access can already start a
  revision by setting an author email, so no new power is given.
- A token without the Workflows permission may be refused for a merge that brings in
  `.github/workflows/` changes (Spike 2, not run). Until a person runs it, such a merge gives an `ask`.

## Tests

`build.test.ts`, with real git against a local origin, as `lib.test.ts:1085` does:

- Clean merge: one push, two parents, author `cue@localhost`, lease at the head.
- No push on a second check, on a dry check, while CI runs, or when `main` changed only `docs/specs/`.
- A red head gets its `fix` item first.
- A task-file conflict: resolved with the status from `vars.to`.
- A conflict in another file: an `ask` item with `cause: "merge"`, no push.
- A `.github/workflows/` change from `main`: an `ask` item, no push.
- A push error: an `ask` for that PR, and the next candidate still merges.
- The branch moves before the push: no push.
- Git that exits 129: the feature is off and `check` still returns its other items.
- A draft, a fork PR, and a triage, council, or spec PR: nothing.
- A `pushLease` rerun after a merge push: `done-before`.

`lib.test.ts`: `mergeState`, `gitMerge` (a hostile `core.hooksPath`, `.gitattributes` driver, and
global config change nothing), and `cueMade`. Not cue's: a hand resolution, committed markers, a
third parent, a second parent not on `main`, a merge-driver tree.

`review.test.ts`: the review gate and `requestFrom` agree on a clean hand merge.

`auto-merge.test.ts`: rule 6b holds a PR behind on code, passes one behind only on `docs/specs/`,
holds on a failed read, and skips PRs that are not build PRs.

`skills.test.ts`: the build skill names the `cause: "merge"` ask.

## Open questions

1. **Spike 2** (does GitHub refuse an App-token push of a merge that carries workflow changes?)
   needs a person. Run the script in the engineering document and give the output in a revision
   comment. Suggestion: keep the `ask` until then.
2. **One clean merge per check** bounds the cost, but build PRs then catch up one at a time.
   Suggestion: keep one; raise it if PRs wait too long.
3. **A failed push gives an `ask`**, also for a network error. Suggestion: accept this; a quiet
   retry would hide a branch protection rule.
