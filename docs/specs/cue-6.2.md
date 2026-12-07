# CUE-6.2: Progress in the dev-cue gates and skills

## Problem

Slice 1 of CUE-6 (`docs/specs/cue-6.md`) added the `progress` hook to cue. cue now calls
a gate's `progress` hook while a run works. The council and build gates in
`contrib/dev-cue` do not implement it. So a person still sees no PR until `ended` runs
(`contrib/dev-cue/README.md:98`, `docs/design.md:1133-1134`).

What slice 1 left for dev-cue:

- `council.gate.ts` and `build.gate.ts` have no `progress` hook, and the skills never
  call `cue report progress`.
- `ended` acts only for the reason `done` (`council.gate.ts:201`, `build.gate.ts:273`).
  A draft PR needs a defined end for `gone` and `dismissed` too.
- `ended` pushes with `--force` (`lib.ts:181`, `lib.ts:354`, `build.gate.ts:310`). With a
  draft open for the whole run, a person can push to the branch. The force push would
  delete that commit.
- `openPr` cannot open a draft (`lib.ts:564`). It cannot mark a PR ready.
- The build gate's `check` (`build.gate.ts:139-163`) and the review gate's `check`
  (`review.gate.ts:234`) read every open `cue/<task>-build` PR. A draft with a
  placeholder would get a CI fix item and a review.
- The first-run build `ended` does not scan `out/summary.md` for secrets
  (`build.gate.ts:304-312`). The council `ended` does (`council.gate.ts:258-262`).
- Text from a run would go to GitHub with the token. Nothing yet keeps it harmless.

The designs are `docs/specs/cue-6/ux.md` and `docs/specs/cue-6/engineering.md`. Both are
approved. This spec is slice 2, the last slice. It turns the engineering sections
"`contrib/dev-cue`: the gates", "The text that reaches GitHub", and "Skills" into work.
The code of slice 1 is on main. The code of CUE-4 (revisions) is on main too. The
engineering design predates CUE-4, so this spec says where CUE-4 code changes the plan.

## Goal

When this slice is done, these are true. A test or a person can check each one.

1. The `council-<stage>` and `build` jobs open a draft PR within one minute after the run
   reports `started`. The PR comes from the first `progress` hook.
2. While the run works, the PR body shows the state word, the attempt, the update time,
   and the run's newest progress text. A step makes one comment. A `waiting`, `unsure`,
   or `stuck` item makes one comment. A retry makes none.
3. When the item is `done`, `ended` replaces the body with the summary, pushes the final
   commit, and marks the PR ready for review.
4. When the item is `gone` or `dismissed`, `ended` posts one closing comment and closes
   the PR. When the PR is already closed, `ended` writes nothing.
5. The gate writes only to the PR that cue stored in `pr_link`, and only after it checks
   that the PR is open, from the item's branch, and from `vars.repo`.
6. A text from a run reaches GitHub only through `safeText`. The text is one line of at
   most 200 characters, in a code span, without a secret.
7. `ended` never overwrites a commit on the branch that cue did not make. It fails with
   the commit's SHA, and the item gets the `ended` inbox row.
8. The build job's `check` and the review job's `check` skip draft PRs.
9. The first-run build `ended` refuses a summary or a PR body that `checkOutput` refuses.
10. The `dev-council` and `build` skills report progress. A failed report does not stop
    the work.
11. The dev-cue docs, `docs/design.md`, and the three lines in `ux.md` that slice 1's
    engineering design lists describe the new behavior.
12. `contrib/dev-cue/.cue/gate.ts` is the same file as `internal/gate/kit/gate.ts`.

## Not in scope

- Any change to cue itself (`internal/`). Slice 1 did it.
- Progress for `triage`, `spec-draft`, and `review`. They do not declare the hook.
- Progress for a `fix`, `ask`, or `revise` item. Their PR is ready already. The hook
  returns nothing for them, and `ended` keeps today's behavior for them.
- Answers or review notes on the PR (CUE-4). A revision PR keeps its code as it is.
- A limit on GitHub writes for all jobs together (engineering Open question 3).
- A change to the item state machine. A closed draft ends the item as `unsure`, marked
  gone (engineering Open question 2).
- A new job variable, a new secret, or a new token permission.
- A bump of `kit.MinVersion` (`internal/gate/kit/kit.go:14`).

## Design

### The kit copy

`contrib/dev-cue/.cue/gate.ts` already lists `progress` (23 lines match), and both files
have `KIT = 5`. Slice 1 refreshed the copy. This slice adds a test that fails when the two
files differ (see Tests). When they differ at build time, run `cue gate init` in
`contrib/dev-cue` and commit the result. Do not change `KIT` or `Version`.

### `lib.ts`: new functions

All GitHub writes stay in `contrib/dev-cue/lib.ts`, next to `openPr` (`lib.ts:564`). Both
gates call these functions, so the two jobs cannot drift.

**Types.** `GhPr` (`lib.ts:678`) gets `draft?: boolean`, `node_id?: string`, and
`user?: GhUser`. `GhComment` (`lib.ts:673`) already has `user`.

**`safeText(s: string): string | null`.** The one filter for every text of a run.

1. Replace each run of whitespace with one space. Call `cleanText(s, 200)` (`lib.ts:273`).
2. Return `""` for an empty result. The caller leaves out the line.
3. Return `null` when a `SECRETS` pattern (`lib.ts:30`) matches. The hook logs
   `refused: the text looks like a secret`, without the text, and goes on.
4. Replace each backtick with `'`. Return the text in one code span: `` `text` ``.

A code span renders no mention, no issue reference, no link, no image, and no HTML. A
code span stops the image proxy from fetching `![](https://evil/?d=x)`. A refused text
answers `ok` to the run, so a run cannot probe the filter.

**`progressBody(o)`.** Builds the body while the run works. Input: `status`, `attempt`,
`maxAttempts`, `now`, `text`, `question`, `reason`, `nextAt`, `job`, `item`, `uid`, `run`.
It writes (`ux.md:234-285`):

- Line 1: the bold state word, then ` · attempt <n> of <max>`, then
  ` · updated <HH:MM> UTC`. For Retrying: `attempt <n> of <max> failed · next attempt
  <HH:MM> UTC`. For Stuck: `<n> of <max> attempts failed`.
- Line 2: `safeText` of the question (Waiting), the reason (Retrying, Stuck), or the progress
  text (Working). Waiting starts with `The run asks: `. Retrying and Stuck start with
  `The attempt failed: `.
- A paragraph of the state: what the person does now, with the commands of mock-ups B2 to
  B4 (`cue reply`, `cue retry item:<uid>`, `cue dismiss item:<uid>`). `uid` must match
  `/^[A-Za-z0-9_-]{1,64}$/`. Otherwise `progressBody` throws.
- For Working only, the four warnings of mock-up B1. The first says: "Do not push to this
  branch. cue replaces it when the run is done." The last says: "Closing this PR stops
  the run." It does not say "dismisses the item" (see Decisions made).
- The footer: `_Written by the cue job <job> for item <item>, run <run>._`. It has no cost.

The state word comes from the item status in the request. `started`, `in_flight`,
`preparing`, and a `ready` without a reason read as Working. A `ready` with a reason reads
as Retrying. `waiting`, `unsure`, and `stuck` read as Waiting for you, Unsure, and Stuck.

The first line has no "round n of m". The run's own text carries the round. The gate does
not know the round.

**Comments.** One function builds each comment. Each ends with the footer
`_cue run <run>, <job>, item <item>_` and, as the last line, a marker.

| Comment | Starts with | Marker (last line) |
|---|---|---|
| Step | `**<safeText of the step>**` then ` · attempt <n> of <max>` | `<!-- cue:progress item=<uid>-<gen> seq=<n> -->` |
| Waiting, Unsure, Stuck | the bold state word, then the text of mock-up C2 | `<!-- cue:progress item=<uid>-<gen> status=<word> h=<8 hex> -->` |
| Closed | `**Closed** · ` and the text of mock-up C3 | `<!-- cue:progress item=<uid>-<gen> closed -->` |

`h` is the first 8 hex characters of the SHA-256 of the cleaned question or reason, joined
with the attempt number. So a new question makes a new comment, and a restart makes no
duplicate. The marker regex is strict, as `MARK` at `lib.ts:646`:
`/^<!-- cue:progress item=([A-Za-z0-9_-]{1,64}-\d{1,6}) (seq=\d{1,9}|status=[a-z]{1,10} h=[0-9a-f]{8}|closed) -->$/`.
The ledger of CUE-4 (`lib.ts:781`) reads only lines that start with `cue:revise ` or
`cue:review `, so a progress marker never changes a revision or a review.

**`postOnce(...)`.** Reads the PR's comments with `readComments` (`lib.ts:817`). It posts
a comment only when no comment has the same marker line as its last line, written by the
PR's author (`comment.user.login === pr.user.login`). The author of the PR is the token's
user that opened the draft, so a person cannot make cue skip a comment. A run's text cannot
forge the marker: it is in a code span and never on the last line. `readComments` returns
`null` for a full page of 100 comments. Then `postOnce` throws, the hook fails, and
slice 1's backoff applies.

**`ownPr(o)`.** Input: `pr_link`, `vars`, `branch`, `fetch`, `env`. It checks that the link
is `https://github.com/<vars.repo>/pull/<n>`, and reads `/pulls/<n>`. It returns:

- `{ closed: true }` when `state` is not `open`.
- `{ pr }` when `head.ref === branch`, `head.repo.full_name === vars.repo`, and
  `base.ref === vars.branch`.
- A thrown `refused: the PR is not the item's` for any other open PR. A fork PR with the
  same branch name never passes.

**`openPr` with `draft`.** The `pr` argument (`lib.ts:564`) gets `draft?: boolean`, sent
in the POST. On HTTP 422 with `draft` set, the found PR counts only when
`head.repo?.full_name === repo`. Existing callers do not pass `draft` and keep today's
behavior. `openPr` finds only open PRs, so the gate never calls it for an item with a
`pr_link`.

**`openDraft(o)`.** Opens the draft for a first call, in this order:

1. List the remote branch: `git ls-remote` of `remoteOf(vars)` (`lib.ts:302`), as
   `pushLease` does (`lib.ts:995`).
2. When the branch does not exist: make a clone in `<dir>/commit`, as `commitAndOpenPr`
   does (`lib.ts:335-338`). Write the placeholder that the caller gives. Commit as `cue
   <cue@localhost>`. Push with `--force-with-lease=refs/heads/<branch>:`. The empty lease
   makes the push work only when the branch does not exist. Remove the clone in `finally`.
3. When the branch exists: push nothing. A person's commits or an earlier generation's
   branch stay.
4. Call `openPr` with `draft: true`. Return the URL as `link`.

A council's placeholder is `docs/specs/<task>/<stage>.md` with the text "The council
writes this document. See the PR body." A build's placeholder is the task file with the
status that `ended` sets (`build.gate.ts:298-301`). The gate writes both. No file of the
run reaches the draft.

**`foreignCommits(o)`.** In a clone, lists `git log --format=%H%x09%ae <base>..<head>`.
Returns the SHAs whose author email is not `cue@localhost` (`lib.ts:180`).

**`pushOver(o)`.** Replaces the force push when the item has a `pr_link`. It reads the
branch head with `ls-remote`, fetches it into the commit clone, and calls
`foreignCommits`. When it finds one, it throws
`refused: the branch has commits that cue did not make: <sha12>`. Otherwise it pushes with
`--force-with-lease=refs/heads/<branch>:<head>`. A push that git refuses as stale throws
too: the branch moved. A rerun after a push finds only cue's commits, and pushes the same
content again.

**`markReady(o)`.** When `pr.draft` is false, return. Otherwise POST to
`https://api.github.com/graphql` with the mutation `markPullRequestReadyForReview` and the
PR's `node_id`. The REST API has no route for this. Use the same `Authorization` header as
`github` (`lib.ts:310`). Throw `GitHub refused to mark PR #<n> ready: status <s>` on a
status other than 200, or when the body has `errors`. Never put the response text in the
error.

**`closePr(o)`.** `PATCH /pulls/<n>` with `state: "closed"`.

**`progressHook(o)` and `endDraft(o)`.** The shared bodies of the two hooks, below. Each
gate calls them with its own placeholder, branch, job name, and final-push function.

### The `progress` hook

Both gates add `progress` to `.hooks({...})`. The hook runs outside the sandbox with
`gate.env`, in a 60-second slot. It reads only its request, never `<dir>/out/`.

`progressHook` does these steps:

1. Return `{}` when the item is stale, or when the item is not a first build or a first
   council item. These are the build items with `data.kind !== "build"`, and the council
   items with `data.review !== undefined`. The reply has no `link`.
2. Throw when `env.CUE_DEV_TOKEN` is not set, as `ended` does (`build.gate.ts:276`).
3. Derive the branch from the item's data: `cue/<task>-<stage>` for a council,
   `cue/<task>-build` for a build. Check `ID_RE` and `validStage` first, as `ended` does
   (`council.gate.ts:202-203`).
4. When `pr_link` is empty, call `openDraft`. Then set `link` in the reply and use the new
   PR for the next steps.
5. Otherwise call `ownPr`. For `{ closed: true }`, return `{ gone: true }` and write
   nothing. Slice 1 marks the item gone and makes the run's next `cue report` print
   `gone:`.
6. `PATCH /pulls/<n>` with `progressBody`. Run `checkOutput` (`lib.ts:1064`) on the body
   first. A refusal throws `refused: the PR body: <why>`.
7. For each step in `progress.steps`, in order: skip it when `safeText` returns `null` or
   `""`. Otherwise call `postOnce`.
8. When `progress.question` is set, post the Waiting comment. When `progress.reason` is set
   and `item.status` is `stuck`, post the Stuck comment. When `item.status` is `unsure`,
   post the Unsure comment. A Retrying item gets no comment.

A call that the restart cut off runs again: the body edit is the same, and `postOnce`
stops a second comment.

### `ended`

`ended` of both gates keeps its first-run path when `pr_link` is empty. This happens when
the run ended before the first `progress` call, or when GitHub refused every call. It
opens a ready PR with today's code. The new rules apply when `pr_link` is set. The context
has `pr_link` at the top level, next to `run` (`gate.ts:187`).

| Reason | What `ended` does when `pr_link` is set |
|---|---|
| `done` | Check `ownPr`. For `{ closed: true }`, log it and write nothing. Otherwise: the output checks, `pushOver`, `PATCH` the body to `prBody` (the summary, "How to answer", the footer), `markReady`, then the "revisions on" marker as today. |
| `gone`, `dismissed` | Check `ownPr`. For `{ closed: true }`, write nothing. Otherwise `postOnce` the Closed comment, then `closePr`. |
| `stuck` | Nothing. `ended` runs with `stuck` only after a failed `prepare`, so no draft exists. |
| `reopened` | Nothing. The next generation uses the same PR. |

The Closed comment names the cause (mock-up C3): the item was dismissed, the PR was
closed by hand, or the task is gone. The gate picks the text from the reason. It says "This
PR was closed, so cue stopped the run. Dismiss item `<uid>` in cue." until the reviewer
decides Open question 2 of slice 1 differently.

**Council `ended`** (`council.gate.ts:198`). The early return for `reason !== "done"`
(`council.gate.ts:201`) now applies only when `pr_link` is empty. When the run wrote no
`out/doc.md` (`council.gate.ts:220-223`) and a draft exists, `ended` closes the draft with
a Closed comment that says "The council wrote no document." The prototype push and the
score table stay as they are. `commitAndOpenPr` stays for the empty-`pr_link` path.

**Build `ended`** (`build.gate.ts:269`). The early returns for `reason !== "done"` and for
`kind === "ask"` stay for items other than a first build. For a first build with a draft:

- A run with no changed file (`build.gate.ts:292-295`) closes the draft with a Closed
  comment that says "The run changed no files, so cue made no commit."
- Line 310 pushes with `pushOver` instead of `--force`.
- Line 312 does not call `openPr`. The PR exists. It patches the body and marks it ready.
- Before the commit, `ended` runs `checkOutput` on `summary` and on the body, as
  `endRevision` does (`build.gate.ts:385-408`). This also applies to the empty-`pr_link`
  path: the first-run build now refuses a summary that holds a secret.

A refusal or an error fails the hook. cue retries it, then makes the `ended_failed`
inbox row. The draft keeps its last body.

### `check`: skip drafts

- `prCounts` (`lib.ts:711`) returns false when `pr.draft === true`. The review gate
  (`review.gate.ts:234`), `findRequests`, and `startRevision` use it. A draft has no
  "revisions on" marker, so this changes no revision.
- The build gate's `check` (`build.gate.ts:140-141`) skips a PR with `pr.draft === true`
  before it reads the PR's checks.

### Skills

`dev-council` (`contrib/dev-cue/skills/dev-council/SKILL.md`):

- After `started` (step 2): `cue report progress <ref> "Round 1 of <data.rounds>: writing
  positions"`.
- In step 5, after each persona file exists: `cue report progress <ref> "Round 1 of <n>:
  <k> of <m> positions written"`. The same for the review files in step 7.
- At the end of each round: `cue report progress <ref> --step "Round <r> of <n> done:
  <a> of <m> approve; open: <first open question>"`. For round 1, there is no approve
  count: write the count of positions and the first open question.
- When the chair stops before `data.rounds`, the last step says "no further round".
- Before step 9: `cue report progress <ref> "Writing the summary"`.
- A revision ("A revision" section): report no progress. The PR is ready already.

`build` (`contrib/dev-cue/skills/build/SKILL.md`), for a `build` item only:

- After `started`: `cue report progress <ref> "Reading the spec"`. After the reading in
  step 4: `"Writing the code"`.
- At the end of step 4: `--step "Code written"`. At the end of step 6:
  `--step "gofmt, go build, and go vet pass"`. Before step 7: `"Writing the summary"`.
- A `fix`, `ask`, or `revise` item reports no progress.

Both skills get this rule: "A progress report that fails does not stop the work. Go on."
Each text is one line of at most 200 characters, with no secret and no path outside the
repository. A text that the filter refuses still answers `ok`.

### Docs

- `contrib/dev-cue/README.md`: the sentence at lines 97-98 ("The gate's `ended` hook does
  every write, and only when the item is done") becomes: the `progress` hook writes the
  draft PR, its body, and its comments; `ended` writes the final commit, the final body,
  and the ready mark. Add a "Progress" section: what the draft shows, the limits (one
  update a minute, 12 step comments), that a closed draft stops the run, and "Do not push
  to a draft branch". Change the `Opens` column for `council-*` and `build`. Add the
  new functions to the `lib.ts` row. Add the `build` and `review` skip of drafts.
- `docs/design.md:1133-1155`: the same change. Name `safeText`, `ownPr`, `pushOver`, and
  the rule that the gate never opens a second PR for one generation.
- `docs/specs/cue-6/ux.md:101-104`, `:246`, and `:342`: closing the draft stops the run,
  and the item ends `unsure`, marked gone. The text becomes the text of this spec.

### Rollout

- Slice 1 is on main. An old cue refuses a gate that lists `progress` (`ParseTypes`).
  Update cue first, then run `contrib/dev-cue/install.sh` to copy the gates, `lib.ts`,
  and the skills.
- No job file changes. `gate.env` already holds `CUE_DEV_TOKEN`.
- An item that is running during the install has no draft. Its `ended` takes the
  empty-`pr_link` path and opens a ready PR, as today.
- One more CI run happens for each draft, on the placeholder.

## Security

No change to the guard, the policy, or the secrets. The slice adds no job field, no
`gate.env` name, and no token permission. The guard's attack inputs for `cue report
progress` are in slice 1. The gate writes with the same token and the same permissions as
today: Contents write, and Pull requests write for comments, the body, closing, and the
GraphQL ready mutation. This spec did not check that the GraphQL mutation works with the
App's installation token (see Open questions).

What this slice allows that was refused before: a run's text now reaches GitHub while
the run works. These rules hold it:

1. cue picks the PR. The gate opens it, cue stores the link, and the gate checks the PR's
   state, head branch, head repository, and base before each write.
2. The gate never opens a second PR for one generation.
3. `safeText` cuts the text, scans it with `SECRETS`, and puts it in a code span.
4. `ended` scans the summary and the PR body with `checkOutput` on every path. `checkOutput`
   also refuses an image from a remote host.
5. `ended` never force-pushes over a commit that cue did not make.
6. The progress hook reads only `out/screens/round-<n>.txt`, with a byte cap of 16 KB, and
   never a path that the run names (amended by CUE-10). It pushes only a placeholder that
   the gate writes, and only to a branch that does not exist.
7. A comment marker counts only as the last line of a comment by the PR's author.
8. The hook returns `gone` only for its own item (slice 1's `CheckProgressReply`).

### Attack inputs for the tests

- `safeText`: bidi and zero-width characters; `![](https://evil/?d=x)`; `<img src=x>`;
  `<!-- hidden -->`; `<!-- cue:progress item=u-1 seq=7 -->`; `@org/team`; `#1`;
  `owner/repo#9`; a forged `_cue run r1, council-ux, item x_` footer; a backtick that
  tries to close the span; a newline; a 10 KB text; `ghp_` and `sk-ant-` tokens.
- Markers: a comment by another user with a valid marker as its last line; a marker that
  is not the last line; a marker with a bad `uid`.
- `ownPr`: a closed PR; a PR on another branch; a fork PR with the same branch name; a
  link to another repository; a link with a different host.
- `pushOver`: a commit by `ann@example.com` on the branch; a branch that moved after the
  read.
- `ended`: `sk-ant-` in `summary.md`; `![](https://evil.example/x.png)` in the summary.
- `openPr` with `draft`: a 422 whose open PR has a head repository that is not
  `vars.repo`.

## Tests

The tests use the fake `fetch` and the real `git` against a local origin, as
`build.test.ts:53-77` does. Run them with the command in the README.

| File | Test | Proves |
|---|---|---|
| `contrib/dev-cue/lib.test.ts` | the attack inputs for `safeText`; `progressBody` for each state (B1 to B4), with no cost and a bad `uid`; the marker regex; `postOnce` skips a marker by the PR's author and ignores one by another user or not on the last line; `ownPr` for each input above; `openPr` with `draft` (POST body, 422 with a foreign head repository); `foreignCommits` and `pushOver`; `markReady` (the GraphQL body, a 200 with `errors`, a PR that is not a draft); `prCounts` is false for a draft; `.cue/gate.ts` equals `internal/gate/kit/gate.ts` | the helpers |
| `contrib/dev-cue/plan.test.ts` | council `progress`: the first call pushes the placeholder with an empty lease and opens a draft, and returns `link`; an existing branch is not pushed; a later call only edits the body; a step posts one comment, and a second call posts none; Waiting and Stuck comments; a closed `pr_link` returns `gone` and writes nothing; a `revise` item returns nothing; council `ended` per reason, with the draft: `done` patches and marks ready, `gone` and `dismissed` comment and close, `stuck` and `reopened` write nothing, no `doc.md` closes the draft; `ended` with a commit by another author fails with the SHA; `ended` with an empty `pr_link` opens a ready PR as before | the council gate |
| `contrib/dev-cue/build.test.ts` | build `progress`: the placeholder is the task file with the new status; `fix`, `ask`, and `revise` items return nothing; build `ended` with a draft: `pushOver`, no `openPr`, ready; no changed file closes the draft; `sk-ant-` in the summary is refused on both paths; `check` skips a draft PR and makes no fix item | the build gate |
| `contrib/dev-cue/review.test.ts` | `check` reports no item for a draft PR whose checks passed | the review gate |
The skills are prompts. This spec adds no test for them. The reviewer reads the two
`SKILL.md` changes in the build PR.

## Open questions

1. **Does the App's installation token run `markPullRequestReadyForReview`?** The
   engineering design says that only GraphQL can mark a draft ready, and asks this spec to
   check it. This spec could not: it has no network. Suggestion: build it as designed.
   The first real run shows it. When GitHub refuses, `ended` fails and the item waits in
   the inbox with the draft intact. Fix the permission, then run `cue retry`.
2. **A hand merge of a build draft moves the task to Done.** The build placeholder is the
   task's status change, as the engineering design says. A person who merges the draft
   before `ended` runs moves the task to Done with no code. The body warns against it.
   Suggestion: keep the placeholder. Rejecting a merge needs a branch rule, and that is
   outside cue.
3. **A PR with 100 comments or more makes the progress hook fail.** `readComments`
   (`lib.ts:817`) refuses a full page, so cue cannot check the markers. Suggestion: accept.
   The hook backs off and gives up after 5 failures, and `ended` still runs. A draft that
   gets 100 comments is rare.
