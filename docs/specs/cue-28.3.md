# CUE-28.3: CUE-28 slice 3: Merge of main into a PR in the kit

## Decision page
This is slice 3 of 3 of CUE-28. Slices 1 and 2 are on main: `internal/gate/kit/github.ts` holds the git and GitHub base (KIT 10). This slice moves the merge of `main` into a PR (`contrib/dev-cue/lib.ts`, section "merges of main", lines 1024-1315) into the same file. Another set of jobs can then keep a PR branch current without a copy of this code. No job changes what it does.

Each merge function that knows dev-cue splits in two. The generic part goes to the kit and takes hooks. The dev-cue part stays in `lib.ts` as a wrapper with today's signature, so `build.gate.ts` and `review.gate.ts` do not change.

Decisions, each with a suggestion:
1. **Raise the kit by one, from the version on main when the build starts.** CUE-29 also raises it, so this task waits for CUE-29 (`dependencies`), and the two cannot take the same number. `lib.ts` will import names that the older `github.ts` lacks, so a machine with the older kit fails with a SyntaxError. Suggestion: yes. `kitHint` (slice 2) already tells the user to run `cue gate init` for this error.
2. **`pushLease` stays in `lib.ts`.** It names `cue@localhost` and serves the revision code too (`lib.ts:2048`). The kit `mergeMain` takes a `push` hook instead. Suggestion: yes.
3. **`cueMade` splits at the GitHub call.** `cueMadeHead` (GitHub API) stays. The git walk over merge commits moves to the kit as `ownCommit`. Suggestion: yes.
4. **Dev-cue tests import the fixture by a relative path** (`../../internal/gate/kit/testdata/origin-fake.ts`). A build may not add a symlink. Suggestion: yes; a person adds a symlink later if the path hurts.
5. **The kit `mergeMain` keeps the error text "the task file ... is not on ...".** The build tests may match it. Suggestion: keep it, and rename it in a later change.

Not in scope:
- `pushLease`, `commitRevision`, `conflictInput`, `headChecks`, `cueMadeHead`, `FORBIDDEN`, `DOC_PATHS`, and `setStatus`. They stay in `lib.ts`.
- A new `author` option for merge commits. Merges keep `CUE_IDENTITY`.
- A change to the merge rules of `docs/specs/cue-18.md`, to a job file, to the policy, or to a secret name.
- The task text says `review.test.ts` imports `merge-fake.ts`. It does not. Only `lib.test.ts` and `build.test.ts` do.

What the guard still refuses: no change. Gate code runs outside the guard. `MERGE_ENV` and `MERGE_OPTS` stay byte for byte and keep hooks, rerere, global config, and fsmonitor off. The run's own `git merge` stays refused (`internal/guard/attacks_test.go:582`).

## Build appendix
### Problem
`lib.ts` still holds about 290 lines of merge code (`lib.ts:1024-1315`). It decides whether a PR needs `main`, finds the conflicts, merges in a throw-away clone, and pushes. Only a small part is dev-cue's: the task file, the App's author check, the CI check, the forbidden paths, and `pushLease`. Another set of jobs that keeps PRs current copies the rest, and loses what it paid for: the isolated git environment, the checks that a merge has exactly the two expected parents, and the refusal of a change under `.github/workflows/`.

The base for this work is main after slices 1 and 2. Line numbers below are for `contrib/dev-cue/lib.ts` and `lib.test.ts` at that base. They differ from the numbers in the task text.

### Goal
When this slice is done:
1. `github.ts` exports the merge code listed in Design. `lib.ts` imports it, re-exports every name that gates and tests import today, and keeps only the wrappers and the dev-cue code.
2. `merge-fake.ts` no longer exists. Its content is in `internal/gate/kit/testdata/origin-fake.ts`.
3. The merge tests that need no dev-cue code run in `internal/gate/kit/testdata/github.test.ts`.
4. `kit.Version` is 11.
5. The dev-cue tests, the kit tests, and the Go tests pass. A build PR gets the same verdicts, the same merge commit, and the same error text as before.

### Design
#### What moves, and what splits
| Name | `lib.ts` lines | Result |
|---|---|---|
| `MERGE_ENV`, `MERGE_OPTS`, `TREE_RE` | 1027-1030 | Move as they are. Not exported. |
| `gitMerge`, `mergeSupported` | 1038-1048 | Move as they are. |
| `Stage`, `MAX_CONFLICT_FILES`, `parseStages`, `MergeTree`, `mergeTree` | 1051-1084 | Move as they are. `mergeTree` uses the kit's `SHA40_RE`. |
| `Conflict`, `mergeConflicts` | 1087-1113 | Move. The size limit `LIMITS.file` becomes a fourth parameter `maxBytes = 1 << 20`. |
| `ConflictPlan`, `planConflicts` | 1116-1136 | Split. See below. |
| `stateConflicts` | 1143-1155 | Split. See below. |
| `workflowChanges` | 1158-1162 | Move as it is. |
| `Answer` | 699 | Move; `lib.ts` re-exports the type. |
| `cueMade` | 1173-1207 | Split. See below. |
| `MergeVerdict`, `MergeWhy`, `mainChanges` | 1210-1229 | Move as they are. |
| `mergeState` | 1237-1269 | Split. See below. |
| `mergeMain` | 1278-1315 | Split. See below. |

`lib.ts` keeps `LIMITS`, `FORBIDDEN`, `DOC_PATHS`, `pushLease`, `setStatus`, `cueMadeHead`, and `headChecks`. A new test asserts that the default `maxBytes` of the kit equals `LIMITS.file`, so the two cannot drift.

#### `planConflicts` and `stateConflicts`
The kit versions take the PR's own file and one hook:
```ts
planConflicts(cs: Conflict[], own: string, o: { refuse?: (path: string) => boolean } = {}): ConflictPlan
stateConflicts(sh: Sh, c: string, own: string, o: { refuse?: (path: string) => boolean } = {}): Promise<{ paths: string[]; taskFile: boolean; stages: Map<string, Stage[]> }>
```
The order of the decision stays: no conflict is an ask; only `own` conflicting is "task"; more than `MAX_CONFLICT_FILES` is an ask; then each other path must be a content conflict, pass `safePath`, not start with `.github/`, and pass `refuse`. The kit keeps `safePath` and the `.github/` rule in code, so a caller cannot switch them off. `lib.ts` keeps `planConflicts(cs, taskPath)` and `stateConflicts(sh, c, taskPath)`. Each one passes `refuse: p => FORBIDDEN.some(f => f.re.test(p))`. The field name `taskFile` stays, because `build.gate.ts:428` reads it.

#### `ownCommit` and `cueMade`
The kit function holds lines 1176-1206 of `cueMade`:
```ts
ownCommit(o: { sh: Sh; clone: string; env: Record<string, string>; base: string; sha: string; author?: string }): Promise<Answer>
```
It fetches `sha` when the clone lacks it (with `HELPER` when `env.CUE_DEV_TOKEN` is set), runs `fetchBranch` for `base`, and walks up to 64 first parents. A commit passes when its author email is `author` (default `CUE_EMAIL`, checked with `checkAuthor`). It also passes when it is a clean merge of `origin/<base>` as the existing comment describes. A failed read is `"error"`.

`lib.ts` keeps `cueMade(o, sha, clone?)`. It calls `cueMadeHead`. When the answer is `"no"` and `o.git` is set, it calls `ownCommit({ sh, clone: clone ?? o.git.clone, env: o.env, base: o.git.branch, sha })`. The GitHub read stays in `lib.ts`.

#### `mergeState`
```ts
mergeState(o: {
  sh: Sh; env: Record<string, string>; clone: string; branch: string; head: string; main: string; taskPath: string;
  docPaths?: readonly string[];                    // default []; main changes only here: "up to date"
  refuse?: (path: string) => boolean;              // passed to planConflicts
  own: (head: string) => Promise<Answer>;          // whether cue made the head
  ci: (head: string) => Promise<string>;           // "green", or another state
}): Promise<MergeVerdict>
```
The body stays as it is. The order of the checks stays, because each one gates the next and the GitHub reads must come late: head and main are commits; fetch; the branch has not moved; `mergeTree`; `mainChanges`; the docs-only rule; `own` (error and no keep their messages); the `.github/workflows/` ask; the conflict plan; then `ci`, which runs only for a clean merge. `lib.ts` keeps `mergeState({ ctx, sh, env, vars, branch, head, main, taskPath })` and builds `own` from `cueMade(ctx, head)`, `ci` from `(await headChecks(ctx, head)).state`, `docPaths` from `DOC_PATHS`, and `refuse` from `FORBIDDEN`.

#### `mergeMain`
```ts
mergeMain<P>(o: {
  sh: Sh; clone: string; base: string; branch: string; head: string; main: string;
  ownFile?: { path: string; edit: (mainText: string) => string };   // when only this path conflicts, take main's text through edit
  push: (c: string, title: string) => Promise<P>;                   // runs in the new clone, after the checks
}): Promise<P & { title: string }>
```
The body of lines 1283-1314 stays: both sides are commits; `Merge <base> into <branch>` is the title; a clone with `--shared --no-checkout` in a new `os.tmpdir()` folder that `finally` removes; `checkout --detach` at `head`; `merge --no-ff --no-edit --no-verify` with `CUE_IDENTITY`. On exit 1 it accepts only the case where `ownFile.path` is the single unmerged path, writes `edit(main's text)`, adds, and commits. It then checks that the commit has exactly the parents `head` and `main`, and calls `push`. It never pushes by itself.

`lib.ts` keeps `mergeMain({ sh, env, vars, branch, head, main, taskPath })`. It passes `clone: vars.clone`, `base: vars.branch`, `ownFile` from `taskPath` (when it is not empty) with `edit: t => setStatus(t, vars.to ?? "Done")`, and `push: (c, title) => pushLease({ sh, c, vars, env, branch, lease: head, title, merge: true })`. The result type stays `{ status, sha, title }`.

#### The fixture
`merge-fake.ts` moves into `internal/gate/kit/testdata/origin-fake.ts` with `BRANCH`, `TASK_PATH`, `taskText`, `BASE_FILES`, `Files`, `mergeRepo`, `MergeRepo`, and `realSh`. The file exports its `git` helper (`origin-fake.ts:9` keeps it private today). The header comment names both fixtures. `lib.test.ts:22` and `build.test.ts:14` import from `../../internal/gate/kit/testdata/origin-fake.ts`. `contrib/dev-cue/README.md:86` drops the `merge-fake.ts` row. `origin-fake.ts` imports `./.cue/gate.ts`, which resolves through the existing symlink in `testdata/.cue`.

#### The kit version
`kit.Version` goes up by one from the version on main when the build starts (11 if CUE-29 has not raised it, 12 after CUE-29), for the reason of slice 2. Changes: `kit.go` (`Version`), `gate.ts` (`KIT` and the header line `// cue gate kit N,`), the header of `github.ts`, `kit_test.go`, `AGENTS.md:72`, and `docs/design.md` lines 418 and 454 (kit 10 becomes kit 11, and the list of exports in the kit paragraph gains the merge code). `kitHint` already covers `does not provide an export named`. `MinVersion` stays 4.

### Security
No change to the guard, the policy, or a secret name. The code moves, and it runs git on content that a PR author controls. These rules stay, and each has a kit test:
- Every merge command goes through `gitMerge`, with `MERGE_ENV` and `MERGE_OPTS`. No user or system config, hook, merge driver, fsmonitor, or rerere takes part.
- `mergeTree`, `mainChanges`, and `mergeMain` refuse a side that is not 40 hex digits before any git command.
- A change under `.github/workflows/` is an ask, for a clean or a conflicted merge.
- A conflict path that is unsafe, under `.github/`, or refused by `refuse` is an ask. `safePath` and the `.github/` rule cannot be switched off.
- `mergeMain` pushes only a commit with exactly the parents `head` and `main`, and only through the `push` hook of the caller.
- `ownCommit` checks `author` with `checkAuthor` (slice 2) before any git command.

Attack inputs for the kit tests: a hostile global config with `core.hooksPath`, `commit.gpgsign=true`, and a merge driver; hooks in the clone; a `.gitattributes` with `merge=evil`; the sides `--output=x` and `origin/main`; a workflow file changed on `main`; conflict paths `../x`, `/etc/x`, `a//b`, `a/./b`, a path with a control character, and `.github/x`; a clean merge with a third parent, a second parent off `main`, and a changed tree; the `author` values of slice 2.

No new entry for `internal/guard/attacks_test.go`. The guard sees the commands of a run. Gate code runs outside it, and the commands of a run do not change.

### Tests
Each moved test keeps its assertions. Find a test by its name.

**`internal/gate/kit/testdata/github.test.ts`** (`node --test`), moved from `lib.test.ts` (lines 1574-1866) and run on `mergeRepo()`:
- `mergeSupported reads the git version`, `mergeTree reports a clean merge ...`, `parseStages ...`, `mergeConflicts: only text on all three sides ...`.
- `gitMerge ignores hostile global config, hooks, and merge drivers`. It calls the kit `mergeMain` with a `push` hook that runs a real `git push` with a lease.
- `planConflicts decides in order ...`, now with `own` and `refuse`. New: `refuse` refuses a path; `.github/x` and the unsafe paths above are asks with no `refuse`; the default `refuse` refuses nothing else.
- `stateConflicts`: the three throws and the success case, in a merge in progress.
- `ownCommit`: the cases of the `cueMade` tests that read git: a clean merge of main is own; a hand resolution, markers, a third parent, a side branch, and a changed tree are not; an unknown commit is `"no"`; a failed fetch is `"error"`; `author` changes the answer.
- `mergeState` with stub `own` and `ci`: every verdict of the `mergeState` tests (clean and green, red and running, docs only, up to date, task-file conflict, resolve, each ask, workflow change, moved head, `own` that answers `"no"` and `"error"`). New: `ci` is not called for a conflict, and `own` is not called before the docs check.
- `mergeMain` with a stub `push`: the merge commit has the parents `head` and `main`; `ownFile` takes main's text through `edit`; another conflict, a moved branch, and a bad commit push nothing and remove the clone; the title is `Merge <base> into <branch>`.
- `lib default maxBytes`: the default of `mergeConflicts` is 1 MiB.

**`contrib/dev-cue/lib.test.ts`**: remove the moved tests and the helpers that only they use. Keep, with the GitHub fake:
- `cueMade`: the author is enough and no git runs; no git context; a failed GitHub read. Add one case that a merge of main passes through `ownCommit`.
- `mergeState` (one test per verdict of the wrapper): `own` comes from the GitHub author, `ci` comes from check runs (red and running wait), `DOC_PATHS` gives "up to date", and `FORBIDDEN` makes a path an ask.
- `mergeMain` (the wrapper): the push has a lease at the head, `done-before` and `moved` come from `pushLease`, and `vars.to` sets the task status.
- `planConflicts` and `stateConflicts` (wrappers): `FORBIDDEN` paths are asks.
- `conflictInput` and `pushLease`: unchanged.
- `lib.ts still exports the names that moved to the kit` (line 1538): add the merge names that `lib.ts` re-exports unchanged.

**`contrib/dev-cue/build.test.ts`**: change the import at line 14 only. Its merge tests (from line 1165) must pass unchanged. `review.test.ts` must pass unchanged.

**Go tests:** `internal/gate/kit/kit_test.go` (`Version` is 11 and the header says `kit 11`); `internal/gate/node_test.go:66,136`, `internal/cli/gatecmd_test.go`, and `internal/initaudit/gaps_test.go` must pass.

**Run:** `go test ./...`, `cd internal/gate/kit/testdata && node --test`, and `cd contrib/dev-cue && node --test lib.test.ts plan.test.ts spec.test.ts build.test.ts app-token.test.ts review.test.ts auto-merge.test.ts`.
