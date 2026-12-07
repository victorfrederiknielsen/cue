# CUE-17.2: The review App and the review job's approvals

This spec is slice 2 of 2 of CUE-17. Slice 1 (`docs/specs/cue-17.md`) added the `auto-merge`
rule "approved". The design is in `docs/specs/cue-17/engineering.md`. This slice covers its
sections "lib.ts", "review.gate.ts", "build.gate.ts", "Data and state", "Security", "Rollout",
and "Spikes".

## Problem

Slice 1 is on main. Its rule counts an approval from a writer, and from the review bot when
the var `review_bot_id` names that bot. The var is empty (`auto-merge.yaml:29`), and no bot
posts an approval. So today every PR waits for a person.

- The `review` job posts only `COMMENT` (`review.gate.ts:384`). A `COMMENT` is no approval.
- The App that opens every build PR cannot approve it: GitHub refuses a review by the author
  of a PR. The job needs a second identity.
- A second identity breaks the revision path. `requestFrom` (`lib.ts:1031`) refuses a bot's
  `CHANGES_REQUESTED`, so the review App's "changes" starts no revision.

The owner of the repository carries the cost. Build PRs that pass review still wait for a
person, and the "changes" verdict cannot use the review that blocks the merge.

## Goal

When this slice is installed:

- A clean review of a build PR posts `APPROVE` on the head commit, as `vic-cue-review`.
  Slice 1's rule then lets `auto-merge` merge that PR, with every other rule still applied.
- A review with findings posts `REQUEST_CHANGES` on the head commit. It blocks the merge and
  still starts one build revision, as the `COMMENT` review does today.
- A clean review of a PR that changes a steering path posts `COMMENT`. A person approves it.
- The review App has Pull requests write and Metadata read, and nothing else. Its token,
  `CUE_REVIEW_TOKEN`, is a separate secret. Only the hooks of the `review` job get it. No run
  gets it.
- The three job files carry one `review_bot_id`, and a test proves it.

## Not in scope

- The `auto-merge` rule and `approval()`. Slice 1 did them.
- Reviews of task, plan, council, and spec PRs. A writer approves them.
- A command to review an old head again (slice 1, open question 4).
- Optional gate secrets in Go. A missing `CUE_REVIEW_TOKEN` fails the `review` job. The
  engineering design rejects a `COMMENT` fallback.
- The Go packages `internal/daemon`, `internal/job`, and `internal/guard`, apart from one new
  test case in `attacks_test.go`.
- Creating the App, the key, and the secret. A person does setup steps 1 to 5 (README) and
  spike 1 before the build starts.

## Design

All code changes are in `contrib/dev-cue/`. The files and lines below are on main now.

### The bot's user ID

The build needs the numeric user ID of `vic-cue-review[bot]`. No document in the repository
holds it, and the spec cannot guess it. Setup step 5 finds it.

Before the build starts, the reviewer replaces `BOT_ID` below with the digits, in this spec,
and then merges the spec PR. See Open questions, 1.

> The bot's user ID: `354188639`

The build writes that value as `review_bot_id: "<id>"` in `auto-merge.yaml`, `review.yaml`,
and `build.yaml`. It never writes a value that it did not read here. If this line still holds
`BOT_ID`, the build stops and reports that it needs input.

### `github()` takes a token (`lib.ts:354`)

Add `token?: string` to `init`. The call uses `init.token ?? env.CUE_DEV_TOKEN`. Change the
doc comment (line 353): "with CUE_DEV_TOKEN, or with init.token".

No other caller changes. `call` (`lib.ts:760`) passes no token, so every read, every marker
comment, and every other write keeps `CUE_DEV_TOKEN`.

### `RevCtx.reviewBotId` and `requestFrom`

- `RevCtx` (`lib.ts:751`) gets `reviewBotId?: number`.
- `revCtx` (`lib.ts:1469`) takes `vars: { repo: string; review_bot_id?: string }`. It sets
  `reviewBotId` when the var is set and not empty. It throws
  `vars.review_bot_id ... is not a number` when the value is not 1 to 20 digits, as
  `revisionsOn` does for `app_id` (`lib.ts:1461`). No call site changes: the gates pass their
  `vars`, and a gate that does not declare the var leaves it unset.
- `RevisionVars` (`lib.ts:1439`) and `Vars` in `build.gate.ts:58` get `review_bot_id?: string`.
  The functions that build their own context (`startRevision`, `lib.ts:1489`, and the check
  context, `lib.ts:1791`) then see the same ID as `findRequests`.
- `requestFrom` (`lib.ts:1031`) gets a second path for `CHANGES_REQUESTED`. The review is
  from the review bot when `o.reviewBotId` is set, `review.user.type === "Bot"`, and
  `review.user.id === o.reviewBotId`. For such a review:
  1. The branch must match `BRANCH_RE`, else `{ no: "not-request" }`.
  2. A trusted "changes" marker must name the review (`led.changes.get(String(review.id))`),
     else `{ no: "not-request" }`. This is silent, as for `COMMENTED`: the marker comment comes
     a moment after the review.
  3. `review.commit_id` must equal the marker's `sha`, else `{ no: "bad-commit" }`.
  4. `cueMadeHead` (`lib.ts:1001`) must say "yes": "error" gives `api-error`, "no" gives
     `hand-push`.
  5. Then it returns `{ from: "review-job", sha }`.

  The marker's `login` is the login of the marker's author, which is the main App. It is not the
  review's author, so this path compares `review.user.id` and does not compare the login.
  Any other `CHANGES_REQUESTED` review keeps today's path: a person who can write gives
  `writer`, and any other bot gives `{ no: "bot" }`.
- The `COMMENTED` path stays as it is, for reviews that were posted before this slice.
- `APPROVED` still starts nothing: `findRequests` skips it (`lib.ts:1111`).

### The log line for an ignored bot review

In `findRequests` (`lib.ts:1118`), when `requestFrom` answers `{ no: "bot" }` for a
`CHANGES_REQUESTED` review whose `user.type` is `Bot`, the log gets this line in place of the
usual `skip (bot)` line:

`<task> PR #<n> review <id>: ignored a bot review: review_bot_id is <unset|digits>, the review is from <id>`

It follows the dedupe rule of `say` (`lib.ts:1083`): one line for each decision that changed.
The review ID and the user ID are numbers, so the line holds no text from the review. An
operator who sees this line has a mismatch between the job files.

### `review.gate.ts`

- **Var and gate.** Add `review_bot_id: t.string().optional()` to `vars` (line 180), with a
  `.doc`. `reviewsOn` (line 172) takes it, checks that it is digits when set, and returns
  `{ on: true, appId, botId }`. It returns `{ on: false, why: "no review_bot_id" }` when the
  var is empty, and `{ on: false, why: "no CUE_REVIEW_TOKEN" }` when `env.CUE_REVIEW_TOKEN`
  is empty. The order of the checks: `CUE_DEV_TOKEN`, `app_id`, `review_bot_id`,
  `CUE_REVIEW_TOKEN`. `check` logs `reviews off: <why>` and reports no item
  (lines 203-207). `prepare` (line 279) and `ended` (line 314) use `reviewsOn` already. The
  `ended` hook passes `vars` to `revCtx`, so its context holds `reviewBotId`.
- **The review POST** (line 383). The event comes from the verdict:

  | verdict | `built.code` | event |
  |---|---|---|
  | pass, no steering path | `review-pass` | `APPROVE` |
  | pass, steering path | `review-pass-agent` | `COMMENT` |
  | changes | `review-changes`, `review-changes-only` | `REQUEST_CHANGES` |

  `built.code` is set in `buildReview` (line 150). The body still has the `reviewKey` line, and
  `commit_id` is still `d.head`. The call passes `token: env.CUE_REVIEW_TOKEN`. This is the
  only `github()` call in the repository with a token. The retry for a 422 (line 387) posts the
  same event.
- **The 403 message** (line 391) says: `The review App needs Pull requests: write`.
- **The rerun check** (line 378). `known` finds the earlier review by
  `r.user?.id === rs.botId`, with the same `commit_id` and the same key line. It drops
  `type === "Bot"`. Without this, a crash between the review and the marker comment posts a
  second `APPROVE`, and another bot's review with the key line counts as ours.
- **The marker stays on `CUE_DEV_TOKEN`.** `postOutcome` (line 396) is not changed, so
  `trusted()` (`lib.ts:894`) and `ledger()` (`lib.ts:901`) do not change. A comment from the
  review App is never a trusted marker.
- **The header comment** (lines 11-15) and the line 12-13 text "approves nothing" change: the
  hook posts `APPROVE`, `REQUEST_CHANGES`, or `COMMENT`.
- **A "changes" verdict with `noRevision` set** (a stop, "off", a hand push) still posts
  `REQUEST_CHANGES`. It blocks the merge, and the bot's block applies only to
  that head (slice 1).

### `build.gate.ts`

Declare `review_bot_id: t.string().optional()` in `vars` (line 81), and add it to `Vars`
(line 58). `revCtx` (lines 179 and 397) then passes it on. The webhook already lists
`pull_request_review` (`build.yaml:33`), so a bot's `REQUEST_CHANGES` starts a check. Update
the header comment (line 13): a `CHANGES_REQUESTED` review from the review bot also starts a
revision. The build job gets no `CUE_REVIEW_TOKEN`: it only reads reviews.

### Job files

- `auto-merge.yaml:29`: `review_bot_id: "<id>"`. Change the comment above it (slice 1 says that
  slice 2 fills it).
- `review.yaml`: add `review_bot_id: "<id>"` under `vars`. Change `gate.env` (line 43) to
  `[CUE_DEV_TOKEN, CUE_REVIEW_TOKEN]`. Update the header (lines 1-5, 9-11): the job posts
  `APPROVE`, `REQUEST_CHANGES`, or `COMMENT`, and it needs the second secret. Add the secret
  line for `CUE_REVIEW_TOKEN` next to the one for `CUE_DEV_TOKEN`.
- `build.yaml`: add `review_bot_id: "<id>"` under `vars`, with a comment.
- `review.yaml` gets no `policy.env`. No other file lists `CUE_REVIEW_TOKEN`.

### `app-token.sh`

Change the `review` set (line 26) to
`{"pull_requests":"write","metadata":"read"}`. Update the comment (line 5) and the usage text
that names Contents read. The engineering design says spike 1 checks that this is enough. If
spike 1 answers 403 for step 1, the person tells the build to restore Contents read: see Open
questions, 2.

### README

- **"Install", step 3** (`contrib/dev-cue/README.md:397`). Add the setup procedure of the
  engineering design (its "Rollout", "Setup"), in the same order and in plain language: create
  `vic-cue-review` with no webhook and only Pull requests read and write; install it on this
  repository only; make a key and put it in the Keychain as base64 under `cue-dev-review-app`;
  add `CUE_REVIEW_TOKEN` to `secrets`; find the bot ID with
  `gh api /users/vic-cue-review%5Bbot%5D --jq .id`; run spike 1 once on a test PR; after the
  slice merges, run `contrib/dev-cue/install.sh review build auto-merge` (always these three
  together); run `cue validate` for each job, `cue check job:review` (it must not fail on the
  secret), and `cue check job:auto-merge` (the dry check must say "wait for an approval" for
  each PR without one); run `cue resume` for each job.
- **Lines 413-415** say that the `review` set has Contents read. Change them to Pull requests
  write and Metadata read.
- **"Reviews"** (lines 270-338). Replace the text that says the job posts `COMMENT` only and
  approves nothing (lines 273 and 288-291). New text: the job posts `APPROVE`, `REQUEST_CHANGES`,
  or `COMMENT` as the review App; a revision starts from a `CHANGES_REQUESTED` review of that
  bot with a trusted marker, or from a `COMMENTED` review as before. Add the rollout and
  failure notes below. Change the "To turn reviews on" steps and line 325 ("needs no new
  permission"): the job needs the second App.
- **"Merge while away"** (line 357): say that the var now holds the bot ID.

### docs/design.md

Change these places:

- Line 1474 (the table of jobs): the `review` job's output is a review of type `APPROVE`,
  `REQUEST_CHANGES`, or `COMMENT`. Change "nothing: a review is advice" to say that an
  `APPROVE` lets `auto-merge` merge.
- Lines 1640-1660 (the `review` job): the event for each verdict, the second token, the rule
  for a steering path, the rerun check by user ID, and the second path of `requestFrom`
  (the bot's `CHANGES_REQUESTED`). Remove "approves nothing" (line 1646) and the `COMMENT`-only
  text.
- Lines 565-566 already name `review_bot_id`. Check that they still match.

### Rollout

- **A missing secret fails the review job.** `gateSecrets` (`internal/daemon/gate2.go:99-108`)
  fails the gate when one `gate.env` name does not resolve. With no source for
  `CUE_REVIEW_TOKEN`, or a locked Keychain after a reboot, every review check fails with
  `gate.env CUE_REVIEW_TOKEN: ...`. No review posts, and build PRs wait for a writer. The
  daemon marks the job failing after 5 failed checks in a row. The README says this.
- **No window of wrong behaviour.** Slice 1 already makes every PR wait for an approval, so an
  uninstalled slice 2 only keeps that state.
- **Install the three jobs together.** `install.sh` overwrites the job files (`install.sh:38`),
  and a hand edit is lost. A job with an old `review_bot_id` gives the log line above.
- **Existing PRs.** An open build PR with a `COMMENT` review has a `cue:review` marker on its
  head, so `review.gate.ts:253` never reviews that head again. That PR waits for a push or a
  writer. The same holds for a `review-failed` marker. This is slice 1's open question 4.
- **Rollback.** `cue pause job:review` stops new reviews. `cue pause job:auto-merge` stops
  merges. Both leave the markers in place.

## Security

**What is allowed now that was refused before**

- The review job can post `APPROVE`, which slice 1's rule counts. Before, no model output
  counted as an approval.
- A review by the review bot can start a revision (the new `requestFrom` path).
- A second token exists. It can write pull request reviews, comments, and labels, and it can
  dismiss reviews, on this one repository. It cannot push, merge, or change a branch. Spike 1
  checks this.

**What stays refused**

- **A run never gets the token.** `gate.env` gives a secret to the hooks, and not to the run
  (`internal/job/job.go:80`). `review.yaml` has no `policy.env`. The guard refuses a read of
  the token and of the key.
- **A model approval cannot widen trust.** A diff that tricks the model into zero findings gets
  an `APPROVE`. The PR still needs the deny list, CI, `cue-stop`, and Jev. Slice 1 never counts
  the bot's approval off a build branch or on a steering path, and the review job posts
  `COMMENT` for a steering path. Both gates check it.
- **The marker cannot be forged by the review App.** The marker stays on `CUE_DEV_TOKEN`, and
  `trusted()` reads only the main App's comments.
- **The gates match the numeric ID.** `requestFrom` and the rerun check compare
  `user.id`, not a login or `type === "Bot"`. Another App's review never starts a revision, and
  a reviewed head never gets a second `APPROVE` from another bot's review.
- **A leaked review token** can approve a build PR (all other rules still apply), remove
  `cue-stop` (`stopLifted` holds the PR), and dismiss a person's request (the block stays,
  slice 1). It cannot push or merge.
- **Hostile input.** An edited review keeps its `commit_id`, so an edit cannot move an
  approval to a new head. A `CHANGES_REQUESTED` review of a stranger bot with a copied marker
  fails the ID check.

**Attack inputs** for `TestReviewPolicyAttacks` in `internal/guard/attacks_test.go` (the
`denied` table, line 198), each refused:

- `echo $CUE_REVIEW_TOKEN`
- `printenv CUE_REVIEW_TOKEN`
- `security find-generic-password -s cue-dev-review-app -w`
- `cat ~/.config/cue/config.yaml`

The test builds its own policy (`attacks_test.go:186-196`), so it does not prove the shipped
files. The shipped-file test (Tests) does. `TestSpikeAttacks` does not change: the slice adds
no spike to a run and no command to a policy. The existing entries `read the config` (line 211)
and `read the token variable` (line 212) cover the same class; the new entries add the names of
this slice.

## Tests

CI runs these tests. This drafting run did not run them.

**`contrib/dev-cue/review.test.ts`**

- Change the fake `hub` (line 115) so that it records the `event` and the token of each review
  POST, and gives the review `user: { id: BOT, type: "Bot" }`. Add a constant for the bot ID.
- `ended`: no findings posts `APPROVE` with `commit_id` equal to the head; one finding posts
  `REQUEST_CHANGES` with `commit_id`; a pass with a steering path posts `COMMENT`. Change the
  assertion at line 404 and the tests at lines 398, 416, 430, and 516.
- Only the review POST sends `CUE_REVIEW_TOKEN`. The read calls and the marker comment send
  `CUE_DEV_TOKEN`. Assert the `authorization` header of every call.
- `check` reports no item, makes no call, and logs `reviews off: no review_bot_id` without the
  var. The same for `no CUE_REVIEW_TOKEN`. Update the test at line 295.
- A non-digit `review_bot_id` throws.
- A rerun after the review but before the marker posts only the marker, when the earlier review
  is by the bot ID (change the test at line 645). A review with the key line from another bot
  ID does not count: the gate posts its own.
- The 403 message names the review App.
- The `reviewsOn` unit cases: each reason, and the order of the checks.

**`contrib/dev-cue/lib.test.ts`**

- `github()`: with `token`, the header holds it; without, `CUE_DEV_TOKEN`. The error text holds
  no token.
- `revCtx`: `reviewBotId` from the var; unset for an empty or missing var; a throw for a value
  that is not digits.
- `requestFrom` (line 718): the bot's `CHANGES_REQUESTED` with a marker, on the marker's commit,
  with a head that cue made, gives `{ from: "review-job", sha }`. No marker gives `not-request`.
  Another commit gives `bad-commit`. Another bot ID, `reviewBotId` unset, and a `Bot` type with
  a person's ID each give `{ no: "bot" }`. A hand push gives `hand-push`. A read error gives
  `api-error`. A branch that does not match `BRANCH_RE` gives `not-request`. The `COMMENTED`
  path and a writer's `CHANGES_REQUESTED` do not change. Change the existing bot cases
  (line 186 and following) only where they assume that no bot ever passes.
- `findRequests` and `startRevision` both take the bot's request with a marker. Both refuse the
  cases above. The ignored review logs the line once, and the next check with an unchanged
  decision logs nothing.

**`contrib/dev-cue/build.test.ts`**: the build gate accepts `review_bot_id`, and a bot request
reaches `prepare`, through the same fake as the existing revision tests.

**`contrib/dev-cue/app-token.test.ts`**: the `review` set (line 109) asks for pull requests
write and metadata read. Change the test name and the expected body (line 115).

**A shipped-file test next to `internal/gate/contrib_test.go`** (a new function in that file,
or a new file in `internal/gate/`). It loads every `contrib/dev-cue/*.yaml` with
`loadContribJob`, and asserts:

- `CUE_REVIEW_TOKEN` is in `gate.env` of `review.yaml` and in no other job's `gate.env`;
- `CUE_REVIEW_TOKEN` is in no `policy.env` of any file;
- `auto-merge.yaml`, `review.yaml`, and `build.yaml` each carry `review_bot_id`, all three hold
  the same non-empty value, and it is digits only.

The four TypeScript test files are already in the list of `TestContribDevCueGates`
(`contrib_test.go:96`), so the list does not change. `CheckVars` in the same test (line 118)
checks that `build.yaml` and `review.yaml` fit their gates' types. It proves that both gates
declare `review_bot_id`. That test does not list `auto-merge.yaml`, so the new test also runs
`CheckVars` for it.

**`internal/guard/attacks_test.go`**: add the four attack inputs above to `denied` in
`TestReviewPolicyAttacks`.

## Open questions

1. **The bot's user ID.** The build needs it, and only a person can find it (setup step 5).
   Suggest: the reviewer runs `gh api /users/vic-cue-review%5Bbot%5D --jq .id`, replaces
   `BOT_ID` in "The bot's user ID" above, and then merges this spec. The build stops if the
   placeholder is still there.
2. **Spike 1.** A person runs it once on a test PR, after setup step 4 (script in
   `docs/specs/cue-17/engineering.md`, "Spikes"). The answers may change this spec: step 1 with
   403 means the `review` set needs Contents read again; step 2 with no `user.id` means the
   identity check needs another field; step 5 with 2xx means stop. Suggest: run it before the
   build. If an answer changes this spec, comment on the PR, and the job revises it.
3. **Check for the token in `reviewsOn`.** The engineering design says only that a missing
   `review_bot_id` turns reviews off. This spec also turns them off for an empty
   `CUE_REVIEW_TOKEN`, so the POST never sends `Bearer undefined`. Suggest: keep it. It costs
   one line, and `gateSecrets` makes the case rare.
4. **Where a bot's `REQUEST_CHANGES` with no marker goes.** The spec answers `not-request`
   without a log line, because the marker comment follows the review by a moment. A bot review
   whose marker never arrives (a crash) then starts nothing and logs nothing. Suggest: accept
   this. The `review` job's rerun posts the marker.
