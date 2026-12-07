# CUE-17: Merge only PRs that a review approved

This spec is slice 1 of 2: the `auto-merge` gate rule. Slice 2 (`CUE-17.2`) adds the review App
and changes the `review` job. The design is in `docs/specs/cue-17/engineering.md`.

## Problem

The `review` job (CUE-8) and the `auto-merge` job (CUE-14) ignore each other.

- `auto-merge` reads no review. Its rules are the base, the draft state, the fork, the author,
  `cue-stop`, the deny list, CI, and Jev (`contrib/dev-cue/auto-merge.gate.ts:253-289`).
- When CI passes, both jobs start. `auto-merge` needs one Jev call. `review` runs a model for
  minutes. A build PR that passes the rules merges before its review arrives.
- A person's "Request changes" review does not stop `auto-merge` either.
- `main` has no branch protection (a private repository on the free plan). The gate is the
  only check.

The owner of the repository carries the cost: a PR merges that nobody approved.

## Goal

After this slice, `auto-merge` merges a PR only when a trusted reviewer approved its head
commit and no review blocks it.

- A PR with no current approval waits. The log says why.
- An approval counts from a writer. It counts from the review bot too, when the var
  `review_bot_id` names that bot. The var is empty after this slice, so only a writer counts.
- A `CHANGES_REQUESTED` review blocks the merge (rules below).
- The deny list, CI, `cue-stop`, the fork and author rules, and Jev still apply. The new rule
  replaces none of them.
- A waiting PR costs few calls and no Jev call.

## Not in scope

Slice 2 covers these:

- The review App, its token `CUE_REVIEW_TOKEN`, and its setup.
- The `review` job posting `APPROVE` or `REQUEST_CHANGES`.
- `requestFrom` accepting the review bot's `CHANGES_REQUESTED`.
- The real value of `review_bot_id` in the job files.

Also out of scope:

- Reviewing task, plan, council, and spec PRs. They need a writer's approval, and they do
  not merge on their own.
- A command to review an old PR again.
- Go packages, the store, and the job schema.

## Design

All changes are in `contrib/dev-cue/`, plus one Go test file.

### The order of the rules

`handle` in `auto-merge.gate.ts:248` gets this order. Rule 5 is new.

1. the base and the draft state; 2. the fork; 3. a cue branch or a writer; 4. `cue-stop`;
5. **approved**; 6. the changed files and the deny list; 7. CI; 8. Jev.

Rule 5 runs before the changed-files read (line 264), so a waiting PR is cheap. It makes at
most these calls: one `readReviews` (`lib.ts:945`), cached `canWrite` calls (`lib.ts:790`),
and one issue-events read. It runs before the marker replay (line 273), so a withdrawn
approval also stops a head that has a `merge` marker. Add `waitsForApproval` to the summary
(`N wait for an approval`), and update the header comment (lines 8-18).

### `approval()`

Add a pure function to `auto-merge.gate.ts`. A unit test proves each case.

```ts
export function approval(reviews: GhReview[], head: string, botId: number | null,
  writer: (login: string) => Answer, dismissedBy: (reviewId: number) => GhUser | "error")
  : { by: "bot" | "writer" } | { wait: string } | { error: string }
```

`writer` and `dismissedBy` return cached answers that `handle` fills before it calls
`approval`. The function applies these steps:

1. **Who counts.** An approval counts from the review bot (`user.type === "Bot"` and
   `user.id === botId`). It also counts from a person that `isPerson` (`lib.ts:781`) and
   `canWrite` accept. A `CHANGES_REQUESTED` counts from the review bot, or from any person,
   with no write check: a block needs less trust than an approval. Reviews from other bots
   and from `vic-cue` count for nothing.
2. **The newest review of each author.** For each author that counts, take the newest review
   with state `APPROVED`, `CHANGES_REQUESTED`, or `DISMISSED`. Sort by `submitted_at`, then
   by `id`. A `COMMENTED` review changes nothing.
3. **A dismissal.** A person's `DISMISSED` review clears that person's block only when the
   actor of its `review_dismissed` issue event passes `isPerson` and `canWrite`. A dismissal
   by a bot, by the review App, or by a non-writer leaves the block in place. A missing event
   or a failed read holds the PR. The gate reads the issue events only when a `DISMISSED`
   review exists. It shares the read with `stopLifted`.
4. **The decision.** The PR is approved when at least one author's newest state is `APPROVED`
   with `commit_id === head`, and nothing blocks. A person's `CHANGES_REQUESTED` blocks on
   any commit. The bot's `CHANGES_REQUESTED` blocks only on the head.
5. **Errors.** `canWrite` answers "error", or `readReviews` returns null (a refused read or a
   full page): the gate holds the PR and the log says why.

A person's "Request changes" on an old head still blocks, until that person approves or a
writer dismisses it. This is how branch protection works. It is stricter than the task text
("no newer `REQUEST_CHANGES`"). See Open questions.

The bot's request blocks only on the head. Its newest review can stay on an old head for
good. A writer's approval on a new head then merges the PR.

### Where the bot's approval counts

The review bot's approval counts only when both conditions hold:

- The branch matches `BRANCH_RE` (`lib.ts:661`), a build branch. Task, plan, council, and
  spec PRs need a writer's approval.
- No changed path is a steering path. After rule 6 reads the files, the gate holds a PR that
  only the bot approved when `isSteering` matches a path, or when the file list is cut.

Move `isSteering` from `review.gate.ts:41` to `lib.ts`, and import it in both gates. It covers
`backlog/`, `docs/specs/`, and skills, which `DENY` (`auto-merge.gate.ts:53`) does not.

### `cue-stop` and `stopLifted`

Rule 4 checks only `hasStop` (line 262). The review token in slice 2 can remove a label. For a
PR with an approval, the gate also calls `stopLifted` (`lib.ts:816`), as the review gate does.
A label that the main App, another bot, or a non-writer removed holds the PR.

### The deny list

No change. A PR that changes a path on `DENY` never merges by the gate, also with a writer's
approval. A person merges it by hand.

### `lib.ts` and the var

- `GhUser` (`lib.ts:766`) gets `id?: number`. `GhReview.user` already uses it.
- `auto-merge.gate.ts` declares the var `review_bot_id` (`t.string().optional()`). The check
  throws when it is set and is not digits, as it does for `app_id` (line 230). An empty or
  missing value gives `botId = null`. This slice reads the var in the gate only. Slice 2 adds
  `RevCtx.reviewBotId`.
- `auto-merge.yaml` gets `review_bot_id: ""` under `vars`, with a comment that slice 2 fills it.

### Logs

A PR that waits posts no comment, as with CI (line 269). The log gets one line with the reason.
Each wait has its own reason, for example:

- `waits for an approval: no review`
- `waits for an approval: the approval names <old sha12>, the head is <sha12>`
- `held: a review blocks the merge`

The log never holds review text or a login of a stranger.

### The race

A review can arrive between the read and the merge. `mergePr` pins the head SHA, so the window
covers only a new review on the same head, for one call. The design accepts this.

### Rollout

Slice 1 has no off switch. With `review_bot_id` empty, only a writer's approval counts. An old
`auto-merge.yaml` with the new gate waits too. After this slice, every PR needs a writer's
approval until slice 2 is installed. To roll back, run `cue pause job:auto-merge`.

### docs/design.md

Check for a section on `auto-merge`. If one exists, add the rule "approved" and the new order.
If none exists, change nothing there, and record the rule in the header comment and the README
section "Merge while away" (`contrib/dev-cue/README.md`).

## Security

**What is allowed now that was refused before:** nothing. The rule adds a refusal. A PR that
merged without a review now waits.

**What changes in trust:** an approval counts only from a writer, or from the review bot ID.
The gate matches the numeric ID, not a login. A bot approval never counts off a build branch,
on a steering path, or with a cut file list. An edited review keeps its `commit_id`, so an edit
cannot move an approval to a new head.

**The guard, the policy, and the secrets do not change in this slice.** The new token comes in
slice 2, with its attack inputs for `internal/guard/attacks_test.go`. No new test of that file
belongs here.

**Tests that show what is still refused:** see Tests, "Trust" and "Blocks".

## Tests

Use the existing helpers in `contrib/dev-cue/auto-merge.test.ts`. "CR" is a
`CHANGES_REQUESTED` review. Each case holds the PR unless it says "merges".

**`contrib/dev-cue/auto-merge.test.ts`**

- Missing or stale: no review; an approval on an old head; `readReviews` null; `canWrite`
  error.
- Blocks: an approval, then a person's CR; a person's CR on an old head, then the bot's
  approval; a person's CR dismissed by the bot; a failed issue-events read; the bot's CR on the
  head with a writer's approval; a `merge` marker, then a newer CR.
- Trust: an approval from another bot, from `vic-cue`, or from a non-writer; the bot's
  approval off a build branch, on `docs/specs/x.md`, with a cut file list, or with
  `review_bot_id` unset; a deny-list path with an approval; `cue-stop` removed by a bot.
- Merges: the bot's approval on a build PR; a writer's approval on a spec PR; a person's CR
  dismissed by a writer, then an approval; the bot's CR on head A, a steering `COMMENT` on B,
  and a writer's approval on B.
- Cost: a waiting PR calls no Jev and reads no files. With 30 waiting PRs before it, an
  approved PR merges in one check.
- Var: a non-digit `review_bot_id` fails the check. An empty one is valid.
- Existing tests: add an approval to each existing "merges" case, so they pass under the new
  rule.

**`contrib/dev-cue/review.test.ts`**: `isSteering` imports from `lib.ts`. Its existing tests
pass unchanged.

**`contrib/dev-cue/lib.test.ts`**: a test that `isSteering` is exported from `lib.ts` with the
same answers for the paths of the current list.

**`internal/daemon/automerge_e2e_test.go`**: add a reviews route to the fake GitHub. An
approved PR merges. A PR with no review does not merge.

**`internal/gate/contrib_test.go`**: the test that loads the shipped job files accepts the new
var in `auto-merge.yaml`. Change it only if it fails.

CI runs these tests. This spec drafting run did not run them.

## Open questions

1. **A person's old "Request changes".** The design blocks a merge while any person's newest
   review is `CHANGES_REQUESTED`, also on an old head. The task says "no newer
   `REQUEST_CHANGES`". Suggest: keep the stricter rule, as branch protection does.
2. **Non-build PRs.** Task, plan, council, and spec PRs need a writer's approval, so they no
   longer merge on their own. Suggest: accept this. Reviewing them is a separate task.
3. **Steering paths.** A build PR that changes `backlog/` or `docs/specs/` waits for a writer.
   Suggest: accept this, and count the waits after a week.
4. **Old COMMENT-only PRs.** They wait for a push or a writer. Suggest: no re-review command
   now.
5. **Spike 1 and the bot ID** need a person (engineering design, "Spikes"). The person runs
   the spike and gives the bot's user ID to the build of slice 2. This slice does not need
   either.
