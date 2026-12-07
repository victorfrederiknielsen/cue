# CUE-28.2: CUE-28 slice 2: Draft PR and push in the kit GitHub module

This is slice 2 of 3 of CUE-28. Slice 1 (`docs/specs/cue-28.md`) added
`internal/gate/kit/github.ts`. It is on main with KIT 9. This slice moves the draft PR and
push code of `contrib/dev-cue/lib.ts` into it. Slice 3 moves the merge of `main` into a PR.
The plan is `docs/specs/cue-28/plan.md`. Line numbers are for `lib.ts` and `lib.test.ts` at
the base commit, after slice 1. They differ from the numbers in the task text, which came from
before slice 1.

## Problem

`lib.ts` still holds the second half of the git and GitHub base: the code that opens a draft
PR, pushes over a branch, marks a PR ready, closes it, merges it, and reads, posts, and edits
comments. Another set of jobs that needs a draft PR writes this code again, and loses what
`pushOver` learned: a push checks for commits that cue did not make, and it uses a lease, never
`--force`. `init-lib.ts:68` still has its own `graphql` branch, so the init gates keep a second
GitHub client for one route.

## Goal

When this slice is done:

1. `github.ts` exports `commitFiles`, `remoteHead`, `openDraft`, `foreignCommits`, `pushOver`,
   `pushFinal`, `setPrBody`, `markReady`, `closePr`, `mergePr`, `graphql`, `readComments`,
   `postComment`, and `editComment`.
2. `lib.ts` imports them and re-exports the names that gates and tests import today. It keeps
   `upsertComment`, `postOnce`, and their screen rules, and two thin wrappers, `openDraft` and
   `pushFinal`, with the signatures they have now. Callers do not change.
3. `init-lib.ts` has no `fetch` call of its own. Its `graphql` path calls the kit `graphql()`.
4. The kit `fakeGithub` answers the GraphQL route and the comment `PATCH` route.
   `draft-fake.ts` holds only what is dev-cue's.
5. The author of the commits that cue makes is an option that defaults to `CUE_EMAIL`.
6. A test shows that no command that these functions run holds the token.
7. `kit.Version` is 10 (see "The kit version").
8. The dev-cue tests, the init gate tests, the kit tests, and the Go tests pass. No job changes
   what it does.

## Not in scope

- Slice 3: `mergeState`, `mergeMain`, the conflict code, and `merge-fake.ts`.
- `upsertComment`, `postOnce`, `SCREEN_MARK`, the `SCREEN` limits, `progressMarker`, and the
  other review, progress, and screen code. They stay in `lib.ts`.
- `commitAndOpenPr` changes only where it calls `commitFiles` (see Design). Its git argv, its
  `--force` push, and its tests stay as slice 1 left them.
- The three other `git ... commit` lines in `lib.ts` (lines 192, 2004, 2868) that write the cue
  identity by hand. They do not belong to this move.
- `cleanText`, `ownPr`, and the PR readers. They use `github()`, which slice 1 moved.
- A change to the guard, the policy, a job file, or a secret name.

## Design

### Exports of `github.ts` in this slice

The code moves from `lib.ts` as it is, unless this table says otherwise.

| Export | From `lib.ts` | Change |
|---|---|---|
| `Remote` (type) | line 3261 | exported |
| `SHA40_RE` | line 1802 | exported; `lib.ts` imports it and drops its copy |
| `commitFiles` | 3271-3305 | the dev-cue parts move out; `edit`, `author` |
| `remoteHead` | 3308-3313 | exported |
| `openDraft` | 3321-3340 | `edit` instead of `task`; `author` |
| `foreignCommits` | 3343-3347 | `author` option |
| `pushOver` | 3355-3371 | `author` option |
| `pushFinal` | 3377-3389 | `edit` instead of `shots` and `task`; `author` |
| `setPrBody` | 3392-3395 | none |
| `markReady` | 3401-3416 | calls `graphql()` |
| `closePr` | 3419-3422 | none |
| `mergePr` | 3428-3434 | none |
| `graphql` | `markReady`, `init-lib.ts:68` | new, see below |
| `readComments` | 985-987 | generic type |
| `postComment`, `editComment` | 3211, 3224 | new, see below |

### `commitFiles` and the dev-cue wrapper

The kit `commitFiles` takes the options of today's function without `shots` and `task`, and
two more:

```ts
edit?: (c: string) => Promise<string[]>   // runs after the checkout; returns extra paths to add
author?: string                           // the commit's author email; the default is CUE_EMAIL
```

It does the steps of lines 3282-3304: remove `c`, clone with `--shared --no-checkout`, check
out `branch` from `base`, run `edit`, write `files`, `git add`, and commit. It throws
`commit has no file` when `files` and `edit` give no path. The commit identity is
`-c user.name=cue -c user.email=<author> -c commit.gpgsign=false`.

Slice 1's `commitAndOpenPr` repeats the first steps. It now calls `commitFiles`, then pushes and
opens the PR, so that the repository has one copy of the checkout and commit code. Its
commands do not change.

`lib.ts` keeps `openDraft` and `pushFinal` with their present signatures (`task`, `shots`).
Each one:

1. Refuses a shot whose path fails `DOC_SHOT_PATH` or `checkShot`, before any git command
   (lines 3277-3281, unchanged; they stay in `lib.ts`).
2. Throws `progress: the placeholder has no file` when `files`, `shots`, and `task` are all
   empty (line 3301). The message stays.
3. Throws `refused: image <path> is also a file` when a shot path is in `files`. The kit runs
   `edit` before it writes `files`, so such a path would lose the image. No caller does this.
4. Builds `edit` from `task` and `shots`: it reads the task file, checks `parseTask` and the
   ID, writes `setStatus`, writes each shot byte for byte, and returns the paths.
5. Calls the kit function.

### Push, lease, and author

`pushOver` and `foreignCommits` keep their rules: refuse a branch with a commit by another
author, push with `--force-with-lease=<ref>:<head>`, never `--force`, and name
`refused: <branch> moved while cue pushed to it` for a stale lease. The author is a new option
`author?: string`. It defaults to `CUE_EMAIL`. `foreignCommits` compares each commit's author
email to it. The functions throw unless the author is `local@domain`, and neither part holds white space,
a quote, a backtick, or one of `< > $ \ ; | &`. A pattern that is too loose could make every commit "cue's own", so an empty or odd value fails
at once.

`openDraft` pushes with `--force-with-lease=<ref>:` (an empty expected value), so the push
works only when the branch does not exist. It does not change.

### `graphql()`

```ts
export async function graphql<T>(
  f: typeof fetch, env: Record<string, string>, body: { query: string; variables?: unknown },
  init: { token?: string; redirect?: "error" | "follow"; version?: string } = {},
): Promise<{ status: number; data: T | string | null }>
```

It posts `body` to `https://api.github.com/graphql`. It sends the token (`init.token`, or
`env.CUE_DEV_TOKEN`) as `authorization`, and `redirect` and `version` as `github()` does. It
reads the reply as text and parses JSON, or keeps the text. It does not throw for a status.
Each caller decides, and each error names the status, never the reply.

- `markReady` keeps its checks: it returns without a call for a PR that is not a draft; it
  refuses a `node_id` that does not match `/^[A-Za-z0-9_=-]{1,100}$/` with `no node ID`; it
  throws `GitHub refused to mark PR #N ready: status S` unless the status is 200 and `data` is
  an object with no `errors`.
- `init-lib.ts` calls `graphql(fetch, env, body, { token: env.GH_READ, redirect: "error",
  version: API_VERSION })`. It throws `GitHub answered S for graphql` for a status that is not
  2xx, and for a body that is not an object. It throws `GitHub's GraphQL answer has N errors`
  when `data.errors` is set, as it does now. A call with no `body` (the GET form at
  `init-lib.ts:69`) has no user: `pr-link.gate.ts:46` is the only caller and passes a body.
  The wrapper therefore always posts. Slice 2 removes the GET form.

### Comment primitives

```ts
export type IssueComment = { id?: number; body?: string | null; user?: { login?: string; type?: string; id?: number } | null; created_at?: string; updated_at?: string };
export function readComments<T = IssueComment>(o: GhCtx, number: number): Promise<T[] | null>   // readPage of /issues/N/comments
export function postComment(o: GhCtx, number: number, body: string): Promise<number>           // POST; returns the status
export function editComment(o: GhCtx, id: number, body: string): Promise<number>               // PATCH /issues/comments/<id>; returns the status
```

`postComment` and `editComment` return the status and do not throw for it. The callers keep
their own messages, so the 403 text of dev-cue ("The App needs Pull requests: write") and every
other error stay as they are. `editComment` throws before any call unless `id` is a positive
safe integer. All three go through `ghCall`, so they count against the budget.

In `lib.ts`, `readComments` stays as `readComments<GhComment>`. `upsertComment` (line 3211 and
3224) and `postOnce` (line 2364) call `postComment` and `editComment` and keep their status
checks and messages.

### The fake

`fakeGithub` gets the routes that `draft-fake.ts` holds for the draft PR:

- `POST https://api.github.com/graphql`. It records the body in `graphql`. With `readyFails`
  set, it answers 200 with `errors`. Otherwise it sets `pr.draft = false` and answers the
  `markPullRequestReadyForReview` data.
- `PATCH <api>/issues/comments/<id>`. It edits the comment and records the body in `edited`.
  `fake.fetch` matches whole URLs, so the kit registers the IDs 0 to `commentIds - 1`. The new
  option `commentIds` defaults to 1200, which is the table of `draft-fake.ts:36`.

`GithubFake` gets the fields `edited: string[]`, `graphql: any[]`, and `readyFails: boolean`.
`draft-fake.ts` keeps `API`, `AUTHOR`, `personComment`, and `draftHub`, which now calls
`fakeGithub` with `author: AUTHOR` and adds nothing else. `DraftHub` stays exported.

`testdata/origin-fake.ts` gets the `repos()` helper of `lib.test.ts:1156-1177` as
`draftRepos()`: a non-bare origin with `main`, a clone, and a work clone `c` on a branch, with
a `commit(cwd, email, file, msg)` helper. The `pushOver` tests need a checked-out origin.

### The kit version

`kit.Version` goes from 9 to 10. Reason: the `.cue/github.ts` that slice 1 wrote has no
`openDraft` or `pushOver`. After this slice, `lib.ts` imports them. On a machine with the KIT 9
file, every dev-cue gate would fail with a SyntaxError (`does not provide an export named`),
and `cue doctor` would see no new kit to offer. KIT 10 makes `doctor` show "kit 10 is
available", and `cue gate init` rewrites the file.

Changes: `kit.go` (`Version = 10`), `gate.ts` (`KIT = 10` and the header line `// cue gate kit
10,`), the header of `github.ts` (`kit 10`), `kit_test.go:45`, `AGENTS.md:71`, and
`docs/design.md:408-437` (kit 9 becomes kit 10; the list of exports grows). `MinVersion` stays 4.

Slice 1's hint for a missing file (`kitHint`, `internal/gate/v2.go:348`) covers `Cannot find
module`. A KIT 9 `github.ts` gives another message. Extend `kitHint` to add "; run cue gate
init" also when the stderr holds `does not provide an export named` and `/.cue/`.

### Docs

- `docs/design.md` (the paragraph "The kit has two files", line 426): add the new exports in one
  sentence, and the upgrade rule for kit 10.
- `contrib/dev-cue/README.md:84`: `draft-fake.ts` holds `draftHub`, `AUTHOR`, and
  `personComment`; the GraphQL and comment `PATCH` routes are in the kit's `fakeGithub`.
- `AGENTS.md:71`: KIT 10.

## Security

No change to the guard, the policy, or a secret name. The code moves, and it handles the token
and runs `git push`. These rules stay, and each has a test:

- The token reaches git only through `credentialHelper()`. It is in no argv, URL, clone config,
  or file. The new test runs `openDraft`, `pushOver`, `pushFinal`, `remoteHead`, and
  `commitAndOpenPr` with `CUE_DEV_TOKEN` set to a marker, records every command, and finds the
  marker in none. The helper text names the variable only.
- `pushOver` never uses `--force`. A push that has a lease and a branch that moved fails. A
  branch with a commit by another author is refused and left as it is.
- `openDraft` pushes only to a branch that does not exist.
- `graphql()` sends the token only in the `authorization` header. An error of `markReady` and of
  `init-lib.ts` names the status and never the reply. The test uses a reply with a secret text.
- `markReady` refuses a `node_id` outside `/^[A-Za-z0-9_=-]{1,100}$/` before any call.
- `mergePr` refuses a `sha` that is not 40 lowercase hex digits before any call.
- `editComment` refuses an `id` that is not a positive safe integer before any call.
- The new `author` option is checked. Attack inputs for the test: `""`, `"x y"`, `"a@b\n"`,
  `"a@b;rm -rf ~"`, `"$(id)@x"`, `"-c@x"`, `"cue@localhost extra"`, and a value with no `@`.

No new entry for `internal/guard/attacks_test.go`: the guard sees the same commands as before.
A reviewer who compares the `git` argv of `openDraft` and `pushOver` before and after sees no
difference, except the author in the commit identity when a caller sets one.

## Tests

Each moved test keeps its assertions. Find a test by its name.

**`internal/gate/kit/testdata/github.test.ts`** (`node --test`):

- `pushOver pushes to a new branch, and over cue's own commits`, `pushOver refuses a commit that
  cue did not make, and leaves the branch as it is`, and `pushOver fails when the branch moved
  after it read the head`. Moved from `lib.test.ts:1180-1233`, on `draftRepos()`.
- `foreignCommits lists the commits by an author other than cue@localhost` (line 1235). Moved.
  Add: an `author` option changes which commits count.
- `markReady marks a draft ready through GraphQL, and never prints the response` (line 1132).
  Moved. It uses `fakeGithub`.
- `mergePr sends a merge commit request pinned to the head SHA`, `mergePr maps 403, 405, and 409
  to refused ...`, and `mergePr refuses a head that is not a commit ...` (lines 1554-1578). Moved.
- `graphql`: sends the token, `redirect`, and `version` only when set; returns the status and
  the parsed data, or the text of a body that is not JSON; throws for no status.
- `openDraft`: a new test with real git. For a branch that does not exist, it commits `files`,
  runs `edit`, pushes with the empty lease, and opens a PR with `draft: true`. For a branch that
  exists, it pushes nothing and opens or finds the PR.
- `commitFiles`: commits `files` and the paths of `edit` with the default author `cue@localhost`
  and with a set author; throws when there is no file; the clone is removed first.
- `pushFinal`: with `edit`, pushes over a branch of cue's commits, and removes its clone when
  `pushOver` throws.
- `setPrBody` and `closePr`: the request, and an error that names the status only.
- `readComments`, `postComment`, `editComment`: the page guard (null for 100 items), the status
  that each returns, the budget, and the `id` check.
- `author`: every attack input above throws, from `commitFiles`, `pushOver`, and
  `foreignCommits`, before any git command.
- `no pushed command holds the token`: see Security.
- `fakeGithub`: the GraphQL route marks the PR ready, `readyFails` makes the reply hold errors,
  the comment `PATCH` route edits a comment, and a request for an unknown ID fails the test.

**`contrib/dev-cue/lib.test.ts`**: remove the moved tests. Keep the `upsertComment` and
`postOnce` tests as they are: every one of them checks the markers, the limits, or the
authorship, which stay in `lib.ts`. Keep `pushFinal writes an image byte for byte, and refuses a
path or an image that checkShot refuses` (line 2307). Add to it: a shot at a path of `files` is
refused; an empty call gives `progress: the placeholder has no file`. Keep one test per re-export
that checks `lib.ts` exports the name. The tests of `openDraft` in `lib.test.ts` and in
`plan.test.ts` and `build.test.ts` must pass unchanged. The "draft tests of `openPr`" that the
task names moved in slice 1 (`github.test.ts`, `openPr with draft sends draft ...`).

**`test/init-gates.test.ts`**: add a test that the `graphql` path of `init-lib.ts` sends
`GH_READ`, sets `redirect: "error"` and `x-github-api-version`, throws `GitHub answered 502 for
graphql` for a 502 with a secret text, and throws `GitHub's GraphQL answer has 1 errors` for a
reply with `errors`. `internal/initaudit/testdata/tracker.test.ts` must pass unchanged.

**Go tests:**

- `internal/gate/kit/kit_test.go`: `Version` is 10. The header test needs `// cue gate kit 10,`
  in `gate.ts`.
- `internal/gate/v2_test.go`: a gate whose describe fails with `The requested module
  './.cue/github.ts' does not provide an export named 'openDraft'` gives an error that ends
  with "; run cue gate init". Other stderr gives the old error.
- `internal/gate/node_test.go:66,136`: they compare with `kit.Version`; they must pass.
- `internal/cli/gatecmd_test.go` and `internal/initaudit/gaps_test.go`: they must pass with
  the new `github.ts` and its sum.

**Run:** `go test ./...`, `cd internal/gate/kit/testdata && node --test`, and
`cd contrib/dev-cue && node --test lib.test.ts plan.test.ts spec.test.ts build.test.ts app-token.test.ts review.test.ts auto-merge.test.ts`,
and `node --test test/init-gates.test.ts` as `test/init-e2e.sh` runs it.

## Open questions

1. **Raise the kit to 10?** Suggestion: yes, as written above. If no machine ran KIT 9 yet, the
   reviewer may keep 9, and then drops the `kitHint` change and the test for it. The cost of
   keeping 9 is an unclear failure on a machine with the slice 1 file.
2. **Does the `author` check use a pattern, or only a non-empty test?** Suggestion: the pattern
   above. It refuses white space and shell characters in an email that goes into `git -c`.
3. **Does `commitAndOpenPr` call `commitFiles`?** Suggestion: yes. It removes the second copy of
   the checkout code. The risk is a small change to a function that slice 1 reviewed. Its tests
   and its git argv do not change.
