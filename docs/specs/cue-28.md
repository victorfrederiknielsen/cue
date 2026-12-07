# CUE-28: A GitHub and git module in the gate kit

This is slice 1 of 3. It moves the git and GitHub base into a new kit file and makes
`init-lib.ts` its second user. Slice 2 (the draft PR and the push) and slice 3 (the merge of
`main` into a PR) follow. The plan is `docs/specs/cue-28/plan.md`.

## Problem

Every job that works with GitHub PRs and git branches needs the same base: a git fetch that
survives a lock, a GitHub client with a budget, a token that reaches git without a file or
a URL, and a PR opener. The kit (`internal/gate/kit/gate.ts`, KIT 8) has none of it. The
base lives in `contrib/dev-cue/lib.ts`, so each other set of jobs writes it again.
`internal/initaudit/assets/gates/init-lib.ts:55` has its own `github()`.

The base also paid for lessons that a copy can lose:

- Several gates fetch into one clone at the same time. 197 gate checks failed with "cannot
  lock ref" from 2026-11-06 to 2026-11-08, until `fetchBranch` got a retry (commit
  1ca284c). A second copy without the retry fails the same way.
- A GitHub read of one page can hide more pages. The dev-cue readers return `null` for a
  full page, and a call budget stops a check that loops (`BudgetError`,
  `contrib/dev-cue/lib.ts:775`).
- The token reaches git only through a credential helper in the command
  (`lib.ts:330`), never in a file, a URL, or argv.

## Goal

When this slice is done:

1. The kit has a second file, `internal/gate/kit/github.ts`. `cue gate init` writes it to
   `<gate dir>/.cue/github.ts` next to `gate.ts` and `run.ts`.
2. `github.ts` exports the git and GitHub base (see Design). `contrib/dev-cue/lib.ts`
   and `internal/initaudit/assets/gates/init-lib.ts` import it. Neither keeps its own copy.
3. Each lesson above has a test in `internal/gate/kit/testdata`.
4. `kit.Version` is 9. A gate on KIT 8 or older still runs. A gate that imports
   `github.ts` against an old `.cue/` folder fails with a message that says to run
   `cue gate init`.
5. The dev-cue tests, the init gate tests, and the Go tests pass. No job changes what it
   does.

## Not in scope

- Slice 2: `commitFiles`, `openDraft`, `pushOver`, `pushFinal`, `foreignCommits`,
  `setPrBody`, `markReady`, `closePr`, `mergePr`, and the comment primitives.
- Slice 3: `mergeState`, `mergeMain`, the conflict code, and `merge-fake.ts`.
- The review, revision, progress, and screen code of `lib.ts`. It stays in dev-cue.
- `cleanText`. The two copies differ on purpose (see Design) and stay where they are.
- A change to the guard, the policy, a job file, or a secret name.

## Before the build

- The symlink `contrib/dev-cue/.cue/github.ts` → `../../../internal/gate/kit/github.ts` is on
  `main` (PR #232). A build may not add a symlink. `lib.ts` imports the module through it, like
  `gate.ts` and `run.ts`. The link has no target until this build adds `github.ts`.

## Design

### The module: a second kit file

Recommendation: a second embedded file, `internal/gate/kit/github.ts`. A gate imports it
only when it needs GitHub.

- `gate.ts` stays small (846 lines) and stays the one file that every gate needs. A gate
  that never touches GitHub pays nothing.
- `kit.go` already treats the kit as a set of files. `Files()` (`kit.go:21`) returns a map,
  and every caller loops over it: `gatecmd.go:82`, `gate/render.go:139`,
  `initaudit/render.go:151`, and the tests. A new file needs no new write code.
- `gateKit` (`gatecmd.go:73`) skips a file that does not exist yet, so an old `.cue/` folder
  with no `github.ts` gets no "changed by hand" error (`gatecmd.go:85-92`).

`github.ts` imports only `node:` modules and types from `./gate.ts` (`Sh`). It has no
other dependency, as the kit header says.

Changes to existing kit code:

- `kit.go`: add `github.ts` to the `//go:embed` line (`kit.go:17`) and to the list in
  `Files()` (`kit.go:21`, which names `gate.ts` and `run.ts` by hand). Set `Version = 9`.
  `MinVersion` stays 4.
- `gate.ts`: set `KIT = 9` (`gate.ts:16`). Change the header comment (`gate.ts:1`) to say
  "two files" and to name `github.ts`.
- `AGENTS.md:71`: write "KIT 9" and name `github.ts`.

### What `github.ts` exports in this slice

The code moves from `contrib/dev-cue/lib.ts` as it is, unless this list says otherwise.

| Export | From `lib.ts` | Change |
|---|---|---|
| `REPO_RE` | line 14 | none |
| `credentialHelper(name?)` and `HELPER` | line 330 | see "The token" |
| `remoteOf` | line 332 | none |
| `LOCK_RE`, `FETCH_TRIES`, `fetchBranch` | lines 338-355 | none |
| `github` | lines 358-367 | two new `init` options |
| `OpenedPr`, `openPr` | lines 635-654 | none |
| `commitAndOpenPr` | lines 375-414 | the dev-cue parts move out (see below) |
| `CUE_EMAIL`, `CUE_IDENTITY` | lines 1013 and 1034 | none; slice 3 still uses them |
| `GhCtx`, `BudgetError`, `ghCall`, `readPage` | lines 763-782 and 986-999 | generalized (see below) |
| `fakeGithub` | `draft-fake.ts` | see "The fake" |

**`github()`** keeps its signature and its rule that an error names only the status.
`init` gets two options:

- `redirect?: "error" | "follow"`. The default is `"follow"`, as `lib.ts` does today. The
  init gates pass `"error"`, as `init-lib.ts:64` does today.
- `version?: string`. When set, the client sends it as `x-github-api-version`.
  The init gates pass `"2022-11-28"`.

**`commitAndOpenPr`** today knows dev-cue: it checks a screenshot path against
`DOC_SHOT_PATH`, reads and writes the task file with `parseTask` and `setStatus`
(`lib.ts:389-402`). Those cannot go into the kit. The kit version takes the same options
without `shots` and `task`, and gets one hook instead:

```ts
edit?: (clone: string) => Promise<string[]>   // runs after the checkout; returns extra paths to add
```

`lib.ts` keeps a function `commitAndOpenPr` with its present signature. It builds `edit`
from `shots` and `task`, then calls the kit function. Callers do not change.

**The budget and the page guard.** `RevCtx` (`lib.ts:763`) mixes the GitHub client's state
with dev-cue's App ID, writer cache, and bot ID. The kit gets only the client part:

```ts
export type GhCtx = { fetch: typeof fetch; env: Record<string, string>; repo: string; calls: number; budget?: number };
export class BudgetError extends Error {}
export async function ghCall<T>(o: GhCtx, path: string, init?: ...): Promise<{ status: number; data: T }>;
export async function readPage<T>(o: GhCtx, path: string, size?: number): Promise<T[] | null>;
```

- `ghCall` is `call` (`lib.ts:778`) renamed. It throws `BudgetError` when `calls >= budget`.
- `readPage` holds the guard that `readComments`, `readReviews`, and `readEvents` repeat
  (`lib.ts:859-870`, `986-999`): it adds `per_page=<size>` (default 100), and returns `null`
  for a status other than 200, for a body that is not an array, and for a full page,
  because a full page can hide more pages.
- `RevCtx` in `lib.ts` becomes `GhCtx & { appId; cache; reviewBotId?; git? }`. The three
  readers call `readPage`. `call` stays in `lib.ts` as an alias of `ghCall`, so the 20 or so
  call sites do not change.

**The token.** `HELPER` names `$CUE_DEV_TOKEN` (`lib.ts:330`). The init gates use
`GH_READ`, and later gates will use other names. `credentialHelper(name = "CUE_DEV_TOKEN")`
returns the same `-c` pairs for any name. It throws unless `name` matches
`/^[A-Z][A-Z0-9_]{0,63}$/`, because the name goes into a shell function. `HELPER` stays as
`credentialHelper()`. The helper still answers only `get`, so git stores nothing. No code in
the kit writes the token to a file, to argv, or to a URL.

### The fake: ship it in the kit

A gate author outside this repository needs a fake GitHub too (open question 2).
Recommendation: `github.ts` exports `fakeGithub(o)`, built on `fake.fetch` from `gate.ts`,
and `contrib/dev-cue/draft-fake.ts` becomes a thin wrapper around it.

- Slice 1 moves the routes that slice 1 needs: `POST /pulls` (201, or 422 for an existing
  PR), the list of open PRs, `GET` and `PATCH` of a PR, and the issue comments. The fake
  keeps the state fields of `draftHub` (`opened`, `posted`, `patched`, `exists`,
  `listHeadRepo`).
- Slice 2 adds the GraphQL route (`markReady`) and the comment `PATCH` route.
- `draft-fake.ts` keeps what is dev-cue's: `AUTHOR`, `personComment`, and the table of
  comment IDs for the `PATCH` routes (`draft-fake.ts:72`).
- `merge-fake.ts` stays in dev-cue until slice 3.
- A small git fixture, `internal/gate/kit/testdata/origin-fake.ts`, builds a bare origin and a
  clone with real git. It replaces the inline setup of the race test (`lib.test.ts:1672`).
  Slice 3 grows it or replaces it with the moved `merge-fake.ts`.

### Upgrade path (open question 3)

- `kit.Version` goes from 8 to 9. `MinVersion` stays 4, because `gate.ts` keeps its API. A
  gate on KIT 4 to 8 keeps running with the same `.cue/gate.ts`.
- A gate needs KIT 9 only when it imports `./.cue/github.ts`. After this slice, those gates
  are the dev-cue gates (through `lib.ts`) and the init gates (through `init-lib.ts`).
- `cue gate init <gate>` writes `.cue/github.ts` and updates `kit.sum`. `install.sh:40`
  already runs it for each gate that it installs, and `.cue/` is shared by every gate in
  `~/.local/share/cue-dev`. `cue init` writes every kit file in the same draft as
  `init-lib.ts` (`initaudit/render.go:148-158`), so the two always match.
- A new gate on an old `.cue/` folder fails at `--describe` with `Cannot find module`.
  `gate.Describe` already shows the last 10 lines of stderr (`gate/v2.go:336`). Add one
  line: when the stderr holds `Cannot find module` and `/.cue/`, the error ends with
  "; run cue gate init". `cue doctor` then shows the cause. It also keeps its existing
  "kit 8 is available" line (`gatecmd.go:203`).
- The gate does not declare a minimum kit. `describe` reports `kit: KIT` of the installed
  `gate.ts` (`gate.ts:264`), and `doctor` compares it to `kit.Version`. That is enough.

### `lib.ts`

`lib.ts` imports from `./.cue/github.ts` and re-exports the moved names, so the gate files
and the tests keep their imports. It deletes the moved code. The header comment of
`lib.ts` (line 1) drops "git with the token, and the GitHub API".

### `init-lib.ts`

`init-lib.ts:55` keeps its `github()` as a thin wrapper. It still reads `GH_READ`, still
sends a `POST` for a body, and still has the `graphql` path. For a repo path it calls the kit
`github` with `token: env.GH_READ`, `redirect: "error"`, and `version: "2022-11-28"`. It
throws `GitHub answered <status> for <path>` for a status that is not 2xx, as it does now.
The `graphql` branch stays in `init-lib.ts` until slice 2 adds a kit `graphql()`.

`cleanText` stays in each file. The two differ: `lib.ts:278` trims and cuts with no mark;
`init-lib.ts:88` mirrors `initaudit.CleanText` in Go, collapses white space, and ends a cut
with "…". A merge would change the text of every ticket.

### `docs/design.md`

Add to the gate kit section: the kit has two files, what `github.ts` holds, and the upgrade
rule above. (The spec author did not read the section's current wording; the build
finds it with `grep -n "gate kit" docs/design.md`.)

### Docs

- `AGENTS.md:71`: KIT 9, two files.
- `contrib/dev-cue/README.md:84`: `draft-fake.ts` is a wrapper of `fakeGithub`.

## Security

No change to the guard, the policy, or a secret name. The module moves code that handles the
token. These rules stay, and each has a test (see Tests):

- The token reaches git only through `credentialHelper()` in the command. It is not in argv,
  a URL, the clone's config, or a file.
- `credentialHelper(name)` refuses a name that could break out of the shell function.
  Attack inputs for the test: `"X; rm -rf ~"`, `"X$(id)"`, `"x y"`, `"X\n"`, `""`,
  and a name of 65 characters.
- A `github()` error names the status and never the response or the token.
- `github()` refuses a repo that is not `owner/name` before any call.
- `redirect: "error"` stays on for the init gates.

No new entry for `internal/guard/attacks_test.go`: the guard sees the same commands as
before. A reviewer who reads `fetchBranch` and `commitAndOpenPr` sees the same `git`
argv.

## Tests

Each moved test keeps its assertions. Find a test by its name; the line numbers are for
`contrib/dev-cue/lib.test.ts` at `base`.

**New file `internal/gate/kit/testdata/github.test.ts`**, with `node --test`:

- `fetchBranch fetches again when another fetch holds a lock, and throws other errors at
  once` (line 1645) and its `fetchSh` helper. Moved.
- `fetchBranch: six fetches into one clone at the same time all succeed` (line 1672). Moved,
  and uses `origin-fake.ts`.
- `github() sends init.token ...` (line 816). Moved. Add: `redirect: "error"` reaches
  `fetch`; `version` sets `x-github-api-version`; the default sets neither.
- `openPr returns the URL and the number ...` (line 581) and
  `openPr with draft sends draft ...` (line 1153). Moved.
- `commitAndOpenPr`: new test with real git and `origin-fake.ts`. It commits `files`, runs
  `edit` and adds its paths, pushes to the origin, and opens the PR. The pre-existing dev-cue
  tests of the wrapper stay in `lib.test.ts` (find them with `grep -n commitAndOpenPr`).
- `ghCall` and `BudgetError`: the call after `budget` calls throws `BudgetError`, and
  `calls` counts every call. New; no test covers it today for the client alone.
- `readPage`: returns `null` for a full page of 100, for status 403, and for an object that
  is not an array. Returns the array for 99 items. Moved from
  `stopLiftedIn and readEvents ...` (line 147) and the `postOnce` page case (line 1100),
  which keep a short check through `readComments`.
- `credentialHelper`: the command that `fetchBranch` runs holds `credential.helper=!f()`
  and the name of the variable, and holds no token value (set `CUE_DEV_TOKEN` to a marker
  and search the argv). The attack names above throw. `HELPER` equals
  `credentialHelper()`.
- `fakeGithub`: the routes answer, an unknown route fails the test, and `exists` makes
  `POST /pulls` answer 422.

**`contrib/dev-cue/lib.test.ts`**: remove the moved tests. Keep one test per re-export that
checks `lib.ts` exports the name, so a gate import does not break unseen.

**`test/init-gates.test.ts`**: add a test that `github()` of `init-lib.ts` sends
`GH_READ`, sets `redirect: "error"`, sets `x-github-api-version`, and throws the same
message for a 404. Existing gate tests must pass unchanged.

**Go tests:**

- `internal/gate/kit/kit_test.go`: `Files()` holds `github.ts`, and `Version` is 9.
- `internal/gate/node_test.go:66,136`: they compare with `kit.Version`; they must pass.
- `internal/gate/v2_test.go` (or the file that tests `Describe`): a gate whose describe fails
  with `Cannot find module '.../.cue/github.ts'` gives an error that ends with
  "run cue gate init". A failure with other stderr gives the old error.
- `internal/cli/gatecmd_test.go`: `cue gate init` writes `.cue/github.ts` and records it in
  `kit.sum`; on a folder with an old `kit.sum` that has no entry for `github.ts`, it writes
  the file and reports no "changed by hand".
- `internal/initaudit/gaps_test.go:71`: the draft holds `.cue/github.ts` and its sum.

**Run:** `go test ./...`, `cd internal/gate/kit/testdata && node --test`, and
`cd contrib/dev-cue && node --test lib.test.ts plan.test.ts spec.test.ts build.test.ts app-token.test.ts review.test.ts`.

## Open questions

1. **Does `upsertComment` move in slice 2 as written?** The task lists it, but the code is
   not generic: it is built on `SCREEN_MARK`, `progressMarker.screens`, and the `SCREEN`
   limits (`lib.ts:3200-3236`). Suggestion: slice 2 moves only the comment primitives
   (read a comment page, post, edit) and keeps `upsertComment` and its screen rules in
   `lib.ts`. The same holds for `commitAndOpenPr` in slice 1, which this spec splits.
2. **Ship `fakeGithub` in the kit, or keep it in `testdata`?** Suggestion: ship it, so a
   gate author outside this repository can test against GitHub. The cost is about 90 lines
   in an embedded file that gates import only in tests. The task says "into
   `internal/gate/kit/testdata`", so this changes the task's wording.
3. **Is the line count in the task right?** `lib.ts` has 3,621 lines, not 2,885, and the
   part that the task names as slice 1 and 2 is larger than "about 295" once the budget,
   page guard, and commit code are counted. The spec does not depend on the count.
