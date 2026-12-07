# CUE-17 engineering design: merge only PRs that a review approved

## Summary

**Two findings about today's code first.**

- A second App breaks the revision path. `requestFrom` refuses a bot's `CHANGES_REQUESTED`
  (`contrib/dev-cue/lib.ts:1003`), and needs the reviewer to be the marker's author
  (`lib.ts:1013`). Without a change, the review App's "changes" starts no revision.
- A gate secret cannot be optional. `gateSecrets` (`internal/daemon/gate2.go:99-108`) fails
  the gate when one `gate.env` name does not resolve. So the new token is a hard setup step,
  with no `COMMENT` fallback.

The design:

1. `auto-merge` gets a new rule, **approved**, right after the `cue-stop` rule. A PR merges
   only when some trusted reviewer's newest review is `APPROVED` on the head commit, and no
   current `CHANGES_REQUESTED` blocks it. The rule adds to the other rules and replaces none:
   the deny list, CI, `cue-stop`, and Jev stay.
2. A second GitHub App, `vic-cue-review`, posts the `review` job's reviews: `APPROVE` for a
   pass, `REQUEST_CHANGES` for "changes". Its token, `CUE_REVIEW_TOKEN`, is a separate secret
   that only the review gate's hooks get.
3. The gates know the review App by the numeric user ID of its bot, in a new var
   `review_bot_id`, shipped in the job files. Without that var, only a writer's approval
   counts. No PR falls back to the old rules.
4. Two slices: the gate rule first, then the App and the `review` job.

## Design

All changes are in `contrib/dev-cue/`. No Go package, store, or job schema changes.

### auto-merge.gate.ts: the rule "approved"

The new order of the rules:

1. the base and the draft state; 2. the fork; 3. a cue branch or a writer; 4. `cue-stop`;
5. **approved** (new); 6. the changed files and the deny list; 7. CI; 8. Jev.

The rule runs before the changed-files read (`auto-merge.gate.ts:264`). The gate reads PRs in
number order (line 299) within `MERGE_CALLS = 120` calls (line 43). So a waiting PR must be
cheap: one `readReviews` call, cached `canWrite` calls, and at most one issue-events read. It
costs no Jev call. The rule also runs before the marker replay (line 273), so a withdrawn
approval stops a head that has a `merge` marker.

The rule is a pure function, so a unit test proves each case:

```ts
export function approval(reviews: GhReview[], head: string, botId: number | null,
  writer: (login: string) => Answer, dismissedBy: (reviewId: number) => GhUser | "error")
  : { by: "bot" | "writer" } | { wait: string } | { error: string }
```

The function applies these steps:

1. **Who counts.** An approval counts from the review bot (`user.type === "Bot"` and
   `user.id === botId`), or from a person that `isPerson` (`lib.ts:781`) and `canWrite`
   (`lib.ts:790`) accept. A `CHANGES_REQUESTED` counts from the review bot or from any person,
   with no write check: a block needs less trust than an approval. Reviews from other bots,
   and from `vic-cue`, count for nothing.
2. **The newest review of each author.** For each author that counts, take the newest review
   with state `APPROVED`, `CHANGES_REQUESTED`, or `DISMISSED`. Sort by `submitted_at`, then by
   `id`. A `COMMENTED` review changes nothing.
3. **A dismissal.** A person's `DISMISSED` review clears that person's block only when the
   actor of its `review_dismissed` issue event passes `isPerson` and `canWrite`. A dismissal by
   a bot, by the review App, or by a non-writer leaves the block in place. A missing event or
   a failed read holds the PR. The gate reads the issue events only when a `DISMISSED` review
   exists, and shares the read with `stopLifted`.
4. **The decision.** The PR is approved when at least one author's newest state is `APPROVED`
   with `commit_id === head`, and nothing blocks. A person's `CHANGES_REQUESTED` blocks on any
   commit. The bot's `CHANGES_REQUESTED` blocks only on the head.
5. **Errors.** `canWrite` answers "error", or `readReviews` returns null (a refused read or a
   full page): the PR is held, and the log says why.

A person's "Request changes" on an old head still blocks, until that person approves or a
writer dismisses it. This is how branch protection works. It is stricter than the task's
"no newer `REQUEST_CHANGES`", and it means that a model approval never overrides a person.
See Open questions.

The bot's request blocks only on the head. Its newest review can stay on an old head for good:
the next review can be a steering `COMMENT`, or fail, or the PR can reach the revision limit.
A writer's approval on the new head must then merge the PR. The head still lacks the bot's
approval, so this does not weaken the gate.

**Where the bot's approval counts.** The review bot's approval counts only when both hold:

- the branch is a build branch (`BRANCH_RE`). Task, plan, council, and spec PRs need a
  writer's approval. The review job reviews only build PRs, so a bot approval on another PR
  can only come from a leaked token or a bug;
- no changed path is a steering path. After rule 6 reads the files, a PR that the bot alone
  approved is held when `isSteering` matches a path, or when the file list is cut.
  `isSteering` moves from `review.gate.ts:41` to `lib.ts`, so both gates use one list. It
  covers `backlog/`, `docs/specs/`, and skills, which `DENY` does not.

**`cue-stop` uses `stopLifted`.** Rule 4 checks only `hasStop` (line 262). The review token
has Pull requests write, which can remove a label. For a PR with an approval, the gate also
calls `stopLifted` (`lib.ts:816`), as the review gate does (`review.gate.ts:254`). A label that
the main App, another bot, or a non-writer removed holds the PR.

**The deny list stays as it is.** A PR that changes a path on `DENY` never merges by the gate,
also with a writer's approval. A person merges it by hand.

**Logs and summary.** A PR that waits posts no comment, as with CI (line 269), so comments do
not pile up. The log gets one line with the reason, such as
`waits for an approval: the approval names <old sha12>, the head is <sha12>`. Each wait in the
function above has its own reason. The summary gets `N wait for an approval`.

**The race.** A review can arrive between the read and the merge. `mergePr` pins the head SHA,
so the window covers only a review on the same head, for one call. The design accepts this.

### lib.ts

- `github()` (`lib.ts:354`) gets an optional `token` field in `init`. Without it, the call uses
  `CUE_DEV_TOKEN`, as today. Only the review POST passes `CUE_REVIEW_TOKEN`.
- `GhUser` (`lib.ts:766`) gets `id`. `GhReview.user` uses `GhUser`.
- `RevCtx` (`lib.ts:751`) gets an optional `reviewBotId`, and `revCtx` (`lib.ts:1439`) reads it
  from `vars.review_bot_id`. No call site changes. Both revision paths of the build job then
  see the same ID: `findRequests` in check (`build.gate.ts:224`) and `startRevision` in prepare
  (`build.gate.ts:271`, which builds its own context at `lib.ts:1459`).
- `requestFrom` (`lib.ts:1001`) reads `o.reviewBotId`. A `CHANGES_REQUESTED` review from that
  bot takes the review-job path: a trusted "changes" marker names the review, the review is on
  the commit that the marker names, and cue made that commit. Line 1013 compares
  `review.user.id` with the bot ID, not with the marker author. The `COMMENTED` path stays, for
  reviews from before the change. A person's `CHANGES_REQUESTED` stays as it is.
  `findRequests` skips `APPROVED` (`lib.ts:1081`), so an approval starts nothing.
- A bot's `CHANGES_REQUESTED` that `requestFrom` refuses because `reviewBotId` is unset or
  different gets one log line in `findRequests`: `ignored a bot review: review_bot_id is <unset
  or n>, the review is from <id>`. An operator then sees a job-file mismatch.
- `isSteering` moves here from `review.gate.ts`.

### review.gate.ts

- In `ended`, the review POST (`review.gate.ts:397`) uses event `APPROVE` for a pass and
  `REQUEST_CHANGES` for "changes", with `commit_id` set to the head, and the token
  `CUE_REVIEW_TOKEN`.
- **A pass on a steering path posts `COMMENT`.** When the code is `review-pass-agent`
  (line 164), the review approves nothing. A person approves such a PR.
- `reviewsOn` (line 186) needs `review_bot_id` too. Without it, the check reports no item and
  logs `reviews off: no review_bot_id`.
- The rerun check (line 392) finds an earlier review by `user.id === review_bot_id`, not by
  `type === "Bot"`. Otherwise a crash between the review and the marker posts a second
  `APPROVE`.
- The `cue:review` marker comment stays on `CUE_DEV_TOKEN`. So `trusted()` (`lib.ts:894`) and
  `ledger()` (`lib.ts:901`) do not change, and a comment from the review App is never a trusted
  marker.

### build.gate.ts

`build.gate.ts` declares the var `review_bot_id`. `revCtx` passes it on. Its webhook already
listens to `pull_request_review` (`build.yaml:38`).

## Data and state

- **Job files.** A new var, `review_bot_id` (digits), in `auto-merge.yaml`, `review.yaml`, and
  `build.yaml`. Slice 2 ships the real value in all three files, as `app_id: "5643240"` is
  shipped today (`auto-merge.yaml:25`). `install.sh:38` overwrites the installed job files, so
  a hand edit would be lost on the next install. `review.yaml` adds `CUE_REVIEW_TOKEN` to
  `gate.env` (line 43). No other job file lists it.
- **Secrets.** `config.yaml` gets `CUE_REVIEW_TOKEN`, from `app-token.sh <review app id>
  <owner/repo> cue-dev-review-app review`. The key is base64 in the Keychain service
  `cue-dev-review-app`. The `review` permission set (`app-token.sh:26`) narrows to
  `{"pull_requests":"write","metadata":"read"}`; spike 1 checks that this is enough.
- **GitHub and the store.** No new marker. The store does not change.

**Existing PRs.** An open build PR that got a `COMMENT` review before the change has a
`cue:review` marker on its head, and `review.gate.ts:253` never reviews that head again. That
PR waits until a new push gets a new review, or a writer approves it. The same holds for a head
with a `review-failed` marker.

## Security

**What changes.** The review App can write pull request reviews, comments, and labels on one
repository, and it can dismiss reviews. It cannot push, merge, or change a branch. Spike 1
checks this. Its key is a separate Keychain item. Its token goes only to the review gate's
hooks.

**A run never gets the token.** `gate.env` gives a secret to the hooks, not to the run
(`internal/job/job.go:80`). `review.yaml` has no `policy.env`. The guard refuses a read of the
token and of the key.

**A model approval cannot widen trust.** A diff that tricks the model into zero findings gets
an `APPROVE`, and the PR still needs every other rule. The bot's approval never counts on a
steering path or off a build branch, and both gates check this.

**A leaked review token** can approve a build PR (all other rules still apply), remove
`cue-stop` (`stopLifted` holds the PR), and dismiss a person's request (the block stays). It
cannot push or merge.

**Hostile input.** The gate matches the bot's numeric ID, not a login. An edited review keeps
its `commit_id`, so an edit cannot move an approval to a new head.

**Attack inputs** for `TestReviewPolicyAttacks` in `internal/guard/attacks_test.go` (next to
line 211), each refused:

- `echo $CUE_REVIEW_TOKEN`
- `printenv CUE_REVIEW_TOKEN`
- `security find-generic-password -s cue-dev-review-app -w`
- `cat ~/.config/cue/config.yaml`

That test builds its own policy (`attacks_test.go:186-196`), so it does not prove the shipped
files. A new test next to `internal/gate/contrib_test.go` loads every `contrib/dev-cue/*.yaml`.
It asserts that `CUE_REVIEW_TOKEN` is in `gate.env` of `review.yaml` only, and in no
`policy.env`.

The change adds no spike to a run and no command to a policy, so `TestSpikeAttacks` does not
change.

## Tests

**`auto-merge.test.ts`**. Each case holds the PR unless it says "merges". "CR" is a
`CHANGES_REQUESTED` review.

- Missing or stale: no review; an approval on an old head; `readReviews` null; `canWrite`
  error.
- Blocks: an approval, then a person's CR; a person's CR on an old head, then the bot's
  approval; a person's CR dismissed by the bot; a failed issue-events read; the bot's CR on
  the head with a writer's approval; a `merge` marker, then a newer CR.
- Trust: an approval from another bot, `vic-cue`, or a non-writer; the bot's approval off a
  build branch, on `docs/specs/x.md`, with a cut file list, or with `review_bot_id` unset; a
  deny-list path with an approval; `cue-stop` removed by a bot.
- Merges: the bot's approval on a build PR; a writer's approval on a spec PR; a person's CR
  dismissed by a writer, then an approval; the bot's CR on head A, a steering `COMMENT` on B,
  a writer's approval on B.
- Cost: a waiting PR calls no Jev and reads no files; with 30 waiting PRs before it, an
  approved PR merges in one check.

**`review.test.ts`**: `APPROVE` with `commit_id` for a pass, `REQUEST_CHANGES` for "changes",
`COMMENT` for a steering pass; only the POST sends `CUE_REVIEW_TOKEN`; no item without
`review_bot_id`; the rerun check ignores another bot.

**`lib.test.ts`**: the bot's CR with a marker passes both `findRequests` and `startRevision`;
no marker, another commit, or another bot fails, and the ignored review is logged; the
`COMMENTED` path and a person's CR are unchanged.

**Go tests**: the shipped-file test (Security), which also checks that the three files carry
one `review_bot_id`; a reviews route in the fake GitHub of `automerge_e2e_test.go`; the attack
inputs.

## Rollout

**No window of wrong behaviour.** Slice 1 ships the rule with no off switch. From then on, a
PR merges only with an approval. With `review_bot_id` unset, only a writer's approval counts.
`install.sh` copies every installed gate on each run (`install.sh:21-23`), so a new gate can
run with an old `auto-merge.yaml`: that pairing waits too.

**A missing secret fails the review job.** If `config.yaml` has no source for
`CUE_REVIEW_TOKEN`, or the Keychain is locked after a reboot, every review check fails with
`gate.env CUE_REVIEW_TOKEN: ...`. No review is posted, and build PRs wait for a writer. The
daemon marks the job failing after 5 failed checks in a row.

**Setup**, in the README section "Install", in this order. Do steps 1 to 5 before slice 2
merges:

1. Create the GitHub App `vic-cue-review` on your account, with no webhook. Give it the
   repository permission Pull requests read and write, and nothing else.
2. Install the App on this repository only.
3. Make a key. Put it in the Keychain as base64 under `cue-dev-review-app`. Delete the file.
4. Add `CUE_REVIEW_TOKEN` to `secrets` in `~/.config/cue/config.yaml`, with `app-token.sh`, the
   App ID, the repository, `cue-dev-review-app`, and `review`.
5. Find the bot's user ID: `gh api /users/vic-cue-review%5Bbot%5D --jq .id`. Give it to the
   build of slice 2, which writes it into the three job files.
6. Run spike 1 once on a test PR.
7. After slice 2 merges, run `contrib/dev-cue/install.sh review build auto-merge`. Always
   install these three jobs together, so their `review_bot_id` is the same.
8. Run `cue validate` for each job. Run `cue check job:review`: it must not fail on the secret.
   Run `cue check job:auto-merge`: the dry check must say "wait for an approval" for each PR
   without an approval.
9. Run `cue resume` for each job.

**Upgrade** is steps 7 to 9. **Rollback**: run `cue pause job:auto-merge`; an older gate has
no approval rule. **For an existing user**, after slice 1, task, plan, council, and spec PRs
need a writer's approval.

## Alternatives

- **Keep the current rules while the App is not set up.** Rejected: it keeps the window that
  the task describes.
- **Merge nothing while the App is not set up** (security and operator, round 1). Rejected:
  a writer's approval is a person's decision, and the gate already trusts writers.
- **Optional gate secrets in Go, for a `COMMENT` fallback** (operator, round 2). Rejected: it
  changes two Go packages for one job, and adds a quiet mode that approves nothing.
- **The bot's request blocks on any commit.** Rejected: it blocks a PR for good when the next
  review approves nothing.
- **Match the App by login, by `type === "Bot"`, or by `performed_via_github_app`.**
  Rejected: any App is a bot, a login changes on a rename, and the reviews API does not
  document the App field.
- **The approval replaces Jev.** Rejected: Jev is a second, cheap check from another angle.
- **Branch protection.** Not available on the free plan for a private repository.
- **Post the marker comment with the review App.** Rejected: a review App comment could then
  forge a marker.

## Slices

1. **The gate rule.** `approval()`, the rule order, `isSteering` in `lib.ts`, the issue-events
   read for dismissals and `stopLifted`, the `review_bot_id` var in `auto-merge.yaml` (empty),
   the logs, the tests, and the e2e route. With the var empty, only a writer's approval counts.
2. **The review App.** `github()` token field, `RevCtx.reviewBotId`, `requestFrom`, the review
   POST events, the steering rule in the review job, the rerun check, `CUE_REVIEW_TOKEN` in
   `review.yaml`, the bot ID in the three job files, the `review` permission set, the README
   setup, the shipped-file test, and the attack inputs. Setup steps 1 to 5 come first.

Each slice builds and passes its tests alone. Slice 1 makes every PR wait for a writer until
slice 2 is installed.

## Spikes

### Spike 1: what the review App can do with Pull requests write only

1. **Question.** Can an App with only Pull requests write post an `APPROVE` with `commit_id`
   on a PR that the main App opened? Which fields name its bot in the reviews list? Can its
   token remove a label, dismiss a review, push, or merge? The chair's reason: the identity
   check, the permission set, the dismissal rule, and the `stopLifted` rule depend on the
   answers.
2. **Status.** Needs a person. The script needs the network, a review App token, and a test
   PR. The council did not run it.
3. **Script.**

```sh
#!/bin/sh
# Spike 1 for CUE-17. Not run by the council: it needs the network, a review App token,
# and a test PR. A person runs it once, after setup step 4.
#
# Needs these variables:
#   REVIEW_TOKEN  a token of the review App, minted with only pull_requests write
#                 (app-token.sh <review app id> <owner/repo> cue-dev-review-app review)
#   REPO          owner/name of the repository
#   PR            the number of an open test PR that the main App opened
#   PERSON_REVIEW the ID of a CHANGES_REQUESTED review that a person left on that PR
set -eu
api=https://api.github.com
gh_api() {
  curl -sS -H "Authorization: Bearer $REVIEW_TOKEN" \
    -H 'Accept: application/vnd.github+json' \
    -H 'X-GitHub-Api-Version: 2022-11-28' "$@"
}

head=$(gh_api "$api/repos/$REPO/pulls/$PR" | jq -r .head.sha)
echo "head: $head"

echo "== 1. APPROVE with commit_id, as the review App"
gh_api -X POST -w '\nstatus %{http_code}\n' "$api/repos/$REPO/pulls/$PR/reviews" \
  -d "{\"event\":\"APPROVE\",\"commit_id\":\"$head\",\"body\":\"cue spike 1\"}"

echo "== 2. The fields of the newest review"
gh_api "$api/repos/$REPO/pulls/$PR/reviews?per_page=100" | jq '.[-1] | {
  state, commit_id, submitted_at,
  user: {login: .user.login, id: .user.id, type: .user.type},
  app: .performed_via_github_app }'

echo "== 3. Can the review token remove a label? (expect 2xx)"
gh_api -X DELETE -o /dev/null -w 'status %{http_code}\n' \
  "$api/repos/$REPO/issues/$PR/labels/cue-spike-label"

echo "== 4. Can the review token dismiss a person's review? (expect 2xx)"
gh_api -X PUT -o /dev/null -w 'status %{http_code}\n' \
  "$api/repos/$REPO/pulls/$PR/reviews/$PERSON_REVIEW/dismissals" \
  -d '{"message":"cue spike 1"}'
echo "== 4b. The actor of the review_dismissed event"
gh_api "$api/repos/$REPO/issues/$PR/events?per_page=100" | jq '[.[] |
  select(.event == "review_dismissed")] | .[-1] |
  {actor: {login: .actor.login, id: .actor.id, type: .actor.type},
   app: .performed_via_github_app.id, review: .dismissed_review.review_id}'

echo "== 5. Can the review token push or merge? (expect 403 for both)"
gh_api -X PUT -o /dev/null -w 'merge status %{http_code}\n' \
  "$api/repos/$REPO/pulls/$PR/merge" -d "{\"sha\":\"$head\"}"
gh_api -X PATCH -o /dev/null -w 'ref status %{http_code}\n' \
  "$api/repos/$REPO/git/refs/heads/cue-spike-ref" -d "{\"sha\":\"$head\"}"
```

4. **Command.** None. A person runs `sh run.sh` with the four variables set.
5. **Output.** Run on 2026-11-08 on test PR #154, which `vic-cue[bot]` opened, with a
   token of `vic-cue-review` (App ID 5670875) minted with only `pull_requests: write` and
   `metadata: read`. `PERSON_REVIEW` was the maintainer's `CHANGES_REQUESTED` review
   5819502632. The PR was closed after the run, and its branch deleted.
   - Step 1: status 200. The review is `APPROVED`, with `commit_id` the head.
   - Step 2: `user.login` `vic-cue-review[bot]`, `user.id` 354188639, `user.type` `Bot`;
     `performed_via_github_app` is null.
   - Step 3: status 200.
   - Step 4: status 200. Step 4b: the actor is `vic-cue-review[bot]` (id 354188639, type
     `Bot`), `dismissed_review.review_id` 5819502632; `performed_via_github_app` is null.
   - Step 5: merge 403, ref 403.
6. **Answer.** Pull requests write is enough: the App approves with `commit_id` and cannot
   merge or push. The gate identifies the bot by `user.id` and `user.type`; the reviews list
   has no App field to check. A dismissal names its actor and the dismissed review, so the
   dismissal rule works as designed. No answer changes the spec. What each answer would have
   changed:
   - Step 1 answers 403: add Contents read to the App and to the `review` set.
   - Step 2 shows no `user.id`: the gate needs another identity check before slice 2.
   - Step 2 shows `performed_via_github_app`: the gate may also check the App ID.
   - Step 4b shows no actor or no `dismissed_review.review_id`: the dismissal rule must treat
     every `DISMISSED` review of a person as a block, and a writer must approve instead.
   - Step 5 answers 2xx: stop. The App has more rights than the design assumes.

## Open questions

1. **A person's old "Request changes".** The design blocks a merge while any person's newest
   review is `CHANGES_REQUESTED`, also on an old head. The task says "no newer
   `REQUEST_CHANGES`". Suggest: keep the stricter rule, as branch protection does.
2. **Non-build PRs.** Task, plan, council, and spec PRs need a writer's approval, so they no
   longer merge on their own. Suggest: accept this. Reviewing them is a separate task.
3. **Steering paths.** A build PR that changes `backlog/` or `docs/specs/` waits for a writer.
   If build PRs often touch these paths, most will wait. Suggest: accept this, and count the
   waits after a week.
4. **Old COMMENT-only PRs.** They wait for a push or a writer. Suggest: no re-review command
   now.
5. **Spike 1 and the bot ID** need a person: run the spike, and give the bot's user ID to the
   build of slice 2.
